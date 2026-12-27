# `go/platform/dataset`

Tier: stable. Source: [dataset.go](../../../../go/platform/dataset/dataset.go). Tests: [dataset_query_test.go](../../../../go/platform/dataset/dataset_query_test.go), [example_test.go](../../../../go/platform/dataset/example_test.go). The `DatasetSpec` type is in [module-services](module-services.md#dataset). Guide: [reporting](../../guides/reporting.md).

Builds and runs the `GROUP BY` SQL of a `module.DatasetProvider`.

```go
type Querier interface{ Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) }
func Build(spec module.DatasetSpec, q module.DatasetQuery, src Source) (string, []any, error)
func Run(ctx context.Context, db Querier, spec module.DatasetSpec, q module.DatasetQuery, src Source) (*module.DatasetResult, error)
```

| `Source` | Meaning |
|---|---|
| `From` | The FROM clause (with aliases, JOINs). |
| `Where`, `Args` | Fixed conditions, such as the actor's scope; they use `$1..$len(Args)`. |
| `Columns`, `Metrics` | Name in the spec → trusted SQL expression. |
| `Time` | The raw timestamptz column that the range `[From, To)` applies to; required when the spec has a `TimeDimension`. |
| `MinCount` | Above 0, drops groups with fewer rows (hides small numbers). |

`q` must have gone through `spec.Normalize` (the registry does this). Filter values are always bind parameters. `Run` fetches `Limit+1` rows to set `Truncated`.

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

## Pitfalls

Forgetting the scope condition in `Where` leaks figures from other scopes. A `date` dimension must be a date expression (for example `(a.occurred_at AT TIME ZONE 'UTC')::date`).
