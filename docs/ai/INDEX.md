# Tra cứu theo nhiệm vụ

[Context CLI và Developer MCP](DEVELOPER-MCP.md) cho phép lấy riêng một chủ đề hoặc chữ ký API.

Chọn hướng dẫn ngắn ở cột giữa. Mở ví dụ hoặc nguồn ở cột cuối khi cần theo luồng xuyên nhiều lớp.

| Cần làm | Đọc trước | Đọc thêm |
|---|---|---|
| Chạy dev, sinh lại mã, test và gate | [Vòng lặp dev](../guides/dev-loop.md) | [Lệnh theo phạm vi](TASKS.md) |
| Chọn module hay plugin | [Bảng quyết định](../guides/module-vs-plugin.md) | [Cách ly plugin](../guides/plugin-isolation.md) |
| Tạo plugin, thêm trường | [CRUD](backend/crud.md) | [Từ generator đến test](examples/simple-crud.md) |
| JOIN, migration, hiệu năng | [Database](backend/database.md) | [Danh bạ SQL](../guides/core-api/directory.md) |
| Chọn user, group | [Directory SDK](backend/directory.md) | [Giao việc](examples/user-assignment.md) |
| Kiểm tra scope, xử lý 403 | [Quyền backend](backend/permissions.md) | [Quyền UI](frontend/permissions.md) |
| Thay đổi trạng thái | [Audit](backend/audit.md) | [Ví dụ phê duyệt](examples/approval.md) |
| Xử lý nền, tích hợp | [Jobs](backend/jobs.md) | [Events](backend/events.md) |
| Thông báo, inbox | [Notify](backend/notifications.md) | [Toast](../../web/packages/webkit-ui/src/components/Toast.tsx) |
| Đính kèm tài liệu | [Storage](backend/storage.md) | [UploadField](../../web/packages/webkit-ui/src/components/UploadField.tsx) |
| Duyệt capability, plugin `missing`, workspace | [Vòng đời plugin](backend/plugin-lifecycle.md) | [Hướng dẫn plugin](../guides/plugins.md) |
| Dashboard, chỉ số | [Datasets](backend/datasets.md) | [Báo cáo](examples/reporting.md) |
| Bảng, bộ lọc | [Trang danh sách](frontend/list-page.md) | [Trang chi tiết](frontend/detail-page.md) |
| Tạo, sửa, xác thực | [Form và dialog](frontend/form-dialog.md) | [vi/en](frontend/i18n.md) |
| MCP, token cá nhân | [MCP](../guides/mcp.md) | [Extensions](../../go/module/ext.go) |

**Khi bị kẹt** dùng [tra cứu symbol](LOOKUP.md) hoặc [lệnh kiểm tra](TASKS.md). Khi sửa chính framework, xem [kiến trúc](ARCHITECTURE.md), [quy tắc](RULES.md) và [quyết định đã ghi nhận](../DECISIONS.md).
