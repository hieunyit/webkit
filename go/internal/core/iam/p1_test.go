package iam_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// TestP_P3b_BatchInviteBatched: :batchInvite checks existence with one query and inserts in bulk (P3b) yet keeps
// per-item errors, all-or-nothing, request order, group memberships, role bindings, invitations and one audit per user.
func TestP_P3b_BatchInviteBatched(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	adminID := e.createUser(t, "Admin", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	gid := uuid.New()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.groups(id, name) VALUES($1,$2)`, gid, "GrpP3b-"+gid.String()[:8]); err != nil {
		t.Fatal(err)
	}
	viewer := e.roleID(t, rbac.RoleViewer)
	tag := uuid.NewString()[:8]
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.users WHERE email LIKE $1`, "p3b-%-"+tag+"@test.local")
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, gid)
	})
	email := func(i int) string { return fmt.Sprintf("p3b-%03d-%s@test.local", i, tag) }

	// an existing user (mixed case in the request) and an in-batch duplicate: per-item errors, nothing created
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.users(email,name,status) VALUES($1,'Existing','active')`, email(999)); err != nil {
		t.Fatal(err)
	}
	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/users:batchInvite", map[string]any{"items": []map[string]any{
		{"email": email(1), "name": "One"},
		{"email": strings.ToUpper(email(999)), "name": "Exists"},
		{"email": email(1), "name": "Dup"},
	}}, nil)
	if rec.Code != 422 {
		t.Fatalf("want 422, got %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"/items/1/email"`, "Email already exists", `"/items/2/email"`, "Duplicate email in the batch"} {
		if !strings.Contains(body, want) {
			t.Errorf("422 body lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, `"/items/0/email"`) {
		t.Errorf("item 0 is valid: %s", body)
	}
	var n int
	_ = e.pool.QueryRow(ctx, `SELECT count(*) FROM core.users WHERE email LIKE $1 AND name<>'Existing'`, "p3b-%-"+tag+"@test.local").Scan(&n)
	if n != 0 {
		t.Fatalf("all-or-nothing: %d users created", n)
	}

	// 200 valid items (spec maximum)
	before := e.audit.count("user.invited")
	items := make([]map[string]any, 200)
	for i := range items {
		items[i] = map[string]any{"email": email(i), "name": fmt.Sprintf("P3b %d", i), "group_ids": []uuid.UUID{gid},
			"role_bindings": []map[string]any{{"role_id": viewer}}}
	}
	rec = e.doReq(t, admin, http.MethodPost, "/api/v1/users:batchInvite", map[string]any{"items": items}, nil)
	if rec.Code != 201 {
		t.Fatalf("batchInvite: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			ID     uuid.UUID `json:"id"`
			Email  string    `json:"email"`
			Status string    `json:"status"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 200 {
		t.Fatalf("items %d", len(out.Items))
	}
	for i, u := range out.Items {
		if u.Email != email(i) || u.Status != "invited" {
			t.Fatalf("item %d: %+v (request order must be kept)", i, u)
		}
	}
	var members, binds, invites int
	_ = e.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM core.group_members gm JOIN core.users u ON u.id=gm.user_id WHERE gm.group_id=$1 AND u.email LIKE $2),
		(SELECT count(*) FROM core.role_bindings rb JOIN core.users u ON u.id=rb.subject_id WHERE rb.role_id=$3 AND u.email LIKE $2),
		(SELECT count(*) FROM core.invitations i JOIN core.users u ON u.id=i.user_id WHERE i.used_at IS NULL AND i.revoked_at IS NULL AND u.email LIKE $2)`,
		gid, "p3b-%-"+tag+"@test.local", viewer).Scan(&members, &binds, &invites)
	if members != 200 || binds != 200 || invites != 200 {
		t.Fatalf("members=%d bindings=%d invitations=%d, want 200 each", members, binds, invites)
	}
	if got := e.audit.count("user.invited") - before; got != 200 {
		t.Fatalf("user.invited audits %d, want 200", got)
	}
}
