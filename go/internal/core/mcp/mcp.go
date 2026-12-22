// Package mcp exposes Webkit's stateless MCP surface using scoped, user-owned Webkit API tokens.
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/search"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	logx "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type Module struct {
	module.Base
	cfg         *config.Config
	deps        module.Deps
	server      http.Handler
	gate        plugingate.Gate
	tools       []registeredTool
	privacyGate func(http.Handler) http.Handler
	// search is the core search service (GET /search): webkit_search goes through it, so MCP gets the same plugin
	// gate, provider isolation and ScopedSearchProvider rule as REST. nil: the tool is not offered.
	search SearchFunc
	// tokenScope resolves the scope of a scope-locked API token (rbac.Service.TokenScope). nil: scope-locked tokens
	// are refused (fail closed).
	tokenScope func(context.Context) (*module.ScopeRef, bool)
}

// SearchFunc is search.Service.Search.
type SearchFunc func(ctx context.Context, q string, types []string, scope *module.ScopeRef) ([]search.SearchResult, error)

type registeredTool struct {
	module string
	tool   module.MCPTool
	name   string
}

func New(cfg *config.Config) *Module {
	return &Module{cfg: cfg}
}

func (*Module) Name() string { return "mcp" }
func (*Module) Permissions() []module.Permission {
	return []module.Permission{{Code: "mcp:connect", Description: module.I18n{"vi": "Kết nối MCP bằng API token cá nhân", "en": "Connect to MCP with a personal API token"}, DefaultRoles: []string{"owner"}}}
}
func (*Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{module.Action("mcp.tool_call", "Gọi công cụ MCP", "MCP tool call").WithFields("tool", "permission", "credential_id", "credential_prefix", "credential_name", "duration_ms", "panic")}
}
func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.deps = d
	if m.deps.Users == nil || m.deps.Authz == nil {
		return errors.New("mcp requires core user and authorization services")
	}
	m.server = mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server { return m.newServer(r.Context()) }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	if m.privacyGate != nil {
		m.server = m.privacyGate(m.server)
	}
	return nil
}

func (m *Module) SetPluginGate(g plugingate.Gate) { m.gate = g }

// SetSearch wires the core search service used by webkit_search.
func (m *Module) SetSearch(fn SearchFunc) { m.search = fn }

// SetTokenScope wires the resolver of a scope-locked token's scope (rbac.Service.TokenScope).
func (m *Module) SetTokenScope(fn func(context.Context) (*module.ScopeRef, bool)) { m.tokenScope = fn }

// requestScope is the scope an MCP request runs in: nil for an unscoped token, the token's own scope for a
// scope-locked one. ok=false: a scope-locked token whose scope cannot be resolved (callers fail closed).
func (m *Module) requestScope(ctx context.Context) (*module.ScopeRef, bool) {
	tok, has := auth.TokenFrom(ctx)
	if !has || tok == nil || tok.ScopeID == nil {
		return nil, true
	}
	if m.tokenScope == nil {
		return nil, false
	}
	scope, ok := m.tokenScope(ctx)
	if !ok || scope == nil || scope.ID != *tok.ScopeID {
		return nil, false
	}
	return scope, true
}

// canConnect checks mcp:connect where the token works: system-wide for an unscoped token, at the token's own scope
// for a scope-locked one (as POST /me/api-tokens checked it when the token was issued). A scope-locked token never
// passes a system-wide check (rbac), so Check(nil) would refuse every scoped token.
func (m *Module) canConnect(ctx context.Context) bool {
	scope, ok := m.requestScope(ctx)
	return ok && m.deps.Authz.Check(ctx, "mcp:connect", scope) == nil
}

// SetPrivacyGate applies the core privacy-notice requirement after auth middleware maps the API token to a Webkit actor.
func (m *Module) SetPrivacyGate(gate func(http.Handler) http.Handler) { m.privacyGate = gate }

func (m *Module) enabled(ctx context.Context) bool {
	if m.deps.Settings == nil {
		return false
	}
	var value struct {
		Enabled bool `json:"is_enabled"`
	}
	return m.deps.Settings.GetInto(ctx, "core.mcp", &value) == nil && value.Enabled
}

