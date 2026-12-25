package rbac_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// 2.3: a token locked to one scope does not answer "anywhere" questions with what its owner holds elsewhere.
func TestT_1_TokenScopeAnywhere(t *testing.T) {
	e := setupDB(t)
	parent, child, grand, sibling := e.scopeIDs()
	role := e.sqlRole(t, "member:manage", "resource:read")
	ref := func(id uuid.UUID) *module.ScopeRef {
		return &module.ScopeRef{Module: "inventory", Kind: "customer", ID: id}
	}
	onSibling, onParent, onGrand, global := e.createUser(t, "t1-sib", false), e.createUser(t, "t1-par", false), e.createUser(t, "t1-gra", false), e.createUser(t, "t1-glo", false)
	e.bind(t, "user", onSibling, role, ref(sibling), nil)
	e.bind(t, "user", onParent, role, ref(parent), nil)
	e.bind(t, "user", onGrand, role, ref(grand), nil)
	e.bind(t, "user", global, role, nil, nil)
	all := []string{"member:manage", "resource:read"}
	tok := func(u uuid.UUID, scope *uuid.UUID, perms ...string) *auth.TokenInfo {
		ti := &auth.TokenInfo{ID: uuid.New(), OwnerType: "user", OwnerID: u, Permissions: perms, ScopeID: scope}
		if scope != nil {
			ti.ScopeModule = "inventory"
		}
		return ti
	}
	for _, tc := range []struct {
		name string
		u    uuid.UUID
		tok  *auth.TokenInfo
		want bool
	}{
		{"owner holds it on a sibling only", onSibling, tok(onSibling, &child, all...), false},
		{"token on the owner's own scope", onSibling, tok(onSibling, &sibling, all...), true},
		{"owner holds it above", onParent, tok(onParent, &child, all...), true},
		{"owner holds it below", onGrand, tok(onGrand, &child, all...), true},
		{"owner holds it globally", global, tok(global, &child, all...), true},
		{"permission not on the token", global, tok(global, &child, "resource:read"), false},
		{"token without a scope", onSibling, tok(onSibling, nil, all...), true},
		{"no token", onSibling, nil, true},
	} {
		ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: tc.u})
		if tc.tok != nil {
			ctx = auth.WithToken(ctx, tc.tok)
		}
		if got, err := e.svc.HasAnyScopePermission(ctx, "member:manage"); err != nil || got != tc.want {
			t.Errorf("%s: %v %v", tc.name, got, err)
		}
	}
}

// 2.9: holding every permission of super_admin through a custom role is not being a super admin.
func TestT_1_OnlySuperAdminGrantsSuperAdmin(t *testing.T) {
	e := setupDB(t)
	ctx := context.Background()
	e.elevated = true
	rows, err := e.pool.Query(ctx, `SELECT permission_code FROM core.role_permissions WHERE role_id=$1`, e.roleID(t, rbac.RoleSuperAdmin))
	if err != nil {
		t.Fatal(err)
	}
	var perms []string
	for rows.Next() {
		var p string
		_ = rows.Scan(&p)
		perms = append(perms, p)
	}
	if !slices.Contains(perms, "member:manage") {
		perms = append(perms, "member:manage")
	}
	clone, target := e.createUser(t, "t1-clone", false), e.createUser(t, "t1-target", false)
	e.bind(t, "user", clone, e.sqlRole(t, perms...), nil, nil)
	body := map[string]any{"subject_type": "user", "subject_id": target, "role_id": e.roleID(t, rbac.RoleSuperAdmin)}
	isSuper := func() (b bool) {
		_ = e.pool.QueryRow(ctx, `SELECT is_super_admin FROM core.users WHERE id=$1`, target).Scan(&b)
		return b
	}
	if rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: clone}, http.MethodPost, "/api/v1/role-bindings", body, nil); rec.Code != 403 || isSuper() {
		t.Fatalf("a clone of super_admin granted it: %d %s", rec.Code, rec.Body)
	}
	root := &module.Actor{SubjectType: "user", ID: e.createUser(t, "t1-root", true), Super: true}
	if rec := e.doReq(t, root, http.MethodPost, "/api/v1/role-bindings", body, nil); rec.Code != 201 || !isSuper() {
		t.Fatalf("super admin: %d %s", rec.Code, rec.Body)
	}
}

// 2.9: an admin role given to or taken from a group ends the sessions of its current members, and only theirs.
func TestT_1_GroupAdminRoleEndsSessions(t *testing.T) {
	e := setupDB(t)
	ctx := context.Background()
	e.elevated = true
	root := &module.Actor{SubjectType: "user", ID: e.createUser(t, "t1-root", true), Super: true}
	member, former, other := e.createUser(t, "t1-m", false), e.createUser(t, "t1-f", false), e.createUser(t, "t1-o", false)
	g := e.createGroup(t, "t1-g")
	past := time.Now().Add(-time.Hour)
	e.addMember(t, g, member, nil)
	e.addMember(t, g, former, &past)
	signIn := func() {
		for _, u := range []uuid.UUID{member, former, other} {
			if _, err := e.pool.Exec(ctx, `DELETE FROM core.sessions WHERE user_id=$1`, u); err != nil {
				t.Fatal(err)
			}
			if _, err := e.pool.Exec(ctx, `INSERT INTO core.sessions(id_hash,user_id,state,expires_at) VALUES(decode(md5(random()::text),'hex'),$1,'active',now()+interval '1 hour')`, u); err != nil {
				t.Fatal(err)
			}
		}
	}
	has := func(u uuid.UUID) bool {
		var n int
		_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM core.sessions WHERE user_id=$1`, u).Scan(&n)
		return n > 0
	}
	grant := func(role uuid.UUID) uuid.UUID {
		t.Helper()
		if rec := e.doReq(t, root, http.MethodPost, "/api/v1/role-bindings", map[string]any{"subject_type": "group", "subject_id": g, "role_id": role}, nil); rec.Code != 201 {
			t.Fatalf("bind: %d %s", rec.Code, rec.Body)
		}
		var id uuid.UUID
		if err := e.pool.QueryRow(ctx, `SELECT id FROM core.role_bindings WHERE subject_id=$1 AND role_id=$2`, g, role).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	signIn()
	grant(e.sqlRole(t, "resource:read"))
	if !has(member) {
		t.Fatal("an ordinary role must not end sessions")
	}
	bid := grant(e.sqlRole(t, "user:manage"))
	if has(member) || !has(former) || !has(other) {
		t.Fatalf("after the grant: member %v former %v other %v", has(member), has(former), has(other))
	}
	signIn()
	if rec := e.doReq(t, root, http.MethodDelete, "/api/v1/role-bindings/"+bid.String(), nil, e.ifm(t, "role_bindings", bid)); rec.Code != 204 {
		t.Fatalf("unbind: %d %s", rec.Code, rec.Body)
	}
	if has(member) || !has(former) || !has(other) {
		t.Fatalf("after the removal: member %v former %v other %v", has(member), has(former), has(other))
	}
}
