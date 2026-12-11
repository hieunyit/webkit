package migrations

import (
	"strings"
	"testing"
	"testing/fstest"
)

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
