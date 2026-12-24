package pluginiso_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
)

// reachable walks every value reachable from v (fields, exported or not, pointers, interfaces, slices, maps); funcs
// and closures are opaque, as they are to plugin code. visit returns false to stop descending.
func reachable(v reflect.Value, path string, seen map[uintptr]bool, visit func(path string, v reflect.Value) bool) {
	if !v.IsValid() {
		return
	}
	if !visit(path, v) {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() || seen[v.Pointer()] {
			return
		}
		seen[v.Pointer()] = true
		reachable(v.Elem(), path, seen, visit)
	case reflect.Interface:
		reachable(v.Elem(), path, seen, visit)
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			reachable(v.Field(i), path+"."+v.Type().Field(i).Name, seen, visit)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len() && i < 64; i++ {
			reachable(v.Index(i), path+"[]", seen, visit)
		}
	case reflect.Map:
		it := v.MapRange()
		for it.Next() {
			reachable(it.Value(), path+"{}", seen, visit)
		}
	}
}

// TestP_7_ReflectEscape is the review's PoC (TestPSR_ReflectEscape, C2) against the Deps a plugin now receives
// (Builder.BuildWith + Manager.Seal): there is no Core/DB/HMACKey to find. A full walk over every reachable value
// finds no pool other than the plugin's own, no audit or other core service, no key-sized []byte and no config.
func TestP_7_ReflectEscape(t *testing.T) {
	e := setup(t)
	m := plugins.New(plugins.Config{}, slog.Default())
	d := m.Seal(context.Background(), pid, e.deps, nil)

	// The PoC path: reflect.ValueOf(d.Audit).FieldByName("Core").Elem().Elem().FieldByName("DB" / "HMACKey").
	av := reflect.ValueOf(d.Audit)
	for av.Kind() == reflect.Interface || av.Kind() == reflect.Pointer {
		av = av.Elem()
	}
	if av.Kind() == reflect.Struct && av.FieldByName("Core").IsValid() {
		t.Fatal("ESCAPED: Deps.Audit still has a Core field")
	}
	if av.Kind() != reflect.Func {
		t.Fatalf("Deps.Audit is %s, want a closure-backed func", av.Kind())
	}

	own := e.deps.DB
	var bad []string
	reachable(reflect.ValueOf(d), "Deps", map[uintptr]bool{}, func(path string, v reflect.Value) bool {
		if v.Kind() == reflect.Pointer && !v.IsNil() {
			switch v.Type().String() {
			case "*pgxpool.Pool":
				if v.Pointer() != reflect.ValueOf(own).Pointer() {
					bad = append(bad, path+": a pool that is not the plugin's")
				}
				return false // the plugin's own pool: its config is its own login
			case "*http.Client":
				return true
			}
		}
		t := v.Type()
		if p := t.PkgPath(); strings.Contains(p, "/internal/core/") || strings.HasSuffix(p, "/platform/config") ||
			strings.HasSuffix(p, "/go/webkit") {
			bad = append(bad, path+": "+t.String())
			return false
		}
		if v.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8 && v.Len() >= 16 {
			bad = append(bad, path+": key-sized []byte")
		}
		return true
	})
	if len(bad) > 0 {
		t.Fatalf("plugin-reachable core handles:\n%s", strings.Join(bad, "\n"))
	}

	// The plugin's own pool still cannot lift the core: its guards can be SET, but the watchdog enforces them
	// (TestP_7_WatchdogTerminatesIdleTransaction), and it never reaches core tables.
	_, err := d.DB.Exec(context.Background(), `SELECT count(*) FROM core.users`)
	mustDenied(t, "plugin pool on core.users", err)
}

// pluginRoleRun runs fn on a connection of the plugin role used for migrations (MigrateAsPlugin) with a guard-free Up,
// i.e. what a migration that slipped past the static checks could do.
func pluginRoleRun(t *testing.T, e *env, id string, up func(ctx context.Context, sdb *sql.DB) error) error {
	t.Helper()
	pw, err := pluginiso.Password(id, "test", e.getenv)
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"0001_init.sql": {Data: []byte("-- +goose Up\nCREATE TABLE " + id + ".t (id int);\n")}}
	return pluginiso.MigrateAsPlugin(context.Background(), e.core, pluginiso.Grants{ID: id, PoolSize: 1}, pw, fsys,
		pluginiso.MigrateFuncs{EnsureVersionTable: migrations.EnsureVersionTable,
			Up: func(ctx context.Context, sdb *sql.DB, _ string, _ fs.FS) error { return up(ctx, sdb) }})
}

