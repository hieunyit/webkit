package jobs_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// Q2 #1: core.rate_limits is cleaned by a scheduled job every 5 minutes (it used to grow without bound: Cleanup had
// no caller). The handler deletes expired windows and keeps live ones.
func TestQ2_RateLimitsCleanupJob(t *testing.T) {
	pool := testPool(t)
	m := jobs.New()
	var cleanup func(context.Context) error
	for _, j := range m.Jobs() {
		if j.Name == "jobs.rate_limits_cleanup" {
			if j.Schedule != "*/5 * * * *" {
				t.Fatalf("schedule %q", j.Schedule)
			}
			h := j.Handle
			cleanup = func(ctx context.Context) error { return h(ctx, module.Job{}) }
		}
	}
	if cleanup == nil {
		t.Fatal("jobs.rate_limits_cleanup not registered")
	}
	m.Service().DB = pool
	ctx := context.Background()
	now := time.Now().UTC()
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM core.rate_limits WHERE scope = 'q2_job'`) }()
	if _, err := pool.Exec(ctx, `INSERT INTO core.rate_limits (scope, key, count, window_start, window_seconds) VALUES
		('q2_job', 'expired', 1, $1::timestamptz - interval '2 hours', 3600), ('q2_job', 'live', 1, $1, 3600)`, now); err != nil {
		t.Fatal(err)
	}
	if err := cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	var keys []string
	rows, _ := pool.Query(ctx, `SELECT key FROM core.rate_limits WHERE scope = 'q2_job'`)
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		keys = append(keys, k)
	}
	if len(keys) != 1 || keys[0] != "live" {
		t.Fatalf("left %v", keys)
	}
}

// Q2 #4: behind a transaction pooler (WEBKIT_TEST_DB = PgBouncer, pool_mode=transaction) LISTEN on the pool's DSN
// never hears a NOTIFY; db.listen_url (Service.ListenURL = WEBKIT_TEST_LISTEN_DB, Postgres directly) restores the
// wake-up. Skipped unless WEBKIT_TEST_LISTEN_DB is set (docs/guides/pgbouncer.md "Kiểm thử").
func TestQ2_ListenURLBypassesPooler(t *testing.T) {
	direct := os.Getenv("WEBKIT_TEST_LISTEN_DB")
	if direct == "" {
		t.Skip("WEBKIT_TEST_LISTEN_DB not set")
	}
	pool := testPool(t)
	ctx := context.Background()
	ran := make(chan struct{}, 4)
	jm := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jm).Use(demoMod{
		jobs: []module.JobHandler{{Name: "demo.q2wake", Handle: func(context.Context, module.Job) error { ran <- struct{}{}; return nil }}},
	}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{allow: map[string]bool{"system:manage": true}}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jm.Service()
	svc.PollInterval, svc.IdleMax, svc.ListenFallback, svc.Concurrency = 50*time.Millisecond, time.Minute, time.Minute, 1
	svc.ListenURL = direct
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = jm.Run(rctx) }()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(10 * time.Second)
	for !svc.ListenerConnected() {
		if time.Now().After(deadline) {
			t.Fatal("listener not connected")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	start := time.Now()
	if _, err := svc.EnqueueID(module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()}), nil, module.EnqueueRequest{Name: "demo.q2wake"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ran:
		t.Logf("job enqueued through the pooler, woken by the direct LISTEN after %v", time.Since(start).Round(time.Millisecond))
	case <-time.After(3 * time.Second):
		t.Fatal("NOTIFY through the pooler did not reach the direct LISTEN connection")
	}
}
