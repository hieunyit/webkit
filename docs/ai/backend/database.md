# PostgreSQL và migration

Module khai báo `Migrations() fs.FS` với file goose ở gốc FS. Core dùng schema `core`. Module/plugin quản lý schema riêng. Xem [Module](../../../go/module/module.go), [migration runner](../../../go/internal/migrations/up.go) và [Inventory migrations](../../../plugins/inventory/backend/migrations).

- Dùng `d.DB` cho truy vấn đọc và `d.Tx.WithTx(ctx, func(tx pgx.Tx) error)` cho nhiều thao tác atomic. Khi ghi nghiệp vụ, dùng [module.Write và audit](audit.md). Với sqlc, gọi `q.WithTx(tx)` cho tất cả câu lệnh thuộc transaction. SQL động dùng placeholder cho giá trị và danh sách cho phép cố định cho cột/biểu thức.
- Cập nhật query nguồn và sinh lại mã từ `sqlc.yaml` của package, ví dụ chạy `sqlc generate` trong `plugins/inventory/backend`. Giữ kiểu dữ liệu, nullability và tag nhất quán. Xem [config sqlc](../../../plugins/inventory/backend/sqlc.yaml) và [queries](../../../plugins/inventory/backend/queries).
- Plugin isolated dùng pool và role riêng. Dùng `core_api` cho quyền đọc được duyệt và xem [guard migration](../../../go/internal/migrations/guard_plugin.go), [tài liệu isolation](../../guides/plugin-isolation.md) trước khi đổi DDL hoặc thêm tham chiếu qua schema.

Dùng `db.NotFound(err)` để chuyển lỗi no-rows sang lỗi API 404 và `db.IsUniqueViolation(err)` để nhận SQLSTATE 23505. Kiểm tra migration trên DB sạch và DB có dữ liệu cũ, rồi chạy `go test ./go/internal/migrations ./go/platform/db`. [Helper lỗi](../../../go/platform/db/errors.go).
