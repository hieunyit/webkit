package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
)

type permAuthz map[string]bool

func (p permAuthz) Check(_ context.Context, perm string, _ *module.ScopeRef) error {
	if p[perm] {
		return nil
	}
	return module.ErrPermissionDenied
}
func (p permAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

// EXT H1: POST /sso-group-mappings applies the group anti-escalation rule: the caller must hold member:manage and
// every permission of the target group's roles, and cannot map a provider it is itself linked through.
func TestEXT_H1_MappingAntiEscalation(t *testing.T) {
	m, _, _, pool, _ := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	caller := addUser(t, pool, "mapper@corp.vn", false)
	var roleID, grp uuid.UUID
	pool.QueryRow(ctx, `INSERT INTO core.roles(code,name) VALUES('ext_auditors','A') RETURNING id`).Scan(&roleID)
	pool.Exec(ctx, `INSERT INTO core.permissions(code,module) VALUES('audit:read','audit') ON CONFLICT DO NOTHING`)
	pool.Exec(ctx, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,'audit:read')`, roleID)
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'Auditors') RETURNING id`).Scan(&grp)
	pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('group',$1,$2)`, grp, roleID)

	until := time.Now().Add(time.Hour)
	call := func() *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"provider_id":"kc","idp_group":"staff-`+uuid.NewString()[:6]+`","group_id":"`+grp.String()+`"}`))
		r.Header.Set("Content-Type", "application/json")
		c := module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: caller})
		c = auth.WithSession(c, &auth.Session{UserID: caller, State: auth.StateActive, ElevatedUntil: &until})
		w := httptest.NewRecorder()
		m.createMapping(w, r.WithContext(c))
		return w
	}
	m.authz = permAuthz{"group:manage": true}
	if w := call(); w.Code != 403 {
		t.Fatalf("group:manage only: %d %s", w.Code, w.Body.String())
	}
	m.authz = permAuthz{"group:manage": true, "member:manage": true, "audit:read": true}
	pool.Exec(ctx, `INSERT INTO core.identities(user_id,provider_id,issuer,subject,email_at_link) VALUES($1,'kc','iss','sub-mapper','mapper@corp.vn')`, caller)
	if w := call(); w.Code != 409 || !strings.Contains(w.Body.String(), "self_action_forbidden") {
		t.Fatalf("caller linked at the provider: %d %s", w.Code, w.Body.String())
	}
	pool.Exec(ctx, `DELETE FROM core.identities WHERE user_id=$1`, caller)
	if w := call(); w.Code != http.StatusCreated {
		t.Fatalf("caller holding every permission: %d %s", w.Code, w.Body.String())
	}
}

