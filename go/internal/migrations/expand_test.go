package migrations

import (
	"io/fs"
	"os"
	"strings"
	"testing"
)

const (
	expandCutoff        = "202612290505" // newest version that may be in the baseline
	expandBaselineFiles = 64
)

func expandBaseline(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile("expand_baseline.txt")
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			m[line] = true
		}
	}
	return m
}

// Every core migration outside the baseline must be expand-only. Membership is by file name, not by version number:
// goose applies out-of-order versions, so a new file with an old timestamp must not escape the check.
func TestExpandOnlyCoreMigrations(t *testing.T) {
	baseline := expandBaseline(t)
	names, err := fs.Glob(Core(), "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("core migrations: %d files, %v", len(names), err)
	}
	for _, n := range names {
		if baseline[n] {
			continue
		}
		b, err := fs.ReadFile(Core(), n)
		if err != nil {
			t.Fatal(err)
		}
		r, err := checkExpandOnly(string(b))
		if err != nil {
			t.Errorf("core/%s: %v", n, err)
		}
		for _, w := range r.Warnings {
			t.Logf("core/%s: warning: %s", n, w)
		}
		for _, v := range r.Violations {
			t.Errorf("core/%s: %s. The previous release must keep working on this schema; if this is deliberate, "+
				"make the first line %q (docs/en/runbook.md 2.0b)", n, v, exceptionMarker+" <reason>")
		}
	}
}

func TestExpandBaselineFrozen(t *testing.T) {
	baseline := expandBaseline(t)
	if len(baseline) != expandBaselineFiles {
		t.Errorf("expand_baseline.txt has %d files, want %d: the baseline is frozen", len(baseline), expandBaselineFiles)
	}
	for n := range baseline {
		if v, _, _ := strings.Cut(n, "_"); v > expandCutoff {
			t.Errorf("%s is newer than %s and may not be in the baseline", n, expandCutoff)
		}
		if _, err := fs.Stat(Core(), n); err != nil {
			t.Errorf("baseline names a missing migration: %v", err)
		}
	}
}

