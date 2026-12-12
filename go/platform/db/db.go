// Package db: pgx pool, statement_timeout enforcement (SEC-20), UUIDv7 generator, and transaction helper.
package db

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const DefaultStatementTimeout = 10 * time.Second

type Options struct {
	MaxConns         int32
	MinConns         int32
	StatementTimeout time.Duration
	// MaxConnLifetime, MaxConnIdleTime and HealthCheckPeriod override the pgx defaults (1h, 30m, 1m) when > 0 (P4a).
	// A lifetime jitter of 10% spreads reconnects so all connections of a pod are not recycled at once.
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	// Tracer, when set, observes every query (tests count statements per request: testkit.QueryCounter).
	Tracer pgx.QueryTracer
}

// Connect opens a pgxpool with default 10s statement_timeout (SEC-20).
func Connect(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	return ConnectWithOptions(ctx, url, Options{
		MaxConns:         maxConns,
		StatementTimeout: DefaultStatementTimeout,
	})
}

func ConnectWithOptions(ctx context.Context, url string, opts Options) (*pgxpool.Pool, error) {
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
	timeout := opts.StatementTimeout
	if timeout <= 0 {
		timeout = DefaultStatementTimeout
	}
	if cfg.ConnConfig.RuntimeParams == nil {
		cfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	if _, exists := cfg.ConnConfig.RuntimeParams["statement_timeout"]; !exists {
		cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(timeout.Milliseconds(), 10)
	}
	// Perf (G6, docs/PERF.md): jit=off - JIT compile cost (100-400 ms) dwarfed the run time of every list query;
	// plan_cache_mode=force_custom_plan - list queries use "(@x IS NULL OR col = @x)" catch-all filters and keyset
	// cursors, which a cached generic plan cannot turn into index bounds (deep pages went O(offset)).
	// The URL may override either.
	for k, v := range map[string]string{"jit": "off", "plan_cache_mode": "force_custom_plan"} {
		if _, exists := cfg.ConnConfig.RuntimeParams[k]; !exists {
			cfg.ConnConfig.RuntimeParams[k] = v
		}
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
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
