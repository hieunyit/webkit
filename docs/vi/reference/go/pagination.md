# `go/platform/pagination`

Tier: stable. Nguồn: [pagination.go](../../../../go/platform/pagination/pagination.go), [list.go](../../../../go/platform/pagination/list.go), [keyset.go](../../../../go/platform/pagination/keyset.go), [offset.go](../../../../go/platform/pagination/offset.go), [fields.go](../../../../go/platform/pagination/fields.go). Test: [list_spec_test.go](../../../../go/platform/pagination/list_spec_test.go), [example_test.go](../../../../go/platform/pagination/example_test.go).

Mọi list trả `Page[T]`: `items`, `next_page_token`, `total_size` (khi `include_total=true`), `hidden_count` (khi `include_hidden_count=true`). Page token là chuỗi mờ, ký HMAC, gắn với bộ lọc và sort.

`page_size` mặc định 50 (`DefaultPageSize`), tối đa 200 (`MaxPageSize`); lớn hơn bị cắt, không phải số dương thì 400. `limits.page_size_max` chỉ hạ được trần.

## ServeList: list của module

```go
func ServeList[T any](w http.ResponseWriter, r *http.Request, codec module.PageCodec, s query.Schema, src ListSource[T])
func RunList[T any](r *http.Request, codec module.PageCodec, s query.Schema, src ListSource[T]) (Page[T], *List, error)

type ListSource[T any] struct {
	Prepare func(ctx context.Context, l *List) error // thêm điều kiện, ví dụ scope
	Fetch   func(ctx context.Context, where string, args []any, orderBy string, limit int) ([]T, error)
	Count   func(ctx context.Context, where string, args []any) (int64, error) // cho total_size, hidden_count
	Key     func(item T, field string) any // nil: đọc theo tag db, rồi json
	Expand  map[string]func(ctx context.Context, items []T) error
	Fields  []string // allowlist ?fields=
}
```

`codec` là `Deps.Pages`; `nil` thì 500. Lọc và sort theo [query.Schema](query.md). `limit` truyền vào `Fetch` đã là `PageSize+1`. **Cột sort phải `NOT NULL`.**

```go
func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	pagination.ServeList(w, r, m.deps.Pages, listSchema, pagination.ListSource[Resource]{
		Prepare: func(ctx context.Context, l *pagination.List) error {
			set, err := m.deps.Authz.ScopeFilter(ctx, "resource:read", "customer")
			l.AndScope(set, "r.scope_id")
			return err
		},
		Fetch: m.queryResources, // SELECT ... WHERE <where> ORDER BY <orderBy> LIMIT <limit>
		Count: m.countResources,
	})
}
```

Trên `*List`: `And(cond, args...)` (placeholder đánh số từ `NextArg()`), `Arg(v)`, `AndScope(set, column)`, `AndScopeCond(cond, args...)`. Dùng `AndScope*` cho điều kiện quyền: dòng bị nó loại được đếm vào `hidden_count`; người không có scope nào thì không lộ số đếm. `total_size` chỉ chạy `count` khi kết quả dài hơn một trang. Tự dựng query thì dùng `ParseList`, `Where()`, `CountWhere()`, `OrderBy()`, `Limit()`, `ListPage`.

## fields, expand, đối tượng đơn

```go
func ServeOne[T any](w http.ResponseWriter, r *http.Request, item T, o One[T]) // One{Fields, Expand}
func Project(v any, paths []string) (map[string]any, error)
func ProjectItems(r *http.Request, resp map[string]any, allow []string) error
func CheckFields(fields, allow []string) error
```

`Fields` nhận tên JSON, đường dẫn chấm, hoặc `name.*`; `id` luôn được giữ. Ngoài allowlist, hoặc `expand` lạ khi có `Expand`, là 400. Không khai allowlist thì tham số bị bỏ qua.

## Danh sách đã nạp sẵn

```go
func Slice[T any](r *http.Request, module string, items []T, filter ...string) (Page[T], error)
func WriteSlice[T any](w http.ResponseWriter, r *http.Request, module string, items []T, filter ...string)
```

Cho danh sách nhỏ, thứ tự ổn định, đã ở trong bộ nhớ (phân trang theo offset). Truyền mọi giá trị lọc vào `filter` để token không dùng lại được dưới bộ lọc khác.

## Mức thấp

`SortCol`, `OrderBy`, `SelectKeys`, `KeysetParams`, `KeysetWhere`, `KeysetNext`, `EncodeKeyset`/`DecodeKeyset`, `EncodeOffset`/`DecodeOffset`, `OffsetParams`, `FilterHash`, `KeyFor`, `NewKeysetCodec`, `ParseRequest`, `NewPage`. Khoá ký lấy từ `WEBKIT_KEYS_PAGE_TOKEN`; thiếu thì `KeyFor` dùng hằng chỉ hợp cho dev.

## Lỗi

Token bị sửa, hoặc dùng lại với lọc/sort khác: 400 `invalid_request`.
