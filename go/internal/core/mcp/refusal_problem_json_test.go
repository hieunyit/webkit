package mcp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// The endpoint's own refusals are RFC 9457 problem+json with the stable API codes.
func TestR4_RefusalsAreProblemJSON(t *testing.T) {
	cfg := &config.Config{}
	cfg.App.BaseURL = "https://app.example.com"
	for _, tc := range []struct {
		name, method, code string
		enabled            bool
		headers            map[string]string
		status             int
	}{
		{name: "disabled", method: "POST", status: 404, code: "not_found"},
		{name: "method", method: "GET", enabled: true, status: 405, code: "method_not_allowed"},
		{name: "origin", method: "POST", enabled: true, headers: map[string]string{"Origin": "https://evil.example.com"}, status: 403, code: "permission_denied"},
		{name: "content type", method: "POST", enabled: true, status: 415, code: "unsupported_media_type"},
		{name: "cookie", method: "POST", enabled: true, headers: map[string]string{"Content-Type": "application/json", "Cookie": "a=b"}, status: 400, code: "invalid_request"},
		{name: "no token", method: "POST", enabled: true, headers: map[string]string{"Content-Type": "application/json"}, status: 401, code: "unauthenticated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &Module{cfg: cfg, deps: module.Deps{Settings: testSettings{enabled: tc.enabled}}, server: http.NotFoundHandler()}
			r := httptest.NewRequest(tc.method, "/mcp", nil)
			for k, v := range tc.headers {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			m.Handler().ServeHTTP(w, r)
			var p struct {
				Code string `json:"code"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != tc.status || p.Code != tc.code ||
				w.Header().Get("Content-Type") != "application/problem+json" {
				t.Fatalf("status %d type %q body %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
			}
		})
	}
}
