package jobs_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
	"github.com/hieunyit/webkit/go/module"
)

type workState struct {
	status    string
	attempt   int32
	dueIn     time.Duration // due time minus now (database clock)
	bouncing  bool          // unregistered_since is set
	lastError string
	onStream  bool // jobs only: redis_published_at is set
}

func jobWork(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) workState {
	t.Helper()
	var w workState
	var secs float64
	if err := pool.QueryRow(context.Background(), `SELECT status, attempt, EXTRACT(EPOCH FROM run_at - now())::float8,
		unregistered_since IS NOT NULL, COALESCE(last_error->>'code', ''), redis_published_at IS NOT NULL FROM core.jobs WHERE id = $1`, id).
		Scan(&w.status, &w.attempt, &secs, &w.bouncing, &w.lastError, &w.onStream); err != nil {
		t.Fatal(err)
	}
	w.dueIn = time.Duration(secs * float64(time.Second))
	return w
}

func deliveryWork(t *testing.T, pool *pgxpool.Pool, sub string) workState {
	t.Helper()
	var w workState
	var secs float64
	if err := pool.QueryRow(context.Background(), `SELECT status, attempt, EXTRACT(EPOCH FROM next_attempt_at - now())::float8,
		unregistered_since IS NOT NULL, last_error FROM core.event_deliveries WHERE subscription = $1`, sub).
		Scan(&w.status, &w.attempt, &secs, &w.bouncing, &w.lastError); err != nil {
		t.Fatal(err)
	}
	w.dueIn = time.Duration(secs * float64(time.Second))
	return w
}

func makeDue(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `UPDATE core.jobs SET run_at = now() - interval '1 second' WHERE status = 'queued'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE core.event_deliveries SET next_attempt_at = now() - interval '1 second' WHERE status = 'pending'`); err != nil {
		t.Fatal(err)
	}
}

// During a rolling update (or on a pod that lacks a plugin) a replica that does not register a job or subscription
// used to claim it, spend an attempt, fail it as unknown and, after a few backoffs, fail it for good, although a newer
// replica could run it. It now puts the work back without using an attempt, due again after a short delay, and the
// replica that registers it runs it with attempt 1. The older replica logs what it left; it does not spin on the
// bounced rows, which are no longer due.
func TestWorkerBouncesWorkItCannotRun(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	noop := func(context.Context, module.Job) error { return nil }
	var jobAttempt, subCalls atomic.Int32
	newer := replica(t, pool,
		[]module.JobHandler{{Name: "demo.common", Handle: noop}, {Name: "demo.v2_only", Handle: func(_ context.Context, j module.Job) error {
			jobAttempt.Store(int32(j.Attempt))
			return nil
		}}},
		[]module.Subscription{{Name: "demo.v2_sub", Event: "demo.v2_happened", Handle: func(context.Context, module.Event) error {
			subCalls.Add(1)
			return nil
		}}})
	older := replica(t, pool, []module.JobHandler{{Name: "demo.common", Handle: noop}}, nil)
	older.EventConcurrency, newer.EventConcurrency = 2, 2 // the lane path of the delivery claim
	var logs bytes.Buffer
	older.Log = slog.New(slog.NewTextHandler(&logs, nil))

	id, err := newer.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.v2_only"})
	if err != nil {
		t.Fatal(err)
	}
	if err := newer.Publish(ctx, nil, "demo.v2_happened", map[string]string{"k": "v"}); err != nil {
		t.Fatal(err)
	}

	if worked, err := older.ProcessOnce(ctx); err != nil || !worked {
		t.Fatalf("older replica must bounce the job: worked=%v err=%v", worked, err)
	}
	if worked, err := older.DispatchEventsOnce(ctx); err != nil || !worked {
		t.Fatalf("older replica must bounce the delivery: worked=%v err=%v", worked, err)
	}
	if w := jobWork(t, pool, id); w.status != jobs.StatusQueued || w.attempt != 0 || !w.bouncing || w.lastError != "" ||
		w.dueIn < 25*time.Second || w.dueIn > 40*time.Second {
		t.Fatalf("bounced job: %+v, want queued, attempt 0, due again in about 30s, no error", w)
	}
	if w := deliveryWork(t, pool, "demo.v2_sub"); w.status != "pending" || w.attempt != 0 || !w.bouncing ||
		w.dueIn < 25*time.Second || w.dueIn > 40*time.Second {
		t.Fatalf("bounced delivery: %+v, want pending, attempt 0, due again in about 30s", w)
	}
	// The bounced rows are not due: nothing more to do, and ProcessJob of the entry finds nothing either.
	if worked, err := older.ProcessOnce(ctx); err != nil || worked {
		t.Fatalf("older replica claimed again: worked=%v err=%v", worked, err)
	}
	if worked, err := older.ProcessJob(ctx, id); err != nil || worked {
		t.Fatalf("older replica claimed by id: worked=%v err=%v", worked, err)
	}
	if worked, err := older.DispatchEventsOnce(ctx); err != nil || worked {
		t.Fatalf("older replica claimed a delivery again: worked=%v err=%v", worked, err)
	}
	out := logs.String()
	if !strings.Contains(out, "job=demo.v2_only") || !strings.Contains(out, "subscription=demo.v2_sub") {
		t.Fatalf("the older replica must report the work it leaves for others:\n%s", out)
	}

	makeDue(t, pool) // the bounce delay has passed
	if worked, err := newer.ProcessOnce(ctx); err != nil || !worked {
		t.Fatalf("newer replica must run the job: worked=%v err=%v", worked, err)
	}
	if got := jobAttempt.Load(); got != 1 {
		t.Fatalf("job ran with attempt %d, want 1", got)
	}
	if w := jobWork(t, pool, id); w.status != jobs.StatusSucceeded || w.bouncing {
		t.Fatalf("job after the newer replica: %+v, want succeeded, no longer bouncing", w)
	}
	if worked, err := newer.DispatchEventsOnce(ctx); err != nil || !worked {
		t.Fatalf("newer replica must deliver the event: worked=%v err=%v", worked, err)
	}
	if w := deliveryWork(t, pool, "demo.v2_sub"); w.status != "delivered" || w.attempt != 1 || w.bouncing || subCalls.Load() != 1 {
		t.Fatalf("delivery: %+v calls=%d, want delivered on attempt 1", w, subCalls.Load())
	}
}

