package jobs_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// s11Gate: "demo" is a plugin whose jobs are claimable while open is set (a plugin at its worker cap is not).
type s11Gate struct{ open *atomic.Bool }

func (s11Gate) IsPlugin(m string) bool                                               { return m == "demo" }
func (s11Gate) Active(string) bool                                                   { return true }
func (s11Gate) State(string) string                                                  { return plugingate.Enabled }
func (g s11Gate) Claimable(string, bool) bool                                        { return g.open.Load() }
func (s11Gate) WrapJob(_ string, h module.JobHandler) module.JobHandler              { return h }
func (s11Gate) WrapSubscription(_ string, s module.Subscription) module.Subscription { return s }
func (s11Gate) WrapBatch(_ string, fn plugingate.BatchFunc) plugingate.BatchFunc     { return fn }

func s11Service(t *testing.T, name string, handle func(context.Context, module.Job) error) *jobs.Service {
	t.Helper()
	pool := testPool(t)
	jm := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jm).Use(demoMod{
		jobs: []module.JobHandler{{Name: name, Handle: handle}},
	}).SetDeps(func(d *module.Deps) { d.DB, d.Tx = pool, db.Tx{Pool: pool} })
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	clean := func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.jobs WHERE name = $1`, name) }
	clean()
	t.Cleanup(clean)
	return jm.Service()
}

// A worker given a job id by a Redis stream entry skipped the row while it was locked (the dispatcher confirming its
// publish holds it for a commit), returned "nothing to do", and the entry was acknowledged: the job waited the whole
// redispatch window. The worker now waits for the short lock and runs the job.
func TestS11_ProcessJobWaitsForALockedRow(t *testing.T) {
	var ran atomic.Int32
	svc := s11Service(t, "demo.s11_locked", func(context.Context, module.Job) error { ran.Add(1); return nil })
	ctx := context.Background()
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.s11_locked"})
	if err != nil {
		t.Fatal(err)
	}
	holder, err := svc.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, `SELECT 1 FROM core.jobs WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	type result struct {
		worked bool
		err    error
	}
	done := make(chan result, 1)
	go func() { w, err := svc.ProcessJob(ctx, id); done <- result{w, err} }()
	time.Sleep(50 * time.Millisecond)
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var r result
	select {
	case r = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("ProcessJob did not return after the lock was released")
	}
	if r.err != nil || !r.worked || ran.Load() != 1 {
		t.Fatalf("worked=%v err=%v handler runs=%d, want the job run once", r.worked, r.err, ran.Load())
	}
	var status string
	if err := svc.DB.QueryRow(ctx, `SELECT status FROM core.jobs WHERE id = $1`, id).Scan(&status); err != nil || status != "succeeded" {
		t.Fatalf("status %q err %v, want succeeded", status, err)
	}
}

// The wait does not let two workers run one job: a worker that waited on a row another worker started finds it no
// longer queued and runs nothing.
func TestS11_ProcessJobAfterWaitSkipsAJobStartedElsewhere(t *testing.T) {
	var ran atomic.Int32
	svc := s11Service(t, "demo.s11_started", func(context.Context, module.Job) error { ran.Add(1); return nil })
	ctx := context.Background()
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.s11_started"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback(ctx) }()
	if _, err := other.Exec(ctx, `UPDATE core.jobs SET status = 'running', attempt = 1, worker_id = 'other/claim',
		lease_until = now() + interval '5 minutes', started_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	errc := make(chan error, 1)
	go func() { w, err := svc.ProcessJob(ctx, id); done <- w; errc <- err }()
	time.Sleep(50 * time.Millisecond)
	if err := other.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case w := <-done:
		if err := <-errc; err != nil || w || ran.Load() != 0 {
			t.Fatalf("worked=%v err=%v handler runs=%d, want nothing run", w, err, ran.Load())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ProcessJob did not return after the lock was released")
	}
}

// A worker that receives a stream entry it cannot claim (its replica has the plugin at its worker cap) acknowledged
// the entry and left the job marked as published: the next publish came only after the redispatch window (1 min).
// The job is now publishable again at once, and runs on the next delivery.
func TestS11_UnclaimableStreamEntryIsRepublishedAtOnce(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC))
	var ran atomic.Int32
	svc := redisJobsService(t, clock, func(context.Context, module.Job) error { ran.Add(1); return nil })
	var open atomic.Bool
	open.Store(true)
	svc.Plugins = s11Gate{open: &open}
	ctx := context.Background()
	t.Cleanup(func() {
		_, _ = svc.DB.Exec(context.Background(), `DELETE FROM core.jobs WHERE name = 'demo.redis_recovery'`)
	})
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.redis_recovery"})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := svc.DispatchRedisOnce(ctx); err != nil || !ok {
		t.Fatalf("first publish: ok=%v err=%v", ok, err)
	}
	open.Store(false) // the worker's replica is at the plugin's cap
	if _, err := svc.ProcessRedisOnce(ctx, "s11-worker"); err != nil {
		t.Fatal(err)
	}
	var published *time.Time
	var status string
	if err := svc.DB.QueryRow(ctx, `SELECT status, redis_published_at FROM core.jobs WHERE id = $1`, id).Scan(&status, &published); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || published != nil || ran.Load() != 0 {
		t.Fatalf("status %s, redis_published_at %v, runs %d: want queued, released and not run", status, published, ran.Load())
	}
	open.Store(true)
	// No clock advance: the job is published again on the next dispatch.
	if ok, err := svc.DispatchRedisOnce(ctx); err != nil || !ok {
		t.Fatalf("second publish without waiting the redispatch window: ok=%v err=%v", ok, err)
	}
	if _, err := svc.ProcessRedisOnce(ctx, "s11-worker"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.QueryRow(ctx, `SELECT status FROM core.jobs WHERE id = $1`, id).Scan(&status); err != nil || status != "succeeded" || ran.Load() != 1 {
		t.Fatalf("status %q err %v runs %d, want succeeded once", status, err, ran.Load())
	}
}
