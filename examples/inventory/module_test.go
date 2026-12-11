package inventory_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/examples/inventory"
	"github.com/hieunyit/webkit/go/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/idempotency"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

type fakeAuthz = testkit.Authz

func global(perms ...string) fakeAuthz { return testkit.Allow(perms...) }

type env struct {
	t     *testing.T
	app   *webkit.App
	pool  *pgxpool.Pool
	actor uuid.UUID
}

const allPerms = "resource:read resource:write resource:archive"

// newEnv builds the app. withDB=false needs no Postgres (permission checks that fire before any query).
func newEnv(t *testing.T, authz fakeAuthz, withDB bool, mutate ...func(*module.Deps)) *env {
	t.Helper()
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "inventory-test-audit-hmac-key-0123456789") // AUD-07: no default key
	e := &env{t: t, actor: uuid.New()}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t, "api/inventory.openapi.yaml")).Use(inventory.Module())
	if withDB {
		pool := testkit.ConnectDB(t)
		testkit.ResetModuleSchema(t, pool, inventory.Module())
		e.pool = pool
		e.mkUser(e.actor)
		app = webkit.New(&config.Config{}).Middleware(contract.Middleware(t, "api/inventory.openapi.yaml")).UseCore(audit.New()).Use(inventory.Module()).
			Middleware(
				func(next http.Handler) http.Handler { // test "auth": X-Actor header -> module.Actor
					return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if id, err := uuid.Parse(r.Header.Get("X-Actor")); err == nil {
							r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: id}))
						}
						next.ServeHTTP(w, r)
					})
				},
				idempotency.Middleware(idempotency.NewPGStore(pool)),
			).
			SetDeps(func(d *module.Deps) { d.DB, d.Tx = pool, db.Tx{Pool: pool} })
	}
	app.SetDeps(func(d *module.Deps) {
		d.Authz = authz
		for _, f := range mutate {
			f(d)
		}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("build: %v", err)
	}
	e.app = app
	return e
}

func (e *env) mkUser(id uuid.UUID) {
	e.t.Helper()
	_, err := e.pool.Exec(context.Background(), `INSERT INTO core.users (id, email, name) VALUES ($1, $2, 'T') ON CONFLICT DO NOTHING`, id, id.String()+"@example.com")
	if err != nil {
		e.t.Fatal(err)
	}
}

type resp struct {
	*httptest.ResponseRecorder
}

func (r resp) json() map[string]any {
	var m map[string]any
	_ = json.Unmarshal(r.Body.Bytes(), &m)
	return m
}

func (r resp) problemCode() string { s, _ := r.json()["code"].(string); return s }

func (e *env) do(method, path, ct string, hdr map[string]string, body any, anon ...bool) resp {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	r := httptest.NewRequest(method, path, &buf)
	if ct == "" && body != nil {
		ct = "application/json"
	}
	if ct != "" {
		r.Header.Set("Content-Type", ct)
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	if len(anon) == 0 && r.Header.Get("X-Actor") == "" {
		r.Header.Set("X-Actor", e.actor.String())
	}
	if e.pool == nil && len(anon) == 0 { // no-DB env has no auth middleware: put the actor in ctx directly
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.actor}))
	}
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	return resp{w}
}

func (e *env) create(name string, extra map[string]any) resp {
	body := map[string]any{"name": name, "kind": "server"}
	for k, v := range extra {
		body[k] = v
	}
	return e.do("POST", "/api/v1/resources", "", nil, body)
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) auditCount(action, id string) int {
	return e.count(`SELECT count(*) FROM core.audit_events WHERE action = $1 AND target_type = 'resource' AND target_id = $2`, action, id)
}

func TestINV01_PermissionMatrix(t *testing.T) {
	e := newEnv(t, global("resource:read"), false)
	if w := e.do("GET", "/api/v1/resources", "", nil, nil, true); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET: got %d want 401", w.Code)
	}
	if w := e.do("POST", "/api/v1/resources", "", nil, map[string]any{"name": "db-1", "kind": "database"}); w.Code != http.StatusForbidden || w.problemCode() != "permission_denied" {
		t.Fatalf("POST without resource:write: got %d %s want 403", w.Code, w.Body.String())
	}
	none := newEnv(t, global(), false)
	if w := none.do("GET", "/api/v1/resources", "", nil, nil); w.Code != http.StatusForbidden {
		t.Fatalf("list without any grant: got %d want 403", w.Code)
	}
}

