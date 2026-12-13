package ratelimit

import (
	"context"
	"math"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// BatchCounter is a Counter that adds to many keys of one scope in a single round trip (Q2): keys are distinct,
// ns[i] is added to keys[i], and the returned totals are in the order of keys.
type BatchCounter interface {
	AddBatch(ctx context.Context, scope string, keys []string, ns []int, window time.Duration) (totals []int, err error)
}

// AddBatch implements BatchCounter with one multi-row upsert (unnest) into core.rate_limits. Rows are written in key
// order so two replicas flushing overlapping keys lock them in the same order (no deadlock).
func (p *PGLimiter) AddBatch(ctx context.Context, scope string, keys []string, ns []int, window time.Duration) ([]int, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	winSec := max(int(math.Ceil(window.Seconds())), 1)
	ns32 := make([]int32, len(ns))
	for i, n := range ns {
		ns32[i] = int32(min(n, math.MaxInt32))
	}
	rows, err := p.pool.Query(ctx, `
		INSERT INTO core.rate_limits AS r (scope, key, count, window_start, window_seconds)
		SELECT $1, t.k, t.n, COALESCE($3::timestamptz, now()), $4 FROM unnest($2::text[], $5::int[]) AS t(k, n) ORDER BY t.k
		ON CONFLICT (scope, key) DO UPDATE
		SET count = CASE
				WHEN r.window_start + make_interval(secs => r.window_seconds) <= COALESCE($3::timestamptz, now()) THEN EXCLUDED.count
				ELSE LEAST(r.count::bigint + EXCLUDED.count, 2147483647)::int
			END,
			window_start = CASE
				WHEN r.window_start + make_interval(secs => r.window_seconds) <= COALESCE($3::timestamptz, now()) THEN COALESCE($3::timestamptz, now())
				ELSE r.window_start
			END,
			window_seconds = $4
		RETURNING r.key, r.count`, scope, keys, p.nowArg(), winSec, ns32)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byKey := make(map[string]int, len(keys))
	for rows.Next() {
		var k string
		var c int
		if err := rows.Scan(&k, &c); err != nil {
			return nil, err
		}
		byKey[k] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]int, len(keys))
	for i, k := range keys {
		out[i] = byKey[k]
	}
	return out, nil
}

// AddBatch implements BatchCounter per replica (Add for each key).
func (m *MemoryLimiter) AddBatch(ctx context.Context, scope string, keys []string, ns []int, window time.Duration) ([]int, error) {
	out := make([]int, len(keys))
	for i, k := range keys {
		out[i], _ = m.Add(ctx, scope, k, ns[i], window)
	}
	return out, nil
}

// BatcherOptions tune a BulkReadBatcher. Zero values take the defaults.
type BatcherOptions struct {
	// FlushInterval is the longest a counted read waits before it reaches the store (default 5 s).
	FlushInterval time.Duration
	// MaxKeys flushes early once this many actors have pending rows (default 500).
	MaxKeys int
	// Now is the clock (tests).
	Now func() time.Time
}

// BulkReadAlertFunc is called once per actor per window, cluster-wide, when the actor's bulk-read total crosses the
// limit. ctx carries the values of the last request that counted (actor, request id), path is that request's path.
type BulkReadAlertFunc func(ctx context.Context, actor, path string, total int)

type pendingRead struct {
	n    int
	ctx  context.Context
	path string
}

type knownTotal struct {
	total int
	at    time.Time
}

// BulkReadBatcher is BulkReadAlertCounter with the store writes batched (Q2). Each list read adds its rows to an
// in-memory per-actor sum; the sums are written with one multi-row upsert (BatchCounter.AddBatch) every FlushInterval,
// when MaxKeys actors are pending, at once when an actor's known total plus its pending rows crosses the limit, and
// on Close (graceful shutdown). Instead of one UPSERT per list request the store sees at most one statement per
// flush per replica, whatever the request rate.
//
// Semantics: the store total is still shared by every replica and the alert still fires once per actor per window
// cluster-wide (on the flush whose add moves the total over the limit). The price is lag: an actor's rows reach the
// shared total up to FlushInterval later (5 s by default), so a crossing caused by reads on another replica is seen
// up to that much later, and the window of a new actor starts at its first flush rather than its first read. Rows
// pending in a replica that is killed (not shut down) are lost: at most FlushInterval of reads.
type BulkReadBatcher struct {
	store BatchCounter
	limit int
	alert BulkReadAlertFunc
	opts  BatcherOptions

	mu      sync.Mutex
	pending map[string]*pendingRead
	known   map[string]knownTotal
	closed  bool

	flushMu sync.Mutex
	kick    chan struct{}

	reads      atomic.Int64 // list reads counted
	flushes    atomic.Int64 // store statements issued
	flushedKey atomic.Int64 // keys written over all flushes
}

