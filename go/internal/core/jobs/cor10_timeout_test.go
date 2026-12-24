package jobs_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

func timeoutApp(t *testing.T, pool *pgxpool.Pool, m demoMod) *jobs.Service {
	t.Helper()
	svc, _ := buildJobs(t, pool, m)
	return svc
}

func buildJobs(t *testing.T, pool *pgxpool.Pool, m demoMod) (*jobs.Service, *jobs.Module) {
	t.Helper()
	jm := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jm).Use(m).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return jm.Service(), jm
}

// hang blocks until the context is cancelled; after 3s it gives up and succeeds, so a missing timeout shows up as a
// succeeded run instead of a stuck test.
func hang(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(3 * time.Second):
		return nil
	}
}

func timeoutDelivery(t *testing.T, pool *pgxpool.Pool, sub string) (status, lastError string) {
	t.Helper()
	err := pool.QueryRow(context.Background(),
		`SELECT status, COALESCE(last_error, '') FROM core.event_deliveries WHERE subscription = $1`, sub).Scan(&status, &lastError)
	if err != nil {
		t.Fatal(err)
	}
	return status, lastError
}

// TestN08_GlobalHandlerTimeout: jobs.handler_timeout cancels a hanging job, subscriber and batch subscriber; each one
// is recorded as handler_timeout and retried like any other failure.
func TestN08_GlobalHandlerTimeout(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	t.Setenv("WEBKIT_JOBS_HANDLER_TIMEOUT", "100ms")
	svc := timeoutApp(t, pool, demoMod{
		jobs: []module.JobHandler{{Name: "demo.hang", Handle: func(ctx context.Context, _ module.Job) error { return hang(ctx) }}},
		subs: []module.Subscription{
			{Name: "demo.on_hang", Event: "demo.one", Handle: func(ctx context.Context, _ module.Event) error { return hang(ctx) }},
			{Name: "demo.on_hang_batch", Event: "demo.many", Handle: func(context.Context, module.Event) error { return nil }},
		},
	})
	svc.SetBatchHandler("demo.on_hang_batch", 10, 0, func(ctx context.Context, _ []module.Event) error { return hang(ctx) })

	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.hang"})
	if err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.ProcessOnce(ctx); !worked || err != nil {
		t.Fatalf("process: worked=%v err=%v", worked, err)
	}
	rec, err := svc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != jobs.StatusQueued || rec.Attempt != 1 || !strings.Contains(string(rec.Error), "handler_timeout") {
		t.Fatalf("job: status=%s attempt=%d error=%s", rec.Status, rec.Attempt, rec.Error)
	}

	for _, c := range []struct{ event, sub string }{{"demo.one", "demo.on_hang"}, {"demo.many", "demo.on_hang_batch"}} {
		if err := svc.Publish(ctx, nil, c.event, nil); err != nil {
			t.Fatal(err)
		}
		if worked, err := svc.DispatchEventsOnce(ctx); !worked || err != nil {
			t.Fatalf("%s: worked=%v err=%v", c.sub, worked, err)
		}
		if status, lastErr := timeoutDelivery(t, pool, c.sub); status == "delivered" || status == "running" || lastErr != "handler_timeout" {
			t.Fatalf("%s: status=%s last_error=%q", c.sub, status, lastErr)
		}
	}
}

// TestN08_NoHandlerTimeoutByDefault: with no configuration a handler's context has no deadline.
func TestN08_NoHandlerTimeoutByDefault(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var jobDeadline, evDeadline bool
	svc := timeoutApp(t, pool, demoMod{
		jobs: []module.JobHandler{{Name: "demo.plain", Handle: func(ctx context.Context, _ module.Job) error {
			_, jobDeadline = ctx.Deadline()
			return nil
		}}},
		subs: []module.Subscription{{Name: "demo.on_plain", Event: "demo.plain", Handle: func(ctx context.Context, _ module.Event) error {
			_, evDeadline = ctx.Deadline()
			return nil
		}}},
	})
	if _, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.plain"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Publish(ctx, nil, "demo.plain", nil); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.ProcessOnce(ctx); !worked || err != nil {
		t.Fatalf("process: worked=%v err=%v", worked, err)
	}
	if worked, err := svc.DispatchEventsOnce(ctx); !worked || err != nil {
		t.Fatalf("dispatch: worked=%v err=%v", worked, err)
	}
	if jobDeadline || evDeadline {
		t.Fatalf("unexpected deadline: job=%v event=%v", jobDeadline, evDeadline)
	}
}

// TestN08_PerHandlerTimeout: Timeout on a handler works without configuration and overrides it; a negative Timeout
// opts out; a handler that ignores its context and succeeds stays succeeded. Overruns are counted by module and kind.
func TestN08_PerHandlerTimeout(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	t.Setenv("WEBKIT_JOBS_HANDLER_TIMEOUT", "1h")
	sleepThenCheck := func(ctx context.Context) error {
		time.Sleep(100 * time.Millisecond) // longer than the other handlers' timeout: proves this one has none
		return ctx.Err()
	}
	var optOutDeadline bool
	svc := timeoutApp(t, pool, demoMod{
		jobs: []module.JobHandler{
			{Name: "demo.hang", Timeout: 50 * time.Millisecond, Handle: func(ctx context.Context, _ module.Job) error { return hang(ctx) }},
			{Name: "demo.optout", Timeout: -1, Handle: func(ctx context.Context, _ module.Job) error {
				_, optOutDeadline = ctx.Deadline()
				return sleepThenCheck(ctx)
			}},
			{Name: "demo.deaf", Timeout: 10 * time.Millisecond, Handle: func(context.Context, module.Job) error {
				time.Sleep(50 * time.Millisecond)
				return nil
			}},
		},
		subs: []module.Subscription{
			{Name: "demo.on_hang", Event: "demo.one", Timeout: 50 * time.Millisecond, Handle: func(ctx context.Context, _ module.Event) error { return hang(ctx) }},
		},
	})
	jobTimeouts := handlerTimeouts(t, "job")
	evTimeouts := handlerTimeouts(t, "event")

	for name, want := range map[string]string{"demo.hang": jobs.StatusQueued, "demo.optout": jobs.StatusSucceeded, "demo.deaf": jobs.StatusSucceeded} {
		id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		if worked, err := svc.ProcessJob(ctx, id); !worked || err != nil {
			t.Fatalf("%s: worked=%v err=%v", name, worked, err)
		}
		rec, err := svc.Get(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if rec.Status != want {
			t.Fatalf("%s: status=%s error=%s, want %s", name, rec.Status, rec.Error, want)
		}
	}
	if optOutDeadline {
		t.Fatal("a negative Timeout still set a deadline")
	}
	if err := svc.Publish(ctx, nil, "demo.one", nil); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.DispatchEventsOnce(ctx); !worked || err != nil {
		t.Fatalf("dispatch: worked=%v err=%v", worked, err)
	}
	if status, lastErr := timeoutDelivery(t, pool, "demo.on_hang"); status == "delivered" || lastErr != "handler_timeout" {
		t.Fatalf("delivery: status=%s last_error=%q", status, lastErr)
	}
	if got := handlerTimeouts(t, "job") - jobTimeouts; got != 2 { // demo.hang, demo.deaf
		t.Fatalf("job timeouts counted: %v, want 2", got)
	}
	if got := handlerTimeouts(t, "event") - evTimeouts; got != 1 {
		t.Fatalf("event timeouts counted: %v, want 1", got)
	}
}

func handlerTimeouts(t *testing.T, kind string) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.HandlerTimeouts.WithLabelValues("demo", kind).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}
