package pluginiso_test

import (
	"context"
	"io/fs"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Review R-10. docs/en/COMPATIBILITY.md promises the upgrade from the schema at tag v1.0.0. This test starts from an older
// one, never released: tag v1.0.0 already holds the plugin migrations. The sets are cut from the embedded migrations
// by file name:
//
//	r10First = every file before 202612201000_plugins.sql: the schema before plugins existed
//	r10Mid   = every file before 202612281000_plugin_bootstrap_approval.sql: plugins, core_api and approvals as
//	           they were before the v2 approval changes
const (
	r10First = "202612201000"
	r10Mid   = "202612281000"
)

func r10Before(t *testing.T, limit string) fstest.MapFS {
	t.Helper()
	all := migrations.Core()
	entries, err := fs.ReadDir(all, ".")
	if err != nil {
		t.Fatal(err)
	}
	out := fstest.MapFS{}
	for _, e := range entries {
		if e.Name() >= limit {
			continue
		}
		b, err := fs.ReadFile(all, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = &fstest.MapFile{Data: b}
	}
	if len(out) == 0 || len(out) == len(entries) {
		t.Fatalf("migration cut %s selects %d of %d files", limit, len(out), len(entries))
	}
	return out
}

// TestR10_UpgradeFromFirstRelease: a database at the pre-plugin schema (r10First) holding users, groups and settings is migrated to the
// plugin/approval schema (plugin rows with approvals are added there), then to HEAD. Data, plugin approvals, grants and
// the privileges of the plugin roles survive unchanged; a second run is a no-op. Runs in its own database
// <test database>_r10up (dropped afterwards).
func TestR10_UpgradeFromFirstRelease(t *testing.T) {
	dsn := testdb.URL(t)
	ctx := context.Background()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	dbName := strings.TrimPrefix(u.Path, "/") + "_r10up"
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"zzr10_all", "zzr10_part", "zzr10_wait"}
	var roles []string
	for _, id := range ids {
		roles = append(roles, pluginiso.RoleName(id))
	}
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
		_ = admin.Close(c)
	})
	u.Path = "/" + dbName
	pool, err := db.Connect(ctx, u.String(), 3)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	// stage 1: the pre-plugin schema with user data
	if err := migrations.Up(ctx, sdb, "core", r10Before(t, r10First)); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO core.users (id, email, name, status, is_super_admin) VALUES
		('00000000-0000-4000-8000-0000000000a1', 'root@example.test', 'Root', 'active', true),
		('00000000-0000-4000-8000-0000000000a2', 'an@example.test', 'Nguyễn Văn An', 'active', false)`)
	exec(`INSERT INTO core.groups (id, name, description) VALUES ('00000000-0000-4000-8000-0000000000b1', 'Ops', 'operators')`)
	exec(`INSERT INTO core.group_members (group_id, user_id) VALUES ('00000000-0000-4000-8000-0000000000b1', '00000000-0000-4000-8000-0000000000a2')`)
	exec(`INSERT INTO core.system_settings (key, value) VALUES ('r10.setting', '{"v": 7}')`)

	// stage 2: the plugin schema with approvals in every situation
	if err := migrations.Up(ctx, sdb, "core", r10Before(t, r10Mid)); err != nil {
		t.Fatalf("pre-plugin -> plugin schema: %v", err)
	}
	every := []string{"users_directory", "groups_public", "group_members_public", "stats_logins_daily"}
	grant := func(id string, coreRead []string) {
		exec(`INSERT INTO core.plugin_grants (plugin_id, role_name, core_read, audit_actions, events_publish, jobs, notify, prefixes)
			VALUES ($1, $2, $3, ARRAY[$1 || '.a'], ARRAY[$1 || '.e'], ARRAY[$1 || '.j'], true, ARRAY[$1])`, id, pluginiso.RoleName(id), coreRead)
	}
	plugin := func(id, state string, enabled bool, approved string) {
		exec(`INSERT INTO core.plugins (id, enabled, state, state_reason, version_installed, approved_capabilities_hash, approved_capabilities)
			VALUES ($1, $2, $3, $4, '1.2.3', 'sha256v2:'||$1, $5::jsonb)`, id, enabled, state, "r10 "+state, approved)
	}
	grant("zzr10_all", every)
	plugin("zzr10_all", "active", true, `{"core_read": ["users_directory","groups_public","group_members_public","stats_logins_daily"], "jobs": ["zzr10_all.j"], "notify": true}`)
	grant("zzr10_part", every)
	plugin("zzr10_part", "active", false, `{"core_read": ["groups_public"]}`)
	grant("zzr10_wait", every)
	plugin("zzr10_wait", "pending_approval", true, `{"core_read": ["users_directory"]}`)
	for _, r := range roles {
		exec(`GRANT USAGE ON SCHEMA core_api TO ` + pgx.Identifier{r}.Sanitize())
	}
	exec(`SELECT core.plugin_core_api_apply()`)

	snapshot := func() (data, plug, grants, allowed []string) {
		t.Helper()
		lines := func(q string, args ...any) []string {
			rows, err := conn.Query(ctx, q, args...)
			if err != nil {
				t.Fatalf("%s: %v", q, err)
			}
			out, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			return out
		}
		data = lines(`SELECT 'user ' || id || ' ' || email || ' ' || name || ' ' || status || ' ' || is_super_admin FROM core.users
			UNION ALL SELECT 'group ' || id || ' ' || name || ' ' || description FROM core.groups
			UNION ALL SELECT 'member ' || group_id || ' ' || user_id FROM core.group_members
			UNION ALL SELECT 'setting ' || key || ' ' || value::text FROM core.system_settings WHERE key = 'r10.setting' ORDER BY 1`)
		plug = lines(`SELECT id || ' ' || enabled || ' ' || state || ' ' || state_reason || ' ' || version_installed || ' ' ||
			approved_capabilities_hash || ' ' || approved_capabilities::text FROM core.plugins WHERE id LIKE 'zzr10\_%' ORDER BY id`)
		grants = lines(`SELECT plugin_id || ' ' || role_name || ' ' || core_read::text || ' ' || audit_actions::text || ' ' ||
			events_publish::text || ' ' || jobs::text || ' ' || notify FROM core.plugin_grants WHERE plugin_id LIKE 'zzr10\_%' ORDER BY plugin_id`)
		for _, id := range ids {
			var a []string
			if err := conn.QueryRow(ctx, `SELECT core.plugin_core_api_allowed($1)`, id).Scan(&a); err != nil {
				t.Fatal(err)
			}
			slices.Sort(a)
			allowed = append(allowed, id+" "+strings.Join(a, ","))
		}
		return
	}
	data0, plug0, grants0, _ := snapshot()
	if len(data0) != 5 || len(plug0) != 3 || len(grants0) != 3 {
		t.Fatalf("seed: %d data, %d plugins, %d grants rows", len(data0), len(plug0), len(grants0))
	}
	privs0 := pr15eDump(ctx, t, conn.Conn(), roles)

	// stage 3: HEAD
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatalf("plugin schema -> HEAD: %v", err)
	}
	data1, plug1, grants1, allowed1 := snapshot()
	for _, c := range []struct {
		what         string
		before, post []string
	}{{"user data", data0, data1}, {"core.plugins rows (approvals)", plug0, plug1}, {"core.plugin_grants", grants0, grants1}} {
		if !slices.Equal(c.before, c.post) {
			t.Errorf("%s changed by the upgrade:\nbefore:\n%s\nafter:\n%s", c.what, strings.Join(c.before, "\n"), strings.Join(c.post, "\n"))
		}
	}
	// The grants of the plugin roles (views, functions by approval) are exactly what they were. PUBLIC on objects that
	// are new in a migration is not a role privilege and not compared.
	mine := func(lines []string) (out []string) {
		for _, l := range lines {
			if strings.Contains(l, "webkit_plugin_") {
				out = append(out, l)
			}
		}
		return
	}
	if a, b := mine(privs0), mine(pr15eDump(ctx, t, conn.Conn(), roles)); len(a) == 0 || !slices.Equal(a, b) {
		t.Errorf("plugin role privileges changed by the upgrade:\nbefore:\n%s\nafter:\n%s", strings.Join(a, "\n"), strings.Join(b, "\n"))
	}
	if len(allowed1[0]) == 0 || !strings.Contains(allowed1[0], "stats_logins_range") || !strings.Contains(allowed1[1], "groups_page") || strings.Contains(allowed1[1], "users_page") ||
		!strings.Contains(allowed1[2], "users_page") || strings.Contains(allowed1[2], "groups_page") {
		t.Errorf("approved functions are not what was stored: %v", allowed1)
	}
	// the migrations are applied once: a second run finds nothing to do
	var before, after int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM core.goose_db_version`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM core.goose_db_version`).Scan(&after); err != nil || before != after {
		t.Fatalf("second run changed the version table: %d -> %d (%v)", before, after, err)
	}

	// Rollback of the image (helm rollback re-runs the migrate Job of the OLDER build against the NEWER schema): the
	// older migration set finds the database ahead of it. It must neither fail nor change anything; goose down is not
	// part of the supported rollback (docs/en/runbook.md, section 2.0b).
	if err := migrations.Up(ctx, sdb, "core", r10Before(t, r10Mid)); err != nil {
		t.Fatalf("older build's migrate against the newer schema: %v", err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM core.goose_db_version`).Scan(&after); err != nil || before != after {
		t.Fatalf("older build's migrate changed the version table: %d -> %d (%v)", before, after, err)
	}
	data2, plug2, grants2, _ := snapshot()
	if !slices.Equal(data1, data2) || !slices.Equal(plug1, plug2) || !slices.Equal(grants1, grants2) {
		t.Fatal("older build's migrate changed data, approvals or grants")
	}
}
