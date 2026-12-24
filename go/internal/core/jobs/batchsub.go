package jobs

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/jobs/store"
	"github.com/hieunyit/webkit/go/module"
)

type batchSub struct {
	size, maxAttempts int
	fn                func(context.Context, []module.Event) error
}

type claimed struct {
	ev           module.Event
	attempt, max int32
}

// SetBatchHandler makes the outbox subscription name deliver up to size due events per call of fn (M1, AUD-05:
// the audit forwarder POSTs batches). The subscription itself stays declared by its module (module.Subscription,
// which still names the event and serves as the single-event fallback); fn replaces its Handle in the dispatcher.
// The batch succeeds or fails as a whole: on failure every delivery of it is retried with backoff, and each one is
// dead-lettered (status failed) once it has used maxAttempts attempts (0 keeps the stored max_attempts).
func (s *Service) SetBatchHandler(name string, size, maxAttempts int, fn func(context.Context, []module.Event) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.batchSubs == nil {
		s.batchSubs = map[string]batchSub{}
	}
	if fn == nil {
		delete(s.batchSubs, name)
		return
	}
	s.batchSubs[name] = batchSub{size: max(size, 1), maxAttempts: maxAttempts, fn: fn}
}

// dispatchBatch claims up to bs.size-1 more due deliveries of subscription subName in tx (which already holds
// first), commits, runs the batch handler and records the outcome of every delivery.
func (s *Service) dispatchBatch(ctx context.Context, tx pgx.Tx, subName string, bs batchSub, first claimed, now time.Time) (bool, error) {
	items := []claimed{first}
	if bs.size > 1 {
		q := store.New(tx)
		rows, err := q.ClaimDueDeliveriesForSubscription(ctx, store.ClaimDueDeliveriesForSubscriptionParams{
			Subscription: subName, Now: now, Exclude: first.ev.ID, Lim: int32(bs.size - 1)})
		if err != nil {
			return false, err
		}
		if len(rows) > 0 {
			extraIDs := make([]uuid.UUID, 0, len(rows))
			for _, r := range rows {
				c := claimed{ev: module.Event{ID: r.EventID, Type: r.Type, Source: r.Source, OccurredAt: r.OccurredAt, Data: r.Data},
					attempt: r.Attempt + 1, max: r.MaxAttempts}
				extraIDs = append(extraIDs, c.ev.ID)
				items = append(items, c)
			}
			if err := q.StartDeliveries(ctx, store.StartDeliveriesParams{Subscription: subName, EventIds: extraIDs, Now: now}); err != nil {
				return false, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	evs := make([]module.Event, len(items))
	allIDs := make([]uuid.UUID, len(items))
	for i, c := range items {
		evs[i] = c.ev
		allIDs[i] = c.ev.ID
	}
	fn := bs.fn
	s.mu.RLock()
	mod, gate := s.subModules[subName], s.Plugins
	timeout := s.subsByName[subName].Timeout
	s.mu.RUnlock()
	if gate != nil && gate.IsPlugin(mod) { // P5: a plugin's batch handler runs isolated like its single subscriptions
		fn = gate.WrapBatch(mod, fn)
	}
	held := s.holdDeliveries(ctx, subName, allIDs, now)
	handleErr := s.runBounded(ctx, timeout, mod, "event", func(ctx context.Context) error { return s.safeBatch(ctx, fn, evs) },
		"subscription", subName, "events", len(items), "attempt", first.attempt)
	now = held() // the claim as last renewed
	// Bookkeeping must survive shutdown so delivered batches are not stuck 'running' for 10m and redelivered.
	bookCtx, bookCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer bookCancel()
	dbq := store.New(s.DB)
	doneAt := s.now()
	if handleErr == nil {
		n, err := dbq.MarkDeliveriesDelivered(bookCtx, store.MarkDeliveriesDeliveredParams{
			Subscription: subName, EventIds: allIDs, DeliveredAt: doneAt, StartedAt: now,
		})
		return true, s.deliveryBooked(subName, len(allIDs), n, err)
	}
	code := deliveryCode(handleErr)
	s.logger().Error("event batch delivery failed", "subscription", subName, "events", len(items), "attempt", first.attempt, "error", handleErr)
	retryByDelay := map[time.Duration][]uuid.UUID{}
	var failedIDs []uuid.UUID
	for _, c := range items {
		maxA := c.max
		if bs.maxAttempts > 0 {
			maxA = int32(bs.maxAttempts)
		}
		if c.attempt < maxA {
			d := s.backoff(int(c.attempt))
			retryByDelay[d] = append(retryByDelay[d], c.ev.ID)
		} else {
			failedIDs = append(failedIDs, c.ev.ID)
		}
	}
	for d, ids := range retryByDelay {
		n, err := dbq.RetryDeliveries(bookCtx, store.RetryDeliveriesParams{
			Subscription: subName, EventIds: ids, NextAttemptAt: doneAt.Add(d), LastError: code, StartedAt: now,
		})
		if err := s.deliveryBooked(subName, len(ids), n, err); err != nil {
			return true, err
		}
	}
	if len(failedIDs) > 0 {
		n, err := dbq.MarkDeliveriesFailed(bookCtx, store.MarkDeliveriesFailedParams{
			Subscription: subName, EventIds: failedIDs, LastError: code, StartedAt: now,
		})
		if err := s.deliveryBooked(subName, len(failedIDs), n, err); err != nil {
			return true, err
		}
	}
	return true, nil
}

// safeBatch runs fn, turning a panic into an error (the deliveries are then retried).
func (s *Service) safeBatch(ctx context.Context, fn func(context.Context, []module.Event) error, evs []module.Event) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("batch handler panic: %v", p)
		}
	}()
	return fn(ctx, evs)
}
