package webkit

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
)

type t2Mod struct {
	module.Base
	name string
	fsys fs.FS
}

func (m t2Mod) Name() string      { return m.name }
func (m t2Mod) Migrations() fs.FS { return m.fsys }

func t2Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("WEBKIT_TEST_DB")
	if url == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	p, err := db.Connect(context.Background(), url, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// t2App is an app with one module whose migrations are files, on the test DB. params are Postgres settings of every
// session the app opens (what a managed server, ALTER DATABASE or ALTER ROLE would set).
func t2App(t *testing.T, schema string, yaml string, params map[string]string, files map[string]string) *App {
	t.Helper()
	cfg := loadT2Config(t, yaml)
	cfg.DB.URL = os.Getenv("WEBKIT_TEST_DB")
	if len(params) > 0 {
		var o []string
		for k, v := range params {
			o = append(o, "-c%20"+k+"%3D"+v)
		}
		cfg.DB.URL += "&options=" + strings.Join(o, "%20")
	}
	fsys := fstest.MapFS{}
	for n, s := range files {
		fsys[n] = &fstest.MapFile{Data: []byte(s)}
	}
	a := New(cfg)
	a.comps = append(a.comps, component{mod: t2Mod{name: schema, fsys: fsys}})
	drop := func() {
		_, _ = t2Pool(t).Exec(context.Background(), `DROP SCHEMA IF EXISTS `+schema+` CASCADE`)
	}
	drop()
	t.Cleanup(drop)
	return a
}

func loadT2Config(t *testing.T, yaml string) *config.Config {
	t.Helper()
	f := t.TempDir() + "/webkit.yaml"
	if err := os.WriteFile(f, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(f)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

const t2Slow = "-- +goose Up\nCREATE TABLE t2slow.a (id int);\nSELECT pg_sleep(0.9);\n-- +goose Down\nDROP TABLE t2slow.a;\n"

// TestT_2_MigrateIgnoresStatementTimeout: a migration statement that runs longer than db.statement_timeout completes,
// through the migrate command and through migrate.on_start; the request pool keeps its statement_timeout.
func TestT_2_MigrateIgnoresStatementTimeout(t *testing.T) {
	yaml := "app:\n  name: t2\n  base_url: http://localhost\n  deploy_env: dev\ndb:\n  statement_timeout: 300ms\n"
	ctx := context.Background()
	t.Run("command", func(t *testing.T) {
		a := t2App(t, "t2slow", yaml, nil, map[string]string{"001_a.sql": t2Slow})
		a.cfg.DB.MigrateURL = ""
		if err := a.cliMigrate(ctx, nil); err != nil {
			t.Fatalf("migrate: %v", err)
		}
	})
	t.Run("on_start", func(t *testing.T) {
		a := t2App(t, "t2slow", yaml, nil, map[string]string{"001_a.sql": t2Slow})
		if err := a.Connect(ctx); err != nil {
			t.Fatal(err)
		}
		defer a.Close()
		if err := a.migrateOnStart(ctx); err != nil {
			t.Fatalf("migrate on start: %v", err)
		}
		var st string
		if err := a.pool.QueryRow(ctx, `SHOW statement_timeout`).Scan(&st); err != nil || st != "300ms" {
			t.Fatalf("request pool statement_timeout = %q %v, want 300ms", st, err)
		}
	})
}

// TestT_2_MigrateLockTimeout: DDL behind a long transaction gives up after db.migrate_lock_timeout instead of queueing
// the table's traffic behind it; CREATE INDEX CONCURRENTLY, which waits without blocking anyone, is not cut short.
func TestT_2_MigrateLockTimeout(t *testing.T) {
	ctx := context.Background()
	pool := t2Pool(t)
	yaml := "app:\n  name: t2\n  base_url: http://localhost\n  deploy_env: dev\ndb:\n  migrate_lock_timeout: 300ms\n"
	files := map[string]string{"001_a.sql": "-- +goose Up\nCREATE TABLE t2lock.a (id int);\n-- +goose Down\nDROP TABLE t2lock.a;\n"}
	run := func(a *App) error { return a.cliMigrate(ctx, nil) }
	if err := run(t2App(t, "t2lock", yaml, nil, files)); err != nil {
		t.Fatal(err)
	}
	// t2App drops the schema: later runs keep it by building the app by hand.
	again := func(name, sql string) error {
		files[name] = sql
		fsys := fstest.MapFS{}
		for n, s := range files {
			fsys[n] = &fstest.MapFile{Data: []byte(s)}
		}
		cfg := loadT2Config(t, yaml)
		cfg.DB.URL = os.Getenv("WEBKIT_TEST_DB")
		a := New(cfg)
		a.comps = append(a.comps, component{mod: t2Mod{name: "t2lock", fsys: fsys}})
		return run(a)
	}
	holder := func() pgx.Tx { // an open transaction that has read the table (a report, pg_dump)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SELECT count(*) FROM t2lock.a`); err != nil {
			t.Fatal(err)
		}
		return tx
	}

	tx := holder()
	start := time.Now()
	err := again("002_b.sql", "-- +goose Up\nALTER TABLE t2lock.a ADD COLUMN b text;\n-- +goose Down\nSELECT 1;\n")
	_ = tx.Rollback(ctx)
	if err == nil || !strings.Contains(err.Error(), "55P03") || time.Since(start) > 10*time.Second {
		t.Fatalf("ALTER TABLE behind a reader: err=%v after %v, want lock_not_available", err, time.Since(start))
	}

	delete(files, "002_b.sql")
	tx = holder()
	released := make(chan struct{})
	go func() { time.Sleep(1200 * time.Millisecond); _ = tx.Rollback(ctx); close(released) }()
	err = again("003_c.sql", "-- +goose NO TRANSACTION\n-- +goose Up\nDROP INDEX CONCURRENTLY IF EXISTS t2lock.a_id;\nCREATE INDEX CONCURRENTLY a_id ON t2lock.a (id);\n-- +goose Down\nDROP INDEX CONCURRENTLY t2lock.a_id;\n")
	<-released
	if err != nil {
		t.Fatalf("CREATE INDEX CONCURRENTLY behind a 1.2s transaction: %v", err)
	}
	var valid bool
	if err := pool.QueryRow(ctx, `SELECT indisvalid FROM pg_index WHERE indexrelid = 't2lock.a_id'::regclass`).Scan(&valid); err != nil || !valid {
		t.Fatalf("index valid=%v err=%v", valid, err)
	}
}

// TestT_2_MigrateLockerSurvivesSessionTimeouts: the migration lock outlives the server's
// idle_in_transaction_session_timeout, and a second migrator waits for it longer than db.migrate_lock_timeout. The
// module's migration would fail on the second run if both ran it.
func TestT_2_MigrateLockerSurvivesSessionTimeouts(t *testing.T) {
	ctx := context.Background()
	yaml := "app:\n  name: t2\n  base_url: http://localhost\n  deploy_env: dev\ndb:\n  migrate_lock_timeout: 300ms\n"
	params := map[string]string{"idle_in_transaction_session_timeout": "400"}
	files := map[string]string{"001_a.sql": t2Slow + "\n"}
	a := t2App(t, "t2slow", yaml, params, files)
	b := New(a.cfg)
	b.comps = append(b.comps, a.comps...)
	errs := make(chan error, 2)
	for _, x := range []*App{a, b} {
		go func() { errs <- x.cliMigrate(ctx, nil) }()
		time.Sleep(200 * time.Millisecond)
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent migrators: %v", err)
		}
	}
}

// TestT_2_MigrateRunsOneAtATime: the steps between the goose runs (plugin roles, grants, core.plugin_read_apply) change
// shared catalog rows, so a second migrator must wait for the whole run, not only for a goose lock.
func TestT_2_MigrateRunsOneAtATime(t *testing.T) {
	pool := t2Pool(t)
	ctx := context.Background()
	yaml := "app:\n  name: t2\n  base_url: http://localhost\n  deploy_env: dev\n"
	a := t2App(t, "t2slow", yaml, nil, map[string]string{"001_a.sql": t2Slow + "\n"})
	if err := a.cliMigrate(ctx, nil); err != nil { // everything applied: the runs below only reach the steps in between
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO core.locks (name) VALUES ('migrations') ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`); err != nil {
		t.Fatal(err)
	}
	b := New(a.cfg)
	b.comps = append(b.comps, a.comps...)
	done := make(chan error, 1)
	go func() { done <- b.cliMigrate(ctx, nil) }()
	select {
	case err := <-done:
		t.Fatalf("a second migrator ran while another one held the run (err=%v)", err)
	case <-time.After(1500 * time.Millisecond):
	}
	_ = tx.Rollback(ctx)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
