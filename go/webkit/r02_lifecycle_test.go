package webkit

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"

	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// r02HookPlugin is a plugin that implements the core-only init hooks (review L1).
type r02HookPlugin struct {
	*p1Fake
	provided, registry, gate bool
	sawPool                  bool
}

func (p *r02HookPlugin) Provide(d *module.Deps) error {
	p.provided, p.sawPool = true, d.Authz != nil
	return nil
}
func (p *r02HookPlugin) SetRegistry(module.Registry) error { p.registry = true; return nil }
func (p *r02HookPlugin) SetPluginGate(plugingate.Gate)     { p.gate = true }

// TestR02_L1_PluginNeverGetsCoreHooks: Provide (the shared core Deps), SetRegistry (every contribution) and
// SetPluginGate are core-only; a plugin implementing them never gets them and is failed (capability_violation).
func TestR02_L1_PluginNeverGetsCoreHooks(t *testing.T) {
	p := &r02HookPlugin{p1Fake: newP1Fake()}
	a, err := p1App(t, nil, p)
	if err != nil {
		t.Fatal(err)
	}
	if p.provided || p.registry || p.gate {
		t.Fatalf("plugin got core-only hooks: Provide=%v (core deps seen=%v) SetRegistry=%v SetPluginGate=%v",
			p.provided, p.sawPool, p.registry, p.gate)
	}
	reason, viol := a.pm().Get("p1fake").Failed()
	if reason != plugins.ReasonCapabilityViolation || len(viol) != 3 || a.pm().State("p1fake") != plugingate.Failed {
		t.Fatalf("reason %q violations %v", reason, viol)
	}
	if w := p1Do(a, "GET", "/api/v1/plain"); w.Code != 204 {
		t.Fatalf("core keeps running: %d", w.Code)
	}
}

// TestR02_L1_CriticalPluginWithCoreHookStopsBuild: a critical plugin with a core-only hook stops Build.
func TestR02_L1_CriticalPluginWithCoreHookStopsBuild(t *testing.T) {
	f := newP1Fake()
	f.manifest = strings.Replace(f.manifest, "default_enabled: true", "default_enabled: true\ncritical: true", 1)
	p := &r02HookPlugin{p1Fake: f}
	if _, err := p1App(t, nil, p); err == nil || p.provided || p.registry || p.gate {
		t.Fatalf("err %v provided %v registry %v gate %v", err, p.provided, p.registry, p.gate)
	}
}

// r02DBApp starts an app on WEBKIT_TEST_DB with the given plugins (none = a deploy without plugins).
func r02DBApp(t *testing.T, reset bool, ps ...module.Plugin) *App {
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
	r04DevApprove(t)
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.UsePlugin(ps...)
	app.installCore()
	if err := app.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if !reset {
			break
		} // first install: no row left by other tests
		_, _ = app.Pool().Exec(ctx, `DELETE FROM core.plugins WHERE id = $1`, p.Name())
	}
	if err := app.Start(ctx, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.deps.Authz = allow{}
	return app
}

func r02Row(t *testing.T, a *App, id string) (state string, enabled bool, hash string) {
	t.Helper()
	if err := a.Pool().QueryRow(context.Background(), `SELECT state, enabled, approved_capabilities_hash FROM core.plugins WHERE id=$1`,
		id).Scan(&state, &enabled, &hash); err != nil {
		t.Fatal(err)
	}
	return
}

// TestR02_L2_MissingRowIsNotActive: after startup, a plugin whose core.plugins row is gone has no capabilities, so it
// is not active either: HTTP gate, jobs (Claimable), services, meta and the capability set agree.
func TestR02_L2_MissingRowIsNotActive(t *testing.T) {
	a := r02DBApp(t, true, newP1Fake())
	ctx := context.Background()
	m := a.pm()
	if !m.Active("p1fake") || len(m.Capabilities("p1fake").Routes) == 0 {
		t.Fatalf("setup: state %q", m.State("p1fake"))
	}
	if _, err := a.Pool().Exec(ctx, `DELETE FROM core.plugins WHERE id='p1fake'`); err != nil {
		t.Fatal(err)
	}
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	caps := m.Capabilities("p1fake")
	if m.Active("p1fake") || m.State("p1fake") == plugingate.Enabled || m.Claimable("p1fake", false) ||
		len(m.EnabledIDs()) != 0 || len(caps.Routes) != 0 {
		t.Fatalf("row missing: state %q active %v claimable %v enabled %v caps %v",
			m.State("p1fake"), m.Active("p1fake"), m.Claimable("p1fake", false), m.EnabledIDs(), caps.Routes)
	}
	if w := p1Do(a, "GET", "/api/v1/p1fake/ping"); w.Code != 404 {
		t.Fatalf("HTTP gate with the row missing: %d %s", w.Code, w.Body)
	}
}

// TestR02_L3_SyncWithoutPlugins: a deploy 1 -> 0 plugins marks the rows missing (never deletes them), and 0 -> 1 makes
// the plugin active again on its kept approval. Two apps (replicas) on one database agree.
func TestR02_L3_SyncWithoutPlugins(t *testing.T) {
	one := r02DBApp(t, true, newP1Fake())
	ctx := context.Background()
	st, en, hash := r02Row(t, one, "p1fake")
	if st != "active" || !en || hash == "" {
		t.Fatalf("1 plugin: %s %v %q", st, en, hash)
	}
	// 1 -> 0: a replica of the new deploy, while the old one still runs.
	zero := r02DBApp(t, false)
	if st, en, h := r02Row(t, zero, "p1fake"); st != plugingate.Missing || !en || h != hash {
		t.Fatalf("0 plugins: %s %v %q (want missing, enabled and approval kept)", st, en, h)
	}
	zero2 := r02DBApp(t, false) // second replica of the 0-plugin deploy: idempotent
	if st, _, h := r02Row(t, zero2, "p1fake"); st != plugingate.Missing || h != hash {
		t.Fatalf("second replica: %s %q", st, h)
	}
	if err := zero.pm().Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if zero.pm().State("p1fake") != plugingate.Missing {
		t.Fatalf("0-plugin replica state %q", zero.pm().State("p1fake"))
	}
	// 0 -> 1: the plugin comes back active on its approval.
	back := r02DBApp(t, false, newP1Fake())
	if st, en, h := r02Row(t, back, "p1fake"); st != "active" || !en || h != hash || !back.pm().Active("p1fake") {
		t.Fatalf("0 -> 1: %s %v %q active %v", st, en, h, back.pm().Active("p1fake"))
	}
}
