package jobs_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// fakeClock is a settable module.Clock.
type fakeClock struct{ ns atomic.Int64 }

func newFakeClock(t time.Time) *fakeClock { c := &fakeClock{}; c.ns.Store(t.UnixNano()); return c }
func (c *fakeClock) Now() time.Time       { return time.Unix(0, c.ns.Load()).UTC() }
func (c *fakeClock) Add(d time.Duration)  { c.ns.Add(int64(d)) }

func TestS9_NextScheduleTickIsMinuteAligned(t *testing.T) {
	base := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		now    time.Duration // after 10:00:00
		failed bool
		want   time.Duration
	}{
		{0, false, 250 * time.Millisecond},
		{250 * time.Millisecond, false, time.Minute},
		{260 * time.Millisecond, false, time.Minute - 10*time.Millisecond},
		{7300 * time.Millisecond, false, 52950 * time.Millisecond},
		{59990 * time.Millisecond, false, 260 * time.Millisecond},
		{7300 * time.Millisecond, true, 5 * time.Second},
		{58 * time.Second, true, 2250 * time.Millisecond},
	} {
		if got := jobs.NextScheduleTick(base.Add(c.now), c.failed); got != c.want {
			t.Errorf("NextScheduleTick(+%s, failed=%v) = %s, want %s", c.now, c.failed, got, c.want)
		}
	}
}

// A load test found every-minute jobs queued 0-15 s late: the cron loop ticked every 15 s from process start, not
// from the minute. The loop now ticks just after each minute boundary, whatever the process start time.
func TestS9_ScheduleLoopQueuesSlotsJustAfterTheMinute(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The process starts 7.3 s into a minute: the old 15 s ticker queued each slot 7.3 s late.
	clock := newFakeClock(time.Date(2026, 12, 24, 10, 0, 7, 300_000_000, time.UTC))
	build := func() *jobs.Service {
		jmod := jobs.New()
		dmod := demoMod{jobs: []module.JobHandler{{Name: "demo.every_minute", Schedule: "* * * * *", Handle: func(context.Context, module.Job) error { return nil }}}}
		app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
			d.DB, d.Tx = pool, db.Tx{Pool: pool}
			d.Authz = fakeAuthz{}
			d.Clock = clock
		})
		if err := app.Build(ctx); err != nil {
			t.Fatal(err)
		}
		return jmod.Service()
	}
	svc, other := build(), build()

	const minutes = 5
	end := clock.Now().Truncate(time.Minute).Add(minutes*time.Minute + 30*time.Second)
	after := func(d time.Duration) <-chan time.Time {
		clock.Add(d)
		if clock.Now().After(end) {
			cancel()
		}
		// Another replica ticks at the same instant: each slot must still be queued once.
		if _, err := other.TickSchedules(ctx); err != nil && ctx.Err() == nil {
			t.Error(err)
		}
		ch := make(chan time.Time, 1)
		ch <- clock.Now()
		return ch
	}
	jobs.RunSchedulesWith(ctx, svc, after)

	rows, err := pool.Query(context.Background(), `SELECT run_at FROM core.jobs WHERE name='demo.every_minute' ORDER BY run_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lates []time.Duration
	for rows.Next() {
		var runAt time.Time
		if err := rows.Scan(&runAt); err != nil {
			t.Fatal(err)
		}
		lates = append(lates, runAt.Sub(runAt.Truncate(time.Minute)))
	}
	if len(lates) != minutes {
		t.Fatalf("queued %d slots over %d minutes, want one per minute: %v", len(lates), minutes, lates)
	}
	for _, l := range lates {
		if l > time.Second {
			t.Errorf("slot queued %s after its minute; want at most 1s", l)
		}
	}
	t.Logf("slot queue delay after the minute: %v", lates)
}

// Replicas ticking at the same instant claim each schedule row once.
func TestS9_ConcurrentTicksQueueEachSlotOnce(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	clock := newFakeClock(time.Date(2026, 12, 24, 10, 0, 30, 0, time.UTC))
	var svcs []*jobs.Service
	for range 4 {
		jmod := jobs.New()
		dmod := demoMod{jobs: []module.JobHandler{{Name: "demo.every_minute", Schedule: "* * * * *", Handle: func(context.Context, module.Job) error { return nil }}}}
		app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
			d.DB, d.Tx = pool, db.Tx{Pool: pool}
			d.Authz = fakeAuthz{}
			d.Clock = clock
		})
		if err := app.Build(ctx); err != nil {
			t.Fatal(err)
		}
		svcs = append(svcs, jmod.Service())
	}
	for range 3 {
		clock.Add(jobs.NextScheduleTick(clock.Now(), false))
		var wg sync.WaitGroup
		for _, s := range svcs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := s.TickSchedules(ctx); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.jobs WHERE name='demo.every_minute'`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("queued %d jobs for 3 slots across 4 replicas (err=%v)", n, err)
	}
}

