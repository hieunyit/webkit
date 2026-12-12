package rbac_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// sqlRole inserts a custom role with the given permissions straight into the DB.
func (e *testEnv) sqlRole(t *testing.T, perms ...string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.roles(id,name,is_system) VALUES($1,$2,false)`, id, "ext-"+id.String()[:8]); err != nil {
		t.Fatal(err)
	}
	for _, p := range perms {
		if _, err := e.pool.Exec(ctx, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,$2)`, id, p); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE role_id=$1`, id)
		_, _ = e.pool.Exec(ctx, `DELETE FROM core.roles WHERE id=$1`, id)
	})
	return id
}

// EXT C1: role:manage cannot compose roles from permissions it lacks, cannot edit a role granted to itself (directly
// or via a group), and cannot put an is_global_only permission into a role that has a scoped binding.
func TestEXT_C1_RoleAntiEscalation(t *testing.T) {
	e := setupDB(t)
	e.elevated = true
	parent, _, _, _ := e.scopeIDs()
	mgr := e.createUser(t, "c1-mgr", false)
	mgrRole := e.sqlRole(t, "role:manage", "resource:read")
	e.bind(t, "user", mgr, mgrRole, nil, nil)
	actor := &module.Actor{SubjectType: "user", ID: mgr}

	// create with a permission the caller does not hold -> 403
	rec := e.doReq(t, actor, http.MethodPost, "/api/v1/roles", map[string]any{"name": "c1-" + uuid.NewString()[:6], "permissions": []string{"system:manage"}}, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "system:manage") {
		t.Fatalf("create with foreign perm: %d %s", rec.Code, rec.Body.String())
	}
	// create with held permissions -> 201
	rec = e.doReq(t, actor, http.MethodPost, "/api/v1/roles", map[string]any{"name": "c1-" + uuid.NewString()[:6], "permissions": []string{"resource:read"}}, nil)
	if rec.Code != 201 {
		t.Fatalf("create with held perm: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	t.Cleanup(func() { _, _ = e.pool.Exec(context.Background(), `DELETE FROM core.roles WHERE id=$1`, created.ID) })

	// patch own role (bound directly) to add system:manage -> self_action_forbidden
	rec = e.doReq(t, actor, http.MethodPatch, "/api/v1/roles/"+mgrRole.String(), map[string]any{"permissions": []string{"role:manage", "resource:read", "system:manage"}}, e.ifm(t, "roles", mgrRole))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "self_action_forbidden") {
		t.Fatalf("patch own role: %d %s", rec.Code, rec.Body.String())
	}
	// role granted through a group the caller belongs to is also "own"
	viaGroup := e.sqlRole(t, "resource:read")
	g := e.createGroup(t, "c1-g")
	e.addMember(t, g, mgr, nil)
	e.bind(t, "group", g, viaGroup, nil, nil)
	rec = e.doReq(t, actor, http.MethodPatch, "/api/v1/roles/"+viaGroup.String(), map[string]any{"permissions": []string{"resource:read", "resource:write"}}, e.ifm(t, "roles", viaGroup))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), "self_action_forbidden") {
		t.Fatalf("patch role held via group: %d %s", rec.Code, rec.Body.String())
	}
	// patch another role adding a permission the caller lacks -> 403
	rec = e.doReq(t, actor, http.MethodPatch, "/api/v1/roles/"+created.ID.String(), map[string]any{"permissions": []string{"resource:read", "user:manage"}}, e.ifm(t, "roles", created.ID))
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), "user:manage") {
		t.Fatalf("patch adding foreign perm: %d %s", rec.Code, rec.Body.String())
	}
	// super admin: is_global_only perm into a role with a scoped binding -> 422
	super := e.createUser(t, "c1-super", true)
	other := e.createUser(t, "c1-other", false)
	scoped := e.sqlRole(t, "resource:read")
	e.bind(t, "user", other, scoped, &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}, nil)
	sa := &module.Actor{SubjectType: "user", ID: super, Super: true}
	rec = e.doReq(t, sa, http.MethodPatch, "/api/v1/roles/"+scoped.String(), map[string]any{"permissions": []string{"resource:read", "user:manage"}}, e.ifm(t, "roles", scoped))
	if rec.Code != 422 {
		t.Fatalf("global-only into scoped role: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, sa, http.MethodPatch, "/api/v1/roles/"+scoped.String(), map[string]any{"permissions": []string{"resource:read", "resource:write"}}, e.ifm(t, "roles", scoped))
	if rec.Code != 200 {
		t.Fatalf("scoped perm into scoped role: %d %s", rec.Code, rec.Body.String())
	}
}

// EXT M2: member:manage alone cannot remove a super admin binding; a super admin needs a step-up session.
func TestEXT_M2_SuperAdminBindingRemoval(t *testing.T) {
	e := setupDB(t)
	s1 := e.createUser(t, "m2-s1", true)
	s2 := e.createUser(t, "m2-s2", true)
	mm := e.createUser(t, "m2-mm", false)
	e.bind(t, "user", mm, e.sqlRole(t, "member:manage"), nil, nil)
	var bid uuid.UUID
	_ = e.pool.QueryRow(context.Background(), `SELECT id FROM core.role_bindings WHERE subject_id=$1 AND role_id=$2`, s2, e.roleID(t, rbac.RoleSuperAdmin)).Scan(&bid)
	path := "/api/v1/role-bindings/" + bid.String()
	e.elevated = true
	if rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: mm}, http.MethodDelete, path, nil, e.ifm(t, "role_bindings", bid)); rec.Code != 403 {
		t.Fatalf("member:manage removing super admin: %d %s", rec.Code, rec.Body.String())
	}
	e.elevated = false
	sa := &module.Actor{SubjectType: "user", ID: s1, Super: true}
	if rec := e.doReq(t, sa, http.MethodDelete, path, nil, e.ifm(t, "role_bindings", bid)); rec.Code != 403 || !strings.Contains(rec.Body.String(), "reauthentication_required") {
		t.Fatalf("super admin without step-up: %d %s", rec.Code, rec.Body.String())
	}
	e.elevated = true
	if rec := e.doReq(t, sa, http.MethodDelete, path, nil, e.ifm(t, "role_bindings", bid)); rec.Code != 204 {
		t.Fatalf("elevated super admin: %d %s", rec.Code, rec.Body.String())
	}
}

// EXT W6: after a 23505 the transaction is aborted; the conflicting id must still be reported (looked up on the pool).
func TestEXT_W6_ConflictingIDAfterUniqueViolation(t *testing.T) {
	e := setupDB(t)
	e.elevated = true
	super := e.createUser(t, "w6-super", true)
	sa := &module.Actor{SubjectType: "user", ID: super, Super: true}
	existing := e.sqlRole(t, "resource:read")
	var name string
	_ = e.pool.QueryRow(context.Background(), `SELECT name FROM core.roles WHERE id=$1`, existing).Scan(&name)
	rec := e.doReq(t, sa, http.MethodPost, "/api/v1/roles", map[string]any{"name": name, "permissions": []string{"resource:read"}}, nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), existing.String()) {
		t.Fatalf("role conflict: %d %s", rec.Code, rec.Body.String())
	}
	target := e.createUser(t, "w6-target", false)
	bid := e.bind(t, "user", target, existing, nil, nil)
	rec = e.doReq(t, sa, http.MethodPost, "/api/v1/role-bindings", map[string]any{"subject_type": "user", "subject_id": target, "role_id": existing}, nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), bid.String()) {
		t.Fatalf("binding conflict: %d %s", rec.Code, rec.Body.String())
	}
}
