# Event outbox và subscription

Dùng event khi một thay đổi cần kích hoạt việc khác (dọn tệp, đồng bộ, phản ứng của module khác). Event được lưu trong outbox cùng transaction với dữ liệu, nên không mất và không phát khi rollback. Giao hàng **ít nhất một lần**: handler phải idempotent. Cần một việc có hẹn giờ hoặc thử lại riêng thì dùng [job](jobs.md).

## API

```go
type Events interface {
	Publish(ctx context.Context, tx pgx.Tx, eventType string, data any) error
}
type Subscription struct {
	Name      string // duy nhất, nên "<id>.<việc>"
	Event     string
	Handle    func(ctx context.Context, e module.Event) error
	Timeout   time.Duration
	Unordered bool
}
type Event struct {
	ID         uuid.UUID
	Type       string
	Source     string
	OccurredAt time.Time
	Data       json.RawMessage
}
```

Manifest của plugin khai cả hai phía:

```yaml
capabilities:
  events_publish: ["inventory.resource.*", inventory.attachment.deleted]
  events_subscribe: [inventory.attachment.deleted]
```

## Phát

Trong thao tác ghi, đặt `Change.Event` và `Change.Data` ([Audit](audit.md)). Phát riêng:

```go
err := m.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
	// ... ghi dữ liệu
	return m.deps.Events.Publish(ctx, tx, "inventory.attachment.deleted", map[string]any{"attachment_id": id})
})
```

`tx` nil thì framework tự mở tx riêng: chỉ dùng khi không có dữ liệu cần nhất quán. Payload chỉ cần id; consumer đọc lại dữ liệu hiện tại.

## Đăng ký

```go
func (m *InventoryModule) Events() []module.Subscription {
	return []module.Subscription{{
		Name: "inventory.attachment_cleanup", Event: "inventory.attachment.deleted", Handle: m.cleanupAttachment,
	}}
}

func (m *InventoryModule) cleanupAttachment(ctx context.Context, e module.Event) error {
	var d struct{ AttachmentID uuid.UUID `json:"attachment_id"` }
	if err := json.Unmarshal(e.Data, &d); err != nil {
		return err
	}
	// đã xoá rồi thì trả nil
	return nil
}
```

Event được phát tới các subscription mà bản build đang chạy đã đăng ký tại lúc phát.

## Hành vi

- Lỗi hoặc panic thì thử lại, backoff tăng dần (2s, gấp đôi, tối đa 10 phút), tối đa 5 lần; sau đó delivery ở trạng thái `failed`.
- `Timeout`: xem [timeout cho job và subscriber](../../vi/guides/module-authoring.md#timeout-cho-job-và-subscriber).
- `events.concurrency` (mặc định 1) tăng số dispatcher. Subscription không đặt `Unordered` thì một tiến trình chạy một delivery có thứ tự tại một thời điểm; thử lại vẫn có thể làm lệch thứ tự, nên đừng dựa vào thứ tự. Xem [nhiều dispatcher](../../vi/guides/module-authoring.md#nhiều-dispatcher-event).
- Plugin bị tắt thì delivery của nó chờ, không mất.

## Lỗi

| Tình huống | Kết quả |
|---|---|
| Phát loại chưa khai trong `events_publish` | `Publish` trả lỗi (capability hoặc quyền PostgreSQL), tx rollback, HTTP 500 |
| Đăng ký loại chưa khai trong `events_subscribe` | plugin bị đánh dấu `failed` (vi phạm capability) |
| Handler lỗi | thử lại rồi `failed`; không ảnh hưởng người phát |

## Test

Gọi handler trực tiếp với `module.Event{Data: ...}`, chạy hai lần để chứng minh idempotent. Test luồng đầy đủ cần PostgreSQL: [`jobs_test.go`](../../../go/internal/core/jobs/jobs_test.go).

## Sai lầm hay gặp

- Phát sau commit.
- Handler gửi mail hoặc gọi API ngoài mà không chống lặp.
- Đưa toàn bộ bản ghi (có PII) vào `data`.

## Nguồn

[`module.go`](../../../go/module/module.go), [`jobs.go`](../../../go/internal/core/jobs/jobs.go), [ví dụ saga xoá tệp](../../vi/guides/module-authoring.md#saga-qua-event-xoá-tệp-đính-kèm-inventory).
