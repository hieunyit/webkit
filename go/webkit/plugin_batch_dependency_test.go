package webkit

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

// p5Fake is a minimal plugin for the P5 tests: a manifest, one route, optional event subscription with a batch
// handler (set in Init through Deps.Events, the audit forwarder idiom).
type p5Fake struct {
	module.Base
	id, manifest string
	batch        bool
	initErr      error

	mu      sync.Mutex
	deps    module.Deps
	panicky atomic.Bool
	batches atomic.Int64
	events  atomic.Int64
	session atomic.Value // session_user seen by the batch handler
}

func (p *p5Fake) Name() string     { return p.id }
func (p *p5Fake) Manifest() []byte { return []byte(p.manifest) }
func (p *p5Fake) Permissions() []module.Permission {
	return []module.Permission{module.Perm(p.id+":read", "Đọc", "Read")}
}
func (p *p5Fake) Routes(r module.Router) {
	r.GET("/"+p.id, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, module.Require(p.id+":read"))
}

func (p *p5Fake) Events() []module.Subscription {
	if !p.batch {
		return nil
	}
	return []module.Subscription{{Name: p.id + ".collect", Event: p.id + ".thing",
		Handle: func(ctx context.Context, e module.Event) error { return p.handle(ctx, []module.Event{e}) }}}
}

type p5BatchSetter interface {
	SetBatchHandler(string, int, int, func(context.Context, []module.Event) error)
}

func (p *p5Fake) Init(_ context.Context, d module.Deps) error {
	p.mu.Lock()
	p.deps = d
	p.mu.Unlock()
	if p.batch {
		bs, ok := d.Events.(p5BatchSetter)
		if !ok {
			panic("plugin Deps.Events has no SetBatchHandler")
		}
		bs.SetBatchHandler(p.id+".collect", 50, 5, p.handle)
	}
	return p.initErr
}

func (p *p5Fake) handle(ctx context.Context, evs []module.Event) error {
	if p.panicky.Load() {
		panic("p5 batch handler boom")
	}
	var who string
	if err := p.deps.DB.QueryRow(ctx, `SELECT session_user::text`).Scan(&who); err != nil {
		return err
	}
	p.session.Store(who)
	p.batches.Add(1)
	p.events.Add(int64(len(evs)))
	return nil
}

func p5FakeManifest(id, extra string) string {
	return `
id: ` + id + `
name: {vi: Plugin P5, en: P5 plugin}
description: {vi: Chỉ dùng trong test, en: Test only}
version: 0.1.0
webkit_compat: ">=0.0.0"
default_enabled: true
` + extra + `
limits: {job_workers: 1, rate_limit: 1000, burst: 1000}
capabilities:
  routes: [/` + id + `]
  permissions: ["` + id + `:*"]
  events_publish: ["` + id + `.*"]
  events_subscribe: ["` + id + `.*"]
`
}

