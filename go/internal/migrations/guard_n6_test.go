package migrations

import (
	"strings"
	"testing"
)

// EXT4 #3: every element of an object list and the ON target of TRIGGER/RULE/POLICY statements is checked.
func TestN6_3_GuardObjectListsAndOnTargets(t *testing.T) {
	bad := map[string]string{
		"drop table list":             "DROP TABLE shop.a, other.b;",
		"drop table list if exists":   "DROP TABLE IF EXISTS shop.a, core.users CASCADE;",
		"drop view list":              "DROP VIEW shop.v, public.w;",
		"drop matview list":           "DROP MATERIALIZED VIEW shop.v, other.w;",
		"drop sequence list":          "DROP SEQUENCE shop.s, other.s;",
		"drop index list":             "DROP INDEX CONCURRENTLY IF EXISTS shop.i, other.j;",
		"drop index unqualified":      "DROP INDEX i;",
		"drop type list":              "DROP TYPE shop.t, other.t;",
		"drop function list":          "DROP FUNCTION shop.f(int, text), other.g();",
		"drop in DO body":             "DO $$ BEGIN DROP TABLE shop.a, other.b; END $$;",
		"truncate list":               "TRUNCATE shop.a, other.b;",
		"truncate only list":          "TRUNCATE TABLE ONLY shop.a, ONLY other.b RESTART IDENTITY;",
		"lock list":                   "LOCK TABLE shop.a, other.b IN ACCESS EXCLUSIVE MODE;",
		"grant list":                  "GRANT SELECT ON shop.t, other.u TO webkit_app;",
		"revoke list":                 "REVOKE ALL ON TABLE shop.t, public.u FROM PUBLIC;",
		"drop trigger on other":       "DROP TRIGGER t ON other.tbl;",
		"drop trigger if exists":      "DROP TRIGGER IF EXISTS t ON other.tbl CASCADE;",
		"drop trigger unqualified":    "DROP TRIGGER t ON tbl;",
		"alter trigger on other":      "ALTER TRIGGER t ON other.tbl RENAME TO x;",
		"alter policy on other":       "ALTER POLICY p ON other.tbl RENAME TO x;",
		"drop policy on other":        "DROP POLICY IF EXISTS p ON other.tbl;",
		"comment on table other":      "COMMENT ON TABLE other.t IS 'x';",
		"comment on matview other":    "COMMENT ON MATERIALIZED VIEW other.v IS 'x';",
		"comment on trigger other":    "COMMENT ON TRIGGER t ON other.tbl IS 'x';",
		"comment on constraint other": "COMMENT ON CONSTRAINT c ON other.tbl IS 'x';",
		"comment on column other":     "COMMENT ON COLUMN other.t.c IS 'x';",
		"comment on column unqual":    "COMMENT ON COLUMN t.c IS 'x';",
	}
	for name, q := range bad {
		if err := guardShop(q); err == nil || !strings.Contains(err.Error(), "own schema") {
			t.Errorf("%s: not rejected (%v): %s", name, err, q)
		}
	}
	ok := map[string]string{
		"drop table list own":      "DROP TABLE IF EXISTS shop.a, shop.b CASCADE;",
		"drop function list own":   "DROP FUNCTION IF EXISTS shop.f(int, text), shop.g();",
		"drop index list own":      "DROP INDEX IF EXISTS shop.i, shop.j;",
		"truncate list own":        "TRUNCATE shop.a, ONLY shop.b * RESTART IDENTITY CASCADE;",
		"lock own":                 "LOCK TABLE shop.a, shop.b IN SHARE MODE;",
		"grant list own":           "GRANT SELECT, INSERT ON TABLE shop.t, shop.u TO webkit_app;",
		"drop trigger own":         "DROP TRIGGER IF EXISTS t ON shop.tbl;",
		"alter trigger own":        "ALTER TRIGGER t ON shop.tbl RENAME TO x;",
		"drop policy own":          "DROP POLICY p ON shop.tbl;",
		"comment on own":           "COMMENT ON TABLE shop.t IS 'x'; COMMENT ON COLUMN shop.t.c IS 'y'; COMMENT ON INDEX shop.i IS 'z';",
		"comment on trigger own":   "COMMENT ON TRIGGER t ON shop.tbl IS 'x'; COMMENT ON CONSTRAINT c ON shop.tbl IS 'y';",
		"comment on function own":  "COMMENT ON FUNCTION shop.f(int) IS 'x';",
		"columns named like kinds": "ALTER TABLE shop.t DROP type, DROP COLUMN view; CREATE TABLE shop.u (lock int, comment text);",
	}
	for name, q := range ok {
		if err := guardShop(q); err != nil {
			t.Errorf("%s: wrongly rejected: %v", name, err)
		}
	}
}
