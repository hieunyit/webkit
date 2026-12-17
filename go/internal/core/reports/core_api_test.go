package reports_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	reports "github.com/hieunyit/webkit/go/internal/core/reports"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

const overview = "01900000-0000-7000-8000-00000000a001" // built-in report of migration 202612231150

// perActor dispatches to the fake permissions of the actor in ctx.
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

type env struct {
	t   *testing.T
	app *webkit.App
}

func (e env) do(actor uuid.UUID, method, path string, body any, hdr ...string) (int, string, http.Header) {
	e.t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(string(b)))
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
		if method == http.MethodPatch {
			r.Header.Set("Content-Type", "application/merge-patch+json")
		}
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	r.Header.Set("X-Actor", actor.String())
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String(), w.Header()
}

type run struct {
	Sources []struct {
		DatasetID string  `json:"dataset_id"`
		Rows      [][]any `json:"rows"`
		Error     *struct {
			Code               string `json:"code"`
			RequiredPermission string `json:"required_permission"`
		} `json:"error"`
	} `json:"sources"`
}

func total(rows [][]any) float64 {
	n := 0.0
	for _, r := range rows {
		n += r[len(r)-1].(float64)
	}
	return n
}

// TestR_2_ReportsAuthzPerActor: a report runs every source through the dataset registry as the viewer. The admin
// sees both sources of the built-in report; a customer-A user sees only customer A's resources and gets
// permission_denied for the users source; a reports-only user sees no data at all; no e-mail, name or owner id of
// any user or resource appears in any result. Saved definitions only accept datasets the author may see, and only
// the owner can change a report.
func TestR_2_ReportsAuthzPerActor(t *testing.T) {
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "testkit-audit-hmac-key-0123456789abcdef")
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	testkit.ResetModuleSchema(t, pool, inventory.Module())
	custA, custB := uuid.New(), uuid.New()
	admin, scoped, reader, outsider := testkit.NewUser(t, pool), testkit.NewUser(t, pool), testkit.NewUser(t, pool), testkit.NewUser(t, pool)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.reports WHERE owner_user_id = ANY($1::uuid[])`, []uuid.UUID{admin, scoped, reader, outsider})
		_, _ = pool.Exec(context.Background(), `INSERT INTO core.reports (id, name, description, owner_user_id, is_shared, definition)
			VALUES ($1, 'Overview: users and resources', 'Users by status (core) next to resources by kind (inventory).', NULL, true,
			'{"chart":"bar","sources":[{"dataset_id":"core.users_by_status","query":{"metrics":["count"],"group_by":["status"]}},{"dataset_id":"inventory.resources","query":{"metrics":["count"],"group_by":["kind"]}}]}'::jsonb)
			ON CONFLICT (id) DO NOTHING`, uuid.MustParse(overview))
	})
	az := perActor{
		admin:    testkit.Allow("reports:read", "reports:write", "reports:manage", "user:manage", "resource:read", "audit:read"),
		scoped:   {Global: map[string]bool{"reports:read": true, "reports:write": true}, Scopes: map[uuid.UUID]bool{custA: true}},
		reader:   testkit.Allow("reports:read", "reports:write"),
		outsider: testkit.Allow(),
	}
	app := webkit.New(&config.Config{}).UseCore(testkit.AuditCore(), testkit.ReportingCore(), reports.Component()).Use(inventory.Module()).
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
	e := env{t: t, app: app}

	// PII fixtures: a user and an owner whose identity must never appear; resources in A (2), B (1), none (1).
	secretEmail := "r2-reports-" + uuid.NewString()[:8] + "@example.com"
	secretID := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1, $2, 'Reports Secret', 'active')`, secretID, secretEmail); err != nil {
		t.Fatal(err)
	}
	resourceIDs := make([]uuid.UUID, 0, 4)
	for i, sc := range []*uuid.UUID{&custA, &custA, &custB, nil} {
		resourceID := uuid.New()
		resourceIDs = append(resourceIDs, resourceID)
		if _, err := pool.Exec(ctx, `INSERT INTO inventory.resources (id, name, kind, owner_user_id, scope_id) VALUES ($1, $2, 'server', $3, $4)`,
			resourceID, "secret-res-"+string(rune('a'+i)), secretID, sc); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM inventory.resources WHERE id = ANY($1::uuid[])`, resourceIDs)
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id = $1`, secretID)
	})
	noPII := func(body string) {
		t.Helper()
		for _, s := range []string{secretEmail, "Reports Secret", secretID.String(), "secret-res-", custA.String()} {
			if strings.Contains(body, s) {
				t.Fatalf("leak %q: %s", s, body)
			}
		}
	}
	runAs := func(actor uuid.UUID) run {
		t.Helper()
		code, body, _ := e.do(actor, http.MethodGet, "/reports/"+overview+"/results", nil)
		if code != 200 {
			t.Fatalf("run: %d %s", code, body)
		}
		noPII(body)
		var out run
		_ = json.Unmarshal([]byte(body), &out)
		if len(out.Sources) != 2 {
			t.Fatalf("two sources: %s", body)
		}
		return out
	}

	// admin: both sources
	r := runAs(admin)
	if r.Sources[0].Error != nil || r.Sources[1].Error != nil || total(r.Sources[1].Rows) != 4 || total(r.Sources[0].Rows) < 1 {
		t.Fatalf("admin sees both sources: %+v", r)
	}
	// customer-A user: users source refused, resources narrowed to A
	r = runAs(scoped)
	if r.Sources[0].Error == nil || r.Sources[0].Error.Code != "permission_denied" || r.Sources[0].Error.RequiredPermission != "user:manage" {
		t.Fatalf("scoped user: users source must be permission_denied: %+v", r.Sources[0])
	}
	if r.Sources[1].Error != nil || total(r.Sources[1].Rows) != 2 {
		t.Fatalf("scoped user sees customer A only (2): %+v", r.Sources[1])
	}
	// reports-only user: no data
	r = runAs(reader)
	if r.Sources[0].Error == nil || r.Sources[1].Error == nil {
		t.Fatalf("reports:read grants no data: %+v", r)
	}
	if code, _, _ := e.do(outsider, http.MethodGet, "/reports/"+overview+"/results", nil); code != 403 {
		t.Fatalf("no reports:read: %d", code)
	}

	// catalog per actor (plugin view of the registry)
	code, body, _ := e.do(scoped, http.MethodGet, "/reports/datasets", nil)
	if code != 200 || !strings.Contains(body, `"inventory.resources"`) || strings.Contains(body, "core.users_by_status") {
		t.Fatalf("scoped catalog: %d %s", code, body)
	}

	// saving: only datasets the author may see, queries valid for the spec
	def := map[string]any{"chart": "bar", "sources": []map[string]any{{"dataset_id": "core.users_by_status", "query": map[string]any{"group_by": []string{"status"}}}}}
	if code, body, _ = e.do(scoped, http.MethodPost, "/reports", map[string]any{"name": "Mine", "definition": def}); code != 422 || !strings.Contains(body, "/definition/sources/0/dataset_id") {
		t.Fatalf("a dataset the author cannot see: %d %s", code, body)
	}
	bad := map[string]any{"chart": "line", "sources": []map[string]any{{"dataset_id": "inventory.resources", "query": map[string]any{"group_by": []string{"owner_user_id"}}}}}
	if code, body, _ = e.do(admin, http.MethodPost, "/reports:preview", map[string]any{"definition": bad}); code != 422 || !strings.Contains(body, "/definition/sources/0/query/group_by/0") {
		t.Fatalf("a dimension outside the allowlist: %d %s", code, body)
	}
	code, body, hdr := e.do(admin, http.MethodPost, "/reports", map[string]any{"name": "Users", "is_shared": true, "definition": def})
	if code != 201 {
		t.Fatalf("create: %d %s", code, body)
	}
	var rep struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &rep)
	// a shared report run by someone without user:manage shows no data
	if code, body, _ = e.do(scoped, http.MethodGet, "/reports/"+rep.ID+"/results", nil); code != 200 || !strings.Contains(body, "permission_denied") {
		t.Fatalf("shared report as scoped user: %d %s", code, body)
	}
	if code, _, _ = e.do(scoped, http.MethodPatch, "/reports/"+rep.ID, map[string]any{"name": "x"}, "If-Match", hdr.Get("ETag")); code != 403 {
		t.Fatalf("only the owner edits: %d", code)
	}
	code, body, hdr = e.do(admin, http.MethodPatch, "/reports/"+rep.ID, map[string]any{"name": "Users 2"}, "If-Match", hdr.Get("ETag"))
	if code != 200 || !strings.Contains(body, "Users 2") {
		t.Fatalf("owner edit: %d %s", code, body)
	}
	if code, _, _ = e.do(admin, http.MethodDelete, "/reports/"+rep.ID, nil, "If-Match", `"v1"`); code != 412 {
		t.Fatalf("stale If-Match on delete: %d", code)
	}
	if code, _, _ = e.do(admin, http.MethodDelete, "/reports/"+rep.ID, nil, "If-Match", hdr.Get("ETag")); code != 204 {
		t.Fatalf("delete: %d", code)
	}
	code, body, _ = e.do(scoped, http.MethodGet, "/reports", nil)
	if code != 200 || !strings.Contains(body, overview) || strings.Contains(body, rep.ID) {
		t.Fatalf("list: %d %s", code, body)
	}
	if code, _, _ = e.do(scoped, http.MethodDelete, "/reports/"+overview, nil, "If-Match", `"v1"`); code != 403 {
		t.Fatalf("reports:write alone cannot delete a shared built-in: %d", code)
	}
	if code, _, _ = e.do(admin, http.MethodDelete, "/reports/"+overview, nil, "If-Match", `"v1"`); code != 204 {
		t.Fatalf("reports:manage can delete a shared built-in: %d", code)
	}
	if code, body, _ = e.do(scoped, http.MethodGet, "/reports", nil); code != 200 || strings.Contains(body, overview) {
		t.Fatalf("deleted built-in is removed for every user: %d %s", code, body)
	}
}

