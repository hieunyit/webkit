// Package twophase makes a write that spans the database and something outside it (a Storage put, another plugin's
// service, an HTTP call) crash-safe with a "pending → committed" record (R3):
//
//  1. one transaction inserts a pending operation (kind + idempotency key, unique) and, with Prepare, the module's
//     own pending business row;
//  2. the external step runs outside any transaction (it must be idempotent per Op.ID: a Storage key derived from
//     Op.ID, a request with Idempotency-Key: Op.ID);
//  3. a second transaction runs Commit (mark the business row committed, audit, events) and marks the operation
//     committed.
//
// A crash, a timeout or a failed step leaves the operation pending. The reconciler (Runner.Job, a scheduled job)
// picks pending operations older than a grace period: it retries External + Commit up to MaxAttempts, then rolls the
// operation back in three steps: a short transaction claims it (pending → rolling_back, from then on it can never
// commit), Undo compensates the external step outside any transaction, and a second short transaction runs Rollback
// (remove the pending business row) and marks it rolled_back. No transaction or row lock is ever held over the
// network. A crash or a failed Undo leaves it rolling_back, and the reconciler resumes there.
// Calling Run again with the same key resumes a pending operation and replays a committed one.
//
// The table lives in the module's own schema (a plugin cannot write core tables); create it with the DDL of
// Schema in a migration. See docs/vi/guides/module-authoring.md › "Consistency".
package twophase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// Operation states.
const (
	StatePending   = "pending"
	StateCommitted = "committed"
	// StateRollingBack: a rollback was decided and claimed; Undo may have run or not. It never commits.
	StateRollingBack = "rolling_back"
	StateRolledBack  = "rolled_back"
)

// Errors.
var (
	// ErrRolledBack: Run with a key whose operation was rolled back; use a new key to try again.
	ErrRolledBack = errors.New("twophase: operation was rolled back")
	// ErrUnknownKind: no Handler registered for the operation kind.
	ErrUnknownKind = errors.New("twophase: no handler for this kind")
	// ErrPermanent marks an external failure that a retry cannot fix (wrap with Permanent): the reconciler rolls the
	// operation back at once instead of retrying it.
	ErrPermanent = errors.New("twophase: permanent failure")
)

// undoTimeout bounds one Undo: it runs detached from the caller's cancellation (a client that disconnects must not
// stop the compensation), so it needs its own deadline.
const undoTimeout = time.Minute

// Permanent wraps err so that errors.Is(err, ErrPermanent) (see ErrPermanent).
func Permanent(err error) error { return fmt.Errorf("%w: %w", ErrPermanent, err) }

// Op is one recorded operation.
type Op struct {
	ID        uuid.UUID
	Kind      string
	Key       string
	State     string
	Payload   json.RawMessage
	Attempts  int
	LastError string
	CreatedAt time.Time
	// updatedAt is the lease: the reconciler works on an op only while nobody else touched the row since.
	updatedAt time.Time
	// Replayed is true when Run found the operation already committed (same kind and key).
	Replayed bool
}

// Decode unmarshals the payload into v.
func (o Op) Decode(v any) error { return json.Unmarshal(o.Payload, v) }

// Handler is the code of one operation kind. External and Commit are required.
type Handler struct {
	// External is the side effect outside the database. It must be idempotent for the same Op.ID.
	External func(ctx context.Context, op Op) error
	// Commit finishes the operation in tx (mark rows committed, audit, events). It shares the transaction of the
	// state change, so it takes effect at most once even when Run and the reconciler race.
	Commit func(ctx context.Context, tx pgx.Tx, op Op) error
	// Undo compensates External (delete the object) before Rollback; nil = nothing to undo. It must be idempotent and
	// succeed when External never ran: it can run more than once (a crash, a retry racing the rollback). It runs
	// outside any transaction, with a context that ignores the caller's cancellation and has its own deadline (1m).
	Undo func(ctx context.Context, op Op) error
	// Rollback removes what Prepare wrote, in tx; nil = nothing. Idempotent, like Undo.
	Rollback func(ctx context.Context, tx pgx.Tx, op Op) error
	// MaxAttempts of the external step before the reconciler rolls back (default 5).
	MaxAttempts int
}

// Runner runs and reconciles the operations recorded in Table.
type Runner struct {
	// Tx runs the transactions (Deps.Tx).
	Tx module.TxRunner
	// Table is the schema-qualified operations table ("inventory.pending_ops"), created with Schema.
	Table    string
	Handlers map[string]Handler
	Log      *slog.Logger
	Now      func() time.Time
}

var tableRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}\.[a-z][a-z0-9_]{0,62}$`)

// Schema returns the DDL of the operations table (table is "<schema>.<name>"); put it in a migration. A table created
// before the state rolling_back existed needs its CHECK constraint replaced (see the inventory plugin, migration
// 202612231205).
func Schema(table string) string {
	return `CREATE TABLE IF NOT EXISTS ` + table + ` (
    id         uuid        PRIMARY KEY,
    kind       text        NOT NULL,
    idem_key   text        NOT NULL,
    state      text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'committed', 'rolling_back', 'rolled_back')),
    payload    jsonb       NOT NULL DEFAULT '{}',
    attempts   int         NOT NULL DEFAULT 0,
    last_error text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, idem_key)
);`
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

func (r *Runner) check(kind string) (Handler, error) {
	if !tableRe.MatchString(r.Table) {
		return Handler{}, fmt.Errorf("twophase: table %q must be <schema>.<name>", r.Table)
	}
	h, ok := r.Handlers[kind]
	if !ok || h.External == nil || h.Commit == nil {
		return Handler{}, fmt.Errorf("%w: %q", ErrUnknownKind, kind)
	}
	return h, nil
}

const opCols = `id, kind, idem_key, state, payload, attempts, last_error, created_at, updated_at`

func scanOp(row pgx.Row) (Op, error) {
	var o Op
	err := row.Scan(&o.ID, &o.Kind, &o.Key, &o.State, &o.Payload, &o.Attempts, &o.LastError, &o.CreatedAt, &o.updatedAt)
	return o, err
}

// Run records the operation (kind, key) with payload, runs prepare in the same transaction, then the external step
// and the commit. key "" means a random key (no deduplication). With an existing key: a pending operation is resumed
// (prepare is not run again), a committed one is returned with Replayed=true, a rolled-back one is ErrRolledBack.
//
// When External fails the operation stays pending and Run returns the error: the reconciler retries it later, or
// rolls it back after MaxAttempts. Call Abort to roll back at once (a validation error from the external system).
func (r *Runner) Run(ctx context.Context, kind, key string, payload any, prepare func(ctx context.Context, tx pgx.Tx, op Op) error) (Op, error) {
	return r.RunWith(ctx, kind, key, payload, prepare, nil)
}

// RunWith is Run with the external step of this call given by external instead of Handler.External, for a step
// that can only run in the request: streaming an upload body into Storage. Handler.External is then what the
// reconciler runs after a crash, typically a check that the step happened (Storage.Stat: found = commit, not found =
// Permanent error = roll back).
func (r *Runner) RunWith(ctx context.Context, kind, key string, payload any, prepare func(ctx context.Context, tx pgx.Tx, op Op) error,
	external func(ctx context.Context, op Op) error) (Op, error) {
	h, err := r.check(kind)
	if err != nil {
		return Op{}, err
	}
	if external != nil {
		h.External = external
	}
	if key == "" {
		key = uuid.NewString()
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return Op{}, err
	}
	var op Op
	err = r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		o, err := scanOp(tx.QueryRow(ctx, `INSERT INTO `+r.Table+` (id, kind, idem_key, payload) VALUES ($1, $2, $3, $4)
			ON CONFLICT (kind, idem_key) DO NOTHING RETURNING `+opCols, uuid.New(), kind, key, raw))
		if errors.Is(err, pgx.ErrNoRows) {
			op, err = scanOp(tx.QueryRow(ctx, `SELECT `+opCols+` FROM `+r.Table+` WHERE kind = $1 AND idem_key = $2`, kind, key))
			return err
		}
		if err != nil {
			return err
		}
		op = o
		if prepare != nil {
			return prepare(ctx, tx, op)
		}
		return nil
	})
	if err != nil {
		return Op{}, err
	}
	switch op.State {
	case StateCommitted:
		op.Replayed = true
		return op, nil
	case StateRolledBack, StateRollingBack:
		return op, ErrRolledBack
	}
	return r.finish(ctx, h, op)
}

// finish runs External then Commit for a pending op.
func (r *Runner) finish(ctx context.Context, h Handler, op Op) (Op, error) {
	if err := h.External(ctx, op); err != nil {
		r.fail(context.WithoutCancel(ctx), op, err)
		if r.rolledBackMeanwhile(ctx, &op) { // the step may still have had an effect after the rollback's Undo
			r.compensate(ctx, h, op)
		}
		return op, err
	}
	err := r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM `+r.Table+` WHERE id = $1 FOR UPDATE`, op.ID).Scan(&state); err != nil {
			return err
		}
		if state != StatePending { // the reconciler, an Abort or a concurrent retry got there first
			op.State = state
			return nil
		}
		if err := h.Commit(ctx, tx, op); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE `+r.Table+` SET state = 'committed', updated_at = now(), last_error = '' WHERE id = $1`, op.ID)
		return err
	})
	if err != nil {
		r.fail(context.WithoutCancel(ctx), op, err)
		return op, err
	}
	switch op.State {
	case StateRollingBack, StateRolledBack:
		// A rollback won the race. Its Undo may have run before this call's External finished: undo again.
		r.compensate(ctx, h, op)
		return op, ErrRolledBack
	}
	op.State = StateCommitted
	return op, nil
}

// rolledBackMeanwhile reloads the state after a failed External.
func (r *Runner) rolledBackMeanwhile(ctx context.Context, op *Op) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()
	var state string
	err := r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT state FROM `+r.Table+` WHERE id = $1`, op.ID).Scan(&state)
	})
	if err != nil || (state != StateRollingBack && state != StateRolledBack) {
		return false
	}
	op.State = state
	return true
}

