package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
)

// The heartbeat must extend a running job by the lease of its own handler, not by the default or configured one:
// otherwise a job with a short lease whose replica dies after the first beat is taken over only minutes later.
func TestJobHeartbeatExtendsByHandlerLease(t *testing.T) {
	defer jobs.SetHeartbeatInterval(10 * time.Millisecond)()
	pool := testPool(t)
	const name = "demo.lease_heartbeat"
	const lease = 5 * time.Second // the floor, so the first beat comes after lease/3
	var left time.Duration
	var handlerErr error
	s := s11ServiceWith(t, name, lease, func(ctx context.Context, j module.Job) error {
		read := func() (until time.Time, err error) {
			err = pool.QueryRow(ctx, `SELECT lease_until FROM core.jobs WHERE id = $1`, j.ID).Scan(&until)
			return until, err
		}
		claimed, err := read()
		if err != nil {
			handlerErr = err
			return nil
		}
		for deadline := time.Now().Add(2 * lease); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			until, err := read()
			if err != nil {
				handlerErr = err
				return nil
			}
			if !until.Equal(claimed) {
				left = time.Until(until)
				return nil
			}
		}
		handlerErr = errors.New("no heartbeat extended the lease")
		return nil
	})
	s.LeaseDuration = time.Hour // jobs.lease_duration must not replace the handler's lease
	ctx := context.Background()
	if _, err := s.EnqueueID(ctx, nil, module.EnqueueRequest{Name: name, RunAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.ProcessOnce(ctx); err != nil || !worked {
		t.Fatalf("worked=%v err=%v", worked, err)
	}
	if handlerErr != nil {
		t.Fatal(handlerErr)
	}
	if left <= 0 || left > lease {
		t.Fatalf("lease left after the heartbeat = %v, want (0, %v]", left, lease)
	}
}
