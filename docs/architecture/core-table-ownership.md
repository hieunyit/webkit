# Chủ sở hữu bảng `core.*`

Nguồn duy nhất là [`go/internal/migrations/core/ownership.yaml`](../../go/internal/migrations/core/ownership.yaml):
mỗi bảng có một `owner` (thành phần Go quyết định lược đồ và luật ghi) và danh sách `writers` (nơi khác cũng ghi,
kể cả hàm trong cơ sở dữ liệu, ghi dạng `sql:<schema>.<hàm>`).

## Khi nào dùng

- **Trước khi đổi lược đồ một bảng** (thêm cột bắt buộc, ràng buộc, đổi kiểu): xem `writers`, sửa hoặc kiểm từng nơi,
  và nhờ chủ bảng duyệt.
- **Khi migration tạo bảng mới**: thêm một dòng vào YAML trong cùng PR. Test `TestARC12_EveryCoreTableHasAnOwner`
  (`go/internal/migrations/ownership_test.go`) đỏ nếu thiếu, hoặc nếu YAML còn bảng không còn tồn tại. Bảng mới cũng
  phải được phân loại cho anonymize-copy (`go/internal/core/privacy/anonymize_catalog_test.go`).

## Phạm vi

- Phân vùng (`core.audit_events_*`) theo bảng cha. Schema khác (`reports`, schema của plugin) không nằm trong tệp.
- Test chỉ kiểm việc có chủ và thư mục được khai còn tồn tại. `writers` **không** được đối chiếu với câu SQL: thêm một
  nơi ghi mới thì tự cập nhật YAML. Đối chiếu bằng máy (mức 2 của ARC-12) chưa làm.
