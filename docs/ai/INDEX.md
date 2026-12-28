# Tra cứu theo nhiệm vụ

Chọn **một** hàng. Đọc trang ở cột giữa, rồi mở tệp nguồn mà trang đó trỏ tới. Đừng đọc cả bộ.

Lấy đúng một chủ đề bằng CLI: `node tools/webkit-plugin/bin/webkit-plugin.mjs context <topic>` ([cài đặt](DEVELOPER-MCP.md)). Cột "Chủ đề" là tên `<topic>`.

## Bắt đầu

| Cần làm | Đọc trước | Chủ đề | Đọc thêm |
|---|---|---|---|
| Biết luật cứng và bằng chứng cần có | [Quy tắc](RULES.md) | `rules` | [Quy ước](../vi/CONVENTIONS.md) |
| Chạy, sinh mã, test, gate | [Lệnh](TASKS.md) | `tasks` | [Vòng lặp dev](../vi/guides/dev-loop.md) |
| Hiểu các lớp, đi theo một request | [Kiến trúc](ARCHITECTURE.md) | `architecture` | [Quyết định](../DECISIONS.md) |
| Tìm chữ ký, props, capability, lệnh | [Tra cứu](LOOKUP.md) | — | [Developer MCP](DEVELOPER-MCP.md) |
| Chọn module hay plugin | [Bảng quyết định](../vi/guides/module-vs-plugin.md) | — | [Cách ly plugin](../vi/guides/plugin-isolation.md) |

## Ví dụ đầu cuối

| Cần làm | Ví dụ | Chủ đề (`example <tên>`) |
|---|---|---|
| Plugin CRUD mới, từ generator đến preflight | [CRUD](examples/simple-crud.md) | `simple-crud` |
| Gán người phụ trách | [Gán người dùng](examples/user-assignment.md) | `user-assignment` |
| Trạng thái gửi/duyệt/từ chối | [Phê duyệt](examples/approval.md) | `approval` |
| Số liệu và widget | [Báo cáo](examples/reporting.md) | `reporting` |

## Backend

| Cần làm | Đọc trước | Chủ đề | Đọc thêm |
|---|---|---|---|
| CRUD, thêm trường | [CRUD](backend/crud.md) | `crud` | [Ví dụ](examples/simple-crud.md) |
| SQL, JOIN, migration | [Database](backend/database.md) | `database` | [Danh bạ SQL](../vi/guides/core-api/directory.md) |
| Đọc user, group | [Directory](backend/directory.md) | `directory` | [Gán người dùng](examples/user-assignment.md) |
| Quyền, scope, 403 | [Quyền](backend/permissions.md) | `permissions` | [Quyền UI](frontend/permissions.md) |
| Ghi dữ liệu có audit | [Audit](backend/audit.md) | `audit` | [`module.Write`](../../go/module/write.go) |
| Việc nền, lịch | [Jobs](backend/jobs.md) | `jobs` | [Events](backend/events.md) |
| Phát và nhận sự kiện | [Events](backend/events.md) | `events` | [Jobs](backend/jobs.md) |
| Thông báo, inbox | [Notify](backend/notifications.md) | `notifications` | [Toast](../../web/packages/webkit-ui/src/components/Toast.tsx) |
| Lưu file | [Storage](backend/storage.md) | `storage` | [Upload UI](frontend/uploads.md) |
| Dataset, báo cáo | [Datasets](backend/datasets.md) | `datasets` | [Reporting](../vi/guides/reporting.md) |
| Duyệt capability, plugin bị chặn | [Vòng đời plugin](backend/plugin-lifecycle.md) | `plugin-lifecycle` | [Plugin](../vi/guides/plugins.md) |
| Route, đọc body, validate, mã lỗi | [Route và lỗi](backend/routes-and-errors.md) | `routes-and-errors` | [Tham chiếu httpx](../vi/reference/go/httpx.md) |
| Idempotency-Key, thao tác hàng loạt | [Batch và idempotency](backend/batch-and-idempotency.md) | `batch-and-idempotency` | [Bulk UI](frontend/bulk-actions.md) |
| Cấu hình, setting, secret | [Config](backend/config.md) | `config` | [Khoá cấu hình](../vi/reference/config.md) |
| Gọi HTTP ra ngoài, integration | [HTTP ra ngoài](backend/http-egress.md) | `http-egress` | [Luật bảo mật plugin](../vi/guides/plugin-security-rules.md) |
| File tạm khi xử lý | [Workspace](backend/workspace.md) | `workspace` | [Jobs](backend/jobs.md) |
| Tìm kiếm, quyền sở hữu, privacy, import/export | [Extensions](backend/extensions.md) | `extensions` | [`module.Extensions`](../../go/module/ext.go) |
| Test backend | [Kiểm thử backend](backend/testing.md) | `testing` | [Tham chiếu testkit](../vi/reference/go/testkit.md) |
| Thao tác hàng loạt (hợp đồng API) | [Bulk actions](../vi/guides/bulk-actions.md) | — | [Bulk UI](frontend/bulk-actions.md) |
| MCP, token cá nhân | [MCP](../vi/guides/mcp.md) | — | [Extensions](../../go/module/ext.go) |