func (m *Module) SetRegistry(r module.Registry) error {
	seen := map[string]bool{"webkit_me": true}
	for _, named := range r.Extensions {
		for _, provider := range named.MCPTools {
			for _, tool := range provider.MCPTools() {
				if !tool.ReadOnly || tool.Permission == "" || tool.Validate == nil || tool.Call == nil || !strictSchema(tool.InputSchema) {
					return fmt.Errorf("MCP tool %s.%s must be read-only, permission-bound and provide strict input schema, validator and handler", named.Module, tool.Name)
				}
				if !mcpToolPart.MatchString(named.Module) || !mcpToolPart.MatchString(tool.Name) {
					return fmt.Errorf("invalid MCP tool name %s.%s", named.Module, tool.Name)
				}
				name := named.Module + "_" + tool.Name
				if seen[name] {
					return fmt.Errorf("duplicate MCP tool %q", name)
				}
				seen[name] = true
				m.tools = append(m.tools, registeredTool{module: named.Module, tool: tool, name: name})
			}
		}
	}
	return nil
}

var mcpToolPart = regexp.MustCompile(`^[a-z][a-z0-9_]{1,50}$`)

func strictSchema(raw json.RawMessage) bool {
	var schema struct {
		Type                 string          `json:"type"`
		AdditionalProperties *bool           `json:"additionalProperties"`
		Properties           json.RawMessage `json:"properties"`
	}
	if json.Unmarshal(raw, &schema) != nil || schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		return false
	}
	var properties map[string]json.RawMessage
	return json.Unmarshal(schema.Properties, &properties) == nil && properties != nil
}

func (m *Module) newServer(ctx context.Context) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "webkit", Version: "1.0.0"}, &mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}})
	if !m.canConnect(ctx) {
		return s
	}
	s.AddTool(&mcp.Tool{Name: "webkit_me", Description: "Return the authenticated Webkit user's own basic profile.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}, m.auditTool("webkit_me", "", "mcp:connect", m.handleMe))
	if m.search != nil {
		s.AddTool(&mcp.Tool{Name: "webkit_search", Description: "Search records visible to the authenticated Webkit user.", InputSchema: map[string]any{"type": "object", "required": []string{"q"}, "properties": map[string]any{"q": map[string]any{"type": "string", "minLength": 2, "maxLength": 200}}, "additionalProperties": false}}, m.auditTool("webkit_search", "", "mcp:connect", m.handleSearch))
	}
	if m.deps.Datasets != nil {
		s.AddTool(&mcp.Tool{Name: "webkit_dataset_catalog", Description: "List datasets the authenticated user is allowed to query.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}, m.auditTool("webkit_dataset_catalog", "", "mcp:connect", m.handleDatasetCatalog))
		s.AddTool(&mcp.Tool{Name: "webkit_dataset_query", Description: "Run a permission-filtered bounded query against one registered Webkit dataset.", InputSchema: map[string]any{"type": "object", "required": []string{"id", "query"}, "properties": map[string]any{"id": map[string]any{"type": "string", "minLength": 3, "maxLength": 96}, "query": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"metrics": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 20}, "group_by": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 20}, "filters": map[string]any{"type": "array", "maxItems": 50}, "start_at": map[string]any{"type": "string", "format": "date-time"}, "end_at": map[string]any{"type": "string", "format": "date-time"}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 500}}}}, "additionalProperties": false}}, m.auditTool("webkit_dataset_query", "", "mcp:connect", m.handleDatasetQuery))
	}
	for _, registered := range m.tools {
		entry := registered
		// Module tools are checked system-wide: MCPTool.Call is not told a scope, so a scope-locked token (which never
		// passes a system-wide check) gets none of them rather than a tool that might read beyond its scope.
		if !plugingate.Active(m.gate, entry.module) || m.deps.Authz.Check(ctx, entry.tool.Permission, nil) != nil {
			continue
		}
		var schema any
		if json.Unmarshal(entry.tool.InputSchema, &schema) != nil {
			continue
		}
		s.AddTool(&mcp.Tool{Name: entry.name, Description: entry.tool.Description, InputSchema: schema}, m.auditTool(entry.name, entry.module, entry.tool.Permission, func(callCtx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if !plugingate.Active(m.gate, entry.module) || m.deps.Authz.Check(callCtx, entry.tool.Permission, nil) != nil {
				return nil, errors.New("permission denied")
			}
			if len(req.Params.Arguments) > 64<<10 {
				return nil, errors.New("tool arguments exceed size limit")
			}
			if err := entry.tool.Validate(req.Params.Arguments); err != nil {
				return nil, errors.New("invalid tool arguments")
			}
			result, err := entry.tool.Call(callCtx, req.Params.Arguments)
			if err != nil {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Tool execution failed"}}, IsError: true}, nil
			}
			data, err := json.Marshal(result)
			if err != nil || len(data) > 1<<20 {
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Tool response unavailable"}}, IsError: true}, nil
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}, StructuredContent: result}, nil
		}))
	}
	return s
}

