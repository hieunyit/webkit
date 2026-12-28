// Package db: pgx pool, statement_timeout enforcement (SEC-20), UUIDv7 generator, and transaction helper.
package db

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const DefaultStatementTimeout = 10 * time.Second

type Options struct {
	MaxConns                int32
	MinConns                int32
	StatementTimeout        time.Duration
	DisableStatementTimeout bool          // true for migration/partition CLI commands (sets statement_timeout = 0)
	LockTimeout             time.Duration // optional session lock_timeout (e.g. 5s for DDL commands)
	// MaxConnLifetime, MaxConnIdleTime and HealthCheckPeriod override the pgx defaults (1h, 30m, 1m) when > 0 (P4a).
	// A lifetime jitter of 10% spreads reconnects so all connections of a pod are not recycled at once.
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	// Tracer, when set, observes every query (tests count statements per request: testkit.QueryCounter).
	Tracer pgx.QueryTracer
	// QueryExecMode is the pgx exec mode (zero = the URL's or pgx's default cache_statement, see ParseQueryExecMode). Q2: behind PgBouncer in
	// transaction mode use exec or simple_protocol (docs/en/guides/pgbouncer.md).
	QueryExecMode pgx.QueryExecMode
	// LifetimeJitter overrides the 10% default jitter of MaxConnLifetime when > 0.
	LifetimeJitter time.Duration
}

// ParseQueryExecMode maps db.query_exec_mode to pgx: cache_statement (default, ""), cache_describe, describe_exec,
// exec, simple_protocol.
func ParseQueryExecMode(s string) (pgx.QueryExecMode, error) {
	switch s {
	case "", "cache_statement":
		return pgx.QueryExecModeCacheStatement, nil
	case "cache_describe":
		return pgx.QueryExecModeCacheDescribe, nil
	case "describe_exec":
		return pgx.QueryExecModeDescribeExec, nil
	case "exec":
		return pgx.QueryExecModeExec, nil
	case "simple_protocol":
		return pgx.QueryExecModeSimpleProtocol, nil
	}
	return 0, fmt.Errorf("db: unknown query_exec_mode %q", s)
}

// ListenConnConfig is the config of a dedicated LISTEN connection (jobs wake-up, plugin state): listenURL when set
// (db.listen_url: Postgres directly, bypassing a transaction pooler where LISTEN does not work), else a copy of the
// pool's own config. The tracer is dropped (background connection, not part of any request's SQL budget).
func ListenConnConfig(pool *pgxpool.Pool, listenURL string) (*pgx.ConnConfig, error) {
	var cc *pgx.ConnConfig
	if listenURL != "" {
		c, err := pgx.ParseConfig(listenURL)
		if err != nil {
			return nil, fmt.Errorf("db.listen_url: %w", err)
		}
		cc = c
	} else {
		cc = pool.Config().ConnConfig.Copy()
	}
	cc.Tracer = nil
	if cc.RuntimeParams == nil {
		cc.RuntimeParams = map[string]string{}
	}
	return cc, nil
}

// Connect opens a pgxpool with default 10s statement_timeout (SEC-20).
func Connect(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	return ConnectWithOptions(ctx, url, Options{
		MaxConns:         maxConns,
		StatementTimeout: DefaultStatementTimeout,
	})
}

func ConnectWithOptions(ctx context.Context, url string, opts Options) (*pgxpool.Pool, error) {
	cfg, err := PoolConfig(url, opts)
	if err != nil {
		return nil, err
	}
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := p.Ping(ctx); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// PoolConfig applies the platform defaults without opening a connection.
func PoolConfig(url string, opts Options) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("db url: %w", err)
	}
	if opts.MaxConns > 0 {
		cfg.MaxConns = opts.MaxConns
	}
	if opts.MinConns > 0 {
		cfg.MinConns = opts.MinConns
	}
	if opts.MaxConnLifetime > 0 {
		cfg.MaxConnLifetime = opts.MaxConnLifetime
		cfg.MaxConnLifetimeJitter = opts.MaxConnLifetime / 10
		if opts.LifetimeJitter > 0 {
			cfg.MaxConnLifetimeJitter = opts.LifetimeJitter
		}
	}
	// zero (unset) and the default cache_statement keep the URL's default_query_exec_mode (pgx default otherwise)
	if opts.QueryExecMode != 0 && opts.QueryExecMode != pgx.QueryExecModeCacheStatement {
		cfg.ConnConfig.DefaultQueryExecMode = opts.QueryExecMode
	}
	if opts.MaxConnIdleTime > 0 {
		cfg.MaxConnIdleTime = opts.MaxConnIdleTime
	}
	if opts.HealthCheckPeriod > 0 {
		cfg.HealthCheckPeriod = opts.HealthCheckPeriod
	}
	if opts.Tracer != nil {
		cfg.ConnConfig.Tracer = opts.Tracer
	}
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	if _, exists := cfg.ConnConfig.RuntimeParams["statement_timeout"]; !exists {
		if opts.DisableStatementTimeout {
			cfg.ConnConfig.RuntimeParams["statement_timeout"] = "0"
		} else {
			timeout := opts.StatementTimeout
			if timeout <= 0 {
				timeout = DefaultStatementTimeout
			}
			cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(timeout.Milliseconds(), 10)
		}
	}
	if opts.LockTimeout > 0 {
		if _, exists := cfg.ConnConfig.RuntimeParams["lock_timeout"]; !exists {
			cfg.ConnConfig.RuntimeParams["lock_timeout"] = strconv.FormatInt(opts.LockTimeout.Milliseconds(), 10)
		}
	}
	// Perf (G6, docs/PERF.md): jit=off - JIT compile cost (100-400 ms) dwarfed the run time of every list query.
	// The URL may override it. plan_cache_mode is left to the server (default auto): forcing custom plans on every
	// session re-planned every statement, plpgsql bodies included, on every execution. The queries that need a
	// custom plan (catch-all filters) ask for one through CustomPlans. A URL parameter plan_cache_mode still applies.
	if _, exists := cfg.ConnConfig.RuntimeParams["jit"]; !exists {
		cfg.ConnConfig.RuntimeParams["jit"] = "off"
	}
	return cfg, nil
}

