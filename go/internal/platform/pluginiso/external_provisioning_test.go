package pluginiso_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/testdb"
)

// runDBAScript runs ProvisionSQL's psql script without psql: \set is skipped, :'<role>_password' becomes the
// password literal and each `SELECT ... \gexec` runs the statements its rows return.
func runDBAScript(t *testing.T, pool *pgxpool.Pool, script, role, password string) {
	t.Helper()
	ctx := context.Background()
	script = strings.ReplaceAll(script, ":'"+role+"_password'", "'"+password+"'")
	for _, line := range strings.Split(script, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || strings.HasPrefix(line, "--") || strings.HasPrefix(line, `\set`) || line == "BEGIN;" || line == "COMMIT;":
		case strings.HasSuffix(line, `\gexec`):
			rows, err := pool.Query(ctx, strings.TrimSuffix(line, `\gexec`))
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			stmts, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range stmts {
				if _, err := pool.Exec(ctx, s); err != nil {
					t.Fatalf("%s: %v", s, err)
				}
			}
		default:
			if _, err := pool.Exec(ctx, line); err != nil {
				t.Fatalf("%s: %v", line, err)
			}
		}
	}
}

// TestR_1_ExternalProvisioning (plugins.provisioning: external, plugin-contract §R.6): the migrate job creates no role
// and grants nothing at role level; it fails with the statements to run until the DBA script (ProvisionSQL) ran, then
// verifies; a drift (a guard reset) fails it again. PR-04: the core_api object privileges follow the same rule in
// both modes: core.plugin_core_api_apply (owner of core_api, no CREATEROLE needed) reconciles them with the approved
// manifest, and a privilege it cannot revoke (another grantor) fails the verification.
func TestR_1_ExternalProvisioning(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	const id = "r1ext"
	role := pluginiso.RoleName(id)
	pw := "r1-external-password-0123456789"
	clean := func() {
		testdb.DropSchemas(t, pool, "r1ext", "r1ext_api")
		for _, s := range []string{`DELETE FROM core.plugin_grants WHERE plugin_id = 'r1ext'`, `DELETE FROM core.plugin_read_grants WHERE reader_id = 'r1ext'`} {
			_, _ = pool.Exec(ctx, s)
		}
		var exists bool
		_ = pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, role).Scan(&exists)
		if exists {
			_, _ = pool.Exec(ctx, `DROP OWNED BY `+role)
			_, _ = pool.Exec(ctx, `DROP ROLE `+role)
		}
	}
	clean()
	t.Cleanup(clean)
	g := pluginiso.Grants{ID: id, CoreRead: []string{"users_public"}, CoreReferences: []string{"users"}, PoolSize: 2, MaxPods: 3,
		Guards:   pluginiso.DBGuards{StatementTimeout: 5 * time.Second, LockTimeout: 2 * time.Second, IdleInTxTimeout: 10 * time.Second},
		External: true}

	if err := pluginiso.Provision(ctx, pool, g, pw); err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("no role yet: %v", err)
	}
	// A role the DBA created by hand without the grants: every gap is listed with its fix.
	var me, dbname string
	if err := pool.QueryRow(ctx, `SELECT current_user::text, current_database()`).Scan(&me, &dbname); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE ROLE `+role+` LOGIN NOINHERIT PASSWORD '`+pw+`'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `GRANT `+role+` TO `+me); err != nil {
		t.Fatal(err)
	}
	err := pluginiso.Provision(ctx, pool, g, pw)
	if err == nil {
		t.Fatal("a role without grants passed the external verification")
	}
	for _, want := range []string{"CONNECTION LIMIT", "search_path", "statement_timeout", "lock_timeout",
		"no USAGE on core_api", "no REFERENCES on core.users(id)", "server migrate --plugin-sql"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
	}
	// PR-04: no audit_actions, events_publish, jobs or notify in g: no function is granted, in the script either.
	if strings.Contains(err.Error(), "EXECUTE") {
		t.Errorf("a function was expected for a manifest without its capability: %v", err)
	}
	// The DBA script fixes it.
	script, err := pluginiso.ProvisionSQL([]pluginiso.Grants{g}, dbname, me, "")
	if err != nil {
		t.Fatal(err)
	}
	q := `"` + role + `"`
	for _, want := range []string{"CONNECTION LIMIT 8", "ALTER ROLE " + q + " SET statement_timeout = 5000",
		"SET idle_in_transaction_session_timeout = 10000", `GRANT REFERENCES (id) ON core."users" TO ` + q,
		`GRANT SELECT ON core_api."users_public" TO ` + q, ":'" + role + "_password'", "NOSUPERUSER", `\gexec`} {
		if !strings.Contains(script, want) {
			t.Errorf("DBA script lacks %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "GRANT EXECUTE ON FUNCTION core_api") {
		t.Errorf("DBA script grants EXECUTE on a core_api function the manifest does not need:\n%s", script)
	}
	if strings.Contains(script, pw) {
		t.Fatal("the script must not contain a password")
	}
	runDBAScript(t, pool, script, role, pw)
	if err := pluginiso.Provision(ctx, pool, g, pw); err != nil {
		t.Fatalf("after the DBA script: %v", err)
	}
	var limit int
	if err := pool.QueryRow(ctx, `SELECT rolconnlimit FROM pg_roles WHERE rolname = $1`, role).Scan(&limit); err != nil || limit != 8 {
		t.Fatalf("connection limit %d %v", limit, err)
	}
	// Drift at role level: the migrate job does not repair it in external mode, it fails.
	if _, err := pool.Exec(ctx, `ALTER ROLE `+role+` RESET statement_timeout`); err != nil {
		t.Fatal(err)
	}
	err = pluginiso.Provision(ctx, pool, g, pw)
	if err == nil || !strings.Contains(err.Error(), "statement_timeout") {
		t.Fatalf("drift: %v", err)
	}
	if _, err := pool.Exec(ctx, `ALTER ROLE `+role+` SET statement_timeout = 5000`); err != nil {
		t.Fatal(err)
	}
	// core_api drift (an undeclared view, a function outside the catalog, for the role or for PUBLIC): revoked by the
	// same reconciliation as managed mode, then verified.
	if _, err := pool.Exec(ctx, `CREATE OR REPLACE FUNCTION core_api.r1_extra(int) RETURNS int LANGUAGE sql AS 'SELECT $1'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DROP FUNCTION IF EXISTS core_api.r1_extra(int)`) })
	for _, who := range []string{"PUBLIC", role} {
		if _, err := pool.Exec(ctx, `GRANT SELECT ON core_api.users_contact TO `+who+`; GRANT EXECUTE ON FUNCTION core_api.r1_extra(int) TO `+who); err != nil {
			t.Fatal(err)
		}
		if err = pluginiso.Provision(ctx, pool, g, pw); err != nil {
			t.Fatalf("core_api drift for %s: %v", who, err)
		}
		var view, fn, pubView, pubFn bool
		if err := pool.QueryRow(ctx, `SELECT has_table_privilege($1, 'core_api.users_contact', 'SELECT'),
			has_function_privilege($1, 'core_api.r1_extra(int)', 'EXECUTE'),
			has_table_privilege('public', 'core_api.users_contact', 'SELECT'),
			has_function_privilege('public', 'core_api.r1_extra(int)', 'EXECUTE')`, role).Scan(&view, &fn, &pubView, &pubFn); err != nil {
			t.Fatal(err)
		}
		if view || fn || pubView || pubFn {
			t.Fatalf("drift for %s not revoked: view %v fn %v public %v %v", who, view, fn, pubView, pubFn)
		}
	}
	// A privilege the reconciliation cannot revoke (granted by another grantor) fails the verification with its fix.
	const helper = "webkit_r1ext_grantor"
	_, _ = pool.Exec(ctx, `DROP OWNED BY `+helper)
	_, _ = pool.Exec(ctx, `DROP ROLE IF EXISTS `+helper)
	if _, err := pool.Exec(ctx, `CREATE ROLE `+helper+` NOLOGIN`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `REVOKE ALL ON FUNCTION core_api.r1_extra(int) FROM `+helper+` CASCADE`)
		_, _ = pool.Exec(context.Background(), `DROP OWNED BY `+helper)
		_, _ = pool.Exec(context.Background(), `DROP ROLE IF EXISTS `+helper)
	})
	if _, err := pool.Exec(ctx, `GRANT USAGE ON SCHEMA core_api TO `+helper+`; GRANT EXECUTE ON FUNCTION core_api.r1_extra(int) TO `+helper+` WITH GRANT OPTION`); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL ROLE `+helper); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `GRANT EXECUTE ON FUNCTION core_api.r1_extra(int) TO `+role)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	err = pluginiso.Provision(ctx, pool, g, pw)
	if err == nil || !strings.Contains(err.Error(), "extra function core_api.r1_extra(integer)") ||
		!strings.Contains(err.Error(), "REVOKE ALL ON FUNCTION core_api.r1_extra(integer) FROM") {
		t.Fatalf("grant by another grantor: %v", err)
	}
	if _, err := pool.Exec(ctx, `REVOKE ALL ON FUNCTION core_api.r1_extra(int) FROM `+helper+` CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP FUNCTION core_api.r1_extra(int)`); err != nil {
		t.Fatal(err)
	}
	// Managed mode passes too, then external again (same rule set).
	g.External = false
	if err := pluginiso.Provision(ctx, pool, g, pw); err != nil {
		t.Fatal(err)
	}
	g.External = true
	if err := pluginiso.Provision(ctx, pool, g, pw); err != nil {
		t.Fatalf("after managed: %v", err)
	}
}
