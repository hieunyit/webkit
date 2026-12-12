package iam_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// customRole inserts a role holding exactly perms and returns its id.
func (e *iamEnv) customRole(t *testing.T, name string, perms ...string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.roles(id, code, name) VALUES($1, NULL, $2)`, id, name+"-"+id.String()[:6]); err != nil {
		t.Fatalf("role: %v", err)
	}
	for _, p := range perms {
		if _, err := e.pool.Exec(ctx, `INSERT INTO core.role_permissions(role_id, permission_code) VALUES($1,$2)`, id, p); err != nil {
			t.Fatalf("role perm %s: %v", p, err)
		}
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE role_id=$1`, id)
		_, _ = e.pool.Exec(ctx, `DELETE FROM core.roles WHERE id=$1`, id)
	})
	return id
}

func (e *iamEnv) newGroup(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO core.groups(id, name) VALUES($1,$2)`, id, name+"-"+id.String()[:6]); err != nil {
		t.Fatalf("group: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, id)
	})
	return id
}

// SECREV H3: group:manage (and user:manage for invitations) cannot be used to reach roles the caller does not hold.
func TestSECREV_H3_GroupMembershipAntiEscalation(t *testing.T) {
	e := setupIAM(t)
	superID := e.createUser(t, "H3Super", true)
	super := &module.Actor{SubjectType: "user", ID: superID, Super: true}
	mgrID := e.createUser(t, "H3Mgr", false)
	mgr := &module.Actor{SubjectType: "user", ID: mgrID}
	e.bind(t, "user", mgrID, e.customRole(t, "gm", "group:manage", "user:manage"), nil)
	victim := e.createUser(t, "H3Victim", false)

	adminsGroup := e.newGroup(t, "admins") // bound globally to a role the manager does not hold
	e.bind(t, "group", adminsGroup, e.roleID(t, rbac.RoleOwner), nil)
	plainGroup := e.newGroup(t, "plain") // no bindings
	scoped := e.newGroup(t, "scoped")    // bound to a role holding group:manage + member:manage... at a scope
	sc := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA}
	e.bind(t, "group", scoped, e.customRole(t, "res", "resource:read"), sc)

	add := func(a *module.Actor, g, u uuid.UUID) *http.Response {
		rec := e.doReq(t, a, http.MethodPost, "/api/v1/groups/"+g.String()+"/members", map[string]any{"user_id": u}, nil)
		return rec.Result()
	}
	// self-add to a bound group, and adding someone else to a group whose roles the caller lacks: both refused
	if r := add(mgr, adminsGroup, mgrID); r.StatusCode != 403 && r.StatusCode != 409 && r.StatusCode != 422 {
		t.Errorf("self-add to privileged group: %d", r.StatusCode)
	}
	if r := add(mgr, adminsGroup, victim); r.StatusCode != 403 {
		t.Errorf("add other to privileged group: %d want 403", r.StatusCode)
	}
	var n int
	_ = e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.group_members WHERE group_id=$1`, adminsGroup).Scan(&n)
	if n != 0 {
		t.Fatalf("privileged group gained %d members", n)
	}
	// scoped group: the manager lacks member:manage and resource:read at that scope
	if r := add(mgr, scoped, victim); r.StatusCode != 403 {
		t.Errorf("scoped group without scope permissions: %d want 403", r.StatusCode)
	}
	// once the caller holds member:manage and resource:read at that scope, it may
	e.bind(t, "user", mgrID, e.customRole(t, "sc", "member:manage", "resource:read"), sc)
	if r := add(mgr, scoped, victim); r.StatusCode != 201 {
		t.Errorf("scoped group with scope permissions: %d want 201", r.StatusCode)
	}
	// a group with no binding stays open to group:manage; self-add there is harmless
	if r := add(mgr, plainGroup, victim); r.StatusCode != 201 {
		t.Errorf("plain group: %d want 201", r.StatusCode)
	}
	// a super admin may add to the privileged group
	if r := add(super, adminsGroup, victim); r.StatusCode != 201 {
		t.Errorf("super admin add: %d want 201", r.StatusCode)
	}

	// invitations: group_ids go through the same check and need group:manage
	inv := func(a *module.Actor, gids ...uuid.UUID) int {
		body := map[string]any{"email": "h3-" + uuid.NewString()[:8] + "@test.local", "name": "Invitee"}
		if len(gids) > 0 { // group_ids is not nullable in the spec: omit it instead of sending null
			body["group_ids"] = gids
		}
		return e.doReq(t, a, http.MethodPost, "/api/v1/users", body, nil).Code
	}
	cleanup := func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.group_members WHERE user_id IN (SELECT id FROM core.users WHERE name='Invitee')`)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.invitations WHERE user_id IN (SELECT id FROM core.users WHERE name='Invitee')`)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.users WHERE name='Invitee'`)
	}
	t.Cleanup(cleanup)
	if c := inv(mgr, adminsGroup); c != 403 {
		t.Errorf("invite into privileged group: %d want 403", c)
	}
	if c := inv(mgr, plainGroup); c != 201 {
		t.Errorf("invite into plain group: %d want 201", c)
	}
	userOnly := &module.Actor{SubjectType: "user", ID: e.createUser(t, "H3UserOnly", false)}
	e.bind(t, "user", userOnly.ID, e.customRole(t, "uo", "user:manage"), nil)
	if c := inv(userOnly, plainGroup); c != 403 {
		t.Errorf("user:manage without group:manage invites with group_ids: %d want 403", c)
	}
	if c := inv(userOnly); c != 201 {
		t.Errorf("user:manage invite without groups still works: %d want 201", c)
	}
	if c := inv(super, adminsGroup); c != 201 {
		t.Errorf("super admin invite into privileged group: %d want 201", c)
	}
}

// SECREV L2: changing the term of a binding re-runs the escalation loop, also for group bindings the caller belongs to.
func TestSECREV_L2_PatchBindingAntiEscalation(t *testing.T) {
	e := setupIAM(t)
	mgrID := e.createUser(t, "L2Mgr", false)
	mgr := &module.Actor{SubjectType: "user", ID: mgrID}
	e.bind(t, "user", mgrID, e.customRole(t, "mm", "member:manage"), nil)
	grp := e.newGroup(t, "l2")
	b := e.bind(t, "group", grp, e.roleID(t, rbac.RoleOwner), nil)
	rec := e.doReq(t, mgr, http.MethodPatch, "/api/v1/role-bindings/"+b.String(), map[string]any{"expires_at": nil}, e.ifm(t, "role_bindings", b))
	if rec.Code != 403 {
		t.Fatalf("PATCH of a binding carrying permissions the caller lacks: %d %s", rec.Code, rec.Body.String())
	}
}

// Router AnyScope: routes of role-bindings, service-accounts and group members refuse an actor holding the
// permission nowhere, and still admit a holder on one scope only (the handler then checks the exact scope).
func TestSECREV_AnyScope_RoleBindingsServiceAccountsMembers(t *testing.T) {
	e := setupIAM(t)
	nobodyID := e.createUser(t, "AnyNobody", false)
	nobody := &module.Actor{SubjectType: "user", ID: nobodyID}
	scopedID := e.createUser(t, "AnyScoped", false)
	scoped := &module.Actor{SubjectType: "user", ID: scopedID}
	sc := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA}
	e.bind(t, "user", scopedID, e.customRole(t, "anyscope", "member:manage"), sc)
	grp := e.newGroup(t, "anyscope")

	paths := []string{"/api/v1/role-bindings", "/api/v1/service-accounts", "/api/v1/groups/" + grp.String() + "/members"}
	for _, p := range paths {
		if rec := e.doReq(t, nobody, http.MethodGet, p, nil, nil); rec.Code != 403 {
			t.Errorf("GET %s as a user with no permission: %d want 403", p, rec.Code)
		}
	}
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/role-bindings"}, {"POST", "/api/v1/service-accounts"},
		{"PATCH", "/api/v1/role-bindings/" + uuid.NewString()}, {"DELETE", "/api/v1/role-bindings/" + uuid.NewString()},
		{"GET", "/api/v1/service-accounts/" + uuid.NewString()}, {"GET", "/api/v1/service-accounts/" + uuid.NewString() + "/tokens"},
	} {
		if rec := e.doReq(t, nobody, c.method, c.path, map[string]any{}, nil); rec.Code != 403 {
			t.Errorf("%s %s as a user with no permission: %d want 403", c.method, c.path, rec.Code)
		}
	}
	// scoped member:manage holder passes the router and reaches the handler
	for _, p := range paths[:2] {
		if rec := e.doReq(t, scoped, http.MethodGet, p, nil, nil); rec.Code != 200 {
			t.Errorf("GET %s as a scoped member:manage holder: %d want 200 (%s)", p, rec.Code, rec.Body.String())
		}
	}
	// group members: the handler admits member:manage at the scopes the group is bound to; unbound group needs global
	if rec := e.doReq(t, scoped, http.MethodGet, paths[2], nil, nil); rec.Code == 200 {
		t.Errorf("scoped member:manage must not read the members of an unbound group")
	}
	e.bind(t, "group", grp, e.customRole(t, "resr", "resource:read"), sc)
	if rec := e.doReq(t, scoped, http.MethodGet, paths[2], nil, nil); rec.Code != 200 {
		t.Errorf("members of a group bound inside the caller's scope: %d want 200 (%s)", rec.Code, rec.Body.String())
	}
}
