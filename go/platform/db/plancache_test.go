package db

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/testdb"
)

// Webkit no longer forces plan_cache_mode on its sessions; jit=off stays, and a URL parameter still wins for both.
func TestPoolConfigPlannerDefaults(t *testing.T) {
	cfg, err := PoolConfig("postgres://u:p@localhost:5432/x", Options{})
	if err != nil {
		t.Fatal(err)
	}
	rp := cfg.ConnConfig.RuntimeParams
	if rp["jit"] != "off" {
		t.Fatalf("jit = %q, want off", rp["jit"])
	}
	if v, ok := rp["plan_cache_mode"]; ok {
		t.Fatalf("plan_cache_mode = %q is sent, want the server default", v)
	}
	cfg, err = PoolConfig("postgres://u:p@localhost:5432/x?plan_cache_mode=force_custom_plan&jit=on", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if rp := cfg.ConnConfig.RuntimeParams; rp["plan_cache_mode"] != "force_custom_plan" || rp["jit"] != "on" {
		t.Fatalf("URL overrides lost: %v", rp)
	}
}

// catchAll has the shape CustomPlans is for: a catch-all filter and a keyset cursor.
const catchAll = `SELECT g FROM generate_series(1, 100) g WHERE ($1::int IS NULL OR g > $1) ORDER BY g LIMIT $2`

// preparedFor reports whether the session holds a named prepared statement for sql (what PostgreSQL may give a cached
// generic plan), and its plan counts.
func preparedFor(t *testing.T, ctx context.Context, q Querier, sql string) (named bool, generic, custom int64) {
	t.Helper()
	err := q.QueryRow(ctx, `SELECT count(*) > 0, coalesce(sum(generic_plans), 0), coalesce(sum(custom_plans), 0)
 FROM pg_prepared_statements WHERE statement = $1`, sql).Scan(&named, &generic, &custom)
	if err != nil {
		t.Fatal(err)
	}
	return named, generic, custom
}

func TestCustomPlansUsesUnnamedStatements(t *testing.T) {
	ctx := context.Background()
	pool, err := ConnectWithOptions(ctx, testdb.URL(t), Options{MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var mode string
	if err := pool.QueryRow(ctx, `SHOW plan_cache_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode == "force_generic_plan" {
		t.Skip("the test server forces generic plans")
	}
	run := func(q Querier, after any) []int {
		var got []int
		rows, err := q.Query(ctx, catchAll, after, 3)
		if err != nil {
			t.Fatal(err)
		}
		got, err = pgx.CollectRows(rows, pgx.RowTo[int])
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	cp := CustomPlans(pool)
	if !cp.force {
		t.Fatal("a cache_statement pool must switch to unnamed statements")
	}
	for i := 0; i < 8; i++ {
		if got := run(cp, 40); len(got) != 3 || got[0] != 41 {
			t.Fatalf("CustomPlans query = %v", got)
		}
	}
	var n int64
	if err := cp.QueryRow(ctx, `SELECT count(*) FROM generate_series(1, $1::int)`, 5).Scan(&n); err != nil || n != 5 {
		t.Fatalf("QueryRow = %d, %v", n, err)
	}
	if tag, err := cp.Exec(ctx, `SELECT $1::int`, 1); err != nil || !strings.HasPrefix(tag.String(), "SELECT") {
		t.Fatalf("Exec = %v, %v", tag, err)
	}
	if named, _, _ := preparedFor(t, ctx, pool, catchAll); named {
		t.Fatal("CustomPlans left a named prepared statement: its plan could be cached as a generic plan")
	}
	// Contrast: the plain pool prepares the statement by name, and the server counts its plans.
	for i := 0; i < 8; i++ {
		run(pool, nil)
	}
	if named, generic, custom := preparedFor(t, ctx, pool, catchAll); !named || generic+custom != 8 {
		t.Fatalf("plain pool: named=%v generic=%d custom=%d, want a named statement planned 8 times", named, generic, custom)
	}

	// Inside a transaction too.
	if err := WithTx(ctx, pool, func(tx pgx.Tx) error {
		ct := CustomPlans(tx)
		if !ct.force {
			t.Error("a transaction on a cache_statement pool must switch to unnamed statements")
		}
		if got := run(ct, 97); len(got) != 3 || got[2] != 100 {
			t.Errorf("tx query = %v", got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Exec modes that already use unnamed statements are left alone.
	for _, m := range []pgx.QueryExecMode{pgx.QueryExecModeExec, pgx.QueryExecModeSimpleProtocol, pgx.QueryExecModeCacheDescribe, pgx.QueryExecModeDescribeExec} {
		p, err := ConnectWithOptions(ctx, testdb.URL(t), Options{MaxConns: 1, QueryExecMode: m})
		if err != nil {
			t.Fatal(err)
		}
		if CustomPlans(p).force {
			t.Errorf("mode %v: CustomPlans must not change it", m)
		}
		if got := run(CustomPlans(p), 10); len(got) != 3 || got[0] != 11 {
			t.Errorf("mode %v: query = %v", m, got)
		}
		p.Close()
	}
}

// With the description cache disabled in the URL, cache_describe is refused by pgx; CustomPlans then uses
// describe_exec, still an unnamed statement planned on every execution.
func TestCustomPlansWithoutDescriptionCache(t *testing.T) {
	ctx := context.Background()
	u := testdb.URL(t)
	sep := "?"
	if strings.Contains(u, "?") {
		sep = "&"
	}
	pool, err := ConnectWithOptions(ctx, u+sep+"description_cache_capacity=0", Options{MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if pool.Config().ConnConfig.DescriptionCacheCapacity != 0 {
		t.Fatal("description_cache_capacity=0 not applied")
	}
	cp := CustomPlans(pool)
	if !cp.force || cp.mode != pgx.QueryExecModeDescribeExec {
		t.Fatalf("CustomPlans: force=%v mode=%v, want describe_exec", cp.force, cp.mode)
	}
	for i := 0; i < 8; i++ {
		rows, err := cp.Query(ctx, catchAll, 40, 3)
		if err != nil {
			t.Fatal(err)
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[int])
		if err != nil || len(got) != 3 || got[0] != 41 {
			t.Fatalf("query = %v, %v", got, err)
		}
	}
	if named, _, _ := preparedFor(t, ctx, pool, catchAll); named {
		t.Fatal("CustomPlans left a named prepared statement")
	}
}

// A Querier whose exec mode cannot be read (a caller's wrapper type) is passed through unchanged.
func TestCustomPlansUnknownQuerier(t *testing.T) {
	type wrapper struct{ Querier }
	cp := CustomPlans(wrapper{})
	if cp.force {
		t.Fatal("an unknown Querier must be left alone")
	}
	if got := cp.args([]any{1}); len(got) != 1 {
		t.Fatalf("args = %v", got)
	}
}
