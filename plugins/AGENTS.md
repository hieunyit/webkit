# Làm việc trong `plugins/`

- Dùng [inventory](inventory/README.md) để đối chiếu cách tổ chức. Đọc [hướng dẫn plugin](../docs/guides/plugins.md) và [API module](../docs/guides/module-authoring.md) khi thêm route, quyền hoặc extension. `_e2edep` và `_evil` là fixture kiểm thử.
- Khai báo các capability thực sự dùng trong `plugins/<id>/plugin.yaml` của plugin, xem [ví dụ Inventory](inventory/plugin.yaml) và đăng ký backend qua `module.Plugin`. Với plugin isolated, đặt migration trong schema của plugin, chạy truy vấn qua `Deps.DB` và dùng API được cấp quyền cho dữ liệu core. Xem [quy tắc cách ly](../docs/guides/plugin-isolation.md).
- Cập nhật OpenAPI nguồn cùng handler khi hợp đồng đổi. Dùng đăng ký route để gắn quyền và scope. Viết dữ liệu và audit trong cùng transaction qua [`module.Write`](../go/module/write.go). Dùng ETag/If-Match cho các thao tác sửa bản ghi có version. Cập nhật bản dịch `vi` và `en` khi đổi chữ hiển thị.
- Chạy `(cd plugins/<id>/backend && sqlc generate)` nếu plugin dùng sqlc và đổi schema hoặc query. Sau khi sửa manifest hoặc OpenAPI, chạy `make plugin-sync` từ gốc repo và kiểm tra phần diff sinh ra, gồm capability lock và client. Thay đổi capability cần được review theo CODEOWNERS.
- Chạy `go test ./plugins/<id>/backend/...` và `make plugin-preflight`. Khi đổi frontend, chạy thêm `(cd web && npm run typecheck && npm test)`. Chạy `make plugin-check` để kiểm tra đầy đủ. Dùng `WEBKIT_TEST_DB` trỏ tới PostgreSQL dành riêng cho test vì [testkit](../go/testkit/testkit.go) xóa và tạo lại schema module.

Các ví dụ gồm [CRUD](../docs/ai/examples/simple-crud.md), [gán người dùng](../docs/ai/examples/user-assignment.md), [phê duyệt](../docs/ai/examples/approval.md) và [báo cáo](../docs/ai/examples/reporting.md).
