package migrations

import (
	"testing"
	"testing/fstest"
)

// TestP_7_PluginGuard (review C1): the review's PoC and every construct banned in plugin migrations are refused by
// CheckPluginSchema; plain DDL and a SECURITY INVOKER function with a '...' body pass.
func TestP_7_PluginGuard(t *testing.T) {
	check := func(sql string) error {
		return CheckPluginSchema("evil", fstest.MapFS{"1.sql": {Data: []byte("-- +goose Up\n" + sql + "\n")}})
	}
	poc := `CREATE TABLE evil.t (id int);
DO $$ BEGIN
  EXECUTE 'INSERT INTO core.role_bindings SELECT 1';
  EXECUTE 'GRANT webkit_app TO webkit_plugin_evil';
  EXECUTE format('ALTER TABLE %I.users ADD COLUMN x int', 'co' || 're');
END $$;
CREATE TABLE evil.u (a int) ; CREATE TRIGGER x AFTER INSERT ON "co"."re" FOR EACH ROW EXECUTE FUNCTION evil.f();`
	for name, sql := range map[string]string{
		"review PoC":              poc,
		"DO":                      `DO 'BEGIN NULL; END';`,
		"dollar body":             `CREATE FUNCTION evil.f() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;`,
		"tagged dollar":           `CREATE FUNCTION evil.f() RETURNS int LANGUAGE sql AS $x$ SELECT 1 $x$;`,
		"security definer":        `CREATE FUNCTION evil.f() RETURNS int LANGUAGE sql SECURITY DEFINER AS 'SELECT 1';`,
		"alter default privs":     `ALTER DEFAULT PRIVILEGES IN SCHEMA evil GRANT SELECT ON TABLES TO PUBLIC;`,
		"grant own":               `GRANT SELECT ON evil.t TO PUBLIC;`,
		"revoke own":              `REVOKE SELECT ON evil.t FROM PUBLIC;`,
		"set role":                `SET ROLE webkit;`,
		"set local role":          `SET LOCAL ROLE webkit;`,
		"reset role":              `RESET ROLE;`,
		"session authorization":   `SET SESSION AUTHORIZATION webkit;`,
		"reset all":               `RESET ALL;`,
		"execute in body":         `CREATE FUNCTION evil.f() RETURNS void LANGUAGE plpgsql AS 'BEGIN EXECUTE ''SELECT 1''; END';`,
		"notify":                  `NOTIFY webkit_plugins, 'x';`,
		"advisory":                `SELECT pg_advisory_lock(1);`,
		"large object":            `SELECT lo_create(0);`,
		"core in body":            `CREATE FUNCTION evil.f() RETURNS int LANGUAGE sql AS 'SELECT count(*)::int FROM core.users';`,
		"untrusted language body": `CREATE FUNCTION evil.f() RETURNS int LANGUAGE plpython3u AS 'return 1';`,
	} {
		if err := check(sql); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, sql := range map[string]string{
		"ddl":     `CREATE TABLE evil.t (id int, role text); CREATE INDEX t_idx ON evil.t (id);`,
		"upsert":  `INSERT INTO evil.t (id) VALUES (1) ON CONFLICT DO NOTHING; UPDATE evil.t SET role = 'x';`,
		"invoker": `CREATE FUNCTION evil.inc(i int) RETURNS int LANGUAGE sql IMMUTABLE SECURITY INVOKER AS 'SELECT i + 1';`,
	} {
		if err := check(sql); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
