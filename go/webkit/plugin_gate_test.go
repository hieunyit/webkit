package webkit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// p1App builds an app without a database: plugin state comes from the manifests (default_enabled).
func p1App(t *testing.T, cfg *config.Config, ps ...module.Plugin) (*App, error) {
	t.Helper()
	r04DevApprove(t) // test harness: first installs approved from the manifest (R-04 dev switch)
	if cfg == nil {
		cfg = &config.Config{}
	}
	a := New(cfg)
	a.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Use(tm{name: "plain", setup: func(r module.Router) {
		r.GET("/plain", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }, module.Require("x:read"))
	}})
	a.UsePlugin(ps...)
	a.SetDeps(func(d *module.Deps) { d.Authz = allow{} })
	return a, a.Build(context.Background())
}

func p1Do(a *App, method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	return w
}

func p1Code(w *httptest.ResponseRecorder) string {
	c, _ := p1JSON(w.Body.Bytes())["code"].(string)
	return c
}

// TestP_P1_GateRoutes: enabled plugin routes are served; a disabled plugin answers 404 plugin_disabled (also on its
// public routes) while the core and plain modules are unaffected.
func TestP_P1_GateRoutes(t *testing.T) {
	a, err := p1App(t, nil, newP1Fake())
	if err != nil {
		t.Fatal(err)
	}
	if w := p1Do(a, "GET", "/api/v1/p1fake/ping"); w.Code != 204 {
		t.Fatalf("enabled plugin: %d %s", w.Code, w.Body)
	}
	if got := a.pm().EnabledIDs(); len(got) != 1 || got[0] != "p1fake" {
		t.Fatalf("EnabledIDs %v", got)
	}

	off := newP1Fake()
	off.manifest = strings.Replace(off.manifest, "default_enabled: true", "default_enabled: false", 1)
	a, err = p1App(t, nil, off)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/api/v1/p1fake/ping", "/api/v1/p1fake/public"} {
		w := p1Do(a, "GET", p)
		if w.Code != 404 || p1Code(w) != "plugin_disabled" || p1JSON(w.Body.Bytes())["plugin"] != "p1fake" {
			t.Fatalf("%s disabled: %d %s", p, w.Code, w.Body)
		}
	}
	if w := p1Do(a, "GET", "/api/v1/plain"); w.Code != 204 {
		t.Fatalf("plain module must not be gated: %d", w.Code)
	}
	if a.pm().State("p1fake") != plugingate.Disabled || a.pm().Active("plain") != true || a.pm().State("plain") != "" {
		t.Fatal("gate states")
	}
	// The core components see the gate: jobs of the disabled plugin are not claimable, obligation jobs are.
	if a.pm().Claimable("p1fake", false) || !a.pm().Claimable("p1fake", true) || !a.pm().Claimable("plain", false) {
		t.Fatal("Claimable")
	}
}

// TestP_P1_CapabilityViolationFailsPluginNotCore: registrations outside the manifest mark the plugin failed (404),
// the rest of the app runs; a critical plugin stops Build.
func TestP_P1_CapabilityViolationFailsPluginNotCore(t *testing.T) {
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }
	p := newP1Fake()
	p.extra = func(r module.Router) {
		r.GET("/elsewhere", ok, module.Require("p1fake:read"))    // route outside capabilities.routes
		r.GET("/p1fake/open", ok, module.Public())                // public route not declared
		r.GET("/p1fake/admin", ok, module.Require("user:manage")) // permission outside capabilities
	}
	a, err := p1App(t, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	pl := a.pm().Get("p1fake")
	reason, viol := pl.Failed()
	if reason != "capability_violation" || a.pm().State("p1fake") != plugingate.Failed {
		t.Fatalf("reason %q", reason)
	}
	kinds := map[string]bool{}
	for _, v := range viol {
		kinds[v.Kind+" "+v.Value] = true
	}
	for _, want := range []string{"route GET /elsewhere", "public_route GET /p1fake/open", "permission user:manage"} {
		if !kinds[want] {
			t.Errorf("missing violation %q in %v", want, viol)
		}
	}
	if w := p1Do(a, "GET", "/api/v1/p1fake/ping"); w.Code != 404 || p1Code(w) != "plugin_disabled" {
		t.Fatalf("failed plugin must be gated: %d %s", w.Code, w.Body)
	}
	if w := p1Do(a, "GET", "/api/v1/plain"); w.Code != 204 {
		t.Fatal("core must keep running")
	}
	if p.deps.Log != nil {
		t.Fatal("a plugin failing the capability check must not be initialised")
	}

	crit := newP1Fake()
	crit.manifest = strings.Replace(crit.manifest, "default_enabled: true", "default_enabled: true\ncritical: true", 1)
	crit.extra = p.extra
	if _, err := p1App(t, nil, crit); err == nil || !strings.Contains(err.Error(), "critical") {
		t.Fatalf("critical plugin violation must stop Build: %v", err)
	}
}

