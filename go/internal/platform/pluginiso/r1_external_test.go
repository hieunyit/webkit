package pluginiso_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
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
// verifies; a drift (a guard reset, an extra core_api grant) fails it again.
func TestR_1_ExternalProvisioning(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	const id = "r1ext"
	role := pluginiso.RoleName(id)
	pw := "r1-external-password-0123456789"
	clean := func() {
		for _, s := range []string{`DROP SCHEMA IF EXISTS r1ext CASCADE`, `DROP SCHEMA IF EXISTS r1ext_api CASCADE`,
			`DELETE FROM core.plugin_grants WHERE plugin_id = 'r1ext'`, `DELETE FROM core.plugin_read_grants WHERE reader_id = 'r1ext'`} {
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
		"no USAGE on core_api", "no EXECUTE on core_api.audit_append", "no SELECT on core_api.users_public", "no REFERENCES on core.users(id)",
		"server migrate --plugin-sql"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in %v", want, err)
		}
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
	// Drift: the migrate job does not repair it in external mode, it fails.
	if _, err := pool.Exec(ctx, `ALTER ROLE `+role+` RESET statement_timeout`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `GRANT SELECT ON core_api.users_contact TO `+role); err != nil {
		t.Fatal(err)
	}
	err = pluginiso.Provision(ctx, pool, g, pw)
	if err == nil || !strings.Contains(err.Error(), "statement_timeout") || !strings.Contains(err.Error(), "undeclared core_api.users_contact") {
		t.Fatalf("drift: %v", err)
	}
	// Review of wave R: EXECUTE on a core_api function outside coreAPIFuncs is a drift too, also when PUBLIC holds it.
	if _, err := pool.Exec(ctx, `CREATE OR REPLACE FUNCTION core_api.r1_extra(int) RETURNS int LANGUAGE sql AS 'SELECT $1'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DROP FUNCTION IF EXISTS core_api.r1_extra(int)`) })
	for _, who := range []string{"PUBLIC", role} {
		if _, err := pool.Exec(ctx, `REVOKE ALL ON FUNCTION core_api.r1_extra(int) FROM PUBLIC, `+role+`; GRANT EXECUTE ON FUNCTION core_api.r1_extra(int) TO `+who); err != nil {
			t.Fatal(err)
		}
		if err = pluginiso.Provision(ctx, pool, g, pw); err == nil || !strings.Contains(err.Error(), "EXECUTE on undeclared core_api.r1_extra(integer)") {
			t.Fatalf("extra EXECUTE for %s: %v", who, err)
		}
	}
	if _, err := pool.Exec(ctx, `DROP FUNCTION core_api.r1_extra(int)`); err != nil {
		t.Fatal(err)
	}
	// Managed mode repairs what it owns (then external passes again).
	g.External = false
	if err := pluginiso.Provision(ctx, pool, g, pw); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `REVOKE ALL ON core_api.users_contact FROM `+role); err != nil {
		t.Fatal(err)
	}
	g.External = true
	if err := pluginiso.Provision(ctx, pool, g, pw); err != nil {
		t.Fatalf("after managed repair: %v", err)
	}
}
