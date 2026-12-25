package iam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// EXT4 #4b: core.groups.source (manual | idp | scim) is returned read-only; the migration backfills groups SCIM
// created earlier (scim.group_created audit event) to scim.
func TestN6_4b_GroupSource(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	adminID := e.createUser(t, "N6SrcAdmin", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	manual, scim := e.newGroup(t, "n6manual"), e.newGroup(t, "n6scim")
	if _, err := e.pool.Exec(ctx, `UPDATE core.groups SET source='manual' WHERE id=$1`, scim); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.audit_events(id, actor_type, action, target_type, target_id)
		VALUES ($1, 'system', 'scim.group_created', 'group', $2)`, uuid.New(), scim); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../migrations/core/202612161300_groups_source.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := string(b)
	up = up[strings.Index(up, "-- +goose Up")+12 : strings.Index(up, "-- +goose Down")]
	if _, err := e.pool.Exec(ctx, up); err != nil { // idempotent: ADD COLUMN IF NOT EXISTS + backfill
		t.Fatal(err)
	}
	src := func(id uuid.UUID) string {
		rec := e.doReq(t, admin, http.MethodGet, "/api/v1/groups/"+id.String(), nil, nil)
		var g struct{ Source string }
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &g) != nil {
			t.Fatalf("get group: %d %s", rec.Code, rec.Body.String())
		}
		return g.Source
	}
	if got := src(manual); got != "manual" {
		t.Fatalf("manual group source %q", got)
	}
	if got := src(scim); got != "scim" {
		t.Fatalf("backfilled scim group source %q", got)
	}
	rec := e.doReq(t, admin, http.MethodGet, "/api/v1/groups?q=n6scim", nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"source":"scim"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	// read-only: PATCH with source is rejected by the request schema (read_only_field) or ignored, never applied.
	e.doReq(t, admin, http.MethodPatch, "/api/v1/groups/"+manual.String(), map[string]any{"source": "scim"}, e.ifm(t, "groups", manual))
	if got := src(manual); got != "manual" {
		t.Fatalf("source changed by PATCH: %q", got)
	}
}
