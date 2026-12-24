package batch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/auditport"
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
		auditDenials(r, a, nil, "resource", nil, uuid.New(), d)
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

// B7-K: the Deps.Audit of an isolated plugin forwards InTx only; its batch refusals are recorded with the core
// recorder the router carries in the request context, not dropped.
func TestB7K_IsolatedPluginBatchDenialsAudited(t *testing.T) {
	spy := &outcomeSpy{}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/resources:batchArchive", nil)
	r = r.WithContext(auditport.WithOutcomeRecorder(r.Context(), spy))
	id, batchID := uuid.New(), uuid.New()
	other := uuid.New()
	d := []denial{{id: id, err: apierr.PermissionDenied("resource:archive")},
		{id: other, err: apierr.PermissionDenied("core:anything")}} // not a permission the batch checked
	before := bestEffortCount(t, metrics.OpDeniedAudit)
	// the module's TargetType ("chosen") is ignored on this path: the route decides
	auditDenials(r, inTxOnly{}, nil, "chosen", []string{"resource:archive"}, batchID, d)
	if delta := bestEffortCount(t, metrics.OpDeniedAudit) - before; delta != 0 {
		t.Fatalf("counter delta = %v, want 0", delta)
	}
	if len(spy.outcomes) != 2 {
		t.Fatalf("outcomes: %+v", spy.outcomes)
	}
	e := spy.outcomes[0]
	if e.Action != "authz.permission_denied" || e.Result != "denied" || e.TargetID != id || e.BatchID != batchID ||
		e.Changes["permission"] != "resource:archive" || e.TargetType != "resource" {
		t.Fatalf("entry: %+v", e)
	}
	if o := spy.outcomes[1]; o.TargetID != other || o.Changes["permission"] != nil || o.TargetType != "resource" {
		t.Fatalf("unchecked permission kept: %+v", o)
	}
}
