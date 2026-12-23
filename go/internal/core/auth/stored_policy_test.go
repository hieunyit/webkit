package auth

import (
	"context"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

func storedDecodeCount(t *testing.T) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.BestEffortFailures.WithLabelValues(metrics.OpStoredDecode).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

// A stored session or password policy that cannot be decoded must not fall back to a looser yaml value.
func TestUnreadableStoredPolicyTakesSecureSide(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		idle, abs, wantIdle, wantAbs time.Duration
	}{
		{2 * time.Hour, 48 * time.Hour, 30 * time.Minute, 12 * time.Hour},
		{10 * time.Minute, time.Hour, 10 * time.Minute, time.Hour},
	} {
		s, err := NewService(nil, nil, Config{SystemName: "Webkit", MFARequired: false, IdleTimeout: tc.idle, AbsTimeout: tc.abs}, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.Settings = memSettings{"core.session": `{"mfa_required":true,"idle_timeout_seconds":1e400}`}
		before := storedDecodeCount(t)
		p := s.sessionPolicy(ctx)
		want := sessionPolicy{IdleSeconds: int(tc.wantIdle / time.Second), AbsoluteSeconds: int(tc.wantAbs / time.Second), MFARequired: true}
		if p != want {
			t.Errorf("yaml idle=%s abs=%s: policy %+v, want %+v", tc.idle, tc.abs, p, want)
		}
		if storedDecodeCount(t) != before+1 {
			t.Error("unreadable session policy was not counted")
		}
	}

	s, err := NewService(nil, nil, Config{SystemName: "Webkit", Policy: PolicyConfig{MinWithMFA: 6, MinWithoutMFA: 20, Max: 128}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Bloom = &Bloom{}
	s.Settings = memSettings{"core.password_policy": `{"min_length":1e400,"check_breached":false}`}
	before := storedDecodeCount(t)
	pol, bloom := s.passwordPolicy(ctx)
	if pol.MinWithMFA != 8 || pol.MinWithoutMFA != 20 || bloom == nil {
		t.Errorf("password policy %+v breached_check=%v, want min 8/20 with the check on", pol, bloom != nil)
	}
	if storedDecodeCount(t) != before+1 {
		t.Error("unreadable password policy was not counted")
	}
}
