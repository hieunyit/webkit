package audit_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// savepointTx counts the savepoints opened on a transaction.
type savepointTx struct {
	pgx.Tx
	n int
}

func (t *savepointTx) Begin(ctx context.Context) (pgx.Tx, error) {
	t.n++
	return t.Tx.Begin(ctx)
}

// countingEvents runs one statement per publish and fails with a SQL error at publish number failAt (0 = never).
type countingEvents struct{ n, failAt int }

func (e *countingEvents) Publish(ctx context.Context, tx pgx.Tx, _ string, _ any) error {
	e.n++
	q := `SELECT 1`
	if e.n == e.failAt {
		q = `SELECT 1/0`
	}
	_, err := tx.Exec(ctx, q)
	return err
}

// CQ-03: a full batch (200 entries) forwards under one savepoint, and a failing publish keeps all 200 audit rows.
func TestCQ03_BatchFlushForwardsUnderOneSavepoint(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	svc := newSvc(t, pool)
	svc.ForwardEvents = true
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "system"})

	for name, failAt := range map[string]int{"ok": 0, "publish fails": 150} {
		t.Run(name, func(t *testing.T) {
			events := &countingEvents{failAt: failAt}
			svc.Events = events
			before := bestEffortCount(t, metrics.OpAuditPublish)
			batchID := uuid.New()

			raw, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = raw.Rollback(ctx) }()
			tx := &savepointTx{Tx: raw}
			d := &audit.Deferred{}
			dctx := audit.WithDeferred(ctx, d)
			for range 200 {
				e := module.AuditEntry{Action: "auth.login_failed", TargetType: "user", TargetID: uuid.New(), BatchID: batchID}
				if err := svc.InTx(dctx, tx, e); err != nil {
					t.Fatal(err)
				}
			}
			if err := d.Flush(tx); err != nil {
				t.Fatal(err)
			}
			if err := raw.Commit(ctx); err != nil {
				t.Fatal(err)
			}

			var rows int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE batch_id=$1`, batchID).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			wantPublished, wantFailures := 200, 0.0
			if failAt != 0 {
				wantPublished, wantFailures = failAt, 1
			}
			failures := bestEffortCount(t, metrics.OpAuditPublish) - before
			if rows != 200 || tx.n != 1 || events.n != wantPublished || failures != wantFailures {
				t.Fatalf("rows=%d savepoints=%d published=%d failures=%v", rows, tx.n, events.n, failures)
			}
		})
	}
}
