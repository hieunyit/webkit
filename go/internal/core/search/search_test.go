package search_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/core/search"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	_, _ = sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`)
	st, _ := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	locker, _ := lock.NewPostgresSessionLocker()
	p, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("goose: %v", err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return pool
}

// searchToken returns a word no other row of the shared test database contains, so a test that puts it in its
// data and queries for it sees only its own users, whatever other tests left behind.
func searchToken() string {
	id := uuid.New()
	return "zq" + hex.EncodeToString(id[:6])
}

type fakeProvider struct {
	kind string
	hits []module.SearchHit
}

func (p fakeProvider) Kind() string       { return p.kind }
func (p fakeProvider) Label() module.I18n { return module.I18n{"vi": p.kind} }
func (p fakeProvider) Search(_ context.Context, _ string, _ int) ([]module.SearchHit, error) {
	return p.hits, nil
}

type modWithSearch struct {
	module.Base
	p module.SearchProvider
}

func (m modWithSearch) Name() string { return "inv" }
func (m modWithSearch) Extensions() module.Extensions {
	return module.Extensions{
		Search:       []module.SearchProvider{m.p},
		SavedFilters: []module.SavedFilterTarget{{Code: "resources", Label: module.I18n{"vi": "Tài nguyên"}}},
	}
}

type allowAll struct{}

func (allowAll) Check(context.Context, string, *module.ScopeRef) error { return nil }
func (allowAll) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

