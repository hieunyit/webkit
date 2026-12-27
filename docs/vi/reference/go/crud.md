# `go/platform/crud`

Tier: stable. Nguồn: [crud.go](../../../../go/platform/crud/crud.go), [import.go](../../../../go/platform/crud/import.go). Test: [crud_test.go](../../../../go/platform/crud/crud_test.go), [example_test.go](../../../../go/platform/crud/example_test.go).

Trợ giúp phía ghi: diff cho audit, áp merge patch, đọc-sửa-ghi có khoá dòng, import theo khoá tự nhiên. Quyền, transaction và audit vẫn do module lo.

## Diff và Apply

```go
func Diff[T any](before, after T, fields ...string) map[string]any // {"before":{...},"after":{...}} hoặc nil
func Apply(dst, patch any) error
```

- `Diff` so theo tên JSON, bỏ trường `json:"-"`. `fields` giới hạn phạm vi so.
- `Apply`: con trỏ khác nil thì gán; `map[string]*V` thì trộn, giá trị `null` là xoá khoá. Struct patch là **allowlist** các trường ghi được.
- JSON `null` không xoá được trường qua `*V` (giải mã như vắng mặt); xử lý riêng.
- Trường patch không khớp `dst` là lỗi lập trình (trả error).

## Rows: khoá, kiểm If-Match, lưu

```go
type Rows[T any] struct {
	Lock    func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (T, error) // SELECT ... FOR UPDATE; không có thì 404
	Store   func(ctx context.Context, tx pgx.Tx, next T) (T, error)       // tăng version; thua race thì 412
	Version func(T) int64
}
func (s Rows[T]) Update(r *http.Request, tx pgx.Tx, id uuid.UUID, edit func(next *T) error, fields ...string) (T, map[string]any, error)
func (s Rows[T]) Preview(r *http.Request, tx pgx.Tx, id uuid.UUID, edit func(next *T) error) (T, error)
func (s Rows[T]) Apply(ctx context.Context, tx pgx.Tx, cur T, edit func(next *T) error, fields ...string) (T, map[string]any, error)
```

`Update` khoá dòng, kiểm `If-Match` (428/412), chạy `edit` trên bản sao, chỉ `Store` khi diff khác rỗng. Diff `nil` nghĩa là không đổi: trả `Change` nil, version không tăng. `edit` phải **thay** map/slice, không sửa tại chỗ (`Apply` đã làm vậy). `Preview` không lưu. `Apply` không kiểm If-Match (dùng trong batch, import).

```go
res, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
	res, diff, err := m.rows().Update(r, tx, id, func(next *Resource) error { return crud.Apply(next, &patch) })
	return res, change("update", res, "", diff), err // change trả nil khi diff nil
})
```

Xem [inventory handlers](../../../../plugins/inventory/backend/handlers.go).

## Import theo khoá tự nhiên

```go
func ImportKind[T any](s ImportSpec[T]) module.ImportKindV2
```

`ImportSpec[T]`: `Code`, `Permission`, `Columns`, `KeyColumn`, `ExistsMessage`, `Parse`, `Find`, `Merge`, `DiffFields`, `Insert`, `Update`. Đưa kết quả vào `Extensions.ImportKinds`. Chế độ `create_only` (khoá đã có thì dòng lỗi) và `upsert`; adapter quyết định tạo/cập nhật/không đổi và lập lại kế hoạch trong transaction commit. `Find` nhận `tx == nil` lúc preview. `Insert`/`Update` tự ghi audit bằng `Deps.Record`.
