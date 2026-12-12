package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	platlog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/platform/config"
)

func TestOPS01_HealthReadyMetaAndOPS10ClientErrors(t *testing.T) {
	// /healthz
	w := httptest.NewRecorder()
	HealthzHandler().ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != 200 {
		t.Fatalf("healthz: %d", w.Code)
	}

	// /readyz ok
	w = httptest.NewRecorder()
	ReadyzHandler(Check{Name: "db", Fn: func(context.Context) error { return nil }}).ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != 200 {
		t.Fatalf("readyz ok: %d", w.Code)
	}

	// /readyz fail -> 503 unavailable without leaking error string
	w = httptest.NewRecorder()
	ReadyzHandler(Check{Name: "db", Fn: func(context.Context) error { return errors.New("secret dsn fail") }}).ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "secret dsn") {
		t.Fatalf("readyz fail: code=%d body=%s", w.Code, w.Body.String())
	}

	// /api/v1/meta
	cfg := &config.Config{Locales: []string{"vi", "en"}, DefaultLocale: "vi", Features: map[string]bool{"inbox": true}}
	cfg.App.Name = "Demo"
	cfg.App.DeployEnv = "staging"
	w = httptest.NewRecorder()
	MetaHandler(func(context.Context) Meta {
		return MetaFromConfig(cfg, "1.0.0", []string{"auth", "iam"}, false)
	}).ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/meta", nil))
	var meta Meta
	_ = json.Unmarshal(w.Body.Bytes(), &meta)
	if w.Code != 200 || meta.AppName != "Demo" || len(meta.Modules) != 2 {
		t.Fatalf("meta: %d %+v", w.Code, meta)
	}

	// POST /client-errors strips URL query params (OPS-10)
	var logBuf bytes.Buffer
	logger := platlog.New(&logBuf, "info")
	r := httptest.NewRequest("POST", "/client-errors", strings.NewReader(`{"message":"TypeError","url":"https://app.test/reset?token=secret123"}`))
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	ClientErrorsHandler(logger).ServeHTTP(w, r)
	if w.Code != 204 || strings.Contains(logBuf.String(), "secret123") {
		t.Fatalf("client-errors: code=%d log=%s", w.Code, logBuf.String())
	}
}
