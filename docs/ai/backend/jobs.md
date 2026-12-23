# Job nền và lịch cron

Khai báo `Jobs() []module.JobHandler`. Mỗi handler có `Name` duy nhất và `Handle func(context.Context, module.Job) error`. Đặt `Schedule` bằng biểu thức cron cho tác vụ định kỳ, để trống cho job chỉ chạy khi enqueue. `Job.Payload` là `json.RawMessage`, `Job.Attempt` là số lần thử hiện tại. [JobHandler](../../../go/module/module.go), [Jobs](../../../go/module/deps.go).

Ghi công việc đi kèm mutation bằng `d.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{Name: "inventory.refresh", Payload: payload, Key: key})` trong chính transaction ghi nghiệp vụ. Truyền `nil` cho tx khi job độc lập. `RunAt` bằng zero chạy sớm nhất có thể. `Key` là khóa dedupe tùy chọn cho job đang hoạt động.

Handler phải idempotent vì job có thể chạy lại sau lỗi hoặc khi worker mất lease. Dùng ID nghiệp vụ và trạng thái bền vững để nhận biết bước đã hoàn tất. Tôn trọng context cancellation: `Timeout` trên handler (hoặc `jobs.handler_timeout`, mặc định không có) huỷ context khi quá hạn, xem [cách chọn timeout](../../guides/module-authoring.md#timeout-cho-job-và-subscriber-n-08). Trả lỗi khi xử lý thất bại để worker quản lý retry. Dùng `Obligation` cho nghĩa vụ dữ liệu của plugin cần tiếp tục ngay cả khi plugin bị vô hiệu. [Worker](../../../go/internal/core/jobs/jobs.go).

Xem [cron reconcile của Inventory](../../../plugins/inventory/backend/module.go). Kiểm tra rollback không để lại job, enqueue trùng khóa đang hoạt động và chạy lại sau lỗi không lặp tác động. Chạy `go test ./go/internal/core/jobs`. [Test jobs](../../../go/internal/core/jobs/jobs_test.go).
