package jobs_test

// PRF-11: baseline of the job workers and the event dispatcher, to compare before and after COR-10 (handler timeout)
// and COR-11 (several dispatchers). Everything goes through public API (Publish, Enqueue, Module.Run), so the same
// command still measures the loops after jobs.go changes. Numbers are advisory: no ns/op threshold (docs/PERF.md).
//
//	WEBKIT_TEST_DB=postgres://.../webkit_perf_x go test -run '^$' -bench PRF11 -benchtime=1000x -count=5 ./go/internal/core/jobs
//
// It truncates the core job and event tables of that database.

import (
	"context"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

const perfMaxConns = 10 // the production default of db.max_conns

// perfTracer counts statements (without transaction control), times the successful claims and signals when the
// bookkeeping of want jobs or deliveries has been written.
type perfTracer struct {
	mu     sync.Mutex
	sql    int
	claims []time.Duration
	booked int
	want   int
	done   chan struct{}
}

type perfSpan struct {
	sql   string
	start time.Time
}

type perfSpanKey struct{}

func (p *perfTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, perfSpanKey{}, perfSpan{d.SQL, time.Now()})
}

func (p *perfTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	s, ok := ctx.Value(perfSpanKey{}).(perfSpan)
	if !ok {
		return
	}
	switch strings.ToUpper(strings.TrimSpace(s.sql)) {
	case "BEGIN", "COMMIT", "ROLLBACK":
		return
	}
	is := func(name string) bool { return strings.Contains(s.sql, "-- name: "+name+" ") }
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sql++
	switch {
	case (is("ClaimDueJob") || is("ClaimDueJobByID") || is("ClaimDueDelivery")) && d.Err == nil && d.CommandTag.RowsAffected() > 0:
		p.claims = append(p.claims, time.Since(s.start))
	case is("MarkJobSucceeded") || is("MarkDeliveryDelivered") || is("MarkDeliveriesDelivered"):
		p.book(int(d.CommandTag.RowsAffected()))
	}
}

func (p *perfTracer) book(n int) {
	before := p.booked
	p.booked += n
	if p.done != nil && before < p.want && p.booked >= p.want {
		close(p.done)
	}
}

// expect resets the counters and returns a channel closed when want more outcomes are booked.
func (p *perfTracer) expect(want int) <-chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sql, p.claims, p.booked, p.want, p.done = 0, nil, 0, want, make(chan struct{})
	return p.done
}

type perfEnv struct {
	jmod *jobs.Module
	svc  *jobs.Service
	tr   *perfTracer
}

func perfSetup(b *testing.B, mod demoMod) *perfEnv {
	b.Helper()
	url := testdb.URL(b)
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		b.Fatal(err)
	}
	if !strings.HasPrefix(cfg.Database, "webkit_perf_") {
		if err := testdb.DropAllowed(cfg.Database, os.Getenv); err != nil {
			b.Fatal(err)
		}
	}
	b.Setenv("WEBKIT_TEST_DB", url) // testPool connects to the benchmark database, not the configured one
	testPool(b)                     // migrates and truncates
	tr := &perfTracer{}
	ctx := context.Background()
	pool, err := db.ConnectWithOptions(ctx, url, db.Options{MaxConns: perfMaxConns, Tracer: tr})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(pool.Close)
	jmod := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jmod).Use(mod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
	})
	if err := app.Build(ctx); err != nil {
		b.Fatal(err)
	}
	svc := jmod.Service()
	svc.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	// no cron job may run in the middle of a measurement
	if _, err := pool.Exec(ctx, `DELETE FROM core.job_schedules`); err != nil {
		b.Fatal(err)
	}
	return &perfEnv{jmod: jmod, svc: svc, tr: tr}
}

