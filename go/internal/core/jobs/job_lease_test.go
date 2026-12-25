package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// A job whose replica stopped mid-run was taken over only after the fixed 5 min lease, so a minute job lost its
// minute. The lease is now set per handler (JobHandler.Lease) or by jobs.lease_duration, with a 5 s floor.
func TestS11_JobLeaseFollowsHandlerAndConfig(t *testing.T) {
	cases := []struct {
		name    string
		handler time.Duration // JobHandler.Lease
		config  time.Duration // Service.LeaseDuration (jobs.lease_duration)
		want    time.Duration
	}{
		{"handler lease", 20 * time.Second, 0, 20 * time.Second},
		{"configured lease", 0, 90 * time.Second, 90 * time.Second},
		{"default lease", 0, 0, 5 * time.Minute},
		{"floor", time.Second, 0, 5 * time.Second},
	}
	pool := testPool(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			name := "demo.s11_lease"
			var leaseLeft time.Duration
			var ran bool
			var readErr error
			s := s11ServiceWith(t, name, c.handler, func(ctx context.Context, j module.Job) error {
				ran = true
				var until, started time.Time
				readErr = pool.QueryRow(ctx, `SELECT lease_until, started_at FROM core.jobs WHERE id = $1`, j.ID).Scan(&until, &started)
				leaseLeft = until.Sub(started)
				return nil
			})
			s.LeaseDuration = c.config
			ctx := context.Background()
			if _, err := s.EnqueueID(ctx, nil, module.EnqueueRequest{Name: name, RunAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
				t.Fatal(err)
			}
			if worked, err := s.ProcessOnce(ctx); err != nil || !worked {
				t.Fatalf("worked=%v err=%v", worked, err)
			}
			// lease_until is on the database clock and started_at on the clock of the pod.
			if !ran || readErr != nil || (leaseLeft-c.want).Abs() > time.Second {
				t.Fatalf("ran %v, read err %v, lease %v, want %v", ran, readErr, leaseLeft, c.want)
			}
		})
	}
}
