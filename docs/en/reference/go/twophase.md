# `go/platform/twophase`

Tier: **experimental** (may change in a MINOR release). Source: [twophase.go](../../../../go/platform/twophase/twophase.go). Tests: [twophase_test.go](../../../../go/platform/twophase/twophase_test.go), [example_test.go](../../../../go/platform/twophase/example_test.go). Sample: [inventory attachments](../../../../plugins/inventory/backend/attachments.go).

Use it when one operation writes both the DB and something outside it (Storage, HTTP). The `pending` → `committed` record makes a crash safe. You do not need it when everything is in one transaction (use `module.Write`).

## How it runs

1. Transaction 1: inserts a `pending` operation (unique by `kind` + key) and runs `prepare`.
2. `External` runs **outside** the transaction. It must be idempotent per `Op.ID`.
3. Transaction 2: `Commit`, and the operation is marked `committed`.

An error or a crash leaves it `pending`. The reconciler retries up to `MaxAttempts` (default 5), then: `rolling_back` → `Undo` (outside the transaction, 1 minute limit) → `Rollback` → `rolled_back`.

```go
type Handler struct {
	External    func(ctx context.Context, op Op) error              // required
	Commit      func(ctx context.Context, tx pgx.Tx, op Op) error   // required
	Undo        func(ctx context.Context, op Op) error              // idempotent, even when External never ran
	Rollback    func(ctx context.Context, tx pgx.Tx, op Op) error
	MaxAttempts int
}
type Runner struct {
	Tx       module.TxRunner
	Table    string // "<schema>.<name>"
	Handlers map[string]Handler
	Log      *slog.Logger
	Now      func() time.Time
}
func Schema(table string) string // DDL, put it in a migration
func (r *Runner) Run(ctx context.Context, kind, key string, payload any, prepare func(ctx context.Context, tx pgx.Tx, op Op) error) (Op, error)
func (r *Runner) RunWith(ctx context.Context, kind, key string, payload any, prepare func(ctx context.Context, tx pgx.Tx, op Op) error, external func(ctx context.Context, op Op) error) (Op, error)
func (r *Runner) Abort(ctx context.Context, op Op) error
func (r *Runner) Reconcile(ctx context.Context, olderThan time.Duration, limit int, keep time.Duration) (Result, error)
func (r *Runner) Job(name, schedule string, grace time.Duration) module.JobHandler
func Permanent(err error) error
```

- `key == ""`: a random key, no duplicate protection. Calling again with the same key: a `pending` operation continues, a `committed` one returns `Replayed=true`, a rolled-back one is `ErrRolledBack`.
- `RunWith`: for a step that can only run inside the request (a streamed body). `Handler.External` is then what the reconciler does: check whether the step happened (`Storage.Stat`), and return `Permanent` if it did not.
- `Permanent(err)`: rolls back at once, no retry. `ErrUnknownKind`: the handler is missing.
- `Job` runs `*/5 * * * *` by default with a grace of 5 minutes, handles at most 100, and deletes finished records after 7 days (the key then no longer prevents duplicates). A plugin must declare the job name in `capabilities.jobs`.
- `Op.Decode(&v)` reads the payload.

```go
runner := &twophase.Runner{Tx: m.deps.Tx, Table: "items.pending_ops", Handlers: map[string]twophase.Handler{
	"report.send": {External: m.sendReport, Commit: m.commitReport},
}}
op, err := runner.Run(ctx, "report.send", key, payload, nil)
```

Register `runner.Job("items.reconcile", "", 0)` in `Jobs()` to get the reconciler. Without it, an operation stays stuck forever.
