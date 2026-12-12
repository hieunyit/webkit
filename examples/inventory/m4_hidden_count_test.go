package inventory_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/testkit"
)

// M4 (gap #7, RBAC-06/SEC-09): GET /resources?include_hidden_count=true for an actor scoped to customer A returns the
// rows of A and counts the matching rows outside (customer B, unscoped) without naming them; filters narrow the
// count too; a system-wide reader gets 0; without the parameter no count is computed.
func TestM_7_InventoryHiddenCount(t *testing.T) {
	custA, custB := uuid.New(), uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	tag := "m7" + uuid.NewString()[:6]
	seed := []struct {
		name  string
		scope *uuid.UUID
		kind  string
	}{
		{tag + "-a1", &custA, "server"}, {tag + "-a2", &custA, "database"},
		{tag + "-b1", &custB, "server"}, {tag + "-b2", &custB, "database"}, {tag + "-free", nil, "server"},
	}
	ids := map[string]string{}
	for _, s := range seed {
		extra := map[string]any{"kind": s.kind}
		if s.scope != nil {
			extra["scope_id"] = s.scope.String()
		}
		w := admin.create(s.name, extra)
		if w.Code != 201 {
			t.Fatalf("seed %s: %d %s", s.name, w.Code, w.Body.String())
		}
		ids[s.name] = w.json()["id"].(string)
	}

	scoped := newEnv2(t, admin, testkit.AllowScopes(custA))
	list := func(e *env, q string) (items []any, hidden any, body string) {
		t.Helper()
		w := e.do("GET", "/api/v1/resources?q="+tag+q, "", nil, nil)
		if w.Code != 200 {
			t.Fatalf("list %s: %d %s", q, w.Code, w.Body.String())
		}
		m := w.json()
		items, _ = m["items"].([]any)
		return items, m["hidden_count"], w.Body.String()
	}

	items, hidden, body := list(scoped, "&include_hidden_count=true")
	if len(items) != 2 || hidden != float64(3) {
		t.Fatalf("scoped: %d items, hidden_count %v: %s", len(items), hidden, body)
	}
	for _, n := range []string{tag + "-b1", tag + "-b2", tag + "-free"} {
		if strings.Contains(body, ids[n]) || strings.Contains(body, n) {
			t.Fatalf("hidden row %s leaked: %s", n, body)
		}
	}
	if strings.Contains(body, custB.String()) {
		t.Fatalf("hidden scope leaked: %s", body)
	}

	// Filters only narrow: kind=database matches a2 (visible) and b2 (hidden).
	items, hidden, body = list(scoped, "&kind=database&include_hidden_count=true&page_size=1")
	if len(items) != 1 || hidden != float64(1) {
		t.Fatalf("scoped + kind: %s", body)
	}
	// Later pages count the same (the page cursor is not part of the count).
	items, hidden, body = list(scoped, "&include_hidden_count=true&include_total=true")
	if len(items) != 2 || hidden != float64(3) || !strings.Contains(body, `"total_size":2`) {
		t.Fatalf("with total: %s", body)
	}

	// Opt-in: absent unless requested.
	if _, hidden, body = list(scoped, ""); hidden != nil {
		t.Fatalf("not requested: %s", body)
	}

	// System-wide reader (super admin equivalent): everything visible, hidden_count 0.
	reader := newEnv2(t, admin, global("resource:read"))
	if items, hidden, body = list(reader, "&include_hidden_count=true"); len(items) != 5 || hidden != float64(0) {
		t.Fatalf("global reader: %s", body)
	}
}
