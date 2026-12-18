package webkit

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/platform/config"
)

func TestSEC02_SEC21_SPAHeaders(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><div id=root></div>"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := spaChain(dir, middleware.SecurityHeadersOptions{EnableHSTS: true})
	for _, p := range []string{"/", "/resources/42"} { // index + client route fallback
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: status %d", p, rec.Code)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: CSP %q lacks %q", p, csp, want)
			}
		}
		if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
			t.Errorf("%s: CSP must not allow unsafe-inline/eval: %q", p, csp)
		}
		for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "strict-origin-when-cross-origin",
			"Cross-Origin-Opener-Policy": "same-origin", "Cross-Origin-Resource-Policy": "same-origin"} {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s: %s=%q want %q", p, k, got, v)
			}
		}
		if rec.Header().Get("Strict-Transport-Security") == "" || rec.Header().Get("Permissions-Policy") == "" {
			t.Errorf("%s: missing HSTS/Permissions-Policy", p)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/nope", nil))
	if rec.Code != 404 {
		t.Fatalf("api path must not fall back to index.html: %d", rec.Code)
	}
}

func TestPRIV06_AnonymizeCopyRefusesProduction(t *testing.T) {
	// B1: the gate uses config.IsProductionEnv, which fails closed (unset and unknown values are production).
	for _, env := range []string{"production", "prod", "PRODUCTION", " Prod ", "", "prd"} {
		if !config.IsProductionEnv(env) {
			t.Errorf("%q must be treated as production", env)
		}
		app := New(&config.Config{})
		app.cfg.App.DeployEnv = env
		if err := app.cliAnonymize(t.Context()); err == nil || !strings.Contains(err.Error(), "PRIV-06") {
			t.Errorf("anonymize-copy with deploy_env %q: got %v", env, err)
		}
	}
	for _, env := range []string{"staging", "dev", "Test"} {
		if config.IsProductionEnv(env) {
			t.Errorf("%q is not production", env)
		}
	}
}

func TestRunCommandUnknown(t *testing.T) {
	app := New(&config.Config{})
	if err := app.RunCommand(t.Context(), "bogus", nil); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("got %v", err)
	}
}
