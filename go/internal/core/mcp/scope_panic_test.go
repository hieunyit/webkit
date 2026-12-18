package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/search"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// tokenAuthz mirrors rbac's token rule (rbac.Service.check): the permission must be on the token, and a scope-locked
// token never passes a system-wide (nil scope) check, only a check at its own scope. The owner holds every permission.
type tokenAuthz struct{}

func (tokenAuthz) Check(ctx context.Context, perm string, scope *module.ScopeRef) error {
	tok, ok := auth.TokenFrom(ctx)
	if !ok || tok == nil {
		return &module.PermissionError{Permission: perm}
	}
	allowed := false
	for _, p := range tok.Permissions {
		allowed = allowed || p == perm
	}
	if !allowed || tok.ScopeID != nil && (scope == nil || scope.ID != *tok.ScopeID) {
		return &module.PermissionError{Permission: perm}
	}
	return nil
}
func (tokenAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

type activeUsers struct{}

func (activeUsers) Get(_ context.Context, id uuid.UUID) (*module.User, error) {
	return &module.User{ID: id, Status: "active", Name: "U"}, nil
}
func (activeUsers) GetMany(context.Context, []uuid.UUID) (map[uuid.UUID]*module.User, error) {
	return nil, nil
}

type noTx struct{}

func (noTx) WithTx(ctx context.Context, fn func(pgx.Tx) error) error { return fn(nil) }

type memAudit struct{ entries []module.AuditEntry }

func (a *memAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.entries = append(a.entries, e)
	return nil
}

func scopedCtx(scopeID *uuid.UUID, perms ...string) context.Context {
	owner := uuid.New()
	tok := &auth.TokenInfo{ID: uuid.New(), OwnerType: auth.OwnerUser, OwnerID: owner, Permissions: perms, ScopeModule: "inv", ScopeID: scopeID}
	ctx := auth.WithToken(context.Background(), tok)
	return module.WithActor(ctx, module.Actor{SubjectType: "user", ID: owner})
}

func resolver(kind string) func(context.Context) (*module.ScopeRef, bool) {
	return func(ctx context.Context) (*module.ScopeRef, bool) {
		tok, _ := auth.TokenFrom(ctx)
		if tok == nil || tok.ScopeID == nil {
			return nil, true
		}
		return &module.ScopeRef{Module: "inv", Kind: kind, ID: *tok.ScopeID}, true
	}
}

// B4.2: a scope-locked token holding mcp:connect is checked at its own scope (as POST /me/api-tokens checked it), not
// system-wide, which rbac refuses for every scoped token. An unresolvable scope or a token without mcp:connect is 403.
func TestB42_ScopedTokenConnects(t *testing.T) {
	scopeID := uuid.New()
	for name, tc := range map[string]struct {
		ctx      context.Context
		resolver func(context.Context) (*module.ScopeRef, bool)
		want     int
	}{
		"unscoped token":                 {ctx: scopedCtx(nil, "mcp:connect"), want: http.StatusNoContent},
		"scoped token":                   {ctx: scopedCtx(&scopeID, "mcp:connect"), resolver: resolver("customer"), want: http.StatusNoContent},
		"scoped token without mcp perm":  {ctx: scopedCtx(&scopeID, "resource:read"), resolver: resolver("customer"), want: http.StatusForbidden},
		"scoped token, scope unresolved": {ctx: scopedCtx(&scopeID, "mcp:connect"), want: http.StatusForbidden},
		"scoped token, resolver fails": {ctx: scopedCtx(&scopeID, "mcp:connect"), want: http.StatusForbidden,
			resolver: func(context.Context) (*module.ScopeRef, bool) { return nil, false }},
		"resolver returns another scope": {ctx: scopedCtx(&scopeID, "mcp:connect"), want: http.StatusForbidden,
			resolver: func(context.Context) (*module.ScopeRef, bool) {
				return &module.ScopeRef{Module: "inv", Kind: "customer", ID: uuid.New()}, true
			}},
	} {
		t.Run(name, func(t *testing.T) {
			m := &Module{cfg: &config.Config{}, deps: module.Deps{Settings: testSettings{enabled: true}, Authz: tokenAuthz{}, Users: activeUsers{}}}
			m.server = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
			m.SetTokenScope(tc.resolver)
			r := httptest.NewRequest(http.MethodPost, "/mcp", nil).WithContext(tc.ctx)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			m.Handler().ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}

// leakySearch is a plain SearchProvider (like the core user search): its hits cannot be proven to lie in a scope.
type leakySearch struct{}

func (leakySearch) Kind() string       { return "leak" }
func (leakySearch) Label() module.I18n { return nil }
func (leakySearch) Search(context.Context, string, int) ([]module.SearchHit, error) {
	return []module.SearchHit{{ID: uuid.New(), Title: "outside scope", Link: "/leak"}}, nil
}

// scopedSearch is a ScopedSearchProvider holding one object in each of two customer scopes.
type scopedSearch struct {
	in, out uuid.UUID
	asked   []*module.ScopeRef
}

func (*scopedSearch) Kind() string       { return "resource" }
func (*scopedSearch) Label() module.I18n { return nil }
func (p *scopedSearch) Search(ctx context.Context, q string, limit int) ([]module.SearchHit, error) {
	return p.SearchIn(ctx, module.SearchQuery{Q: q, Limit: limit})
}
func (p *scopedSearch) SearchIn(_ context.Context, q module.SearchQuery) ([]module.SearchHit, error) {
	p.asked = append(p.asked, q.Scope)
	var hits []module.SearchHit
	for _, sc := range []uuid.UUID{p.in, p.out} {
		if q.Scope == nil || q.Scope.Module == "inv" && q.Scope.Kind == "customer" && q.Scope.ID == sc {
			hits = append(hits, module.SearchHit{ID: uuid.New(), Title: "resource in " + sc.String(), Link: "/resources"})
		}
	}
	return hits, nil
}

func searchTitles(t *testing.T, res *mcp.CallToolResult, err error) []string {
	t.Helper()
	if err != nil || res == nil || res.IsError {
		t.Fatalf("search failed: %v %+v", err, res)
	}
	var hits []searchHit
	if e := json.Unmarshal([]byte(res.Content[0].(*mcp.TextContent).Text), &hits); e != nil {
		t.Fatal(e)
	}
	titles := make([]string, 0, len(hits))
	for _, h := range hits {
		titles = append(titles, h.Title)
	}
	return titles
}

// B4.3: webkit_search takes the GET /search path. A scope-locked token searches as GET /search?scope=<token scope>:
// only ScopedSearchProviders, restricted to the token's scope; it cannot read the other customer's resource nor hits
// of providers that cannot prove their scope. Before the fix MCP called every provider's Search directly.
func TestB43_SearchStaysInTokenScope(t *testing.T) {
	in, out := uuid.New(), uuid.New()
	prov := &scopedSearch{in: in, out: out}
	srch := search.New()
	if err := srch.SetRegistry(module.Registry{Extensions: []module.NamedExtensions{
		{Module: "search", Extensions: module.Extensions{Search: []module.SearchProvider{leakySearch{}}}},
		{Module: "inv", Extensions: module.Extensions{Search: []module.SearchProvider{prov}}},
	}}); err != nil {
		t.Fatal(err)
	}
	m := &Module{cfg: &config.Config{}, deps: module.Deps{Authz: tokenAuthz{}}}
	m.SetSearch(srch.Service().Search)
	m.SetTokenScope(resolver("customer"))
	req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{Arguments: json.RawMessage(`{"q":"re"}`)}}

	res, err := m.handleSearch(scopedCtx(&in, "mcp:connect"), req)
	got := searchTitles(t, res, err)
	if len(got) != 1 || got[0] != "resource in "+in.String() {
		t.Fatalf("scoped token hits = %v, want only the resource in its scope", got)
	}
	if len(prov.asked) != 1 || prov.asked[0] == nil || prov.asked[0].ID != in || prov.asked[0].Kind != "customer" {
		t.Fatalf("provider asked with scope %+v", prov.asked)
	}

	// Unscoped token: same as GET /search without scope= (every provider, each applying the actor's own filter).
	res, err = m.handleSearch(scopedCtx(nil, "mcp:connect"), req)
	got = searchTitles(t, res, err)
	if len(got) != 3 || !strings.Contains(strings.Join(got, ","), "outside scope") {
		t.Fatalf("unscoped token hits = %v", got)
	}

	// A scope-locked token whose scope cannot be resolved searches nothing.
	m.SetTokenScope(nil)
	if res, err := m.handleSearch(scopedCtx(&in, "mcp:connect"), req); err == nil && res != nil && !res.IsError {
		t.Fatalf("unresolved scope searched: %+v", res)
	}
}

type panicTools struct{}

func (panicTools) MCPTools() []module.MCPTool {
	schema := json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
	ok := func(json.RawMessage) error { return nil }
	return []module.MCPTool{
		{Name: "boom", Permission: "inv:read", ReadOnly: true, InputSchema: schema, Validate: ok,
			Call: func(context.Context, json.RawMessage) (any, error) { panic("tool bug") }},
		{Name: "fine", Permission: "inv:read", ReadOnly: true, InputSchema: schema, Validate: ok,
			Call: func(context.Context, json.RawMessage) (any, error) { return map[string]any{"ok": true}, nil }},
	}
}

// B4.1: a panicking tool returns an error result for that call only, is audited as a failure marked panic, and the
// server keeps answering (the next call in the same session succeeds).
func TestB41_ToolPanicIsRecovered(t *testing.T) {
	audit := &memAudit{}
	m := &Module{cfg: &config.Config{}, deps: module.Deps{
		Settings: testSettings{enabled: true}, Authz: tokenAuthz{}, Users: activeUsers{}, Tx: noTx{}, Audit: audit,
	}}
	if err := m.SetRegistry(module.Registry{Extensions: []module.NamedExtensions{{Module: "inv", Extensions: module.Extensions{MCPTools: []module.MCPToolProvider{panicTools{}}}}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Init(context.Background(), m.deps); err != nil {
		t.Fatal(err)
	}
	ctx := scopedCtx(nil, "mcp:connect", "inv:read")
	call := func(id int, tool string) map[string]any {
		body := `{"jsonrpc":"2.0","id":` + string(rune('0'+id)) + `,"method":"tools/call","params":{"name":"` + tool + `","arguments":{}}}`
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		m.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", tool, w.Code, w.Body.String())
		}
		var out struct {
			Result map[string]any `json:"result"`
			Error  any            `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Error != nil {
			t.Fatalf("%s: %v %s", tool, err, w.Body.String())
		}
		return out.Result
	}
	if res := call(1, "inv_boom"); res["isError"] != true || !strings.Contains(toJSON(res), "Tool execution failed") || strings.Contains(toJSON(res), "tool bug") {
		t.Fatalf("panicking tool result = %v", res)
	}
	if res := call(2, "inv_fine"); res["isError"] == true {
		t.Fatalf("next call after panic = %v", res)
	}
	if len(audit.entries) != 2 {
		t.Fatalf("audit entries = %d", len(audit.entries))
	}
	first, second := audit.entries[0], audit.entries[1]
	if first.Result != "failure" || first.Changes["panic"] != true || first.Changes["tool"] != "inv_boom" {
		t.Fatalf("panic audit = %+v", first)
	}
	if second.Result != "success" || second.Changes["panic"] != nil {
		t.Fatalf("second audit = %+v", second)
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
