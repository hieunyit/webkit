package jobs_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// replica builds a jobs service on pool that registers only the given jobs and subscriptions of module "demo", as a
// pod of one build does.
func replica(t *testing.T, pool *pgxpool.Pool, js []module.JobHandler, subs []module.Subscription) *jobs.Service {
	t.Helper()
	jm := jobs.New()
	app := webkit.New(&config.Config{}).UseCore(jm).Use(demoMod{jobs: js, subs: subs}).SetDeps(func(d *module.Deps) {
		d.DB, d.Tx, d.Authz = pool, db.Tx{Pool: pool}, fakeAuthz{}
	})
	if err := app.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	return jm.Service()
}