// Work that no replica runs (a kind removed by a later release, the subscription row of an uninstalled plugin in
// core.event_subscriptions, a name nobody registers) is failed once it has bounced for jobs.unregistered_fail_after,
// so it does not stay queued forever nor keep its outbox event from being deleted. Work bouncing for less is put back.
func TestBouncedWorkFailsAfterTheLimit(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	svc := replica(t, pool, nil, nil)
	svc.UnregisteredFailAfter = time.Hour
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))

	insertJob := func(bouncing time.Duration) uuid.UUID {
		t.Helper()
		id := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO core.jobs (id, name, module, payload, status, run_at, created_at, updated_at, unregistered_since)
			VALUES ($1, 'gone.kind', 'gone', '{}', 'queued', now() - interval '1 second', now(), now(), now() - $2::interval)`, id, bouncing.String()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stale := insertJob(2 * time.Hour)
	if worked, err := svc.ProcessOnce(ctx); err != nil || !worked {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	if w := jobWork(t, pool, stale); w.status != jobs.StatusFailed || w.lastError != "unregistered_job" || w.attempt != 0 {
		t.Fatalf("job bouncing for 2h: %+v, want failed with unregistered_job", w)
	}
	j, err := svc.Get(ctx, stale)
	if err != nil || len(j.Error) == 0 {
		t.Fatalf("the failed job must report its error: %v %+v", err, j)
	}
	young := insertJob(10 * time.Minute)
	if _, err := svc.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if w := jobWork(t, pool, young); w.status != jobs.StatusQueued || w.dueIn <= 0 {
		t.Fatalf("job bouncing for 10m: %+v, want queued again", w)
	}

	// What core_api.publish_event writes for an event of an uninstalled plugin's subscription.
	if _, err := pool.Exec(ctx, `INSERT INTO core.event_subscriptions (event_type, subscription) VALUES ('gone.happened', 'gone.on_happened')
		ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM core.event_subscriptions WHERE subscription = 'gone.on_happened'`)
	})
	ev := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.outbox_events (id, type, source, occurred_at, data, created_at)
		VALUES ($1, 'gone.happened', '', now(), '{}', now())`, ev); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.event_deliveries (event_id, subscription, status, next_attempt_at)
		SELECT $1, subscription, 'pending', now() FROM core.event_subscriptions WHERE event_type = 'gone.happened'`, ev); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.DispatchEventsOnce(ctx); err != nil || !worked {
		t.Fatalf("first bounce: worked=%v err=%v", worked, err)
	}
	if w := deliveryWork(t, pool, "gone.on_happened"); w.status != "pending" || !w.bouncing {
		t.Fatalf("delivery after its first bounce: %+v, want pending", w)
	}
	if _, err := pool.Exec(ctx, `UPDATE core.event_deliveries SET unregistered_since = now() - interval '2 hours', next_attempt_at = now()
		WHERE subscription = 'gone.on_happened'`); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.DispatchEventsOnce(ctx); err != nil || !worked {
		t.Fatalf("last bounce: worked=%v err=%v", worked, err)
	}
	if w := deliveryWork(t, pool, "gone.on_happened"); w.status != "failed" || w.lastError != "unregistered_subscription" || w.attempt != 0 {
		t.Fatalf("delivery bouncing for 2h: %+v, want failed with unregistered_subscription", w)
	}
	if !strings.Contains(logs.String(), "job=gone.kind") || !strings.Contains(logs.String(), "subscription=gone.on_happened") {
		t.Fatalf("missing warnings:\n%s", logs.String())
	}
}

// The limit counts how long work has been bouncing without a break, not how old it is: a replica that registers the
// work starting it clears the record, so work another replica keeps running is never failed by the one that lacks it.
func TestWorkAnotherReplicaRunsIsNotFailed(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var calls atomic.Int32
	newer := replica(t, pool, []module.JobHandler{{Name: "demo.v2_retry", Handle: func(context.Context, module.Job) error {
		calls.Add(1)
		return errors.New("try again") // requeued: the job comes back to the queue, as a recurring job does
	}}}, nil)
	older := replica(t, pool, nil, nil)
	older.UnregisteredFailAfter = time.Hour
	id := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.jobs (id, name, module, payload, status, run_at, created_at, updated_at)
		VALUES ($1, 'demo.v2_retry', 'demo', '{}', 'queued', now() - interval '3 hours', now() - interval '3 hours', now())`, id); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 2; round++ {
		if worked, err := older.ProcessOnce(ctx); err != nil || !worked {
			t.Fatalf("round %d: older bounce: worked=%v err=%v", round, worked, err)
		}
		// The older replica has been bouncing it for longer than the limit, but the newer one starts it in between.
		if _, err := pool.Exec(ctx, `UPDATE core.jobs SET unregistered_since = now() - interval '2 hours' WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
		makeDue(t, pool)
		if worked, err := newer.ProcessOnce(ctx); err != nil || !worked {
			t.Fatalf("round %d: newer run: worked=%v err=%v", round, worked, err)
		}
		if w := jobWork(t, pool, id); w.status != jobs.StatusQueued || w.bouncing {
			t.Fatalf("round %d: after the newer replica started it: %+v, want queued, not bouncing", round, w)
		}
		makeDue(t, pool)
	}
	if worked, err := older.ProcessOnce(ctx); err != nil || !worked {
		t.Fatalf("older bounce: worked=%v err=%v", worked, err)
	}
	if w := jobWork(t, pool, id); w.status != jobs.StatusQueued || w.attempt != 2 {
		t.Fatalf("job the newer replica runs: %+v, want queued with the newer replica's 2 attempts only", w)
	}
}

// A batch subscription is bounced by a replica that does not register it and delivered by one that does.
func TestBatchSubscriptionBouncedToTheReplicaThatRegistersIt(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var batches, events atomic.Int32
	newer := replica(t, pool, nil, []module.Subscription{{Name: "demo.v2_batch", Event: "demo.v2_batched",
		Handle: func(context.Context, module.Event) error { return errors.New("the batch handler must be used") }}})
	newer.SetBatchHandler("demo.v2_batch", 10, 0, func(_ context.Context, evs []module.Event) error {
		batches.Add(1)
		events.Add(int32(len(evs)))
		return nil
	})
	older := replica(t, pool, nil, nil)
	for i := 0; i < 3; i++ {
		if err := newer.Publish(ctx, nil, "demo.v2_batched", map[string]int{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	for {
		worked, err := older.DispatchEventsOnce(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !worked {
			break
		}
	}
	var bounced int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.event_deliveries WHERE subscription='demo.v2_batch' AND status='pending'
		AND attempt=0 AND unregistered_since IS NOT NULL`).Scan(&bounced); err != nil || bounced != 3 {
		t.Fatalf("bounced deliveries: %d %v, want 3", bounced, err)
	}
	makeDue(t, pool)
	if worked, err := newer.DispatchEventsOnce(ctx); err != nil || !worked {
		t.Fatalf("newer replica: worked=%v err=%v", worked, err)
	}
	var delivered int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.event_deliveries WHERE subscription='demo.v2_batch' AND status='delivered'
		AND attempt=1 AND unregistered_since IS NULL`).Scan(&delivered); err != nil {
		t.Fatal(err)
	}
	if batches.Load() != 1 || events.Load() != 3 || delivered != 3 {
		t.Fatalf("batches=%d events=%d delivered=%d, want one batch of 3 on attempt 1", batches.Load(), events.Load(), delivered)
	}
}

// Redis transport: a worker that receives the entry of a job it cannot run bounces the job and acknowledges the
// entry; the entry does not come back, the attempt is not used, and the replica that registers the job publishes and
// runs it once it is due again.
func TestRedisWorkerBouncesJobsItCannotRun(t *testing.T) {
	redisURL := os.Getenv("WEBKIT_TEST_REDIS")
	if redisURL == "" {
		t.Skip("WEBKIT_TEST_REDIS not set")
	}
	pool := testPool(t)
	ctx := context.Background()
	stream, err := rediskit.New(rediskit.Options{URL: redisURL, Prefix: "wktest:jobs:" + uuid.NewString() + ":", KeySecret: []byte("0123456789abcdef"), Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stream.Close() })
	var attempt atomic.Int32
	newer := replica(t, pool, []module.JobHandler{{Name: "demo.v2_redis", Handle: func(_ context.Context, j module.Job) error {
		attempt.Store(int32(j.Attempt))
		return nil
	}}}, nil)
	older := replica(t, pool, nil, nil)
	newer.SetRedis(stream)
	older.SetRedis(stream)
	id, err := newer.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.v2_redis"})
	if err != nil {
		t.Fatal(err)
	}
	if published, err := older.DispatchRedisOnce(ctx); err != nil || !published {
		t.Fatalf("dispatcher: %v %v", published, err)
	}
	if consumed, err := older.ProcessRedisOnce(ctx, "older-0"); err != nil || !consumed {
		t.Fatalf("older worker must consume (acknowledge) the entry: %v %v", consumed, err)
	}
	if w := jobWork(t, pool, id); w.status != jobs.StatusQueued || w.attempt != 0 || !w.bouncing || w.onStream || w.dueIn < 25*time.Second {
		t.Fatalf("after the older worker: %+v, want queued, attempt 0, bounced, not on the stream", w)
	}
	if consumed, err := older.ProcessRedisOnce(ctx, "older-0"); err != nil || consumed {
		t.Fatalf("the entry came back: %v %v", consumed, err)
	}
	if published, err := newer.DispatchRedisOnce(ctx); err != nil || published {
		t.Fatalf("a bounced job is not published before it is due again: %v %v", published, err)
	}
	makeDue(t, pool)
	if published, err := newer.DispatchRedisOnce(ctx); err != nil || !published {
		t.Fatalf("newer dispatcher: %v %v", published, err)
	}
	if consumed, err := newer.ProcessRedisOnce(ctx, "newer-0"); err != nil || !consumed {
		t.Fatalf("newer worker: %v %v", consumed, err)
	}
	if j, err := newer.Get(ctx, id); err != nil || j.Status != jobs.StatusSucceeded || attempt.Load() != 1 {
		t.Fatalf("job: %+v err=%v attempt=%d, want succeeded on attempt 1", j, err, attempt.Load())
	}
}