func TestExpandOnlyRules(t *testing.T) {
	up := func(sql string) string {
		return "-- +goose Up\n" + sql + "\n-- +goose Down\nDROP TABLE core.x;\n"
	}
	for _, c := range []struct {
		sql  string
		want string // substring of the violation; "" = allowed
	}{
		{"DROP TABLE core.x;", "DROP TABLE core.x"},
		{"drop table if exists core.x cascade;", "DROP TABLE core.x"},
		{"DROP SCHEMA core CASCADE;", "DROP SCHEMA core"},
		{"ALTER TABLE core.x DROP COLUMN y;", "DROP COLUMN y"},
		{"ALTER TABLE core.x DROP y;", "DROP COLUMN y"},
		{"ALTER TABLE IF EXISTS ONLY core.x ADD z int, DROP COLUMN IF EXISTS y;", "DROP COLUMN y"},
		{`ALTER TABLE core.x DROP COLUMN "type";`, "DROP COLUMN type"},
		{"ALTER TABLE core.x DROP CONSTRAINT IF EXISTS c;", "DROP CONSTRAINT c"},
		{"ALTER TABLE core.x RENAME TO y;", "RENAME"},
		{"ALTER TABLE core.x RENAME COLUMN a TO b;", "RENAME"},
		{"ALTER TABLE core.x RENAME a TO b;", "RENAME"},
		{"ALTER TABLE core.x SET SCHEMA other;", "SET SCHEMA"},
		{"ALTER VIEW core_api.v RENAME COLUMN a TO b;", "RENAME"},
		{"ALTER TABLE core.x ALTER COLUMN y TYPE bigint;", "TYPE"},
		{"ALTER TABLE core.x ALTER y SET DATA TYPE text USING y::text;", "TYPE"},
		{"ALTER TABLE core.x ALTER COLUMN y SET NOT NULL;", "SET NOT NULL"},
		{"UPDATE core.other SET y = 1;\nALTER TABLE core.x ALTER COLUMN y SET NOT NULL;", "SET NOT NULL"},
		{"UPDATE core.x SET z = 1 WHERE y = 2;\nALTER TABLE core.x ALTER COLUMN y SET NOT NULL;", "SET NOT NULL"},
		{"ALTER TABLE core.x ADD COLUMN z int NOT NULL;", "ADD COLUMN z"},
		{"ALTER TABLE core.x ADD z int NOT NULL DEFAULT NULL;", "ADD COLUMN z"},
		{"ALTER TABLE core.x ADD COLUMN a int DEFAULT 0, ADD COLUMN z int NOT NULL;", "ADD COLUMN z"},
		{"TRUNCATE core.x;", "TRUNCATE core.x"},
		{"TRUNCATE TABLE ONLY core.x;", "TRUNCATE core.x"},
		{"DELETE FROM core.x;", "DELETE FROM core.x"},
		{"DELETE FROM core.x USING (SELECT 1 FROM core.y WHERE true) s;", "DELETE FROM core.x"},
		{"WITH d AS (DELETE FROM core.x RETURNING *) SELECT * FROM d WHERE true;", "DELETE FROM core.x"},
		{"DROP FUNCTION core_api.f(int);", "core_api.f"},
		{"DROP FUNCTION IF EXISTS core.g(int, text), core_api.f(int);", "core_api.f"},
		{"DROP VIEW core_api.v;", "core_api.v"},
		{"DO $$ BEGIN ALTER TABLE core.x DROP COLUMN y; END $$;", "DROP COLUMN y"},
		{"DO $$ BEGIN EXECUTE 'DROP TABLE core.x'; END $$;", "DROP TABLE core.x"},

		{"CREATE TABLE core.n (id int NOT NULL, CONSTRAINT c CHECK (id > 0));", ""},
		{"CREATE INDEX i ON core.x (y); DROP INDEX core.old;", ""},
		{"ALTER TABLE core.x ADD COLUMN z int;", ""},
		{"ALTER TABLE core.x ADD COLUMN z int NOT NULL DEFAULT 0;", ""},
		{"ALTER TABLE core.x ADD COLUMN z numeric(10,2) DEFAULT 0 NOT NULL;", ""},
		{"ALTER TABLE core.x ADD COLUMN IF NOT EXISTS z bigint GENERATED ALWAYS AS IDENTITY NOT NULL;", ""},
		{"ALTER TABLE core.x ADD CONSTRAINT c CHECK (y IS NOT NULL);", ""},
		{"ALTER TABLE core.x ALTER COLUMN y DROP NOT NULL, ALTER COLUMN y DROP DEFAULT;", ""},
		{"UPDATE core.x AS t SET a = 0, y = 1 WHERE t.y IS NULL;\nALTER TABLE core.x ALTER COLUMN y SET NOT NULL;", ""},
		{"ALTER TABLE core.x RENAME CONSTRAINT a TO b; ALTER INDEX core.i RENAME TO j;", ""},
		{"CREATE OR REPLACE FUNCTION core_api.f() RETURNS int LANGUAGE sql AS $$ SELECT 1 $$;", ""},
		{"DROP FUNCTION core.internal_helper(int); DROP VIEW core.v;", ""},
		{"DELETE FROM core.x WHERE y = 1;", ""},
		{"REVOKE UPDATE, DELETE, TRUNCATE ON core.x FROM webkit_app; GRANT TRUNCATE ON core.x TO a;", ""},
		{"CREATE TRIGGER t BEFORE UPDATE OR DELETE OR TRUNCATE ON core.x EXECUTE FUNCTION core.f();", ""},
		{"CREATE TABLE core.n (p int REFERENCES core.x ON DELETE CASCADE ON UPDATE CASCADE);", ""},
		{"-- DROP TABLE core.x;\n/* TRUNCATE core.x */ SELECT 'DROP TABLE core.x';", ""},
	} {
		r, err := checkExpandOnly(up(c.sql))
		if err != nil {
			t.Errorf("%q: %v", c.sql, err)
			continue
		}
		got := strings.Join(r.Violations, "; ")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%q: violations %q, want %q", c.sql, got, c.want)
		}
	}
}

func TestExpandOnlyMarkerAndAnnotations(t *testing.T) {
	const body = "-- +goose Up\nDROP TABLE core.x;\n"
	r, err := checkExpandOnly("-- expand-exception: table never shipped\n" + body)
	if err != nil || len(r.Violations) != 0 || r.Exception != "table never shipped" {
		t.Errorf("marker with reason: %+v, %v", r, err)
	}
	for name, src := range map[string]string{
		"empty reason":         "-- expand-exception:   \n" + body,
		"marker not first":     "-- +goose Up\n-- expand-exception: late\nDROP TABLE core.x;\n",
		"no Up":                "DROP TABLE core.x;\n",
		"envsub":               "-- +goose Up\n-- +goose ENVSUB ON\n${SQL};\n",
		"unknown annotation":   "-- +goose Up\n-- +goose Dwon\nDROP TABLE core.x;\n",
		"indented annotation":  "-- +goose Up\n  -- +goose Down\nDROP TABLE core.x;\n",
		"unterminated literal": "-- +goose Up\nSELECT 'x;\n",
		"Down before Up":       "-- +goose Down\nDROP TABLE core.x;\n",
		"second Up after Down": "-- +goose Up\n-- +goose Down\n-- +goose Up\nDROP TABLE core.x;\n",
	} {
		if _, err := checkExpandOnly(src); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	// lower-case annotations and CRLF, as goose accepts them
	r, err = checkExpandOnly("-- +goose up\r\nSELECT 1;\r\n-- +goose down\r\nDROP TABLE core.x;\r\n")
	if err != nil || len(r.Violations) != 0 {
		t.Errorf("lower case / CRLF: %+v, %v", r, err)
	}
}
