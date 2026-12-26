# Plugin CRUD: từ generator đến preflight

Ví dụ tạo plugin `tickets` (phiếu) có tên, trạng thái, mức ưu tiên và ghi chú. Ba ví dụ sau nối tiếp nó: [gán người dùng](user-assignment.md), [phê duyệt](approval.md), [báo cáo](reporting.md).

## 0. Chốt trước khi gõ

Tên tài nguyên, trường bắt buộc, ai được đọc, ai được ghi, xoá thật hay lưu trữ. Nếu mỗi khách hàng chỉ thấy phiếu của mình, chốt scope **trước khi** viết migration ([quyền](../backend/permissions.md)); bản sinh ra không có scope.

## 1. Chuẩn bị

```bash
(cd web && npm ci)
make db
```

CLI không có trên `PATH`. Đặt tắt: `wk="node tools/webkit-plugin/bin/webkit-plugin.mjs"`.

## 2. Sinh plugin

`fields.json`:

```json
[
  { "name": "priority", "type": "enum", "label": { "vi": "Mức ưu tiên", "en": "Priority" }, "required": true, "values": ["low", "high"] },
  { "name": "due_note", "type": "string", "label": { "vi": "Ghi chú hạn", "en": "Due note" } }
]
```

```bash
$wk new tickets --crud --fields fields.json
go mod tidy
(cd web && npm install)     # workspace mới cần cập nhật lockfile
```

Kiểu trường: `string`, `integer`, `number`, `boolean` (tên bắt đầu `is_` hoặc `has_`), `enum`. Tên dành riêng: `id`, `name`, `status`, `version`, `created_at`, `updated_at`, `attributes`. Trường bổ sung nằm trong cột `attributes` (jsonb).

## 3. Cái được sinh

| Tệp | Nội dung | Sửa tay? |
|---|---|---|
| `plugin.yaml` | isolated, tier standard, `default_enabled: false`, `routes: [/tickets]`, `permissions: ["tickets:*"]`, `audit_actions: ["tickets.*"]` | Có |
| `manifest.go` | Nhúng manifest | Không |
| `api/tickets.openapi.yaml` | Hợp đồng HTTP | Có (nguồn) |
| `backend/plugin.go` | Permission, audit action, route | Có |
| `backend/handlers.go`, `fields.go` | List, get, create, patch, delete | Có |
| `backend/migrations/` | Bảng `tickets.tickets` | Thêm file mới |
| `backend/*_test.go` | CRUD, validation, quyền, manifest, migration | Có |
| `frontend/` | `index.ts`, trang danh sách, dialog, i18n | Có |
| `frontend/api/schema*.ts` | Sinh từ OpenAPI | Không |

Lệnh cũng cập nhật `cmd/server/plugins_gen.go`, `plugins_gen.ts`, `plugins.capabilities.json`, `plugins.lock`. Đọc `git diff` của chúng.

## 4. Route và quyền

```go
r.GET("/tickets", m.handleList, module.Require("tickets:read"), module.Summary("List Tickets"))
r.POST("/tickets", m.handleCreate, module.Require("tickets:write"), module.Summary("Create Tickets"))
r.PATCH("/tickets/{item_id}", m.handlePatch, module.Require("tickets:write"), module.MergePatch(), module.RequireIfMatch(),
	module.Summary("Update Tickets"))
r.DELETE("/tickets/{item_id}", m.handleDelete, module.Require("tickets:write"), module.RequireIfMatch(),
	module.Summary("Delete Tickets"))
```

Handler đã làm sẵn: danh sách qua `pagination.ServeList` với allowlist lọc và sắp xếp; ghi qua `module.Write` (dữ liệu và audit cùng transaction); ETag, `If-Match`, merge patch.

## 5. Đổi schema

Thêm **file migration mới** có timestamp lớn hơn, ghi đủ tên schema. Cột mới phải được thêm vào struct `Item` (tag `db`) và cả hai hằng `selectItem`, `returning` trong `handlers.go`; thiếu một chỗ thì `pgx.RowToStructByName` lỗi lúc chạy. Rồi cập nhật OpenAPI và chạy `$wk sync`. Xem bước cụ thể ở [phê duyệt](approval.md).

## 6. Kiểm tra

```bash
export WEBKIT_TEST_DB='postgres://webkit:webkit@127.0.0.1:5432/webkit_test?sslmode=disable'
go test -count=1 ./plugins/tickets/backend/...
npm --prefix web run typecheck
npm --prefix web run check:i18n
$wk preflight tickets --fast     # doctor, kiểu API, ESLint, diff capability
$wk preflight tickets            # thêm analyzer, go vet/test, gosec, govulncheck, audit, licenses
```

DB test phải riêng: test xoá và tạo lại schema, và từ chối chạy trên DB có tên không chứa `test`.

## 7. Bật plugin

Plugin mới cần được **duyệt** capability (`plugins.capabilities.json` qua review) và `default_enabled: false`: sau khi deploy, super admin bật ở trang Plugins. Xem [vòng đời](../backend/plugin-lifecycle.md).

## Lỗi hay gặp

| Hiện tượng | Nguyên nhân |
|---|---|
| `WEBKIT-LOCK-001` | Đổi file plugin mà chưa `sync` |
| Test báo `refusing to DROP SCHEMA` | `WEBKIT_TEST_DB` trỏ DB không phải test |
| Test đều `SKIP` | Thiếu `WEBKIT_TEST_DB` |
| `PATCH` trả 428 | Thiếu `If-Match` |
