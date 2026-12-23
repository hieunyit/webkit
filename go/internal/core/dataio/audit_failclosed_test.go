package dataio_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/dataio"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	dto "github.com/prometheus/client_model/go"
)

type downAudit struct{}

func (downAudit) InTx(context.Context, pgx.Tx, module.AuditEntry) error {
	return errors.New("audit store down")
}

type noTx struct{}

func (noTx) WithTx(_ context.Context, fn func(pgx.Tx) error) error { return fn(nil) }

// CQ-03 (CQ-Q1): a synchronous CSV export is still served when its audit entry fails, and the failure is counted.
func TestCQ03_SyncCSVAuditFailureIsCounted(t *testing.T) {
	s := &dataio.Service{Tx: noTx{}, Audit: downAudit{}}
	before := bestEffortCount(t, metrics.OpCSVExportAudit)
	w := httptest.NewRecorder()
	if err := s.WriteSyncCSV(context.Background(), w, &fakeExportKind{rows: [][]string{{"A1", "n", "1"}}}, nil, true); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "A1,n,1") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if d := bestEffortCount(t, metrics.OpCSVExportAudit) - before; d != 1 {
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
