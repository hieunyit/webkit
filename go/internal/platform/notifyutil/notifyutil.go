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
