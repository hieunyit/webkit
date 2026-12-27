# `go/platform/dataset`

Tier: stable. Nguồn: [dataset.go](../../../../go/platform/dataset/dataset.go). Test: [dataset_query_test.go](../../../../go/platform/dataset/dataset_query_test.go), [example_test.go](../../../../go/platform/dataset/example_test.go). Kiểu `DatasetSpec` ở [module-services](module-services.md#dataset). Hướng dẫn: [reporting](../../../en/guides/reporting.md).

Dựng và chạy SQL `GROUP BY` cho một `module.DatasetProvider`.

```go
type Querier interface{ Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) }
func Build(spec module.DatasetSpec, q module.DatasetQuery, src Source) (string, []any, error)
func Run(ctx context.Context, db Querier, spec module.DatasetSpec, q module.DatasetQuery, src Source) (*module.DatasetResult, error)
```

| `Source` | Ý nghĩa |
|---|---|
| `From` | Mệnh đề FROM (có alias, JOIN). |
| `Where`, `Args` | Điều kiện cố định, ví dụ scope của actor; dùng `$1..$len(Args)`. |
| `Columns`, `Metrics` | Tên trong spec → biểu thức SQL tin cậy. |
| `Time` | Cột timestamptz thô mà khoảng `[From, To)` áp vào; bắt buộc khi spec có `TimeDimension`. |
| `MinCount` | Lớn hơn 0 thì bỏ nhóm ít dòng hơn (che số nhỏ). |

`q` phải đã qua `spec.Normalize` (registry làm sẵn). Giá trị lọc luôn là tham số bind. `Run` lấy `Limit+1` dòng để đặt `Truncated`.

```go
func (d resourcesDataset) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	set, err := d.m.deps.Authz.ScopeFilter(ctx, "resource:read", "customer")
	if err != nil {
		return nil, err
	}
	src := dataset.Source{From: "inventory.resources r",
		Columns: map[string]string{"kind": "r.kind"}, Metrics: map[string]string{"count": "count(*)"}}
	if !set.All {
		src.Where, src.Args = []string{"r.scope_id = ANY($1)"}, []any{set.IDs}
	}
	return dataset.Run(ctx, d.m.pool, d.Dataset(), q, src)
}
```

## Bẫy

Quên điều kiện scope trong `Where` làm lộ số liệu của scope khác. Chiều kiểu `date` phải là biểu thức kiểu date (ví dụ `(a.occurred_at AT TIME ZONE 'UTC')::date`).
