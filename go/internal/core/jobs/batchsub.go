package jobs

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/jobs/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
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
		for _, r := range rows {
			c := claimed{ev: module.Event{ID: r.EventID, Type: r.Type, Source: r.Source, OccurredAt: r.OccurredAt, Data: r.Data},
				attempt: r.Attempt + 1, max: r.MaxAttempts}
			if err := q.StartDelivery(ctx, store.StartDeliveryParams{EventID: c.ev.ID, Subscription: subName, Attempt: c.attempt, Now: now}); err != nil {
				return false, err
			}
			items = append(items, c)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	evs := make([]module.Event, len(items))
	for i, c := range items {
		evs[i] = c.ev
	}
	fn := bs.fn
	s.mu.RLock()
	mod, gate := s.subModules[subName], s.Plugins
	s.mu.RUnlock()
	if gate != nil && gate.IsPlugin(mod) { // P5: a plugin's batch handler runs isolated like its single subscriptions
		fn = gate.WrapBatch(mod, fn)
	}
	handleErr := s.safeBatch(ctx, fn, evs)
	dbq := store.New(s.DB)
	doneAt := s.now()
	if handleErr == nil {
		for _, c := range items {
			if err := dbq.MarkDeliveryDelivered(ctx, store.MarkDeliveryDeliveredParams{EventID: c.ev.ID, Subscription: subName, DeliveredAt: doneAt}); err != nil {
				return true, err
			}
		}
		return true, nil
	}
	code, _ := apierr.Public(handleErr)
	s.logger().Error("event batch delivery failed", "subscription", subName, "events", len(items), "attempt", first.attempt, "error", handleErr)
	for _, c := range items {
		maxA := c.max
		if bs.maxAttempts > 0 {
			maxA = int32(bs.maxAttempts)
		}
		var err error
		if c.attempt < maxA {
			err = dbq.RetryDelivery(ctx, store.RetryDeliveryParams{EventID: c.ev.ID, Subscription: subName,
				NextAttemptAt: doneAt.Add(s.backoff(int(c.attempt))), LastError: code})
		} else {
			err = dbq.MarkDeliveryFailed(ctx, store.MarkDeliveryFailedParams{EventID: c.ev.ID, Subscription: subName, LastError: code})
		}
		if err != nil {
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
