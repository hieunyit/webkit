# `go/platform/batch`

Tier: stable. Nguồn: [batch.go](../../../../go/platform/batch/batch.go). Test: [batch_test.go](../../../../go/platform/batch/batch_test.go), [example_test.go](../../../../go/platform/batch/example_test.go). Hướng dẫn: [bulk-actions](../../guides/bulk-actions.md). Mẫu: [inventory batch](../../../../plugins/inventory/backend/batch.go).

Biến thao tác trên một đối tượng thành `POST /<collection>:batch<Action>`.

```go
r.Batch("/resources:batchDelete", batch.Handler(batch.Spec[batch.None]{
	Deps:       func() module.Deps { return m.deps },
	Permission: "resource:archive",
	Scope:      m.batchScopes,
	Lock:       batch.LockRows("inventory.resources"),
	Versions:   batch.RowVersions("inventory.resources"),
	Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
		return m.deleteIn(ctx, tx, id)
	},
}), module.Require("resource:archive"), module.AnyScope("customer"))
```

## Body và response

- `{"ids":[...], ...params}`; có `Filter` thì thêm `{"filter":{...}}`.
- Có `Versions`/`Versioned`: chỉ nhận `{"items":[{"id","version"}]}`. Gửi `ids`/`filter` hoặc thiếu `version` là 428.
- 200: `Response{batch_id, mode, total, succeeded, failed, results[]{id,status,code,message}}`.
- Hơn `Max` (mặc định và trần `MaxItems` = 200): 422 `batch_too_large` kèm `count`, `max`.
- `AllOrNothing` (mặc định): một đối tượng lỗi thì rollback hết, 422 `batch_failed` với `errors[]{id,code,message}`. `PerItem`: đối tượng lỗi bị bỏ, còn lại commit, trả 200.

## `Spec[P]`

| Trường | Ý nghĩa |
|---|---|
| `Deps` | Hàm trả `module.Deps` (đọc sau `Init`); cần `Tx` hoặc `DB`. |
| `Permission`, `MorePermissions` | Kiểm trên scope của **từng** đối tượng. `Permission` rỗng thì `Apply` phải tự kiểm quyền. |
| `Scope` | id → scope, một query. id vắng là `not_found` (người không có quyền nhận `permission_denied`). `nil`: kiểm toàn hệ thống. |
| `Validate` | Kiểm params một lần (422). Params giải mã nghiêm. |
| `Filter`, `FilterKeys` | "Chọn tất cả khớp bộ lọc". `FilterKeys` là allowlist bắt buộc; filter rỗng hoặc khoá lạ là 422. `Filter` phải áp cả quyền. |
| `Lock` | Khoá dòng theo thứ tự id (`LockRows(table)`). |
| `Versions` / `Versioned` | So version trên dòng đã khoá (`RowVersions(table)`), hoặc `Apply` tự gọi `CheckVersion(ctx, current)`; quên gọi là 500. |
| `Apply` | Sửa một đối tượng trong `tx` (savepoint). `*apierr.Error` 4xx làm hỏng riêng đối tượng đó; lỗi khác huỷ cả request. Trả `Change` thì gói ghi audit kèm `batch_id`. |
| `Finish` | Chạy một lần sau cùng trong transaction. |
| `Reapplicable` | Cho batch lớn giữ dưới 64 subtransaction; `Apply` có thể chạy lại, nên chỉ bật khi mọi thay đổi đi qua `tx` và kết quả tất định. |
| `TargetType` | Loại đối tượng trong audit từ chối. |

`table` của `LockRows`/`RowVersions` phải là hằng của module (được ghép vào SQL). `AfterCommit(ctx, fn)` chạy `fn` sau khi commit (gửi mail); `ID(ctx)` trả batch id; `TooLarge(count, max)` dựng lỗi 422. `CodePreconditionFailed` đã deprecated, dùng `CodeETagMismatch`.

## Bẫy

- Side effect trực tiếp trong `Apply` không rollback được: dùng `AfterCommit`.
- Đối tượng nào cũng phải qua đúng hàm và kiểm quyền như route đơn.