// seed writes through fn in one transaction and refreshes the planner statistics.
func (e *perfEnv) seed(b *testing.B, fn func(context.Context, pgx.Tx) error) {
	b.Helper()
	ctx := context.Background()
	if err := db.WithTx(ctx, e.svc.DB, func(tx pgx.Tx) error { return fn(ctx, tx) }); err != nil {
		b.Fatal(err)
	}
	if _, err := e.svc.DB.Exec(ctx, `ANALYZE core.jobs, core.outbox_events, core.event_deliveries`); err != nil {
		b.Fatal(err)
	}
}

// run starts the production loops (workers, dispatcher, LISTEN) and returns the function that stops them.
func (e *perfEnv) run(b *testing.B) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if err := e.jmod.Run(ctx); err != nil {
			b.Error(err)
		}
	}()
	return func() { cancel(); <-finished }
}

func await(b *testing.B, done <-chan struct{}) {
	b.Helper()
	select {
	case <-done:
	case <-time.After(3 * time.Minute):
		b.Fatal("the backlog did not drain within 3 minutes")
	}
}

func percentileMS(d []time.Duration, p float64) float64 {
	if len(d) == 0 {
		return 0
	}
	s := slices.Clone(d)
	slices.Sort(s)
	return float64(s[int(p*float64(len(s)-1))]) / float64(time.Millisecond)
}

// drain times Run over an already seeded backlog of b.N items.
func (e *perfEnv) drain(b *testing.B, unit string) {
	b.Helper()
	done := e.tr.expect(b.N)
	b.ResetTimer()
	stop := e.run(b)
	defer stop()
	await(b, done)
	b.StopTimer()
	e.tr.mu.Lock()
	defer e.tr.mu.Unlock()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), unit+"/s")
	b.ReportMetric(float64(e.tr.sql)/float64(b.N), "sql/op")
	b.ReportMetric(percentileMS(e.tr.claims, 0.50), "claim-p50-ms")
	b.ReportMetric(percentileMS(e.tr.claims, 0.95), "claim-p95-ms")
}

func sleeper(d time.Duration) func(context.Context) error {
	return func(ctx context.Context) error {
		if d == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	}
}

func BenchmarkPRF11_Jobs(b *testing.B) {
	for _, c := range []struct {
		name    string
		workers int
		handler time.Duration
	}{
		{"workers=1/handler=0", 1, 0},
		{"workers=4/handler=0", 4, 0},
		{"workers=8/handler=0", 8, 0},
		{"workers=4/handler=10ms", 4, 10 * time.Millisecond},
	} {
		b.Run(c.name, func(b *testing.B) {
			work := sleeper(c.handler)
			e := perfSetup(b, demoMod{jobs: []module.JobHandler{{Name: "demo.perf", Handle: func(ctx context.Context, _ module.Job) error { return work(ctx) }}}})
			e.svc.Concurrency = c.workers
			e.seed(b, func(ctx context.Context, tx pgx.Tx) error {
				for range b.N {
					if err := e.svc.Enqueue(ctx, tx, module.EnqueueRequest{Name: "demo.perf"}); err != nil {
						return err
					}
				}
				return nil
			})
			e.drain(b, "jobs")
		})
	}
}

func BenchmarkPRF11_Events(b *testing.B) {
	for _, c := range []struct {
		name    string
		batch   int
		handler time.Duration
	}{
		{"handler=0", 0, 0},
		{"handler=10ms", 0, 10 * time.Millisecond},
		{"batch=100/handler=10ms", 100, 10 * time.Millisecond},
	} {
		b.Run(c.name, func(b *testing.B) {
			work := sleeper(c.handler)
			e := perfSetup(b, demoMod{subs: []module.Subscription{{Name: "demo.perf", Event: "demo.thing",
				Handle: func(ctx context.Context, _ module.Event) error { return work(ctx) }}}})
			if c.batch > 0 {
				e.svc.SetBatchHandler("demo.perf", c.batch, 0, func(ctx context.Context, _ []module.Event) error { return work(ctx) })
			}
			e.seed(b, func(ctx context.Context, tx pgx.Tx) error {
				for range b.N {
					if err := e.svc.Publish(ctx, tx, "demo.thing", nil); err != nil {
						return err
					}
				}
				return nil
			})
			e.drain(b, "events")
		})
	}
}

