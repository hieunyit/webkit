package twophase_test

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/twophase"
)

func ExamplePermanent() {
	err := twophase.Permanent(module.ErrNotFound)
	fmt.Println(errors.Is(err, twophase.ErrPermanent), errors.Is(err, module.ErrNotFound))
	// Output: true true
}

// ExampleRunner_Run needs a database, so it is compiled but not run.
func ExampleRunner_Run() {
	var deps module.Deps // the module's Deps, from Init
	runner := &twophase.Runner{
		Tx:    deps.Tx,
		Table: "items.pending_ops", // created by a migration with twophase.Schema("items.pending_ops")
		Handlers: map[string]twophase.Handler{"report.send": {
			External: func(ctx context.Context, op twophase.Op) error {
				return nil // call the other system with Idempotency-Key: op.ID
			},
			Commit: func(ctx context.Context, tx pgx.Tx, op twophase.Op) error {
				return deps.Record(ctx, tx, &module.Change{Audit: module.AuditEntry{Action: "item.report_sent", TargetType: "item"}})
			},
		}},
	}
	_, _ = runner.Run(context.Background(), "report.send", "client-key-1", map[string]string{"item": "1"}, nil)
}
