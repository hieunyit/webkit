package jobs_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

func extApp(t *testing.T, hs ...module.JobHandler) (*jobs.Module, context.Context, *pgxpool.Pool) {
	pool := testPool(t)
	ctx := context.Background()
	jmod := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jmod).Use(demoMod{jobs: hs}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx = pool, db.Tx{Pool: pool}
		d.Authz = fakeAuthz{allow: map[string]bool{"system:manage": true}}
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	return jmod, ctx, pool
}

// TestEXT_S2_PanicFailsJobNotServer: a panicking handler is recovered and the job fails.
func TestEXT_S2_PanicFailsJobNotServer(t *testing.T) {
	jm, ctx, pool := extApp(t, module.JobHandler{Name: "demo.boom", Handle: func(context.Context, module.Job) error { panic("kaboom") }})
	svc := jm.Service()
	id, err := svc.EnqueueID(module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()}), nil, module.EnqueueRequest{Name: "demo.boom"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `UPDATE core.jobs SET max_attempts=1 WHERE id=$1`, id)
	if worked, err := svc.ProcessOnce(ctx); !worked || err != nil {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM core.jobs WHERE status='failed'`).Scan(&n)
	if n != 1 {
		t.Fatal("panicking job must be marked failed")
	}
}

// TestEXT_S2_HeartbeatAndPool: the lease is extended while a long handler runs, and Concurrency workers run in parallel.
func TestEXT_S2_HeartbeatAndPool(t *testing.T) {
	var running, peak atomic.Int32
	hold := make(chan struct{})
	jm, ctx, pool := extApp(t, module.JobHandler{Name: "demo.slow", Handle: func(context.Context, module.Job) error {
		n := running.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		<-hold
		running.Add(-1)
		return nil
	}})
	svc := jm.Service()
	svc.LeaseDuration = 3 * time.Second // heartbeat every 1s
	svc.Concurrency = 3
	svc.PollInterval = 20 * time.Millisecond
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New()})
	for i := 0; i < 3; i++ {
		if _, err := svc.EnqueueID(actx, nil, module.EnqueueRequest{Name: "demo.slow"}); err != nil {
			t.Fatal(err)
		}
	}
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); _ = jm.Run(rctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for running.Load() < 3 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if running.Load() != 3 {
		t.Fatalf("expected 3 parallel jobs, got %d", running.Load())
	}
	var l1 time.Time
	_ = pool.QueryRow(ctx, `SELECT min(lease_until) FROM core.jobs WHERE status='running'`).Scan(&l1)
	var l2 time.Time
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		_ = pool.QueryRow(ctx, `SELECT min(lease_until) FROM core.jobs WHERE status='running'`).Scan(&l2)
		if l2.After(l1) || time.Now().After(end) {
			break
		}
	}
	if !l2.After(l1) {
		t.Fatalf("lease not extended by heartbeat: %v -> %v", l1, l2)
	}
	close(hold)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}
