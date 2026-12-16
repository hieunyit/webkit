package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type testSettings struct{ enabled bool }

func (s testSettings) Get(context.Context, string) (json.RawMessage, error) { return nil, nil }
func (s testSettings) GetInto(_ context.Context, _ string, into any) error {
	v := into.(*struct {
		Enabled bool `json:"is_enabled"`
	})
	v.Enabled = s.enabled
	return nil
}

type denyAuthz struct{}

func (denyAuthz) Check(context.Context, string, *module.ScopeRef) error {
	return module.ErrPermissionDenied
}
func (denyAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{}, nil
}

func TestMCP_RequiresUserOwnedWebkitToken(t *testing.T) {
	id := uuid.New()
	m := &Module{cfg: &config.Config{}, deps: module.Deps{Settings: testSettings{enabled: true}, Authz: denyAuthz{}}}
	m.server = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	m.deps.Settings = testSettings{enabled: true}
	for name, token := range map[string]*auth.TokenInfo{
		"personal token": {ID: uuid.New(), OwnerType: auth.OwnerUser, OwnerID: id},
		"service token":  {ID: uuid.New(), OwnerType: auth.OwnerServiceAccount, OwnerID: id},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := auth.WithToken(context.Background(), token)
			ctx = module.WithActor(ctx, module.Actor{SubjectType: token.OwnerType, ID: id})
			r := httptest.NewRequest(http.MethodPost, "/mcp", nil).WithContext(ctx)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			m.Handler().ServeHTTP(w, r)
			if name == "service token" && w.Code != http.StatusUnauthorized {
				t.Fatalf("service token status = %d", w.Code)
			}
			if name == "personal token" && w.Code != http.StatusForbidden {
				t.Fatalf("personal token without mcp:connect status = %d", w.Code)
			}
		})
	}
}

func TestMCP_DisabledByCoreSetting(t *testing.T) {
	m := &Module{cfg: &config.Config{}, deps: module.Deps{Settings: testSettings{enabled: false}}}
	r := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("disabled endpoint status = %d", w.Code)
	}
}

func TestMCP_OriginValidation(t *testing.T) {
	for _, tc := range []struct {
		name, origin string
		want         bool
	}{
		{name: "non-browser client", want: true},
		{name: "same origin", origin: "https://app.example.com", want: true},
		{name: "wrong host", origin: "https://attacker.example.com", want: false},
		{name: "wrong scheme", origin: "http://app.example.com", want: false},
		{name: "path", origin: "https://app.example.com/path", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "/mcp", nil)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if got := validOrigin(r, "https://app.example.com"); got != tc.want {
				t.Fatalf("validOrigin = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMCP_StrictToolSchemas(t *testing.T) {
	for name, tc := range map[string]struct {
		schema string
		valid  bool
	}{
		"empty strict object":   {schema: `{"type":"object","properties":{},"additionalProperties":false}`, valid: true},
		"typed strict object":   {schema: `{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`, valid: true},
		"additional properties": {schema: `{"type":"object","properties":{},"additionalProperties":true}`},
		"properties null":       {schema: `{"type":"object","properties":null,"additionalProperties":false}`},
		"properties omitted":    {schema: `{"type":"object","additionalProperties":false}`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := strictSchema([]byte(tc.schema)); got != tc.valid {
				t.Fatalf("strictSchema = %v, want %v", got, tc.valid)
			}
		})
	}
}