// NewBulkReadBatcher returns a batcher writing to store (limit rows/hour per actor, alert on crossing). Run must be
// running for the timed flushes; Close flushes what is pending.
func NewBulkReadBatcher(store BatchCounter, limit int, alert BulkReadAlertFunc, o BatcherOptions) *BulkReadBatcher {
	if o.FlushInterval <= 0 {
		o.FlushInterval = 5 * time.Second
	}
	if o.MaxKeys <= 0 {
		o.MaxKeys = 500
	}
	if o.Now == nil {
		o.Now = func() time.Time { return time.Now().UTC() }
	}
	return &BulkReadBatcher{store: store, limit: limit, alert: alert, opts: o,
		pending: map[string]*pendingRead{}, known: map[string]knownTotal{}, kick: make(chan struct{}, 1)}
}

// Middleware counts the rows of list reads (same rules as BulkReadAlert) into the batcher.
func (b *BulkReadBatcher) Middleware() func(http.Handler) http.Handler {
	return bulkReadMiddleware(func(r *http.Request, key string, n int) { b.Add(r.Context(), key, r.URL.Path, n) })
}

// Add records n rows read by actor key (ctx and path are kept for the alert).
func (b *BulkReadBatcher) Add(ctx context.Context, key, path string, n int) {
	b.reads.Add(1)
	b.mu.Lock()
	p := b.pending[key]
	if p == nil {
		p = &pendingRead{}
		b.pending[key] = p
	}
	p.n += n
	p.ctx, p.path = context.WithoutCancel(ctx), path
	k, seen := b.known[key]
	if seen && b.opts.Now().Sub(k.at) >= time.Hour {
		k = knownTotal{}
	}
	// Flush now when this replica alone can tell the limit is crossed (alert without the interval lag), or when the
	// batch is full. An actor known to be over the limit does not force flushes.
	early := len(b.pending) >= b.opts.MaxKeys || (k.total <= b.limit && k.total+p.n > b.limit)
	closed := b.closed
	b.mu.Unlock()
	if closed {
		_ = b.Flush(context.WithoutCancel(ctx))
		return
	}
	if early {
		select {
		case b.kick <- struct{}{}:
		default:
		}
	}
}

// Run flushes every FlushInterval (and on early kicks) until ctx ends. Call Close afterwards for the final flush.
func (b *BulkReadBatcher) Run(ctx context.Context) {
	t := time.NewTicker(b.opts.FlushInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-b.kick:
		}
		_ = b.Flush(ctx)
	}
}

// Close implements module.Closer-style shutdown: it flushes the pending rows; later Adds flush synchronously.
func (b *BulkReadBatcher) Close(ctx context.Context) error {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	return b.Flush(ctx)
}

// Flush writes the pending sums in one AddBatch and raises the alerts of the actors whose total crossed the limit.
// On a store error the sums are put back for the next flush.
func (b *BulkReadBatcher) Flush(ctx context.Context) error {
	b.flushMu.Lock()
	defer b.flushMu.Unlock()
	b.mu.Lock()
	batch := b.pending
	b.pending = map[string]*pendingRead{}
	b.mu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	keys := make([]string, 0, len(batch))
	for k := range batch {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	ns := make([]int, len(keys))
	for i, k := range keys {
		ns[i] = batch[k].n
	}
	b.flushes.Add(1)
	totals, err := b.store.AddBatch(ctx, BulkReadScope, keys, ns, time.Hour)
	if err != nil {
		b.mu.Lock()
		for k, p := range batch {
			if q := b.pending[k]; q != nil {
				q.n += p.n
			} else {
				b.pending[k] = p
			}
		}
		b.mu.Unlock()
		return err
	}
	b.flushedKey.Add(int64(len(keys)))
	now := b.opts.Now()
	b.mu.Lock()
	for i, k := range keys {
		b.known[k] = knownTotal{total: totals[i], at: now}
	}
	for k, v := range b.known {
		if now.Sub(v.at) >= time.Hour {
			delete(b.known, k)
		}
	}
	b.mu.Unlock()
	for i, k := range keys {
		if total, n := totals[i], ns[i]; total > b.limit && total-n <= b.limit && b.alert != nil {
			b.alert(batch[k].ctx, k, batch[k].path, total)
		}
	}
	return nil
}

// BatcherStats are cumulative counters: list reads counted, store statements, keys written.
type BatcherStats struct{ Reads, Flushes, Keys int64 }

// Stats returns the cumulative counters (metrics, tests: Flushes/Reads is the write reduction).
func (b *BulkReadBatcher) Stats() BatcherStats {
	return BatcherStats{Reads: b.reads.Load(), Flushes: b.flushes.Load(), Keys: b.flushedKey.Load()}
}
