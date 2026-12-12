package module

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Change is what one write did (L4). Write and Deps.Record put its audit entry, and its event when Event is set,
// into the write's own transaction, so the row, the audit trail and the outbox commit or roll back together.
type Change struct {
	Audit AuditEntry
	Event string // event type "<module>.<resource>.<verb>"; "" = no event
	Data  any    // event payload (JSON-encoded by Events.Publish)
}

// ErrNoAudit is returned by Record when a change must be audited but Deps.Audit is nil (a write is never committed
// without its audit entry).
var ErrNoAudit = errors.New("module: Deps.Audit is nil, a write cannot be audited")

// Record writes c's audit entry and event in tx. A nil c is a no-op. Use it inside a transaction you already hold
// (ImportKind.CommitRow, OwnershipProvider.Transfer); handlers use Write. Events are skipped when Deps.Events is
// nil (unit tests without an outbox); the audit entry never is.
func (d Deps) Record(ctx context.Context, tx pgx.Tx, c *Change) error {
	if c == nil {
		return nil
	}
	if d.Audit == nil {
		return ErrNoAudit
	}
	// Q1: the event goes first and the audit entry last, so with audit.tamper_evidence=hash_chain the chain head lock
	// (taken by the audit append) is held only for that append and the commit, not for the outbox insert too.
	if c.Event != "" && d.Events != nil {
		if err := d.Events.Publish(ctx, tx, c.Event, c.Data); err != nil {
			return err
		}
	}
	return d.Audit.InTx(ctx, tx, c.Audit)
}

// Write runs fn in one transaction (Deps.Tx, or a transaction on Deps.DB when Tx is nil) and records the Change
// fn returns in that same transaction. A nil Change commits without audit (fn changed nothing: a no-op PATCH, a
// dry run). Any error, from fn, the audit write or the event publish, rolls the whole transaction back and Write
// returns the zero T with that error.
//
//	res, err := module.Write(ctx, m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
//		it, err := q.WithTx(tx).InsertItem(ctx, p)
//		return it, &module.Change{Audit: module.AuditEntry{Action: "item.create", TargetType: "item", TargetID: it.ID}}, err
//	})
func Write[T any](ctx context.Context, d Deps, fn func(tx pgx.Tx) (T, *Change, error)) (T, error) {
	var out T
	run := func(tx pgx.Tx) error {
		v, c, err := fn(tx)
		if err != nil {
			return err
		}
		if err := d.Record(ctx, tx, c); err != nil {
			return err
		}
		out = v
		return nil
	}
	var err error
	switch {
	case d.Tx != nil:
		err = d.Tx.WithTx(ctx, run)
	case d.DB != nil:
		err = pgx.BeginFunc(ctx, d.DB, run)
	default:
		err = errors.New("module: Write needs Deps.Tx or Deps.DB")
	}
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// Perm is a short Permission declaration: Perm("item:read", "Xem mục", "Read items", RoleOwner, RoleViewer).
func Perm(code, vi, en string, roles ...string) Permission {
	return Permission{Code: code, Description: I18n{"vi": vi, "en": en}, DefaultRoles: roles}
}

// Action is a short AuditAction declaration: Action("item.create", "Tạo mục", "Create item").
func Action(code, vi, en string) AuditAction {
	return AuditAction{Code: code, Label: I18n{"vi": vi, "en": en}}
}

// Column is a short import/export ColumnDef declaration: Column("name", "Tên", "Name").
func Column(key, vi, en string) ColumnDef {
	return ColumnDef{Key: key, Label: I18n{"vi": vi, "en": en}}
}
