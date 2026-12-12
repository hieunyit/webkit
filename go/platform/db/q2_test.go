package db

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Q2: db.query_exec_mode maps to pgx; the pool uses it; ListenConnConfig prefers db.listen_url.
func TestQ2_QueryExecModeAndListenConfig(t *testing.T) {
	for s, want := range map[string]pgx.QueryExecMode{"": pgx.QueryExecModeCacheStatement, "cache_statement": pgx.QueryExecModeCacheStatement,
		"cache_describe": pgx.QueryExecModeCacheDescribe, "describe_exec": pgx.QueryExecModeDescribeExec, "exec": pgx.QueryExecModeExec,
		"simple_protocol": pgx.QueryExecModeSimpleProtocol} {
		if got, err := ParseQueryExecMode(s); err != nil || got != want {
			t.Errorf("%q: %v %v", s, got, err)
		}
	}
	if _, err := ParseQueryExecMode("prepared"); err == nil {
		t.Error("unknown mode accepted")
	}
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	p, err := ConnectWithOptions(ctx, dsn, Options{MaxConns: 2, QueryExecMode: pgx.QueryExecModeSimpleProtocol})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if m := p.Config().ConnConfig.DefaultQueryExecMode; m != pgx.QueryExecModeSimpleProtocol {
		t.Fatalf("pool exec mode %v", m)
	}
	var n int
	if err := p.QueryRow(ctx, `SELECT $1::int + 1`, 41).Scan(&n); err != nil || n != 42 {
		t.Fatalf("simple protocol query: %d %v", n, err)
	}
	cc, err := ListenConnConfig(p, "")
	if err != nil || cc.Host != p.Config().ConnConfig.Host || cc.Tracer != nil {
		t.Fatalf("listen config from pool: %+v %v", cc, err)
	}
	cc, err = ListenConnConfig(p, "postgres://u:p@direct-pg:5433/db")
	if err != nil || cc.Host != "direct-pg" || cc.Port != 5433 {
		t.Fatalf("listen config from listen_url: %v %v", cc, err)
	}
}
