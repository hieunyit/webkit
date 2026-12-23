package settings_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/settings"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// A stored setting that cannot be read is shown empty, and a partial update is refused instead of replacing the
// stored value with only the fields of the request.
func TestUnreadableStoredSetting(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	const stored = `{"mfa_required": true, "idle_timeout_seconds": 1e400}`
	if _, err := pool.Exec(ctx, `INSERT INTO core.system_settings(key,value) VALUES('core.session',$1::jsonb)`, stored); err != nil {
		t.Fatal(err)
	}
	smod := settings.New()
	smod.Service().ElevatedCheck = func(context.Context) bool { return true }
	app := webkit.New(&config.Config{}).UseCore(smod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Authz, d.Jobs, d.Audit = pool, db.Tx{Pool: pool}, allowAll{}, &fakeJobs{}, &fakeAudit{}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatalf("build: %v", err)
	}
	h := app.Handler()
	uid := uuid.New()
	do := func(method, body, ifMatch string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/settings", strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/merge-patch+json")
		}
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uid}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	c := metrics.BestEffortFailures.WithLabelValues(metrics.OpStoredDecode)
	count := func() float64 {
		var m dto.Metric
		if err := c.Write(&m); err != nil {
			t.Fatal(err)
		}
		return m.GetCounter().GetValue()
	}
	before := count()
	w := do(http.MethodGet, "", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"session":null`) {
		t.Fatalf("GET: %d %s", w.Code, w.Body.String())
	}
	if count() <= before {
		t.Fatal("GET did not count the unreadable setting")
	}

	w = do(http.MethodPatch, `{"core":{"session":{"idle_timeout_seconds":900}}}`, `"v1"`)
	if w.Code != 500 || !strings.Contains(w.Body.String(), `"internal"`) {
		t.Fatalf("PATCH: %d %s", w.Code, w.Body.String())
	}
	var kept bool
	if err := pool.QueryRow(ctx, `SELECT value=$1::jsonb FROM core.system_settings WHERE key='core.session'`, stored).Scan(&kept); err != nil || !kept {
		t.Fatalf("stored value changed (kept=%v err=%v)", kept, err)
	}

	// The same rule for the merge used by plugin settings.
	raw, ferrs, err := smod.Service().MergeAndValidate(ctx, "/core/session", "core.session", map[string]any{"idle_timeout_seconds": 900})
	if err == nil || raw != nil || len(ferrs) != 0 {
		t.Fatalf("MergeAndValidate: raw=%s ferrs=%v err=%v", raw, ferrs, err)
	}

	// Repair: a patch that names every field replaces the unreadable value.
	w = do(http.MethodPatch, `{"core":{"session":{"idle_timeout_seconds":900,"absolute_timeout_seconds":3600,"mfa_required":true}}}`, `"v1"`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"idle_timeout_seconds":900`) {
		t.Fatalf("full PATCH: %d %s", w.Code, w.Body.String())
	}

	// Repair: null removes the override, the default applies again.
	if _, err := pool.Exec(ctx, `UPDATE core.system_settings SET value=$1::jsonb WHERE key='core.session'`, stored); err != nil {
		t.Fatal(err)
	}
	w = do(http.MethodPatch, `{"core":{"session":null}}`, `"v2"`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"idle_timeout_seconds":1800`) {
		t.Fatalf("null PATCH: %d %s", w.Code, w.Body.String())
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.system_settings WHERE key='core.session'`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("override not removed: rows=%d err=%v", rows, err)
	}
}