// compensate undoes an external step that finished after its operation was rolled back. When Undo fails the
// operation is put back to rolling_back, so the reconciler retries it instead of losing the external effect.
func (r *Runner) compensate(ctx context.Context, h Handler, op Op) {
	err := r.undo(ctx, h, op)
	if err == nil {
		return
	}
	r.log().Error("twophase: undo after a concurrent rollback failed, left for the reconciler", "table", r.Table, "kind", op.Kind, "id", op.ID, "err", err)
	ctx = context.WithoutCancel(ctx)
	if err := r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE `+r.Table+` SET state = 'rolling_back', updated_at = now() WHERE id = $1 AND state = 'rolled_back'`, op.ID)
		return err
	}); err != nil {
		r.log().Error("twophase: could not reopen the rollback", "table", r.Table, "kind", op.Kind, "id", op.ID, "err", err)
	}
}

// undo runs h.Undo detached from the caller's cancellation, with its own deadline, outside any transaction.
func (r *Runner) undo(ctx context.Context, h Handler, op Op) error {
	if h.Undo == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), undoTimeout)
	defer cancel()
	return h.Undo(ctx, op)
}

func (r *Runner) fail(ctx context.Context, op Op, cause error) {
	msg := cause.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_ = r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE `+r.Table+` SET attempts = attempts + 1, last_error = $2, updated_at = now()
			WHERE id = $1 AND state IN ('pending', 'rolling_back')`, op.ID, strings.ToValidUTF8(msg, ""))
		return err
	})
}

// Abort rolls back a pending operation now (see the package comment for the steps). Aborting a committed operation
// is an error; a rolled-back one is a no-op, and so is one that is already rolling back (the caller that claimed it,
// or the reconciler, finishes it). An Undo error is returned; the decision stands and the reconciler retries it.
func (r *Runner) Abort(ctx context.Context, op Op) error {
	h, err := r.check(op.Kind)
	if err != nil {
		return err
	}
	return r.rollback(ctx, h, op)
}

// rollback claims a pending operation (pending → rolling_back) and finishes the rollback. Exactly one caller wins
// the claim, and a committed operation is never undone.
func (r *Runner) rollback(ctx context.Context, h Handler, op Op) error {
	state := StateRollingBack
	err := r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE `+r.Table+` SET state = 'rolling_back', updated_at = now() WHERE id = $1 AND state = 'pending'
			RETURNING state`, op.ID).Scan(&state)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT state FROM `+r.Table+` WHERE id = $1`, op.ID).Scan(&state); err != nil {
			return err
		}
		if state == StateCommitted {
			return fmt.Errorf("twophase: %s %s is committed, cannot roll back", op.Kind, op.ID)
		}
		state = "" // rolled back, or claimed by somebody else
		return nil
	})
	if err != nil || state == "" {
		return err
	}
	return r.finishRollback(ctx, h, op)
}

// finishRollback runs Undo and then, in one transaction, Rollback and rolling_back → rolled_back. The caller owns
// the rolling_back operation (it made the claim, or leased it in Reconcile).
func (r *Runner) finishRollback(ctx context.Context, h Handler, op Op) error {
	if err := r.undo(ctx, h, op); err != nil {
		err = fmt.Errorf("undo: %w", err)
		r.fail(context.WithoutCancel(ctx), op, err)
		return err
	}
	ctx = context.WithoutCancel(ctx) // the external step is undone: finish the bookkeeping
	return r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		var state string
		if err := tx.QueryRow(ctx, `SELECT state FROM `+r.Table+` WHERE id = $1 FOR UPDATE`, op.ID).Scan(&state); err != nil {
			return err
		}
		if state != StateRollingBack { // a concurrent reconciler finished it
			return nil
		}
		if h.Rollback != nil {
			if err := h.Rollback(ctx, tx, op); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `UPDATE `+r.Table+` SET state = 'rolled_back', updated_at = now() WHERE id = $1`, op.ID)
		return err
	})
}

// Result counts what one reconcile pass did.
type Result struct {
	Committed, RolledBack, Failed int
}

