package webkit

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

// p5Gated is a plugin with one contribution of every kind the external review (EXTERNAL-6 P0 #2, #4) found ungated:
// a Runner, a search provider that can panic, an ownership provider that can fail, and a service.
type p5Gated struct {
	p5Fake
	runs, running atomic.Int64
	searchPanic   atomic.Bool
	ownErr        atomic.Bool
	svcPanic      bool
}

func (p *p5Gated) Run(ctx context.Context) error {
	p.runs.Add(1)
	p.running.Add(1)
	defer p.running.Add(-1)
	<-ctx.Done()
	return nil
}

func (p *p5Gated) Extensions() module.Extensions {
	return module.Extensions{Search: []module.SearchProvider{p5Search{p}}, Ownership: []module.OwnershipProvider{p5Own{p}}}
}

func (p *p5Gated) Provides() []module.ServiceDef {
	return []module.ServiceDef{module.ProvideService(p.id+".svc", func() *p5Gated {
		if p.svcPanic {
			var nilp *p5Gated
			_ = nilp.id // a getter that dereferences state Init never set
		}
		return p
	})}
}

type p5Search struct{ p *p5Gated }

func (s p5Search) Kind() string     { return s.p.id }
func (p5Search) Label() module.I18n { return module.I18n{"vi": "x", "en": "x"} }
func (s p5Search) Search(_ context.Context, q string, _ int) ([]module.SearchHit, error) {
	if s.p.searchPanic.Load() {
		panic("p5 search provider boom")
	}
	return []module.SearchHit{{ID: uuid.New(), Title: "gated " + q, Link: "/p5gated", Score: 1}}, nil
}

type p5Own struct{ p *p5Gated }