## Frontend

| Cần làm | Đọc trước | Chủ đề | Đọc thêm |
|---|---|---|---|
| Đăng ký route, nav, slot | [Routing](frontend/routing.md) | `frontend-routing` | [Kiểu module](../../web/packages/webkit-core/src/modules/types.ts) |
| Gọi API, query, mutation, lỗi | [Dữ liệu](frontend/data-fetching.md) | `frontend-data` | [API của Inventory](../../plugins/inventory/frontend/api/client.ts) |
| Bảng, bộ lọc, phân trang | [Trang danh sách](frontend/list-page.md) | `frontend-list` | [ResourceList](../../plugins/inventory/frontend/pages/ResourceList.tsx) |
| Trang một bản ghi | [Trang chi tiết](frontend/detail-page.md) | `frontend-detail` | [PageTemplates](../../web/packages/webkit-ui/src/templates/PageTemplates.tsx) |
| Tạo, sửa, xung đột 412 | [Form và dialog](frontend/form-dialog.md) | `frontend-form` | [Form](../../web/packages/webkit-ui/src/components/Form.tsx) |
| Ẩn/khoá theo quyền | [Quyền UI](frontend/permissions.md) | `frontend-permissions` | [Quyền backend](backend/permissions.md) |
| Chữ vi/en, ngày số | [i18n](frontend/i18n.md) | `i18n` | [check-i18n](../../web/scripts/check-i18n.mjs) |
| Ô trang chủ, số liệu | [Widget](frontend/widgets.md) | `frontend-widgets` | [Datasets](backend/datasets.md) |
| Tải file lên | [Upload](frontend/uploads.md) | `frontend-uploads` | [Storage](backend/storage.md) |
| Chọn nhiều dòng, import, export | [Bulk](frontend/bulk-actions.md) | `frontend-bulk` | [Hợp đồng bulk](../vi/guides/bulk-actions.md) |
| Màu, token, sáng/tối | [Theming](frontend/theming.md) | `frontend-theming` | [tokens.css](../../web/packages/webkit-ui/src/styles/tokens.css) |
| Test UI, e2e | [Kiểm thử](frontend/testing.md) | `frontend-testing` | [testkit](../../web/packages/webkit-testkit/src/index.tsx) |

## Tham chiếu SDK

| Cần | Đọc |
|---|---|
| Chữ ký, mặc định, lỗi của từng gói Go public | [SDK Go](../vi/reference/go/README.md) |
| Export của `@webkit/core`, `ui`, `app`, `testkit` | [SDK web](../vi/reference/web/README.md) |
| Khoá cấu hình `webkit.yaml` | [Cấu hình](../vi/reference/config.md) |

## Khi bị kẹt

1. Đọc nguyên thông báo lỗi và mã `WEBKIT-...` hoặc `code` problem.
2. `webkit-plugin doctor <id>` chỉ ra manifest, file sinh, lock và capability thiếu.
3. [Tra symbol](LOOKUP.md) thay vì đoán chữ ký.
4. Đọc test gần nhất với mã đang sửa.
5. Tra [xử lý sự cố](../vi/guides/troubleshooting.md) theo mã lỗi.
