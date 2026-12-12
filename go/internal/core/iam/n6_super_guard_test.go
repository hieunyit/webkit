package iam_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// EXT4 #1: the super admin guard sees super admins in any status (locked, invited) and through a super_admin group.
// An admin holding only user:manage gets 403 on disable, batchDisable, resetMfa and unlock of a locked super admin,
// and on revokeInvitation of an invited one; another active super admin may still act.
func TestN6_1_LockedSuperAdminGuarded(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	e.authOps.elevated = true
	mgrID := e.createUser(t, "N6Mgr", false)
	e.bind(t, "user", mgrID, e.customRole(t, "n6um", "user:manage"), nil)
	mgr := &module.Actor{SubjectType: "user", ID: mgrID}
	supID := e.createUser(t, "N6Sup", true)
	sup := &module.Actor{SubjectType: "user", ID: supID, Super: true}
	e.createUser(t, "N6Sup2", true) // so the guard's last-super-admin rule never fires here

	locked := e.createUser(t, "N6Locked", true)
	if _, err := e.pool.Exec(ctx, `UPDATE core.users SET status='locked' WHERE id=$1`, locked); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		path string
		body any
	}{
		{"/api/v1/users/" + locked.String() + ":disable", map[string]any{"reason": "x"}},
		{"/api/v1/users/" + locked.String() + ":resetMfa", map[string]any{"reason": "x"}},
		{"/api/v1/users/" + locked.String() + ":unlock", nil},
	} {
		if rec := e.doReq(t, mgr, http.MethodPost, c.path, c.body, e.ifm(t, "users", locked)); rec.Code != http.StatusForbidden {
			t.Fatalf("%s: %d %s", c.path, rec.Code, rec.Body.String())
		}
	}
	rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/users:batchDisable",
		map[string]any{"items": e.items(t, "users", locked), "reason": "x"}, nil)
	if rec.Code != http.StatusUnprocessableEntity || e.userStatus(t, locked) != "locked" {
		t.Fatalf("batchDisable: %d %s", rec.Code, rec.Body.String())
	}

	// Super admin only through a group (not flagged, no direct binding), locked: same guard.
	viaGroup := e.createUser(t, "N6ViaGroup", false)
	g := e.newGroup(t, "n6supers")
	e.bind(t, "group", g, e.roleID(t, rbac.RoleSuperAdmin), nil)
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.group_members(group_id,user_id,source) VALUES($1,$2,'manual')`, g, viaGroup); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE core.users SET status='locked' WHERE id=$1`, viaGroup); err != nil {
		t.Fatal(err)
	}
	if rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/users/"+viaGroup.String()+":unlock", nil, e.ifm(t, "users", viaGroup)); rec.Code != http.StatusForbidden {
		t.Fatalf("unlock via group: %d %s", rec.Code, rec.Body.String())
	}
	// ... and removing it from the super_admin group (a demotion) needs a super admin too.
	gm := e.createUser(t, "N6GM", false)
	e.bind(t, "user", gm, e.customRole(t, "n6gm", "group:manage"), nil)
	if rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: gm}, http.MethodDelete, "/api/v1/groups/"+g.String()+"/members/"+viaGroup.String(), nil, e.ifm(t, "groups", g)); rec.Code != http.StatusForbidden {
		t.Fatalf("remove from super group: %d %s", rec.Code, rec.Body.String())
	}

	// Invited super admin: revokeInvitation / resendInvitation are guarded.
	invited := e.createUser(t, "N6Invited", true)
	if _, err := e.pool.Exec(ctx, `UPDATE core.users SET status='invited' WHERE id=$1`, invited); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{":revokeInvitation", ":resendInvitation"} {
		if rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/users/"+invited.String()+op, nil, e.ifm(t, "users", invited)); rec.Code != http.StatusForbidden {
			t.Fatalf("%s: %d %s", op, rec.Code, rec.Body.String())
		}
	}

	// An active super admin still may unlock; a plain locked user stays unlockable by user:manage.
	if rec := e.doReq(t, sup, http.MethodPost, "/api/v1/users/"+locked.String()+":unlock", nil, e.ifm(t, "users", locked)); rec.Code != http.StatusOK {
		t.Fatalf("super unlock: %d %s", rec.Code, rec.Body.String())
	}
	plain := e.createUser(t, "N6Plain", false)
	if _, err := e.pool.Exec(ctx, `UPDATE core.users SET status='locked' WHERE id=$1`, plain); err != nil {
		t.Fatal(err)
	}
	if rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/users/"+plain.String()+":unlock", nil, e.ifm(t, "users", plain)); rec.Code != http.StatusOK {
		t.Fatalf("plain unlock: %d %s", rec.Code, rec.Body.String())
	}
}
