package iam_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// lastEntry is the last spy entry of action on target.
func (e *iamEnv) lastEntry(action string, target uuid.UUID) (module.AuditEntry, bool) {
	e.audit.mu.Lock()
	defer e.audit.mu.Unlock()
	for i := len(e.audit.entries) - 1; i >= 0; i-- {
		if en := e.audit.entries[i]; en.Action == action && en.TargetID == target {
			return en, true
		}
	}
	return module.AuditEntry{}, false
}

// COMPLIANCE v5 gap #2 (SEC-27) through the admin API: an invitation binding super_admin marks user.invited
// grants_super_admin (counted as rbac.super_admin_granted; it writes no role_binding.created); a plain invitation
// does not. Adding a member to a group holding super_admin (POST /groups/{id}/members, :batchAdd, invitation
// group_ids) stays refused for everyone (SECREV H3), so it writes no group.member_added; the batch refusal is audited
// as authz.permission_denied (gap #1). The marking of group.member_added itself is TestN_2_AddGroupMemberInMarks.
func TestN_2_InviteAndSuperGroupAdminAPI(t *testing.T) {
	e := setupIAM(t)
	root := &module.Actor{SubjectType: "user", ID: e.createUser(t, "N2Root", true), Super: true}
	gSuper, gPlain := e.newGroup(t, "n2super"), e.newGroup(t, "n2plain")
	e.bind(t, "group", gSuper, e.roleID(t, rbac.RoleSuperAdmin), nil)
	u1 := e.createUser(t, "N2U1", false)
	e.authOps.elevated = true // super_admin invitations need a step-up session
	e.audit.takeDenied()

	if rec := e.doReq(t, root, http.MethodPost, "/api/v1/groups/"+gSuper.String()+"/members", map[string]any{"user_id": u1}, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("add to super group: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, root, http.MethodPost, "/api/v1/groups/"+gSuper.String()+"/members:batchAdd", map[string]any{"ids": []uuid.UUID{u1}}, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("batchAdd to super group: %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := e.lastEntry("group.member_added", gSuper); ok {
		t.Fatal("refused adds must not be audited as added")
	}
	if d := e.audit.takeDenied(); len(d) != 2 || d[1].BatchID == uuid.Nil || d[1].TargetID != u1 {
		t.Fatalf("denials (single + batch): %+v", d)
	}

	invite := func(body map[string]any) (int, uuid.UUID) {
		t.Helper()
		body["email"], body["name"] = fmt.Sprintf("n2-%s@test.local", uuid.NewString()[:8]), "N2"
		rec := e.doReq(t, root, http.MethodPost, "/api/v1/users", body, nil)
		if rec.Code != 201 {
			return rec.Code, uuid.Nil
		}
		id, _ := uuid.Parse(j1Body(t, rec)["id"].(string))
		return rec.Code, id
	}
	if code, _ := invite(map[string]any{"group_ids": []uuid.UUID{gSuper}}); code != http.StatusForbidden {
		t.Fatalf("invite into super group: %d", code)
	}
	for name, c := range map[string]struct {
		body map[string]any
		want any
	}{
		"with super_admin": {map[string]any{"role_bindings": []map[string]any{{"role_id": e.roleID(t, rbac.RoleSuperAdmin)}}}, true},
		"into plain group": {map[string]any{"group_ids": []uuid.UUID{gPlain}}, nil},
		"nothing":          {map[string]any{}, nil},
	} {
		code, id := invite(c.body)
		if code != 201 {
			t.Fatalf("%s: %d", name, code)
		}
		if en, ok := e.lastEntry("user.invited", id); !ok || en.Changes["grants_super_admin"] != c.want {
			t.Errorf("%s: %+v", name, en)
		}
	}
}