// Dashboard-wide filters narrow only the sources whose dataset declares the field; has_previous_period runs a time-ranged
// source again on the window just before the current one.
func TestReportsDashboardFiltersAndPreviousPeriod(t *testing.T) {
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "testkit-audit-hmac-key-0123456789abcdef")
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	testkit.ResetModuleSchema(t, pool, inventory.Module())
	admin := testkit.NewUser(t, pool)
	az := perActor{admin: testkit.Allow("reports:read", "reports:write", "resource:read", "audit:read")}
	app := webkit.New(&config.Config{}).UseCore(testkit.AuditCore(), testkit.ReportingCore(), reports.Component()).Use(inventory.Module()).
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
	e := env{t: t, app: app}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.reports WHERE owner_user_id = $1`, admin)
	})

	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for i, kind := range []string{"server", "server", "database"} {
		if _, err := pool.Exec(ctx, `INSERT INTO inventory.resources (id, name, kind, owner_user_id) VALUES ($1, $2, $3, $4)`, ids[i], "r2f-"+uuid.NewString()[:6], kind, admin); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM inventory.resources WHERE id = ANY($1::uuid[])`, ids)
	})

	res := map[string]any{"dataset_id": "inventory.resources", "query": map[string]any{"metrics": []string{"count"}, "group_by": []string{"kind"}}}
	audit := map[string]any{"dataset_id": "core.audit_daily", "chart": "kpi", "has_previous_period": true, "query": map[string]any{"metrics": []string{"count"}}}
	def := map[string]any{"chart": "bar", "sources": []any{res, audit}}

	// has_previous_period needs a time range
	noTime := map[string]any{"chart": "kpi", "sources": []any{map[string]any{"dataset_id": "inventory.resources", "has_previous_period": true, "query": map[string]any{}}}}
	if code, body, _ := e.do(admin, http.MethodPost, "/reports:preview", map[string]any{"definition": noTime}); code != 422 || !strings.Contains(body, "/definition/sources/0/has_previous_period") {
		t.Fatalf("has_previous_period without a time range: %d %s", code, body)
	}
	code, body, _ := e.do(admin, http.MethodPost, "/reports", map[string]any{"name": "Filters", "definition": def}) // also an audit event of module reports
	if code != 201 {
		t.Fatalf("create: %d %s", code, body)
	}
	var rep struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(body), &rep)

	type result struct {
		Sources []struct {
			Rows           [][]any    `json:"rows"`
			StartAt        *time.Time `json:"start_at"`
			EndAt          *time.Time `json:"end_at"`
			IgnoredFilters []string   `json:"ignored_filters"`
			Previous       *struct {
				StartAt time.Time `json:"start_at"`
				EndAt   time.Time `json:"end_at"`
				Rows    [][]any   `json:"rows"`
			} `json:"previous"`
			Error *struct {
				Code string `json:"code"`
			} `json:"error"`
		} `json:"sources"`
	}
	get := func(query string) result {
		t.Helper()
		code, body, _ := e.do(admin, http.MethodGet, "/reports/"+rep.ID+"/results"+query, nil)
		if code != 200 {
			t.Fatalf("run %s: %d %s", query, code, body)
		}
		var out result
		if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Sources) != 2 {
			t.Fatalf("run %s: %s", query, body)
		}
		return out
	}

	r := get("")
	if total(r.Sources[0].Rows) != 3 || r.Sources[0].StartAt != nil || r.Sources[0].Previous != nil {
		t.Fatalf("resources: 3 rows, no window, no comparison: %+v", r.Sources[0])
	}
	a := r.Sources[1]
	if a.Error != nil || a.StartAt == nil || a.EndAt == nil || a.Previous == nil || total(a.Rows) < 1 {
		t.Fatalf("audit source with its window and previous period: %+v", a)
	}
	if !a.Previous.EndAt.Equal(*a.StartAt) || !a.Previous.StartAt.Equal(a.StartAt.Add(-a.EndAt.Sub(*a.StartAt))) || a.EndAt.Sub(*a.StartAt) != 30*24*time.Hour {
		t.Fatalf("previous window is the 30 days just before: %v-%v / %v-%v", a.Previous.StartAt, a.Previous.EndAt, a.StartAt, a.EndAt)
	}
	if total(a.Previous.Rows) != 0 {
		t.Fatalf("nothing happened in the previous window: %+v", a.Previous.Rows)
	}

	// kind narrows resources only; module narrows audit only; each reports what it ignored
	r = get("?filter=kind:database&filter=module:reports")
	if total(r.Sources[0].Rows) != 1 || !slices.Equal(r.Sources[0].IgnoredFilters, []string{"module"}) {
		t.Fatalf("resources filtered by kind: %+v", r.Sources[0])
	}
	if total(r.Sources[1].Rows) < 1 || !slices.Equal(r.Sources[1].IgnoredFilters, []string{"kind"}) {
		t.Fatalf("audit filtered by module: %+v", r.Sources[1])
	}
	if r = get("?filter=module:no-such-module"); total(r.Sources[1].Rows) != 0 || total(r.Sources[0].Rows) != 3 {
		t.Fatalf("a module with no events: %+v", r)
	}
	// two values of one field: in
	if r = get("?filter=kind:database&filter=kind:server"); total(r.Sources[0].Rows) != 3 {
		t.Fatalf("kind in (database, server): %+v", r.Sources[0])
	}
	// a value outside the dataset's enum is that source's validation error, the other source still runs
	if r = get("?filter=kind:nope"); r.Sources[0].Error == nil || r.Sources[0].Error.Code != "validation_failed" || r.Sources[1].Error != nil {
		t.Fatalf("bad enum value: %+v", r)
	}
	for _, q := range []string{"?filter=owner_user_id:x", "?filter=kind", "?filter=:x"} {
		if code, body, _ := e.do(admin, http.MethodGet, "/reports/"+rep.ID+"/results"+q, nil); code != 422 || !strings.Contains(body, `"filter"`) {
			t.Fatalf("%s: %d %s", q, code, body)
		}
	}
	// preview takes the same filters in the body
	code, body, _ = e.do(admin, http.MethodPost, "/reports:preview", map[string]any{"definition": def, "filters": []any{map[string]any{"field": "kind", "values": []string{"database"}}}})
	if code != 200 {
		t.Fatalf("preview with filters: %d %s", code, body)
	}
	var pr result
	_ = json.Unmarshal([]byte(body), &pr)
	if total(pr.Sources[0].Rows) != 1 {
		t.Fatalf("preview filtered: %s", body)
	}
	if code, body, _ = e.do(admin, http.MethodPost, "/reports:preview", map[string]any{"definition": def, "filters": []any{map[string]any{"field": "nope", "values": []string{"x"}}}}); code != 422 || !strings.Contains(body, "/filters") {
		t.Fatalf("preview with an unknown filter: %d %s", code, body)
	}
}
