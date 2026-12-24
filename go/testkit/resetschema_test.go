package testkit

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
)

type resetModule struct{ module.Base }

func (resetModule) Name() string { return "zz_resetguard" }

// fatalT records the refusal and stops the call the way t.Fatal would.
type fatalT struct {
	testing.TB
	msg string
}

func (f *fatalT) Helper() {}
func (f *fatalT) Fatal(args ...any) {
	f.msg = fmt.Sprint(args...)
	panic(f)
}

func resetRefusal(t *testing.T, pool *pgxpool.Pool) string {
	f := &fatalT{TB: t}
	func() {
		defer func() {
			if r := recover(); r != nil && r != f {
				panic(r)
			}
		}()
		resetModuleSchema(f, pool, resetModule{})
	}()
	return f.msg
}

func schemaExists(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname = 'zz_resetguard')`).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// The maintenance database "postgres" does not match the test-name pattern, so it stands for a database that must
// not be reset.
func TestResetModuleSchemaGuard(t *testing.T) {
	u, err := url.Parse(testdb.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/postgres"
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS zz_resetguard`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS zz_resetguard CASCADE`) })

	t.Setenv(testdb.EnvAllowDrop, "")
	msg := resetRefusal(t, pool)
	for _, want := range []string{`database "postgres"`, testdb.EnvAllowDrop + "=1"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal %q does not mention %q", msg, want)
		}
	}
	if !schemaExists(t, pool) {
		t.Fatal("a refused reset dropped the schema")
	}

	t.Setenv(testdb.EnvAllowDrop, "1")
	if msg := resetRefusal(t, pool); msg != "" {
		t.Fatalf("allowed reset failed: %s", msg)
	}
	if schemaExists(t, pool) {
		t.Fatal("an allowed reset left the schema")
	}
}
