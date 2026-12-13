package ratelimit

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// EXTERNAL-7 4.6: the per-pod limiter stays under its cap while every request brings a new key, and an expired
// window is dropped before a live one.
func TestT_2_MemoryLimiterBounded(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	m := NewMemoryLimiter(func() time.Time { return now })
	m.SetMaxBuckets(100)
	spray := func(prefix string, n int) {
		for i := range n {
			if _, err := m.Allow(ctx, "api", fmt.Sprintf("%s%d", prefix, i), 1, time.Minute); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Add(ctx, "bulk", fmt.Sprintf("%s%d", prefix, i), 1, time.Minute); err != nil {
				t.Fatal(err)
			}
			if n := len(m.buckets); n > 100 {
				t.Fatalf("%d buckets after %d keys, cap 100", n, i+1)
			}
		}
	}
	spray("same-tick-", 1000) // identical start times: nothing is "older"

	// Expired windows go first: a live counter keeps its count when the cap is reached by expired keys.
	clear(m.buckets)
	spray("old-", 49)
	now = now.Add(2 * time.Minute)
	if d, _ := m.Allow(ctx, "api", "victim", 1, time.Minute); !d.Allowed {
		t.Fatal("first request refused")
	}
	spray("new-", 1)
	spray("more-", 1)
	if d, _ := m.Allow(ctx, "api", "victim", 1, time.Minute); d.Allowed {
		t.Fatal("the live counter was evicted while expired ones were there")
	}
}
