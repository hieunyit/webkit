package settings_test

import (
	"context"
	"encoding/json"
	"fmt"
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
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// A stored setting that cannot be read is shown as the value in force, and an update repairs it.
func TestUnreadableStoredSetting(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	const unreadable = `{"mfa_required": true, "idle_timeout_seconds": 1e400}`
	if _, err := pool.Exec(ctx, `INSERT INTO core.system_settings(key,value) VALUES('core.session',$1::jsonb)`, unreadable); err != nil {
		t.Fatal(err)
	}
	smod := settings.New()
	smod.Service().ElevatedCheck = func(context.Context) bool { return true }
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(smod).SetDeps(func(d *module.Deps) {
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
	// core returns the sections.core object of a settings response.
	core := func(w *httptest.ResponseRecorder) map[string]map[string]any {
		t.Helper()
		if w.Code != 200 {
			t.Fatalf("status %d %s", w.Code, w.Body.String())
		}
		var res struct {
			Sections struct {
				Core map[string]map[string]any `json:"core"`
			} `json:"sections"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res.Sections.Core
	}
	want := func(got map[string]any, exp map[string]any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(exp) {
			t.Fatalf("got %v, want %v", got, exp)
		}
	}
	corrupt := func(key, value string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO core.system_settings(key,value) VALUES($1,$2::jsonb)
			ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, key, value); err != nil {
			t.Fatal(err)
		}
	}
	stored := func(key, value string) {
		t.Helper()
		var same bool
		if err := pool.QueryRow(ctx, `SELECT value=$2::jsonb FROM core.system_settings WHERE key=$1`, key, value).Scan(&same); err != nil || !same {
			t.Fatalf("%s: stored value differs from %s (err=%v)", key, value, err)
		}
	}
	corrupt("core.password_policy", `{"min_length":1e400,"check_breached":false}`)
	corrupt("core.brand", `{"name":"x","logo":1e400}`)

	// GET shows what is enforced, schema-valid (contract middleware).
	before := count()
	got := core(do(http.MethodGet, "", ""))
	want(got["session"], map[string]any{"absolute_timeout_seconds": 43200, "idle_timeout_seconds": 1800, "mfa_required": true})
	want(got["password_policy"], map[string]any{"check_breached": true, "max_age_days": 0, "min_length": 15})
	want(got["brand"], map[string]any{"logo": "/brand/logo.svg", "name": "Webkit", "primary": "#2563eb"})
	if count() < before+3 {
		t.Fatalf("unreadable settings counted %v times, want 3", count()-before)
	}

	// A partial patch, as the System page sends it, repairs a corrupt key: the value shown plus what was written.
	w := do(http.MethodPatch, `{"core":{"session":{"idle_timeout_seconds":900},"password_policy":{"min_length":16}}}`, `"v1"`)
	got = core(w)
	want(got["session"], map[string]any{"absolute_timeout_seconds": 43200, "idle_timeout_seconds": 900, "mfa_required": true})
	stored("core.session", `{"absolute_timeout_seconds":43200,"idle_timeout_seconds":900,"mfa_required":true}`)
	stored("core.password_policy", `{"check_breached":true,"max_age_days":0,"min_length":16}`)

	// null removes the override, the default applies again.
	corrupt("core.session", unreadable)
	got = core(do(http.MethodPatch, `{"core":{"session":null}}`, `"v2"`))
	want(got["session"], map[string]any{"absolute_timeout_seconds": 28800, "idle_timeout_seconds": 1800, "mfa_required": true})
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.system_settings WHERE key='core.session'`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("override not removed: rows=%d err=%v", rows, err)
	}

	// The same repair rule for the merge used by plugin settings (the cache of this instance still holds no session row).
	corrupt("core.banner", `{"enabled":1e400}`)
	raw, ferrs, err := smod.Service().MergeAndValidate(ctx, "/core/banner", "core.banner", map[string]any{"enabled": true})
	if err != nil || len(ferrs) != 0 || !strings.Contains(string(raw), `"enabled":true`) || !strings.Contains(string(raw), `"level":"info"`) {
		t.Fatalf("MergeAndValidate: raw=%s ferrs=%v err=%v", raw, ferrs, err)
	}
}

// With a looser yaml, a partial patch over an unreadable core.session stores the strict values GET showed, not the
// yaml ones.
func TestRepairOfUnreadableSessionKeepsStrictValues(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	_, do := buildSettingsApp(t, loadCfg(t, `
app: {name: Demo, base_url: "http://localhost:8080", deploy_env: dev}
policies: {mfa_required: false, session_idle: 2h, session_absolute: 48h}
`))
	// After the app is built: building it empties the settings table.
	if _, err := pool.Exec(ctx, `INSERT INTO core.system_settings(key,value) VALUES('core.session','{"idle_timeout_seconds":1e400}'::jsonb)`); err != nil {
		t.Fatal(err)
	}
	w := do(http.MethodPatch, "/api/v1/settings", `{"core":{"session":{"idle_timeout_seconds":900}}}`, `"v1"`)
	if w.Code != 200 {
		t.Fatalf("PATCH: %d %s", w.Code, w.Body.String())
	}
	var same bool
	var got string
	if err := pool.QueryRow(ctx, `SELECT value='{"absolute_timeout_seconds":43200,"idle_timeout_seconds":900,"mfa_required":true}'::jsonb, value::text
		FROM core.system_settings WHERE key='core.session'`).Scan(&same, &got); err != nil || !same {
		t.Fatalf("stored %s (err=%v)", got, err)
	}
}
