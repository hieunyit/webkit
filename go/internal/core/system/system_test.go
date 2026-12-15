package system_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/system"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func TestSYS_MetaClientErrorsAndProbes(t *testing.T) {
	ctx := context.Background()
	var logBuf bytes.Buffer
	smod := system.New(system.BuildInfo{
		AppName: "webkit-demo", BrandLogo: "/brand/logo.svg", BrandPrimary: "#2563eb",
		Version: "1.0.0", Commit: "abc123", DeployEnv: "staging",
	})
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(smod)
	app.SetLogger(slog.New(slog.NewJSONHandler(&logBuf, nil)))
	app.Mount("/healthz", smod.Healthz())
	app.Mount("/metrics", smod.Metrics())
	app.Mount("/api/docs", smod.DocsHandler("/api/v1/openapi.yaml"))
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	h := app.Handler()

	// /healthz -> 200
	wH := httptest.NewRecorder()
	h.ServeHTTP(wH, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if wH.Code != http.StatusOK {
		t.Fatalf("/healthz: %d", wH.Code)
	}

	// /metrics -> Prometheus text format
	wM := httptest.NewRecorder()
	h.ServeHTTP(wM, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if wM.Code != http.StatusOK || !strings.Contains(wM.Body.String(), "webkit_up 1") {
		t.Fatalf("/metrics: %d %s", wM.Code, wM.Body.String())
	}

	// /api/docs -> HTML
	wD := httptest.NewRecorder()
	h.ServeHTTP(wD, httptest.NewRequest(http.MethodGet, "/api/docs", nil))
	if wD.Code != http.StatusOK || !strings.Contains(wD.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("/api/docs: %d", wD.Code)
	}

	// /api/v1/meta (authenticated)
	uid := uuid.New()
	rMeta := httptest.NewRequest(http.MethodGet, "/api/v1/meta", nil)
	rMeta = rMeta.WithContext(module.WithActor(rMeta.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wMeta := httptest.NewRecorder()
	h.ServeHTTP(wMeta, rMeta)
	if wMeta.Code != http.StatusOK {
		t.Fatalf("/meta: %d %s", wMeta.Code, wMeta.Body.String())
	}
	var mr system.MetaResponse
	_ = json.Unmarshal(wMeta.Body.Bytes(), &mr)
	if mr.Commit != "abc123" || mr.DeployEnv != "staging" {
		t.Fatalf("unexpected meta: %+v", mr)
	}
	if mr.Brand == nil || mr.Brand.Name == nil || *mr.Brand.Name != "webkit-demo" ||
		mr.Brand.Logo == nil || *mr.Brand.Logo != "/brand/logo.svg" ||
		mr.Brand.Primary == nil || *mr.Brand.Primary != "#2563eb" {
		t.Fatalf("unexpected meta brand: %+v", mr.Brand)
	}

	// POST /api/v1/client-errors -> 204 and redacts Bearer token & email in server log
	rErr := httptest.NewRequest(http.MethodPost, "/api/v1/client-errors",
		bytes.NewBufferString(`{"message":"Failed with Bearer secretTok123 for alice@example.com","url_path":"/users","app_version":"1.0.0"}`))
	rErr.Header.Set("Content-Type", "application/json")
	rErr = rErr.WithContext(module.WithActor(rErr.Context(), module.Actor{SubjectType: "user", ID: uid}))
	wErr := httptest.NewRecorder()
	h.ServeHTTP(wErr, rErr)
	if wErr.Code != http.StatusNoContent {
		t.Fatalf("/client-errors: %d %s", wErr.Code, wErr.Body.String())
	}
	logged := logBuf.String()
	if strings.Contains(logged, "secretTok123") || strings.Contains(logged, "alice@example.com") {
		t.Fatalf("client-errors failed to redact sensitive data: %s", logged)
	}
}
