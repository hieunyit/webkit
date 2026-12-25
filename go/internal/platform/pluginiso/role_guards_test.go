package pluginiso_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
)

// Q2 #5: the guards come from the manifest limits, clamped to the core ceilings; a silent manifest gets the defaults.
func TestQ2_GuardsClampedToCeilings(t *testing.T) {
	c := pluginiso.GuardCeilings{StatementTimeout: 10 * time.Second, LockTimeout: 10 * time.Second, IdleInTxTimeout: time.Minute, RequestTimeout: 30 * time.Second}
	for _, tc := range []struct {
		name string
		l    module.PluginLimits
		want pluginiso.DBGuards
	}{
		{"defaults", module.PluginLimits{}, pluginiso.DBGuards{StatementTimeout: 10 * time.Second, LockTimeout: 5 * time.Second, IdleInTxTimeout: 30 * time.Second}},
		{"lower", module.PluginLimits{StatementTimeout: 2 * time.Second, LockTimeout: 500 * time.Millisecond, IdleInTransactionTimeout: 5 * time.Second},
			pluginiso.DBGuards{StatementTimeout: 2 * time.Second, LockTimeout: 500 * time.Millisecond, IdleInTxTimeout: 5 * time.Second}},
		{"above ceilings", module.PluginLimits{StatementTimeout: time.Hour, LockTimeout: time.Hour, IdleInTransactionTimeout: time.Hour},
			pluginiso.DBGuards{StatementTimeout: 10 * time.Second, LockTimeout: 10 * time.Second, IdleInTxTimeout: time.Minute}},
		{"request timeout bounds statements", module.PluginLimits{Timeout: 3 * time.Second},
			pluginiso.DBGuards{StatementTimeout: 3 * time.Second, LockTimeout: 3 * time.Second, IdleInTxTimeout: 30 * time.Second}},
	} {
		if got := pluginiso.Guards(tc.l, c); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// Q2 #3 + #5: provisioning sets the role's CONNECTION LIMIT (pool × max_pods + 2) and its session guards; the plugin
// pool's sessions run with them, and a lock wait or an idle transaction is cut by the database.
func TestQ2_ProvisionSetsGuardsAndConnectionLimit(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	pw, _ := pluginiso.Password(pid, "test", e.getenv)
	g := pluginiso.GrantsFor(manifest(), fakePlugin{}, 2)
	g.MaxPods = 3
	g.Guards = pluginiso.Guards(module.PluginLimits{StatementTimeout: 3 * time.Second, LockTimeout: 200 * time.Millisecond,
		IdleInTransactionTimeout: 1500 * time.Millisecond}, pluginiso.GuardCeilings{})
	if err := pluginiso.Provision(ctx, e.core, g, pw); err != nil {
		t.Fatal(err)
	}
	defer func() { // restore what setup provisioned for the other tests
		_ = pluginiso.Provision(ctx, e.core, pluginiso.GrantsFor(manifest(), fakePlugin{}, 4), pw)
	}()
	var limit int
	var settings []string
	if err := e.core.QueryRow(ctx, `SELECT r.rolconnlimit, coalesce(s.setconfig, '{}') FROM pg_roles r
		LEFT JOIN pg_db_role_setting s ON s.setrole = r.oid AND s.setdatabase = 0 WHERE r.rolname = $1`,
		pluginiso.RoleName(pid)).Scan(&limit, &settings); err != nil {
		t.Fatal(err)
	}
	if limit != 2*3+2 {
		t.Fatalf("CONNECTION LIMIT %d, want 8", limit)
	}
	all := strings.Join(settings, ",")
	for _, want := range []string{"statement_timeout=3000", "lock_timeout=200", "idle_in_transaction_session_timeout=1500"} {
		if !strings.Contains(all, want) {
			t.Fatalf("role settings %v miss %s", settings, want)
		}
	}
	// a fresh session of the plugin role (not the startup-parameter statement_timeout of the pool) sees the guards
	b := pluginiso.New(pluginiso.Config{MainURL: testdb.URL(t), DeployEnv: "test", Getenv: e.getenv})
	defer func() { _ = b.Close(ctx) }()
	d, err := b.Build(ctx, pid, manifest(), 2, module.Deps{DB: e.core, Audit: e.audit,
		Events: subs{pid + ".item.created": {"p2iso.listener"}, "core.audit.recorded": {"audit.forward"}}})
	if err != nil {
		t.Fatal(err)
	}
	var lt, it string
	if err := d.DB.QueryRow(ctx, `SELECT current_setting('lock_timeout'), current_setting('idle_in_transaction_session_timeout')`).Scan(&lt, &it); err != nil {
		t.Fatal(err)
	}
	if lt != "200ms" || it != "1500ms" {
		t.Fatalf("session lock_timeout %s idle_in_tx %s", lt, it)
	}
	// lock_timeout: a row the core holds is not waited on for long
	tx, err := e.core.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `LOCK TABLE `+pid+`.items IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = d.DB.Exec(ctx, `SELECT count(*) FROM items`)
	if err == nil || !strings.Contains(err.Error(), "lock timeout") || time.Since(start) > 2*time.Second {
		t.Fatalf("lock wait: %v after %s", err, time.Since(start))
	}
	_ = tx.Rollback(ctx)
	// idle_in_transaction_session_timeout: an abandoned plugin transaction is terminated by the server
	ptx, err := d.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ptx.Exec(ctx, `SELECT 1`); err != nil {
		t.Fatal(err)
	}
	// poll from another session: a statement on ptx would reset its idle timer
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var n int
		if err := e.core.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE pid = $1`, ptx.Conn().PgConn().PID()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 || time.Now().After(deadline) {
			break
		}
	}
	if _, err := ptx.Exec(ctx, `SELECT 1`); err == nil {
		t.Fatal("idle transaction survived idle_in_transaction_session_timeout")
	}
	_ = ptx.Rollback(ctx)
}
