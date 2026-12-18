package webkit

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type p1Env struct {
	t     *testing.T
	app   *App
	fake  *p1Fake
	dep   *p1Fake
	actor uuid.UUID
	start time.Time // DB time at setup: audit rows of earlier runs are ignored
}

func p1DBApp(t *testing.T) *p1Env {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	t.Setenv("WEBKIT_DB_URL", dsn)
	r04DevApprove(t) // test harness: first installs approved from the manifest (R-04 dev switch)
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	e := &p1Env{t: t, app: app, fake: newP1Fake(), dep: newP1Dep()}
	app.UsePlugin(e.fake, e.dep)
	app.installCore()
	if err := app.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	// Fresh plugin rows for every run (the rest of the core schema is reused).
	_, _ = app.Pool().Exec(ctx, `DELETE FROM core.plugins WHERE id IN ('p1fake','p1dep','p1gone')`)
	_, _ = app.Pool().Exec(ctx, `DELETE FROM core.jobs WHERE name LIKE 'p1fake.%'`)
	_, _ = app.Pool().Exec(ctx, `DELETE FROM core.system_settings WHERE key LIKE 'p1fake.%'`)
	_, _ = app.Pool().Exec(ctx, `DELETE FROM core.event_deliveries WHERE subscription LIKE 'p1fake.%'`)
	if err := app.Start(ctx, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	for _, f := range []*p1Fake{e.fake, e.dep} { // tests use the Deps the plugin got in Init: fail clearly if it never ran
		f.mu.Lock()
		ran := f.deps.Jobs != nil
		f.mu.Unlock()
		if !ran {
			r, v := app.pm().Get(f.id).Failed()
			t.Fatalf("%s not initialised: state %s, failed %q %v", f.id, app.pm().State(f.id), r, v)
		}
	}
	app.deps.Authz = allow{} // the router guard reads it per request
	app.core.plugins.ElevatedCheck = func(context.Context) bool { return true }
	if err := app.Pool().QueryRow(ctx, `SELECT now()`).Scan(&e.start); err != nil {
		t.Fatal(err)
	}
	e.actor = uuid.New()
	if _, err := app.Pool().Exec(ctx, `INSERT INTO core.users(id,email,name,status,locale) VALUES($1,$2,'P1','active','en')`,
		e.actor, "p1-"+e.actor.String()[:8]+"@example.com"); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *p1Env) do(method, path, body string, hdr ...string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, rd)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: e.actor, Super: true}))
	w := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(w, r)
	return w
}

func (e *p1Env) etag(id string) string {
	w := e.do("GET", "/api/v1/plugins/"+id, "")
	if w.Code != 200 {
		e.t.Fatalf("GET plugin %s: %d %s", id, w.Code, w.Body)
	}
	return w.Header().Get("ETag")
}

func (e *p1Env) action(id, verb, body string) *httptest.ResponseRecorder {
	return e.do("POST", "/api/v1/plugins/"+id+":"+verb, body, "If-Match", e.etag(id))
}

func (e *p1Env) count(q string, args ...any) (n int) {
	e.t.Helper()
	if err := e.app.Pool().QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return
}

// audits counts the audit rows of action for plugin id written by this run.
func (e *p1Env) audits(action, id string) int {
	return e.count(`SELECT count(*) FROM core.audit_events WHERE action=$1 AND changes->>'plugin'=$2 AND occurred_at >= $3`, action, id, e.start)
}

func (e *p1Env) state(id string) string {
	return e.app.pm().State(id)
}

// drain runs the job workers and the event dispatcher until idle.
func (e *p1Env) drain() {
	ctx := context.Background()
	js := e.app.core.jobs.Service()
	for i := 0; i < 50; i++ {
		a, _ := js.ProcessOnce(ctx)
		b, _ := js.DispatchEventsOnce(ctx)
		if !a && !b {
			return
		}
	}
}

func p1Has(body []byte, s string) bool { return bytes.Contains(body, []byte(s)) }

