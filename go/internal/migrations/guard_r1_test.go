package migrations

import (
	"strings"
	"testing"
	"testing/fstest"
)

// TestR_1_PluginGuardReferencesAndAPI: a plugin migration may declare exactly REFERENCES core.users(id) /
// core.groups(id) with ON DELETE CASCADE or SET NULL, and create objects in <id>_api (plugin-contract §R.4);
// everything else on core stays refused, and another plugin's <x>_api is not its own.
func TestR_1_PluginGuardReferencesAndAPI(t *testing.T) {
	check := func(sql string) error {
		return CheckPluginSchema("inv", fstest.MapFS{"1.sql": {Data: []byte("-- +goose Up\n" + sql + "\n")}})
	}
	for _, sql := range []string{
		`CREATE TABLE inv.t (id uuid PRIMARY KEY, owner uuid REFERENCES core.users(id) ON DELETE SET NULL);`,
		`CREATE TABLE inv.t (id uuid PRIMARY KEY, g uuid NOT NULL REFERENCES core.groups (id) ON DELETE CASCADE, n int);`,
		`ALTER TABLE inv.t ADD CONSTRAINT t_owner_fk FOREIGN KEY (owner) REFERENCES core.users(id) ON UPDATE NO ACTION ON DELETE CASCADE;`,
		`CREATE VIEW inv_api.summary AS SELECT count(*) AS n FROM inv.t;`,
		`CREATE VIEW "inv_api".summary AS SELECT 1 AS n;`,
	} {
		if err := check(sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		`CREATE TABLE inv.t (owner uuid REFERENCES core.users(id));`,
		`CREATE TABLE inv.t (owner uuid REFERENCES core.users(id) ON DELETE RESTRICT);`,
		`CREATE TABLE inv.t (owner text REFERENCES core.users(email) ON DELETE CASCADE);`,
		`CREATE TABLE inv.t (r uuid REFERENCES core.roles(id) ON DELETE CASCADE);`,
		`CREATE TABLE inv.t (owner uuid REFERENCES core.users(id) ON DELETE CASCADE); CREATE VIEW inv.v AS SELECT * FROM core.users;`,
		`CREATE TABLE inv.t (owner uuid REFERENCES core_api.users_public(id) ON DELETE CASCADE);`,
		`CREATE VIEW other_api.summary AS SELECT 1 AS n;`,
		`CREATE TABLE inv_api2.t (id int);`,
	} {
		if err := check(sql); err == nil {
			t.Errorf("%s: accepted", sql)
		}
	}
}

// TestR_1_PluginGuardForeignKeysNeverBlockCore (R-H2; PoC psr3_guard_test.go of the wave R review): a plugin foreign
// key that would make a delete of a core group fail is refused before the migration runs.
func TestR_1_PluginGuardForeignKeysNeverBlockCore(t *testing.T) {
	check := func(files ...string) error {
		m := fstest.MapFS{}
		for i, f := range files {
			m["0000"+string(rune('1'+i))+"_x.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\n" + f + "\n")}
		}
		return CheckPluginSchema("evx", m)
	}
	const a = `CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid REFERENCES core.groups(id) ON DELETE CASCADE);`
	for name, files := range map[string][]string{
		"notnull_setnull":       {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL);`},
		"notnull_after":         {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid REFERENCES core.groups(id) ON DELETE SET NULL NOT NULL);`},
		"setnull_primary_key":   {`CREATE TABLE evx.a (g uuid PRIMARY KEY REFERENCES core.groups(id) ON DELETE SET NULL);`},
		"setnull_table_pk":      {`CREATE TABLE evx.a (g uuid REFERENCES core.groups(id) ON DELETE SET NULL, n int, PRIMARY KEY (g, n));`},
		"check":                 {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid REFERENCES core.groups(id) ON DELETE SET NULL CHECK (g IS NOT NULL));`},
		"table_check":           {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid, CONSTRAINT c CHECK (g IS NOT NULL), FOREIGN KEY (g) REFERENCES core.groups(id) ON DELETE SET NULL);`},
		"later_set_not_null":    {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid REFERENCES core.groups(id) ON DELETE SET NULL);`, `ALTER TABLE evx.a ALTER COLUMN g SET NOT NULL;`},
		"added_column_not_null": {`CREATE TABLE evx.a (id uuid PRIMARY KEY);`, `ALTER TABLE evx.a ADD COLUMN g uuid NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL;`},
		"chained_default":       {a + ` CREATE TABLE evx.b (id uuid PRIMARY KEY, a uuid NOT NULL REFERENCES evx.a(id));`},
		"chained_unqualified":   {a, `CREATE TABLE evx.b (id uuid PRIMARY KEY, a uuid REFERENCES evx.a);`},
		"chained_restrict":      {a, `CREATE TABLE evx.b (id uuid PRIMARY KEY, a uuid REFERENCES evx.a(id) ON DELETE RESTRICT);`},
		"chained_two_levels": {a, `CREATE TABLE evx.b (id uuid PRIMARY KEY, a uuid REFERENCES evx.a(id) ON DELETE CASCADE);