// TestP_5_BatchSubscriptionIsolated: a plugin's batch subscription (SetBatchHandler through its Deps.Events) runs on
// its own pool and login role, under the same isolation as single subscriptions: a panic is recovered and counted
// (panics_total{kind="event"}), counts toward the breaker which trips the plugin (audit plugin.tripped), and a
// tripped plugin's deliveries stay pending. Registering a batch handler for a subscription the plugin does not own
// (the core audit forwarder) is a capability violation and is ignored.
func TestP_5_BatchSubscriptionIsolated(t *testing.T) {
	t.Setenv("WEBKIT_PLUGINS_BREAKER_THRESHOLD", "3")
	p := &p5Fake{id: "p5batch", manifest: p5FakeManifest("p5batch", ""), batch: true}
	e := p5DBApp(t, []string{"p5batch"}, p)
	ctx := context.Background()
	js := e.app.core.jobs.Service()
	if st := e.app.pm().State("p5batch"); st != plugingate.Enabled {
		t.Fatalf("state %s", st)
	}
	for i := 0; i < 3; i++ {
		if err := js.Publish(ctx, nil, "p5batch.thing", map[string]any{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	e.drain()
	if p.events.Load() != 3 || p.batches.Load() != 1 {
		t.Fatalf("batch delivery: batches=%d events=%d", p.batches.Load(), p.events.Load())
	}
	if who, _ := p.session.Load().(string); who != "webkit_plugin_p5batch" {
		t.Fatalf("batch handler must run on the plugin pool, session_user=%q", who)
	}

	// notify_send without capabilities.notify: refused by Deps.Notify and by the database
	if err := p.deps.Notify.Send(ctx, nil, module.Notification{UserID: e.actor, Type: "p5batch.ping"}); err == nil {
		t.Fatal("Deps.Notify without capabilities.notify must refuse")
	}
	if _, err := p.deps.DB.Exec(ctx, `SELECT core_api.notify_send($1, 'p5batch.ping', '{}'::jsonb, '{}'::jsonb, '', '{}'::jsonb)`, e.actor); err == nil {
		t.Fatal("core_api.notify_send without capabilities.notify must refuse")
	}

	// Hijack attempt: replace the core audit forwarder's batch handler.
	before := p1Metric(metrics.PluginViolations.WithLabelValues("p5batch", "event_subscribe"))
	p.deps.Events.(p5BatchSetter).SetBatchHandler(audit.ForwardSubscription, 1, 1, func(context.Context, []module.Event) error { return nil })
	if p1Metric(metrics.PluginViolations.WithLabelValues("p5batch", "event_subscribe")) != before+1 {
		t.Fatal("a batch handler for a foreign subscription must be reported")
	}
	js.SetBatchHandler(audit.ForwardSubscription, 0, 0, nil) // nothing to restore here: the test app has no forwarder

	// Panicking batches: recovered, counted, breaker trips (threshold 3, the violation above counts as one).
	p.panicky.Store(true)
	panics := p1Metric(metrics.PluginPanics.WithLabelValues("p5batch", "event"))
	for i := 0; i < 5 && e.app.pm().State("p5batch") != plugingate.Tripped; i++ {
		if err := js.Publish(ctx, nil, "p5batch.thing", map[string]any{"boom": i}); err != nil {
			t.Fatal(err)
		}
		e.drain()
	}
	if got := p1Metric(metrics.PluginPanics.WithLabelValues("p5batch", "event")) - panics; got < 1 {
		t.Fatalf("batch panics must be counted, got %v", got)
	}
	waitFor(t, "breaker tripped", func() bool { return e.app.pm().State("p5batch") == plugingate.Tripped }) // the trip is persisted asynchronously
	if e.audits("plugin.tripped", "p5batch") != 1 || p1Metric(metrics.PluginTripped.WithLabelValues("p5batch")) != 1 {
		t.Fatal("tripped: audit plugin.tripped and webkit_plugin_tripped must be set")
	}
	// Tripped: new deliveries are not claimed (kept pending for the re-enable).
	p.panicky.Store(false)
	n := p.events.Load()
	if err := js.Publish(ctx, nil, "p5batch.thing", map[string]any{"late": true}); err != nil {
		t.Fatal(err)
	}
	e.drain()
	if p.events.Load() != n {
		t.Fatal("a tripped plugin must not receive deliveries")
	}
	e.coreHealthy("batch plugin tripped")
	if w := e.action("p5batch", "enable"); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.event_deliveries SET next_attempt_at = now() WHERE subscription = 'p5batch.collect' AND status = 'pending'`); err != nil {
		t.Fatal(err)
	}
	e.drain()
	if p.events.Load() <= n {
		t.Fatal("after enable the backlog must be delivered")
	}
}

// TestP_5_DependencyBlock: a plugin that requires inventory blocks disabling inventory (409 plugin_required_by);
// once the dependent is disabled, inventory can be disabled, and the dependent cannot be enabled before it
// (409 dependency_disabled). The real e2e covers the same flow in the Plugin UI.
func TestP_5_DependencyBlock(t *testing.T) {
	dep := &p5Fake{id: "p5dep", manifest: p5FakeManifest("p5dep", "requires: [inventory]")}
	e := p5DBApp(t, []string{"inventory", "p5dep"}, inventory.New(), dep)
	if w := e.action("inventory", "disable"); w.Code != 409 || p5Code(w) != "plugin_required_by" || !strings.Contains(w.Body.String(), `"required_by":["p5dep"]`) {
		t.Fatalf("disable a required plugin: %d %s", w.Code, w.Body)
	}
	if w := e.action("p5dep", "disable"); w.Code != 200 {
		t.Fatalf("disable dependent: %d %s", w.Code, w.Body)
	}
	if w := e.action("inventory", "disable"); w.Code != 200 {
		t.Fatalf("disable inventory: %d %s", w.Code, w.Body)
	}
	if w := e.action("p5dep", "enable"); w.Code != 409 || p5Code(w) != "dependency_disabled" || !strings.Contains(w.Body.String(), `"missing":["inventory"]`) {
		t.Fatalf("enable before its dependency: %d %s", w.Code, w.Body)
	}
	for _, id := range []string{"inventory", "p5dep"} {
		if w := e.action(id, "enable"); w.Code != 200 {
			t.Fatalf("enable %s: %d %s", id, w.Code, w.Body)
		}
	}
}
