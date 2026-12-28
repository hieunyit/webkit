# `go/platform/pagination`

Tier: stable. Source: [pagination.go](../../../../go/platform/pagination/pagination.go), [list.go](../../../../go/platform/pagination/list.go), [keyset.go](../../../../go/platform/pagination/keyset.go), [offset.go](../../../../go/platform/pagination/offset.go), [fields.go](../../../../go/platform/pagination/fields.go). Tests: [list_spec_test.go](../../../../go/platform/pagination/list_spec_test.go), [example_test.go](../../../../go/platform/pagination/example_test.go).

Every list returns `Page[T]`: `items`, `next_page_token`, `total_size` (with `include_total=true`), `hidden_count` (with `include_hidden_count=true`). The page token is an opaque string, signed with HMAC and bound to the filters and sort.

`page_size` defaults to 50 (`DefaultPageSize`), at most 200 (`MaxPageSize`); a larger value is cut, a value that is not a positive number is 400. `limits.page_size_max` can only lower the ceiling.

## ServeList: a module's list

```go
func ServeList[T any](w http.ResponseWriter, r *http.Request, codec module.PageCodec, s query.Schema, src ListSource[T])
func RunList[T any](r *http.Request, codec module.PageCodec, s query.Schema, src ListSource[T]) (Page[T], *List, error)

type ListSource[T any] struct {
	Prepare func(ctx context.Context, l *List) error // add conditions, for example the scope
	Fetch   func(ctx context.Context, where string, args []any, orderBy string, limit int) ([]T, error)
	Count   func(ctx context.Context, where string, args []any) (int64, error) // for total_size, hidden_count
	Key     func(item T, field string) any // nil: read by db tag, then json
	Expand  map[string]func(ctx context.Context, items []T) error
	Fields  []string // allowlist of ?fields=
}
```

`codec` is `Deps.Pages`; `nil` gives a 500. Filters and sorting follow [query.Schema](query.md). The `limit` passed to `Fetch` is already `PageSize+1`. **Sort columns must be `NOT NULL`.**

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

On `*List`: `And(cond, args...)` (placeholders numbered from `NextArg()`), `Arg(v)`, `AndScope(set, column)`, `AndScopeCond(cond, args...)`. Use `AndScope*` for permission conditions: rows they exclude are counted in `hidden_count`; someone with no scope at all does not learn the count. `total_size` only runs `count` when the result is longer than one page. To build the query yourself, use `ParseList`, `Where()`, `CountWhere()`, `OrderBy()`, `Limit()`, `ListPage`.

## fields, expand, single objects

```go
func ServeOne[T any](w http.ResponseWriter, r *http.Request, item T, o One[T]) // One{Fields, Expand}
func Project(v any, paths []string) (map[string]any, error)
func ProjectItems(r *http.Request, resp map[string]any, allow []string) error
func CheckFields(fields, allow []string) error
```

`Fields` takes JSON names, dotted paths, or `name.*`; `id` is always kept. A name outside the allowlist, or an unknown `expand` when `Expand` is set, is 400. Without an allowlist the parameter is ignored.

## Lists already in memory

```go
func Slice[T any](r *http.Request, module string, items []T, filter ...string) (Page[T], error)
func WriteSlice[T any](w http.ResponseWriter, r *http.Request, module string, items []T, filter ...string)
```

For small, stably ordered lists that are already in memory (offset pagination). Pass every filter value in `filter`, so that a token cannot be reused under another filter.

## Low level

`SortCol`, `OrderBy`, `SelectKeys`, `KeysetParams`, `KeysetWhere`, `KeysetNext`, `EncodeKeyset`/`DecodeKeyset`, `EncodeOffset`/`DecodeOffset`, `OffsetParams`, `FilterHash`, `KeyFor`, `NewKeysetCodec`, `ParseRequest`, `NewPage`. The signing key comes from `WEBKIT_KEYS_PAGE_TOKEN`; without it `KeyFor` uses a constant that is only fit for dev.

## Errors

A modified token, or one reused with other filters/sort: 400 `invalid_request`.
