package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
)

func scimDo(h http.Handler, raw, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/scim/v2"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+raw)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// H4: SCIM cannot modify/disable a super admin (so the last one is safe), cannot change email outside allowed domains,
// cannot feed a group holding an administrative role, and reactivation leaves no permissions (IAM-03).
func TestSECREV_H4_SCIMScope(t *testing.T) {
	_, _, _, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	raw := "scim_" + auth.RandomToken(32)
	pool.Exec(ctx, `INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	sup := addUser(t, pool, "root@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET is_super_admin=true WHERE id=$1`, sup)
	u := addUser(t, pool, "u@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET scim_managed=true WHERE id=$1`, u) // EXT M4: SCIM manages only its own accounts

	for _, c := range []struct{ name, body string }{
		{"disable", `{"Operations":[{"op":"replace","path":"active","value":false}]}`},
		{"rename", `{"Operations":[{"op":"replace","path":"displayName","value":"Hacked"}]}`},
	} {
		if w := scimDo(h, raw, "PATCH", "/Users/"+sup.String(), c.body); w.Code != 403 {
			t.Errorf("%s super admin: %d %s", c.name, w.Code, w.Body.String())
		}
	}
	var st string
	pool.QueryRow(ctx, `SELECT status FROM core.users WHERE id=$1`, sup).Scan(&st)
	if st != "active" {
		t.Fatalf("super admin must stay active, got %s", st)
	}
	// email outside allowed domains
	if w := scimDo(h, raw, "PATCH", "/Users/"+u.String(), `{"Operations":[{"op":"replace","path":"userName","value":"u@evil.com"}]}`); w.Code != 400 {
		t.Errorf("email domain: %d", w.Code)
	}
	// groups: admin group refused, super admin refused, plain group accepted
	var roleID, gAdmin, gPlain uuid.UUID
	pool.QueryRow(ctx, `INSERT INTO core.roles(code,name) VALUES('custom_admin','CA') RETURNING id`).Scan(&roleID)
	pool.Exec(ctx, `INSERT INTO core.permissions(code,module) VALUES('user:manage','iam') ON CONFLICT DO NOTHING`)
	pool.Exec(ctx, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,'user:manage')`, roleID)
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'Admins') RETURNING id`).Scan(&gAdmin)
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'Plain') RETURNING id`).Scan(&gPlain)
	pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('group',$1,$2)`, gAdmin, roleID)
	add := `{"Operations":[{"op":"add","path":"members","value":[{"value":"` + u.String() + `"}]}]}`
	if w := scimDo(h, raw, "PATCH", "/Groups/"+gAdmin.String(), add); w.Code != 403 {
		t.Errorf("privileged group: %d %s", w.Code, w.Body.String())
	}
	if w := scimDo(h, raw, "PATCH", "/Groups/"+gPlain.String(), strings.ReplaceAll(add, u.String(), sup.String())); w.Code != 403 {
		t.Errorf("super admin as member: %d", w.Code)
	}
	if w := scimDo(h, raw, "PATCH", "/Groups/"+gPlain.String(), add); w.Code != 200 {
		t.Errorf("plain group: %d %s", w.Code, w.Body.String())
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM core.group_members WHERE group_id=$1`, gAdmin).Scan(&n)
	if n != 0 {
		t.Error("admin group must have no SCIM member")
	}
	// IAM-03: deactivate strips bindings + memberships; reactivate leaves nothing (even stale bindings)
	pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('user',$1,$2)`, u, roleID)
	if w := scimDo(h, raw, "PATCH", "/Users/"+u.String(), `{"Operations":[{"op":"replace","path":"active","value":false}]}`); w.Code != 200 {
		t.Fatalf("deactivate: %d", w.Code)
	}
	pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('user',$1,$2)`, u, roleID) // stale
	if w := scimDo(h, raw, "PATCH", "/Users/"+u.String(), `{"Operations":[{"op":"replace","path":"active","value":true}]}`); w.Code != 200 {
		t.Fatalf("reactivate: %d", w.Code)
	}
	var b, g int
	pool.QueryRow(ctx, `SELECT count(*) FROM core.role_bindings WHERE subject_type='user' AND subject_id=$1`, u).Scan(&b)
	pool.QueryRow(ctx, `SELECT count(*) FROM core.group_members WHERE user_id=$1`, u).Scan(&g)
	if b != 0 || g != 0 {
		t.Errorf("reactivation must leave no permissions: bindings=%d groups=%d", b, g)
	}
}

// M3: SSO login of an admin goes to MFA enrolment even when the static config says MFA is optional.
func TestSECREV_M3_SSOEnforcesMandatoryMFA(t *testing.T) {
	_, s, ik, pool, h := setup(t, nil)
	s.Cfg.MFARequired = false
	ctx := context.Background()
	uid := addUser(t, pool, "adm@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET is_super_admin=true WHERE id=$1`, uid)
	pool.Exec(ctx, `INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'kc',$2,'sub-adm')`, uid, ik.srv.URL)
	f := &flow{h: h, idp: ik}
	f.start(t, "/x")
	ik.set("cid", f.nonce, "sub-adm", "adm@corp.vn", true, nil)
	f.callback(f.state, "")
	var st string
	pool.QueryRow(ctx, `SELECT state FROM core.sessions WHERE user_id=$1`, uid).Scan(&st)
	if st != auth.StateEnrollment {
		t.Fatalf("admin SSO session state %q, want enrollment", st)
	}
}

// M3 (confirmLink): linking with a password must not yield an active session for a user who must enrol MFA.
func TestSECREV_M3_ConfirmLinkEnrolsMFA(t *testing.T) {
	m, s, ik, pool, h := setup(t, nil)
	s.Cfg.MFARequired = false
	ctx := context.Background()
	uid := addUser(t, pool, "ann@corp.vn", true)
	pool.Exec(ctx, `UPDATE core.users SET is_super_admin=true WHERE id=$1`, uid)
	f := &flow{h: h, idp: ik}
	f.start(t, "/")
	ik.set("cid", f.nonce, "sub-ann", "ann@corp.vn", true, nil)
	w := f.callback(f.state, "")
	var sc *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-session" {
			sc = c
		}
	}
	sess, err := s.LookupSession(ctx, sc.Value, false)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"password":"correct horse battery staple"}`))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	m.confirmLink(rec, r.WithContext(auth.WithSession(r.Context(), sess)))
	if rec.Code != 200 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	var st string
	pool.QueryRow(ctx, `SELECT state FROM core.sessions WHERE user_id=$1`, uid).Scan(&st)
	if st != auth.StateEnrollment {
		t.Fatalf("state %q, want enrollment", st)
	}
}
