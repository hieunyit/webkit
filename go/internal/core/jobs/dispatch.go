package jobs

import (
	"context"
	"sync"
	"time"
)

// COR-11: events.concurrency dispatchers per process. Ordered subscriptions (module.Subscription.Unordered false, the
// default) share one lane: at most one of their deliveries runs at a time, claimed by next_attempt_at, as with a
// single dispatcher. An Unordered subscription holds at most events.concurrency-1 dispatchers, so one hung subscriber
// never takes them all. With events.concurrency <= 1 nothing is tracked.
type dispatchLanes struct {
	claim    sync.Mutex // serialises "choose what to skip, claim, mark as running"
	mu       sync.Mutex
	ordered  int            // running deliveries of ordered subscriptions
	inflight map[string]int // running deliveries per unordered subscription
}

// busySubscriptions lists the subscriptions that must not be claimed now. Callers hold lanes.claim.
func (s *Service) busySubscriptions() []string {
	s.lanes.mu.Lock()
	defer s.lanes.mu.Unlock()
	s.mu.RLock()
	defer s.mu.RUnlock()
	var busy []string
	for name, sub := range s.subsByName {
		if !sub.Unordered && s.lanes.ordered > 0 || sub.Unordered && s.lanes.inflight[name] >= s.EventConcurrency-1 {
			busy = append(busy, name)
		}
	}
	return busy
}

// occupy marks one delivery of subscription name as running and returns the function that ends it.
func (s *Service) occupy(name string) func() {
	s.mu.RLock()
	unordered := s.subsByName[name].Unordered
	s.mu.RUnlock()
	add := func(n int) {
		s.lanes.mu.Lock()
		defer s.lanes.mu.Unlock()
		if !unordered {
			s.lanes.ordered += n
			return
		}
		if s.lanes.inflight == nil {
			s.lanes.inflight = map[string]int{}
		}
		s.lanes.inflight[name] += n
	}
	add(1)
	return func() { add(-1) }
}

// RunReclaim reclaims stuck event deliveries (ReclaimStuckDeliveries) at once and then every reclaimEvery until ctx
// ends. It has its own goroutine so that a dispatcher busy in a long handler does not delay it.
func (s *Service) RunReclaim(ctx context.Context) {
	t := time.NewTicker(reclaimEvery)
	defer t.Stop()
	for {
		_, err := s.safeStep(ctx, func(ctx context.Context) (bool, error) {
			_, err := s.ReclaimStuckDeliveries(ctx)
			return false, err
		})
		if err != nil && ctx.Err() == nil {
			s.logger().Warn("reclaim stuck event deliveries failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
