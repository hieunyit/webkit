package backend_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

// TestR_2_InventoryDataset: the reporting dataset inventory.resources counts only the customers where the actor
// holds resource:read (unscoped rows for system-wide readers only), never returns names or owners, and the exported
// view inventory_api.resources_summary exists with the documented columns.
func TestR_2_InventoryDataset(t *testing.T) {
	custA, custB := uuid.New(), uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	tag := "r2" + uuid.NewString()[:6]
	for i, sc := range []*uuid.UUID{&custA, &custA, &custB, nil} {
		extra := map[string]any{"kind": "server", "labels": map[string]string{"env": tag}}
		if sc != nil {
			extra["scope_id"] = sc.String()
		}
		if w := admin.create(tag+"-"+string(rune('a'+i)), extra); w.Code != 201 {
			t.Fatalf("seed: %d %s", w.Code, w.Body.String())
		}
	}
	var cols []string
	if err := admin.pool.QueryRow(context.Background(), `SELECT array_agg(column_name::text ORDER BY ordinal_position)
		FROM information_schema.columns WHERE table_schema = 'inventory_api' AND table_name = 'resources_summary'`).Scan(&cols); err != nil {
		t.Fatal(err)
	}
	if strings.Join(cols, ",") != "kind,status,env,scope_id,n" {
		t.Fatalf("exported view columns: %v", cols)
	}

	run := func(az testkit.Authz) (int, string) {
		app := webkit.New(&config.Config{}).UseCore(testkit.AuditCore(), testkit.ReportingCore()).Use(inventory.Module()).
			Middleware(contract.Middleware(t), func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					next.ServeHTTP(w, r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()})))
				})
			}).
			SetDeps(func(d *module.Deps) { d.DB, d.Tx, d.Authz = admin.pool, db.Tx{Pool: admin.pool}, az })
		if err := app.Build(context.Background()); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(map[string]any{"group_by": []string{"env"}, "filters": []map[string]any{{"field": "env", "values": []string{tag}}}})
		r := httptest.NewRequest(http.MethodPost, "/api/v1/datasets/inventory.resources:query", strings.NewReader(string(body)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	count := func(body string) float64 {
		var res struct{ Rows [][]any }
		_ = json.Unmarshal([]byte(body), &res)
		if len(res.Rows) == 0 {
			return 0
		}
		return res.Rows[0][1].(float64)
	}
	code, body := run(testkit.Allow("resource:read"))
	if code != 200 || count(body) != 4 {
		t.Fatalf("system-wide reader counts every resource: %d %s", code, body)
	}
	if strings.Contains(body, tag+"-a") || strings.Contains(body, custA.String()) {
		t.Fatalf("names or scope ids leaked: %s", body)
	}
	if code, body = run(testkit.AllowScopes(custA)); code != 200 || count(body) != 2 {
		t.Fatalf("customer-A reader counts only customer A: %d %s", code, body)
	}
	if code, _ = run(testkit.Allow()); code != 403 {
		t.Fatalf("no resource:read: want 403, got %d", code)
	}
}
