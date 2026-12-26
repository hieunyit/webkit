package jobs_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/webkit"
)

// A job that failed once and then succeeded kept the error of the failed attempt, so GET returned status succeeded
// together with an error object. Success now clears it.
func TestJobThatSucceedsAfterAFailureHasNoError(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var calls atomic.Int32
	svc := replica(t, pool, []module.JobHandler{{Name: "demo.second_time", Handle: func(context.Context, module.Job) error {
		if calls.Add(1) == 1 {
			return errors.New("transient")
		}
		return nil
	}}}, nil)
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.second_time"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	j, err := svc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != jobs.StatusQueued || len(j.Error) == 0 {
		t.Fatalf("after the failed attempt: status=%s error=%s, want queued with the error", j.Status, j.Error)
	}
	if _, err := pool.Exec(ctx, `UPDATE core.jobs SET run_at = now() - interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if worked, err := svc.ProcessOnce(ctx); err != nil || !worked {
		t.Fatalf("second attempt: worked=%v err=%v", worked, err)
	}
	j, err = svc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != jobs.StatusSucceeded || j.Attempt != 2 || len(j.Error) != 0 {
		t.Fatalf("after success: status=%s attempt=%d error=%s, want succeeded with no error", j.Status, j.Attempt, j.Error)
	}
}

// A job or subscription declared without a Handle could never run anywhere: Build refuses it.
func TestNilHandlerIsRejected(t *testing.T) {
	for name, mod := range map[string]demoMod{
		"job":          {jobs: []module.JobHandler{{Name: "demo.no_handle", Schedule: "* * * * *"}}},
		"subscription": {subs: []module.Subscription{{Name: "demo.no_handle", Event: "demo.x"}}},
	} {
		t.Run(name, func(t *testing.T) {
			err := webkit.New(&config.Config{}).UseCore(jobs.New()).Use(mod).Build(context.Background())
			if err == nil || !strings.Contains(err.Error(), "demo.no_handle has no Handle") {
				t.Fatalf("Build: %v, want the missing Handle refused", err)
			}
		})
	}
}