func TestINV02_LifecycleETagAuditAndArchive(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)

	w := e.create("pg-prod-01", map[string]any{"kind": "database", "labels": map[string]string{"region": "hn", "sla": "gold"}})
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	id := w.json()["id"].(string)
	etag := w.Header().Get("ETag")
	if etag != `"v1"` || w.Header().Get("Location") != "/api/v1/resources/"+id {
		t.Fatalf("ETag=%q Location=%q", etag, w.Header().Get("Location"))
	}
	if e.auditCount("resource.create", id) != 1 {
		t.Fatal("create must write exactly one audit event in the same tx")
	}
	if w := e.create("PG-PROD-01", nil); w.Code != http.StatusConflict || w.problemCode() != "already_exists" {
		t.Fatalf("duplicate active name: got %d %s", w.Code, w.Body.String())
	}
	if w := e.create("x", map[string]any{"kind": "toaster"}); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad kind: got %d want 422", w.Code)
	}
	if w := e.create("x", map[string]any{"owner_user_id": uuid.NewString()}); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown owner (FK): got %d want 422", w.Code)
	}

	path := "/api/v1/resources/" + id
	if w := e.do("GET", path, "", map[string]string{"If-None-Match": etag}, nil); w.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: got %d want 304", w.Code)
	}
	if w := e.do("GET", "/api/v1/resources/"+uuid.NewString(), "", nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown id: got %d want 404", w.Code)
	}

	mp := "application/merge-patch+json"
	if w := e.do("PATCH", path, "application/json", map[string]string{"If-Match": etag}, map[string]any{"name": "x"}); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("PATCH json: got %d want 415", w.Code)
	}
	if w := e.do("PATCH", path, mp, nil, map[string]any{"name": "x"}); w.Code != http.StatusPreconditionRequired {
		t.Fatalf("PATCH without If-Match: got %d want 428", w.Code)
	}
	// 412 on a stale ETag: no change, no version bump, no audit.
	if w := e.do("PATCH", path, mp, map[string]string{"If-Match": `"v99"`}, map[string]any{"name": "x"}); w.Code != http.StatusPreconditionFailed || w.problemCode() != "etag_mismatch" {
		t.Fatalf("PATCH stale ETag: got %d %s want 412 etag_mismatch", w.Code, w.Body.String())
	}
	if e.auditCount("resource.update", id) != 0 {
		t.Fatal("rejected PATCH must not be audited")
	}
	w = e.do("PATCH", path, mp, map[string]string{"If-Match": etag}, map[string]any{"name": "pg-prod-01-ha", "labels": map[string]any{"sla": nil}})
	if w.Code != http.StatusOK || w.Header().Get("ETag") != `"v2"` {
		t.Fatalf("PATCH: %d etag=%s %s", w.Code, w.Header().Get("ETag"), w.Body.String())
	}
	lbl := w.json()["labels"].(map[string]any)
	if w.json()["name"] != "pg-prod-01-ha" || lbl["region"] != "hn" || lbl["sla"] != nil {
		t.Fatalf("merge-patch result: %v", w.json())
	}
	if e.auditCount("resource.update", id) != 1 {
		t.Fatal("PATCH must write an audit event")
	}
	// The old ETag is now stale.
	if w := e.do("PATCH", path, mp, map[string]string{"If-Match": etag}, map[string]any{"name": "again"}); w.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale after update: got %d want 412", w.Code)
	}

	arch := path + ":archive"
	h := map[string]string{"If-Match": `"v2"`}
	if w := e.do("POST", arch, "", h, map[string]any{"reason": ""}); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("archive without reason: got %d want 422", w.Code)
	}
	if w := e.do("POST", arch, "", h, map[string]any{"reason": "cleanup", "dry_run": true}); w.Code != http.StatusOK || w.json()["status"] != "archived" {
		t.Fatalf("dry_run: %d %s", w.Code, w.Body.String())
	}
	if got := e.do("GET", path, "", nil, nil).json()["status"]; got != "active" || e.auditCount("resource.archive", id) != 0 {
		t.Fatal("dry_run must not write or audit")
	}
	if w := e.do("POST", arch, "", h, map[string]any{"reason": "cleanup"}); w.Code != http.StatusOK || w.json()["status"] != "archived" {
		t.Fatalf("archive: %d %s", w.Code, w.Body.String())
	}
	if e.auditCount("resource.archive", id) != 1 {
		t.Fatal("archive must be audited")
	}
	if w := e.do("POST", arch, "", map[string]string{"If-Match": `"v3"`}, map[string]any{"reason": "again"}); w.Code != http.StatusConflict || w.problemCode() != "inventory.already_archived" {
		t.Fatalf("second archive: got %d %s", w.Code, w.Body.String())
	}
	// The archived name is free again (partial unique index).
	if w := e.create("pg-prod-01-ha", nil); w.Code != http.StatusCreated {
		t.Fatalf("reuse archived name: %d %s", w.Code, w.Body.String())
	}
}

