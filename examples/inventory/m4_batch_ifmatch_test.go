package inventory_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/testkit"
)

// Gap #4 (A54, spec 5.1): :batchUpdate/:batchDelete change existing resources, so they take items [{id, version}]
// compared like PATCH's If-Match: bare ids are 428, a stale version fails that resource with precondition_failed
// and rolls the batch back, and the version is compared only after resource:write on the resource's scope.
func TestM_4_InventoryBatchVersions(t *testing.T) {
	custA, custB := uuid.New(), uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	a1 := admin.create("m4-a1", map[string]any{"scope_id": custA.String()}).json()["id"].(string)
	a2 := admin.create("m4-a2", map[string]any{"scope_id": custA.String()}).json()["id"].(string)
	b1 := admin.create("m4-b1", map[string]any{"scope_id": custB.String()}).json()["id"].(string)

	if w := admin.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"ids": []string{a1}, "labels": map[string]any{"x": "y"}}); w.Code != http.StatusPreconditionRequired || w.problemCode() != "if_match_required" {
		t.Fatalf("ids: %d %s", w.Code, w.Body.String())
	}

	items := admin.items(a1, a2, b1)
	// a2 changes after the list was read (PATCH with its ETag bumps the version).
	get := admin.do("GET", "/api/v1/resources/"+a2, "", nil, nil)
	if w := admin.do("PATCH", "/api/v1/resources/"+a2, "application/merge-patch+json", map[string]string{"If-Match": get.Header().Get("ETag")},
		map[string]any{"labels": map[string]any{"owner": "ops"}}); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	if _, err := admin.pool.Exec(t.Context(), `UPDATE inventory.resources SET version = version + 1 WHERE id = $1`, b1); err != nil {
		t.Fatal(err)
	}
	scoped := newEnv2(t, admin, testkit.AllowScopes(custA))
	w := scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"items": items, "labels": map[string]any{"tier": "gold"}})
	errs := batchErrors(w)
	if w.Code != http.StatusUnprocessableEntity || len(errs) != 2 || errs[a2] != "precondition_failed" || errs[b1] != "permission_denied" {
		t.Fatalf("stale + foreign: %d %s", w.Code, w.Body.String())
	}
	if n := admin.count(`SELECT count(*) FROM inventory.resources WHERE labels ? 'tier'`); n != 0 {
		t.Fatalf("all_or_nothing: %d resources changed", n)
	}
	// Re-read (the client's "reload, then retry") and the batch commits; each version moves on.
	w = scoped.do("POST", "/api/v1/resources:batchUpdate", "", nil, map[string]any{"items": admin.items(a1, a2), "labels": map[string]any{"tier": "gold"}})
	if w.Code != 200 || w.json()["succeeded"] != float64(2) {
		t.Fatalf("fresh: %d %s", w.Code, w.Body.String())
	}
	if w := admin.do("POST", "/api/v1/resources:batchDelete", "", nil, map[string]any{"items": items[:1]}); w.Code != 422 || batchErrors(w)[a1] != "precondition_failed" {
		t.Fatalf("delete with the old version: %d %s", w.Code, w.Body.String())
	}
}
