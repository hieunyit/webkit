# `go/platform/twophase`

Tier: **experimental** (có thể đổi ở bản MINOR). Nguồn: [twophase.go](../../../../go/platform/twophase/twophase.go). Test: [twophase_test.go](../../../../go/platform/twophase/twophase_test.go), [example_test.go](../../../../go/platform/twophase/example_test.go). Mẫu: [inventory attachments](../../../../plugins/inventory/backend/attachments.go).

Dùng khi một thao tác ghi cả DB và thứ bên ngoài (Storage, HTTP). Bản ghi `pending` → `committed` giúp an toàn khi crash. Không cần nếu mọi thứ ở trong một transaction (dùng `module.Write`).

## Cách chạy

1. Transaction 1: chèn operation `pending` (duy nhất theo `kind` + key) và chạy `prepare`.
2. `External` chạy **ngoài** transaction. Phải idempotent theo `Op.ID`.
3. Transaction 2: `Commit` và đánh dấu `committed`.

Lỗi hoặc crash để lại `pending`. Reconciler thử lại tới `MaxAttempts` (mặc định 5), rồi: `rolling_back` → `Undo` (ngoài transaction, hạn 1 phút) → `Rollback` → `rolled_back`.

```go
type Handler struct {
	External    func(ctx context.Context, op Op) error              // bắt buộc
	Commit      func(ctx context.Context, tx pgx.Tx, op Op) error   // bắt buộc
	Undo        func(ctx context.Context, op Op) error              // idempotent, kể cả khi External chưa chạy
	Rollback    func(ctx context.Context, tx pgx.Tx, op Op) error
	MaxAttempts int
}
type Runner struct {
	Tx       module.TxRunner
	Table    string // "<schema>.<name>"
	Handlers map[string]Handler
	Log      *slog.Logger
	Now      func() time.Time
}
func Schema(table string) string // DDL, đặt vào migration
func (r *Runner) Run(ctx context.Context, kind, key string, payload any, prepare func(ctx context.Context, tx pgx.Tx, op Op) error) (Op, error)
func (r *Runner) RunWith(ctx context.Context, kind, key string, payload any, prepare func(ctx context.Context, tx pgx.Tx, op Op) error, external func(ctx context.Context, op Op) error) (Op, error)
func (r *Runner) Abort(ctx context.Context, op Op) error
func (r *Runner) Reconcile(ctx context.Context, olderThan time.Duration, limit int, keep time.Duration) (Result, error)
func (r *Runner) Job(name, schedule string, grace time.Duration) module.JobHandler
func Permanent(err error) error
```

- `key == ""`: khoá ngẫu nhiên, không chống trùng. Gọi lại cùng key: `pending` được chạy tiếp, `committed` trả `Replayed=true`, đã rollback là `ErrRolledBack`.
- `RunWith`: bước chỉ chạy được trong request (stream body). Khi đó `Handler.External` là việc reconciler làm: kiểm bước đã xảy ra chưa (`Storage.Stat`), không có thì `Permanent`.
- `Permanent(err)`: rollback ngay, không thử lại. `ErrUnknownKind`: thiếu handler.
- `Job` mặc định chạy `*/5 * * * *`, grace 5 phút, xử lý tối đa 100, xoá bản ghi xong sau 7 ngày (key hết chống trùng). Plugin phải khai tên job trong `capabilities.jobs`.
- `Op.Decode(&v)` đọc payload.

```go
runner := &twophase.Runner{Tx: m.deps.Tx, Table: "items.pending_ops", Handlers: map[string]twophase.Handler{
	"report.send": {External: m.sendReport, Commit: m.commitReport},
}}
op, err := runner.Run(ctx, "report.send", key, payload, nil)
```

Đăng ký `runner.Job("items.reconcile", "", 0)` trong `Jobs()` để có reconciler. Thiếu nó, operation kẹt mãi.