// TestP_P1_InitFailureMarksFailed: Init error or panic => failed, Build succeeds (critical => Build error).
func TestP_P1_InitFailureMarksFailed(t *testing.T) {
	p := newP1Fake()
	p.initErr = errors.New("db down")
	a, err := p1App(t, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := a.pm().Get("p1fake").Failed(); r != "init_failed" {
		t.Fatalf("reason %q", r)
	}
	p = newP1Fake()
	p.initPan = true
	if a, err = p1App(t, nil, p); err != nil {
		t.Fatal(err)
	}
	if a.pm().State("p1fake") != plugingate.Failed {
		t.Fatal("panicking Init must mark failed")
	}
	p = newP1Fake()
	p.initErr = errors.New("x")
	p.manifest = strings.Replace(p.manifest, "default_enabled: true", "default_enabled: true\ncritical: true", 1)
	if _, err := p1App(t, nil, p); err == nil {
		t.Fatal("critical Init failure must stop Build")
	}
	// Deps given to a healthy plugin are wrapped: Go helper present, egress denied without P2, undeclared secret refused.
	p = newP1Fake()
	if _, err = p1App(t, nil, p); err != nil {
		t.Fatal(err)
	}
	if p.deps.Go == nil || p.deps.HTTP == nil || p.deps.Secrets == nil {
		t.Fatal("plugin Deps must carry Go, HTTP and Secrets")
	}
	if _, err := p.deps.Secrets.Get("WEBKIT_KEYS_TOTP"); !errors.Is(err, module.ErrSecretNotDeclared) {
		t.Fatalf("undeclared secret: %v", err)
	}
	if _, err := p.deps.HTTP.Get("https://example.com/"); err == nil {
		t.Fatal("egress must be denied by the fallback client")
	}
}

// TestP_P1_Dependencies: a plugin whose required plugin is not in the build fails (dependency_missing); a dependent
// of a disabled plugin is gated too.
func TestP_P1_Dependencies(t *testing.T) {
	a, err := p1App(t, nil, newP1Dep())
	if err != nil {
		t.Fatal(err)
	}
	if r, v := a.pm().Get("p1dep").Failed(); r != "dependency_missing" || len(v) != 1 || v[0].Value != "p1fake" {
		t.Fatalf("got %q %v", r, v)
	}
	off := newP1Fake()
	off.manifest = strings.Replace(off.manifest, "default_enabled: true", "default_enabled: false", 1)
	a, err = p1App(t, nil, off, newP1Dep())
	if err != nil {
		t.Fatal(err)
	}
	if w := p1Do(a, "GET", "/api/v1/p1dep/ping"); w.Code != 404 || p1Code(w) != "plugin_disabled" {
		t.Fatalf("dependent of a disabled plugin must be gated: %d %s", w.Code, w.Body)
	}
	if got := a.pm().RequiredBy("p1fake"); len(got) != 1 || got[0] != "p1dep" {
		t.Fatalf("RequiredBy %v", got)
	}
}

// TestP_P1_FaultIsolation: a panic is a 500 for that request only; the semaphore answers 503 + Retry-After; the
// breaker trips the plugin after N failures in the window (then 404 plugin_disabled, tripped metric).
func TestP_P1_FaultIsolation(t *testing.T) {
	cfg := &config.Config{}
	p := newP1Fake()
	a, err := p1App(t, cfg, p)
	if err != nil {
		t.Fatal(err)
	}
	a.pm().Configure(p1Cfg(a, 3))
	before := p1Metric(metrics.PluginPanics.WithLabelValues("p1fake", "http"))
	if w := p1Do(a, "GET", "/api/v1/p1fake/panic"); w.Code != 500 {
		t.Fatalf("panic: %d", w.Code)
	}
	if p1Metric(metrics.PluginPanics.WithLabelValues("p1fake", "http")) != before+1 {
		t.Fatal("panic metric")
	}
	if w := p1Do(a, "GET", "/api/v1/plain"); w.Code != 204 {
		t.Fatal("core unaffected by a plugin panic")
	}

	// concurrency = 2: two slow requests in flight, the third is refused.
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); p1Do(a, "GET", "/api/v1/p1fake/slow") }()
	}
	deadline := time.Now().Add(3 * time.Second)
	for p1Metric(metrics.PluginInflight.WithLabelValues("p1fake")) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	w := p1Do(a, "GET", "/api/v1/p1fake/ping")
	if w.Code != 503 || p1Code(w) != "plugin_unavailable" || w.Header().Get("Retry-After") == "" {
		t.Fatalf("over concurrency: %d %s", w.Code, w.Body)
	}
	close(p.block)
	wg.Wait()

	// Breaker: threshold 3 (one panic already counted) => two more 500s trip it.
	p1Do(a, "GET", "/api/v1/p1fake/fail")
	p1Do(a, "GET", "/api/v1/p1fake/fail")
	deadline = time.Now().Add(3 * time.Second)
	for a.pm().State("p1fake") != plugingate.Tripped && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if a.pm().State("p1fake") != plugingate.Tripped {
		t.Fatalf("breaker did not trip: %s", a.pm().State("p1fake"))
	}
	if w := p1Do(a, "GET", "/api/v1/p1fake/ping"); w.Code != 404 || p1JSON(w.Body.Bytes())["state"] != "tripped" {
		t.Fatalf("tripped plugin: %d %s", w.Code, w.Body)
	}
	if p1Metric(metrics.PluginTripped.WithLabelValues("p1fake")) != 1 {
		t.Fatal("webkit_plugin_tripped must be 1")
	}
}

