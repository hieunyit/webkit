# Audit cùng transaction

Khai báo action trong `AuditActions() []module.AuditAction`, ví dụ `module.Action("resource.update", "Sửa tài nguyên", "Update resource").WithFields("name", "status")`. Chọn trường cho phép theo dữ liệu thật. Allowlist áp vào khóa của diff và các trường trong `before`/`after`. Denylist vẫn áp ở mọi cấp. [AuditAction](../../../go/module/module.go).

- Handler dùng `module.Write(ctx, d, func(tx pgx.Tx) (T, *module.Change, error) { ... })`. Trong callback, ghi row rồi trả `Change{Audit: module.AuditEntry{Action: ..., TargetType: ..., TargetID: ..., Changes: ...}}`. Framework lấy actor/IP/request ID từ context.
- Nếu đã có transaction, gọi `d.Record(ctx, tx, &change)`. `d.Audit.InTx(ctx, tx, entry)` là giao diện ghi riêng audit. Với `Change.Event` có giá trị, `Record` ghi event rồi audit. Lỗi ở bước nào cũng phải truyền ra để rollback.
- Trả `nil` Change khi không đổi dữ liệu, ví dụ PATCH có diff rỗng. Audit bắt buộc cho Change có thật. Nếu `d.Audit` rỗng, `Record` trả `module.ErrNoAudit`. [Write và Record](../../../go/module/write.go), [AuditEntry](../../../go/module/deps.go).

Kiểm tra một mutation có action, target và diff đúng. Kiểm tra lỗi audit khiến row không commit và PATCH no-op không tạo audit. Xem [Inventory handler](../../../plugins/inventory/backend/handlers.go) và [test transaction](../../../go/module/write_tx_test.go).
