# PostgreSQL và migration

Mỗi plugin có schema riêng cùng tên id và migration của nó. Plugin cách ly (mặc định) chạy bằng role `webkit_plugin_<id>` với pool riêng: không đọc, không ghi `core.*`, không chạy DDL lúc runtime. Dữ liệu của core lấy qua `core_api` và các SDK ([Directory](directory.md), [Datasets](datasets.md)).

## Cấu trúc

```text
plugins/<id>/backend/
  migrations/202612100001_init.sql   # goose, ở gốc FS
  queries/*.sql                      # sqlc
  sqlc/prelude.sql                   # khai schema cho sqlc
  sqlc.yaml
  store/                             # mã sinh
```

```go
//go:embed migrations/*.sql
var migrationFS embed.FS

func (*InventoryModule) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationFS, "migrations")
	return sub
}
```

```sql
-- +goose Up
CREATE TABLE IF NOT EXISTS inventory.resources (
    id uuid PRIMARY KEY,
    name text NOT NULL,
    version bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
-- +goose Down
DROP TABLE IF EXISTS inventory.resources;
```

## Quy tắc migration

- Chỉ tạo đối tượng trong schema của plugin. Không sửa bảng của core hay plugin khác.
- Không FK tới `core.*`, trừ khi khai `capabilities.core_references: [users]` hoặc `[groups]`, và chỉ `ON DELETE CASCADE` hoặc `SET NULL`. Cách đơn giản hơn: lưu id và kiểm qua `Deps.Users`, như inventory.
- Migration đã phát hành thì không sửa. Thêm tệp mới với timestamp lớn hơn.
- Thay đổi phải chạy được khi bản cũ và bản mới cùng chạy (thêm cột nullable trước, xoá ở bản sau). Công cụ kiểm: [`rolling-upgrade.sh`](../../../tools/contract/rolling-upgrade.sh).
- Cột sort cho phân trang là `NOT NULL` và có index `(cột, id)`.

Sinh mã: `node tools/webkit-plugin/bin/webkit-plugin.mjs sync` và xem [TASKS](../TASKS.md). Test migration plugin bằng `testkit.CheckPluginMigrations(t, p)`.

## Dùng `Deps`

```go
type TxRunner interface {
	WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error
}
```

- `d.DB` là `*pgxpool.Pool`, `d.Tx` mở transaction. Plugin chỉ thấy pool của mình.
- Ghi có audit dùng [`module.Write`](audit.md), không tự mở tx.
- `db.NewID()` sinh UUIDv7. `db.IsNoRows`, `db.NotFound`, `db.IsUniqueViolation`.
- `statement_timeout` mặc định 10s; manifest có `limits.statement_timeout`, `lock_timeout`, `db_pool`.
- Truy vấn lọc kiểu `(@x IS NULL OR col = @x)` kèm keyset nên chạy qua `db.CustomPlans(pool)` để không bị generic plan.
- Transaction ngắn. Không gọi HTTP trong tx.

## JOIN với dữ liệu core

`core_api` chỉ cho đọc khi khai `capabilities.core_read`. Xem [danh bạ SQL](../../en/guides/core-api/directory.md) và [Directory SDK](directory.md). Đọc [quy tắc hiệu năng của `core_api`](../../en/guides/plugin-isolation.md#reading-core_api-from-plugin-queries-performance-rules) trước khi JOIN.

## Vận hành

Production yêu cầu `sslmode=verify-full` cho DSN runtime, migrate và LISTEN. DSN của plugin cách ly và `WEBKIT_DB_PRIVACY_URL` được kiểm trên mọi host. DSN privacy thêm tối đa một kết nối mỗi replica. Ngân sách kết nối: [`budget.go`](../../../go/webkit/budget.go).

## Sai lầm hay gặp

- `SELECT` từ `core.users`: bị từ chối quyền. Dùng `Deps.Users` hoặc `core_api`.
- Đổi tên cột trong một bản phát hành khi còn replica cũ.
- Dùng `id` kiểu `serial` cho phân trang công khai; dùng UUIDv7.

## Nguồn

[`sqlc.yaml`](../../../plugins/inventory/backend/sqlc.yaml), [migrations](../../../plugins/inventory/backend/migrations), [`db`](../../../go/platform/db), [`up.go`](../../../go/internal/migrations/up.go), [`guard_plugin.go`](../../../go/internal/migrations/guard_plugin.go), [cách ly plugin](../../en/guides/plugin-isolation.md), [`config.go`](../../../go/platform/config/config.go).
