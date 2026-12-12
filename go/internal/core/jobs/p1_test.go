package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// TestP_P4b_NotifyWakesWorkersAndListenerReconnects: with the fallback poll set to 1 minute, a job enqueued (and an
// event published) by a committed transaction runs within a second because NOTIFY wakes the loops; a rolled-back
// enqueue does not wake anything; after the LISTEN backend is killed the listener reconnects and wake-ups work again.
func TestP_P4b_NotifyWakesWorkersAndListenerReconnects(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	jobRan := make(chan struct{}, 10)
	evRan := make(chan struct{}, 10)
	jm := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jm).Use(demoMod{
		jobs: []module.JobHandler{{Name: "demo.wake", Handle: func(context.Context, module.Job) error { jobRan <- struct{}{}; return nil }}},
		subs: []module.Subscription{{Name: "demo.on_wake", Event: "demo.woke", Handle: func(context.Context, module.Event) error { evRan <- struct{}{}; return nil }}},
	}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{allow: map[string]bool{"system:manage": true}}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jm.Service()
	svc.PollInterval = 50 * time.Millisecond
	svc.IdleMax = time.Minute
	svc.ListenFallback = time.Minute
	svc.Concurrency = 2
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = jm.Run(rctx) }()
	t.Cleanup(func() { cancel(); <-done })

	waitUp := func(connects int64) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for !svc.ListenerConnected() || svc.ListenerConnects() < connects {
			if time.Now().After(deadline) {
				t.Fatalf("listener not connected (connects=%d)", svc.ListenerConnects())
			}
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(500 * time.Millisecond) // let every loop go idle (they now sleep up to 1 minute)
	}
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()})
	expectWake := func(label string, ran chan struct{}, do func() error) {
		t.Helper()
		start := time.Now()
		if err := do(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ran:
			t.Logf("%s: handled %v after commit", label, time.Since(start).Round(time.Millisecond))
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: not handled within 3s (fallback poll is 1m): NOTIFY did not wake the loop", label)
		}
	}
	enqueue := func() error { _, err := svc.EnqueueID(actx, nil, module.EnqueueRequest{Name: "demo.wake"}); return err }
	publish := func() error { return svc.Publish(ctx, nil, "demo.woke", map[string]any{"x": 1}) }

	waitUp(1)
	expectWake("job", jobRan, enqueue)
	expectWake("event", evRan, publish)

	// rollback: no NOTIFY, and the job row does not exist
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnqueueID(actx, tx, module.EnqueueRequest{Name: "demo.wake"}); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)
	select {
	case <-jobRan:
		t.Fatal("a rolled-back job ran")
	case <-time.After(300 * time.Millisecond):
	}

	// kill the LISTEN backend: the listener reconnects and wake-ups keep working
	var killed int
	if err := pool.QueryRow(ctx, `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity WHERE application_name='webkit-listener' AND datname=current_database()`).Scan(&killed); err != nil || killed == 0 {
		t.Fatalf("terminate listener: %d %v", killed, err)
	}
	waitUp(2)
	expectWake("job after reconnect", jobRan, enqueue)
	expectWake("event after reconnect", evRan, publish)
}
