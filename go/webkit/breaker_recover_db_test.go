package webkit

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
)

// breakerClock is the injected clock of the breaker tests: nothing sleeps, the test moves time.
type breakerClock struct{ ns atomic.Int64 }

func newBreakerClock() *breakerClock {
	c := &breakerClock{}
	c.ns.Store(time.Now().UnixNano())
	return c
}
func (c *breakerClock) now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *breakerClock) advance(d time.Duration) { c.ns.Add(int64(d)) }
func (c *breakerClock) set(t time.Time)         { c.ns.Store(t.UnixNano()) }

// breakerEnv is a p1 environment whose manager runs on an injected clock with the default breaker settings
// (cooldown 5 min, max 1 h, 5 automatic recoveries, backoff reset after 30 min).
func breakerEnv(t *testing.T) (*p1Env, *breakerClock, *plugins.Manager) {
	t.Helper()
	e := p1DBApp(t)
	clk := newBreakerClock()
	pm := e.app.pm()
	cfg := pm.Config()
	cfg.BreakerCooldown, cfg.BreakerMaxCooldown, cfg.BreakerResetAfter, cfg.BreakerMaxRecoveries = 5*time.Minute, time.Hour, 30*time.Minute, 5
	pm.Configure(cfg)
	pm.SetClock(clk.now)
	return e, clk, pm
}

type tripRow struct {
	state, reason string
	enabled       bool
	until         *time.Time
	streak        int
}

func (e *p1Env) tripRow(id string) (r tripRow) {
	e.t.Helper()
	if err := e.app.Pool().QueryRow(context.Background(), `SELECT state, state_reason, enabled, tripped_until, trip_streak
		FROM core.plugins WHERE id=$1`, id).Scan(&r.state, &r.reason, &r.enabled, &r.until, &r.streak); err != nil {
		e.t.Fatal(err)
	}
	return
}

func (e *p1Env) routeCode() int { return e.do("GET", "/api/v1/p1fake/ping", "").Code }

// sameTime compares instants at the precision of timestamptz (microseconds).
func sameTime(a, b time.Time) bool {
	return a.Truncate(time.Microsecond).Equal(b.Truncate(time.Microsecond))
}