func TestINV03_IdempotencyReplay(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	key := map[string]string{"Idempotency-Key": uuid.NewString()}
	body := map[string]any{"name": "idem-1", "kind": "cluster"}

	w1 := e.do("POST", "/api/v1/resources", "", key, body)
	w2 := e.do("POST", "/api/v1/resources", "", key, body)
	if w1.Code != http.StatusCreated || w2.Code != http.StatusCreated {
		t.Fatalf("codes %d %d", w1.Code, w2.Code)
	}
	if w2.Header().Get("Idempotent-Replayed") != "true" || w1.Body.String() != w2.Body.String() || w1.Header().Get("Location") != w2.Header().Get("Location") {
		t.Fatalf("replay must return the stored response: %q vs %q", w1.Body.String(), w2.Body.String())
	}
	id := w1.json()["id"].(string)
	if n := e.count(`SELECT count(*) FROM inventory.resources WHERE name = 'idem-1'`); n != 1 {
		t.Fatalf("replay created %d rows, want 1", n)
	}
	if e.auditCount("resource.create", id) != 1 {
		t.Fatal("replay must not audit again")
	}
	if w := e.do("POST", "/api/v1/resources", "", key, map[string]any{"name": "idem-2", "kind": "cluster"}); w.Code != http.StatusUnprocessableEntity || w.problemCode() != "idempotency_key_reused" {
		t.Fatalf("same key, other body: got %d %s", w.Code, w.Body.String())
	}
}

func TestINV04_ListPaginationFilterSort(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	for i, n := range []string{"delta", "alpha", "echo", "bravo", "charlie"} {
		kind := "server"
		if i%2 == 1 {
			kind = "database"
		}
		if w := e.create(n, map[string]any{"kind": kind, "labels": map[string]string{"env": "prod"}}); w.Code != 201 {
			t.Fatalf("seed %s: %d %s", n, w.Code, w.Body.String())
		}
	}
	collect := func(qs string, pages int) (names []string, total any) {
		url := "/api/v1/resources?page_size=2&" + qs
		for i := 0; i < 10; i++ {
			w := e.do("GET", url, "", nil, nil)
			if w.Code != 200 {
				t.Fatalf("GET %s: %d %s", url, w.Code, w.Body.String())
			}
			j := w.json()
			for _, it := range j["items"].([]any) {
				names = append(names, it.(map[string]any)["name"].(string))
			}
			total = j["total_size"]
			tok, _ := j["next_page_token"].(string)
			if tok == "" {
				return
			}
			url = "/api/v1/resources?page_size=2&" + qs + "&page_token=" + tok
		}
		t.Fatal("pagination did not terminate")
		return
	}
	names, total := collect("order_by=name&include_total=true", 3)
	if strings.Join(names, ",") != "alpha,bravo,charlie,delta,echo" || total != float64(5) {
		t.Fatalf("order_by=name: %v total=%v", names, total)
	}
	names, _ = collect("order_by=-name", 3)
	if strings.Join(names, ",") != "echo,delta,charlie,bravo,alpha" {
		t.Fatalf("order_by=-name: %v", names)
	}
	names, _ = collect("kind=database&order_by=name&label=env:prod", 2)
	if strings.Join(names, ",") != "alpha,bravo" { // seed indexes 1 (alpha) and 3 (bravo) are databases
		t.Fatalf("kind filter: %v", names)
	}
	names, _ = collect("q=char", 1)
	if len(names) != 1 || names[0] != "charlie" {
		t.Fatalf("q search: %v", names)
	}
	if w := e.do("GET", "/api/v1/resources?bogus=1", "", nil, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown filter: got %d want 400", w.Code)
	}
	if w := e.do("GET", "/api/v1/resources?order_by=password", "", nil, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown sort: got %d want 400", w.Code)
	}
	if w := e.do("GET", "/api/v1/resources?page_size=2&page_token=abc.def.ghi", "", nil, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("tampered token: got %d want 400", w.Code)
	}
	// A token is bound to its filter.
	tok := e.do("GET", "/api/v1/resources?page_size=1&order_by=name", "", nil, nil).json()["next_page_token"].(string)
	if w := e.do("GET", "/api/v1/resources?page_size=1&order_by=-name&page_token="+tok, "", nil, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("token reused with other order: got %d want 400", w.Code)
	}
}