// TestP_7_MigrationsRunAsPluginRole (review C1): a plugin migration runs logged in as webkit_plugin_<id>. The PoC
// (DO $$ ... EXECUTE 'INSERT INTO core.role_bindings ...'; EXECUTE 'GRANT webkit_app TO ...' $$), RESET ROLE,
// SET ROLE and a trigger on core all fail at the database, even if the static guard were bypassed; the static guard
// rejects them first. After the run the role has no CREATE on its schema again.
func TestP_7_MigrationsRunAsPluginRole(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	const id = "p7mig"
	testdb.DropSchemas(t, e.core, id)
	var who string
	attacks := []string{
		`DO $$ BEGIN EXECUTE 'INSERT INTO core.role_bindings (id) VALUES (gen_random_uuid())'; END $$`,
		`DO $$ BEGIN EXECUTE 'GRANT webkit_app TO webkit_plugin_` + id + `'; END $$`,
		`DO $$ BEGIN EXECUTE format('ALTER TABLE %I.users ADD COLUMN x int', 'co' || 're'); END $$`,
		`CREATE TRIGGER x AFTER INSERT ON core.users FOR EACH ROW EXECUTE FUNCTION ` + id + `.f()`,
		`CREATE TABLE core.p7x (id int)`,
		`CREATE ROLE p7evil LOGIN SUPERUSER`,
		`SET ROLE webkit`,
		`SET SESSION AUTHORIZATION webkit`,
	}
	err := pluginRoleRun(t, e, id, func(ctx context.Context, sdb *sql.DB) error {
		if _, err := sdb.ExecContext(ctx, `CREATE FUNCTION `+id+`.f() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END'`); err != nil {
			return err
		}
		if _, err := sdb.ExecContext(ctx, `RESET ROLE`); err != nil {
			return err
		}
		if err := sdb.QueryRowContext(ctx, `SELECT current_user::text`).Scan(&who); err != nil {
			return err
		}
		if who != pluginiso.RoleName(id) {
			t.Errorf("after RESET ROLE the migration runs as %s", who)
		}
		for _, q := range attacks {
			if _, err := sdb.ExecContext(ctx, q); err == nil {
				t.Errorf("ESCAPED: migration statement succeeded as the plugin role: %s", q)
			}
		}
		_, err := sdb.ExecContext(ctx, `CREATE TABLE `+id+`.own (id int)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	var canCreate bool
	if err := e.core.QueryRow(ctx, `SELECT has_schema_privilege($1, $2, 'CREATE')`, pluginiso.RoleName(id), id).Scan(&canCreate); err != nil {
		t.Fatal(err)
	}
	if canCreate {
		t.Fatal("the plugin role kept CREATE on its schema after the migration")
	}
	var owner string
	if err := e.core.QueryRow(ctx, `SELECT tableowner FROM pg_tables WHERE schemaname = $1 AND tablename = 'own'`, id).Scan(&owner); err != nil || owner != pluginiso.RoleName(id) {
		t.Fatalf("own table owner %q %v", owner, err)
	}
	// The static guard (CheckPluginSchema, also run by UpPlugin) refuses every attack before anything runs.
	for _, q := range attacks {
		if err := migrations.CheckPluginSchema(id, fstest.MapFS{"1.sql": {Data: []byte("-- +goose Up\n" + q + ";\n")}}); err == nil {
			t.Errorf("static guard accepted: %s", q)
		}
	}
	// The real path end to end: a clean migration applies through UpPlugin as the plugin role.
	pw, _ := pluginiso.Password(id, "test", e.getenv)
	clean := fstest.MapFS{"0002_more.sql": {Data: []byte("-- +goose Up\nCREATE TABLE " + id + ".more (id int);\n" +
		"CREATE FUNCTION " + id + ".inc(i int) RETURNS int LANGUAGE sql IMMUTABLE AS 'SELECT i + 1';\n")}}
	if err := pluginiso.MigrateAsPlugin(ctx, e.core, pluginiso.Grants{ID: id, PoolSize: 1}, pw, clean,
		pluginiso.MigrateFuncs{EnsureVersionTable: migrations.EnsureVersionTable, Up: migrations.UpPlugin}); err != nil {
		t.Fatal(err)
	}
	if err := e.core.QueryRow(ctx, `SELECT pg_get_userbyid(relowner) FROM pg_class WHERE oid = $1::regclass`, id+".more").Scan(&owner); err != nil ||
		owner != pluginiso.RoleName(id) {
		t.Fatalf("migrated table owner %q %v", owner, err)
	}
	testdb.DropSchemas(t, e.core, id)
}

// TestP_7_PluginNeverHoldsChainHead (review H1): a plugin transaction that wrote an audit entry and then stays open
// does not lock the audit chain head; core audit writes proceed. The entry is chained by the core after the commit.
func TestP_7_PluginNeverHoldsChainHead(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tx, err := e.deps.DB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	target := uuid.New()
	if err := e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.create", TargetType: "item", TargetID: target,
		Changes: map[string]any{"name": "held"}}); err != nil {
		t.Fatal(err)
	}
	var locked bool
	if err := e.core.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_locks l JOIN pg_stat_activity a USING (pid)
		WHERE a.usename = $1 AND l.relation = 'core.audit_chain_head'::regclass)`, pluginiso.RoleName(pid)).Scan(&locked); err != nil {
		t.Fatal(err)
	}
	if locked {
		t.Fatal("the plugin transaction locks core.audit_chain_head")
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := pgx.BeginFunc(cctx, e.core, func(ctx pgx.Tx) error {
		return e.audit.InTx(cctx, ctx, module.AuditEntry{Action: "p2iso.item.note", TargetType: "core-side"})
	}); err != nil {
		t.Fatalf("core audit write blocked by an open plugin transaction: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	drain(t, e)
	var n int
	if err := e.core.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE target_id = $1 AND module = $2`, target, pid).Scan(&n); err != nil || n != 1 {
		t.Fatalf("queued entry not chained: %d %v", n, err)
	}
}

// TestP_7_WatchdogTerminatesIdleTransaction (review H1): a plugin that lifts its own guards (SET
// idle_in_transaction_session_timeout = 0, statement_timeout = 0) and sits in an open transaction is terminated by the
// core watchdog, counted and fed to the breaker.
func TestP_7_WatchdogTerminatesIdleTransaction(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	m := plugins.New(plugins.Config{}, slog.Default())
	m.SetDB(e.core)
	var killed []string
	wd := m.NewWatchdog(plugins.WatchdogConfig{IdleInTx: 300 * time.Millisecond, AdvisoryHold: 300 * time.Millisecond,
		OnTermination: func(p, reason string) { killed = append(killed, p+":"+reason) }})
	conn, err := e.deps.DB.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SET idle_in_transaction_session_timeout = 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SET statement_timeout = 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `SELECT count(*) FROM items`); err != nil {
		t.Fatal(err)
	}
	n := checkUntilTerminated(t, wd, &killed)
	if n < 1 || len(killed) == 0 || !strings.HasSuffix(killed[0], ":"+plugins.WatchdogIdleInTx) {
		t.Fatalf("watchdog: terminated %d %v", n, killed)
	}
	if _, err := conn.Exec(ctx, `SELECT 1`); err == nil {
		t.Fatal("the idle plugin session survived")
	}
	conn.Conn().Close(ctx)
}

// TestP_7_AdvisoryLocksAreNotAPluginTool (review H2): a plugin session either cannot take an advisory lock at all
// (EXECUTE revoked from PUBLIC when the migrate role is a superuser) or is terminated by the watchdog when it holds
// one past plugins.watchdog.advisory_hold.
func TestP_7_AdvisoryLocksAreNotAPluginTool(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	conn, err := e.deps.DB.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	_, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('webkit_plugins_state'))`)
	if err != nil {
		mustDenied(t, "pg_advisory_lock from a plugin role", err)
		return
	}
	m := plugins.New(plugins.Config{}, slog.Default())
	m.SetDB(e.core)
	now := time.Now() // the watchdog measures advisory holds with the manager's clock
	m.SetClock(func() time.Time { return now })
	var killed []string
	wd := m.NewWatchdog(plugins.WatchdogConfig{AdvisoryHold: 200 * time.Millisecond,
		OnTermination: func(p, reason string) { killed = append(killed, reason) }})
	if _, err := wd.Check(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(400 * time.Millisecond)
	if _, err := wd.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if len(killed) == 0 || killed[0] != plugins.WatchdogAdvisory {
		t.Fatalf("advisory lock holder not terminated: %v", killed)
	}
	conn.Conn().Close(ctx)
}

// TestP_7_ApprovedCapabilitiesBindTheDatabase (review H3): the database narrows the provisioned grants to the approved
// set in core.plugins: an unapproved core_read view returns no row, an unapproved job is refused.
func TestP_7_ApprovedCapabilitiesBindTheDatabase(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	newUser(t, e.core)
	t.Cleanup(func() { _, _ = e.core.Exec(context.Background(), `DELETE FROM core.plugins WHERE id = $1`, pid) })
	var before int
	if err := e.deps.DB.QueryRow(ctx, `SELECT count(*) FROM core_api.users_public`).Scan(&before); err != nil || before == 0 {
		t.Fatalf("users_public before (approved by the deploy): %d %v", before, err)
	}
	_, _ = e.core.Exec(ctx, `DELETE FROM core.plugins WHERE id = $1`, pid)
	if err := e.deps.DB.QueryRow(ctx, `SELECT count(*) FROM core_api.users_public`).Scan(&before); err != nil || before != 0 {
		t.Fatalf("A2: users_public without a core.plugins row: %d rows (%v), want none", before, err)
	}
	if _, err := e.core.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash,
		approved_capabilities) VALUES ($1, true, 'pending_approval', '1.0.0', 'sha256v2:old',
		'{"audit_actions":["p2iso.item.create","p2iso.item.note"],"events_publish":["p2iso.item.*"],"jobs":[],"core_read":[]}')`, pid); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := e.deps.DB.QueryRow(ctx, `SELECT count(*) FROM core_api.users_public`).Scan(&after); err != nil || after != 0 {
		t.Fatalf("unapproved users_public returned %d rows (%v)", after, err)
	}
	err := e.deps.Jobs.Enqueue(ctx, nil, module.EnqueueRequest{Name: pid + ".sync"})
	mustDenied(t, "unapproved job", err)
	if err := e.deps.Events.Publish(ctx, nil, pid+".item.created", nil); err != nil {
		t.Fatalf("approved event refused: %v", err)
	}
	// Go side: Users follows the effective core_read too.
	u := pluginiso.Users{Pool: e.deps.DB, Caps: func() []string { return nil }}
	if _, err := u.Get(ctx, uuid.New()); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("Users without approved core_read: %v", err)
	}
}

// TestP_7_PrefixesBelongToOnePlugin (review H4): a plugin whose resource is another plugin's id is not provisioned, and
// core_api refuses a caller whose prefixes overlap another plugin's.
func TestP_7_PrefixesBelongToOnePlugin(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	pw, _ := pluginiso.Password("p7thief", "test", e.getenv)
	_, _ = e.core.Exec(ctx, `DELETE FROM core.plugin_grants WHERE plugin_id = 'p7thief'`)
	err := pluginiso.Provision(ctx, e.core, pluginiso.Grants{ID: "p7thief", Resources: []string{pid}, Jobs: []string{pid + ".sync"}}, pw)
	if err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("thief provisioned: %v", err)
	}
	// A stale or hand-written overlapping row: the victim's calls are refused rather than shared.
	if _, err := e.core.Exec(ctx, `INSERT INTO core.plugin_grants (plugin_id, role_name, prefixes) VALUES ('p7thief', 'webkit_plugin_p7thief', ARRAY['p7thief', $1])`, pid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.core.Exec(context.Background(), `DELETE FROM core.plugin_grants WHERE plugin_id = 'p7thief'`)
	})
	err = e.deps.Events.Publish(ctx, nil, pid+".item.created", nil)
	mustDenied(t, "publish with an overlapping prefix", err)
}

// TestP_7_PluginCannotForgeActor (review Low): a plugin that puts another actor in ctx (module.WithActor) records the
// actor the core authenticated (actorctx), or the system actor when there is none.
func TestP_7_PluginCannotForgeActor(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	authUser, fake := newUser(t, e.core), uuid.New()
	write := func(c context.Context) uuid.UUID {
		id := uuid.New()
		if err := pgx.BeginFunc(ctx, e.deps.DB, func(tx pgx.Tx) error {
			return e.deps.Audit.InTx(c, tx, module.AuditEntry{Action: pid + ".item.create", TargetType: "item", TargetID: id,
				Changes: map[string]any{"name": "a"}})
		}); err != nil {
			t.Fatal(err)
		}
		drain(t, e)
		return id
	}
	actorOf := func(id uuid.UUID) (string, *uuid.UUID) {
		var typ string
		var a *uuid.UUID
		if err := e.core.QueryRow(ctx, `SELECT actor_type, actor_id FROM core.audit_events WHERE target_id = $1`, id).Scan(&typ, &a); err != nil {
			t.Fatal(err)
		}
		return typ, a
	}
	forged := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: fake, Super: true})
	if typ, a := actorOf(write(forged)); typ != "system" || a != nil {
		t.Fatalf("forged actor recorded: %s %v", typ, a)
	}
	authed := module.WithActor(actorctx.With(ctx, module.Actor{SubjectType: "user", ID: authUser}), module.Actor{SubjectType: "user", ID: fake})
	if typ, a := actorOf(write(authed)); typ != "user" || a == nil || *a != authUser {
		t.Fatalf("authenticated actor not recorded: %s %v", typ, a)
	}
}

var _ = (*pgxpool.Pool)(nil)
