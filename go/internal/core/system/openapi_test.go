package system_test

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/api"
	"github.com/hieunyit/webkit/go/internal/core/system"
	"github.com/hieunyit/webkit/go/module"
)

type specModule struct {
	module.Base
	name string
	spec []byte
}

func (s specModule) Name() string    { return s.name }
func (s specModule) OpenAPI() []byte { return s.spec }

const modA = `openapi: 3.1.0
info: {title: A, version: "1"}
servers: [{url: /api/v1}]
tags: [{name: a}]
security: [{cookieAuth: []}]
paths:
  /items:
    get:
      operationId: listAItems
      tags: [a]
      responses:
        200:
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Item'}
        default: {$ref: '../../api/core.openapi.yaml#/components/responses/BadRequest'}
components:
  schemas:
    Item: {type: object, properties: {id: {$ref: '../../api/core.openapi.yaml#/components/schemas/Id'}}}
`

const modB = `openapi: 3.1.0
info: {title: B, version: "1"}
servers: [{url: /api/v1/b}]
paths:
  /items/{item_id}:
    get:
      operationId: getBItem
      responses:
        '200':
          description: ok
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Item'}
components:
  schemas:
    Item: {type: object}
`

func mergedDoc(t *testing.T, mods ...system.ModuleSpec) map[string]any {
	t.Helper()
	b, err := system.MergeOpenAPI(api.CoreSpec, mods)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestL_X5_MergeNamespacesAndPrefixes(t *testing.T) {
	doc := mergedDoc(t, system.ModuleSpec{Module: "a", Spec: []byte(modA)}, system.ModuleSpec{Module: "b", Spec: []byte(modB)})
	paths := doc["paths"].(map[string]any)
	if _, ok := paths["/meta"]; !ok {
		t.Fatal("core paths lost")
	}
	get := paths["/items"].(map[string]any)["get"].(map[string]any)
	ref := get["responses"].(map[string]any)["200"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)["$ref"]
	if ref != "#/components/schemas/a.Item" {
		t.Fatalf("local ref not namespaced: %v", ref)
	}
	if get["responses"].(map[string]any)["default"].(map[string]any)["$ref"] != "#/components/responses/BadRequest" {
		t.Fatal("core ref not rewritten to local")
	}
	if get["security"] == nil {
		t.Fatal("module-level security not applied to its operations")
	}
	if _, ok := paths["/b/items/{item_id}"]; !ok {
		t.Fatal("module mount prefix (servers /api/v1/b) not applied")
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	for _, n := range []string{"a.Item", "b.Item", "Problem"} {
		if _, ok := schemas[n]; !ok {
			t.Fatalf("component %s missing", n)
		}
	}
}

func TestL_X5_MergeConflictsFail(t *testing.T) {
	cases := map[string]string{
		"core route": `openapi: 3.1.0
info: {title: x, version: "1"}
paths: {/meta: {get: {operationId: myMeta, responses: {'200': {description: ok}}}}}`,
		"operationId": `openapi: 3.1.0
info: {title: x, version: "1"}
paths: {/zz: {get: {operationId: getMeta, responses: {'200': {description: ok}}}}}`,
		"external ref": `openapi: 3.1.0
info: {title: x, version: "1"}
paths: {/zz: {get: {responses: {'200': {$ref: 'other.yaml#/components/responses/X'}}}}}`,
		"dangling ref": `openapi: 3.1.0
info: {title: x, version: "1"}
paths: {/zz: {get: {responses: {'200': {$ref: '#/components/responses/Nope'}}}}}`,
		"foreign server": `openapi: 3.1.0
info: {title: x, version: "1"}
servers: [{url: /other}]
paths: {}`,
	}
	for name, spec := range cases {
		if _, err := system.MergeOpenAPI(api.CoreSpec, []system.ModuleSpec{{Module: "x", Spec: []byte(spec)}}); err == nil {
			t.Errorf("%s: expected merge error", name)
		}
	}
	// Two modules declaring the same route template (param names differ) also conflict.
	dup := strings.Replace(modB, "servers: [{url: /api/v1/b}]", "servers: [{url: /api/v1}]", 1)
	dup2 := strings.ReplaceAll(strings.ReplaceAll(dup, "getBItem", "getCItem"), "item_id", "id")
	if _, err := system.MergeOpenAPI(api.CoreSpec, []system.ModuleSpec{{Module: "b", Spec: []byte(dup)}, {Module: "c", Spec: []byte(dup2)}}); err == nil {
		t.Error("duplicate module route: expected error")
	}
}

// The real example module spec (plugins/inventory/api) merges cleanly with the real core spec.
func TestL_X5_MergeInventoryExample(t *testing.T) {
	spec, err := os.ReadFile("../../../../plugins/inventory/api/inventory.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := system.MergeOpenAPI(api.CoreSpec, []system.ModuleSpec{{Module: "inventory", Spec: spec}})
	if err != nil {
		t.Fatalf("merge inventory: %v", err)
	}
	if strings.Contains(string(b), "core.openapi.yaml") {
		t.Fatal("file refs left in merged spec")
	}
	doc := mergedDoc(t, system.ModuleSpec{Module: "inventory", Spec: spec})
	if _, ok := doc["paths"].(map[string]any)["/resources/{resource_id}"]; !ok {
		t.Fatal("inventory paths missing")
	}
	if _, ok := doc["components"].(map[string]any)["schemas"].(map[string]any)["inventory.Resource"]; !ok {
		t.Fatal("inventory.Resource missing")
	}
}

func TestL_X5_DocsHandlerAndRegistry(t *testing.T) {
	smod := system.New()
	if err := smod.SetRegistry(module.Registry{Modules: []module.Module{smod, specModule{name: "a", spec: []byte(modA)}}}); err != nil {
		t.Fatalf("SetRegistry: %v", err)
	}
	h := smod.DocsHandler("")

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/docs", nil))
	body := w.Body.String()
	if w.Code != 200 || w.Header().Get("Content-Security-Policy") != system.DocsCSP || !strings.Contains(body, "<redoc spec-url=") {
		t.Fatalf("docs page: %d %q", w.Code, body)
	}
	if regexp.MustCompile(`<script(?:[^>]*)>[^<]+</script>`).MatchString(body) || !strings.Contains(system.DocsCSP, "script-src 'self';") {
		t.Fatal("docs page must not need inline script")
	}
	src := regexp.MustCompile(`<script type="module" src="([^"]+)"`).FindStringSubmatch(body)
	spec := regexp.MustCompile(`spec-url="([^"]+)"`).FindStringSubmatch(body)
	if src == nil || spec == nil {
		t.Fatal("asset/spec url missing")
	}

	// Asset: gzip when accepted, plain otherwise.
	r := httptest.NewRequest(http.MethodGet, strings.ReplaceAll(src[1], "&amp;", "&"), nil)
	r.Header.Set("Accept-Encoding", "gzip, br")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("asset gzip: %d %v", w.Code, w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := io.ReadAll(zr)
	if !strings.Contains(string(js[:400]), "Redoc") {
		t.Fatal("asset is not redoc")
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, src[1], nil))
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "" || w.Body.Len() < 1_000_000 {
		t.Fatalf("asset plain: %d %d", w.Code, w.Body.Len())
	}

	// Merged spec, via the page URL and the clean /api/openapi.json path.
	for _, u := range []string{spec[1], "/api/openapi.json"} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, u, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"/items"`) || !strings.Contains(w.Body.String(), `"a.Item"`) {
			t.Fatalf("%s: %d", u, w.Code)
		}
	}

	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/docs?asset=../../etc", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown asset: %d", w.Code)
	}

	// A module whose spec conflicts with the core makes SetRegistry (startup) fail.
	bad := specModule{name: "bad", spec: []byte("openapi: 3.1.0\ninfo: {title: x, version: '1'}\npaths: {/meta: {get: {responses: {'200': {description: ok}}}}}\n")}
	if err := system.New().SetRegistry(module.Registry{Modules: []module.Module{bad}}); err == nil {
		t.Fatal("conflicting module spec must fail SetRegistry")
	}
}

func TestL_X5_DocsCoreYAML(t *testing.T) {
	w := httptest.NewRecorder()
	system.New().DocsHandler("").ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/docs/core.openapi.yaml", nil))
	if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "openapi:") {
		t.Fatalf("core yaml: %d", w.Code)
	}
}

// M5 (A69, PLT-07): /api/docs shows a changelog built from info.x-changelog of the core and every module spec.
func TestM_8_DocsChangelog(t *testing.T) {
	spec, err := os.ReadFile("../../../../plugins/inventory/api/inventory.openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	smod := system.New()
	if err := smod.SetRegistry(module.Registry{Modules: []module.Module{specModule{name: "inventory", spec: spec}}}); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	smod.DocsHandler("").ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/openapi.json", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("OpenAPI response status: %d", w.Code)
	}
	var doc struct {
		Info struct {
			Version     string `json:"version"`
			Description string `json:"description"`
			Changelog   []struct {
				Version string   `json:"version"`
				Changes []string `json:"changes"`
			} `json:"x-changelog"`
		} `json:"info"`
	}
	if err := json.NewDecoder(w.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Info.Changelog) == 0 || doc.Info.Changelog[0].Version != doc.Info.Version {
		t.Fatalf("latest changelog entry must match %s", doc.Info.Version)
	}
	desc := doc.Info.Description
	latest := strings.Join(doc.Info.Changelog[0].Changes, "\n")
	for _, want := range []string{"/scope-kinds", "/scopes:search", "is_step_up_required", "type machine"} {
		if !strings.Contains(latest, want) || !strings.Contains(desc, want) {
			t.Errorf("latest and rendered changelogs must include %q", want)
		}
	}
	for _, want := range []string{"## Changelog", "### core", "### inventory", "**1.0.0** (2026-12-15)", "include_hidden_count"} {
		if !strings.Contains(desc, want) {
			t.Fatalf("description lacks %q:\n%s", want, desc)
		}
	}
	if strings.Index(desc, "### core") > strings.Index(desc, "### inventory") {
		t.Fatal("core changelog first, then modules in registration order")
	}
}
