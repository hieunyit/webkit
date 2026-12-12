package plugins

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

// TestP_6_TripRetriedAndRearmed: a transient Trip failure is retried with backoff; when every attempt fails the
// breaker is re-armed (tripping reset) so the next failure trips again instead of the plugin staying un-tripped.
func TestP_6_TripRetriedAndRearmed(t *testing.T) {
	oldA, oldB := tripAttempts, tripBackoff
	tripAttempts, tripBackoff = 3, time.Millisecond
	t.Cleanup(func() { tripAttempts, tripBackoff = oldA, oldB })

	m := New(Config{BreakerThreshold: 2, BreakerWindow: time.Minute}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p := &Plugin{ID: "x", Limits: Limits{Concurrency: 1, JobWorkers: 1, RateLimit: 10, Burst: 10}}
	p.rt = newRuntime(m, p)
	m.plugins["x"] = p

	var calls, failUntil atomic.Int32
	done := make(chan struct{}, 16)
	m.trip = func(context.Context, string, string) error {
		n := calls.Add(1)
		defer func() { done <- struct{}{} }()
		if n <= failUntil.Load() {
			return errors.New("db down")
		}
		return nil
	}
	wait := func(n int) {
		t.Helper()
		for range n {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatalf("trip not attempted (calls=%d)", calls.Load())
			}
		}
	}
	tripping := func() bool { p.rt.mu.Lock(); defer p.rt.mu.Unlock(); return p.rt.tripping }

	// transient: first attempt fails, the retry succeeds; the breaker stays armed-off (tripped) afterwards
	failUntil.Store(1)
	p.rt.fail("panic")
	p.rt.fail("panic")
	wait(2)
	if calls.Load() != 2 || !tripping() {
		t.Fatalf("transient failure must be retried once: calls=%d tripping=%v", calls.Load(), tripping())
	}

	// persistent: every attempt fails => tripping reset, the next failure starts a new trip
	p.rt.resetBreaker()
	calls.Store(0)
	failUntil.Store(100)
	p.rt.fail("panic")
	p.rt.fail("panic")
	wait(3)
	deadline := time.Now().Add(2 * time.Second)
	for tripping() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if calls.Load() != 3 || tripping() {
		t.Fatalf("all attempts failed: calls=%d tripping=%v (want 3, false)", calls.Load(), tripping())
	}
	failUntil.Store(0)
	p.rt.fail("panic")
	wait(1)
	if calls.Load() != 4 {
		t.Fatalf("re-armed breaker must trip again: calls=%d", calls.Load())
	}
}
