package jobs

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/jobs/store"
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

// holdDeliveries renews the lease of claimed deliveries every lease/3 while their handler runs, also through shutdown,
// like the job heartbeat. claimed is their started_at; the returned function ends the renewals and returns the last
// started_at written, which the outcome must be recorded against.
func (s *Service) holdDeliveries(ctx context.Context, subscription string, ids []uuid.UUID, claimed time.Time) func() time.Time {
	ctx = context.WithoutCancel(ctx)
	quit, done := make(chan struct{}), make(chan struct{})
	held := claimed
	go func() {
		defer close(done)
		t := time.NewTicker(max(s.deliveryLease()/3, minHeartbeatInterval))
		defer t.Stop()
		for {
			select {
			case <-quit:
				return
			case <-t.C:
				now := s.now()
				// not cancelled by quit: an update must not be interrupted between commit and reply
				uctx, cancel := context.WithTimeout(ctx, 10*time.Second)
				n, err := store.New(s.DB).ExtendDeliveryLeases(uctx, store.ExtendDeliveryLeasesParams{
					Subscription: subscription, EventIds: ids, Now: now, StartedAt: held,
				})
				cancel()
				switch {
				case err != nil:
					s.logger().Warn("event delivery lease renewal failed", "subscription", subscription, "err", err)
				case n == 0:
					s.logger().Warn("event delivery lease lost", "subscription", subscription, "events", len(ids))
					return
				default:
					held = now
				}
			}
		}
	}()
	return func() time.Time {
		close(quit)
		<-done
		return held
	}
}

// RunReclaim reclaims stuck event deliveries (ReclaimStuckDeliveries) and expired job leases (ReclaimLeases) at once
// and then every reclaimEvery until ctx ends. It has its own goroutine so that a dispatcher or every job worker busy in
// a long handler does not delay it (B7-N08).
func (s *Service) RunReclaim(ctx context.Context) {
	t := time.NewTicker(reclaimEvery)
	defer t.Stop()
	for {
		_, err := s.safeStep(ctx, func(ctx context.Context) (bool, error) {
			s.reclaimLeasesThrottled(ctx, s.now())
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
