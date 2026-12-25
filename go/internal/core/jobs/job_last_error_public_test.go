package jobs_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// TestSECREV_L3_JobLastErrorIsPublic: a handler error carrying driver text is not stored in last_error.
func TestSECREV_L3_JobLastErrorIsPublic(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	jmod := jobs.New()
	dmod := demoMod{jobs: []module.JobHandler{{Name: "demo.leaky", Handle: func(context.Context, module.Job) error {
		return errors.New(`ERROR: duplicate key value violates unique constraint "users_email_key" (SQLSTATE 23505)`)
	}}}}
	app := webkit.New(&config.Config{}).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jmod.Service()
	id, err := svc.EnqueueID(ctx, nil, module.EnqueueRequest{Name: "demo.leaky"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `UPDATE core.jobs SET max_attempts=1 WHERE id=$1`, id)
	if _, err := svc.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var lastErr string
	if err := pool.QueryRow(ctx, `SELECT last_error::text FROM core.jobs WHERE id=$1`, id).Scan(&lastErr); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"constraint", "users_email_key", "SQLSTATE", "duplicate"} {
		if strings.Contains(lastErr, bad) {
			t.Errorf("last_error leaks %q: %s", bad, lastErr)
		}
	}
	if !strings.Contains(lastErr, "internal") {
		t.Errorf("last_error should carry the public code: %s", lastErr)
	}
}
