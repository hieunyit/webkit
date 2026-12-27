# `go/platform/db`

Tier: stable. Nguồn: [db.go](../../../../go/platform/db/db.go), [errors.go](../../../../go/platform/db/errors.go). Test: [db_test.go](../../../../go/platform/db/db_test.go), [plancache_test.go](../../../../go/platform/db/plancache_test.go).

Module dùng pool trong `Deps.DB`. Gói này cần khi viết SQL (lỗi, id, transaction) hoặc công cụ riêng.

## API

```go
func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) (err error)
type Tx struct{ Pool *pgxpool.Pool } // cài module.TxRunner
func NewID() uuid.UUID               // UUIDv7, tăng theo thời gian
func IsUniqueViolation(err error) bool // SQLSTATE 23505
func IsNoRows(err error) bool          // pgx.ErrNoRows
func NotFound(err error) error         // ErrNoRows -> 404 not_found, lỗi khác giữ nguyên

func Connect(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error)
func ConnectWithOptions(ctx context.Context, url string, opts Options) (*pgxpool.Pool, error)
func PoolConfig(url string, opts Options) (*pgxpool.Config, error) // không kết nối
func ListenConnConfig(pool *pgxpool.Pool, listenURL string) (*pgx.ConnConfig, error)
func ParseQueryExecMode(s string) (pgx.QueryExecMode, error)
func CustomPlans(q Querier) CustomPlanQuerier
```

- `WithTx` commit khi `fn` trả `nil`; lỗi hoặc panic thì rollback (panic được ném lại).
- Mặc định pool: `statement_timeout` 10 giây (`DefaultStatementTimeout`), `jit=off`. Tham số trong URL được giữ. `Options.DisableStatementTimeout` dành cho lệnh migration.
- `Options` còn: `MaxConns`, `MinConns`, `LockTimeout`, `MaxConnLifetime` (kèm jitter 10%), `MaxConnIdleTime`, `HealthCheckPeriod`, `Tracer`, `QueryExecMode`, `LifetimeJitter`. Sau PgBouncer chế độ transaction, xem [pgbouncer](../../../en/guides/pgbouncer.md).
- `CustomPlans(q)` buộc lập plan theo giá trị bind mỗi lần chạy. Dùng cho query có lọc "bắt tất cả" như `($1 = '' OR col = $1)` hoặc con trỏ keyset. Bọc chính pool/conn/tx, không bọc wrapper riêng (không đọc được exec mode).

## Ví dụ

```go
row, err := q.GetItem(ctx, id)
if err != nil {
	httpx.Fail(w, r, db.NotFound(err)) // 404 hoặc 500
	return
}
```

Xử lý trùng khoá (lấy từ [inventory store](../../../../plugins/inventory/backend/store.go)): kiểm `db.IsUniqueViolation(err)` rồi trả `apierr.AlreadyExists(id)`.

## Bẫy

- Sau lỗi 23505 transaction đã bị huỷ: tra id đang xung đột trên pool, không trên `tx`.
- Không tự so SQLSTATE rải rác; dùng các hàm trên.
