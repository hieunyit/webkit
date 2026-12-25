package jobs_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// p7Gate: "demo" and "p7evil" are plugins, always active.
type p7Gate struct{}

func (p7Gate) IsPlugin(m string) bool                                               { return m == "demo" || m == "p7evil" }
func (p7Gate) Active(string) bool                                                   { return true }
func (p7Gate) State(string) string                                                  { return plugingate.Enabled }
func (p7Gate) Claimable(string, bool) bool                                          { return true }
func (p7Gate) WrapJob(_ string, h module.JobHandler) module.JobHandler              { return h }
func (p7Gate) WrapSubscription(_ string, s module.Subscription) module.Subscription { return s }
func (p7Gate) WrapBatch(_ string, fn plugingate.BatchFunc) plugingate.BatchFunc     { return fn }

// TestP_7_JobRunsOnlyForItsOwner (review H4): a job row whose module (the enqueuing plugin, forced by
// core_api.enqueue_job) is not the module that registered the handler is failed without running the handler.
func TestP_7_JobRunsOnlyForItsOwner(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var ran atomic.Int64
	jm := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jm).Use(demoMod{
		jobs: []module.JobHandler{{Name: "demo.p7work", Handle: func(context.Context, module.Job) error { ran.Add(1); return nil }}},
	}).SetDeps(func(d *module.Deps) { d.DB, d.Tx = pool, db.Tx{Pool: pool} })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jm.Service()
	svc.Plugins = p7Gate{}
	_, _ = pool.Exec(ctx, `DELETE FROM core.jobs WHERE name = 'demo.p7work'`)
	forged, own := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.jobs (id, name, module, payload, status, run_at, created_at, updated_at)
		VALUES ($1, 'demo.p7work', 'p7evil', '{}', 'queued', now() - interval '1 hour', now(), now()),
		       ($2, 'demo.p7work', 'demo', '{}', 'queued', now() - interval '1 hour', now(), now())`, forged, own); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := svc.ProcessOnce(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var fs, os string
	if err := pool.QueryRow(ctx, `SELECT (SELECT status FROM core.jobs WHERE id = $1), (SELECT status FROM core.jobs WHERE id = $2)`,
		forged, own).Scan(&fs, &os); err != nil {
		t.Fatal(err)
	}
	if fs != "failed" || os != "succeeded" || ran.Load() != 1 {
		t.Fatalf("forged job %s, own job %s, handler runs %d", fs, os, ran.Load())
	}
	_, _ = pool.Exec(ctx, `DELETE FROM core.jobs WHERE name = 'demo.p7work'`)
}