// auditTool wraps a tool handler: the call runs with panic recovery and is audited (mcp.tool_call) whatever its outcome.
// owner is the module that contributed the tool ("" for the core tools).
func (m *Module) auditTool(name, owner, permission string, next mcp.ToolHandler) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		started := time.Now()
		result, panicked, callErr := m.callRecovered(ctx, name, owner, next, req)
		outcome := "success"
		if callErr != nil || result != nil && result.IsError {
			outcome = "failure"
		}
		changes := map[string]any{"tool": name, "permission": permission, "duration_ms": time.Since(started).Milliseconds()}
		if panicked {
			changes["panic"] = true
		}
		if credential, ok := auth.TokenFrom(ctx); ok {
			changes["credential_id"] = credential.ID.String()
			changes["credential_prefix"] = credential.Prefix
			changes["credential_name"] = credential.Name
		}
		_, auditErr := module.Write(ctx, m.deps, func(_ pgx.Tx) (struct{}, *module.Change, error) {
			return struct{}{}, &module.Change{Audit: module.AuditEntry{Action: "mcp.tool_call", TargetType: "mcp_tool_call", TargetID: uuid.New(), Changes: changes, Result: outcome}}, nil
		})
		if auditErr != nil {
			return nil, errors.New("MCP audit unavailable")
		}
		return result, callErr
	}
}

// callRecovered runs one tool call. A panic (module or plugin code) is turned into an error result for this call only,
// logged with its stack, and for a plugin reported to the plugin runtime (webkit_plugin_panics_total{kind="mcp"},
// breaker); the request, the other tools and the process carry on.
func (m *Module) callRecovered(ctx context.Context, name, owner string, next mcp.ToolHandler, req *mcp.CallToolRequest) (result *mcp.CallToolResult, panicked bool, err error) {
	defer func() {
		if v := recover(); v != nil {
			panicked = true
			if r, ok := m.gate.(plugingate.PanicReporter); ok && owner != "" && m.gate.IsPlugin(owner) {
				r.RecordPanic(owner, "mcp", v)
			} else {
				logx.FromContext(ctx).Error("MCP tool panicked", "name", name, "module", owner, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			}
			result, err = &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Tool execution failed"}}, IsError: true}, nil
		}
	}()
	result, err = next(ctx, req)
	return result, false, err
}

// searchHit is one webkit_search result (the fields of GET /search's SearchResult).
type searchHit struct {
	Type     string    `json:"type"`
	Module   string    `json:"module"`
	ID       uuid.UUID `json:"id"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle,omitempty"`
	Link     string    `json:"link_path"`
}

func (m *Module) handleSearch(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input struct {
		Q string `json:"q"`
	}
	if err := decodeStrict(req.Params.Arguments, &input); err != nil || utf8.RuneCountInString(input.Q) < 2 || utf8.RuneCountInString(input.Q) > 200 {
		return nil, errors.New("invalid search query")
	}
	// Same path as GET /search: a scope-locked token searches as GET /search?scope=<token scope>, so only
	// ScopedSearchProviders are asked, restricted to that scope; providers that cannot prove their hits lie in the
	// scope (core users/groups, plain SearchProviders) are skipped.
	scope, ok := m.requestScope(ctx)
	if !ok {
		return nil, errors.New("token scope unavailable")
	}
	hits, err := m.search(ctx, input.Q, nil, scope)
	if err != nil {
		return nil, errors.New("search unavailable")
	}
	results := make([]searchHit, 0, len(hits))
	for _, h := range hits {
		results = append(results, searchHit{Type: h.Kind, Module: h.Module, ID: h.ID, Title: h.Title, Subtitle: h.Subtitle, Link: h.Link})
	}
	return m.toolResult(results)
}

func (m *Module) handleDatasetCatalog(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	if err := decodeStrict(req.Params.Arguments, &struct{}{}); err != nil {
		return nil, errors.New("invalid tool arguments")
	}
	items, err := m.deps.Datasets.Catalog(ctx)
	if err != nil {
		return nil, errors.New("dataset catalog unavailable")
	}
	return m.toolResult(items)
}

func (m *Module) handleDatasetQuery(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input struct {
		ID    string              `json:"id"`
		Query module.DatasetQuery `json:"query"`
	}
	if err := decodeStrict(req.Params.Arguments, &input); err != nil || input.ID == "" {
		return nil, errors.New("invalid dataset query")
	}
	result, err := m.deps.Datasets.Query(ctx, input.ID, input.Query)
	if err != nil {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Dataset query denied or invalid"}}, IsError: true}, nil
	}
	return m.toolResult(result)
}

func decodeStrict(raw json.RawMessage, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("multiple JSON values")
	}
	return nil
}

