package batch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	dto "github.com/prometheus/client_model/go"
)

type downSpy struct{ inTxOnly }

func (downSpy) RecordOutcome(context.Context, string, module.AuditEntry) error {
	return errors.New("audit store down")
}

type inTxOnly struct{}

func (inTxOnly) InTx(context.Context, pgx.Tx, module.AuditEntry) error { return nil }

// CQ-03: batch denial entries that are lost, or cannot be written by this Deps.Audit, are counted.
func TestCQ03_LostBatchDenialAuditIsCounted(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/resources:batchArchive", nil)
	d := []denial{{id: uuid.New(), err: apierr.PermissionDenied("resource:archive")}}
	for name, a := range map[string]module.Audit{"write fails": downSpy{}, "InTx only": inTxOnly{}} {
		before := bestEffortCount(t, metrics.OpDeniedAudit)
		auditDenials(r, a, nil, "resource", uuid.New(), d)
		if delta := bestEffortCount(t, metrics.OpDeniedAudit) - before; delta != 1 {
			t.Fatalf("%s: counter delta = %v, want 1", name, delta)
		}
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
