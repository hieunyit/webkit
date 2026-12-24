package plugins

import (
	"context"
	"io"
	"log/slog"
	goruntime "runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
)

type fakeClock struct{ ns atomic.Int64 }

func (c *fakeClock) now() time.Time          { return time.Unix(0, c.ns.Load()).UTC() }
func (c *fakeClock) advance(d time.Duration) { c.ns.Add(int64(d)) }

func breakerManager(cfg Config) (*Manager, *Plugin, *fakeClock) {
	m := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	clk := &fakeClock{}
	clk.ns.Store(time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC).UnixNano())
	m.SetClock(clk.now)
	p := &Plugin{ID: "x", Limits: Limits{Concurrency: 1, JobWorkers: 1, RateLimit: 10, Burst: 10}}
	p.rt = newRuntime(m, p)
	m.plugins["x"], m.order = p, []string{"x"}
	return m, p, clk
}

func TestConfigBreakerBounds(t *testing.T) {
	c := Config{}
	c.defaults()
	if c.BreakerCooldown != 5*time.Minute || c.BreakerMaxCooldown != time.Hour || c.BreakerResetAfter != 30*time.Minute || c.BreakerMaxRecoveries != 5 {
		t.Fatalf("defaults: %+v", c)
	}
	c = Config{BreakerCooldown: time.Second, BreakerMaxCooldown: time.Second, BreakerResetAfter: time.Second}
	c.defaults()
	if c.BreakerCooldown != MinBreakerCooldown || c.BreakerMaxCooldown != MinBreakerCooldown || c.BreakerResetAfter != time.Minute {
		t.Fatalf("lower bounds: %+v", c)
	}
	c = Config{BreakerCooldown: 10 * time.Hour, BreakerMaxCooldown: 100 * time.Hour}
	c.defaults()
	if c.BreakerCooldown != time.Hour || c.BreakerMaxCooldown != 24*time.Hour {
		t.Fatalf("upper bounds: %+v", c)
	}
}

func TestPlanTripBackoff(t *testing.T) {
	m, _, clk := breakerManager(Config{})
	now := clk.now()
	recovered := now.Add(-time.Minute)
	cases := []struct {
		name     string
		row      Row
		cooldown time.Duration
		streak   int
		auto     bool
	}{
		{"first trip", Row{}, 5 * time.Minute, 1, true},
		{"re-trip", Row{TripStreak: 1, RecoveredAt: &recovered}, 10 * time.Minute, 2, true},
		{"third", Row{TripStreak: 2, RecoveredAt: &recovered}, 20 * time.Minute, 3, true},
		{"capped", Row{TripStreak: 4, RecoveredAt: &recovered}, time.Hour, 5, true},
		{"exhausted", Row{TripStreak: 5, RecoveredAt: &recovered}, 0, 6, false},
		{"healthy period resets", Row{TripStreak: 4, RecoveredAt: ptr(now.Add(-31 * time.Minute))}, 5 * time.Minute, 1, true},
		{"manual enable resets", Row{TripStreak: 0, RecoveredAt: &recovered}, 5 * time.Minute, 1, true},
	}
	for _, c := range cases {
		info, until := m.planTrip(c.row, now)
		if info.Streak != c.streak || info.Cooldown != c.cooldown || info.AutoRecovers != c.auto || (until == nil) == c.auto {
			t.Errorf("%s: %+v until=%v", c.name, info, until)
		}
		if c.auto && !until.Equal(now.Add(c.cooldown)) {
			t.Errorf("%s: until %v", c.name, until)
		}
	}
	m.cfg.BreakerManual = true
	if info, until := m.planTrip(Row{}, now); info.AutoRecovers || until != nil {
		t.Errorf("auto_recover=false must never schedule a recovery: %+v", info)
	}
}

func ptr[T any](v T) *T { return &v }

// Without a database the manager keeps the rows itself (test harness): trip, wait on the injected clock, recover.
func TestTripAndRecoverInMemory(t *testing.T) {
	m, p, clk := breakerManager(Config{BreakerThreshold: 2, BreakerWindow: time.Minute})
	p.Manifest = &module.PluginManifest{DefaultEnabled: true}
	m.rows["x"] = Row{ID: "x", Enabled: true, State: dbActive, Version: 1}
	ctx := context.Background()
	if st := m.State("x"); st != plugingate.Enabled {
		t.Fatalf("initial state %s", st)
	}
	if err := m.Trip(ctx, "x", "panic"); err != nil {
		t.Fatal(err)
	}
	r := m.rows["x"]
	if m.State("x") != plugingate.Tripped || r.TrippedUntil == nil || !r.TrippedUntil.Equal(clk.now().Add(5*time.Minute)) || r.StateReason != ReasonBreakerTripped {
		t.Fatalf("tripped row: %+v", r)
	}
	if n, _ := m.RecoverDue(ctx); n != 0 {
		t.Fatal("recovered at once")
	}
	clk.advance(5*time.Minute - time.Nanosecond)
	if n, _ := m.RecoverDue(ctx); n != 0 || m.State("x") != plugingate.Tripped {
		t.Fatal("recovered before the deadline")
	}
	clk.advance(time.Nanosecond)
	if n, _ := m.RecoverDue(ctx); n != 1 || m.State("x") != plugingate.Enabled {
		t.Fatalf("not recovered: %s", m.State("x"))
	}
	if r := m.rows["x"]; r.TrippedUntil != nil || r.RecoveredAt == nil || r.TripStreak != 1 {
		t.Fatalf("recovered row: %+v", r)
	}
	// the breaker is armed again with an empty window: it takes the full threshold of failures to trip once more
	// (nothing resets the runtime by hand: recovery itself must re-arm it)
	clk.advance(time.Minute)
	p.rt.fail("panic")
	if m.State("x") != plugingate.Enabled {
		t.Fatal("one failure must not trip")
	}
	p.rt.fail("panic")
	deadline := time.After(5 * time.Second)
	for m.State("x") != plugingate.Tripped { // the trip is written by a goroutine: wait for the state, not for time
		select {
		case <-deadline:
			t.Fatal("a recovered plugin never tripped again: the breaker was not re-armed")
		default:
			goruntime.Gosched()
		}
	}
	if r := m.rows["x"]; r.TripStreak != 2 || !r.TrippedUntil.Equal(clk.now().Add(10*time.Minute)) {
		t.Fatalf("re-trip must double the cooldown: %+v", r)
	}
}

// A plugin that is not active (pending approval, failed...) is not tripped, so a recovery can never promote it.
func TestTripIgnoresNonActive(t *testing.T) {
	m, p, _ := breakerManager(Config{})
	p.Manifest = &module.PluginManifest{DefaultEnabled: true}
	m.rows["x"] = Row{ID: "x", Enabled: true, State: plugingate.PendingApproval, Version: 3}
	if err := m.Trip(context.Background(), "x", "panic"); err != nil {
		t.Fatal(err)
	}
	if r := m.rows["x"]; r.State != plugingate.PendingApproval || r.TrippedUntil != nil {
		t.Fatalf("row: %+v", r)
	}
}
