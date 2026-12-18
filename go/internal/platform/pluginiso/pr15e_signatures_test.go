package pluginiso_test

import (
	"context"
	"io/fs"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	corecatalog "github.com/hieunyit/webkit/contracts/core-api"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/platform/db"
)

// pr15eMigration is the migration of PR-15E (core_api EXECUTE by full signature).
const pr15eMigration = "202612281400"

// pr15ePlugin inserts (in tx) the provisioned grants of plugin id for role webkit_plugin_<id> and, when approved is
// not nil, its core.plugins row with that approval.
func pr15ePlugin(ctx context.Context, t *testing.T, tx pgx.Tx, id string, coreRead []string, approved map[string]any) {
	t.Helper()
	if _, err := tx.Exec(ctx, `INSERT INTO core.plugin_grants (plugin_id, role_name, core_read, audit_actions, events_publish, jobs, notify, prefixes)
		VALUES ($1, $2, $3, ARRAY[$1 || '.a'], ARRAY[$1 || '.e'], ARRAY[$1 || '.j'], true, ARRAY[$1])`,
		id, pluginiso.RoleName(id), coreRead); err != nil {
		t.Fatal(err)
	}
	if approved == nil {
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash,
		approved_capabilities) VALUES ($1, true, 'active', '1.0.0', 'x', $2)`, id, approved); err != nil {
		t.Fatal(err)
	}
}

func canExecute(ctx context.Context, t *testing.T, q pgx.Tx, role, fn string) bool {
	t.Helper()
	var ok bool
	if err := q.QueryRow(ctx, `SELECT has_function_privilege($1, $2::regprocedure, 'EXECUTE')`, role, fn).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// TestPR15E_OverloadNeverInheritsGrant (review §5.1): an overload created in core_api next to a granted function
// (group_has_member(text) next to group_has_member(uuid, uuid)) is never granted to the plugin role, even when
// PUBLIC or the role held EXECUTE on it; the migrate job's verification fails on it. A function with the same name and
// arguments in another schema is never granted either. Everything runs in a rolled-back transaction.
func TestPR15E_OverloadNeverInheritsGrant(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const id = "zz15eov"
	role := pluginiso.RoleName(id)
	for _, s := range []string{
		`CREATE ROLE ` + role,
		`GRANT USAGE ON SCHEMA core_api TO ` + role,
		// the attack: an overload (default privileges give PUBLIC EXECUTE) the role was also granted by hand
		`CREATE FUNCTION core_api.group_has_member(p text) RETURNS boolean LANGUAGE sql SECURITY DEFINER
		   SET search_path = pg_catalog, pg_temp AS 'SELECT true'`,
		`GRANT EXECUTE ON FUNCTION core_api.group_has_member(text) TO ` + role,
		// same name, same arguments, another schema
		`CREATE SCHEMA zz15e_other`,
		`CREATE FUNCTION zz15e_other.group_has_member(uuid, uuid) RETURNS boolean LANGUAGE sql AS 'SELECT true'`,
		`REVOKE ALL ON FUNCTION zz15e_other.group_has_member(uuid, uuid) FROM PUBLIC`,
		// an undeclared new name (not an overload): never granted, not an overload
		`CREATE FUNCTION core_api.zz15e_new() RETURNS int LANGUAGE sql AS 'SELECT 1'`,
	} {
		if _, err := tx.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	pr15ePlugin(ctx, t, tx, id, []string{"group_members_public"}, map[string]any{"core_read": []string{"group_members_public"}})

	var allowed []string
	if err := tx.QueryRow(ctx, `SELECT core.plugin_core_api_allowed($1)`, id).Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	slices.Sort(allowed)
	want := []string{"core_api.group_has_member(uuid, uuid)", "core_api.group_members_page(uuid, uuid, integer)",
		"core_api.user_groups_page(uuid, uuid, integer)", "group_members_public"}
	if !slices.Equal(allowed, want) {
		t.Fatalf("allowed %v, want %v", allowed, want)
	}
	if err := pluginiso.ApplyCoreAPI(ctx, tx, id); err != nil {
		t.Fatal(err)
	}
	if !canExecute(ctx, t, tx, role, "core_api.group_has_member(uuid, uuid)") {
		t.Fatal("the declared signature lost its EXECUTE")
	}
	for _, fn := range []string{"core_api.group_has_member(text)", "zz15e_other.group_has_member(uuid, uuid)", "core_api.zz15e_new()"} {
		if canExecute(ctx, t, tx, role, fn) {
			t.Errorf("%s: the plugin role can execute it", fn)
		}
		var public bool
		if err := tx.QueryRow(ctx, `SELECT has_function_privilege('public', $1::regprocedure, 'EXECUTE')`, fn).Scan(&public); err != nil {
			t.Fatal(err)
		}
		if public && strings.HasPrefix(fn, "core_api.") {
			t.Errorf("%s: PUBLIC keeps EXECUTE", fn)
		}
	}
	type unexpected struct {
		fn       string
		overload bool
	}
	rows, err := tx.Query(ctx, `SELECT fn::text, overload FROM core.core_api_unexpected_functions()`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (unexpected, error) {
		var u unexpected
		return u, r.Scan(&u.fn, &u.overload)
	})
	if err != nil {
		t.Fatal(err)
	}
	if wantU := []unexpected{{"core_api.group_has_member(text)", true}, {"core_api.zz15e_new()", false}}; !slices.Equal(got, wantU) {
		t.Fatalf("core_api_unexpected_functions %v, want %v", got, wantU)
	}
	err = pluginiso.VerifyCoreAPI(ctx, tx, id)
	if err == nil || !strings.Contains(err.Error(), "undeclared overload core_api.group_has_member(text)") {
		t.Fatalf("verification must fail on the undeclared overload, got %v", err)
	}
	if strings.Contains(err.Error(), "zz15e_new") || strings.Contains(err.Error(), "zz15e_other") {
		t.Fatalf("verification reports more than the overload: %v", err)
	}
}

// TestPR15E_LogicalCapabilityGrantsExactly (A7, DB side): a plugin whose core_read is what a logical capability of
// the catalog resolves to (ResolveLogical) is granted exactly those views and the declared signatures of their read
// functions, nothing wider; the EXECUTE of a range function follows the approved core_read entry, not the existence of
// the view (renamed here, rolled back): replacing the view later does not change who may call the function.
func TestPR15E_LogicalCapabilityGrantsExactly(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	cat := corecatalog.Default()
	if len(cat.LogicalCapabilities) == 0 {
		t.Fatal("the catalog declares no logical capability")
	}
	for _, l := range cat.LogicalCapabilities {
		e, err := cat.ResolveLogical(l.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(e.CoreRead) == 0 {
			continue // datasets only: no core_api privilege
		}
		t.Run(l.ID, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			const id = "zz15elog"
			pr15ePlugin(ctx, t, tx, id, e.CoreRead, map[string]any{"core_read": e.CoreRead})
			if _, err := tx.Exec(ctx, `UPDATE core.plugin_grants SET audit_actions = '{}', events_publish = '{}', jobs = '{}', notify = false
				WHERE plugin_id = $1`, id); err != nil {
				t.Fatal(err)
			}
			want := slices.Clone(e.CoreRead)
			var fns []string
			for _, f := range e.ReadFunctions {
				o, _ := cat.Lookup(f)
				fns = append(fns, o.SQLSignature())
			}
			want = append(want, fns...)
			slices.Sort(want)
			allowed := func() []string {
				var a []string
				if err := tx.QueryRow(ctx, `SELECT core.plugin_core_api_allowed($1)`, id).Scan(&a); err != nil {
					t.Fatal(err)
				}
				slices.Sort(a)
				return a
			}
			if a := allowed(); !slices.Equal(a, want) {
				t.Fatalf("allowed %v, want exactly %v", a, want)
			}
			for _, v := range e.CoreRead {
				if _, err := tx.Exec(ctx, `ALTER VIEW core_api.`+pgx.Identifier{v}.Sanitize()+` RENAME TO `+pgx.Identifier{"zz_" + v}.Sanitize()); err != nil {
					t.Fatal(err)
				}
			}
			if a := allowed(); !slices.Equal(a, fns) {
				t.Fatalf("view gone: allowed %v, want the functions still %v", a, fns)
			}
		})
	}
}

// pr15eDump lists, for the given roles and PUBLIC, every privilege on the objects of schemas core and core_api (ACL
// entries, with the built-in defaults where no ACL is set) and the effective EXECUTE / SELECT of each role in core_api.
func pr15eDump(ctx context.Context, t *testing.T, conn *pgx.Conn, roles []string) []string {
	t.Helper()
	rows, err := conn.Query(ctx, `SELECT line FROM (
	WITH grantee AS (SELECT 0::oid AS oid, 'PUBLIC' AS name UNION ALL SELECT oid, rolname::text FROM pg_roles WHERE rolname = ANY ($1)),
	     obj AS (
	       SELECT 'function ' || p.oid::regprocedure::text AS name, coalesce(p.proacl, acldefault('f', p.proowner)) AS acl
	         FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname IN ('core', 'core_api')
	       UNION ALL
	       SELECT 'relation ' || n.nspname || '.' || c.relname, coalesce(c.relacl, acldefault(CASE WHEN c.relkind = 'S' THEN 's' ELSE 'r' END::"char", c.relowner))
	         FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname IN ('core', 'core_api') AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
	       UNION ALL
	       SELECT 'column ' || n.nspname || '.' || c.relname || '.' || a.attname, a.attacl
	         FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid JOIN pg_namespace n ON n.oid = c.relnamespace
	        WHERE n.nspname IN ('core', 'core_api') AND a.attacl IS NOT NULL
	       UNION ALL
	       SELECT 'schema ' || n.nspname, coalesce(n.nspacl, acldefault('n', n.nspowner)) FROM pg_namespace n WHERE n.nspname IN ('core', 'core_api'))
	SELECT obj.name || ' ' || g.name || ' ' || x.privilege_type
	  FROM obj, aclexplode(obj.acl) x JOIN grantee g ON g.oid = x.grantee
	UNION ALL
	SELECT 'effective execute ' || r.rolname || ' ' || p.oid::regprocedure::text
	  FROM pg_roles r, pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
	 WHERE r.rolname = ANY ($1) AND n.nspname = 'core_api' AND has_function_privilege(r.oid, p.oid, 'EXECUTE')
	UNION ALL
	SELECT 'effective select ' || r.rolname || ' ' || c.relname
	  FROM pg_roles r, pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
	 WHERE r.rolname = ANY ($1) AND n.nspname = 'core_api' AND c.relkind = 'v' AND has_table_privilege(r.oid, c.oid, 'SELECT')
	) s(line) ORDER BY line COLLATE "C"`, roles)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestPR15E_UpgradeKeepsPrivileges: a database migrated up to the release before PR-15E, with plugin roles in every
// approval situation, holds exactly the same privileges (ACL entries and effective EXECUTE / SELECT of the roles and
// PUBLIC on core and core_api) after migration 202612281400 and after another core.plugin_core_api_apply: no approval
// lost, nothing widened. Runs in its own database <test database>_pr15e (dropped afterwards).
func TestPR15E_UpgradeKeepsPrivileges(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	dbName := strings.TrimPrefix(u.Path, "/") + "_pr15e"
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	ids := []string{"zz15eup_all", "zz15eup_part", "zz15eup_noapp", "zz15eup_notify"}
	var roles []string
	for _, id := range ids {
		roles = append(roles, pluginiso.RoleName(id))
	}
	orphan := pluginiso.RoleName("zz15eup_orphan") // a plugin role without a core.plugin_grants row
	roles = append(roles, orphan)
	for _, s := range []string{`DROP DATABASE IF EXISTS ` + pgx.Identifier{dbName}.Sanitize() + ` WITH (FORCE)`,
		`CREATE DATABASE ` + pgx.Identifier{dbName}.Sanitize()} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	for _, r := range roles {
		if _, err := admin.Exec(ctx, `DO $$ BEGIN CREATE ROLE `+pgx.Identifier{r}.Sanitize()+`; EXCEPTION WHEN duplicate_object THEN NULL; END $$`); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = admin.Exec(c, `DROP DATABASE IF EXISTS `+pgx.Identifier{dbName}.Sanitize()+` WITH (FORCE)`)
		for _, r := range roles {
			_, _ = admin.Exec(c, `DROP ROLE IF EXISTS `+pgx.Identifier{r}.Sanitize())
		}
	})
	u.Path = "/" + dbName
	pool, err := db.Connect(ctx, u.String(), 3)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()

	// the migrations of the previous release (every file before PR-15E)
	before := fstest.MapFS{}
	all := migrations.Core()
	entries, err := fs.ReadDir(all, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= pr15eMigration {
			continue
		}
		b, err := fs.ReadFile(all, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		before[e.Name()] = &fstest.MapFile{Data: b}
	}
	if len(before) == len(entries) {
		t.Fatalf("migration %s not found", pr15eMigration)
	}
	if err := migrations.Up(ctx, sdb, "core", before); err != nil {
		t.Fatal(err)
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	every := corecatalog.ViewNames()
	approveAll := map[string]any{"core_read": every, "audit_actions": []string{"zz15eup_all.a"}, "events_publish": []string{"zz15eup_all.e"},
		"jobs": []string{"zz15eup_all.j"}, "notify": true}
	pr15ePlugin(ctx, t, tx, "zz15eup_all", every, approveAll)
	// part of core_read approved (the directory, not the statistics), jobs only
	pr15ePlugin(ctx, t, tx, "zz15eup_part", []string{"users_directory", "stats_audit_daily", "group_members_public"},
		map[string]any{"core_read": []string{"users_directory", "group_members_public"}, "jobs": []string{"zz15eup_part.j"}})
	// no core.plugins row (A2): views only
	pr15ePlugin(ctx, t, tx, "zz15eup_noapp", []string{"groups_public", "stats_logins_daily"}, nil)
	// notify declared but not approved; events approved; the logins statistics approved
	pr15ePlugin(ctx, t, tx, "zz15eup_notify", []string{"stats_logins_daily"},
		map[string]any{"core_read": []string{"stats_logins_daily"}, "events_publish": []string{"zz15eup_notify.e"}, "notify": false})
	for _, r := range roles {
		if _, err := tx.Exec(ctx, `GRANT USAGE ON SCHEMA core_api TO `+pgx.Identifier{r}.Sanitize()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, `SELECT core.plugin_core_api_apply()`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	old := pr15eDump(ctx, t, conn.Conn(), roles)
	var nExec int
	for _, l := range old {
		if strings.HasPrefix(l, "effective execute ") {
			nExec++
		}
	}
	// zz15eup_all: 13 functions; zz15eup_part: enqueue_job + 2 users + 3 memberships; zz15eup_notify: publish_event + stats_logins_range
	if nExec != 13+6+2 {
		t.Fatalf("before PR-15E: %d EXECUTE privileges, want 21:\n%s", nExec, strings.Join(old, "\n"))
	}

	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	if got := pr15eDump(ctx, t, conn.Conn(), roles); !slices.Equal(got, old) {
		t.Fatalf("privileges changed by migration %s:\nbefore:\n%s\nafter:\n%s", pr15eMigration, strings.Join(old, "\n"), strings.Join(got, "\n"))
	}
	var n int
	if err := conn.QueryRow(ctx, `SELECT core.plugin_core_api_apply()`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("apply after the migration ran %d statements, want 0 (already reconciled)", n)
	}
	if got := pr15eDump(ctx, t, conn.Conn(), roles); !slices.Equal(got, old) {
		t.Fatalf("privileges changed by apply:\nbefore:\n%s\nafter:\n%s", strings.Join(old, "\n"), strings.Join(got, "\n"))
	}
}

// TestG1_VerifyFailsOnDroppedObject (review G1): a core_api view or function the plugin's grants require that was
// dropped (a failed migration, a hand edit) is not a privilege problem the old checks could see, because
// core.plugin_core_api_allowed only lists what exists; the verification must fail on it and name it. Rolled back.
func TestG1_VerifyFailsOnDroppedObject(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	for _, c := range []struct{ name, drop, want string }{
		{"view", `DROP VIEW core_api.group_members_public`, "dropped view group_members_public"},
		{"function", `DROP FUNCTION core_api.group_has_member(uuid, uuid)`, "dropped function core_api.group_has_member(uuid, uuid)"},
		{"audit function", `DROP FUNCTION core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text, jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea)`, "dropped function core_api.audit_append("},
	} {
		t.Run(c.name, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			const id = "zzg1"
			role := pluginiso.RoleName(id)
			if _, err := tx.Exec(ctx, `CREATE ROLE `+role); err != nil {
				t.Fatal(err)
			}
			pr15ePlugin(ctx, t, tx, id, []string{"group_members_public"}, map[string]any{"core_read": []string{"group_members_public"}})
			if err := pluginiso.ApplyCoreAPI(ctx, tx, id); err != nil {
				t.Fatal(err)
			}
			if err := pluginiso.VerifyCoreAPI(ctx, tx, id); err != nil {
				t.Fatalf("intact core_api must verify: %v", err)
			}
			if _, err := tx.Exec(ctx, c.drop); err != nil {
				t.Fatal(err)
			}
			err = pluginiso.VerifyCoreAPI(ctx, tx, id)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("verification must fail with %q, got %v", c.want, err)
			}
		})
	}
}