func recoverDue(t *testing.T, m *plugins.Manager) int {
	t.Helper()
	n, err := m.RecoverDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestBreaker_TripCooldownAutoRecover: a trip is persisted with a deadline, the plugin stays gated until the
// deadline (not a second before), then returns to service by itself, audited as plugin.recovered.
func TestBreaker_TripCooldownAutoRecover(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	if e.routeCode() != 204 {
		t.Fatalf("route before the trip: %d (want 204)", e.routeCode())
	}
	start := clk.now()
	if err := pm.Trip(ctx, "p1fake", "http_5xx"); err != nil {
		t.Fatal(err)
	}
	r := e.tripRow("p1fake")
	if r.state != "tripped" || r.reason != plugins.ReasonBreakerTripped || r.streak != 1 || r.until == nil ||
		!sameTime(*r.until, start.Add(5*time.Minute)) {
		t.Fatalf("trip row: %+v (want deadline %s)", r, start.Add(5*time.Minute))
	}
	if e.routeCode() != 404 || pm.State("p1fake") != plugingate.Tripped {
		t.Fatalf("a tripped plugin stays gated (404 plugin_disabled): %d %s", e.routeCode(), pm.State("p1fake"))
	}
	if w := e.do("GET", "/api/v1/plugins/p1fake", ""); !p1Has(w.Body.Bytes(), `"tripped_until"`) || !p1Has(w.Body.Bytes(), `"state_reason":"breaker_tripped"`) {
		t.Fatalf("API view: %s", w.Body)
	}
	clk.advance(5*time.Minute - time.Second)
	if recoverDue(t, pm) != 0 || pm.State("p1fake") != plugingate.Tripped {
		t.Fatal("recovered before the deadline")
	}
	clk.advance(time.Second)
	if recoverDue(t, pm) != 1 {
		t.Fatal("not recovered at the deadline")
	}
	r = e.tripRow("p1fake")
	if r.state != "active" || !r.enabled || r.until != nil || r.reason != "" || r.streak != 1 {
		t.Fatalf("recovered row: %+v", r)
	}
	if pm.State("p1fake") != plugingate.Enabled || e.routeCode() != 204 {
		t.Fatalf("recovered plugin must serve again: %s %d", pm.State("p1fake"), e.routeCode())
	}
	if e.audits("plugin.tripped", "p1fake") != 1 || e.audits("plugin.recovered", "p1fake") != 1 {
		t.Fatalf("audit: tripped %d recovered %d", e.audits("plugin.tripped", "p1fake"), e.audits("plugin.recovered", "p1fake"))
	}
	if recoverDue(t, pm) != 0 {
		t.Fatal("a second pass must find nothing")
	}
}

// TestBreaker_RetripBackoffExhaustionAndReset: a quick re-trip doubles the cooldown up to the cap, the sixth
// consecutive trip has no deadline (operator), a trip after a healthy period starts over, and :enable resets all.
func TestBreaker_RetripBackoffExhaustionAndReset(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	want := []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute, time.Hour}
	for i, d := range want {
		at := clk.now()
		if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
			t.Fatal(err)
		}
		r := e.tripRow("p1fake")
		if r.streak != i+1 || r.until == nil || !sameTime(*r.until, at.Add(d)) {
			t.Fatalf("trip %d: %+v, want cooldown %s", i+1, r, d)
		}
		clk.set(*r.until)
		if recoverDue(t, pm) != 1 {
			t.Fatalf("trip %d: not recovered", i+1)
		}
		clk.advance(time.Minute) // healthy for less than the reset period: the next trip is a re-trip
	}
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	r := e.tripRow("p1fake")
	if r.state != "tripped" || r.reason != plugins.ReasonBreakerExhausted || r.until != nil || r.streak != 6 {
		t.Fatalf("sixth consecutive trip must wait for an operator: %+v", r)
	}
	clk.advance(48 * time.Hour)
	if recoverDue(t, pm) != 0 || pm.State("p1fake") != plugingate.Tripped {
		t.Fatal("an exhausted breaker must never recover by itself")
	}
	if w := e.action("p1fake", "enable", ""); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	if r := e.tripRow("p1fake"); r.state != "active" || r.streak != 0 || r.until != nil {
		t.Fatalf("manual enable resets the backoff: %+v", r)
	}

	// a healthy period resets the streak: trip, recover, stay healthy 31 min, trip again = a first trip (5 min)
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	clk.set(*e.tripRow("p1fake").until)
	if recoverDue(t, pm) != 1 {
		t.Fatal("not recovered")
	}
	clk.advance(31 * time.Minute)
	at := clk.now()
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	if r := e.tripRow("p1fake"); r.streak != 1 || r.until == nil || !sameTime(*r.until, at.Add(5*time.Minute)) {
		t.Fatalf("trip after a healthy period: %+v", r)
	}
}

// TestBreaker_ManualDisableNeverAutoRecovers: :disable on a tripped plugin ends the trip and leaves the plugin
// disabled for good; no cooldown can bring it back.
func TestBreaker_ManualDisableNeverAutoRecovers(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	if w := e.action("p1dep", "disable", ""); w.Code != 200 { // p1dep requires p1fake
		t.Fatal(w.Body)
	}
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	if w := e.action("p1fake", "disable", ""); w.Code != 200 {
		t.Fatalf("disable a tripped plugin: %d %s", w.Code, w.Body)
	}
	r := e.tripRow("p1fake")
	if r.state != "active" || r.enabled || r.until != nil || r.reason != "" {
		t.Fatalf("manual disable must replace the trip: %+v", r)
	}
	clk.advance(72 * time.Hour)
	if recoverDue(t, pm) != 0 || pm.State("p1fake") != plugingate.Disabled || e.routeCode() != 404 {
		t.Fatalf("a manually disabled plugin must stay disabled: %s %d", pm.State("p1fake"), e.routeCode())
	}
	if e.audits("plugin.recovered", "p1fake") != 0 {
		t.Fatal("no recovery audit expected")
	}
	var prev string
	if err := e.app.Pool().QueryRow(ctx, `SELECT changes->>'previous_state' FROM core.audit_events
		WHERE action='plugin.disabled' AND changes->>'plugin'='p1fake' AND occurred_at >= $1 ORDER BY occurred_at DESC LIMIT 1`, e.start).Scan(&prev); err != nil || prev != "tripped" {
		t.Fatalf("plugin.disabled must record that it ended a trip: %q %v", prev, err)
	}
}

