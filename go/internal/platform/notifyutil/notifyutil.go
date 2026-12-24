// Package notifyutil sends a notification as a side effect of a change that must not be undone by it.
package notifyutil

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// SendBestEffort delivers n through nf inside tx under a savepoint. A failed send rolls back only the savepoint
// (a SQL error would otherwise leave tx aborted and lose the committed change), is logged with its context and is
// swallowed: the notification is best effort, the change it announces stands.
func SendBestEffort(ctx context.Context, log *slog.Logger, nf module.Notifier, tx pgx.Tx, n module.Notification) {
	if nf == nil {
		return
	}
	if log == nil {
		log = slog.Default()
	}
	if tx == nil {
		log.Warn("notification not delivered; no transaction", "user_id", n.UserID, "kind", n.Type)
		return
	}
	fail := func(err error) {
		log.Warn("notification not delivered; change kept", "user_id", n.UserID, "kind", n.Type, "err", err)
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		fail(err)
		return
	}
	if err := nf.Send(ctx, sp, n); err != nil {
		_ = sp.Rollback(ctx)
		fail(err)
		return
	}
	if err := sp.Commit(ctx); err != nil {
		fail(err)
	}
}

// SendAllBestEffort delivers ns like SendBestEffort for each, under ONE savepoint while every send succeeds: a batch
// that notifies many users keeps a single subtransaction instead of one per notification (PostgreSQL caches 64 per
// backend). When a send fails, that savepoint rolls back and every notification is sent again with SendBestEffort, so
// one failing notification never drops the others. Notifier.Send must change state only through tx.
func SendAllBestEffort(ctx context.Context, log *slog.Logger, nf module.Notifier, tx pgx.Tx, ns []module.Notification) {
	if nf == nil || len(ns) == 0 {
		return
	}
	if len(ns) == 1 || tx == nil {
		for _, n := range ns {
			SendBestEffort(ctx, log, nf, tx, n)
		}
		return
	}
	if sp, err := tx.Begin(ctx); err == nil {
		ok := true
		for _, n := range ns {
			if err := nf.Send(ctx, sp, n); err != nil {
				ok = false
				break
			}
		}
		if ok && sp.Commit(ctx) == nil {
			return
		}
		_ = sp.Rollback(ctx)
	}
	for _, n := range ns {
		SendBestEffort(ctx, log, nf, tx, n)
	}
}
