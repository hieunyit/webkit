package jobs_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
)

// TestB7N08_JobLeaseReclaimWhileWorkersBusy: the reclaim of expired job leases has its own loop, so it still runs
// when every job worker of the process is stuck in a handler.
func TestB7N08_JobLeaseReclaimWhileWorkersBusy(t *testing.T) {
	defer jobs.SetReclaimEvery(50 * time.Millisecond)()
	pool := testPool(t)
	release := make(chan struct{})
	var started atomic.Int32
	svc, jm := buildJobs(t, pool, demoMod{jobs: []module.JobHandler{{Name: "demo.stuck", Handle: func(ctx context.Context, _ module.Job) error {
		started.Add(1)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}}}})
	svc.Concurrency = 1
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})
	if _, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.stuck"}); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { defer close(finished); _ = jm.Run(runCtx) }()
	stop := sync.OnceFunc(func() { close(release); cancel(); <-finished })
	defer stop()
	waitFor(t, "the stuck handler", func() bool { return started.Load() == 1 })

	// a job claimed by a process that died, on its last attempt: the reclaim must fail it
	lost, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.stuck"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE core.jobs SET status='running', attempt=max_attempts,
		worker_id='dead-pod', lease_until=now() - interval '1 hour' WHERE id=$1`, lost); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the lease reclaim", func() bool { st, _, _, _ := jobRow(t, svc, lost); return st == jobs.StatusFailed })
	if n := started.Load(); n != 1 {
		t.Fatalf("%d handlers started, want only the stuck one", n)
	}
}
