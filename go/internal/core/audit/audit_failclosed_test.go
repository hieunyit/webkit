package audit_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	dto "github.com/prometheus/client_model/go"
)

type brokenEvents struct{}

func (brokenEvents) Publish(ctx context.Context, tx pgx.Tx, _ string, _ any) error {
	_, err := tx.Exec(ctx, `SELECT 1/0`) // a SQL error, which aborts the surrounding (sub)transaction
	return err
}

// CQ-03: a failed forward of core.audit.recorded is counted and the audit row still commits.
func TestCQ03_PublishFailureKeepsAuditRow(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	svc := newSvc(t, pool)
	svc.ForwardEvents, svc.Events = true, brokenEvents{}
	before := bestEffortCount(t, metrics.OpAuditPublish)
	target := uuid.New()

	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: "system"})
	if err := svc.RecordOutcome(ctx, "failure", module.AuditEntry{Action: "auth.login_failed", TargetType: "user", TargetID: target}); err != nil {
		t.Fatalf("record: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE target_id=$1`, target).Scan(&n); err != nil || n != 1 {
		t.Fatalf("audit rows = %d, %v", n, err)
	}
	if d := bestEffortCount(t, metrics.OpAuditPublish) - before; d != 1 {
		t.Fatalf("counter delta = %v, want 1", d)
	}
}

func bestEffortCount(t *testing.T, op string) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.BestEffortFailures.WithLabelValues(op).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}
