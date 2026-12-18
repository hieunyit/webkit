# Bản đồ Webkit

Webkit ghép các module Go vào một binary. [Điểm khởi động](../../cmd/server/) đăng ký plugin được biên dịch cùng ứng dụng. [Shell React](../../web/packages/webkit-app/src/) nạp giao diện của workspace qua registry sinh tự động. Cài thêm mã plugin cần đồng bộ và build lại. Bật/tắt plugin đã có là thao tác runtime.

## Theo dấu một request

| Lớp | Nơi đọc | Câu hỏi |
|---|---|---|
| Giao diện | [Inventory frontend](../../plugins/inventory/frontend/) | Trang gọi operation nào, gửi filter và phiên bản nào? |
| Hợp đồng HTTP | [API plugin](../../plugins/inventory/api/) hoặc [API lõi](../../api/core.openapi.yaml) | Schema, mã lỗi và header khớp chưa? |
| Route và handler | [Backend mẫu](../../plugins/inventory/backend/) | Ai được gọi, tài nguyên thuộc scope nào? |
| Dịch vụ | [Deps](../../go/module/deps.go), [Extensions](../../go/module/ext.go) | Module sử dụng dịch vụ nào và cung cấp gì cho ứng dụng? |
| Cơ sở dữ liệu | [Manifest](../../plugins/inventory/plugin.yaml), [pluginiso](../../go/internal/platform/pluginiso/) | Pool, role, view và capability hiệu lực có khớp không? |

## Ba ranh giới cần nhớ

- **Package**. Plugin dùng [API công khai](../guides/public-api.md). Đặt dữ liệu, migration và logic nghiệp vụ trong plugin. Thay đổi xuyên module có thể dùng service công khai hoặc event đã khai báo.
- **Quyền**. Plugin isolated có schema, role và pool riêng. Go vẫn chạy chung process. [Profile](../guides/plugin-profiles.md) quy định nhóm quyền có thể khai báo. [Isolation](../guides/plugin-isolation.md) giải thích giới hạn thực thi.
- **Dữ liệu**. OpenAPI mô tả HTTP. [Catalog core_api](../../contracts/core-api/catalog.yaml) mô tả đối tượng SQL. [Dataset](../guides/reporting.md) mô tả truy vấn báo cáo có quyền người dùng. Chọn đúng lớp trước khi đề nghị thêm endpoint.

Để điều tra lỗi quyền, đi từ manifest → tập quyền mở rộng → approval và trạng thái plugin → grant DB → quyền actor và scope. Với lỗi dữ liệu trống, thử bằng actor có quyền và actor bị giới hạn trên cùng fixture.
