# Frontend Webkit

Chọn mẫu [danh sách](../docs/ai/frontend/list-page.md), [chi tiết](../docs/ai/frontend/detail-page.md) hoặc [form dialog](../docs/ai/frontend/form-dialog.md). Đối chiếu [quyền](../docs/ai/frontend/permissions.md) và [vi/en](../docs/ai/frontend/i18n.md) ở phần thay đổi.

- Đọc props trong [PageTemplates](packages/webkit-ui/src/templates/PageTemplates.tsx) và tra các export tại [webkit-ui](packages/webkit-ui/src/index.ts). Dùng token có sẵn và thử cả hai theme. Tách phần chỉ dùng ở một màn khỏi bundle khởi động.
- Dùng client sinh từ OpenAPI, kiểm tra query key theo scope và làm mới cache sau mutation. Xem [Inventory](../plugins/inventory/frontend/pages/ResourceList.tsx).
- Chạy từ gốc repo với npm. `npm --prefix web run typecheck` build các thư viện trước, typecheck mọi workspace có script và kiểm tra toàn bộ frontend plugin đã đăng ký (kể cả file không được demo import). `npm --prefix web run lint` lint `packages apps tests` và frontend plugin đã đăng ký; `npm --prefix web test -- <pattern>` chạy Vitest theo pattern, gồm test plugin trong workspace. Chạy `check:i18n` và xem [phạm vi từng lệnh](../docs/ai/TASKS.md); với thay đổi plugin vẫn cần gate manifest/backend riêng.
