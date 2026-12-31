package iam_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// Deleting a group removes, in the same transaction, the bindings on plugin scopes backed by that group
// (core.machine_group_scopes), and audits each one. A binding on a scope kind that is not group-backed stays,
// even with the same id.
func TestGroupDeleteDropsGroupScopedBindings(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	adminID := e.createUser(t, "GsAdmin", true)
	userID := e.createUser(t, "GsUser", false)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}

	if _, err := e.pool.Exec(ctx, `INSERT INTO core.machine_group_scopes(plugin_id, scope_kind) VALUES ('gstest','gstest_group') ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.machine_group_scopes WHERE plugin_id='gstest'`)
	})

	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/groups", map[string]any{"name": "Gs-" + uuid.NewString()[:6]}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /groups: %d %s", rec.Code, rec.Body.String())
	}
	var g struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &g)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE scope_id=$1`, g.ID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, g.ID)
	})

	viewer := e.roleID(t, rbac.RoleViewer)
	scoped := e.bind(t, "user", userID, viewer, &module.ScopeRef{Module: "gstest", Kind: "gstest_group", ID: g.ID})
	other := e.bind(t, "user", userID, viewer, &module.ScopeRef{Module: "gstest", Kind: "gstest_other", ID: g.ID})

	rec = e.doReq(t, admin, http.MethodDelete, "/api/v1/groups/"+g.ID.String(), nil, e.ifm(t, "groups", g.ID))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE group: %d %s", rec.Code, rec.Body.String())
	}

	exists := func(id uuid.UUID) bool {
		var ok bool
		if err := e.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM core.role_bindings WHERE id=$1)`, id).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if exists(scoped) {
		t.Fatal("binding on the group-backed scope survived the group delete")
	}
	if !exists(other) {
		t.Fatal("binding on a scope kind that is not group-backed was deleted")
	}
	if e.audit.count("role_binding.deleted") == 0 {
		t.Fatal("deleted group-scoped binding was not audited")
	}
}
