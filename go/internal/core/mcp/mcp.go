// Package mcp exposes Webkit's stateless MCP surface. OAuth bearer validation happens before the protocol SDK,
// and the only credential accepted here is a signed access token whose issuer and audience match deployment config.
package mcp

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type Module struct {
	module.Base
	cfg         *config.Config
	deps        module.Deps
	server      http.Handler
	keys        keyCache
	gate        plugingate.Gate
	tools       []registeredTool
	search      []registeredSearch
	privacyGate func(http.Handler) http.Handler
}

type registeredTool struct {
	module string
	tool   module.MCPTool
	name   string
}

type registeredSearch struct {
	module   string
	provider module.SearchProvider
}

type keyCache struct {
	mu           sync.RWMutex
	set          jose.JSONWebKeySet
	loadedAt     time.Time
	lastForcedAt time.Time
	client       *http.Client
	url          string
}

var errInsufficientScope = errors.New("MCP token requires mcp:tools scope")

func New(cfg *config.Config) *Module {
	return &Module{cfg: cfg, keys: keyCache{url: cfg.MCP.JWKSURL, client: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}}
}

func (*Module) Name() string { return "mcp" }
func (*Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{module.Action("mcp.tool_call", "Gọi công cụ MCP", "MCP tool call").WithFields("tool")}
}
func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.deps = d
	if !m.cfg.MCP.Enabled {
		return nil
	}
	if m.deps.Users == nil || m.deps.Authz == nil {
		return errors.New("mcp requires core user and authorization services")
	}
	if _, err := m.keys.refresh(context.Background(), false); err != nil {
		return fmt.Errorf("mcp JWKS initialization: %w", err)
	}
	m.server = mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server { return m.newServer(r.Context()) }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	if m.privacyGate != nil {
		m.server = m.privacyGate(m.server)
	}
	return nil
}

func (m *Module) SetPluginGate(g plugingate.Gate) { m.gate = g }

// SetPrivacyGate applies the core privacy-notice requirement after MCP maps the OAuth token to a Webkit actor.
func (m *Module) SetPrivacyGate(gate func(http.Handler) http.Handler) { m.privacyGate = gate }

