# `go/platform/query`

Tier: stable. Source: [filter.go](../../../../go/platform/query/filter.go). Tests: [filter_test.go](../../../../go/platform/query/filter_test.go), [example_test.go](../../../../go/platform/query/example_test.go).

Turns a query string into parameterized SQL conditions. Column names come only from the `Schema` you write; user values are always `$n`. You normally use it through [pagination](pagination.md).

```go
type Schema struct {
	Fields          map[string]FieldSpec // parameter -> trusted column
	LabelColumn     string               // label=k:v, label=k
	AttrsColumn     string               // attrs.<name>=v
	AttrsFilterable map[string]bool
	SearchColumns   []string             // q= (ILIKE, at least 2 characters)
	SortFields      map[string]string    // order_by -> column
	DefaultSort     []SortTerm
	IDColumn        string               // tie-breaker column, default "id"
	ScopeSQL        func(sq ScopeQuery, argIndex int) (string, []any, error)
}
type FieldSpec struct {
	Column  string
	Kind    FieldKind // KindString, KindInt, KindBool, KindUUID, KindTime
	Enum    []string
	TimeCol bool      // enables <name>_after, <name>_before
}
func (s Schema) Parse(vals url.Values, startArg int) (Result, error)
func KeysetCondition(sorts []SortTerm, values []any, startArg int) (string, []any, int, error)
```

`Result`: `WhereSQL` (without the word `WHERE`), `OrderBySQL`, `Args`, `NextArg`, `Sorts`, `Scope`, `FilterChecksum`.

## Syntax and errors

- `status=a,b` is `= ANY`. `order_by=-updated_at,name`; the id column is always added at the end.
- `<name>_after` is `>=`, `<name>_before` is `<`, with RFC 3339 values.
- `scope=<module>.<type>:<uuid>&recursive=true|false` (default `true`). With `ScopeSQL == nil` the scope is parsed but **not filtered**.
- Reserved parameters: `page_size`, `page_token`, `include_total`, `include_hidden_count`, `order_by`, `fields`, `expand`, `label`, `scope`, `recursive`, `q`.
- An unknown parameter, a value outside `Enum`, a wrong type or an undeclared sort: 400 `invalid_request`.

```go
res, err := s.Parse(url.Values{"status": {"active"}, "q": {"db"}, "order_by": {"-name"}}, 1)
// res.WhereSQL:   r.status = $1 AND (r.name ILIKE $2 ESCAPE '\')
// res.OrderBySQL: r.name DESC, r.id ASC
```

## Pitfalls

- `Column` is trusted SQL: never build it from input.
- A filter name that ends in `_after`/`_before` is read as a time range filter.
- Any extra query parameter (for example a cache buster) is a 400.