func (o p5Own) Kind() string { return o.p.id + "_thing" }
func (o p5Own) CountOwned(context.Context, uuid.UUID) (int, error) {
	if o.p.ownErr.Load() {
		return 0, errors.New("p5 plugin storage unavailable")
	}
	return 1, nil
}
func (p5Own) Transfer(context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (int, error) { return 0, nil }

func p5GatedPlugin(id, extra string) *p5Gated {
	m := p5FakeManifest(id, extra+"\nprovides_services: ["+id+".svc]")
	m = strings.Replace(m, "  events_subscribe:", "  search: true\n  events_subscribe:", 1)
	return &p5Gated{p5Fake: p5Fake{id: id, manifest: m}}
}

// TestP_5_GateGaps: every contribution follows the plugin state (EXTERNAL-6 P0 #4) and plugin faults degrade
// instead of breaking the core (P0 #2).
func TestP_5_GateGaps(t *testing.T) {
	saved := plugins.RunnerPoll
	plugins.RunnerPoll = 20 * time.Millisecond
	t.Cleanup(func() { plugins.RunnerPoll = saved })
	g := p5GatedPlugin("p5gated", "requires: [inventory]")
	broken := p5GatedPlugin("p5broken", "")
	broken.initErr, broken.svcPanic = errors.New("p5broken: init fails"), true
	// a non-critical plugin whose Init fails and whose service getter panics: Build still succeeds
	e := p5DBApp(t, []string{"inventory", "p5gated", "p5broken"}, inventory.New(), g, broken)
	ctx := context.Background()
	if st := e.app.pm().State("p5broken"); st != plugingate.Failed {
		t.Fatalf("p5broken: %s", st)
	}
	if _, err := e.app.deps.Services.Lookup("p5broken.svc"); !errors.Is(err, module.ErrServiceNotFound) {
		t.Fatalf("service of a failed plugin: %v", err)
	}
	if _, err := e.app.deps.Services.Lookup("p5gated.svc"); err != nil {
		t.Fatalf("service of an enabled plugin: %v", err)
	}

	// Runner: runs while active, stopped when gated (here: its requirement is disabled), restarted when re-enabled.
	rctx, cancel := context.WithCancel(ctx)
	runnerDone := make(chan struct{})
	go func() { defer close(runnerDone); e.app.plugins.RunPluginRunner(rctx, "p5gated", g) }()
	defer func() { cancel(); <-runnerDone }() // before the cleanup that restores RunnerPoll
	waitFor(t, "runner started", func() bool { return g.running.Load() == 1 })

	// Search: a panicking provider is recovered, counted, and the other providers still answer.
	g.searchPanic.Store(true)
	before := p1Metric(metrics.PluginPanics.WithLabelValues("p5gated", "search"))
	if w := e.do("GET", "/api/v1/search?q=zz", ""); w.Code != 200 {
		t.Fatalf("search with a panicking provider: %d %s", w.Code, w.Body)
	}
	if p1Metric(metrics.PluginPanics.WithLabelValues("p5gated", "search")) != before+1 {
		t.Fatal("search panic must be counted (webkit_plugin_panics_total{kind=search})")
	}
	g.searchPanic.Store(false)

	// Ownerships: a failing plugin provider is left out instead of a 500.
	g.ownErr.Store(true)
	if w := e.do("GET", "/api/v1/users/"+e.actor.String()+"/ownerships", ""); w.Code != 200 {
		t.Fatalf("ownerships with a failing plugin provider: %d %s", w.Code, w.Body)
	}
	g.ownErr.Store(false)

	// Settings: the core /settings neither lists nor accepts a plugin's setting; /plugins/{id}/settings does.
	w := e.do("GET", "/api/v1/settings", "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "low_stock_threshold") {
		t.Fatalf("core /settings must not expose plugin settings: %d %.300s", w.Code, w.Body)
	}
	if w := e.do("PATCH", "/api/v1/settings", `{"inventory":{"low_stock_threshold":3}}`, "Content-Type", "application/merge-patch+json",
		"If-Match", w.Header().Get("ETag")); w.Code != 422 || !strings.Contains(w.Body.String(), "unknown_field") {
		t.Fatalf("core /settings must refuse a plugin setting: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/plugins/inventory/settings", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "low_stock_threshold") {
		t.Fatalf("plugin settings endpoint: %d %s", w.Code, w.Body)
	}

	// Import ready for commit, then the plugin is disabled: :commit is refused, a queued commit job fails the import.
	w = e.upload("resources", "create_only", "name,kind\np5-gate-"+uuid.NewString()[:6]+",server\n")
	impID, _ := p5JSON(t, w)["id"].(string)
	e.drain()

	if w := e.action("p5gated", "disable"); w.Code != 200 {
		t.Fatalf("disable p5gated: %d %s", w.Code, w.Body)
	}
	if w := e.action("inventory", "disable"); w.Code != 200 {
		t.Fatalf("disable inventory: %d %s", w.Code, w.Body)
	}
	if w := e.action("p5gated", "enable"); w.Code != 409 {
		t.Fatalf("enable before its requirement: %d", w.Code)
	}
	// force the "requirement gated while the dependent stays enabled" case (a trip of inventory)
	if w := e.action("inventory", "enable"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := e.action("p5gated", "enable"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	waitFor(t, "runner restarted", func() bool { return g.running.Load() == 1 && g.runs.Load() >= 1 })
	if err := e.app.pm().Trip(ctx, "inventory", "test"); err != nil {
		t.Fatal(err)
	}
	// transitive requires: p5gated is enabled but its requirement is tripped -> not active anywhere
	if e.app.pm().Active("p5gated") {
		t.Fatal("Active must apply requires transitively")
	}
	for _, id := range e.app.pm().EnabledIDs() {
		if id == "p5gated" || id == "inventory" {
			t.Fatalf("EnabledIDs (/meta enabled_plugins) lists %s while inventory is tripped", id)
		}
	}
	waitFor(t, "runner stopped while gated", func() bool { return g.running.Load() == 0 })
	runs := g.runs.Load()
	if _, err := e.app.deps.Services.Lookup("inventory.resources"); !errors.Is(err, module.ErrServiceNotFound) {
		t.Fatalf("service of a tripped plugin: %v", err)
	}
	if w := e.do("POST", "/api/v1/imports/"+impID+":commit", "", "If-Match", e.etag("/api/v1/imports/"+impID)); w.Code != 404 || p5Code(w) != "plugin_disabled" {
		t.Fatalf(":commit into a gated plugin: %d %s", w.Code, w.Body)
	}
	// the commit job was queued (status committing) before the plugin was gated
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.imports SET status = 'committing' WHERE id = $1`, impID); err != nil {
		t.Fatal(err)
	}
	if err := e.app.core.dataio.Service().CommitImport(ctx, uuid.MustParse(impID), false); err != nil {
		t.Fatal(err)
	}
	if w := e.do("GET", "/api/v1/imports/"+impID, ""); !strings.Contains(w.Body.String(), `"status":"failed"`) {
		t.Fatalf("queued commit job into a gated plugin must fail the import: %s", w.Body)
	}
	// plugin notifications are dropped while the plugin is gated
	gated := p1Metric(metrics.PluginNotifications.WithLabelValues("inventory", "gated"))
	if err := e.app.core.notify.Service().HandlePluginSend(ctx, module.Job{Payload: []byte(`{"plugin":"inventory","user_id":"` +
		e.actor.String() + `","type":"inventory.resource_expiring","title":{"en":"x"},"body":{"en":"x"}}`)}); err != nil {
		t.Fatal(err)
	}
	if p1Metric(metrics.PluginNotifications.WithLabelValues("inventory", "gated")) != gated+1 {
		t.Fatal("a gated plugin's notification must be dropped")
	}
	if n := e.count(`SELECT count(*) FROM core.notifications WHERE user_id=$1 AND type='inventory.resource_expiring'`, e.actor); n != 0 {
		t.Fatalf("notification delivered for a gated plugin: %d", n)
	}

	// re-enable: Runner starts again
	if w := e.action("inventory", "enable"); w.Code != 200 {
		t.Fatal(w.Body)
	}
	waitFor(t, "runner restarted after enable", func() bool { return g.running.Load() == 1 && g.runs.Load() > runs })
	cancel()
	waitFor(t, "runner stopped at shutdown", func() bool { return g.running.Load() == 0 })
}