func TestINV05_ScopeAwareAuthorization(t *testing.T) {
	custA, custB := uuid.New(), uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	ra := admin.create("in-a", map[string]any{"scope_id": custA.String()})
	rb := admin.create("in-b", map[string]any{"scope_id": custB.String()})
	rn := admin.create("unscoped", nil)
	if ra.Code != 201 || rb.Code != 201 || rn.Code != 201 {
		t.Fatalf("seed: %d %d %d", ra.Code, rb.Code, rn.Code)
	}
	reader := newEnv2(t, admin, global("resource:read"))
	if w := reader.do("POST", "/api/v1/resources/"+ra.json()["id"].(string)+":archive", "", map[string]string{"If-Match": `"v1"`}, map[string]any{"reason": "x"}); w.Code != http.StatusForbidden {
		t.Fatalf("archive without resource:archive: got %d want 403", w.Code)
	}
	// Same DB, now an actor that only holds the permissions on customer A.
	scoped := newEnv2(t, admin, testkit.AllowScopes(custA))
	list := scoped.do("GET", "/api/v1/resources", "", nil, nil)
	if list.Code != 200 || len(list.json()["items"].([]any)) != 1 || list.json()["items"].([]any)[0].(map[string]any)["name"] != "in-a" {
		t.Fatalf("scoped list must only contain in-a: %d %s", list.Code, list.Body.String())
	}
	if w := scoped.do("GET", "/api/v1/resources/"+ra.json()["id"].(string), "", nil, nil); w.Code != 200 {
		t.Fatalf("scoped GET own: %d", w.Code)
	}
	for _, id := range []string{rb.json()["id"].(string), rn.json()["id"].(string)} {
		if w := scoped.do("GET", "/api/v1/resources/"+id, "", nil, nil); w.Code != http.StatusForbidden {
			t.Fatalf("scoped GET outside scope: got %d want 403", w.Code)
		}
	}
	if w := scoped.create("new-a", map[string]any{"scope_id": custA.String()}); w.Code != 201 {
		t.Fatalf("scoped create in own scope: %d %s", w.Code, w.Body.String())
	}
	if w := scoped.create("new-b", map[string]any{"scope_id": custB.String()}); w.Code != http.StatusForbidden {
		t.Fatalf("scoped create in other scope: got %d want 403", w.Code)
	}
	if w := scoped.create("new-global", nil); w.Code != http.StatusForbidden {
		t.Fatalf("scoped create system-wide: got %d want 403", w.Code)
	}
	if w := scoped.do("GET", "/api/v1/resources?scope=inventory.customer:"+custB.String(), "", nil, nil); w.Code != 200 || len(w.json()["items"].([]any)) != 0 {
		t.Fatalf("scope query for foreign scope must be empty: %s", w.Body.String())
	}
}

// newEnv2 reuses the already migrated database of base with another authorizer.
func newEnv2(t *testing.T, base *env, authz fakeAuthz) *env {
	t.Helper()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t, "api/inventory.openapi.yaml")).UseCore(audit.New()).Use(inventory.Module()).
		Middleware(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: base.actor}))
				next.ServeHTTP(w, r)
			})
		}).
		SetDeps(func(d *module.Deps) { d.DB, d.Tx, d.Authz = base.pool, db.Tx{Pool: base.pool}, authz })
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, app: app, pool: base.pool, actor: base.actor}
}

type failingAudit struct{}

func (failingAudit) InTx(context.Context, pgx.Tx, module.AuditEntry) error {
	return errors.New("audit unavailable")
}

func TestINV06_AuditFailureRollsBackWrite(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	// Second app on the same pool whose audit writer fails: the resource insert must roll back.
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t, "api/inventory.openapi.yaml")).Use(inventory.Module()).
		SetDeps(func(d *module.Deps) {
			d.DB, d.Tx, d.Authz, d.Audit = e.pool, db.Tx{Pool: e.pool}, global(strings.Fields(allPerms)...), failingAudit{}
		})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.app = app
	r := httptest.NewRequest("POST", "/api/v1/resources", strings.NewReader(`{"name":"ghost","kind":"server"}`))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.actor}))
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("got %d want 500", w.Code)
	}
	if n := e.count(`SELECT count(*) FROM inventory.resources WHERE name = 'ghost'`); n != 0 {
		t.Fatalf("resource persisted despite audit failure (%d rows)", n)
	}
}

