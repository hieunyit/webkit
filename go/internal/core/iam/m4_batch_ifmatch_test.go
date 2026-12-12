package iam_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// Gap #4 (A54, spec 5.1 "changing an existing object MUST send If-Match"): the bulk actions that change existing
// objects take items [{id, version}] and compare each version on the locked row.

func (e *iamEnv) bumpVersion(t *testing.T, table string, id uuid.UUID) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `UPDATE core.`+table+` SET version = version + 1 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
}

// ids, filter, or an item without version is 428 if_match_required for the whole request; nothing changes.
func TestM_4_UsersBatchRequiresVersions(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "M4Mgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "m4um", "user:manage"), nil)
	actor := &module.Actor{SubjectType: "user", ID: mgr}
	u1, u2 := e.createUser(t, "M4U1", false), e.createUser(t, "M4U2", false)

	items := e.items(t, "users", u1, u2)
	delete(items[1], "version")
	for name, body := range map[string]map[string]any{
		"ids":             {"ids": []uuid.UUID{u1, u2}, "reason": "x"},
		"filter":          {"filter": map[string]any{"q": "M4U"}, "reason": "x"},
		"missing version": {"items": items, "reason": "x"},
	} {
		rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchDisable", body, nil)
		if rec.Code != http.StatusPreconditionRequired || j1Body(t, rec)["code"] != "if_match_required" {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if e.userStatus(t, u1) != "active" || e.userStatus(t, u2) != "active" {
		t.Fatal("428 must change nothing")
	}
	// Malformed items are 422 validation_failed (duplicate id, version < 1).
	dup := []map[string]any{{"id": u1, "version": 1}, {"id": u1, "version": 1}}
	for _, it := range [][]map[string]any{dup, {{"id": u1, "version": 0}}} {
		if rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchEnable", map[string]any{"items": it}, nil); rec.Code != 422 || j1Body(t, rec)["code"] != "validation_failed" {
			t.Errorf("items %v: %d %s", it, rec.Code, rec.Body.String())
		}
	}
}

// all_or_nothing: a stale version fails that user with precondition_failed and rolls the batch back; with the
// current versions the batch commits.
func TestM_4_UsersBatchStaleVersionRollsBack(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "M4SMgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "m4sum", "user:manage"), nil)
	actor := &module.Actor{SubjectType: "user", ID: mgr}
	u1, u2 := e.createUser(t, "M4S1", false), e.createUser(t, "M4S2", false)

	items := e.items(t, "users", u1, u2)
	e.bumpVersion(t, "users", u2) // someone changed u2 after the list was read
	rec := e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchDisable", map[string]any{"items": items, "reason": "offboarding"}, nil)
	if rec.Code != 422 || j1Body(t, rec)["code"] != "batch_failed" {
		t.Fatalf("stale: %d %s", rec.Code, rec.Body.String())
	}
	if errs := j1Errors(t, rec); len(errs) != 1 || errs[u2] != "precondition_failed" {
		t.Fatalf("errors[]: %v", errs)
	}
	if e.userStatus(t, u1) != "active" {
		t.Fatal("all_or_nothing: u1 must stay active")
	}
	rec = e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchDisable", map[string]any{"items": e.items(t, "users", u1, u2), "reason": "offboarding"}, nil)
	if rec.Code != 200 || e.userStatus(t, u1) != "disabled" || e.userStatus(t, u2) != "disabled" {
		t.Fatalf("fresh versions: %d %s", rec.Code, rec.Body.String())
	}
	// The versions moved on: replaying the old items is stale for both.
	rec = e.doReq(t, actor, http.MethodPost, "/api/v1/users:batchEnable", map[string]any{"items": items}, nil)
	if errs := j1Errors(t, rec); rec.Code != 422 || errs[u1] != "precondition_failed" {
		t.Fatalf("replayed versions: %d %s", rec.Code, rec.Body.String())
	}
}

// per_item: a stale user fails on its own, the others commit.
func TestM_4_ResendInvitationPerItemStale(t *testing.T) {
	e := setupIAM(t)
	mgr := e.createUser(t, "M4RMgr", false)
	e.bind(t, "user", mgr, e.customRole(t, "m4rum", "user:manage"), nil)
	a, b := e.createUser(t, "M4Ra", false), e.createUser(t, "M4Rb", false)
	if _, err := e.pool.Exec(context.Background(), `UPDATE core.users SET status='invited' WHERE id = ANY($1)`, []uuid.UUID{a, b}); err != nil {
		t.Fatal(err)
	}
	items := e.items(t, "users", a, b)
	e.bumpVersion(t, "users", b)
	rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: mgr}, http.MethodPost, "/api/v1/users:batchResendInvitation", map[string]any{"items": items}, nil)
	body := j1Body(t, rec)
	if rec.Code != 200 || body["succeeded"] != float64(1) || body["failed"] != float64(1) {
		t.Fatalf("per_item: %d %s", rec.Code, rec.Body.String())
	}
	if errs := j1Errors(t, rec); errs[b] != "precondition_failed" {
		t.Fatalf("results: %v", errs)
	}
}

// Role bindings: the version is compared after member:manage on the binding's scope, so a stale version on a
// binding the caller may not manage is still permission_denied (no oracle), and on its own scope precondition_failed.
func TestM_4_RoleBindingsStaleAfterAuthz(t *testing.T) {
	e := setupIAM(t)
	scA := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custA}
	scB := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: e.custB}
	mm := e.createUser(t, "M4MM", false)
	e.bind(t, "user", mm, e.customRole(t, "m4mm", "member:manage"), scA)
	target := e.createUser(t, "M4Target", false)
	viewer := e.customRole(t, "m4view", "resource:read")
	bA, bB := e.bind(t, "user", target, viewer, scA), e.bind(t, "user", target, viewer, scB)
	actor := &module.Actor{SubjectType: "user", ID: mm}

	items := e.items(t, "role_bindings", bA, bB)
	e.bumpVersion(t, "role_bindings", bA)
	e.bumpVersion(t, "role_bindings", bB)
	rec := e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings:batchDelete", map[string]any{"items": items}, nil)
	errs := j1Errors(t, rec)
	if rec.Code != 422 || errs[bA] != "precondition_failed" || errs[bB] != "permission_denied" {
		t.Fatalf("stale: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings:batchDelete", map[string]any{"ids": []uuid.UUID{bA}}, nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("ids: %d", rec.Code)
	}
	if rec := e.doReq(t, actor, http.MethodPost, "/api/v1/role-bindings:batchDelete", map[string]any{"items": e.items(t, "role_bindings", bA)}, nil); rec.Code != 200 {
		t.Fatalf("fresh: %d %s", rec.Code, rec.Body.String())
	}
}

// :batchRemove takes the group's If-Match like DELETE /groups/{id}/members/{user_id}: 428 without, 412 stale.
// :batchAdd creates memberships and keeps ids without If-Match.
func TestM_4_GroupBatchRemoveIfMatch(t *testing.T) {
	e := setupIAM(t)
	gm := e.createUser(t, "M4GM", true)
	g := e.newGroup(t, "m4g")
	m1 := e.createUser(t, "M4M1", false)
	actor := &module.Actor{SubjectType: "user", ID: gm, Super: true}
	path := "/api/v1/groups/" + g.String() + "/members"
	if rec := e.doReq(t, actor, http.MethodPost, path+":batchAdd", map[string]any{"ids": []uuid.UUID{m1}}, nil); rec.Code != 200 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body.String())
	}
	body := map[string]any{"ids": []uuid.UUID{m1}}
	if rec := e.doReq(t, actor, http.MethodPost, path+":batchRemove", body, nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("no If-Match: %d %s", rec.Code, rec.Body.String())
	}
	stale := e.ifm(t, "groups", g)
	e.bumpVersion(t, "groups", g)
	if rec := e.doReq(t, actor, http.MethodPost, path+":batchRemove", body, stale); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale If-Match: %d %s", rec.Code, rec.Body.String())
	}
	if rec := e.doReq(t, actor, http.MethodPost, path+":batchRemove", body, e.ifm(t, "groups", g)); rec.Code != 200 {
		t.Fatalf("fresh If-Match: %d %s", rec.Code, rec.Body.String())
	}
}