// Querier is the query surface shared by a pool, a connection and a transaction (and the DBTX of sqlc stores).
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// CustomPlanQuerier runs every statement with a plan made for its bound values (see CustomPlans).
type CustomPlanQuerier struct {
	q     Querier
	mode  pgx.QueryExecMode
	force bool
}

// CustomPlans returns q with every statement planned for its bound values at each execution (a custom plan), under
// any plan_cache_mode except force_generic_plan. Use it for queries with catch-all filters and keyset cursors such as
//
//	($1 = '' OR col = $1)
//	($2::timestamptz IS NULL OR (created_at, id) < ($2, $3))
//
// A cached generic plan cannot turn them into index bounds, and a page deep in a keyset walk then reads every earlier
// row (G6, jobs deep page 0.5 ms custom, 53-62 ms generic).
//
// With pgx's default exec mode (cache_statement: a named prepared statement per SQL text, whose plan PostgreSQL may
// cache) the statements run as cache_describe instead: an unnamed statement, planned on every execution; the
// description stays cached, so this costs no extra round trip. When the description cache is disabled
// (description_cache_capacity=0) they run as describe_exec (one more round trip). The other exec modes already use
// unnamed statements and are left as they are, and so is a Querier whose exec mode cannot be read (neither a pool, a
// connection nor a transaction, e.g. a wrapper type of the caller's): wrap the pool itself. CopyFrom is passed through
// unchanged.
func CustomPlans(q Querier) CustomPlanQuerier {
	var cc *pgx.ConnConfig
	switch v := q.(type) {
	case *pgxpool.Pool:
		cc = v.Config().ConnConfig
	case *pgxpool.Conn:
		cc = v.Conn().Config()
	case *pgx.Conn:
		cc = v.Config()
	case pgx.Tx:
		cc = v.Conn().Config()
	}
	if cc == nil || cc.DefaultQueryExecMode != pgx.QueryExecModeCacheStatement {
		return CustomPlanQuerier{q: q}
	}
	mode := pgx.QueryExecModeCacheDescribe
	if cc.DescriptionCacheCapacity == 0 {
		mode = pgx.QueryExecModeDescribeExec
	}
	return CustomPlanQuerier{q: q, mode: mode, force: true}
}

func (c CustomPlanQuerier) args(args []any) []any {
	if !c.force {
		return args
	}
	return append([]any{c.mode}, args...)
}

func (c CustomPlanQuerier) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return c.q.Exec(ctx, sql, c.args(args)...)
}

func (c CustomPlanQuerier) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return c.q.Query(ctx, sql, c.args(args)...)
}

func (c CustomPlanQuerier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return c.q.QueryRow(ctx, sql, c.args(args)...)
}

// CopyFrom passes through to the wrapped Querier; it fails when that one has no CopyFrom.
func (c CustomPlanQuerier) CopyFrom(ctx context.Context, table pgx.Identifier, columns []string, src pgx.CopyFromSource) (int64, error) {
	cf, ok := c.q.(interface {
		CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error)
	})
	if !ok {
		return 0, fmt.Errorf("db: %T has no CopyFrom", c.q)
	}
	return cf.CopyFrom(ctx, table, columns, src)
}

// NewID generates a time-ordered UUIDv7 (spec 7.1).
func NewID() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}

// Tx implements module.TxRunner on a pool.
type Tx struct{ Pool *pgxpool.Pool }

func (t Tx) WithTx(ctx context.Context, fn func(pgx.Tx) error) error { return WithTx(ctx, t.Pool, fn) }

// WithTx runs fn in a transaction: commit on nil, rollback on error or panic.
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) (err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	rollback := func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rctx)
	}
	defer func() {
		if p := recover(); p != nil {
			rollback()
			panic(p)
		}
		if err != nil {
			rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
