# `go/platform/db`

Tier: stable. Source: [db.go](../../../../go/platform/db/db.go), [errors.go](../../../../go/platform/db/errors.go). Tests: [db_test.go](../../../../go/platform/db/db_test.go), [plancache_test.go](../../../../go/platform/db/plancache_test.go).

A module uses the pool in `Deps.DB`. You need this package when you write SQL (errors, ids, transactions) or a tool of your own.

## API

```go
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) (err error)
type Tx struct{ Pool *pgxpool.Pool } // implements module.TxRunner
func NewID() uuid.UUID               // UUIDv7, increases over time
func IsUniqueViolation(err error) bool // SQLSTATE 23505
func IsNoRows(err error) bool          // pgx.ErrNoRows
func NotFound(err error) error         // ErrNoRows -> 404 not_found, other errors unchanged

func Connect(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error)
func ConnectWithOptions(ctx context.Context, url string, opts Options) (*pgxpool.Pool, error)
func PoolConfig(url string, opts Options) (*pgxpool.Config, error) // does not connect
func ListenConnConfig(pool *pgxpool.Pool, listenURL string) (*pgx.ConnConfig, error)
func ParseQueryExecMode(s string) (pgx.QueryExecMode, error)
func CustomPlans(q Querier) CustomPlanQuerier
```

- `WithTx` commits when `fn` returns `nil`; an error or a panic rolls back (the panic is raised again).
- Pool defaults: `statement_timeout` 10 seconds (`DefaultStatementTimeout`), `jit=off`. Parameters in the URL are kept. `Options.DisableStatementTimeout` is for migration commands.
- `Options` also has: `MaxConns`, `MinConns`, `LockTimeout`, `MaxConnLifetime` (with 10% jitter), `MaxConnIdleTime`, `HealthCheckPeriod`, `Tracer`, `QueryExecMode`, `LifetimeJitter`. Behind PgBouncer in transaction mode, see [pgbouncer](../../guides/pgbouncer.md).
- `CustomPlans(q)` forces a plan for the bind values on every run. Use it for queries with a catch-all filter such as `($1 = '' OR col = $1)` or a keyset cursor. Wrap the pool/conn/tx itself, not a wrapper of your own (its exec mode cannot be read).

## Example

```go
row, err := q.GetItem(ctx, id)
if err != nil {
	httpx.Fail(w, r, db.NotFound(err)) // 404 or 500
	return
}
```

Handling a duplicate key (from the [inventory store](../../../../plugins/inventory/backend/store.go)): check `db.IsUniqueViolation(err)`, then return `apierr.AlreadyExists(id)`.

## Pitfalls

- After a 23505 error the transaction is aborted: look up the conflicting id on the pool, not on `tx`.
- Do not compare SQLSTATE values around the code; use the functions above.
