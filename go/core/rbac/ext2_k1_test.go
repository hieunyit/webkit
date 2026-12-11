package rbac_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// EXT2 R2-S2: a temporary binding the caller enjoys through a group cannot be extended by the caller itself.
func TestEXT2_S2_NoSelfExtendViaGroup(t *testing.T) {
	e := setupDB(t)
	mgr := e.createUser(t, "s2-mgr", false)
	g := e.createGroup(t, "s2-g")
	e.addMember(t, g, mgr, nil)
	exp := time.Now().Add(time.Hour)
	b := e.bind(t, "group", g, e.sqlRole(t, "member:manage"), nil, &exp)
	rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: mgr}, http.MethodPatch, "/api/v1/role-bindings/"+b.String(), map[string]any{"expires_at": nil}, e.ifm(t, "role_bindings", b))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "self_action_forbidden") {
		t.Fatalf("self-extend via group: %d %s", rec.Code, rec.Body.String())
	}
	// a super admin outside the group may
	sa := &module.Actor{SubjectType: "user", ID: e.createUser(t, "s2-super", true), Super: true}
	if rec := e.doReq(t, sa, http.MethodPatch, "/api/v1/role-bindings/"+b.String(), map[string]any{"expires_at": nil}, e.ifm(t, "role_bindings", b)); rec.Code != 200 {
		t.Fatalf("super admin: %d %s", rec.Code, rec.Body.String())
	}
}

// EXT2 R2-S3: POST/PATCH /roles need a step-up session; changing an admin role's permissions kills its holders'
// sessions (AUTH-13), including holders through a group.
func TestEXT2_S3_RoleElevationAndSessionRevocation(t *testing.T) {
	e := setupDB(t)
	ctx := context.Background()
	sa := &module.Actor{SubjectType: "user", ID: e.createUser(t, "s3-super", true), Super: true}
	e.elevated = false
	if rec := e.doReq(t, sa, http.MethodPost, "/api/v1/roles", map[string]any{"name": "s3-x", "permissions": []string{"resource:read"}}, nil); rec.Code != 403 || !strings.Contains(rec.Body.String(), "reauthentication_required") {
		t.Fatalf("POST without step-up: %d %s", rec.Code, rec.Body.String())
	}
	role := e.sqlRole(t, "resource:read")
	if rec := e.doReq(t, sa, http.MethodPatch, "/api/v1/roles/"+role.String(), map[string]any{"permissions": []string{"resource:read", "user:manage"}}, e.ifm(t, "roles", role)); rec.Code != 403 {
		t.Fatalf("PATCH perms without step-up: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, sa, http.MethodPatch, "/api/v1/roles/"+role.String(), map[string]any{"description": "only text"}, e.ifm(t, "roles", role)); rec.Code != 200 {
		t.Fatalf("PATCH description only: %d %s", rec.Code, rec.Body.String())
	}
	direct := e.createUser(t, "s3-direct", false)
	member := e.createUser(t, "s3-member", false)
	bystander := e.createUser(t, "s3-bystander", false)
	e.bind(t, "user", direct, role, nil, nil)
	g := e.createGroup(t, "s3-g")
	e.addMember(t, g, member, nil)
	e.bind(t, "group", g, role, nil, nil)
	for _, u := range []any{direct, member, bystander} {
		if _, err := e.pool.Exec(ctx, `INSERT INTO core.sessions(id_hash,user_id,state,expires_at) VALUES(decode(md5(random()::text),'hex'),$1,'active',now()+interval '1 hour')`, u); err != nil {
			t.Fatal(err)
		}
	}
	e.elevated = true
	if rec := e.doReq(t, sa, http.MethodPatch, "/api/v1/roles/"+role.String(), map[string]any{"permissions": []string{"resource:read", "user:manage"}}, e.ifm(t, "roles", role)); rec.Code != 200 {
		t.Fatalf("PATCH elevated: %d %s", rec.Code, rec.Body.String())
	}
	count := func(u any) (n int) {
		_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM core.sessions WHERE user_id=$1`, u).Scan(&n)
		return
	}
	if count(direct) != 0 || count(member) != 0 || count(bystander) != 1 {
		t.Fatalf("sessions: direct=%d member=%d bystander=%d", count(direct), count(member), count(bystander))
	}
	_, _ = e.pool.Exec(ctx, `DELETE FROM core.sessions WHERE user_id=$1`, bystander)
}

// EXT2 R2-S7: LIKE wildcards in ?q= on /permissions and /roles are literal.
func TestEXT2_S7_RBACSearchEscaped(t *testing.T) {
	e := setupDB(t)
	sa := &module.Actor{SubjectType: "user", ID: e.createUser(t, "s7-super", true), Super: true}
	for _, p := range []string{"/api/v1/permissions?q=%25%25", "/api/v1/roles?q=__"} {
		rec := e.doReq(t, sa, http.MethodGet, p, nil, nil)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"items":[]`) {
			t.Fatalf("%s: %d %s", p, rec.Code, rec.Body.String())
		}
	}
}
