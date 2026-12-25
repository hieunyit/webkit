# Event outbox và subscription

Khai báo subscriber trong `Events() []module.Subscription`, với `Name` duy nhất, `Event` trùng tên loại phát và `Handle func(context.Context, module.Event) error`. Module event dùng dạng `<module>.<resource>.<verb>`. `module.Event` có `ID`, `Type`, `Source`, `OccurredAt` và `Data` dạng `json.RawMessage`. [Subscription](../../../go/module/module.go), [Events](../../../go/module/deps.go).

Khi mutation đã dùng `module.Write`, đặt `Change.Event` và `Change.Data`. Khi cần gọi trực tiếp, dùng `d.Events.Publish(ctx, tx, eventType, data)` với transaction đang ghi nghiệp vụ. Dispatcher nhận outbox đã commit và theo dõi delivery theo cặp event ID/subscription. [Write](../../../go/module/write.go), [dispatcher](../../../go/internal/core/jobs/jobs.go).

Giữ payload nhỏ, ưu tiên ID hoặc trường cần thiết cho consumer. Handler phải idempotent vì delivery là at-least-once. Có thể dùng `e.ID` với tên subscriber để ghi nhận xử lý trong cùng transaction của side effect phía consumer. Nếu xóa đối tượng đã thiếu, coi side effect đã hoàn tất nếu contract cho phép. Trả lỗi để dispatcher xử lý retry.

Subscription mặc định chạy lần lượt trong mỗi process. Chỉ khai `Unordered: true` khi handler không phụ thuộc thứ tự; nó chạy song song khi `events.concurrency` > 1. Xem [nhiều dispatcher event](../../guides/module-authoring.md#nhiều-dispatcher-event).

Xem [Inventory đăng ký cleanup](../../../plugins/inventory/backend/module.go) và [handler xóa attachment](../../../plugins/inventory/backend/attachments.go). Kiểm tra rollback không phát event và giao lặp không lặp side effect. [Test delivery](../../../go/internal/core/jobs/delivery_retry_reclaim_test.go).
