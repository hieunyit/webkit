# `go/platform/batch`

Tier: stable. Source: [batch.go](../../../../go/platform/batch/batch.go). Tests: [batch_test.go](../../../../go/platform/batch/batch_test.go), [example_test.go](../../../../go/platform/batch/example_test.go). Guide: [bulk-actions](../../guides/bulk-actions.md). Sample: [inventory batch](../../../../plugins/inventory/backend/batch.go).

Turns an operation on one object into `POST /<collection>:batch<Action>`.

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

## Body and response

- `{"ids":[...], ...params}`; with `Filter`, also `{"filter":{...}}`.
- With `Versions`/`Versioned`: only `{"items":[{"id","version"}]}` is accepted. Sending `ids`/`filter`, or leaving out `version`, is 428.
- 200: `Response{batch_id, mode, total, succeeded, failed, results[]{id,status,code,message}}`.
- More than `Max` (default and ceiling `MaxItems` = 200): 422 `batch_too_large` with `count`, `max`.
- `AllOrNothing` (default): one failed object rolls everything back, 422 `batch_failed` with `errors[]{id,code,message}`. `PerItem`: failed objects are dropped, the rest commit, and the response is 200.

## `Spec[P]`

| Field | Meaning |
|---|---|
| `Deps` | A function that returns `module.Deps` (read after `Init`); needs `Tx` or `DB`. |
| `Permission`, `MorePermissions` | Checked on the scope of **each** object. With an empty `Permission`, `Apply` must check permissions itself. |
| `Scope` | id → scope, in one query. A missing id is `not_found` (someone without permission gets `permission_denied`). `nil`: checked globally. |
| `Validate` | Checks the params once (422). Params are decoded strictly. |
| `Filter`, `FilterKeys` | "Select everything that matches the filter". `FilterKeys` is a mandatory allowlist; an empty filter or an unknown key is 422. `Filter` must apply permissions too. |
| `Lock` | Locks rows in id order (`LockRows(table)`). |
| `Versions` / `Versioned` | Compares the version on the locked row (`RowVersions(table)`), or `Apply` calls `CheckVersion(ctx, current)` itself; forgetting the call is a 500. |
| `Apply` | Changes one object inside `tx` (a savepoint). A 4xx `*apierr.Error` fails only that object; any other error aborts the whole request. Return a `Change` and the package writes the audit entry with the `batch_id`. |
| `Finish` | Runs once, last, in the transaction. |
| `Reapplicable` | Keeps a large batch under 64 subtransactions; `Apply` may run again, so set it only when every change goes through `tx` and the result is deterministic. |
| `TargetType` | The object type in the denial audit entry. |

The `table` of `LockRows`/`RowVersions` must be a constant of the module (it is concatenated into SQL). `AfterCommit(ctx, fn)` runs `fn` after the commit (sending mail); `ID(ctx)` returns the batch id; `TooLarge(count, max)` builds the 422 error. `CodePreconditionFailed` is deprecated, use `CodeETagMismatch`.

## Pitfalls

- A direct side effect in `Apply` cannot be rolled back: use `AfterCommit`.
- Every object must go through the same function and permission check as the single-object route.
