package jobs_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

func n2Setup(t *testing.T, sub module.Subscription, now *time.Time) *jobs.Service {
	t.Helper()
	pool := testPool(t)
	jmod := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jmod).Use(demoMod{subs: []module.Subscription{sub}}).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Clock = module.ClockFunc(func() time.Time { return *now })
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := jmod.Service()
	svc.BaseBackoff = time.Second
	return svc
}

func deliveryState(t *testing.T, svc *jobs.Service, name string) (status string, attempt int, lastErr string) {
	t.Helper()
	_ = svc.DB.QueryRow(context.Background(), `SELECT status, attempt, last_error FROM core.event_deliveries WHERE subscription=$1`, name).Scan(&status, &attempt, &lastErr)
	return
}

// TestN_extra_B_PanickingSubscriberRetried: a subscriber panic is a failed attempt (pending with backoff), not a
// delivery stuck in 'running'; the next attempt succeeds.
func TestN_extra_B_PanickingSubscriberRetried(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	var calls atomic.Int32
	svc := n2Setup(t, module.Subscription{Name: "demo.panicky", Event: "demo.thing", Handle: func(context.Context, module.Event) error {
		if calls.Add(1) == 1 {
			panic("boom")
		}
		return nil
	}}, &now)
	ctx := context.Background()
	if err := db.WithTx(ctx, svc.DB, func(tx pgx.Tx) error { return svc.Publish(ctx, tx, "demo.thing", map[string]string{"a": "b"}) }); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.DispatchEventsOnce(ctx); !worked || err != nil {
		t.Fatalf("dispatch: %v %v", worked, err)
	}
	if st, att, _ := deliveryState(t, svc, "demo.panicky"); st != "pending" || att != 1 {
		t.Fatalf("after panic: status=%s attempt=%d", st, att)
	}
	now = now.Add(10 * time.Second)
	_, _ = svc.DispatchEventsOnce(ctx)
	if st, att, _ := deliveryState(t, svc, "demo.panicky"); st != "delivered" || att != 2 {
		t.Fatalf("after retry: status=%s attempt=%d", st, att)
	}
}

// TestN_extra_B_StuckRunningDeliveryReclaimed: a delivery left 'running' (dispatcher killed mid-handle) is put back
// to pending after DeliveryLease, and dead-lettered when it already used its last attempt.
func TestN_extra_B_StuckRunningDeliveryReclaimed(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	svc := n2Setup(t, module.Subscription{Name: "demo.slow", Event: "demo.thing", Handle: func(context.Context, module.Event) error { return nil }}, &now)
	svc.DeliveryLease = time.Minute
	ctx := context.Background()
	if err := db.WithTx(ctx, svc.DB, func(tx pgx.Tx) error { return svc.Publish(ctx, tx, "demo.thing", nil) }); err != nil {
		t.Fatal(err)
	}
	// simulate a dispatcher that committed StartDelivery and died
	if _, err := svc.DB.Exec(ctx, `UPDATE core.event_deliveries SET status='running', attempt=1, started_at=$1 WHERE subscription='demo.slow'`, now); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.ReclaimStuckDeliveries(ctx); err != nil || n != 0 {
		t.Fatalf("within lease: n=%d err=%v", n, err)
	}
	now = now.Add(2 * time.Minute)
	if n, err := svc.ReclaimStuckDeliveries(ctx); err != nil || n != 1 {
		t.Fatalf("past lease: n=%d err=%v", n, err)
	}
	if st, _, le := deliveryState(t, svc, "demo.slow"); st != "pending" || le != "delivery_lease_expired" {
		t.Fatalf("reclaimed: status=%s last_error=%s", st, le)
	}
	_, _ = svc.DispatchEventsOnce(ctx)
	if st, att, _ := deliveryState(t, svc, "demo.slow"); st != "delivered" || att != 2 {
		t.Fatalf("redelivered: status=%s attempt=%d", st, att)
	}
	// last attempt used -> failed (dead letter), no longer blocks outbox retention
	_, _ = svc.DB.Exec(ctx, `UPDATE core.event_deliveries SET status='running', attempt=max_attempts, started_at=$1 WHERE subscription='demo.slow'`, now.Add(-time.Hour))
	if _, err := svc.ReclaimStuckDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := deliveryState(t, svc, "demo.slow"); st != "failed" {
		t.Fatalf("exhausted: status=%s", st)
	}
}

// TestU_LateDeliveryOutcomeIsIgnored: a subscriber that outlives DeliveryLease loses the delivery to a later claim; its
// own outcome, good or bad, single or batch, changes nothing.
func TestU_LateDeliveryOutcomeIsIgnored(t *testing.T) {
	for _, batch := range []bool{false, true} {
		for _, late := range []error{nil, errors.New("boom")} {
			t.Run(fmt.Sprintf("batch=%v err=%v", batch, late), func(t *testing.T) {
				now := time.Now().UTC().Truncate(time.Second)
				var svc *jobs.Service
				ctx := context.Background()
				handle := func() error {
					now = now.Add(time.Hour)
					if n, err := svc.ReclaimStuckDeliveries(ctx); n != 1 || err != nil {
						t.Errorf("reclaim: %d %v", n, err)
					}
					// claimed again by another dispatcher, which is still working
					if _, err := svc.DB.Exec(ctx, `UPDATE core.event_deliveries SET status='running', attempt=attempt+1, started_at=$1 WHERE subscription='demo.late'`, now); err != nil {
						t.Error(err)
					}
					return late
				}
				svc = n2Setup(t, module.Subscription{Name: "demo.late", Event: "demo.thing", Handle: func(context.Context, module.Event) error { return handle() }}, &now)
				if batch {
					svc.SetBatchHandler("demo.late", 10, 0, func(context.Context, []module.Event) error { return handle() })
				}
				if err := db.WithTx(ctx, svc.DB, func(tx pgx.Tx) error { return svc.Publish(ctx, tx, "demo.thing", nil) }); err != nil {
					t.Fatal(err)
				}
				if worked, err := svc.DispatchEventsOnce(ctx); !worked || err != nil {
					t.Fatal(worked, err)
				}
				if st, att, _ := deliveryState(t, svc, "demo.late"); st != "running" || att != 2 {
					t.Fatalf("status=%s attempt=%d: the late outcome overwrote the second claim", st, att)
				}
			})
		}
	}
}
