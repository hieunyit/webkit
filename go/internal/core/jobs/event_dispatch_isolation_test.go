package jobs_test

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// runDispatch builds the app with events.concurrency = n (0 = not configured) and starts the production loops; the
// returned stop cancels them and waits.
func runDispatch(t *testing.T, pool *pgxpool.Pool, n string, subs ...module.Subscription) (*jobs.Service, func()) {
	t.Helper()
	if n != "" {
		t.Setenv("WEBKIT_EVENTS_CONCURRENCY", n)
	}
	svc, run := buildJobs(t, pool, demoMod{subs: subs})
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		if err := run.Run(ctx); err != nil {
			t.Error(err)
		}
	}()
	stop := sync.OnceFunc(func() { cancel(); <-finished })
	t.Cleanup(stop)
	return svc, stop
}

func publish(t *testing.T, svc *jobs.Service, types ...string) {
	t.Helper()
	ctx := context.Background()
	for i, typ := range types { // one transaction each: distinct, increasing next_attempt_at
		if err := db.WithTx(ctx, svc.DB, func(tx pgx.Tx) error { return svc.Publish(ctx, tx, typ, i) }); err != nil {
			t.Fatal(err)
		}
	}
}

func repeat(typ string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = typ
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
	}
}

// flight counts running handlers and records their order.
type flight struct {
	mu       sync.Mutex
	now, max int
	order    []string
}

func (f *flight) handle(hold time.Duration) func(context.Context, module.Event) error {
	return func(_ context.Context, e module.Event) error {
		f.mu.Lock()
		f.now++
		f.max = max(f.max, f.now)
		f.order = append(f.order, e.Type+":"+string(e.Data))
		f.mu.Unlock()
		time.Sleep(hold) // the handler's work: the window in which an overlap would show
		f.mu.Lock()
		f.now--
		f.mu.Unlock()
		return nil
	}
}

func (f *flight) snapshot() (maxNow int, order []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.max, append([]string(nil), f.order...)
}