func TestSRCH01_SRCH02_SRCH03_GlobalSearchAndSavedFilters(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	aliceID := uuid.New()
	bobID := uuid.New()
	tok := searchToken()
	_, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,$3,'active')`,
		aliceID, "srch-"+tok+"@example.com", "Nguyen Thi "+tok)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.saved_filters WHERE owner_user_id=$1`, aliceID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, aliceID)
	})

	smod := search.New()
	resID := uuid.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(smod).Use(modWithSearch{
		p: fakeProvider{
			kind: "resource",
			hits: []module.SearchHit{{ID: resID, Title: "Alice Server", Link: "/resources/" + resID.String(), Score: 0.99}},
		},
	}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Authz = allowAll{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	h := app.Handler()

	doReq := func(actor uuid.UUID, method, path, body, ifMatch string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if body != "" {
			ct := "application/json"
			if method == http.MethodPatch {
				ct = "application/merge-patch+json"
			}
			req.Header.Set("Content-Type", ct)
		}
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: actor}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}

	// SRCH-01: q < 2 chars -> 422
	if w := doReq(aliceID, http.MethodGet, "/api/v1/search?q=a", "", ""); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for short q, got %d", w.Code)
	}
	// SRCH-01 + SRCH-03: merges core pg_trgm user + module resource provider
	w := doReq(aliceID, http.MethodGet, "/api/v1/search?q="+tok, "", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /search: %d %s", w.Code, w.Body.String())
	}
	var sr struct {
		Items []search.SearchResult `json:"items"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &sr)
	if len(sr.Items) != 2 || sr.Items[0].Kind != "resource" || sr.Items[1].ID != aliceID {
		t.Fatalf("expected resource + user hits, got %+v", sr.Items)
	}

	// SRCH-02: Create saved filter (shared) -> 201 + ETag
	wC := doReq(aliceID, http.MethodPost, "/api/v1/me/saved-filters",
		`{"name":"Prod DBs","target":"resources","query":"env=prod","is_shared":true}`, "")
	if wC.Code != http.StatusCreated {
		t.Fatalf("POST saved-filters: %d %s", wC.Code, wC.Body.String())
	}
	var sf search.SavedFilter
	_ = json.Unmarshal(wC.Body.Bytes(), &sf)
	etag := wC.Header().Get("ETag")

	// Duplicate name -> 409 already_exists
	wDup := doReq(aliceID, http.MethodPost, "/api/v1/me/saved-filters",
		`{"name":"Prod DBs","target":"resources","query":""}`, "")
	if wDup.Code != http.StatusConflict {
		t.Fatalf("expected 409 duplicate filter, got %d", wDup.Code)
	}

	// Bob sees Alice's shared filter, cannot PATCH or DELETE it (403)
	wBobList := doReq(bobID, http.MethodGet, "/api/v1/me/saved-filters?target=resources", "", "")
	var fl struct {
		Items []search.SavedFilter `json:"items"`
	}
	_ = json.Unmarshal(wBobList.Body.Bytes(), &fl)
	i := slices.IndexFunc(fl.Items, func(f search.SavedFilter) bool { return f.ID == sf.ID })
	if i < 0 || fl.Items[i].IsMine {
		t.Fatalf("bob should see alice's shared filter with is_mine=false, got %+v", fl.Items)
	}
	if wBobPatch := doReq(bobID, http.MethodPatch, "/api/v1/me/saved-filters/"+sf.ID.String(), `{"name":"Hack"}`, etag); wBobPatch.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when non-owner patches filter, got %d", wBobPatch.Code)
	}

	// Alice patches with ETag -> 200, then deletes -> 204
	wPatch := doReq(aliceID, http.MethodPatch, "/api/v1/me/saved-filters/"+sf.ID.String(), `{"name":"Prod DBs v2"}`, etag)
	if wPatch.Code != http.StatusOK {
		t.Fatalf("owner patch failed: %d %s", wPatch.Code, wPatch.Body.String())
	}
	// API-IFMATCH: DELETE needs If-Match (428 missing, 412 stale), then succeeds with the fresh ETag.
	if w := doReq(aliceID, http.MethodDelete, "/api/v1/me/saved-filters/"+sf.ID.String(), "", ""); w.Code != http.StatusPreconditionRequired || !strings.Contains(w.Body.String(), `"if_match_required"`) {
		t.Fatalf("delete without If-Match: %d %s", w.Code, w.Body.String())
	}
	if w := doReq(aliceID, http.MethodDelete, "/api/v1/me/saved-filters/"+sf.ID.String(), "", etag); w.Code != http.StatusPreconditionFailed || !strings.Contains(w.Body.String(), `"etag_mismatch"`) {
		t.Fatalf("delete with stale If-Match: %d %s", w.Code, w.Body.String())
	}
	if wDel := doReq(aliceID, http.MethodDelete, "/api/v1/me/saved-filters/"+sf.ID.String(), "", wPatch.Header().Get("ETag")); wDel.Code != http.StatusNoContent {
		t.Fatalf("owner delete failed: %d", wDel.Code)
	}
}

// scopedProvider records the scope it was asked for and only returns hits that "lie" in it.
type scopedProvider struct {
	fakeProvider
	got *module.ScopeRef
}

func (p *scopedProvider) SearchIn(_ context.Context, q module.SearchQuery) ([]module.SearchHit, error) {
	p.got = q.Scope
	if q.Scope == nil {
		return p.hits, nil
	}
	return p.hits[:1], nil
}

// SRCH-01 scope=: with scope only ScopedSearchProviders are queried (core user/group providers are skipped); without it
// everything is searched as before; a malformed scope is 400.
func TestSRCH01_SearchScopeFilter(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	uid := uuid.New()
	tok := searchToken()
	_, err := pool.Exec(ctx, `INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,$3,'active')`,
		uid, "srch-"+tok+"@example.com", "Scopey "+tok)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, uid) })

	in, out := uuid.New(), uuid.New()
	sp := &scopedProvider{fakeProvider: fakeProvider{kind: "resource", hits: []module.SearchHit{
		{ID: in, Title: "Scopey in", Link: "/r/1", Score: 0.9}, {ID: out, Title: "Scopey out", Link: "/r/2", Score: 0.8},
	}}}
	plain := fakeProvider{kind: "legacy", hits: []module.SearchHit{{ID: uuid.New(), Title: "Scopey legacy", Link: "/l/1", Score: 0.7}}}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(search.New()).
		Use(modWithSearch{p: sp}).Use(modWithSearchNamed{name: "old", p: plain}).
		SetDeps(func(d *module.Deps) { d.DB = pool; d.Authz = allowAll{} })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	h := app.Handler()
	get := func(path string) (int, []search.SearchResult) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req = req.WithContext(module.WithActor(req.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var body struct {
			Items []search.SearchResult `json:"items"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w.Code, body.Items
	}

	// Without scope: user + resource (x2) + legacy.
	code, items := get("/api/v1/search?q=" + tok)
	if code != 200 || len(items) != 4 || sp.got != nil {
		t.Fatalf("no scope: %d %+v got=%v", code, items, sp.got)
	}
	// With scope: only the scoped provider, which sees the parsed scope.
	scope := uuid.New()
	code, items = get("/api/v1/search?q=" + tok + "&scope=inv.customer:" + scope.String())
	if code != 200 || len(items) != 1 || items[0].Kind != "resource" || items[0].ID != in {
		t.Fatalf("scope: %d %+v", code, items)
	}
	if sp.got == nil || sp.got.Module != "inv" || sp.got.Kind != "customer" || sp.got.ID != scope {
		t.Fatalf("provider scope = %+v", sp.got)
	}
	// types= still narrows inside a scope; scope=global means unrestricted.
	if _, items = get("/api/v1/search?q=" + tok + "&types=user&scope=inv.customer:" + scope.String()); len(items) != 0 {
		t.Fatalf("user type under scope: %+v", items)
	}
	if code, items = get("/api/v1/search?q=" + tok + "&scope=global"); code != 200 || len(items) != 4 {
		t.Fatalf("global: %d %+v", code, items)
	}
	if code, _ = get("/api/v1/search?q=" + tok + "&scope=nonsense"); code != http.StatusBadRequest {
		t.Fatalf("bad scope: %d", code)
	}
}

type modWithSearchNamed struct {
	module.Base
	name string
	p    module.SearchProvider
}

func (m modWithSearchNamed) Name() string { return m.name }
func (m modWithSearchNamed) Extensions() module.Extensions {
	return module.Extensions{Search: []module.SearchProvider{m.p}}
}
