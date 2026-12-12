package settings_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/internal/core/search"
	"github.com/hieunyit/webkit/go/internal/core/system"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// CFG-8.1: features.csv_import / inbox / saved_filters and privacy.notice switch the routes off (404) and
// GET /meta reports the flags so the UI can hide the matching screens.
func TestCFG81_FeatureFlagsGateRoutes(t *testing.T) {
	routes := []struct{ method, path, feature string }{
		{"GET", "/api/v1/imports", "csv_import"},
		{"GET", "/api/v1/import-kinds/x/template", "csv_import"},
		{"GET", "/api/v1/me/notifications", "inbox"},
		{"GET", "/api/v1/me/notifications:count", "inbox"},
		{"GET", "/api/v1/me/saved-filters", "saved_filters"},
		{"POST", "/api/v1/me/privacy-notice:acknowledge", "privacy_notice"},
	}
	for _, off := range []bool{true, false} {
		yml := "app: {name: Demo, base_url: \"http://localhost:8080\", deploy_env: dev}\n"
		if off {
			yml += "features: {csv_import: false, inbox: false, saved_filters: false}\nprivacy: {notice: false}\n"
		}
		pool := testPool(t)
		app := webkit.New(loadCfg(t, yml)).Middleware(contract.Middleware(t)).UseCore(dataio.Component(), notify.Component(), search.Component(), privacy.Component(), system.Component()).
			SetDeps(func(d *module.Deps) {
				d.DB, d.Tx, d.Authz, d.Jobs, d.Audit = pool, db.Tx{Pool: pool}, allowAll{}, &fakeJobs{}, &fakeAudit{}
			})
		if err := app.Build(context.Background()); err != nil {
			t.Fatalf("build: %v", err)
		}
		h := app.Handler()
		do := func(method, path string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, path, nil)
			r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		for _, rt := range routes {
			got := do(rt.method, rt.path).Code
			if off && got != http.StatusNotFound {
				t.Errorf("flag off: %s %s = %d, want 404", rt.method, rt.path, got)
			}
			if !off && got == http.StatusNotFound && rt.feature != "csv_import" {
				t.Errorf("flag on: %s %s must not be 404", rt.method, rt.path)
			}
		}
		meta := do("GET", "/api/v1/meta").Body.String()
		wantFlag := `"inbox":true`
		if off {
			wantFlag = `"inbox":false`
		}
		if !strings.Contains(meta, wantFlag) || !strings.Contains(meta, `"privacy_notice":`+map[bool]string{true: "false", false: "true"}[off]) {
			t.Errorf("off=%v: /meta features wrong: %s", off, meta)
		}
	}
}
