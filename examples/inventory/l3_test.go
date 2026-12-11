package inventory_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/examples/inventory"
	"github.com/hieunyit/webkit/go/core/system"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

func (e *env) module() module.Module {
	for _, m := range e.app.Registry().Modules {
		if m.Name() == "inventory" {
			return m
		}
	}
	e.t.Fatal("inventory module missing")
	return nil
}

// L3: the module contributes its spec to /api/docs (system.OpenAPIProvider) and it merges with the core spec.
func TestL_L3_OpenAPIProvider(t *testing.T) {
	p, ok := inventory.Module().(system.OpenAPIProvider)
	if !ok || !strings.Contains(string(p.OpenAPI()), "operationId: listResources") {
		t.Fatal("inventory must implement system.OpenAPIProvider with its embedded spec")
	}
}

// L3: the service "inventory.resources" is resolved through the registry (module.ProvideService / GetService).
func TestL_L3_ProvidedService(t *testing.T) {
	var deps *module.Deps
	e := newEnv(t, global(strings.Fields(allPerms)...), true, func(d *module.Deps) { deps = d })
	id := e.create("svc-01", nil).json()["id"].(string)
	svc, err := module.GetService[inventory.Resources](deps.Services, "inventory.resources")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if res, err := svc.Get(ctx, uuid.MustParse(id)); err != nil || res.Name != "svc-01" {
		t.Fatalf("Get: %+v %v", res, err)
	}
	if _, err := svc.Get(ctx, uuid.New()); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if n, err := svc.CountOwned(ctx, e.actor); err != nil || n != 1 {
		t.Fatalf("CountOwned=%d %v", n, err)
	}
}

// L3: owned resources are part of the DSAR export (PersonalDataProvider), and nobody else's are.
func TestL_L3_PersonalData(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	other := uuid.New()
	e.mkUser(other)
	e.create("mine-01", nil)
	e.create("theirs-01", map[string]any{"owner_user_id": other.String()})
	out, err := e.module().Extensions().PersonalData[0].ExportPersonalData(context.Background(), e.actor)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(out)
	if s := string(b); !strings.Contains(s, `"name":"mine-01"`) || strings.Contains(s, "theirs-01") || strings.Contains(s, `"version"`) {
		t.Fatalf("personal data: %s", s)
	}
}

// L3: ImportKindV2 — create_only rejects an existing name; upsert updates the owner, reports unchanged rows and
// never touches a resource of another scope.
func TestL_L3_ImportUpsert(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	other := uuid.New()
	e.mkUser(other)
	cust := uuid.New()
	e.create("imp-01", nil)
	e.create("imp-scoped", map[string]any{"scope_id": cust.String()})
	k, ok := e.module().Extensions().ImportKinds[0].(module.ImportKindV2)
	if !ok {
		t.Fatal("import kind must implement module.ImportKindV2")
	}
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: e.actor})
	create := module.ImportRequest{Mode: module.ImportCreateOnly}
	upsert := module.ImportRequest{Mode: module.ImportUpsert}
	plan := func(req module.ImportRequest, row map[string]string) module.ImportRowPlan {
		t.Helper()
		p, err := k.ValidateRowV2(ctx, req, row)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := plan(create, map[string]string{"name": "IMP-01", "kind": "server"}); p.Errors["name"] == "" {
		t.Fatalf("create_only on an existing name: %+v", p)
	}
	if p := plan(upsert, map[string]string{"name": "imp-01", "kind": "server"}); p.Action != "unchanged" || len(p.Errors) != 0 {
		t.Fatalf("same owner: %+v", p)
	}
	if p := plan(upsert, map[string]string{"name": "imp-01", "kind": "cluster"}); p.Errors["kind"] == "" {
		t.Fatalf("kind change: %+v", p)
	}
	if p := plan(upsert, map[string]string{"name": "imp-scoped", "kind": "server"}); p.Errors["name"] == "" {
		t.Fatalf("other scope: %+v", p)
	}
	if p := plan(create, map[string]string{"name": " ", "kind": "x", "owner_user_id": "nope"}); len(p.Errors) != 3 {
		t.Fatalf("bad row: %+v", p)
	}
	moveRow := map[string]string{"name": "imp-01", "kind": "server", "owner_user_id": other.String()}
	newRow := map[string]string{"name": "imp-02", "kind": "database"}
	if p := plan(upsert, moveRow); p.Action != "update" {
		t.Fatalf("owner change: %+v", p)
	}
	if p := plan(upsert, newRow); p.Action != "create" {
		t.Fatalf("new name: %+v", p)
	}
	if err := db.WithTx(ctx, e.pool, func(tx pgx.Tx) error {
		if err := k.CommitRowV2(ctx, tx, upsert, moveRow); err != nil {
			return err
		}
		return k.CommitRowV2(ctx, tx, upsert, newRow)
	}); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM inventory.resources WHERE name = 'imp-01' AND owner_user_id = $1 AND version = 2`, other); n != 1 {
		t.Fatal("upsert must change the owner and bump the version")
	}
	if n := e.count(`SELECT count(*) FROM core.audit_events WHERE action IN ('resource.update','resource.create') AND target_id IN
		(SELECT id FROM inventory.resources WHERE name IN ('imp-01','imp-02'))`); n != 3 { // create imp-01 + update + create imp-02
		t.Fatalf("import audit rows=%d", n)
	}
}

// L3: modules.inventory.search_limit is read from env without any YAML key (Section.Decode), and validated.
func TestL_L3_EnvOnlyConfig(t *testing.T) {
	t.Setenv("WEBKIT_MODULES_INVENTORY_SEARCH_LIMIT", "1")
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	e.create("cfg-01", nil)
	e.create("cfg-02", nil)
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: e.actor})
	if hits, err := e.module().Extensions().Search[0].Search(ctx, "cfg", 0); err != nil || len(hits) != 1 {
		t.Fatalf("search_limit=1: %v %v", hits, err)
	}
	t.Setenv("WEBKIT_MODULES_INVENTORY_SEARCH_LIMIT", "500")
	if err := webkit.New(&config.Config{}).Use(inventory.Module()).Build(context.Background()); err == nil || !strings.Contains(err.Error(), "search_limit") {
		t.Fatalf("out-of-range search_limit must fail Build: %v", err)
	}
}

// L3: the list keeps working across pages with the default sort (created_at, a timestamp cursor), expands owners,
// rejects an unknown expand, and ScopeFromBody answers 422 for a scope_id that is not a UUID.
func TestL_L3_ListDefaultSortExpandAndBodyScope(t *testing.T) {
	e := newEnv(t, global(strings.Fields(allPerms)...), true)
	for _, n := range []string{"t-1", "t-2", "t-3"} {
		e.create(n, nil)
	}
	url, seen := "/api/v1/resources?page_size=2&expand=owner_user", 0
	for url != "" {
		w := e.do("GET", url, "", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", url, w.Code, w.Body.String())
		}
		seen += len(w.json()["items"].([]any))
		url = ""
		if tok, _ := w.json()["next_page_token"].(string); tok != "" {
			url = "/api/v1/resources?page_size=2&expand=owner_user&page_token=" + tok
		}
	}
	if seen != 3 {
		t.Fatalf("default sort pages saw %d rows, want 3", seen)
	}
	if w := e.do("GET", "/api/v1/resources?expand=secrets", "", nil, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown expand: %d", w.Code)
	}
	if w := e.create("bad-scope", map[string]any{"scope_id": "not-a-uuid"}); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("non-UUID scope_id: %d %s", w.Code, w.Body.String())
	}
}