// hungSub blocks every delivery until release (or shutdown).
func hungSub(name, event string, unordered bool, started *atomic.Int32, release <-chan struct{}) module.Subscription {
	return module.Subscription{Name: name, Event: event, Unordered: unordered, Handle: func(ctx context.Context, _ module.Event) error {
		started.Add(1)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}
}

// TestCOR11_HungSubscriberDoesNotBlockOthers: with two dispatchers a hung subscriber, ordered or not and with a
// backlog of its own, leaves one dispatcher for the other subscriptions.
func TestCOR11_HungSubscriberDoesNotBlockOthers(t *testing.T) {
	for name, c := range map[string]struct{ hungUnordered, fastUnordered bool }{
		"hung ordered":   {false, true},
		"hung unordered": {true, false},
		"both unordered": {true, true},
	} {
		t.Run(name, func(t *testing.T) {
			pool := testPool(t)
			release := make(chan struct{})
			var started, fast atomic.Int32
			svc, stop := runDispatch(t, pool, "2",
				hungSub("demo.hung", "demo.hang", c.hungUnordered, &started, release),
				module.Subscription{Name: "demo.fast", Event: "demo.thing", Unordered: c.fastUnordered,
					Handle: func(context.Context, module.Event) error { fast.Add(1); return nil }})
			publish(t, svc, repeat("demo.hang", 3)...)
			waitFor(t, "the hung handler", func() bool { return started.Load() > 0 })
			publish(t, svc, repeat("demo.thing", 5)...)
			waitFor(t, "the other subscription", func() bool { return fast.Load() == 5 })
			if n := started.Load(); n != 1 {
				t.Errorf("hung subscription holds %d dispatchers, want 1", n)
			}
			close(release)
			stop()
		})
	}
}

// TestCOR11_OrderedSubscriptionsStaySerial: without Unordered, more dispatchers change nothing: one delivery at a
// time, in the order of publishing.
func TestCOR11_OrderedSubscriptionsStaySerial(t *testing.T) {
	for _, n := range []string{"", "4"} {
		t.Run("concurrency="+n, func(t *testing.T) {
			pool := testPool(t)
			f := &flight{}
			svc := timeoutApp(t, pool, demoMod{subs: []module.Subscription{
				{Name: "demo.a", Event: "demo.a", Handle: f.handle(20 * time.Millisecond)},
				{Name: "demo.b", Event: "demo.b", Handle: f.handle(20 * time.Millisecond)},
			}})
			var types []string
			for range 6 {
				types = append(types, "demo.a", "demo.b")
			}
			publish(t, svc, types...) // the whole backlog exists before the dispatchers start
			_, stop := runDispatch(t, pool, n, module.Subscription{Name: "demo.a", Event: "demo.a", Handle: f.handle(20 * time.Millisecond)},
				module.Subscription{Name: "demo.b", Event: "demo.b", Handle: f.handle(20 * time.Millisecond)})
			waitFor(t, "the backlog", func() bool { _, o := f.snapshot(); return len(o) == len(types) })
			stop()
			maxNow, order := f.snapshot()
			if maxNow != 1 {
				t.Errorf("%d ordered handlers ran at once", maxNow)
			}
			for i, got := range order {
				if want := types[i] + ":" + strconv.Itoa(i); got != want {
					t.Fatalf("delivery %d = %s, want %s (order %v)", i, got, want, order)
				}
			}
		})
	}
}

// TestCOR11_UnorderedRunsInParallel: an Unordered subscription uses every dispatcher but one.
func TestCOR11_UnorderedRunsInParallel(t *testing.T) {
	pool := testPool(t)
	release := make(chan struct{})
	var started atomic.Int32
	svc, stop := runDispatch(t, pool, "4", hungSub("demo.par", "demo.par", true, &started, release))
	publish(t, svc, repeat("demo.par", 6)...)
	waitFor(t, "three deliveries at once", func() bool { return started.Load() >= 3 })
	time.Sleep(700 * time.Millisecond) // more than the idle poll: a fourth claim would have happened
	if n := started.Load(); n != 3 {
		t.Errorf("%d deliveries at once, want 3", n)
	}
	close(release)
	waitFor(t, "the backlog", func() bool { return started.Load() == 6 })
	stop()
}

// TestCOR11_ReclaimRunsWhileHandlerHangs: the delivery lease reclaim does not wait for the dispatcher.
func TestCOR11_ReclaimRunsWhileHandlerHangs(t *testing.T) {
	jobs.SetReclaimEvery(t, 50*time.Millisecond)
	pool := testPool(t)
	ctx := context.Background()
	release := make(chan struct{})
	var started atomic.Int32
	svc, stop := runDispatch(t, pool, "", hungSub("demo.hung", "demo.hang", false, &started, release),
		module.Subscription{Name: "demo.lost", Event: "demo.lost", Handle: func(context.Context, module.Event) error { return nil }})
	publish(t, svc, "demo.hang")
	waitFor(t, "the hung handler", func() bool { return started.Load() == 1 })
	publish(t, svc, "demo.lost")
	// another process claimed this delivery an hour ago and died
	if _, err := pool.Exec(ctx, `UPDATE core.event_deliveries SET status='running', attempt=max_attempts,
		started_at=now() - interval '1 hour' WHERE subscription='demo.lost'`); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the reclaim", func() bool { st, _, _ := deliveryState(t, svc, "demo.lost"); return st == "failed" })
	close(release)
	stop()
}

// TestCOR11_RunningDeliveryKeepsItsLease: with the default settings a handler that runs past DeliveryLease keeps its
// delivery (its dispatcher renews the lease), and loses it once that dispatcher is gone.
func TestCOR11_RunningDeliveryKeepsItsLease(t *testing.T) {
	for _, batch := range []bool{false, true} {
		t.Run("batch="+strconv.FormatBool(batch), func(t *testing.T) {
			jobs.SetReclaimEvery(t, 100*time.Millisecond)
			other := testPool(t) // another replica
			own, err := db.Connect(context.Background(), testdb.URL(t), 5)
			if err != nil {
				t.Fatal(err)
			}
			closeOwn := sync.OnceFunc(own.Close)
			defer closeOwn()
			release := make(chan struct{})
			var started atomic.Int32
			sub := hungSub("demo.long", "demo.long", false, &started, release)
			svc, jm := buildJobs(t, own, demoMod{subs: []module.Subscription{sub}})
			const lease = 3 * time.Second // renewed every second
			svc.DeliveryLease = lease
			if batch {
				svc.SetBatchHandler("demo.long", 10, 0, func(ctx context.Context, evs []module.Event) error { return sub.Handle(ctx, evs[0]) })
			}
			publish(t, svc, "demo.long", "demo.long")
			observer := timeoutApp(t, other, demoMod{subs: []module.Subscription{sub}})
			observer.DeliveryLease = lease

			ctx, cancel := context.WithCancel(context.Background())
			finished := make(chan struct{})
			go func() {
				defer close(finished)
				_ = jm.Run(ctx)
			}()
			stop := sync.OnceFunc(func() { cancel(); <-finished; closeOwn() })
			defer stop()
			waitFor(t, "the handler", func() bool { return started.Load() == 1 })
			running := 1
			if batch {
				running = 2
			}
			count := func(where string) (n int) {
				if err := other.QueryRow(context.Background(), `SELECT count(*) FROM core.event_deliveries WHERE `+where).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}

			time.Sleep(2 * lease) // the age at which an unrenewed delivery is reclaimed, twice over
			if n, err := observer.ReclaimStuckDeliveries(context.Background()); err != nil || n != 0 {
				t.Fatalf("another replica reclaimed %d running deliveries (err %v)", n, err)
			}
			if n := count(`status='running' AND attempt=1`); n != running {
				t.Fatalf("%d deliveries still on their first run, want %d", n, running)
			}
			close(release) // the outcome must still be recorded after the renewals
			waitFor(t, "both deliveries", func() bool { return count(`status='delivered' AND attempt=1`) == 2 })

			// a dispatcher that is gone (its database connections are closed) stops renewing
			hang := make(chan struct{})
			gone := hungSub("demo.long", "demo.long", false, &started, hang)
			before := started.Load()
			dead, err := db.Connect(context.Background(), testdb.URL(t), 5)
			if err != nil {
				t.Fatal(err)
			}
			defer dead.Close()
			stop()
			deadSvc := timeoutApp(t, dead, demoMod{subs: []module.Subscription{gone}})
			deadSvc.DeliveryLease = lease
			publish(t, deadSvc, "demo.long")
			returned := make(chan struct{})
			go func() {
				defer close(returned)
				_, _ = deadSvc.DispatchEventsOnce(context.Background())
			}()
			defer func() { close(hang); <-returned }()
			waitFor(t, "the second handler", func() bool { return started.Load() == before+1 })
			dead.Close()
			waitFor(t, "the reclaim", func() bool {
				_, err := observer.ReclaimStuckDeliveries(context.Background())
				return err == nil && count(`status='pending' AND last_error='delivery_lease_expired'`) == 1
			})
		})
	}
}