func TestINV07_Extensions(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	for _, n := range []string{"web-01", "web-02", "db-01"} {
		e.create(n, nil)
	}
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: e.actor})

	// Extensions need Init'd deps: take them from the built app's registry.
	var mod module.Module
	for _, m := range e.app.Registry().Modules {
		if m.Name() == "inventory" {
			mod = m
		}
	}
	ext := mod.Extensions()
	hits, err := ext.Search[0].Search(ctx, "web", 10)
	if err != nil || len(hits) != 2 || !strings.HasPrefix(hits[0].Link, "/resources/") {
		t.Fatalf("search: %v %v", hits, err)
	}
	var rows [][]string
	if err := ext.ExportKinds[0].Write(ctx, map[string]any{"status": "active"}, func(rec []string) error { rows = append(rows, rec); return nil }); err != nil || len(rows) != 3 {
		t.Fatalf("export: rows=%d err=%v", len(rows), err)
	}
	// Ownership transfer is audited inside the caller's transaction.
	to := uuid.New()
	e.mkUser(to)
	own := ext.Ownership[0]
	if n, _ := own.CountOwned(ctx, e.actor); n != 3 {
		t.Fatalf("CountOwned=%d", n)
	}
	var moved int
	if err := db.WithTx(ctx, e.pool, func(tx pgx.Tx) error {
		var err error
		moved, err = own.Transfer(ctx, tx, e.actor, to)
		return err
	}); err != nil || moved != 3 {
		t.Fatalf("transfer: moved=%d err=%v", moved, err)
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE action = 'resource.transfer_owner' AND target_id IN (SELECT id FROM inventory.resources)`); n != 3 {
		t.Fatalf("transfer audit rows=%d", n)
	}
}

// SRCH-01 scope=: hits are restricted to the requested scope, and never widened beyond the actor's own scopes.
func TestINV07_SearchScope(t *testing.T) {
	custA, custB := uuid.New(), uuid.New()
	admin := newEnv(t, global(strings.Fields(allPerms)...), true)
	for name, sc := range map[string]map[string]any{
		"srv-a": {"scope_id": custA.String()}, "srv-b": {"scope_id": custB.String()}, "srv-free": nil,
	} {
		if w := admin.create(name, sc); w.Code != 201 {
			t.Fatalf("seed %s: %d %s", name, w.Code, w.Body.String())
		}
	}
	provider := func(e *env) module.ScopedSearchProvider {
		for _, m := range e.app.Registry().Modules {
			if m.Name() == "inventory" {
				return m.Extensions().Search[0].(module.ScopedSearchProvider)
			}
		}
		t.Fatal("inventory module missing")
		return nil
	}
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: admin.actor})
	names := func(hits []module.SearchHit) string {
		var out []string
		for _, h := range hits {
			out = append(out, h.Title)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	ref := func(id uuid.UUID) *module.ScopeRef {
		return &module.ScopeRef{Module: "inventory", Kind: "customer", ID: id}
	}

	p := provider(admin)
	if hits, err := p.SearchIn(ctx, module.SearchQuery{Q: "srv", Limit: 10}); err != nil || names(hits) != "srv-a,srv-b,srv-free" {
		t.Fatalf("no scope: %q %v", names(hits), err)
	}
	if hits, err := p.SearchIn(ctx, module.SearchQuery{Q: "srv", Limit: 10, Scope: ref(custA)}); err != nil || names(hits) != "srv-a" {
		t.Fatalf("scope A: %q %v", names(hits), err)
	}
	if hits, _ := p.SearchIn(ctx, module.SearchQuery{Q: "srv", Limit: 10, Scope: &module.ScopeRef{Module: "other", Kind: "customer", ID: custA}}); len(hits) != 0 {
		t.Fatalf("foreign scope module: %q", names(hits))
	}
	scoped := newEnv2(t, admin, testkit.AllowScopes(custA))
	sp := provider(scoped)
	if hits, _ := sp.SearchIn(ctx, module.SearchQuery{Q: "srv", Limit: 10}); names(hits) != "srv-a" {
		t.Fatalf("scoped actor, no scope: %q", names(hits))
	}
	if hits, _ := sp.SearchIn(ctx, module.SearchQuery{Q: "srv", Limit: 10, Scope: ref(custB)}); len(hits) != 0 {
		t.Fatalf("scoped actor asking for a scope it lacks: %q", names(hits))
	}
	if hits, _ := sp.SearchIn(ctx, module.SearchQuery{Q: "srv", Limit: 10, Scope: ref(custA)}); names(hits) != "srv-a" {
		t.Fatalf("scoped actor, own scope: %q", names(hits))
	}
}
