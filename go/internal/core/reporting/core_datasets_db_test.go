package reporting_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/reporting"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// scopeMod registers the scope kind "customer" (the audit dataset narrows by registered scope kinds).
type scopeMod struct{ module.Base }

func (scopeMod) Name() string { return "r2scope" }
func (scopeMod) Extensions() module.Extensions {
	return module.Extensions{Scope: []module.ScopeProvider{customers{}}}
}

type customers struct{}

func (customers) Kind() string       { return "customer" }
func (customers) Label() module.I18n { return module.I18n{"vi": "Khách hàng", "en": "Customer"} }
func (customers) Get(context.Context, uuid.UUID) (*module.ScopeInfo, error) {
	return nil, module.ErrNotFound
}
func (customers) List(context.Context, string, int) ([]module.ScopeInfo, error) { return nil, nil }
func (customers) Condition(string, []uuid.UUID, int) (string, []any)            { return "false", nil }

// perActor dispatches to the fake permissions of the actor in ctx (none for an unknown actor).
type perActor map[uuid.UUID]testkit.Authz

func (p perActor) get(ctx context.Context) testkit.Authz {
	a, _ := module.ActorFrom(ctx)
	if az, ok := p[a.ID]; ok {
		return az
	}
	return testkit.Allow()
}
func (p perActor) Check(ctx context.Context, perm string, s *module.ScopeRef) error {
	return p.get(ctx).Check(ctx, perm, s)
}
func (p perActor) ScopeFilter(ctx context.Context, perm, kind string) (module.ScopeSet, error) {
	return p.get(ctx).ScopeFilter(ctx, perm, kind)
}
func (p perActor) HasAnyScopePermission(ctx context.Context, perm string) (bool, error) {
	return p.get(ctx).HasAnyScopePermission(ctx, perm)
}