func (m *Module) toolResult(value any) (*mcp.CallToolResult, error) {
	data, err := json.Marshal(value)
	if err != nil || len(data) > 1<<20 {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "Tool response unavailable or exceeds 1 MiB"}}, IsError: true}, nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}, StructuredContent: value}, nil
}

func (m *Module) Handler() http.Handler { return http.HandlerFunc(m.serveMCP) }

func (m *Module) serveMCP(w http.ResponseWriter, r *http.Request) {
	if !m.enabled(r.Context()) || m.server == nil {
		apierr.Write(w, r, apierr.New(apierr.CodeNotFound))
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		apierr.Write(w, r, apierr.New(apierr.CodeMethodNotAllowed))
		return
	}
	if !validOrigin(r, m.cfg.App.BaseURL) {
		apierr.Write(w, r, apierr.PermissionDenied("").WithDetail("Origin not allowed"))
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		apierr.Write(w, r, apierr.New(apierr.CodeUnsupportedMediaType).WithDetail("Content-Type must be application/json"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if r.Header.Get("Cookie") != "" {
		apierr.Write(w, r, apierr.InvalidRequest("MCP requires a user API token; cookies are not accepted"))
		return
	}
	if _, present := r.URL.Query()["access_token"]; present {
		apierr.Write(w, r, apierr.InvalidRequest("Access token in query is not accepted"))
		return
	}
	token, ok := auth.TokenFrom(r.Context())
	actor, hasActor := module.ActorFrom(r.Context())
	if !ok || token.OwnerType != auth.OwnerUser || !hasActor || actor.SubjectType != "user" || actor.ID != token.OwnerID {
		apierr.Write(w, r, apierr.Unauthenticated().WithDetail("MCP requires a user-owned Webkit API token"))
		return
	}
	if !m.canConnect(r.Context()) {
		apierr.Write(w, r, apierr.PermissionDenied("mcp:connect"))
		return
	}
	user, err := m.deps.Users.Get(r.Context(), token.OwnerID)
	if err != nil || user == nil || user.Status != "active" {
		apierr.Write(w, r, apierr.Unauthenticated().WithHeader("WWW-Authenticate", `Bearer error="invalid_token"`))
		return
	}
	m.server.ServeHTTP(w, r)
}

func (m *Module) handleMe(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	a, ok := module.ActorFrom(ctx)
	if !ok {
		return nil, errors.New("unauthenticated MCP actor")
	}
	u, err := m.deps.Users.Get(ctx, a.ID)
	if err != nil || u == nil || u.Status != "active" {
		return nil, apierr.Unauthenticated()
	}
	data, _ := json.Marshal(map[string]any{"id": u.ID, "name": u.Name, "email": u.Email, "locale": u.Locale})
	if len(data) > 1<<20 {
		return nil, errors.New("tool response exceeds size limit")
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}, StructuredContent: map[string]any{"id": u.ID, "name": u.Name, "email": u.Email, "locale": u.Locale}}, nil
}

func validOrigin(r *http.Request, baseURL string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	o, e1 := url.Parse(origin)
	b, e2 := url.Parse(baseURL)
	return e1 == nil && e2 == nil && o.User == nil && o.Path == "" && o.RawQuery == "" && o.Fragment == "" && strings.EqualFold(o.Host, b.Host) && o.Scheme == b.Scheme
}
