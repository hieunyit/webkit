# Frontend Webkit

Chọn mẫu [danh sách](../docs/ai/frontend/list-page.md), [chi tiết](../docs/ai/frontend/detail-page.md) hoặc [form dialog](../docs/ai/frontend/form-dialog.md). Đối chiếu [quyền](../docs/ai/frontend/permissions.md) và [vi/en](../docs/ai/frontend/i18n.md) ở phần thay đổi.

- Đọc props trong [PageTemplates](packages/webkit-ui/src/templates/PageTemplates.tsx) và tra các export tại [webkit-ui](packages/webkit-ui/src/index.ts). Dùng token có sẵn và thử cả hai theme. Tách phần chỉ dùng ở một màn khỏi bundle khởi động.
- Dùng client sinh từ OpenAPI, kiểm tra query key theo scope và làm mới cache sau mutation. Xem [Inventory](../plugins/inventory/frontend/pages/ResourceList.tsx).
- Chạy từ gốc repo với npm. Dùng `npm --prefix web run typecheck`, `npm --prefix web run lint`, `npm --prefix web run check:i18n` và test liên quan. Kiểm tra [phạm vi từng lệnh](../docs/ai/TASKS.md), nhất là khi sửa plugin hoặc đo bundle.