// TestR_2_CoreDatasetsHTTP runs the core datasets over HTTP on the test database, with every exchange validated
// against api/core.openapi.yaml: authz per actor, scope-limited audit, no PII in any result.
func TestR_2_CoreDatasetsHTTP(t *testing.T) {
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "testkit-audit-hmac-key-0123456789abcdef")
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	admin, auditor, scoped, nobody := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	scopeA, scopeB := uuid.New(), uuid.New()
	az := perActor{
		admin:   testkit.Allow("user:manage", "system:manage", "audit:read"),
		auditor: testkit.Allow("audit:read"),
		scoped:  testkit.AllowScopes(scopeA),
	}
	app := webkit.New(&config.Config{}).UseCore(testkit.AuditCore(), reporting.New()).Use(scopeMod{}).
		Middleware(contract.Middleware(t), func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if id, err := uuid.Parse(r.Header.Get("X-Actor")); err == nil {
					r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: id}))
				}
				next.ServeHTTP(w, r)
			})
		}).
		SetDeps(func(d *module.Deps) { d.DB, d.Tx, d.Authz = pool, db.Tx{Pool: pool}, az })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	do := func(actor uuid.UUID, method, path string, body any) (int, string) {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(string(b)))
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		r.Header.Set("X-Actor", actor.String())
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	// fixtures: a user whose e-mail and name must never appear; audit events in scope A (2), B (1), none (1); logins.
	uid := uuid.New()
	email := "r2-pii-" + uid.String()[:8] + "@example.com"
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1, $2, 'R2 Secret Name', 'locked')`, uid, email); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id = $1`, uid) })
	action := "r2test.a" + strings.ReplaceAll(uid.String()[:8], "-", "")
	rare := action + "_rare" // 2 events in scope A: below the small-count threshold for a scoped viewer
	type ev struct {
		action string
		sc     *uuid.UUID
	}
	var evs []ev
	for _, sc := range []*uuid.UUID{&scopeA, &scopeA, &scopeA, &scopeA, &scopeA, &scopeA, &scopeB, nil} {
		evs = append(evs, ev{action, sc})
	}
	evs = append(evs, ev{rare, &scopeA}, ev{rare, &scopeA})
	for _, e := range evs {
		sc := e.sc
		var kind *string
		if sc != nil {
			k := "customer"
			kind = &k
		}
		if _, err := pool.Exec(ctx, `INSERT INTO core.audit_events (id, action, module, actor_type, actor_id, scope_module, scope_kind, scope_id)
			VALUES ($1, $2, 'r2test', 'user', $3, CASE WHEN $4::text IS NULL THEN NULL ELSE 'r2scope' END, $4, $5)`,
			uuid.New(), e.action, uid, kind, sc); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{"auth.login", "auth.login_failed"} {
		res := "success"
		if a == "auth.login_failed" {
			res = "failure"
		}
		if _, err := pool.Exec(ctx, `INSERT INTO core.audit_events (id, action, module, actor_type, actor_id, result) VALUES ($1, $2, 'auth', 'user', $3, $4)`,
			uuid.New(), a, uid, res); err != nil {
			t.Fatal(err)
		}
	}
	noPII := func(body string) {
		t.Helper()
		for _, s := range []string{email, "R2 Secret Name", uid.String()} {
			if strings.Contains(body, s) {
				t.Fatalf("PII %q leaked: %s", s, body)
			}
		}
	}

	// catalog per actor
	ids := func(actor uuid.UUID) string {
		code, body := do(actor, http.MethodGet, "/datasets", nil)
		if code != 200 {
			t.Fatalf("catalog %d %s", code, body)
		}
		var page struct{ Items []struct{ ID string } }
		_ = json.Unmarshal([]byte(body), &page)
		var out []string
		for _, it := range page.Items {
			out = append(out, it.ID)
		}
		return strings.Join(out, ",")
	}
	if got := ids(admin); got != "core.audit_daily,core.jobs,core.logins_daily,core.plugins,core.users_by_status" {
		t.Fatalf("admin catalog: %s", got)
	}
	// drill-down targets of the core datasets (the catalog response is checked against the spec by the contract middleware)
	if code, body := do(admin, http.MethodGet, "/datasets", nil); code != 200 ||
		!strings.Contains(body, `"drill_down":{"path":"/admin/iam","query":{"tab":"users"},"params":[{"param":"status","dimension":"status"}]}`) ||
		!strings.Contains(body, `"from_param":"from","to_param":"to"`) {
		t.Fatalf("catalog drill-down: %d %s", code, body)
	}
	if got := ids(scoped); got != "core.audit_daily" {
		t.Fatalf("scoped catalog: %s", got)
	}
	if got := ids(nobody); got != "" {
		t.Fatalf("no permission, no dataset: %s", got)
	}

	// users by status: admin only, counts only
	code, body := do(admin, http.MethodPost, "/datasets/core.users_by_status:query", map[string]any{"group_by": []string{"status"}})
	if code != 200 || !strings.Contains(body, `"locked"`) {
		t.Fatalf("users_by_status %d %s", code, body)
	}
	noPII(body)
	if code, body = do(auditor, http.MethodPost, "/datasets/core.users_by_status:query", map[string]any{}); code != 403 || !strings.Contains(body, "user:manage") {
		t.Fatalf("auditor must get 403: %d %s", code, body)
	}

	// audit per day: the global holder counts every scope, the scope-A holder only scope A
	count := func(actor uuid.UUID, action string) float64 {
		q := map[string]any{"group_by": []string{"action"}, "filters": []map[string]any{{"field": "action", "values": []string{action}}}}
		code, body := do(actor, http.MethodPost, "/datasets/core.audit_daily:query", q)
		if code != 200 {
			t.Fatalf("audit_daily %d %s", code, body)
		}
		noPII(body)
		var res struct{ Rows [][]any }
		_ = json.Unmarshal([]byte(body), &res)
		if len(res.Rows) == 0 {
			return 0
		}
		return res.Rows[0][1].(float64)
	}
	if n := count(auditor, action); n != 8 {
		t.Fatalf("global audit:read sees 8, got %v", n)
	}
	if n := count(scoped, action); n != 6 {
		t.Fatalf("scope-A holder sees only scope A (6), got %v", n)
	}
	// review R2-Low: a bucket below AuditMinCount is suppressed for a scope-limited viewer, kept for a global one
	if n := count(scoped, rare); n != 0 {
		t.Fatalf("scoped viewer must not see a bucket of 2 events, got %v", n)
	}
	if n := count(auditor, rare); n != 2 {
		t.Fatalf("global audit:read sees small buckets, got %v", n)
	}
	var cols []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(column_name::text ORDER BY ordinal_position) FROM information_schema.columns
		WHERE table_schema = 'core_api' AND table_name = 'stats_audit_daily'`).Scan(&cols); err != nil {
		t.Fatal(err)
	}
	if strings.Join(cols, ",") != "day,module,action,result,n" {
		t.Fatalf("stats_audit_daily must not expose scopes: %v", cols)
	}
	// every stats view keeps the approved-capability guard (P7 H3), whichever migration created it last
	var views, guarded int
	if err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE position(format('plugin_may_read(%L', viewname) IN definition) > 0)
		FROM pg_views WHERE schemaname = 'core_api' AND starts_with(viewname, 'stats_')`).Scan(&views, &guarded); err != nil {
		t.Fatal(err)
	}
	if views != 5 || guarded != views {
		t.Fatalf("stats views with the plugin_may_read guard: %d of %d, want 5 of 5", guarded, views)
	}

	// logins per day: global audit:read only
	code, body = do(auditor, http.MethodPost, "/datasets/core.logins_daily:query", map[string]any{"group_by": []string{"result"}})
	if code != 200 || !strings.Contains(body, `"failure"`) || !strings.Contains(body, `"success"`) {
		t.Fatalf("logins_daily %d %s", code, body)
	}
	noPII(body)
	if code, _ = do(scoped, http.MethodPost, "/datasets/core.logins_daily:query", map[string]any{}); code != 403 {
		t.Fatalf("logins need audit:read system-wide: %d", code)
	}

	// jobs and plugins
	for _, id := range []string{"core.jobs", "core.plugins"} {
		if code, body = do(admin, http.MethodPost, "/datasets/"+id+":query", map[string]any{"group_by": []string{"state"}}); code != 200 {
			t.Fatalf("%s %d %s", id, code, body)
		}
	}

	// validation and unknown datasets
	code, body = do(admin, http.MethodPost, "/datasets/core.users_by_status:query", map[string]any{"group_by": []string{"email"}})
	if code != 422 || !strings.Contains(body, "/group_by/0") {
		t.Fatalf("unknown dimension: %d %s", code, body)
	}
	if code, _ = do(admin, http.MethodPost, "/datasets/core.nope:query", map[string]any{}); code != 404 {
		t.Fatalf("unknown dataset: %d", code)
	}
}
