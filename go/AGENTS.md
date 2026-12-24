# Làm việc với backend Webkit

- Đọc đúng mục theo việc đang làm. [CRUD](../docs/ai/backend/crud.md) · [PostgreSQL](../docs/ai/backend/database.md) · [Directory](../docs/ai/backend/directory.md) · [RBAC](../docs/ai/backend/permissions.md) · [Audit](../docs/ai/backend/audit.md) · [Jobs](../docs/ai/backend/jobs.md) · [Notify](../docs/ai/backend/notifications.md) · [Events](../docs/ai/backend/events.md) · [Storage](../docs/ai/backend/storage.md) · [Datasets](../docs/ai/backend/datasets.md) · [Duyệt plugin và plugin_read](../docs/ai/backend/plugin-lifecycle.md).
- `go/module` là hợp đồng đăng ký và dependency của module. Dùng helper trong `go/platform`. Xem `go/internal` để hiểu hành vi của core. Bắt đầu từ [Module](module/module.go), [Deps](module/deps.go) hoặc [Inventory](../plugins/inventory/backend/module.go).
- Trong initializer, nhận dependency qua `Init(ctx, d)`. Lấy actor từ context của request qua `module.ActorFrom`. Kiểm tra scope trước khi lộ dữ liệu, giữ SQL và audit trong cùng transaction.
- Khi đổi route hoặc shape HTTP, đối chiếu [API contract](../api) và test route. Chạy `go test` cho package đổi trước khi chạy `make test` từ root.
- Đặt tên tệp test mới theo hành vi được kiểm (`listen_reconnect_test.go`, `session_revoke_test.go`), không theo mã đợt, mã task hay vòng review (`p7b_test.go`, `q2_guards_test.go`). Không đổi tên hàng loạt tệp cũ.
