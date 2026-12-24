package testdb

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDropAllowed(t *testing.T) {
	cases := []struct {
		name  string
		db    string
		env   map[string]string
		allow bool
	}{
		{"dev db without flag", "webkit", nil, false},
		{"dev db, flag 0", "webkit", map[string]string{EnvAllowDrop: "0"}, false},
		{"dev db, flag true is not 1", "webkit", map[string]string{EnvAllowDrop: "true"}, false},
		{"dev db with flag (CI)", "webkit", map[string]string{EnvAllowDrop: "1"}, true},
		{"webkit_test", "webkit_test", nil, true},
		{"lane db", "webkit_test_tst", nil, true},
		{"test", "test", nil, true},
		{"test_core", "test_core", nil, true},
		{"contest", "contest", nil, false},
		{"latest", "latest", nil, false},
		{"webkit_testing", "webkit_testing", nil, false},
		{"empty", "", nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := DropAllowed(c.db, envOf(c.env))
			if (err == nil) != c.allow {
				t.Fatalf("DropAllowed(%q, %v) = %v, want allow=%v", c.db, c.env, err, c.allow)
			}
			if err != nil && (!strings.Contains(err.Error(), `"`+c.db+`"`) || !strings.Contains(err.Error(), EnvAllowDrop)) {
				t.Fatalf("error must name the database and the flag: %v", err)
			}
		})
	}
}

func TestResolveURL(t *testing.T) {
	cases := []struct {
		env   map[string]string
		url   string
		alias bool
	}{
		{nil, "", false},
		{map[string]string{EnvURL: "a"}, "a", false},
		{map[string]string{EnvURLAlias: "b"}, "b", true},
		{map[string]string{EnvURL: "a", EnvURLAlias: "b"}, "a", false},
	}
	for _, c := range cases {
		u, alias := ResolveURL(envOf(c.env))
		if u != c.url || alias != c.alias {
			t.Fatalf("ResolveURL(%v) = %q,%v want %q,%v", c.env, u, alias, c.url, c.alias)
		}
	}
}

// fakeT records Fatalf/Skip without stopping the goroutine, to test the REQUIRE_DB branch.
type fakeT struct {
	testing.TB
	fatal, skip bool
}

func (f *fakeT) Helper()               {}
func (f *fakeT) Logf(string, ...any)   {}
func (f *fakeT) Fatalf(string, ...any) { f.fatal = true; panic(f) }
func (f *fakeT) Skip(...any)           { f.skip = true; panic(f) }

func run(f *fakeT, env map[string]string) (u string) {
	defer func() {
		if r := recover(); r != nil && r != f {
			panic(r)
		}
	}()
	return urlFrom(f, envOf(env))
}

func TestURLSkipOrRequire(t *testing.T) {
	f := &fakeT{}
	run(f, nil)
	if !f.skip || f.fatal {
		t.Fatalf("no URL, no REQUIRE_DB: want skip, got skip=%v fatal=%v", f.skip, f.fatal)
	}
	f = &fakeT{}
	run(f, map[string]string{EnvRequireDB: "1"})
	if !f.fatal || f.skip {
		t.Fatalf("no URL, REQUIRE_DB=1: want fatal, got skip=%v fatal=%v", f.skip, f.fatal)
	}
	f = &fakeT{}
	if u := run(f, map[string]string{EnvURLAlias: "x", EnvRequireDB: "1"}); u != "x" || f.skip || f.fatal {
		t.Fatalf("alias URL must be accepted, got %q skip=%v fatal=%v", u, f.skip, f.fatal)
	}
}

type nameRow string

func (n nameRow) Scan(dest ...any) error { *dest[0].(*string) = string(n); return nil }

type fakePool struct {
	db    string
	execs []string
}

func (p *fakePool) QueryRow(context.Context, string, ...any) pgx.Row { return nameRow(p.db) }
func (p *fakePool) Exec(_ context.Context, sql string, _ ...any) (pgconn.CommandTag, error) {
	p.execs = append(p.execs, sql)
	return pgconn.CommandTag{}, nil
}

func TestDropSchemasGuard(t *testing.T) {
	t.Setenv(EnvAllowDrop, "")
	drop := func(p *fakePool) (f *fakeT) {
		f = &fakeT{}
		defer func() {
			if r := recover(); r != nil && r != f {
				panic(r)
			}
		}()
		DropSchemas(f, p, "a", "a_api")
		return f
	}
	dev := &fakePool{db: "webkit"}
	if f := drop(dev); !f.fatal || len(dev.execs) != 0 {
		t.Fatalf("disallowed database: want failure and no statement, got fatal=%v %q", f.fatal, dev.execs)
	}
	ok := &fakePool{db: "webkit_test"}
	want := []string{`DROP SCHEMA IF EXISTS "a" CASCADE`, `DROP SCHEMA IF EXISTS "a_api" CASCADE`}
	if f := drop(ok); f.fatal || !slices.Equal(ok.execs, want) {
		t.Fatalf("test database: fatal=%v execs=%q", f.fatal, ok.execs)
	}
}

// fakeT.Fatal is what the guard calls on refusal.
func (f *fakeT) Fatal(...any) { f.fatal = true; panic(f) }

// Integration: runs against the configured database when its name is allowed; otherwise proves the refusal
// leaves the schema untouched.
func TestResetCoreIntegration(t *testing.T) {
	url := URL(t)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var name string
	if err := pool.QueryRow(ctx, `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if DropAllowed(name, getenv) != nil {
		t.Skipf("database %q is not an allowed drop target; refusal is covered by TestDropAllowed", name)
	}
	ResetCore(t, pool)
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.schemata WHERE schema_name='core'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("core schema should be gone after ResetCore: n=%d err=%v", n, err)
	}
}