// Reconcile resolves at most limit unfinished operations not touched for olderThan: each is leased (updated_at bumped
// under FOR UPDATE SKIP LOCKED, so concurrent pods split the work), then retried (External + Commit) while attempts
// < MaxAttempts, else rolled back; one that is rolling_back resumes its rollback. The lease is checked again right
// before each operation is worked on: in a long batch another call may have finished it meanwhile. Committed operations older than keep are deleted (0 = keep
// forever) so the table stays small; their idempotency keys then stop deduplicating.
func (r *Runner) Reconcile(ctx context.Context, olderThan time.Duration, limit int, keep time.Duration) (Result, error) {
	var res Result
	if !tableRe.MatchString(r.Table) {
		return res, fmt.Errorf("twophase: table %q must be <schema>.<name>", r.Table)
	}
	if limit <= 0 {
		limit = 100
	}
	var ops []Op
	err := r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE `+r.Table+` SET updated_at = now() WHERE id IN (
			SELECT id FROM `+r.Table+` WHERE state IN ('pending', 'rolling_back') AND updated_at < $1 ORDER BY updated_at LIMIT $2 FOR UPDATE SKIP LOCKED)
			RETURNING `+opCols, r.now().Add(-olderThan), limit)
		if err != nil {
			return err
		}
		ops, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Op, error) { return scanOp(row) })
		return err
	})
	if err != nil {
		return res, err
	}
	for _, op := range ops {
		outcome := r.reconcileOne(ctx, op)
		metrics.TwoPhaseReconciled.WithLabelValues(r.Table, outcome).Inc()
		switch outcome {
		case "committed":
			res.Committed++
		case "rolled_back":
			res.RolledBack++
		case "skipped":
		default:
			res.Failed++
		}
	}
	if keep > 0 {
		err = r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM `+r.Table+` WHERE state IN ('committed', 'rolled_back') AND updated_at < $1`, r.now().Add(-keep))
			return err
		})
	}
	return res, err
}

func (r *Runner) reconcileOne(ctx context.Context, op Op) string {
	h, err := r.check(op.Kind)
	if err != nil {
		r.log().Error("twophase: pending operation of an unknown kind", "table", r.Table, "kind", op.Kind, "id", op.ID)
		return "error"
	}
	if held, err := r.holdLease(ctx, op); err != nil {
		r.log().Error("twophase: lease check failed", "table", r.Table, "kind", op.Kind, "id", op.ID, "err", err)
		return "error"
	} else if !held {
		return "skipped"
	}
	if op.State == StateRollingBack {
		if err := r.finishRollback(ctx, h, op); err != nil {
			r.log().Error("twophase: rollback failed", "table", r.Table, "kind", op.Kind, "id", op.ID, "err", err)
			return "error"
		}
		return "rolled_back"
	}
	maxAttempts := h.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	if op.Attempts < maxAttempts {
		done, err := r.finish(ctx, h, op)
		if err == nil && done.State == StateCommitted {
			return "committed"
		}
		if errors.Is(err, ErrRolledBack) {
			return "rolled_back"
		}
		if op.Attempts+1 < maxAttempts && !errors.Is(err, ErrPermanent) {
			r.log().Warn("twophase: retry failed", "table", r.Table, "kind", op.Kind, "id", op.ID, "attempt", op.Attempts+1, "err", err)
			return "error"
		}
	}
	if err := r.rollback(ctx, h, op); err != nil {
		r.log().Error("twophase: rollback failed", "table", r.Table, "kind", op.Kind, "id", op.ID, "err", err)
		return "error"
	}
	return "rolled_back"
}

// holdLease renews the lease of op when nobody touched the row since Reconcile leased it.
func (r *Runner) holdLease(ctx context.Context, op Op) (bool, error) {
	held := false
	err := r.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE `+r.Table+` SET updated_at = clock_timestamp() WHERE id = $1 AND state = $2 AND updated_at = $3`,
			op.ID, op.State, op.updatedAt)
		held = err == nil && tag.RowsAffected() == 1
		return err
	})
	return held, err
}

// Job returns the reconciler as a scheduled job (declare name in capabilities.jobs for a plugin): every run
// resolves up to 100 pending operations idle for grace (default 5m) and deletes finished ones older than 7 days.
func (r *Runner) Job(name, schedule string, grace time.Duration) module.JobHandler {
	if grace <= 0 {
		grace = 5 * time.Minute
	}
	if schedule == "" {
		schedule = "*/5 * * * *"
	}
	return module.JobHandler{Name: name, Schedule: schedule, Handle: func(ctx context.Context, _ module.Job) error {
		_, err := r.Reconcile(ctx, grace, 100, 7*24*time.Hour)
		return err
	}}
}