// EXT M4: SCIM only manages SCIM-provisioned accounts (IdP-linked local ones: group feeds only), never anonymized ones, and does not feed groups
// that grant audit permissions.
func TestEXT_M4_SCIMSourceScope(t *testing.T) {
	_, _, _, pool, h := setup(t, nil)
	ctx := context.Background()
	applyMigration(t, pool, "../../migrations/core/202612010003_iam_rbac.sql")
	raw := "scim_" + auth.RandomToken(32)
	pool.Exec(ctx, `INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	local := addUser(t, pool, "local@corp.vn", true)
	disable := `{"Operations":[{"op":"replace","path":"active","value":false}]}`
	if w := scimDo(h, raw, "PATCH", "/Users/"+local.String(), disable); w.Code != 403 {
		t.Fatalf("lock a local account: %d %s", w.Code, w.Body.String())
	}
	if w := scimDo(h, raw, "PATCH", "/Users/"+local.String(), `{"Operations":[{"op":"replace","path":"userName","value":"evil@corp.vn"}]}`); w.Code != 403 {
		t.Fatalf("rename a local account: %d %s", w.Code, w.Body.String())
	}
	// SCIM-created accounts are scim_managed and stay manageable
	w := scimDo(h, raw, "POST", "/Users", `{"userName":"prov@corp.vn","displayName":"P"}`)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var prov uuid.UUID
	pool.QueryRow(ctx, `SELECT id FROM core.users WHERE email='prov@corp.vn' AND scim_managed`).Scan(&prov)
	if prov == uuid.Nil {
		t.Fatal("SCIM-created user must be scim_managed")
	}
	if w := scimDo(h, raw, "PATCH", "/Users/"+prov.String(), disable); w.Code != 200 {
		t.Fatalf("lock SCIM account: %d %s", w.Code, w.Body.String())
	}
	// IdP-linked local account (decision 2026-12-12): neither (de)activated nor renamed by SCIM; access stays intact
	linked := addUser(t, pool, "linked@corp.vn", false)
	pool.Exec(ctx, `INSERT INTO core.identities(user_id,provider_id,issuer,subject,email_at_link) VALUES($1,'kc','iss','sub-linked','linked@corp.vn')`, linked)
	var lrole uuid.UUID
	pool.QueryRow(ctx, `INSERT INTO core.roles(code,name) VALUES('ext_lnk','L') RETURNING id`).Scan(&lrole)
	pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('user',$1,$2)`, linked, lrole)
	if w := scimDo(h, raw, "PATCH", "/Users/"+linked.String(), disable); w.Code != 403 {
		t.Fatalf("lock IdP-linked local account: %d %s", w.Code, w.Body.String())
	}
	if w := scimDo(h, raw, "DELETE", "/Users/"+linked.String(), ""); w.Code != 403 {
		t.Fatalf("delete IdP-linked local account: %d %s", w.Code, w.Body.String())
	}
	var lst string
	var nb int
	pool.QueryRow(ctx, `SELECT status FROM core.users WHERE id=$1`, linked).Scan(&lst)
	pool.QueryRow(ctx, `SELECT count(*) FROM core.role_bindings WHERE subject_id=$1`, linked).Scan(&nb)
	if lst == "disabled" || nb != 1 {
		t.Fatalf("IdP-linked local account touched: status=%s bindings=%d", lst, nb)
	}
	// a no-op (active=true on an active account) is still accepted so IdP full syncs don't fail
	if w := scimDo(h, raw, "PATCH", "/Users/"+linked.String(), `{"Operations":[{"op":"replace","path":"active","value":true}]}`); w.Code != 200 {
		t.Fatalf("no-op on IdP-linked account: %d %s", w.Code, w.Body.String())
	}
	if w := scimDo(h, raw, "PATCH", "/Users/"+linked.String(), `{"Operations":[{"op":"replace","path":"userName","value":"other@corp.vn"}]}`); w.Code != 403 {
		t.Fatalf("rename IdP-linked local account: %d %s", w.Code, w.Body.String())
	}
	// anonymized: gone for SCIM
	pool.Exec(ctx, `UPDATE core.users SET anonymized_at=now() WHERE id=$1`, prov)
	if w := scimDo(h, raw, "PATCH", "/Users/"+prov.String(), `{"Operations":[{"op":"replace","path":"active","value":true}]}`); w.Code != 404 {
		t.Fatalf("anonymized: %d %s", w.Code, w.Body.String())
	}
	// group granting audit:read is not fed by SCIM
	var roleID, g uuid.UUID
	pool.QueryRow(ctx, `INSERT INTO core.roles(code,name) VALUES('ext_aud','AU') RETURNING id`).Scan(&roleID)
	pool.Exec(ctx, `INSERT INTO core.permissions(code,module) VALUES('audit:export','audit') ON CONFLICT DO NOTHING`)
	pool.Exec(ctx, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,'audit:export')`, roleID)
	pool.QueryRow(ctx, `INSERT INTO core.groups(id,name) VALUES(gen_random_uuid(),'AuditExport') RETURNING id`).Scan(&g)
	pool.Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id) VALUES('group',$1,$2)`, g, roleID)
	add := `{"Operations":[{"op":"add","path":"members","value":[{"value":"` + linked.String() + `"}]}]}`
	if w := scimDo(h, raw, "PATCH", "/Groups/"+g.String(), add); w.Code != 403 {
		t.Fatalf("audit group: %d %s", w.Code, w.Body.String())
	}
}

// EXT M5: confirmLink is gated by the per-user MFA throttle and needs the account to still be active.
func TestEXT_M5_ConfirmLinkGateAndStatus(t *testing.T) {
	m, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	uid := addUser(t, pool, "ann@corp.vn", true)
	pending := func() *http.Cookie {
		f := &flow{h: h, idp: ik}
		f.start(t, "/")
		ik.set("cid", f.nonce, "sub-ann", "ann@corp.vn", true, nil)
		w := f.callback(f.state, "")
		for _, c := range w.Result().Cookies() {
			if c.Name == "__Host-session" {
				return c
			}
		}
		t.Fatal("no pending session")
		return nil
	}
	lookup := func(sc *http.Cookie) *auth.Session {
		sess, err := s.LookupSession(ctx, sc.Value, false)
		if err != nil {
			t.Fatal(err)
		}
		return sess
	}
	confirm := func(sess *auth.Session, pw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"password":"`+pw+`"}`))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		m.confirmLink(rec, r.WithContext(auth.WithSession(r.Context(), sess)))
		return rec
	}
	call := func(sc *http.Cookie, pw string) *httptest.ResponseRecorder { return confirm(lookup(sc), pw) }
	sc := pending()
	if rec := call(sc, "wrong-wrong-wrong"); rec.Code != 401 {
		t.Fatalf("wrong: %d", rec.Code)
	}
	pool.Exec(ctx, `UPDATE core.auth_throttle SET next_allowed_at=now()+interval '1 hour' WHERE scope='mfa_user'`)
	if rec := call(sc, "correct horse battery staple"); rec.Code != 429 {
		t.Fatalf("throttled user: %d %s", rec.Code, rec.Body.String())
	}
	pool.Exec(ctx, `DELETE FROM core.auth_throttle WHERE scope='mfa_user'`)
	sess := lookup(sc) // the lock commits after the request resolved its session; a later lookup already fails
	pool.Exec(ctx, `UPDATE core.users SET status='locked' WHERE id=$1`, uid)
	if rec := confirm(sess, "correct horse battery staple"); rec.Code != 401 || !strings.Contains(rec.Body.String(), "account_locked") {
		t.Fatalf("locked user: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.LookupSession(ctx, sc.Value, false); err == nil {
		t.Fatal("session of a locked user still resolves")
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM core.identities WHERE user_id=$1`, uid).Scan(&n)
	if n != 0 {
		t.Fatal("identity linked for a locked account")
	}
}
