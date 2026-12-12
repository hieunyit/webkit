package audit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// M5 (gap #7 leftover, RBAC-06/SEC-09): GET /audit-events is scope-filtered, so include_hidden_count=true reports the
// events matching the filter that lie outside the caller's audit:read scopes (system-wide events included).
func TestM_8_AuditHiddenCount(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	scopeA, scopeB := uuid.New(), uuid.New()
	now := time.Now().UTC().Truncate(time.Second)
	mod := audit.New()
	var cur module.Authz = fakeAuthz{global: map[string]bool{"audit:read": true}}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(mod).Use(scopeMod{kind: "customer"}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = dynamicAuthz{get: func() module.Authz { return cur }}
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := mod.Service()
	uid := uuid.New()
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uid, IP: "127.0.0.1"})
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if err := svc.InTx(actx, tx, module.AuditEntry{Action: "user.login", TargetType: "user", TargetID: uid}); err != nil {
			return err
		}
		for _, s := range []uuid.UUID{scopeA, scopeB, scopeB} {
			if err := svc.InTx(audit.WithScope(actx, &module.ScopeRef{Module: "inv", Kind: "customer", ID: s}), tx,
				module.AuditEntry{Action: "inv.item.update", TargetType: "item", TargetID: uuid.New()}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	get := func(url string) map[string]any {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, url, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", url, w.Code, w.Body.String())
		}
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return m
	}
	if m := get("/api/v1/audit-events"); m["hidden_count"] != nil {
		t.Fatalf("hidden_count only on request: %v", m["hidden_count"])
	}
	if m := get("/api/v1/audit-events?include_hidden_count=true"); m["hidden_count"] != float64(0) {
		t.Fatalf("global reader: hidden_count = %v, want 0", m["hidden_count"])
	}
	cur = fakeAuthz{scopes: map[string][]uuid.UUID{"customer": {scopeA}}}
	m := get("/api/v1/audit-events?include_hidden_count=true&include_total=true")
	if items, _ := m["items"].([]any); len(items) != 1 || m["total_size"] != float64(1) || m["hidden_count"] != float64(3) {
		t.Fatalf("scoped reader: items=%d total=%v hidden=%v, want 1/1/3 (login + 2 x scopeB)", len(items), m["total_size"], m["hidden_count"])
	}
	if m := get("/api/v1/audit-events?include_hidden_count=true&action=inv.item.update"); m["hidden_count"] != float64(2) {
		t.Fatalf("filtered: hidden_count = %v, want 2", m["hidden_count"])
	}
}
