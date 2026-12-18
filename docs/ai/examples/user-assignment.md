# Gán người dùng cho bản ghi

`inventory` lưu người phụ trách bằng `owner_user_id`. Dùng mẫu này khi thêm người xử lý phiếu. Chốt trước ai được phép gán, người nào đủ điều kiện nhận và có cho phép bỏ gán hay không.

1. Lưu UUID trong schema plugin. Khai báo quyền đọc core tối thiểu trong [manifest mẫu](../../../plugins/inventory/plugin.yaml). Dùng `Deps.Users.Get` để kiểm tra người nhận và trả lỗi validation tại trường tương ứng với UUID không tồn tại. Xem [`checkOwner`](../../../plugins/inventory/backend/store.go). Nếu nghiệp vụ yêu cầu tài khoản đang hoạt động hoặc thành viên cùng khách hàng, kiểm tra điều kiện đó ở server.
2. Khai báo trường trong OpenAPI và quy ước PATCH. Phân biệt bỏ trường và gửi `null` nếu hỗ trợ bỏ gán. Kiểm tra quyền với bản ghi theo scope, xử lý If-Match rồi ghi thay đổi và audit trong một transaction. Xem [tạo/sửa của inventory](../../../plugins/inventory/backend/handlers.go).
3. Nối bộ chọn của giao diện vào nguồn danh sách người dùng mà người thao tác có quyền truy cập. Gửi UUID đã chọn qua client typed. Nếu cần hiển thị tên trong danh sách, đọc theo lô như `expandOwners` và xử lý trường hợp thiếu dữ liệu mở rộng. Thêm bản dịch hai ngôn ngữ.
4. Chạy `make plugin-sync`, `make plugin-preflight` và `go test -count=1 ./plugins/<id>/backend/...` với DB test. Kiểm tra gán thành công, UUID lạ, người nhận ngoài phạm vi nghiệp vụ, phiên bản cũ và audit diff. Nếu quyền sở hữu liên quan xóa tài khoản, đối chiếu [transfer và DSAR](../../../plugins/inventory/backend/ext.go).