// BenchmarkPRF11_EventsBehindStalled: one delivery of another subscription whose handler takes 1 s is due first.
// first-fast-ms is how long the first healthy delivery waits for it: about 1000 with one dispatcher, the idle latency
// with two (COR-11); COR-10's handler timeout bounds it too (the handler returns when its context ends).
func BenchmarkPRF11_EventsBehindStalled(b *testing.B) {
	b.Run("dispatchers=1", func(b *testing.B) { benchBehindStalled(b, 1, false) })
	b.Run("dispatchers=2/unordered", func(b *testing.B) { benchBehindStalled(b, 2, true) })
}

func benchBehindStalled(b *testing.B, dispatchers int, unordered bool) {
	var (
		first sync.Once
		at    time.Time
	)
	stall := sleeper(time.Second)
	e := perfSetup(b, demoMod{subs: []module.Subscription{
		{Name: "demo.stalled", Event: "demo.stall", Handle: func(ctx context.Context, _ module.Event) error { return stall(ctx) }},
		{Name: "demo.fast", Event: "demo.thing", Unordered: unordered, Handle: func(context.Context, module.Event) error {
			first.Do(func() { at = time.Now() })
			return nil
		}},
	}})
	e.seed(b, func(ctx context.Context, tx pgx.Tx) error {
		if err := e.svc.Publish(ctx, tx, "demo.stall", nil); err != nil {
			return err
		}
		for range b.N {
			if err := e.svc.Publish(ctx, tx, "demo.thing", nil); err != nil {
				return err
			}
		}
		return nil
	})
	e.svc.EventConcurrency = dispatchers
	done := e.tr.expect(b.N + 1)
	b.ResetTimer()
	start := time.Now()
	stop := e.run(b)
	defer stop()
	await(b, done)
	b.StopTimer()
	stop() // at is written by the dispatcher: read it after the loops ended
	b.ReportMetric(float64(at.Sub(start))/float64(time.Millisecond), "first-fast-ms")
}

// BenchmarkPRF11_IdleLatency: idle loops, one item at a time; commit of the producer to the start of the handler
// (NOTIFY wake-up plus claim).
func BenchmarkPRF11_IdleLatency(b *testing.B) {
	for _, kind := range []string{"jobs", "events"} {
		b.Run(kind, func(b *testing.B) {
			started := make(chan time.Time, 1)
			handled := func() error { started <- time.Now(); return nil }
			e := perfSetup(b, demoMod{
				jobs: []module.JobHandler{{Name: "demo.perf", Handle: func(context.Context, module.Job) error { return handled() }}},
				subs: []module.Subscription{{Name: "demo.perf", Event: "demo.thing", Handle: func(context.Context, module.Event) error { return handled() }}},
			})
			stop := e.run(b)
			defer stop()
			for deadline := time.Now().Add(10 * time.Second); !e.svc.ListenerConnected(); time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					b.Fatal("LISTEN did not connect")
				}
			}
			ctx := context.Background()
			lat := make([]time.Duration, 0, b.N)
			b.ResetTimer()
			for range b.N {
				done := e.tr.expect(1)
				err := db.WithTx(ctx, e.svc.DB, func(tx pgx.Tx) error {
					if kind == "jobs" {
						return e.svc.Enqueue(ctx, tx, module.EnqueueRequest{Name: "demo.perf"})
					}
					return e.svc.Publish(ctx, tx, "demo.thing", nil)
				})
				committed := time.Now()
				if err != nil {
					b.Fatal(err)
				}
				select {
				case at := <-started:
					lat = append(lat, at.Sub(committed))
				case <-time.After(time.Minute):
					b.Fatal("not handled within 1 minute")
				}
				await(b, done)
			}
			b.StopTimer()
			b.ReportMetric(percentileMS(lat, 0.50), "latency-p50-ms")
			b.ReportMetric(percentileMS(lat, 0.95), "latency-p95-ms")
		})
	}
}
