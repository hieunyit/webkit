package backend_test

import (
	"net/http"
	"testing"

	"github.com/hieunyit/webkit/go/testkit"

	"github.com/hieunyit/webkit/plugins/_dxfix/backend"
)

// newEnv runs the plugin on WEBKIT_TEST_DB (skipped when unset): core audit, the plugin schema freshly migrated, and
// every response checked against api/dxfix.openapi.yaml.
func newEnv(t *testing.T, perms ...string) *testkit.Env {
	return testkit.NewWithDBContract(t, testkit.Allow(perms...), "../api/dxfix.openapi.yaml", backend.New())
}

func etagOf(t *testing.T, r testkit.Resp) string {
	t.Helper()
	tag := r.Header().Get("ETag")
	if tag == "" {
		t.Fatalf("no ETag: %d %s", r.Code, r.Body)
	}
	return tag
}

func TestCRUD(t *testing.T) {
	e := newEnv(t, "dxfix:read", "dxfix:write")
	attrs := map[string]any{}

	created := e.Do("POST", "/api/v1/dxfix", map[string]any{"name": "  First  ", "attributes": attrs})
	if created.Code != http.StatusCreated || created.Header().Get("Location") == "" || created.JSON()["name"] != "First" {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	id, _ := created.JSON()["id"].(string)
	if created.JSON()["owner_id"] != e.Actor.String() {
		t.Fatalf("owner_id %v, want the actor %s", created.JSON()["owner_id"], e.Actor)
	}
	path := "/api/v1/dxfix/" + id
	tag := etagOf(t, created)

	if r := e.Do("GET", path, nil); r.Code != http.StatusOK || etagOf(t, r) != tag {
		t.Fatalf("get: %d %s", r.Code, r.Body)
	}
	if r := e.Do("GET", path, nil, testkit.Header("If-None-Match", tag)); r.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", r.Code)
	}
	list := e.Do("GET", "/api/v1/dxfix?q=fir&status=active&include_total=true&order_by=name", nil)
	if list.Code != http.StatusOK || list.JSON()["total_size"] != float64(1) {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	if r := e.Do("GET", "/api/v1/dxfix?status=archived&include_total=true", nil); r.JSON()["total_size"] != float64(0) {
		t.Fatalf("status filter: %s", r.Body)
	}

	patch := testkit.ContentType("application/merge-patch+json")
	if r := e.Do("PATCH", path, map[string]any{"name": "Second"}, patch); r.Code != http.StatusPreconditionRequired {
		t.Fatalf("PATCH without If-Match: %d", r.Code)
	}
	if r := e.Do("PATCH", path, map[string]any{"name": "Second"}, patch, testkit.Header("If-Match", `"v999"`)); r.Code != http.StatusPreconditionFailed {
		t.Fatalf("PATCH with a stale If-Match: %d", r.Code)
	}
	updated := e.Do("PATCH", path, map[string]any{"name": "Second", "status": "archived"}, patch, testkit.Header("If-Match", tag))
	if updated.Code != http.StatusOK || updated.JSON()["name"] != "Second" || updated.JSON()["version"] != float64(2) {
		t.Fatalf("patch: %d %s", updated.Code, updated.Body)
	}
	tag = etagOf(t, updated)
	if r := e.Do("PATCH", path, map[string]any{"attributes": map[string]any{"no_such_field": 1}}, patch, testkit.Header("If-Match", tag)); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown attribute: %d %s", r.Code, r.Body)
	}

	if r := e.Do("DELETE", path, nil); r.Code != http.StatusPreconditionRequired {
		t.Fatalf("DELETE without If-Match: %d", r.Code)
	}
	if r := e.Do("DELETE", path, nil, testkit.Header("If-Match", tag)); r.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", r.Code, r.Body)
	}
	if r := e.Do("GET", path, nil); r.Code != http.StatusNotFound {
		t.Fatalf("get after delete: %d", r.Code)
	}
}

func TestCreateValidation(t *testing.T) {
	e := newEnv(t, "dxfix:read", "dxfix:write")
	if r := e.Do("POST", "/api/v1/dxfix", map[string]any{"name": "", "attributes": map[string]any{}}); r.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty name: %d %s", r.Code, r.Body)
	}
}

func TestPermissions(t *testing.T) {
	e := newEnv(t, "dxfix:read")
	if r := e.Do("POST", "/api/v1/dxfix", map[string]any{"name": "x", "attributes": map[string]any{}}); r.Code != http.StatusForbidden {
		t.Fatalf("create without dxfix:write: %d", r.Code)
	}
	if r := newEnv(t).Do("GET", "/api/v1/dxfix", nil); r.Code != http.StatusForbidden {
		t.Fatalf("list without dxfix:read: %d", r.Code)
	}
}
