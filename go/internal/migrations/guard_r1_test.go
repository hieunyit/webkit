package migrations

import (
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
