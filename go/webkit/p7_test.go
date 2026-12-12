package webkit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// TestP_7_InitTimeout (review M6): an Init that never returns marks the plugin failed after plugins.init_timeout; the
// app starts and the core keeps serving.
func TestP_7_InitTimeout(t *testing.T) {
	t.Setenv("WEBKIT_PLUGINS_INIT_TIMEOUT", "200ms")
	f := newP1Fake()
	f.initHang = true
	defer close(f.block)
	start := time.Now()
	a, err := p1App(t, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Build waited %s for a hanging Init", d)
	}
	if r, _ := a.pm().Get("p1fake").Failed(); r != plugins.ReasonInitFailed {
		t.Fatalf("hanging Init: state reason %q, want %s", r, plugins.ReasonInitFailed)
	}
	if w := p1Do(a, "GET", "/api/v1/plain"); w.Code != 204 {
		t.Fatalf("core route after a plugin Init timeout: %d", w.Code)
	}
}

// TestP_7_ResourceNamespaceIsOwned (review H4): a plugin declaring another plugin's id (or resource) as a resource is
// failed at startup; the first one keeps working.
func TestP_7_ResourceNamespaceIsOwned(t *testing.T) {
	thief := &p1Fake{id: "p7thief", block: make(chan struct{}), manifest: strings.NewReplacer("id: p1fake", "id: p7thief",
		"p1fake", "p7thief").Replace(p1FakeManifest) + "  resources: [p1fake]\n"}
	a, err := p1App(t, nil, newP1Fake(), thief)
	if err != nil {
		t.Fatal(err)
	}
	if r, v := a.pm().Get("p7thief").Failed(); r != plugins.ReasonCapabilityViolation || len(v) == 0 || v[0].Kind != "resource" {
		t.Fatalf("thief: %q %v", r, v)
	}
	if r, _ := a.pm().Get("p1fake").Failed(); r != "" {
		t.Fatalf("owner failed: %s", r)
	}
}

// TestP_7_SealedDepsHaveNoCoreHandles (review C2): what Init receives is closure-backed; nothing reachable is the
// core audit service, the config (config.RootOf) or the service registry, and Services only resolves
// requires_services.
func TestP_7_SealedDepsHaveNoCoreHandles(t *testing.T) {
	f := newP1Fake()
	a, err := p1App(t, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	_ = a
	f.mu.Lock()
	d := f.deps
	f.mu.Unlock()
	if config.RootOf(d.Config) != nil {
		t.Fatal("Deps.Config exposes the whole configuration (config.RootOf)")
	}
	if r, ok := d.Config.(interface{ Keys() []string }); ok {
		t.Fatalf("Deps.Config is the core section (%T)", r)
	}
	if d.Services != nil {
		if _, err := d.Services.Lookup("anything.undeclared"); err == nil {
			t.Fatal("Lookup of an undeclared service succeeded")
		}
	}
	if d.Settings != nil {
		if _, err := d.Settings.Get(context.Background(), "security.password_min_length"); err == nil {
			t.Fatal("a plugin read a core setting")
		}
	}
}

// TestP_7_StateWriteIgnoresAdvisoryLock (review H2): a plugin holding the advisory key the core used to serialize
// :enable/:disable on no longer blocks them (the core locks a row of core.locks instead).
func TestP_7_StateWriteIgnoresAdvisoryLock(t *testing.T) {
	e := p1DBApp(t)
	ctx := context.Background()
	conn, err := e.app.Pool().Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('webkit_plugins_state'))`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock_all()`) }()
	for _, k := range []string{"webkit.plugins.sync", "webkit.rbac.sync_permissions"} {
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext($1))`, k); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan int, 1)
	go func() { done <- e.action("p1dep", "disable", "").Code }()
	select {
	case code := <-done:
		if code != 200 {
			t.Fatalf("disable: %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal(":disable blocked behind an advisory lock")
	}
	if err := e.app.pm().Sync(ctx); err != nil {
		t.Fatalf("Sync blocked or failed behind an advisory lock: %v", err)
	}
}

// TestP_7_PendingApprovalNarrowsDeps (review H3): a capability added by an update is not usable before the approval:
// Capabilities() is the approved set, and Deps.Go goroutines do not run while the plugin is pending.
func TestP_7_PendingApprovalNarrowsDeps(t *testing.T) {
	e := p1DBApp(t)
	ctx := context.Background()
	m := e.app.pm()
	// The approved set lacks jobs and notify: what an older version had.
	e.p6Quiet(`UPDATE core.plugins SET approved_capabilities = approved_capabilities - 'jobs' || '{"jobs": []}'::jsonb,
		approved_capabilities_hash = 'sha256v2:old', state = 'pending_approval' WHERE id = 'p1fake'`)
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if c := m.Capabilities("p1fake"); len(c.Jobs) != 0 || len(c.AuditActions) == 0 {
		t.Fatalf("effective capabilities while pending: jobs=%v audit=%v", c.Jobs, c.AuditActions)
	}
	e.fake.mu.Lock()
	d := e.fake.deps
	e.fake.mu.Unlock()
	if err := d.Jobs.Enqueue(ctx, nil, module.EnqueueRequest{Name: "p1fake.sync"}); err == nil {
		t.Fatal("an unapproved job capability was usable")
	}
	ran := make(chan struct{}, 1)
	d.Go("p7", func(context.Context) { ran <- struct{}{} })
	select {
	case <-ran:
		t.Fatal("Deps.Go ran while the plugin is pending approval")
	case <-time.After(2 * plugins.RunnerPoll):
	}
}

// TestP_7_UnapprovedCriticalDoesNotStopStartup (re-review, M1): `critical: true` and the limits of an update take
// effect only once approved. An unapproved update that sets critical and fails in Init is failed, the server starts.
func TestP_7_UnapprovedCriticalDoesNotStopStartup(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	t.Setenv("WEBKIT_DB_URL", dsn)
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	crit := &p1Fake{id: "p7crit", block: make(chan struct{}), initErr: errors.New("boom"),
		manifest: strings.NewReplacer("id: p1fake", "id: p7crit", "p1fake", "p7crit").Replace(p1FakeManifest) +
			"critical: true\n"}
	crit.manifest = strings.Replace(crit.manifest, "  concurrency: 2\n", "  concurrency: 100\n", 1) // R1: not the standard-tier default (64)
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.UsePlugin(crit)
	app.installCore()
	if err := app.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	_, _ = app.Pool().Exec(ctx, `DELETE FROM core.plugins WHERE id = 'p7crit'`)
	// The approved version was not critical: the row holds an older approval.
	if _, err := app.Pool().Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash,
		approved_capabilities) VALUES ('p7crit', true, 'active', '1.2.2', 'sha256v2:older', '{}')`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = app.Pool().Exec(context.Background(), `DELETE FROM core.plugins WHERE id = 'p7crit'`) })
	if err := app.Start(ctx, true); err != nil {
		t.Fatalf("an unapproved critical: true stopped startup: %v", err)
	}
	p := app.pm().Get("p7crit")
	if r, _ := p.Failed(); r != plugins.ReasonInitFailed {
		t.Fatalf("plugin state reason %q", r)
	}
	if app.pm().Critical("p7crit") || p.Limits.Concurrency == 100 {
		t.Fatalf("unapproved manifest fields in effect: critical=%v concurrency=%d", app.pm().Critical("p7crit"), p.Limits.Concurrency)
	}
}
