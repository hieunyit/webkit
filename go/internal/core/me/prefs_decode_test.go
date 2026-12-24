package me

import (
	"context"
	"testing"

	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// Preferences that cannot be read show the defaults (never a partly decoded document) and are counted.
func TestUnreadablePreferencesShowDefaults(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, `INSERT INTO core.user_preferences(user_id,data) VALUES($1,'{"theme":"dark","x":1e400}')
		ON CONFLICT (user_id) DO UPDATE SET data=EXCLUDED.data`, e.uid); err != nil {
		t.Fatal(err)
	}
	c := metrics.BestEffortFailures.WithLabelValues(metrics.OpStoredDecode)
	count := func() float64 {
		var m dto.Metric
		if err := c.Write(&m); err != nil {
			t.Fatal(err)
		}
		return m.GetCounter().GetValue()
	}
	before := count()
	a := auth.Component(nil)
	a.SetService(e.svc)
	mod := Component(a)
	d, _, err := mod.prefs(ctx, e.uid)
	if err != nil {
		t.Fatal(err)
	}
	if d["theme"] != "system" {
		t.Fatalf("theme = %v, want the default", d["theme"])
	}
	if got := count() - before; got != 1 {
		t.Fatalf("counted %v times, want 1", got)
	}
}
