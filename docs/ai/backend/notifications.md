# Thông báo tới người dùng

Dùng thông báo lưu trong inbox khi người nhận cần xem lại sự kiện. Với phản hồi tức thời cho người đang thao tác, dùng [Toast](../../../web/packages/webkit-ui/src/components/Toast.tsx) và tránh hiển thị cùng một thông báo thành công hai lần.

1. Khai báo `capabilities.notify: true` hoặc dùng bundle `notify.send` trong [profile phù hợp](../../../contracts/core-api/profiles.yaml). Đăng ký loại thông báo với `Extensions.Notifications`, mã bắt đầu bằng ID plugin và dấu chấm. Xem [Inventory](../../../plugins/inventory/backend/module.go).
2. Xác định người nhận ở server, kiểm tra quyền xem nội dung và tài nguyên đích. Tạo [module.Notification](../../../go/module/deps.go) với `UserID`, `Type`, `Title`, `Body`, đường dẫn nội bộ `Link` nếu cần. Tránh đưa dữ liệu nhạy cảm vào tiêu đề hoặc `Data`.
3. Dùng `d.Notify.Send(ctx, tx, n)` trong transaction khi việc gửi phụ thuộc vào thay đổi nghiệp vụ. Trả lỗi cho caller để rollback nếu gửi là bắt buộc. Xem [implementation cho plugin](../../../go/internal/platform/pluginiso/deps.go).

Core đọc preference của nhiều loại bằng một truy vấn. PATCH gộp các mục theo thứ tự rồi upsert một lần trong transaction. Lỗi trong transaction hủy toàn bộ thay đổi. Sau commit, handler đọc lại để trả response. Lỗi lúc đọc lại không hoàn tác thay đổi đã lưu. [Handler preference](../../../go/internal/core/notify/http.go), [test transaction](../../../go/internal/core/notify/a3_prefs_atomic_test.go).

Kiểm tra đúng người nhận, đường dẫn ngoài ứng dụng bị từ chối, thiếu capability và không còn thông báo nếu transaction rollback. Nếu gửi từ job, bảo đảm retry không gửi lặp.
