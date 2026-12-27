# Job nền và lịch cron

Dùng job cho việc chậm, việc gọi ra ngoài, việc định kỳ, hoặc việc cần thử lại. Request chỉ enqueue rồi trả về.

## API

```go
type JobHandler struct {
	Name       string
	Schedule   string // cron, "" = chỉ chạy khi enqueue
	Handle     func(ctx context.Context, j module.Job) error
	Obligation bool          // vẫn chạy khi plugin bị tắt (nghĩa vụ dữ liệu)
	Timeout    time.Duration // 0 = jobs.handler_timeout (mặc định không giới hạn)
	Lease      time.Duration // 0 = jobs.lease_duration (5m), tối thiểu 5s
}
type Job struct{ ID uuid.UUID; Name string; Payload json.RawMessage; Attempt int }

type Jobs interface {
	Enqueue(ctx context.Context, tx pgx.Tx, r module.EnqueueRequest) error
}
type EnqueueRequest struct {
	Name    string
	Payload any
	RunAt   time.Time
	Key     string // chống trùng
}
```

Plugin khai tên job ở `capabilities.jobs` (bắt đầu bằng id). Job trùng tên nhưng thuộc module khác không được chạy.

## Ví dụ

```go
func (m *InventoryModule) Jobs() []module.JobHandler {
	return []module.JobHandler{{
		Name: "inventory.attachments_reconcile", Schedule: "*/5 * * * *",
		Handle: func(ctx context.Context, _ module.Job) error {
			_, err := m.attachmentRunner().Reconcile(ctx, 5*time.Minute, 100, 7*24*time.Hour)
			return err
		},
	}}
}
```

Enqueue cùng transaction:

```go
err := m.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
	// ... ghi
	return m.deps.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{
		Name: "inventory.notify_owner", Payload: map[string]any{"id": id}, Key: "owner:" + id.String(),
	})
})
```

`Key` chỉ chống trùng khi job cùng tên còn `queued` hoặc `running`; enqueue trùng trả nil và không tạo thêm.

## Cron

Năm trường, giờ UTC: phút, giờ, ngày trong tháng, tháng, thứ (0-6, 0 là Chủ nhật). Hỗ trợ `*`, khoảng, danh sách, bước; không có tên tháng hay thứ. Ngày trong tháng và thứ phải **cùng** khớp. Mỗi slot chỉ enqueue một lần dù nhiều replica. Plugin bị tắt thì slot bị bỏ qua, không dồn lại. Xem [`cron.go`](../../../go/internal/core/jobs/cron.go).

## Hành vi

- Ít nhất một lần: handler phải idempotent. `Attempt` bắt đầu từ 1.
- Lỗi thì thử lại, backoff 2s gấp đôi tối đa 10 phút, mặc định 5 lần, rồi `failed`.
- Lease được gia hạn khi handler chạy. Tiến trình chết thì job được nhận lại, tính thêm một lần.
- `ctx` bị huỷ khi hết `Timeout`, khi shutdown. Truyền `ctx` xuống mọi lời gọi. Lỗi quá hạn có mã `handler_timeout`.
- `jobs.concurrency` mặc định 4.
- Quản trị: `GET /jobs`, `:cancel`, `:retry`.
- Lỗi của handler chỉ phần công khai được lưu; chi tiết ở log.

Goroutine nền trong plugin dùng `d.Go(name, fn)`, không dùng `go` trần: có recover, nhãn plugin và dừng khi plugin tắt.

## Lỗi

| Tình huống | Kết quả |
|---|---|
| Handler có tên chưa khai trong `capabilities.jobs` | plugin bị đánh dấu `failed` |
| Enqueue tên chưa khai | lỗi, tx rollback |
| Không có handler trong bản build | job chờ; sau `jobs.unregistered_fail_after` (24h) thì `failed` (`unregistered_job`) |
| Plugin tắt | job chờ (trừ `Obligation`) |

## Test

Gọi `Handle(ctx, module.Job{Payload: ...})` trực tiếp, chạy hai lần. Với `Clock` giả dùng [`moduletest`](testing.md).

## Sai lầm hay gặp

- Enqueue trước khi commit: worker không thấy dữ liệu.
- Payload chứa secret hoặc cả bản ghi. Lưu id.
- Đặt `Lease` ngắn hơn thời gian chạy mà không tôn trọng `ctx`.

## Nguồn

[`jobs.go`](../../../go/internal/core/jobs/jobs.go), [lease của job](../../vi/guides/module-authoring.md#lease-của-job), [mở rộng hàng đợi](../../en/guides/job-queue-scaling.md).
