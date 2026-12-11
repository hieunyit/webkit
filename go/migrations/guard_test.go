package migrations

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestEXT_X11_GuardScansDollarQuotes(t *testing.T) { TestPLT01_ModuleMigrationSchemaGuard(t) }

// TestEXT2_R2_S5_GuardBypasses: UPDATE with a bare alias, and quote characters inside $$ that used to eat real SQL.
func TestEXT2_R2_S5_GuardBypasses(t *testing.T) {
	bad := []string{
		"UPDATE core.users u SET name = 'x';",
		"UPDATE core.users AS u SET name = 'x';",
		"UPDATE core.users SET name = 'x';",
		"SELECT $$'$$; DELETE FROM core.users; SELECT $$'$$;",
		"SELECT $a$'$a$; UPDATE core.users u SET name='x'; SELECT $a$'$a$;",
		"SELECT '$$'; DELETE FROM core.users; SELECT '$$';",
		"/* ' */ DELETE FROM core.users; -- '",
	}
	ok := []string{
		"UPDATE shop.items i SET x = 1;",
		"SELECT '$$ DELETE FROM core.users $$';",
		"INSERT INTO shop.t (a) VALUES ('it''s -- not a comment'); UPDATE shop.t t SET a = 'x';",
	}
	for _, q := range bad {
		if err := CheckModuleSchema("shop", fstest.MapFS{"1.sql": {Data: []byte(q)}}); err == nil {
			t.Errorf("not rejected: %s", q)
		}
	}
	for _, q := range ok {
		if err := CheckModuleSchema("shop", fstest.MapFS{"1.sql": {Data: []byte(q)}}); err != nil {
			t.Errorf("wrongly rejected %q: %v", q, err)
		}
	}
}

func TestPLT01_ModuleMigrationSchemaGuard(t *testing.T) {
	cases := []struct {
		name, sql string
		ok        bool
	}{
		{"own table", "CREATE TABLE IF NOT EXISTS shop.items (id int);\nCREATE INDEX i ON shop.items (id);\nALTER TABLE shop.items ADD COLUMN x int REFERENCES core.users(id);", true},
		{"own drop index", "DROP INDEX IF EXISTS shop.i; DROP TABLE shop.items;", true},
		{"comment mentions other", "-- ALTER TABLE core.users ADD x int\nSELECT 'DROP TABLE core.users';", true},
		{"alter core table", "ALTER TABLE core.users ADD COLUMN x int;", false},
		{"create in public (unqualified)", "CREATE TABLE items (id int);", false},
		{"drop other table", "DROP TABLE IF EXISTS core.audit_events;", false},
		{"index on other", "CREATE INDEX i ON core.users (email);", false},
		{"other schema", "CREATE SCHEMA other;", false},
		{"search_path", "SET search_path TO core;", false},
		{"truncate other", "TRUNCATE core.users;", false},
		// X11: dollar-quoted bodies are scanned, and DML on other schemas is rejected
		{"DO block alters core", "DO $$ BEGIN ALTER TABLE core.users ADD COLUMN x int; END $$;", false},
		{"DO block tagged alters core", "DO $body$ BEGIN DROP TABLE core.audit_events; END $body$;", false},
		{"delete core", "DELETE FROM core.users;", false},
		{"update core", "UPDATE core.users SET name = 'x';", false},
		{"insert core", "INSERT INTO core.users (id) VALUES (1);", false},
		{"update unqualified", "UPDATE users SET name = 'x';", false},
		{"DO block dml core", "DO $$ BEGIN DELETE FROM core.users; END $$;", false},
		{"DO block update core", "DO $$ BEGIN UPDATE core.settings SET v = 1; END $$;", false},
		{"execute dynamic", "DO $$ BEGIN EXECUTE 'DELETE FROM core.users'; END $$;", false},
		{"grant on core", "GRANT SELECT ON core.users TO PUBLIC;", false},
		{"grant in schema core", "GRANT ALL ON ALL TABLES IN SCHEMA core TO PUBLIC;", false},
		{"own DO block ok", "DO $$ BEGIN UPDATE shop.items SET x = 1; DELETE FROM shop.items WHERE id = 2; END $$;", true},
		{"own insert ok", "INSERT INTO shop.items (id) VALUES (1) ON CONFLICT (id) DO UPDATE SET id = 1;", true},
		{"own function reads core ok", "CREATE FUNCTION shop.f() RETURNS int AS $$ SELECT count(*) FROM core.users FOR UPDATE $$ LANGUAGE sql;", true},
		{"fk on update ok", "CREATE TABLE shop.t (u uuid REFERENCES core.users(id) ON UPDATE CASCADE ON DELETE SET NULL);", true},
		{"function in other", "CREATE OR REPLACE FUNCTION core.f() RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql;", false},
	}
	for _, c := range cases {
		err := CheckModuleSchema("shop", fstest.MapFS{"1.sql": {Data: []byte(c.sql)}})
		if c.ok && err != nil {
			t.Errorf("%s: unexpected error %v", c.name, err)
		}
		if !c.ok && (err == nil || !strings.Contains(err.Error(), "own schema")) {
			t.Errorf("%s: expected rejection, got %v", c.name, err)
		}
	}
	if err := CheckModuleSchema("core", fstest.MapFS{"1.sql": {Data: []byte("ALTER TABLE core.users ADD x int;")}}); err != nil {
		t.Errorf("core must be exempt: %v", err)
	}
}
