// Package testdb is the shared helper for Go tests that need a real Postgres. It centralises three things the
// individual fixtures used to do by hand: finding the connection URL (one documented variable, one deprecated
// alias), skipping or failing when none is configured, and refusing to run a destructive `DROP SCHEMA` (core or a
// plugin schema) against a database that is not clearly a throw-away test database.
//
// Environment:
//
//	WEBKIT_TEST_DB             connection URL (canonical)
//	WEBKIT_TEST_DB_URL         deprecated alias, used only when WEBKIT_TEST_DB is empty
//	WEBKIT_TEST_REQUIRE_DB=1   a missing URL is a failure instead of a skip (set it where the database must exist)
//	WEBKIT_TEST_ALLOW_DROP=1   permit the destructive reset on a database whose name does not match the test pattern
//	                           (CI: the service-container database is called "webkit" but is disposable)
//
// The package lives under internal/ and is not part of the public API.
package testdb

import (
	"context"
	"fmt"
	"regexp"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	EnvURL        = "WEBKIT_TEST_DB"
	EnvURLAlias   = "WEBKIT_TEST_DB_URL" // deprecated
	EnvRequireDB  = "WEBKIT_TEST_REQUIRE_DB"
	EnvAllowDrop  = "WEBKIT_TEST_ALLOW_DROP"
	resetStmt     = `DROP SCHEMA IF EXISTS core CASCADE`
	flagEnabledAs = "1"
)

// testName matches database names that are clearly meant for tests: "test" as a whole word delimited by
// start/end or underscores (webkit_test, test_core, webkit_test_tst). "contest" and "latest" do not match.
var testName = regexp.MustCompile(`(^|_)test($|_)`)

// DropAllowed reports whether `DROP SCHEMA ... CASCADE` may run against the database called dbName. It is a pure
// function of its inputs so the truth table can be tested without a database.
func DropAllowed(dbName string, env func(string) string) error {
	if testName.MatchString(dbName) {
		return nil
	}
	if env(EnvAllowDrop) == flagEnabledAs {
		return nil
	}
	return fmt.Errorf("refusing to DROP SCHEMA on database %q: its name does not match %s and %s=1 is not set. "+
		"Point the tests at a dedicated database (for example webkit_test) or, for a disposable database such as a CI service container, set %s=1",
		dbName, testName.String(), EnvAllowDrop, EnvAllowDrop)
}

// ResolveURL returns the configured URL and whether the deprecated alias supplied it.
func ResolveURL(env func(string) string) (url string, viaAlias bool) {
	if u := env(EnvURL); u != "" {
		return u, false
	}
	if u := env(EnvURLAlias); u != "" {
		return u, true
	}
	return "", false
}

var aliasOnce sync.Once

// URL returns the test database URL. With no URL configured it skips the test, or fails it when
// WEBKIT_TEST_REQUIRE_DB=1.
func URL(t testing.TB) string {
	t.Helper()
	return urlFrom(t, getenv)
}

func urlFrom(t testing.TB, env func(string) string) string {
	t.Helper()
	u, alias := ResolveURL(env)
	if u == "" {
		msg := EnvURL + " not set"
		if env(EnvRequireDB) == flagEnabledAs {
			t.Fatalf("%s (and %s=1 requires a database)", msg, EnvRequireDB)
		}
		t.Skip(msg)
	}
	if alias {
		aliasOnce.Do(func() { t.Logf("%s is deprecated; use %s", EnvURLAlias, EnvURL) })
	}
	return u
}

// Pool is the subset of *pgxpool.Pool the helper needs.
type Pool interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// DropSchemas drops the named schemas (CASCADE, missing ones are ignored), for fixtures that reset plugin schemas.
// Like ResetCore it fails the test, dropping nothing, when the database is not an allowed target, see DropAllowed.
func DropSchemas(t testing.TB, pool Pool, schemas ...string) {
	t.Helper()
	requireDropAllowed(t, pool)
	for _, s := range schemas {
		if _, err := pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+pgx.Identifier{s}.Sanitize()+` CASCADE`); err != nil {
			t.Fatalf("testdb: drop schema %s: %v", s, err)
		}
	}
}

func requireDropAllowed(t testing.TB, pool Pool) {
	t.Helper()
	var name string
	if err := pool.QueryRow(context.Background(), `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatalf("testdb: current_database(): %v", err)
	}
	if err := DropAllowed(name, getenv); err != nil {
		t.Fatal(err)
	}
}

// ResetCore drops the core schema so a fixture can re-apply migrations from scratch, and drops it again when the
// test ends. It fails the test (nothing is dropped) when the database is not an allowed target, see DropAllowed.
func ResetCore(t testing.TB, pool Pool) {
	t.Helper()
	ctx := context.Background()
	requireDropAllowed(t, pool)
	if _, err := pool.Exec(ctx, resetStmt); err != nil {
		t.Fatalf("testdb: reset core: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), resetStmt) })
}
