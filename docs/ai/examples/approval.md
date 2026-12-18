# Phê duyệt phiếu trong plugin

Đây là thiết kế đề xuất cho nghiệp vụ phê duyệt. Repo có cơ chế [duyệt capability plugin](../../guides/plugins.md). Ví dụ này dùng CRUD và audit của inventory để xây dựng luồng riêng cho phiếu.

1. Quy định các chuyển trạng thái `draft → pending` qua `submit`, rồi `pending → approved` hoặc `pending → rejected`. Xác định người gửi, người duyệt theo scope, điều kiện tự duyệt và lý do từ chối. Lưu trạng thái, phiên bản và thông tin quyết định trong schema plugin.
2. Khai báo action như `POST /requests/{id}:approve` và quyền tương ứng trong [manifest](../../../plugins/inventory/plugin.yaml), module và OpenAPI. Tham khảo [đăng ký route](../../../plugins/inventory/backend/module.go) và [action archive](../../../plugins/inventory/backend/handlers.go).
3. Trong transaction, đọc bản ghi theo scope với khóa hàng, kiểm tra If-Match và quyền người duyệt rồi kiểm tra chuyển trạng thái. Cập nhật trạng thái, version và người ra quyết định. Ghi audit qua [`module.Write`](../../../go/module/write.go). Khi hai người quyết định cùng lúc, chỉ một chuyển trạng thái được lưu. Xác định mã lỗi cho trạng thái hiện tại và phiên bản cũ trong OpenAPI.
4. Hiển thị hành động theo quyền và trạng thái, yêu cầu lý do nếu từ chối và tải lại phiếu khi version cũ. Chạy `make plugin-sync` và `make plugin-preflight`. Chạy `go test -count=1 ./plugins/<id>/backend/...` trên DB test cho luồng hợp lệ, tự duyệt, sai scope, hai yêu cầu đồng thời và rollback khi audit lỗi. Đối chiếu [test vòng đời và audit](../../../plugins/inventory/backend/module_test.go).