// TestP_P1_RateLimit: the route-group token bucket answers 503 plugin_unavailable (reason rate_limit).
func TestP_P1_RateLimit(t *testing.T) {
	p := newP1Fake()
	p.manifest = strings.Replace(p.manifest, "rate_limit: 1000\n  burst: 1000", "rate_limit: 1\n  burst: 2", 1)
	a, err := p1App(t, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	codes := []int{}
	for range 3 {
		codes = append(codes, p1Do(a, "GET", "/api/v1/p1fake/ping").Code)
	}
	if codes[0] != 204 || codes[1] != 204 || codes[2] != 503 {
		t.Fatalf("codes %v", codes)
	}
}

// TestP_P1_JobWrapRecoversAndCaps: plugin job panics become errors (counted), handlers run under the worker cap.
func TestP_P1_JobWrapRecoversAndCaps(t *testing.T) {
	p := newP1Fake()
	a, err := p1App(t, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	m := a.pm()
	var boom module.JobHandler
	for _, j := range p.Jobs() {
		if j.Name == "p1fake.boom" {
			boom = m.WrapJob("p1fake", j)
		}
	}
	if err := boom.Handle(context.Background(), module.Job{Name: "p1fake.boom"}); err == nil || !strings.Contains(err.Error(), "panicked") {
		t.Fatalf("job panic must become an error: %v", err)
	}
	if p1Metric(metrics.PluginPanics.WithLabelValues("p1fake", "job")) < 1 {
		t.Fatal("job panic metric")
	}
	// Deps.Go goroutines recover too.
	done := make(chan struct{})
	p.deps.Go("x", func(context.Context) { defer close(done); panic("go boom") })
	<-done
}

func p1Cfg(a *App, threshold int) plugins.Config {
	c := a.pluginConfig()
	c.BreakerThreshold = threshold
	return c
}

// p1Metric reads a counter or gauge value.
func p1Metric(c prometheus.Metric) float64 {
	var m dto.Metric
	if err := c.Write(&m); err != nil {
		return 0
	}
	if m.Counter != nil {
		return m.Counter.GetValue()
	}
	if m.Gauge != nil {
		return m.Gauge.GetValue()
	}
	return 0
}