// TestBreaker_ManualEnableDuringTrip: :enable returns the plugin at once, clears the deadline and the streak, and the
// old deadline then does nothing.
func TestBreaker_ManualEnableDuringTrip(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	if err := pm.Trip(ctx, "p1fake", "http_5xx"); err != nil {
		t.Fatal(err)
	}
	clk.advance(time.Minute)
	if w := e.action("p1fake", "enable", ""); w.Code != 200 || pm.State("p1fake") != plugingate.Enabled {
		t.Fatalf("enable during the cooldown: %d %s", w.Code, w.Body)
	}
	if r := e.tripRow("p1fake"); r.state != "active" || r.until != nil || r.streak != 0 {
		t.Fatalf("row: %+v", r)
	}
	clk.advance(time.Hour)
	if recoverDue(t, pm) != 0 || e.audits("plugin.recovered", "p1fake") != 0 {
		t.Fatal("the breaker must not act on a plugin an operator re-enabled")
	}
	if e.routeCode() != 204 {
		t.Fatal("route must serve")
	}
}

// TestBreaker_RestartDuringTripKeepsDeadline: the deadline is in the row, so a restart (Prepare + Sync) keeps the
// plugin tripped with the same deadline, and a fresh process finishes the recovery when the time comes.
func TestBreaker_RestartDuringTripKeepsDeadline(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	before := e.tripRow("p1fake")
	if err := pm.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pm.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	after := e.tripRow("p1fake")
	if after.state != "tripped" || after.until == nil || !sameTime(*after.until, *before.until) || after.streak != before.streak {
		t.Fatalf("restart changed the trip: before %+v after %+v", before, after)
	}

	pod2 := plugins.New(plugins.Config{CacheTTL: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pod2.SetDB(e.app.Pool())
	pod2.SetClock(clk.now)
	if _, err := pod2.Register(newP1Fake()); err != nil {
		t.Fatal(err)
	}
	if err := pod2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if pod2.State("p1fake") != plugingate.Tripped {
		t.Fatalf("the restarted pod must see the plugin tripped: %s", pod2.State("p1fake"))
	}
	clk.set(*before.until)
	if recoverDue(t, pod2) != 1 || pod2.State("p1fake") != plugingate.Enabled {
		t.Fatalf("the restarted pod must complete the recovery: %s", pod2.State("p1fake"))
	}
	if err := pm.Refresh(ctx); err != nil || pm.State("p1fake") != plugingate.Enabled {
		t.Fatalf("the first pod must observe it: %v %s", err, pm.State("p1fake"))
	}
}

// TestBreaker_TwoReplicasSingleTransition: two runtimes poll the same expired cooldown at the same time; the
// conditional UPDATE lets exactly one of them perform (and audit) the transition, the other pod only observes it.
func TestBreaker_TwoReplicasSingleTransition(t *testing.T) {
	e, clk, pm1 := breakerEnv(t)
	ctx := context.Background()
	var pod2Recovered atomic.Int32
	pod2 := plugins.New(plugins.Config{CacheTTL: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pod2.SetDB(e.app.Pool())
	pod2.SetClock(clk.now)
	pod2.SetHooks(plugins.Hooks{OnRecover: func(context.Context, pgx.Tx, string, plugins.TripInfo) error {
		pod2Recovered.Add(1)
		return nil
	}})
	if _, err := pod2.Register(newP1Fake()); err != nil {
		t.Fatal(err)
	}
	for round := 1; round <= 3; round++ {
		if err := pm1.Trip(ctx, "p1fake", "http_5xx"); err != nil {
			t.Fatal(err)
		}
		if err := pod2.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		if pod2.State("p1fake") != plugingate.Tripped {
			t.Fatal("pod2 must observe the trip")
		}
		var version int64
		if err := e.app.Pool().QueryRow(ctx, `SELECT version FROM core.plugins WHERE id='p1fake'`).Scan(&version); err != nil {
			t.Fatal(err)
		}
		clk.set(*e.tripRow("p1fake").until)
		var wg sync.WaitGroup
		var total atomic.Int32
		start := make(chan struct{})
		for _, m := range []*plugins.Manager{pm1, pod2} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				n, err := m.RecoverDue(ctx)
				if err != nil {
					t.Error(err)
				}
				total.Add(int32(n))
			}()
		}
		close(start)
		wg.Wait()
		if total.Load() != 1 {
			t.Fatalf("round %d: %d replicas performed the transition, want exactly 1", round, total.Load())
		}
		var after int64
		if err := e.app.Pool().QueryRow(ctx, `SELECT version FROM core.plugins WHERE id='p1fake'`).Scan(&after); err != nil || after != version+1 {
			t.Fatalf("round %d: row version %d -> %d (%v), want one write", round, version, after, err)
		}
		if err := pod2.Refresh(ctx); err != nil || pod2.State("p1fake") != plugingate.Enabled {
			t.Fatalf("round %d: pod2 must observe the recovery: %v %s", round, err, pod2.State("p1fake"))
		}
		if err := pm1.Refresh(ctx); err != nil || pm1.State("p1fake") != plugingate.Enabled {
			t.Fatalf("round %d: pod1 must observe the recovery: %v %s", round, err, pm1.State("p1fake"))
		}
		clk.advance(time.Minute)
	}
	if got := e.audits("plugin.recovered", "p1fake") + int(pod2Recovered.Load()); got != 3 {
		t.Fatalf("recovery audited %d times over 3 transitions", got)
	}
}

// TestBreaker_RecoveryKeepsApprovalGate: a plugin whose capabilities changed while it was tripped comes back as
// pending_approval, never as active: the breaker must not bypass the approval.
func TestBreaker_RecoveryKeepsApprovalGate(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash='sha256:old' WHERE id='p1fake'`); err != nil {
		t.Fatal(err)
	}
	clk.advance(10 * time.Minute)
	if recoverDue(t, pm) != 1 {
		t.Fatal("transition expected")
	}
	if r := e.tripRow("p1fake"); r.state != "pending_approval" {
		t.Fatalf("row: %+v", r)
	}
	if pm.State("p1fake") != plugingate.PendingApproval {
		t.Fatalf("state %s", pm.State("p1fake"))
	}
}

func failN(m *plugins.Manager, n int) {
	for range n {
		m.RecordPanic("p1fake", "http", "boom") // one breaker failure, like a recovered handler panic
	}
}

func waitState(t *testing.T, what string, m *plugins.Manager, want string) {
	t.Helper()
	r10Wait(t, what, func() bool { return m.State("p1fake") == want })
}

// TestBreaker_FailuresTripAgainAfterRecovery: driven by failures (not by calling Trip), a recovered plugin must trip
// again on the pod that recovered it and on a pod that only observed the recovery.
func TestBreaker_FailuresTripAgainAfterRecovery(t *testing.T) {
	e, clk, pm1 := breakerEnv(t)
	ctx := context.Background()
	cfg := pm1.Config()
	cfg.BreakerThreshold = 3
	pm1.Configure(cfg)
	pod2 := plugins.New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pod2.SetDB(e.app.Pool())
	pod2.SetClock(clk.now)
	if _, err := pod2.Register(newP1Fake()); err != nil {
		t.Fatal(err)
	}
	if err := pod2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	// round 1: pod1 trips and recovers the plugin itself, then trips again from failures alone
	failN(pm1, 3)
	waitState(t, "pod1 trip", pm1, plugingate.Tripped)
	clk.set(*e.tripRow("p1fake").until)
	if recoverDue(t, pm1) != 1 {
		t.Fatal("pod1 did not recover")
	}
	failN(pm1, 2)
	if pm1.State("p1fake") != plugingate.Enabled {
		t.Fatal("two failures must not trip a threshold of 3")
	}
	failN(pm1, 1)
	waitState(t, "pod1 second trip (the recovering pod must be re-armed)", pm1, plugingate.Tripped)
	if r := e.tripRow("p1fake"); r.streak != 2 {
		t.Fatalf("streak %+v", r)
	}
	// round 2: pod2 only observed pod1's trips; it recovers, then pod1 (observer) and pod2 trip from failures
	if err := pod2.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	clk.set(*e.tripRow("p1fake").until)
	if recoverDue(t, pod2) != 1 {
		t.Fatal("pod2 did not recover")
	}
	if err := pm1.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	failN(pm1, 3) // pod1 observed the recovery through Refresh
	waitState(t, "observer pod trip", pm1, plugingate.Tripped)
	if r := e.tripRow("p1fake"); r.streak != 3 {
		t.Fatalf("streak %+v", r)
	}
	clk.set(*e.tripRow("p1fake").until)
	if recoverDue(t, pod2) != 1 {
		t.Fatal("pod2 did not recover again")
	}
	failN(pod2, 3)
	waitState(t, "pod2 trip after its own recovery", pod2, plugingate.Tripped)
}

// TestBreaker_RecoveryNeverBypassesApproval: a plugin whose capabilities hash changed while it was tripped is put in
// pending_approval by the next deploy (Prepare), and a pod of another version cannot recover the row at all.
func TestBreaker_RecoveryNeverBypassesApproval(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	// an older build (another installed version) must not win the recovery, whatever its own hash says
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET version_installed='0.0.1-other' WHERE id='p1fake'`); err != nil {
		t.Fatal(err)
	}
	clk.advance(time.Hour)
	if recoverDue(t, pm) != 0 || e.tripRow("p1fake").state != "tripped" {
		t.Fatal("a pod of another version recovered the plugin")
	}
	// the new deploy: hash differs from the approval -> pending_approval, the trip is dropped
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash='sha256:old' WHERE id='p1fake'`); err != nil {
		t.Fatal(err)
	}
	if err := pm.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pm.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if r := e.tripRow("p1fake"); r.state != "pending_approval" || r.until != nil {
		t.Fatalf("row after the deploy: %+v", r)
	}
	if recoverDue(t, pm) != 0 {
		t.Fatal("nothing to recover")
	}
}

// TestBreaker_OldBinaryDisableIsNotARecovery: a plugin an older binary disabled while tripped keeps its deadline; the
// deadline passing clears the trip silently (still disabled, no plugin.recovered).
func TestBreaker_OldBinaryDisableIsNotARecovery(t *testing.T) {
	e, clk, pm := breakerEnv(t)
	ctx := context.Background()
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET enabled=false WHERE id='p1fake'`); err != nil { // what the old :disable wrote
		t.Fatal(err)
	}
	clk.advance(time.Hour)
	if recoverDue(t, pm) != 0 {
		t.Fatal("not a recovery")
	}
	if r := e.tripRow("p1fake"); r.state != "active" || r.enabled || r.until != nil {
		t.Fatalf("row: %+v", r)
	}
	if e.audits("plugin.recovered", "p1fake") != 0 || pm.State("p1fake") != plugingate.Disabled {
		t.Fatal("must stay disabled without a recovery audit")
	}
}

// TestBreaker_DatabaseClockDecides: without an injected clock the deadline is written and compared with the database
// clock, not the pod's.
func TestBreaker_DatabaseClockDecides(t *testing.T) {
	e := p1DBApp(t)
	ctx := context.Background()
	pm := e.app.pm() // real clock: no SetClock
	if err := pm.Trip(ctx, "p1fake", "panic"); err != nil {
		t.Fatal(err)
	}
	var secs float64
	if err := e.app.Pool().QueryRow(ctx, `SELECT extract(epoch FROM tripped_until - clock_timestamp()) FROM core.plugins WHERE id='p1fake'`).Scan(&secs); err != nil || secs < 290 || secs > 300 {
		t.Fatalf("deadline is %.0fs after the database time (%v), want ~300", secs, err)
	}
	if recoverDue(t, pm) != 0 {
		t.Fatal("recovered before the database deadline")
	}
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET tripped_until = clock_timestamp() - interval '1 second' WHERE id='p1fake'`); err != nil {
		t.Fatal(err)
	}
	if recoverDue(t, pm) != 1 || pm.State("p1fake") != plugingate.Enabled {
		t.Fatal("not recovered after the database deadline")
	}
}
