# Batch và Idempotency-Key

## Idempotency-Key

Framework tự xử lý, module không phải viết gì. Áp dụng cho POST, PUT, PATCH, DELETE của người đã đăng nhập (bỏ qua `/auth/*`).

- Header `Idempotency-Key` là UUID; sai là 400 `invalid_request`.
- Gửi lại cùng key và cùng request (người gọi, method, path, query, body) trong 24 giờ: trả lại response cũ kèm `Idempotent-Replayed: true`.
- Cùng key khác nội dung: 422 `idempotency_key_reused`. Đang chạy: 409 `idempotency_key_in_progress`.
- Không lưu (gửi lại sẽ chạy lại): 5xx, 401, 403, 412, 415, 428, 429.
- Response lớn hơn 1 MiB hoặc route `module.NoReplayStore()` không lưu được; gửi lại sau thành công trả 422.

Idempotency không thay cho ràng buộc trong database, và không áp cho [job](jobs.md) hay [event](events.md).

## Bulk action: `platform/batch`

`POST /<collection>:batch<Action>`, tối đa 200 mục. Body là `{"ids":[...]}`, `{"filter":{...}}` hoặc `{"items":[{"id":..,"version":..}]}`, thêm tham số riêng.

```go
r.Batch("/resources:batchDelete", batch.Handler(batch.Spec[batch.None]{
	Deps:       func() module.Deps { return m.deps },
	Permission: "resource:archive",                     // kiểm trên scope TỪNG đối tượng
	Scope:      m.batchScopes,                          // ids -> scope trong một query
	Lock:       batch.LockRows("inventory.resources"),
	Versions:   batch.RowVersions("inventory.resources"),
	Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
		return m.deleteIn(ctx, tx, id)
	},
}), module.Require("resource:archive"), module.AnyScope(scopeKind))
```

| Field | Ý nghĩa |
|---|---|
| `Mode` | `batch.AllOrNothing` (mặc định) hoặc `batch.PerItem` |
| `Max` | thấp hơn 200 nếu cần |
| `Permission`, `MorePermissions` | quyền kiểm trên mỗi đối tượng |
| `Scope` | id không trả về coi như không có |
| `Validate` | kiểm tham số chung |
| `Filter`, `FilterKeys` | hỗ trợ "chọn tất cả N kết quả" |
| `Versioned`, `Versions` | bắt `items` có version; `Apply` gọi `batch.CheckVersion`; `ids`/`filter` là 428 |
| `Apply` | một đối tượng trong tx; trả `Change` để audit (cùng `batch_id`) |

Việc ngoài database (mail, gọi API) đặt trong `batch.AfterCommit(ctx, fn)`.

Response `PerItem`: 200 `{batch_id, mode, total, succeeded, failed, results:[{id, status, code, message}]}`. `AllOrNothing` có lỗi: 422 `batch_failed` kèm `errors[]`, không gì được ghi. Quá giới hạn: 422 `batch_too_large`.

## Test

Một mục ngoài scope (kết quả `not_found`), một mục sai trạng thái, và chế độ dùng. Ví dụ: [`batch_test.go`](../../../plugins/inventory/backend/batch_test.go).

## Sai lầm hay gặp

- Viết logic riêng cho bulk. Tách hàm một đối tượng để dùng chung với endpoint đơn.
- Gọi mail trực tiếp trong `Apply`: chạy cả khi rollback.

## Nguồn

[`batch`](../../../go/platform/batch), [`idempotency`](../../../go/platform/idempotency), [hợp đồng HTTP](../../vi/guides/bulk-actions.md), [`batch.go`](../../../plugins/inventory/backend/batch.go).
