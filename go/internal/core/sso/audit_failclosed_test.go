package sso

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	dto "github.com/prometheus/client_model/go"
)

type downAudit struct{}

func (downAudit) InTx(context.Context, pgx.Tx, module.AuditEntry) error { return nil }
func (downAudit) RecordOutcome(context.Context, string, module.AuditEntry) error {
	return errors.New("audit store down")
}

// CQ-03: a lost sso.id_token_invalid entry never fails the caller and is counted.
func TestCQ03_LostIDTokenAuditIsCounted(t *testing.T) {
	m := &Module{svc: &auth.Service{Audit: downAudit{}}}
	before := bestEffortCount(t, metrics.OpSSOAudit)
	m.auditIDTokenInvalid(httptest.NewRequest(http.MethodPost, "/", nil), "cq03", "callback", errors.New("bad"))
	if d := bestEffortCount(t, metrics.OpSSOAudit) - before; d != 1 {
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
