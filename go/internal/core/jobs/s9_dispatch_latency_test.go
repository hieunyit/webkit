package jobs_test

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

func redisJobsService(t *testing.T, clock module.Clock, handle func(context.Context, module.Job) error) *jobs.Service {
	t.Helper()
	redisURL := os.Getenv("WEBKIT_TEST_REDIS")
	if redisURL == "" {
		t.Skip("WEBKIT_TEST_REDIS not set")
	}
	pool := testPool(t)
	stream, err := rediskit.New(rediskit.Options{URL: redisURL, Prefix: "wktest:jobs:" + uuid.NewString() + ":", KeySecret: []byte("0123456789abcdef"), Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	jmod := jobs.New()
	dmod := demoMod{jobs: []module.JobHandler{{Name: "demo.redis_recovery", Handle: handle}}}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Clock = clock
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	svc := jmod.Service()
	svc.SetRedis(stream)
	return svc
}

// A replica killed after it took the Redis publish claim of a due job and before it published it left the job
// unpublished until the claim went stale: the whole redispatch window (1 min), while Redis was healthy and the
// workers idle. The claim of a publish that never completed now goes stale after the short claim timeout; a
// published job keeps the long window, and the job still runs once.
func TestS9_RedisClaimWithoutPublishIsRedispatchedSoon(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	var calls atomic.Int32
	svc := redisJobsService(t, clock, func(context.Context, module.Job) error { calls.Add(1); return nil })
	ctx := context.Background()
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.redis_recovery"})
	if err != nil {
		t.Fatal(err)
	}
	// Replica A claims the publish and dies before PublishJob.
	if claimed, ok, err := jobs.ClaimRedisDispatchOnly(ctx, svc); err != nil || !ok || claimed != id {
		t.Fatalf("claim: id=%s ok=%v err=%v", claimed, ok, err)
	}
	// Replica B's dispatcher polls every 250 ms (fake time).
	start := clock.Now()
	var late time.Duration
	for late == 0 {
		clock.Add(250 * time.Millisecond)
		if clock.Now().Sub(start) > 2*time.Minute {
			t.Fatal("job never redispatched")
		}
		dispatched, err := svc.DispatchRedisOnce(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if dispatched {
			late = clock.Now().Sub(start)
		}
	}
	t.Logf("redispatch after a claim without publish: %s", late)
	if late > 10*time.Second {
		t.Errorf("job redispatched %s after the dead replica's claim; want within the claim timeout", late)
	}
	// Once published, it is not published again within the redispatch window (no stream flood under a backlog).
	clock.Add(30 * time.Second)
	if dispatched, err := svc.DispatchRedisOnce(ctx); err != nil || dispatched {
		t.Fatalf("published job republished within the window: dispatched=%v err=%v", dispatched, err)
	}
	// After the window it is published again (Redis lost the entry): two entries, one run.
	clock.Add(31 * time.Second)
	if dispatched, err := svc.DispatchRedisOnce(ctx); err != nil || !dispatched {
		t.Fatalf("published job not republished after the window: dispatched=%v err=%v", dispatched, err)
	}
	for range 2 {
		if processed, err := svc.ProcessRedisOnce(ctx, "test-consumer"); err != nil || !processed {
			t.Fatalf("consume: processed=%v err=%v", processed, err)
		}
	}
	rec, err := svc.Get(ctx, id)
	if err != nil || rec.Status != jobs.StatusSucceeded || calls.Load() != 1 {
		t.Fatalf("job not run exactly once: record=%+v calls=%d err=%v", rec, calls.Load(), err)
	}
}

// jobs.redis_dispatch_claim_timeout sets how soon an unconfirmed claim is taken over.
func TestS9_RedisClaimTimeoutIsConfigurable(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	svc := redisJobsService(t, clock, func(context.Context, module.Job) error { return nil })
	svc.RedisClaimTimeout = 2 * time.Second
	ctx := context.Background()
	if _, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.redis_recovery"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := jobs.ClaimRedisDispatchOnly(ctx, svc); err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	clock.Add(1999 * time.Millisecond)
	if dispatched, err := svc.DispatchRedisOnce(ctx); err != nil || dispatched {
		t.Fatalf("claim taken over before its timeout: dispatched=%v err=%v", dispatched, err)
	}
	clock.Add(time.Millisecond)
	if dispatched, err := svc.DispatchRedisOnce(ctx); err != nil || !dispatched {
		t.Fatalf("claim not taken over at its timeout: dispatched=%v err=%v", dispatched, err)
	}
}

// A replica that stalls (not dies) between claim and publish and publishes late makes a second message for a job
// another replica already republished: the job still runs once, and the extra message is acknowledged.
func TestS9_LatePublishAfterRedispatchRunsOnce(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	var calls atomic.Int32
	svc := redisJobsService(t, clock, func(context.Context, module.Job) error { calls.Add(1); return nil })
	ctx := context.Background()
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.redis_recovery"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := jobs.ClaimRedisDispatchOnly(ctx, svc); err != nil || !ok {
		t.Fatalf("claim: ok=%v err=%v", ok, err)
	}
	clock.Add(2 * time.Minute)
	if dispatched, err := svc.DispatchRedisOnce(ctx); err != nil || !dispatched {
		t.Fatalf("redispatch: dispatched=%v err=%v", dispatched, err)
	}
	if err := jobs.PublishStale(ctx, svc, id); err != nil { // the stalled replica wakes up and publishes
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := svc.ProcessRedisOnce(ctx, "test-consumer"); err != nil {
			t.Fatal(err)
		}
	}
	if processed, err := svc.ProcessRedisOnce(ctx, "test-consumer"); err != nil || processed {
		t.Fatalf("stream not drained: processed=%v err=%v", processed, err)
	}
	rec, err := svc.Get(ctx, id)
	if err != nil || rec.Status != jobs.StatusSucceeded || calls.Load() != 1 {
		t.Fatalf("job not run exactly once: record=%+v calls=%d err=%v", rec, calls.Load(), err)
	}
}
