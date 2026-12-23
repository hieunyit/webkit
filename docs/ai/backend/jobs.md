# Job nền và lịch cron

[Parser core](../../../go/internal/core/jobs/cron.go) dùng 5 trường theo phút và tính mốc kế tiếp theo UTC. Điều kiện ngày trong tháng và thứ phải cùng khớp. Nếu cần lịch theo múi giờ IANA, chốt cách xử lý DST và kiểm thử riêng. `Deps.Jobs` chỉ công bố `Enqueue`.

Khai báo `Jobs() []module.JobHandler`. Mỗi handler có `Name` duy nhất và `Handle func(context.Context, module.Job) error`. Khai báo tên trong `capabilities.jobs` nếu là plugin. Đặt `Schedule` bằng biểu thức cron cho tác vụ định kỳ, để trống cho job chỉ chạy khi enqueue. `Job.Payload` là `json.RawMessage`, `Job.Attempt` là số lần thử hiện tại. [JobHandler](../../../go/module/module.go), [Jobs](../../../go/module/deps.go).

Ghi công việc đi kèm mutation bằng `d.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{Name: "inventory.refresh", Payload: payload, Key: key})` trong chính transaction ghi nghiệp vụ. Truyền `nil` cho tx khi job độc lập. `RunAt` bằng zero chạy sớm nhất có thể. `Key` chống enqueue trùng theo cặp `(Name, Key)` khi job còn `queued` hoặc `running`. Dùng trạng thái nghiệp vụ để chống lặp sau khi job đã kết thúc. [Chỉ mục hàng đợi](../../../go/internal/migrations/core/202612010005_jobs_events.sql).

Handler phải idempotent vì job có thể chạy lại sau lỗi hoặc khi worker mất lease. Dùng ID nghiệp vụ và trạng thái bền vững để nhận biết bước đã hoàn tất. Tôn trọng context cancellation. Trả lỗi khi xử lý thất bại để worker quản lý retry. Job thường chỉ được nhận khi plugin và các plugin trong `requires` đều hoạt động. Dùng `Obligation` cho nghĩa vụ dữ liệu như retention hoặc dọn bản xuất. Worker vẫn áp giới hạn đồng thời và bỏ qua handler của plugin lỗi khi khởi tạo hoặc cấp dependency. [Worker](../../../go/internal/core/jobs/jobs.go), [cổng plugin](../../../go/internal/plugins/isolate.go).

Xem [cron reconcile của Inventory](../../../plugins/inventory/backend/module.go). Kiểm tra rollback không để lại job, enqueue trùng khóa đang hoạt động và chạy lại sau lỗi không lặp tác động. Chạy `go test ./go/internal/core/jobs`. [Test jobs](../../../go/internal/core/jobs/jobs_test.go).