// BenchmarkS9_TickSchedulesIdle is the cost of one cron tick with 20 schedules and none due: what every replica pays
// per tick (once a minute since S9, four times a minute before).
func BenchmarkS9_TickSchedulesIdle(b *testing.B) {
	pool := testPool(b)
	ctx := context.Background()
	jmod := jobs.New()
	var hs []module.JobHandler
	for i := range 20 {
		hs = append(hs, module.JobHandler{Name: "demo.sched_" + string(rune('a'+i)), Schedule: "0 3 * * *", Handle: func(context.Context, module.Job) error { return nil }})
	}
	app := webkit.New(&config.Config{}).UseCore(jmod).Use(demoMod{jobs: hs}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
	})
	if err := app.Build(ctx); err != nil {
		b.Fatal(err)
	}
	svc := jmod.Service()
	b.ResetTimer()
	for b.Loop() {
		if n, err := svc.TickSchedules(ctx); err != nil || n != 0 {
			b.Fatalf("tick: n=%d err=%v", n, err)
		}
	}
}

// failOnceTx fails the first transaction, then runs the others on next.
type failOnceTx struct {
	next   module.TxRunner
	failed atomic.Bool
}

func (f *failOnceTx) WithTx(ctx context.Context, fn func(pgx.Tx) error) error {
	if f.failed.CompareAndSwap(false, true) {
		return errors.New("database unavailable")
	}
	return f.next.WithTx(ctx, fn)
}

// A failed tick is retried within scheduleRetryAfter (5 s), not at the next minute, and the loop returns when its
// context ends.
func TestS9_ScheduleLoopRetriesFailedTickSoonAndStops(t *testing.T) {
	pool := testPool(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := newFakeClock(time.Date(2026, 12, 24, 10, 0, 7, 0, time.UTC))
	jmod := jobs.New()
	dmod := demoMod{jobs: []module.JobHandler{{Name: "demo.every_minute", Schedule: "* * * * *", Handle: func(context.Context, module.Job) error { return nil }}}}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Clock = clock
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jmod.Service()
	svc.Tx = &failOnceTx{next: svc.Tx}
	svc.Log = slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	var waits []time.Duration
	after := func(d time.Duration) <-chan time.Time {
		waits = append(waits, d)
		if len(waits) == 2 {
			cancel() // the loop must return without another tick
			return make(chan time.Time)
		}
		clock.Add(d)
		ch := make(chan time.Time, 1)
		ch <- clock.Now()
		return ch
	}
	done := make(chan struct{})
	go func() { defer close(done); jobs.RunSchedulesWith(ctx, svc, after) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("schedule loop did not return after its context ended")
	}
	if len(waits) != 2 || waits[0] > 5*time.Second {
		t.Fatalf("waits = %v; want a retry within 5s after the failed tick, then a stop", waits)
	}
	if waits[1] != 48*time.Second+250*time.Millisecond {
		t.Fatalf("wait after the successful retry (10:00:12) = %s; want 48.25s, to the next minute boundary", waits[1])
	}
}

func TestS9_RedisDispatchConfigWarnings(t *testing.T) {
	for _, c := range []struct {
		redispatch, claim time.Duration
		want              string
	}{
		{0, 5 * time.Second, "jobs.redis_redispatch_after must be positive"},
		{time.Minute, -time.Second, "jobs.redis_dispatch_claim_timeout must be positive"},
		{time.Minute, 2 * time.Minute, "capped"},
		{time.Minute, 5 * time.Second, ""},
	} {
		var logs bytes.Buffer
		svc := &jobs.Service{Log: slog.New(slog.NewTextHandler(&logs, nil)), RedisRedispatchAfter: c.redispatch, RedisClaimTimeout: c.claim}
		jobs.WarnRedisDispatchConfig(svc)
		if c.want == "" && logs.Len() != 0 || c.want != "" && !strings.Contains(logs.String(), c.want) {
			t.Errorf("redispatch=%s claim=%s: log %q, want %q", c.redispatch, c.claim, logs.String(), c.want)
		}
	}
}
