package mcp

import (
	"crypto/rand"
	"crypto/rsa"
	"net/http/httptest"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/platform/config"
)

func TestMCP_AudienceIssuerScopeAndWebkitUserClaim(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	cfg := &config.Config{}
	cfg.MCP.Issuer, cfg.MCP.Audience, cfg.MCP.UserIDClaim = "https://idp.example.com", "https://app.example.com/mcp", "webkit_user_id"
	m := &Module{cfg: cfg, keys: keyCache{set: jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "signing-1", Use: "sig", Algorithm: "RS256"}}}, loadedAt: time.Now()}}

	sign := func(claims jwt.MapClaims) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "signing-1"
		raw, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	validClaims := func() jwt.MapClaims {
		return jwt.MapClaims{"iss": cfg.MCP.Issuer, "aud": cfg.MCP.Audience, "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(), "scope": "openid mcp:tools", "webkit_user_id": userID.String()}
	}
	claims := validClaims()
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.Header.Set("Authorization", "Bearer "+sign(claims))
	got, err := m.actorID(r)
	if err != nil || got != userID {
		t.Fatalf("valid audience-bound token mapped to %s, %v", got, err)
	}

	for name, mutate := range map[string]func(jwt.MapClaims){
		"wrong audience":     func(c jwt.MapClaims) { c["aud"] = "https://other.example.com" },
		"multiple audiences": func(c jwt.MapClaims) { c["aud"] = []string{cfg.MCP.Audience, "https://other.example.com"} },
		"wrong issuer":       func(c jwt.MapClaims) { c["iss"] = "https://other-idp.example.com" },
		"missing MCP scope":  func(c jwt.MapClaims) { c["scope"] = "openid" },
		"expired":            func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() },
		"invalid user id":    func(c jwt.MapClaims) { c["webkit_user_id"] = "not-a-uuid" },
	} {
		t.Run(name, func(t *testing.T) {
			c := validClaims()
			mutate(c)
			request := httptest.NewRequest("POST", "/mcp", nil)
			request.Header.Set("Authorization", "Bearer "+sign(c))
			if _, err := m.actorID(request); err == nil {
				t.Fatal("expected token rejection")
			}
		})
	}
	for name, tc := range map[string]struct{ header, rawQuery string }{
		"personal API token":      {header: "Bearer wk_01234567890123456789012345678901"},
		"query token":             {header: "Bearer " + sign(validClaims()), rawQuery: "access_token=secret"},
		"encoded query token key": {header: "Bearer " + sign(validClaims()), rawQuery: "access%5Ftoken=secret"},
	} {
		t.Run(name, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/mcp", nil)
			request.Header.Set("Authorization", tc.header)
			request.URL.RawQuery = tc.rawQuery
			if _, err := m.actorID(request); err == nil {
				t.Fatal("expected credential rejection")
			}
		})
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
