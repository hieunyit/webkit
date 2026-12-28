# `go/platform/crud`

Tier: stable. Source: [crud.go](../../../../go/platform/crud/crud.go), [import.go](../../../../go/platform/crud/import.go). Tests: [crud_test.go](../../../../go/platform/crud/crud_test.go), [example_test.go](../../../../go/platform/crud/example_test.go).

Helpers for the write side: audit diffs, applying a merge patch, read-modify-write with a row lock, import by natural key. Permissions, transactions and audit remain the module's job.

## Diff and Apply

```go
func Diff[T any](before, after T, fields ...string) map[string]any // {"before":{...},"after":{...}} or nil
func Apply(dst, patch any) error
```

- `Diff` compares by JSON name and skips `json:"-"` fields. `fields` limits what is compared.
- `Apply`: a non-nil pointer is assigned; `map[string]*V` is merged, and a `null` value deletes the key. The patch struct is the **allowlist** of writable fields.
- JSON `null` cannot clear a field through `*V` (it decodes like a missing field); handle that separately.
- A patch field that does not match `dst` is a programming error (an error is returned).

## Rows: lock, check If-Match, store

```go
type Rows[T any] struct {
	Lock    func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (T, error) // SELECT ... FOR UPDATE; 404 when missing
	Store   func(ctx context.Context, tx pgx.Tx, next T) (T, error)       // bumps version; 412 when it loses a race
	Version func(T) int64
}
func (s Rows[T]) Update(r *http.Request, tx pgx.Tx, id uuid.UUID, edit func(next *T) error, fields ...string) (T, map[string]any, error)
func (s Rows[T]) Preview(r *http.Request, tx pgx.Tx, id uuid.UUID, edit func(next *T) error) (T, error)
func (s Rows[T]) Apply(ctx context.Context, tx pgx.Tx, cur T, edit func(next *T) error, fields ...string) (T, map[string]any, error)
```

`Update` locks the row, checks `If-Match` (428/412), runs `edit` on a copy, and calls `Store` only when the diff is not empty. A `nil` diff means nothing changed: return a nil `Change`, and the version does not increase. `edit` must **replace** maps/slices, not modify them in place (`Apply` already does this). `Preview` does not store. `Apply` does not check If-Match (used in batches and imports).

```go
res, err := module.Write(r.Context(), m.deps, func(tx pgx.Tx) (Resource, *module.Change, error) {
	res, diff, err := m.rows().Update(r, tx, id, func(next *Resource) error { return crud.Apply(next, &patch) })
	return res, change("update", res, "", diff), err // change returns nil when diff is nil
})
```

See the [inventory handlers](../../../../plugins/inventory/backend/handlers.go).

## Import by natural key

```go
func ImportKind[T any](s ImportSpec[T]) module.ImportKindV2
```

`ImportSpec[T]`: `Code`, `Permission`, `Columns`, `KeyColumn`, `ExistsMessage`, `Parse`, `Find`, `Merge`, `DiffFields`, `Insert`, `Update`. Put the result in `Extensions.ImportKinds`. The modes are `create_only` (an existing key makes the row an error) and `upsert`; the adapter decides create/update/unchanged and plans again inside the commit transaction. `Find` receives `tx == nil` during the preview. `Insert`/`Update` write their own audit with `Deps.Record`.