CREATE TABLE evx.c (b uuid, CONSTRAINT x FOREIGN KEY (b) REFERENCES evx.b(id) ON DELETE NO ACTION);`},
		"chained_setnull_notnull": {a, `CREATE TABLE evx.b (a uuid NOT NULL REFERENCES evx.a(id) ON DELETE SET NULL);`},
		"self_reference":          {`CREATE TABLE evx.a (id uuid PRIMARY KEY, parent uuid REFERENCES evx.a(id), g uuid REFERENCES core.groups(id) ON DELETE CASCADE);`},
		"trigger_procedure": {a + `
CREATE FUNCTION evx.f() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''no''; END';
CREATE TRIGGER t BEFORE DELETE ON evx.a FOR EACH ROW EXECUTE PROCEDURE evx.f();`},
		"dropped_other_check": {`CREATE TABLE evx.a (id uuid PRIMARY KEY, n int CHECK (n > 0), g uuid CHECK (g IS NOT NULL) REFERENCES core.groups(id) ON DELETE SET NULL);`,
			`ALTER TABLE evx.a DROP CONSTRAINT a_n_check;`},
		"dropped_other_fk": {a, `CREATE TABLE evx.b (a uuid REFERENCES evx.a(id), x uuid REFERENCES evx.a(id) ON DELETE CASCADE);`,
			`ALTER TABLE evx.b DROP CONSTRAINT b_x_fkey;`},
		"dropped_pk_stays_not_null": {`CREATE TABLE evx.a (g uuid PRIMARY KEY REFERENCES core.groups(id) ON DELETE SET NULL);`,
			`ALTER TABLE evx.a DROP CONSTRAINT a_pkey;`},
		"recreated_table": {a, `CREATE TABLE evx.b (id int);`, `DROP TABLE evx.b;`, `CREATE TABLE evx.b (a uuid REFERENCES evx.a(id));`},
		"rule":            {a + ` CREATE RULE r AS ON DELETE TO evx.a DO INSTEAD NOTHING;`},
	} {
		if err := check(files...); err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(name, "trigger") && name != "rule" && !strings.Contains(err.Error(), "block a delete in the core") {
			t.Errorf("%s: refused for another reason: %v", name, err)
		}
	}
	for name, files := range map[string][]string{
		"cascade_notnull":     {`CREATE TABLE evx.a (id uuid PRIMARY KEY, n int CHECK (n > 0), g uuid NOT NULL REFERENCES core.groups(id) ON DELETE CASCADE);`},
		"setnull_other_check": {`CREATE TABLE evx.a (id uuid PRIMARY KEY, n int NOT NULL CHECK (n > 0), g uuid REFERENCES core.groups(id) ON DELETE SET NULL);`},
		"chain_cascade":       {a, `CREATE TABLE evx.b (a uuid NOT NULL REFERENCES evx.a(id) ON DELETE CASCADE, a2 uuid REFERENCES evx.a(id) ON DELETE SET NULL);`},
		"unreached":           {a, `CREATE TABLE evx.x (id uuid PRIMARY KEY); CREATE TABLE evx.y (x uuid NOT NULL REFERENCES evx.x(id));`},
		// SET NULL keeps the row: what references it is not reached
		"setnull_stops": {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid REFERENCES core.groups(id) ON DELETE SET NULL);
CREATE TABLE evx.b (a uuid NOT NULL REFERENCES evx.a(id));`},
		"fixed_later": {`CREATE TABLE evx.b0 (id uuid PRIMARY KEY, a uuid); ` + a, `CREATE TABLE evx.b (a uuid REFERENCES evx.a(id));`,
			`ALTER TABLE evx.b DROP CONSTRAINT b_a_fkey, ADD FOREIGN KEY (a) REFERENCES evx.a(id) ON DELETE CASCADE;`},
		"dropped_named_fk": {a, `CREATE TABLE evx.b (a uuid CONSTRAINT bad REFERENCES evx.a(id));`, `ALTER TABLE evx.b DROP CONSTRAINT IF EXISTS bad;`},
		"dropped_numbered_fk": {a, `CREATE TABLE evx.b (a uuid REFERENCES evx.a(id) ON DELETE CASCADE, FOREIGN KEY (a) REFERENCES evx.a(id));`,
			`ALTER TABLE evx.b DROP CONSTRAINT b_a_fkey1;`},
		"dropped_check": {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid CHECK (g IS NOT NULL) REFERENCES core.groups(id) ON DELETE SET NULL);`,
			`ALTER TABLE evx.a DROP CONSTRAINT a_g_check;`},
		"dropped_not_null": {`CREATE TABLE evx.a (id uuid PRIMARY KEY, g uuid NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL);`,
			`ALTER TABLE evx.a ALTER COLUMN g DROP NOT NULL;`},
		"dropped_column":  {a, `CREATE TABLE evx.b (id int, a uuid REFERENCES evx.a(id));`, `ALTER TABLE evx.b DROP COLUMN a;`},
		"dropped_tables":  {a, `CREATE TABLE evx.b (a uuid REFERENCES evx.a(id)); CREATE TABLE evx.c (a uuid REFERENCES evx.a(id));`, `DROP TABLE IF EXISTS evx.b, evx.c CASCADE;`},
		"recreated_fixed": {a, `CREATE TABLE evx.b (a uuid REFERENCES evx.a(id));`, `DROP TABLE evx.b;`, `CREATE TABLE evx.b (a uuid REFERENCES evx.a(id) ON DELETE CASCADE);`},
	} {
		if err := check(files...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// a Down section does not excuse the Up one
	if err := check(a + " CREATE TABLE evx.b (a uuid REFERENCES evx.a(id));\n-- +goose Down\nDROP TABLE evx.b;"); err == nil {
		t.Error("the Down section hid a blocking foreign key")
	}
}

// TestR_1_PluginGuardLabelsAndQuotedFunctions (external review #7, 3.4): a PL/pgSQL label in front of a statement and a
// quoted function name do not hide NOTIFY, DO, RESET ROLE, pg_notify(), advisory locks or large objects.
func TestR_1_PluginGuardLabelsAndQuotedFunctions(t *testing.T) {
	check := func(sql string) error {
		return CheckPluginSchema("inv", fstest.MapFS{"1.sql": {Data: []byte("-- +goose Up\n" + sql + "\n")}})
	}
	body := func(stmt string) string {
		return "CREATE FUNCTION inv.f() RETURNS void LANGUAGE plpgsql AS 'BEGIN " + strings.ReplaceAll(stmt, "'", "''") + " END';"
	}
	for _, sql := range []string{
		body(`<<lbl>> NOTIFY webkit_plugins, 'x';`), body(`<< "L b" >> /* c */ NOTIFY webkit_plugins;`), body(`<<a>> LISTEN webkit_plugins;`),
		body(`<<a>> UNLISTEN *;`), body(`<<a>> RESET ROLE;`),
		body(`PERFORM pg_catalog."pg_notify"('webkit_plugins', 'x');`), body(`PERFORM "pg_notify"('webkit_plugins', 'x');`),
		body(`PERFORM pg_catalog."pg_advisory_lock"(1);`), body(`PERFORM "pg_try_advisory_xact_lock" (1);`), body(`PERFORM "lo_create"(0);`),
		`CREATE VIEW inv.v AS SELECT pg_catalog."pg_advisory_lock"(1);`,
	} {
		if err := check(sql); err == nil {
			t.Errorf("accepted: %s", sql)
		}
	}
	for _, sql := range []string{
		body(`<<lbl>> LOOP EXIT lbl; END LOOP;`), `CREATE TABLE inv.t ("notify" int, "pg_notify" int, n int CHECK (n >> 1 > 0));`,
	} {
		if err := check(sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
}