func (m *Module) SetRegistry(r module.Registry) error {
	seen := map[string]bool{"webkit_me": true}
	for _, named := range r.Extensions {
		for _, provider := range named.Search {
			m.search = append(m.search, registeredSearch{module: named.Module, provider: provider})
		}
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
	s.AddTool(&mcp.Tool{Name: "webkit_me", Description: "Return the authenticated Webkit user's own basic profile.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}, m.auditTool("webkit_me", m.handleMe))
	s.AddTool(&mcp.Tool{Name: "webkit_search", Description: "Search records visible to the authenticated Webkit user.", InputSchema: map[string]any{"type": "object", "required": []string{"q"}, "properties": map[string]any{"q": map[string]any{"type": "string", "minLength": 2, "maxLength": 200}}, "additionalProperties": false}}, m.auditTool("webkit_search", m.handleSearch))
	if m.deps.Datasets != nil {
		s.AddTool(&mcp.Tool{Name: "webkit_dataset_catalog", Description: "List datasets the authenticated user is allowed to query.", InputSchema: map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}}, m.auditTool("webkit_dataset_catalog", m.handleDatasetCatalog))
		s.AddTool(&mcp.Tool{Name: "webkit_dataset_query", Description: "Run a permission-filtered bounded query against one registered Webkit dataset.", InputSchema: map[string]any{"type": "object", "required": []string{"id", "query"}, "properties": map[string]any{"id": map[string]any{"type": "string", "minLength": 3, "maxLength": 96}, "query": map[string]any{"type": "object", "additionalProperties": false, "properties": map[string]any{"metrics": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 20}, "group_by": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "maxItems": 20}, "filters": map[string]any{"type": "array", "maxItems": 50}, "start_at": map[string]any{"type": "string", "format": "date-time"}, "end_at": map[string]any{"type": "string", "format": "date-time"}, "limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 500}}}}, "additionalProperties": false}}, m.auditTool("webkit_dataset_query", m.handleDatasetQuery))
	}
	for _, registered := range m.tools {
		entry := registered
		if !plugingate.Active(m.gate, entry.module) || m.deps.Authz.Check(ctx, entry.tool.Permission, nil) != nil {
			continue
		}
		var schema any
		if json.Unmarshal(entry.tool.InputSchema, &schema) != nil {
			continue
		}
		s.AddTool(&mcp.Tool{Name: entry.name, Description: entry.tool.Description, InputSchema: schema}, m.auditTool(entry.name, func(callCtx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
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

func (m *Module) auditTool(name string, next mcp.ToolHandler) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		result, callErr := next(ctx, req)
		outcome := "success"
		if callErr != nil || result != nil && result.IsError {
			outcome = "failure"
		}
		_, auditErr := module.Write(ctx, m.deps, func(_ pgx.Tx) (struct{}, *module.Change, error) {
			return struct{}{}, &module.Change{Audit: module.AuditEntry{Action: "mcp.tool_call", TargetType: "mcp_tool_call", TargetID: uuid.New(), Changes: map[string]any{"tool": name}, Result: outcome}}, nil
		})
		if auditErr != nil {
			return nil, errors.New("MCP audit unavailable")
		}
		return result, callErr
	}
}

func (m *Module) handleSearch(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input struct {
		Q string `json:"q"`
	}
	if err := decodeStrict(req.Params.Arguments, &input); err != nil || utf8.RuneCountInString(input.Q) < 2 || utf8.RuneCountInString(input.Q) > 200 {
		return nil, errors.New("invalid search query")
	}
	results := make([]module.SearchHit, 0, 20)
	for _, entry := range m.search {
		if !plugingate.Active(m.gate, entry.module) {
			continue
		}
		hits, err := entry.provider.Search(ctx, input.Q, 5)
		if err != nil {
			continue // providers are best effort, as in the core search API
		}
		for _, hit := range hits {
			results = append(results, hit)
			if len(results) == 20 {
				return m.toolResult(results)
			}
		}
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

// ProtectedResourceMetadataHandler serves RFC 9728 metadata at the well-known resource path outside /api/v1.
func (m *Module) ProtectedResourceMetadataHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.cfg.MCP.Enabled {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resource":                 m.cfg.MCP.ResourceURI,
			"authorization_servers":    []string{m.cfg.MCP.AuthorizationServer},
			"scopes_supported":         []string{"mcp:tools"},
			"bearer_methods_supported": []string{"header"},
		})
	})
}

func (m *Module) serveMCP(w http.ResponseWriter, r *http.Request) {
	if !m.cfg.MCP.Enabled || m.server == nil {
		http.Error(w, "MCP disabled", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !validOrigin(r, m.cfg.App.BaseURL) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		http.Error(w, "application/json required", http.StatusUnsupportedMediaType)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if r.Header.Get("Cookie") != "" {
		http.Error(w, "MCP requires an OAuth bearer token", http.StatusBadRequest)
		return
	}
	actorID, err := m.actorID(r)
	if err != nil {
		metadata := strings.TrimRight(m.cfg.App.BaseURL, "/") + "/.well-known/oauth-protected-resource/mcp"
		if errors.Is(err, errInsufficientScope) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", resource_metadata="`+metadata+`", scope="mcp:tools"`)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="`+metadata+`", scope="mcp:tools"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	user, err := m.deps.Users.Get(r.Context(), actorID)
	if err != nil || user == nil || user.Status != "active" {
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	a := module.Actor{SubjectType: "user", ID: actorID, IP: r.RemoteAddr}
	ctx := module.WithActor(r.Context(), a)
	m.server.ServeHTTP(w, r.WithContext(ctx))
}

func (m *Module) actorID(r *http.Request) (uuid.UUID, error) {
	if _, present := r.URL.Query()["access_token"]; present {
		return uuid.Nil, errors.New("access token in query is not accepted")
	}
	scheme, raw, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || raw == "" || strings.HasPrefix(raw, "wk_") {
		return uuid.Nil, errors.New("OAuth bearer access token required")
	}
	token, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodRS256.Alg() {
			return nil, errors.New("unsupported signing algorithm")
		}
		kid, _ := t.Header["kid"].(string)
		key, err := m.keys.lookup(kid)
		if err != nil {
			return nil, err
		}
		return key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}), jwt.WithIssuer(m.cfg.MCP.Issuer), jwt.WithAudience(m.cfg.MCP.Audience), jwt.WithExpirationRequired(), jwt.WithLeeway(30*time.Second))
	if err != nil || !token.Valid {
		return uuid.Nil, errors.New("invalid OAuth access token")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return uuid.Nil, errors.New("invalid OAuth token claims")
	}
	audiences, err := claims.GetAudience()
	if err != nil || len(audiences) != 1 || audiences[0] != m.cfg.MCP.Audience {
		return uuid.Nil, errors.New("OAuth token audience must be restricted to the MCP resource")
	}
	if !hasToolScope(claims) {
		return uuid.Nil, errInsufficientScope
	}
	claim, ok := claims[m.cfg.MCP.UserIDClaim].(string)
	if !ok {
		return uuid.Nil, errors.New("user mapping claim missing")
	}
	id, err := uuid.Parse(claim)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, errors.New("user mapping claim is not a Webkit user id")
	}
	return id, nil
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

func (k *keyCache) lookup(kid string) (*rsa.PublicKey, error) {
	k.mu.RLock()
	key := k.find(kid)
	fresh := time.Since(k.loadedAt) < 10*time.Minute
	k.mu.RUnlock()
	if key != nil && fresh {
		return key, nil
	}
	set, err := k.refresh(context.Background(), key == nil)
	if err != nil {
		return nil, err
	}
	for _, jwk := range set.Keys {
		if jwk.KeyID == kid && (jwk.Use == "" || jwk.Use == "sig") && (jwk.Algorithm == "" || jwk.Algorithm == "RS256") {
			if p, ok := jwk.Public().Key.(*rsa.PublicKey); ok {
				return p, nil
			}
		}
	}
	return nil, errors.New("unknown signing key")
}

func (k *keyCache) find(kid string) *rsa.PublicKey {
	for _, jwk := range k.set.Keys {
		if jwk.KeyID == kid && (jwk.Use == "" || jwk.Use == "sig") && (jwk.Algorithm == "" || jwk.Algorithm == "RS256") {
			if p, ok := jwk.Public().Key.(*rsa.PublicKey); ok {
				return p
			}
		}
	}
	return nil
}

func (k *keyCache) refresh(ctx context.Context, force bool) (jose.JSONWebKeySet, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if force && len(k.set.Keys) > 0 && time.Since(k.lastForcedAt) < 30*time.Second {
		return k.set, nil
	}
	if force {
		k.lastForcedAt = time.Now()
	}
	if !force && len(k.set.Keys) > 0 && time.Since(k.loadedAt) < 10*time.Minute {
		return k.set, nil
	}
	u, err := url.Parse(k.url)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
		return jose.JSONWebKeySet{}, errors.New("JWKS URL must be absolute HTTPS")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return jose.JSONWebKeySet{}, err
	}
	resp, err := k.client.Do(req)
	if err != nil {
		return jose.JSONWebKeySet{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > 1<<20 {
		return jose.JSONWebKeySet{}, errors.New("JWKS endpoint returned an invalid response")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		return jose.JSONWebKeySet{}, errors.New("JWKS response exceeds 1 MiB")
	}
	var set jose.JSONWebKeySet
	if err := json.Unmarshal(body, &set); err != nil || len(set.Keys) == 0 {
		return jose.JSONWebKeySet{}, errors.New("JWKS response has no usable keys")
	}
	k.set, k.loadedAt = set, time.Now()
	return set, nil
}

func hasToolScope(claims jwt.MapClaims) bool {
	if raw, ok := claims["scope"].(string); ok {
		for _, scope := range strings.Fields(raw) {
			if scope == "mcp:tools" {
				return true
			}
		}
	}
	if raw, ok := claims["scp"].([]any); ok {
		for _, v := range raw {
			if scope, ok := v.(string); ok && scope == "mcp:tools" {
				return true
			}
		}
	}
	return false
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
