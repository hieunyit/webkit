# Bản đồ Webkit

Webkit ghép các module Go vào một binary. [Điểm khởi động](../../cmd/server/) đăng ký plugin được biên dịch cùng ứng dụng. [Shell React](../../web/packages/webkit-app/src/) nạp giao diện của workspace qua registry sinh tự động. Cài thêm mã plugin cần đồng bộ và build lại. Bật/tắt plugin đã có là thao tác runtime.

## Thư mục

| Thư mục | Vai trò |
|---|---|
| `cmd/` | Binary; `plugins_gen.go` đăng ký plugin được biên dịch |
| `go/` | Core và gói công khai ([go/AGENTS](../../go/AGENTS.md)) |
| `web/` | Thư viện React, shell, app demo ([web/AGENTS](../../web/AGENTS.md)) |
| `plugins/` | Nghiệp vụ ([plugins/AGENTS](../../plugins/AGENTS.md)) |
| `api/` | OpenAPI của core |
| `contracts/` | Catalog SQL `core_api` và profile |
| `tools/` | CLI `webkit-plugin`, docs-check |

## Đường đi của một request

Trang React → client typed (`Csrf-Token`, `Idempotency-Key`, `If-Match`) → middleware core (phiên, CSRF, kiểm quyền của route) → handler của module → transaction (dữ liệu và audit) → problem+json khi lỗi.

## Theo dấu một request

| Lớp | Nơi đọc | Câu hỏi |
|---|---|---|
| Giao diện | [Inventory frontend](../../plugins/inventory/frontend/) | Trang gọi operation nào, gửi filter và phiên bản nào? |
| Hợp đồng HTTP | [API plugin](../../plugins/inventory/api/) hoặc [API lõi](../../api/core.openapi.yaml) | Schema, mã lỗi và header khớp chưa? |
| Route và handler | [Backend mẫu](../../plugins/inventory/backend/) | Ai được gọi, tài nguyên thuộc scope nào? |
| Dịch vụ | [Deps](../../go/module/deps.go), [Extensions](../../go/module/ext.go) | Module sử dụng dịch vụ nào và cung cấp gì cho ứng dụng? |
| Cơ sở dữ liệu | [Manifest](../../plugins/inventory/plugin.yaml), [pluginiso](../../go/internal/platform/pluginiso/) | Pool, role, view và capability hiệu lực có khớp không? |

## Ba ranh giới cần nhớ

- **Package**. Plugin dùng [API công khai](../vi/guides/public-api.md). Đặt dữ liệu, migration và logic nghiệp vụ trong plugin. Thay đổi xuyên module có thể dùng service công khai hoặc event đã khai báo.
- **Quyền**. Plugin isolated có schema, role và pool riêng. Go vẫn chạy chung process. [Profile](../vi/guides/plugin-profiles.md) quy định nhóm quyền có thể khai báo. [Isolation](../en/guides/plugin-isolation.md) giải thích giới hạn thực thi.
- **Dữ liệu**. OpenAPI mô tả HTTP. [Catalog core_api](../../contracts/core-api/catalog.yaml) mô tả đối tượng SQL. [Dataset](../en/guides/reporting.md) mô tả truy vấn báo cáo có quyền người dùng. Chọn đúng lớp trước khi đề nghị thêm endpoint.

Để điều tra lỗi quyền, đi từ manifest → tập quyền mở rộng → approval và trạng thái plugin → grant DB → quyền actor và scope. Với lỗi dữ liệu trống, thử bằng actor có quyền và actor bị giới hạn trên cùng fixture.

## Kiểm tra trước khi thiết kế plugin nhiều replica

- Tra [vòng đời plugin](backend/plugin-lifecycle.md) bằng `context plugin-lifecycle`. Đối chiếu [manifest](../../go/module/plugin.go) với [điều kiện mở route](../../go/internal/plugins/isolate.go). `plugin_read` đòi hỏi `requires`. Nếu nhà cung cấp bị tắt thì plugin phụ thuộc có thể bị chặn.
- [Tier standard](../../go/internal/plugins/plugins.go) mặc định có 64 request đồng thời và pool 4 kết nối mỗi instance. `WrapHTTP` giữ slot trong thời gian handler chạy, kể cả streaming. Đo cạnh tranh với UI, tránh giữ kết nối DB trong khi chờ I/O bên ngoài.
- Kiểm tra chữ ký thật bằng `sdk describe Deps` và [wiring](../../go/webkit/defaults.go). Dịch vụ nội bộ như kiểm tra step-up của settings không mặc nhiên có trong SDK. Đánh dấu phần phải bổ sung contract và test quyền từ chối trước khi phụ thuộc vào nó.
