# `go/platform/query`

Tier: stable. Nguồn: [filter.go](../../../../go/platform/query/filter.go). Test: [filter_test.go](../../../../go/platform/query/filter_test.go), [example_test.go](../../../../go/platform/query/example_test.go).

Đổi query string thành điều kiện SQL tham số hoá. Tên cột chỉ lấy từ `Schema` bạn viết; giá trị người dùng luôn là `$n`. Thường bạn dùng qua [pagination](pagination.md).

```go
type Schema struct {
	Fields          map[string]FieldSpec // tham số -> cột tin cậy
	LabelColumn     string               // label=k:v, label=k
	AttrsColumn     string               // attrs.<name>=v
	AttrsFilterable map[string]bool
	SearchColumns   []string             // q= (ILIKE, tối thiểu 2 ký tự)
	SortFields      map[string]string    // order_by -> cột
	DefaultSort     []SortTerm
	IDColumn        string               // cột phá hoà, mặc định "id"
	ScopeSQL        func(sq ScopeQuery, argIndex int) (string, []any, error)
}
type FieldSpec struct {
	Column  string
	Kind    FieldKind // KindString, KindInt, KindBool, KindUUID, KindTime
	Enum    []string
	TimeCol bool      // bật <name>_after, <name>_before
}
func (s Schema) Parse(vals url.Values, startArg int) (Result, error)
func KeysetCondition(sorts []SortTerm, values []any, startArg int) (string, []any, int, error)
```

`Result`: `WhereSQL` (không có chữ `WHERE`), `OrderBySQL`, `Args`, `NextArg`, `Sorts`, `Scope`, `FilterChecksum`.

## Cú pháp và lỗi

- `status=a,b` là `= ANY`. `order_by=-updated_at,name`; luôn thêm cột id ở cuối.
- `<name>_after` là `>=`, `<name>_before` là `<`, giá trị RFC 3339.
- `scope=<module>.<type>:<uuid>&recursive=true|false` (mặc định `true`). `ScopeSQL == nil` thì scope được parse nhưng **không lọc**.
- Tham số dành riêng: `page_size`, `page_token`, `include_total`, `include_hidden_count`, `order_by`, `fields`, `expand`, `label`, `scope`, `recursive`, `q`.
- Tham số lạ, giá trị ngoài `Enum`, sai kiểu, sort không khai: 400 `invalid_request`.

```go
res, err := s.Parse(url.Values{"status": {"active"}, "q": {"db"}, "order_by": {"-name"}}, 1)
// res.WhereSQL:   r.status = $1 AND (r.name ILIKE $2 ESCAPE '\')
// res.OrderBySQL: r.name DESC, r.id ASC
```

## Bẫy

- `Column` là SQL tin cậy: không bao giờ ghép từ input.
- Đặt tên filter kết thúc bằng `_after`/`_before` sẽ bị hiểu là lọc khoảng thời gian.
- Query string thêm tham số bất kỳ (ví dụ chống cache) bị 400.
