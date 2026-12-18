package plugins

import (
	"io"
	"log/slog"
	goruntime "runtime"
	"sync"
	"testing"

	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
)

// TestStateMetricsPublishedWithState: a reader that observes State == tripped must already observe
// webkit_plugin_tripped == 1 (the e2e TestP_5_EvilPluginBlocked asserts exactly that after it saw the state). The
// rows and the gauges change in one critical section; concurrent writers cannot leave a stale gauge behind.
func TestStateMetricsPublishedWithState(t *testing.T) {
	m := New(Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p := &Plugin{ID: "statemetrics"}
	m.plugins[p.ID] = p
	m.order = append(m.order, p.ID)
	gauge := func() float64 {
		var d dto.Metric
		if err := metrics.PluginTripped.WithLabelValues(p.ID).Write(&d); err != nil {
			t.Fatal(err)
		}
		return d.GetGauge().GetValue()
	}

	for i := range 3000 {
		ver := int64(2*i + 1)
		m.setRow(Row{ID: p.ID, Enabled: true, State: plugingate.Enabled, Version: ver})
		if gauge() != 0 {
			t.Fatalf("iteration %d: gauge not reset", i)
		}
		seen := make(chan float64, 1)
		go func() {
			for m.State(p.ID) != plugingate.Tripped {
				goruntime.Gosched()
			}
			seen <- gauge()
		}()
		m.setRow(Row{ID: p.ID, Enabled: true, State: plugingate.Tripped, Version: ver + 1})
		if v := <-seen; v != 1 {
			t.Fatalf("iteration %d: State is tripped but webkit_plugin_tripped = %v", i, v)
		}
	}
}

// TestStateMetricsConcurrentWriters: publishers serialise, so after any interleaving of writers the gauge matches
// the final cached state.
func TestStateMetricsConcurrentWriters(t *testing.T) {
	m := New(Config{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p := &Plugin{ID: "statemetrics2"}
	m.plugins[p.ID] = p
	m.order = append(m.order, p.ID)
	for i := range 500 {
		var wg sync.WaitGroup
		for _, st := range []string{plugingate.Enabled, plugingate.Tripped} {
			wg.Go(func() { m.setRow(Row{ID: p.ID, Enabled: true, State: st, Version: int64(i)}) })
		}
		wg.Wait()
		var d dto.Metric
		if err := metrics.PluginTripped.WithLabelValues(p.ID).Write(&d); err != nil {
			t.Fatal(err)
		}
		want := 0.0
		if m.State(p.ID) == plugingate.Tripped {
			want = 1
		}
		if got := d.GetGauge().GetValue(); got != want {
			t.Fatalf("iteration %d: state %s but gauge %v", i, m.State(p.ID), got)
		}
	}
}
