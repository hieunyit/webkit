package iam_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// EXT4 #2: grants handed out indirectly are capped like POST /role-bindings: an invitation's role bindings and
// groups, and a group membership (POST, :batchAdd, PATCH), may not outlive the caller's own temporary grant.
func TestN6_2_IndirectGrantsCapped(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	mgrID := e.createUser(t, "N6CapMgr", false)
	exp := time.Now().Add(2 * time.Hour).UTC().Truncate(time.Second)
	mgrRole := e.customRole(t, "n6cap", "user:manage", "group:manage", "member:manage", "resource:read")
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id, expires_at) VALUES($1,'user',$2,$3,$4)`,
		uuid.New(), mgrID, mgrRole, exp); err != nil {
		t.Fatal(err)
	}
	mgr := &module.Actor{SubjectType: "user", ID: mgrID}
	viewer := e.customRole(t, "n6view", "resource:read")
	g := e.newGroup(t, "n6capg")
	e.bind(t, "group", g, viewer, nil)
	within := exp.Add(-time.Hour)
	email := func() string { return fmt.Sprintf("n6cap-%s@test.local", uuid.NewString()[:8]) }
	want422 := func(what string, code int, body, ptr string) {
		t.Helper()
		if code != http.StatusUnprocessableEntity || !strings.Contains(body, ptr) || !strings.Contains(body, "out_of_range") {
			t.Fatalf("%s: %d %s", what, code, body)
		}
	}

	// POST /users: groups and bindings (both permanent there) are refused; a plain invitation passes.
	rec := e.doReq(t, mgr, http.MethodPost, "/api/v1/users", map[string]any{"email": email(), "name": "A", "group_ids": []uuid.UUID{g}}, nil)
	want422("invite group", rec.Code, rec.Body.String(), "/group_ids/0")
	rec = e.doReq(t, mgr, http.MethodPost, "/api/v1/users", map[string]any{"email": email(), "name": "B",
		"role_bindings": []map[string]any{{"role_id": viewer}}}, nil)
	want422("invite binding", rec.Code, rec.Body.String(), "/role_bindings/0")
	rec = e.doReq(t, mgr, http.MethodPost, "/api/v1/users", map[string]any{"email": email(), "name": "C"}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("invite without grants: %d %s", rec.Code, rec.Body.String())
	}
	invited := uuid.MustParse(strings.Split(rec.Header().Get("Location"), "/users/")[1])
	t.Cleanup(func() { _, _ = e.pool.Exec(ctx, `DELETE FROM core.users WHERE id=$1`, invited) })

	// :batchInvite: same rule, per-item pointer.
	rec = e.doReq(t, mgr, http.MethodPost, "/api/v1/users:batchInvite", map[string]any{"items": []map[string]any{
		{"email": email(), "name": "D"},
		{"email": email(), "name": "E", "group_ids": []uuid.UUID{g}},
	}}, nil)
	want422("batchInvite", rec.Code, rec.Body.String(), "/items/1/group_ids/0")

	// Group membership: POST, :batchAdd, PATCH.
	m1, m2 := e.createUser(t, "N6CapM1", false), e.createUser(t, "N6CapM2", false)
	rec = e.doReq(t, mgr, http.MethodPost, "/api/v1/groups/"+g.String()+"/members", map[string]any{"user_id": m1}, e.ifm(t, "groups", g))
	want422("add member permanent", rec.Code, rec.Body.String(), "/expires_at")
	rec = e.doReq(t, mgr, http.MethodPost, "/api/v1/groups/"+g.String()+"/members:batchAdd",
		map[string]any{"ids": []uuid.UUID{m2}}, nil)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "out_of_range") {
		t.Fatalf("batchAdd permanent: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, mgr, http.MethodPost, "/api/v1/groups/"+g.String()+"/members", map[string]any{"user_id": m1, "expires_at": within}, e.ifm(t, "groups", g))
	if rec.Code != http.StatusCreated {
		t.Fatalf("add member within cap: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, mgr, http.MethodPatch, "/api/v1/groups/"+g.String()+"/members/"+m1.String(), map[string]any{"expires_at": nil}, e.ifm(t, "groups", g))
	want422("patch member permanent", rec.Code, rec.Body.String(), "/expires_at")
	t.Cleanup(func() { _, _ = e.pool.Exec(ctx, `DELETE FROM core.group_members WHERE group_id=$1`, g) })
}
