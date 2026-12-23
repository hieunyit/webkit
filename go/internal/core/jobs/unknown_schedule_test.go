package jobs_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/jobs"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// After a rollback to an older build, core.job_schedules still holds the row of a job only the newer build registers.
// It is due and the earliest, and TickSchedules used to claim it first on every tick, find no cron for it and stop:
// no other job was ever enqueued. The row is now skipped (not deleted, not advanced) and logged once per interval.
func TestTickSchedulesSkipsUnregisteredJobRows(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	jmod := jobs.New()
	dmod := demoMod{jobs: []module.JobHandler{
		{Name: "demo.hourly", Schedule: "0 * * * *", Handle: func(context.Context, module.Job) error { return nil }},
		{Name: "demo.daily", Schedule: "0 3 * * *", Handle: func(context.Context, module.Job) error { return nil }},
	}}
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(jmod).Use(dmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Clock = module.ClockFunc(func() time.Time { return now })
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := jmod.Service()
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	if err := svc.SyncSchedules(ctx); err != nil {
		t.Fatal(err)
	}
	// The unknown rows are due long before the known ones.
	for i, name := range []string{"cronhub.incidents", "cronhub.other"} {
		if _, err := pool.Exec(ctx, `INSERT INTO core.job_schedules(name,cron_expr,next_run_at) VALUES($1,'*/5 * * * *',$2)`, name, now.Add(-time.Duration(48-i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE core.job_schedules SET next_run_at=$1 WHERE name IN ('demo.hourly','demo.daily')`, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	before := scheduleRows(t, pool, ctx)

	n, err := svc.TickSchedules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("enqueued %d schedules, want both known ones", n)
	}
	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.jobs WHERE name IN ('demo.hourly','demo.daily') AND status='queued'`).Scan(&queued); err != nil || queued != 2 {
		t.Fatalf("queued known jobs: %d %v", queued, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.jobs WHERE name LIKE 'cronhub.%'`).Scan(&queued); err != nil || queued != 0 {
		t.Fatalf("a job of the unregistered rows was enqueued: %d %v", queued, err)
	}
	after := scheduleRows(t, pool, ctx)
	for _, name := range []string{"cronhub.incidents", "cronhub.other"} {
		if after[name] == "" || after[name] != before[name] {
			t.Fatalf("row %s must stay as it was: %q -> %q", name, before[name], after[name])
		}
	}
	if strings.Count(logs.String(), "job=cronhub.incidents") != 1 || strings.Count(logs.String(), "job=cronhub.other") != 1 {
		t.Fatalf("each unregistered row is logged once:\n%s", logs.String())
	}

	// Within the interval the warning is not repeated; later ticks still run the known rows, and the warning returns
	// once the interval has passed. The unregistered rows are never touched.
	now = now.Add(2 * time.Minute)
	if n, err = svc.TickSchedules(ctx); err != nil || n != 0 {
		t.Fatalf("tick inside the interval: %d %v", n, err)
	}
	if strings.Count(logs.String(), "job=cronhub.incidents") != 1 {
		t.Fatalf("warning repeated within the interval:\n%s", logs.String())
	}
	now = now.Add(2 * time.Hour)
	if n, err = svc.TickSchedules(ctx); err != nil || n != 2 {
		t.Fatalf("tick after the interval: %d %v (the hourly demo job and the core rate-limit cleanup are due)", n, err)
	}
	if strings.Count(logs.String(), "job=cronhub.incidents") != 2 {
		t.Fatalf("warning must return after the interval:\n%s", logs.String())
	}
	if after = scheduleRows(t, pool, ctx); after["cronhub.incidents"] != before["cronhub.incidents"] || after["cronhub.other"] != before["cronhub.other"] {
		t.Fatal("an unregistered row was modified")
	}
}

func scheduleRows(t *testing.T, pool *pgxpool.Pool, ctx context.Context) map[string]string {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT name, cron_expr||'@'||next_run_at::text||'/'||coalesce(last_run_at::text,'') FROM core.job_schedules`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, state string
		if err := rows.Scan(&name, &state); err != nil {
			t.Fatal(err)
		}
		out[name] = state
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
