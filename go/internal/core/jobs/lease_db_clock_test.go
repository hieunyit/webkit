package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
)

// TestCR4_03_LeaseUsesDatabaseClock: a claim lease is written and judged with the clock of the database, so a pod
// whose own clock is off neither takes over a live job nor claims one with a lease that is already over.
func TestCR4_03_LeaseUsesDatabaseClock(t *testing.T) {
	pool := testPool(t)
	var left time.Duration
	var readErr error
	svc, _ := buildJobs(t, pool, demoMod{jobs: []module.JobHandler{{Name: "demo.cr4_skew", Lease: time.Minute,
		Handle: func(ctx context.Context, j module.Job) error {
			readErr = pool.QueryRow(ctx, `SELECT lease_until - clock_timestamp() FROM core.jobs WHERE id = $1`, j.ID).Scan(&left)
			return nil
		}}}})
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uuid.New()})

	// A pod one hour behind claims a job: the lease still ends one minute from the database's now.
	svc.Clock = module.ClockFunc(func() time.Time { return time.Now().Add(-time.Hour) })
	if _, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.cr4_skew", RunAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.ProcessOnce(ctx); err != nil || !worked {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	if readErr != nil || left <= 50*time.Second || left > time.Minute {
		t.Fatalf("lease left %v (err=%v), want about 1m", left, readErr)
	}

	// A pod one hour ahead reclaims: a live lease stays, an expired one is taken back.
	svc.Clock = module.ClockFunc(func() time.Time { return time.Now().Add(time.Hour) })
	running := func(lease string) uuid.UUID {
		id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.cr4_skew", RunAt: time.Now().Add(24 * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE core.jobs SET status='running', attempt=1, worker_id='other-pod',
			lease_until=clock_timestamp() + $2::interval WHERE id=$1`, id, lease); err != nil {
			t.Fatal(err)
		}
		return id
	}
	live, dead := running("1 minute"), running("-1 second")
	if err := svc.ReclaimLeases(ctx); err != nil {
		t.Fatal(err)
	}
	if st, _, _, _ := jobRow(t, svc, live); st != jobs.StatusRunning {
		t.Fatalf("live job: %s, want running", st)
	}
	if st, _, _, _ := jobRow(t, svc, dead); st != jobs.StatusQueued {
		t.Fatalf("expired job: %s, want queued", st)
	}
}
