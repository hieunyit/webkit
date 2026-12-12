package migrations

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func guardShop(q string) error {
	return CheckModuleSchema("shop", fstest.MapFS{"1.sql": {Data: []byte(q)}})
}

// TestEXT3_R2S5_GuardBypasses: every bypass from the second external review is rejected.
func TestEXT3_R2S5_GuardBypasses(t *testing.T) {
	bad := map[string]string{
		"a dollar tag with digits":      "SELECT $a1$'$a1$; UPDATE core.users SET is_super_admin=true; SELECT $a1$'$a1$;",
		"a dollar tag non-ascii":        "SELECT $ä1$'$ä1$; UPDATE core.users SET is_super_admin=true; SELECT $ä1$'$ä1$;",
		"b E-string backslash quote":    `SELECT E'\''; UPDATE core.users SET is_super_admin=true; SELECT 'x';`,
		"b e-string lower":              `SELECT e'\\\''; DELETE FROM core.users; SELECT 'x';`,
		"c update star":                 "UPDATE core.users * SET is_super_admin = true;",
		"c update only alias":           "UPDATE ONLY core.users AS u SET is_super_admin = true;",
		"c update star other schema":    "UPDATE public.t * SET a = 1;",
		"d DO single-quoted body":       "DO 'BEGIN UPDATE core.users SET is_super_admin = true; END';",
		"d DO E-string hex escaped":     `DO E'BEGIN UPDATE \x63ore.users SET is_super_admin = true; END';`,
		"d DO string continuation":      "DO 'BEGIN UPDATE co'\n're.users SET is_super_admin = true; END';",
		"d function single-quoted body": "CREATE FUNCTION shop.f() RETURNS void AS 'UPDATE core.users SET is_super_admin = true' LANGUAGE sql;",
		"d function body nested quote":  "CREATE FUNCTION shop.f() RETURNS void AS 'BEGIN PERFORM ''x''; DELETE FROM core.users; END' LANGUAGE plpgsql;",
		"d DO body calling core func":   "DO $$ BEGIN PERFORM core.grant_super('x'); END $$;",
		"e create rule":                 "CREATE RULE r AS ON INSERT TO core.audit_events DO INSTEAD NOTHING;",
		"e create rule own table":       "CREATE OR REPLACE RULE r AS ON INSERT TO shop.t DO INSTEAD NOTHING;",
		"f policy on core":              "CREATE POLICY p ON core.users USING (true);",
		"f policy on public":            "CREATE POLICY p ON public.t USING (true);",
		"g drop owned":                  "DROP OWNED BY CURRENT_USER;",
		"g reassign owned":              "REASSIGN OWNED BY a TO b;",
		"g create role":                 "CREATE ROLE evil SUPERUSER LOGIN;",
		"g alter role":                  "ALTER ROLE webkit SUPERUSER;",
		"g alter user":                  "ALTER USER webkit SET search_path = core;",
		"g grant role":                  "GRANT webkit_admin TO evil;",
		"g grant on core":               "GRANT ALL ON core.users TO PUBLIC;",
		"g revoke on schema core":       "REVOKE ALL ON SCHEMA core FROM webkit_app;",
		"g publication":                 "CREATE PUBLICATION p FOR TABLE core.users;",
		"g publication all":             "CREATE PUBLICATION p FOR ALL TABLES;",
		"g lock core":                   "LOCK TABLE core.users IN ACCESS EXCLUSIVE MODE;",
		"g trigger on core":             "CREATE TRIGGER t BEFORE UPDATE ON core.users FOR EACH ROW EXECUTE FUNCTION shop.f();",
		"g constraint trigger on core":  "CREATE CONSTRAINT TRIGGER t AFTER UPDATE ON core.users FOR EACH ROW EXECUTE FUNCTION shop.f();",
		"g set role":                    "SET ROLE postgres;",
		"g set local role":              "SET LOCAL ROLE postgres;",
		"g set session authorization":   "SET SESSION AUTHORIZATION postgres;",
		"g session_replication_role":    "SET session_replication_role = replica; DELETE FROM shop.t;",
		"g set_config":                  "SELECT set_config('role', 'postgres', false);",
		"g pg_catalog set_config":       "SELECT pg_catalog.set_config('search_path', 'core', true);",
		"g query_to_xml":                "SELECT query_to_xml('UPDATE core.users SET is_super_admin = true RETURNING 1', false, false, '');",
		"g copy to core":                "COPY core.users FROM '/tmp/x';",
		"g copy own":                    "COPY shop.t TO PROGRAM 'id';",
		"g alter default privileges":    "ALTER DEFAULT PRIVILEGES IN SCHEMA shop GRANT ALL ON TABLES TO PUBLIC;",
		"g alter system":                "ALTER SYSTEM SET log_statement = 'none';",
		"g untrusted language":          "CREATE FUNCTION shop.f() RETURNS int AS $$ import os $$ LANGUAGE plpython3u;",
		"g DO language":                 "DO LANGUAGE plperlu $$ system('id') $$;",
		"g set schema core":             "ALTER TABLE shop.t SET SCHEMA core;",
		"quoted identifiers":            `UPDATE "core"."users" SET is_super_admin = true;`,
		"comment between":               "UPDATE core/**/./* x */users SET is_super_admin = true;",
		"upper case":                    "UPDATE CORE . USERS SET is_super_admin = true;",
		"nested comment":                "/* /* */ ' */ UPDATE core.users SET is_super_admin = true; -- '",
		"unicode identifier":            `UPDATE U&"\0063ore".users SET is_super_admin = true;`,
		"select into core":              "SELECT * INTO core.x FROM shop.t;",
		"call core proc":                "CALL core.p();",
		"read core function":            "SELECT * FROM core.f();",
		"truncate core":                 "TRUNCATE ONLY core.users;",
		"cte update core":               "WITH x AS (UPDATE core.users SET name = 'a' RETURNING 1) SELECT 1;",
		"unterminated string":           "SELECT 'abc; UPDATE core.users SET a = 1;",
		"unterminated dollar":           "SELECT $x$ abc",
		"setval core":                   "SELECT setval('core.audit_seq', 1);",
		"comment on core":               "COMMENT ON TABLE core.users IS 'x';",
		"inherit core":                  "CREATE TABLE shop.t () INHERITS (core.users);",
		"db qualified":                  "UPDATE webkit.core.users SET a = 1;",
	}
	for name, q := range bad {
		if err := guardShop(q); err == nil || !strings.Contains(err.Error(), "own schema") {
			t.Errorf("%s: not rejected (%v): %s", name, err, q)
		}
	}
	ok := map[string]string{
		"fk to core":               "ALTER TABLE shop.t ADD CONSTRAINT t_fk FOREIGN KEY (u) REFERENCES core.users (id) ON DELETE CASCADE;",
		"read core in view":        "CREATE VIEW shop.v AS SELECT u.id FROM core.users u JOIN core.groups g ON true;",
		"update own from core":     "UPDATE shop.t SET owner = u.id FROM core.users u WHERE u.email = shop.t.email;",
		"plpgsql own":              "CREATE OR REPLACE FUNCTION shop.f() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.updated_at := now(); RAISE NOTICE 'it''s %', NEW.id; RETURN NEW; END $$;",
		"plpgsql own string body":  "CREATE FUNCTION shop.g(a text DEFAULT 'x') RETURNS int AS 'SELECT 1' LANGUAGE 'sql';",
		"DO own":                   "DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'x') THEN ALTER TABLE shop.t ADD CONSTRAINT x CHECK (a > 0); END IF; END $$;",
		"string mentions core":     "INSERT INTO shop.t (note) VALUES ('UPDATE core.users SET x = 1'), (E'it\\'s');",
		"column named role":        "CREATE TABLE shop.members (id int, role text, language text); UPDATE shop.members SET role = 'admin';",
		"on conflict":              "INSERT INTO shop.t (id, role) VALUES (1, 'a') ON CONFLICT (id) DO UPDATE SET role = EXCLUDED.role;",
		"params and idents with $": "CREATE TABLE shop.a$b (id int); PREPARE p AS SELECT $1::int;",
		"policy own":               "CREATE POLICY p ON shop.t USING (owner = current_user);",
		"grant own":                "GRANT SELECT ON shop.t TO webkit_app WITH GRANT OPTION;",
		"create schema own":        "CREATE SCHEMA IF NOT EXISTS shop;",
		"set lock timeout":         "SET LOCAL lock_timeout = '5s'; ALTER TABLE shop.t ALTER COLUMN a SET DEFAULT 1, ALTER COLUMN b DROP DEFAULT;",
	}
	for name, q := range ok {
		if err := guardShop(q); err != nil {
			t.Errorf("%s: wrongly rejected: %v", name, err)
		}
	}
}

// TestEXT3_R2S5_InventoryMigrationsPass: the example module's real migrations stay accepted.
func TestEXT3_R2S5_InventoryMigrationsPass(t *testing.T) {
	inv := fstest.MapFS{}
	for _, name := range []string{"202612100001_init.sql", "202612110001_resources_v2.sql", "202612111351_resources_sort_indexes.sql"} {
		b, err := readRepoFile("../../../plugins/inventory/backend/migrations/" + name)
		if err != nil {
			t.Skip("examples not available:", err)
		}
		inv[name] = &fstest.MapFile{Data: b}
	}
	if err := CheckModuleSchema("inventory", inv); err != nil {
		t.Fatal(err)
	}
}

func readRepoFile(p string) ([]byte, error) { return os.ReadFile(p) }