// TestP_P1_DBGateMatrix: the "plugin disabled x contribution" matrix (PLATFORM-EXT-PLAN §1.8) on a real database,
// the dependency rules, the data obligations and the re-enable path.
func TestP_P1_DBGateMatrix(t *testing.T) {
	e := p1DBApp(t)
	ctx := context.Background()
	if n := e.count(`SELECT count(*) FROM core.plugins WHERE id IN ('p1fake','p1dep') AND enabled AND state='active'`); n != 2 {
		t.Fatalf("startup sync: %d rows", n)
	}
	w := e.do("GET", "/api/v1/plugins", "")
	if w.Code != 200 || !p1Has(w.Body.Bytes(), `"id":"p1fake"`) || !p1Has(w.Body.Bytes(), `"required_by":["p1dep"]`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	// enabled: search hits, /meta lists it
	if w := e.do("GET", "/api/v1/search?q=abc", ""); !p1Has(w.Body.Bytes(), "fake abc") {
		t.Fatalf("enabled plugin search: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/meta", ""); !p1Has(w.Body.Bytes(), `"enabled_plugins":["p1fake","p1dep"]`) && !p1Has(w.Body.Bytes(), `"enabled_plugins":["p1dep","p1fake"]`) {
		t.Fatalf("meta: %s", w.Body)
	}

	// dependency rules
	if w := e.action("p1fake", "disable", ""); w.Code != 409 || p1Code(w) != "plugin_required_by" || !p1Has(w.Body.Bytes(), `"required_by":["p1dep"]`) {
		t.Fatalf("disable required plugin: %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/v1/plugins/p1fake:disable", ""); w.Code != 428 {
		t.Fatalf("If-Match required: %d", w.Code)
	}
	if w := e.do("POST", "/api/v1/plugins/p1fake:disable", "", "If-Match", `"v999"`); w.Code != 412 {
		t.Fatalf("stale If-Match: %d %s", w.Code, w.Body)
	}
	if w := e.action("p1dep", "disable", ""); w.Code != 200 {
		t.Fatalf("disable p1dep: %d %s", w.Code, w.Body)
	}
	if w := e.action("p1fake", "disable", ""); w.Code != 200 || !p1Has(w.Body.Bytes(), `"state":"disabled"`) {
		t.Fatalf("disable p1fake: %d %s", w.Code, w.Body)
	}
	if e.audits("plugin.disabled", "p1fake") != 1 {
		t.Fatal("audit plugin.disabled missing")
	}
	if w := e.action("p1dep", "enable", ""); w.Code != 409 || p1Code(w) != "dependency_disabled" || !p1Has(w.Body.Bytes(), `"missing":["p1fake"]`) {
		t.Fatalf("enable with disabled dependency: %d %s", w.Code, w.Body)
	}

	// --- gate matrix while disabled ---
	if w := e.do("GET", "/api/v1/p1fake/ping", ""); w.Code != 404 || p1Code(w) != "plugin_disabled" {
		t.Fatalf("route: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/search?q=abc", ""); p1Has(w.Body.Bytes(), "fake abc") {
		t.Fatalf("search must skip a disabled plugin: %s", w.Body)
	}
	if w := e.do("POST", "/api/v1/exports", `{"kind":"p1fake_items","format":"csv"}`); w.Code != 404 || p1Code(w) != "plugin_disabled" {
		t.Fatalf("new export: %d %s", w.Code, w.Body)
	}
	if w := e.do("POST", "/api/v1/me/saved-filters", `{"name":"x","target":"p1fake_items","query":"q=x"}`); w.Code != 404 || p1Code(w) != "plugin_disabled" {
		t.Fatalf("new saved filter: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/meta", ""); p1Has(w.Body.Bytes(), `p1fake_items`) || !p1Has(w.Body.Bytes(), `"enabled_plugins":[]`) ||
		!p1Has(w.Body.Bytes(), `{"name":"p1fake","version":"1.2.3"}`) {
		t.Fatalf("meta must drop the plugin and its export kind: %s", w.Body)
	}
	if w := e.do("GET", "/api/v1/permissions?module=p1fake", ""); !p1Has(w.Body.Bytes(), `"plugin":"p1fake","is_plugin_disabled":true`) {
		t.Fatalf("permissions must mark plugin_disabled: %s", w.Body)
	}
	// jobs: regular job not claimed, obligation job runs; events stay pending
	js := e.app.core.jobs.Service()
	for _, n := range []string{"p1fake.work", "p1fake.cleanup"} {
		if err := js.Enqueue(ctx, nil, module.EnqueueRequest{Name: n}); err != nil {
			t.Fatal(err)
		}
	}
	if err := js.Publish(ctx, nil, "p1fake.thing", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
	e.drain()
	if e.fake.jobRuns.Load() != 0 || e.fake.obRuns.Load() != 1 || e.fake.evRuns.Load() != 0 {
		t.Fatalf("gated jobs/events: work=%d cleanup=%d events=%d", e.fake.jobRuns.Load(), e.fake.obRuns.Load(), e.fake.evRuns.Load())
	}
	if e.count(`SELECT count(*) FROM core.event_deliveries WHERE subscription='p1fake.on_thing' AND status='pending'`) != 1 {
		t.Fatal("event delivery must stay pending")
	}
	e.app.pm().UpdateBacklog(ctx)
	if p1Metric(metrics.PluginBacklog.WithLabelValues("p1fake")) < 2 {
		t.Fatalf("backlog gauge %v", p1Metric(metrics.PluginBacklog.WithLabelValues("p1fake")))
	}
	// data obligations still run
	if pd := e.app.core.privacy.ModulePersonalData(ctx, e.actor); pd["p1fake"] == nil || e.fake.pdCalls.Load() == 0 {
		t.Fatalf("DSAR must include a disabled plugin: %v", pd)
	}

	// --- re-enable: backlog processed ---
	if w := e.action("p1fake", "enable", ""); w.Code != 200 || !p1Has(w.Body.Bytes(), `"state":"enabled"`) {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	e.drain()
	if e.fake.jobRuns.Load() != 1 || e.fake.evRuns.Load() != 1 {
		t.Fatalf("after enable: work=%d events=%d", e.fake.jobRuns.Load(), e.fake.evRuns.Load())
	}
	if w := e.do("GET", "/api/v1/p1fake/ping", ""); w.Code != 204 {
		t.Fatalf("route after enable: %d", w.Code)
	}
}

// TestP_P1_DBApprovalTripAndSettings: pending_approval on a capability change, approve (hash check), the breaker
// tripping cluster-wide with audit, manual re-enable, plugin settings (schema, secrets env-only).
func TestP_P1_DBApprovalTripAndSettings(t *testing.T) {
	e := p1DBApp(t)
	ctx := context.Background()
	// Capabilities changed since the last approval => pending_approval at the next startup sync.
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash='sha256:old' WHERE id='p1fake'`); err != nil {
		t.Fatal(err)
	}
	if err := e.app.pm().Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if e.state("p1fake") != plugingate.PendingApproval {
		t.Fatalf("state %s", e.state("p1fake"))
	}
	if w := e.do("GET", "/api/v1/p1fake/ping", ""); w.Code != 404 {
		t.Fatal("pending_approval must be gated")
	}
	if w := e.action("p1fake", "enable", ""); w.Code != 409 || p1Code(w) != "capability_not_approved" {
		t.Fatalf("enable pending: %d %s", w.Code, w.Body)
	}
	if w := e.action("p1fake", "approveCapabilities", `{"capabilities_hash":"sha256:`+strings.Repeat("0", 64)+`"}`); w.Code != 409 || p1Code(w) != "capability_hash_mismatch" {
		t.Fatalf("approve wrong hash: %d %s", w.Code, w.Body)
	}
	hash := e.app.pm().Get("p1fake").Hash
	if w := e.action("p1fake", "approveCapabilities", `{"capabilities_hash":"`+hash+`"}`); w.Code != 200 || !p1Has(w.Body.Bytes(), `"state":"enabled"`) {
		t.Fatalf("approve: %d %s", w.Code, w.Body)
	}
	if e.audits("plugin.capabilities_approved", "p1fake") != 1 {
		t.Fatal("audit plugin.capabilities_approved missing")
	}

	// Breaker: trip is persisted (other pods), audited, and only :enable clears it.
	if err := e.app.pm().Trip(ctx, "p1fake", "test"); err != nil {
		t.Fatal(err)
	}
	if e.state("p1fake") != plugingate.Tripped || e.count(`SELECT count(*) FROM core.plugins WHERE id='p1fake' AND state='tripped'`) != 1 {
		t.Fatal("trip not persisted")
	}
	if e.audits("plugin.tripped", "p1fake") != 1 {
		t.Fatal("audit plugin.tripped missing")
	}
	if err := e.app.pm().Sync(ctx); err != nil || e.state("p1fake") != plugingate.Tripped {
		t.Fatalf("a restart must keep the plugin tripped: %v %s", err, e.state("p1fake"))
	}
	if w := e.action("p1fake", "enable", ""); w.Code != 200 || e.state("p1fake") != plugingate.Enabled {
		t.Fatalf("manual enable must clear tripped: %d %s", w.Code, w.Body)
	}

	// Settings: schema-validated merge-patch, secrets refused, audit.
	w := e.do("GET", "/api/v1/plugins/p1fake/settings", "")
	if w.Code != 200 || !p1Has(w.Body.Bytes(), `"threshold":5`) || p1Has(w.Body.Bytes(), "api_key") {
		t.Fatalf("get settings: %d %s", w.Code, w.Body)
	}
	tag := w.Header().Get("ETag")
	patch := func(body string) *httptest.ResponseRecorder {
		return e.do("PATCH", "/api/v1/plugins/p1fake/settings", body, "Content-Type", "application/merge-patch+json", "If-Match", tag)
	}
	if w := patch(`{"threshold":-1}`); w.Code != 422 {
		t.Fatalf("schema: %d %s", w.Code, w.Body)
	}
	if w := patch(`{"api_key":"s3cret"}`); w.Code != 422 || !p1Has(w.Body.Bytes(), "secret_env_only") {
		t.Fatalf("secret: %d %s", w.Code, w.Body)
	}
	if w := patch(`{"threshold":7}`); w.Code != 200 || !p1Has(w.Body.Bytes(), `"threshold":7`) {
		t.Fatalf("patch: %d %s", w.Code, w.Body)
	}
	var v int
	if err := e.fake.deps.Settings.GetInto(ctx, "p1fake.threshold", &v); err != nil || v != 7 {
		t.Fatalf("plugin sees %d %v", v, err)
	}
	if e.audits("plugin.settings_updated", "p1fake") < 1 {
		t.Fatal("audit plugin.settings_updated missing")
	}
}

// TestP_P1_DBNotifyAcrossPods: a second "pod" (its own manager on the same database) sees a state change within 1 s
// through LISTEN webkit_plugins, and a removed plugin is reported missing.
func TestP_P1_DBNotifyAcrossPods(t *testing.T) {
	e := p1DBApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pod2 := plugins.New(plugins.Config{CacheTTL: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pod2.SetDB(e.app.Pool())
	if _, err := pod2.Register(newP1Fake()); err != nil {
		t.Fatal(err)
	}
	go func() { _ = pod2.Run(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for !pod2.Listening() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pod2.State("p1fake") != plugingate.Enabled {
		t.Fatalf("pod2 initial %s", pod2.State("p1fake"))
	}
	if w := e.action("p1dep", "disable", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := e.action("p1fake", "disable", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	start := time.Now()
	for pod2.State("p1fake") != plugingate.Disabled && time.Since(start) < 2*time.Second {
		time.Sleep(10 * time.Millisecond)
	}
	if d := time.Since(start); pod2.State("p1fake") != plugingate.Disabled || d > time.Second {
		t.Fatalf("pod2 saw the change after %v (state %s)", d, pod2.State("p1fake"))
	}

	// A plugin present in the DB but not in this build is marked missing, its row kept.
	if _, err := e.app.Pool().Exec(ctx, `INSERT INTO core.plugins (id, enabled, version_installed, approved_capabilities_hash,
		approved_capabilities) VALUES ('p1gone', true, '0.1.0', 'sha256:x', '{}')`); err != nil {
		t.Fatal(err)
	}
	if err := e.app.pm().Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if e.app.pm().State("p1gone") != plugingate.Missing {
		t.Fatalf("missing state: %q", e.app.pm().State("p1gone"))
	}
	w := e.do("GET", "/api/v1/plugins/p1gone", "")
	var got map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusOK || got["state"] != "missing" {
		t.Fatalf("missing plugin view: %d %s", w.Code, w.Body)
	}
}
