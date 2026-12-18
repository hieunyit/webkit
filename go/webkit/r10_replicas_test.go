package webkit

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/plugins"
)

// r10Wait waits until cond holds, polling every few milliseconds, and fails after 10 s (a real change is awaited,
// nothing is retried to make a flaky assertion pass).
func r10Wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(10 * time.Second)
	for !cond() {
		select {
		case <-tick.C:
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// TestR10_TwoAppsMigrateConcurrently: two App instances (two pods, or a Job and a pod) run `migrate` on one database at
// the same time. The module's migration creates a table without IF NOT EXISTS, so a second run that was not excluded
// (or not recorded) would fail; both calls succeed and the version table holds each migration once.
func TestR10_TwoAppsMigrateConcurrently(t *testing.T) {
	pool := t2Pool(t)
	ctx := context.Background()
	yaml := "app:\n  name: t2\n  base_url: http://localhost\n  deploy_env: dev\n"
	a := t2App(t, "r10mig", yaml, nil, map[string]string{
		"001_a.sql": "-- +goose Up\nCREATE TABLE r10mig.a (id int);\nSELECT pg_sleep(0.5);\n-- +goose Down\nDROP TABLE r10mig.a;\n",
		"002_b.sql": "-- +goose Up\nCREATE TABLE r10mig.b (id int);\n-- +goose Down\nDROP TABLE r10mig.b;\n",
	})
	b := New(a.cfg)
	b.comps = append(b.comps, a.comps...)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	start := make(chan struct{})
	for i, app := range []*App{a, b} {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; errs[i] = app.cliMigrate(ctx, nil) }()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("migrator %d: %v", i, err)
		}
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM r10mig.goose_db_version WHERE version_id > 0 AND is_applied`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("applied migrations: %d (%v), want 2", n, err)
	}
}

// TestR10_PluginMissingOnOneReplica: during a rolling update or a rollback a pod whose build lacks a plugin starts
// next to pods that have it. Its Sync marks the plugin's row missing for everyone, but nothing is deleted (row,
// approval) and the pods that have the plugin keep it enabled: for a compiled plugin the pod's own startup check is
// authoritative. The pod without it reports missing. When a pod that has the plugin restarts (Prepare + Sync) the row
// is active again.
func TestR10_PluginMissingOnOneReplica(t *testing.T) {
	e := p1DBApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	pod1 := e.app.pm() // builds p1fake and p1dep
	wg.Add(1)
	go func() { defer wg.Done(); _ = pod1.Run(ctx) }()
	r10Wait(t, "pod1 LISTEN", pod1.Listening)
	if pod1.State("p1fake") != plugingate.Enabled {
		t.Fatalf("pod1 starts with p1fake %s", pod1.State("p1fake"))
	}
	rowState := func() (state, hash string) {
		t.Helper()
		if err := e.app.Pool().QueryRow(ctx, `SELECT state, approved_capabilities_hash FROM core.plugins WHERE id = 'p1fake'`).Scan(&state, &hash); err != nil {
			t.Fatal(err)
		}
		return
	}
	st, hash := rowState()
	if st != "active" || hash == "" {
		t.Fatalf("approval row before: %s %q", st, hash)
	}

	// pod2: the previous build, without p1fake and p1dep
	pod2 := plugins.New(plugins.Config{CacheTTL: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pod2.SetDB(e.app.Pool())
	if err := pod2.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pod2.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if st, after := rowState(); st != "missing" || after != hash {
		t.Fatalf("row after the older pod synced: %s %q, want missing with the approval kept (%q)", st, after, hash)
	}
	for _, id := range []string{"p1fake", "p1dep"} {
		if pod2.State(id) != plugingate.Missing {
			t.Fatalf("pod2 sees %s as %s", id, pod2.State(id))
		}
	}
	if err := pod1.Refresh(ctx); err != nil { // what the NOTIFY does
		t.Fatal(err)
	}
	if pod1.State("p1fake") != plugingate.Enabled || pod1.State("p1dep") != plugingate.Enabled {
		t.Fatalf("pod1 after the mark: p1fake %s, p1dep %s", pod1.State("p1fake"), pod1.State("p1dep"))
	}

	// a pod of the new build restarts: the row is active again, with the approval it had
	if err := pod1.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pod1.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if st, after := rowState(); st != "active" || after != hash {
		t.Fatalf("row after the restart: %s %q", st, after)
	}
	if pod1.State("p1fake") != plugingate.Enabled {
		t.Fatalf("after restart: p1fake %s", pod1.State("p1fake"))
	}
}

// TestR10_PluginStateNotifyReachesOtherReplica: an admin action on one replica reaches the gate of another through
// LISTEN, not through the 30 s TTL (the second manager has a one-hour TTL, so only the notification can explain it).
func TestR10_PluginStateNotifyReachesOtherReplica(t *testing.T) {
	e := p1DBApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	pod2 := plugins.New(plugins.Config{CacheTTL: time.Hour}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	pod2.SetDB(e.app.Pool())
	if _, err := pod2.Register(newP1Fake()); err != nil {
		t.Fatal(err)
	}
	wg.Add(1)
	go func() { defer wg.Done(); _ = pod2.Run(ctx) }()
	r10Wait(t, "pod2 LISTEN", pod2.Listening)
	if pod2.State("p1fake") != plugingate.Enabled {
		t.Fatalf("pod2 initial %s", pod2.State("p1fake"))
	}
	if w := e.action("p1dep", "disable", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if w := e.action("p1fake", "disable", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	r10Wait(t, "pod2 to see p1fake disabled", func() bool { return pod2.State("p1fake") == plugingate.Disabled })
	if w := e.action("p1fake", "enable", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	r10Wait(t, "pod2 to see p1fake enabled", func() bool { return pod2.State("p1fake") == plugingate.Enabled })
}

// TestR10_WaitingMigratorDoesNotBlockConcurrentIndex (bug found by TestR10_TwoAppsMigrateConcurrently on an empty
// database): a migrator waiting for the run lock sat in a blocking INSERT, a statement with a snapshot, and CREATE INDEX
// CONCURRENTLY of the migrator holding the lock waits for every older snapshot to end. The holder waited for the
// waiter, the waiter for the holder, and Postgres could not see the cycle (two different sessions of the same
// process): both hung until the Job's deadline. The waiter must not hold a statement open while it waits.
func TestR10_WaitingMigratorDoesNotBlockConcurrentIndex(t *testing.T) {
	pool := t2Pool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	lockDB := func() *sql.DB {
		d := stdlib.OpenDB(*pool.Config().ConnConfig)
		t.Cleanup(func() { _ = d.Close() })
		return d
	}
	const name = "r10.cic"
	release, err := migrations.Exclusive(ctx, lockDB(), name)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if release != nil {
			release()
		}
	}()
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS public.r10_cic; CREATE TABLE public.r10_cic (id int)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS public.r10_cic`) })

	type result struct {
		release func()
		err     error
	}
	second := make(chan result, 1)
	go func() {
		r, err := migrations.Exclusive(ctx, lockDB(), name)
		second <- result{r, err}
	}()
	// the second migrator is waiting for the lock row (observed)
	r10Wait(t, "the second migrator to wait for the lock", func() bool {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'
			AND query LIKE 'INSERT INTO core.locks%' AND pid <> pg_backend_pid()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	})
	// the holder builds an index concurrently: it must finish while the other migrator still waits
	if _, err := pool.Exec(ctx, `CREATE INDEX CONCURRENTLY r10_cic_idx ON public.r10_cic (id)`); err != nil {
		t.Fatalf("CREATE INDEX CONCURRENTLY while another migrator waits: %v", err)
	}
	release()
	release = nil
	select {
	case r := <-second:
		if r.err != nil {
			t.Fatal(r.err)
		}
		r.release()
	case <-ctx.Done():
		t.Fatal("the second migrator never got the lock")
	}
}
