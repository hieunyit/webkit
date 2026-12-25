package plugins

import (
	"context"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// The drain loop measures the plugin audit queue on its first pass and then at least every auditMeasureEvery, also
// when its estimate is 0, and publishes it as webkit_audit_plugin_pending (the WebkitAuditPluginPending alert).
func TestAuditLoopPublishesPendingGauge(t *testing.T) {
	m := New(Config{}, nil)
	m.SetAuditDrain(func(context.Context) (int, error) { return 0, nil })
	m.SetAuditPending(func(context.Context) (int, error) { return 42, nil })
	metrics.AuditPluginPending.Set(0)
	defer metrics.AuditPluginPending.Set(0)
	ctx, cancel := context.WithCancel(t.Context())
	loop := make(chan struct{})
	go func() { defer close(loop); m.RunAuditLoop(ctx) }()
	deadline := time.Now().Add(3 * time.Second)
	for pendingGauge(t) != 42 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-loop
	if got := pendingGauge(t); got != 42 {
		t.Fatalf("webkit_audit_plugin_pending = %v, want 42", got)
	}
	if got := m.auditBehind.Load(); got != 42 {
		t.Fatalf("backlog estimate = %d, want the measured 42", got)
	}
}

func pendingGauge(t *testing.T) float64 {
	var d dto.Metric
	if err := metrics.AuditPluginPending.Write(&d); err != nil {
		t.Fatal(err)
	}
	return d.GetGauge().GetValue()
}
