package jobs

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/jobs/store"
	"github.com/hieunyit/webkit/go/internal/platform/pglisten"
	"github.com/hieunyit/webkit/go/platform/db"
)

// P4b: LISTEN/NOTIFY wake-up. Triggers on core.jobs / core.event_deliveries (migration 202612141000_notify_wakeup)
// NOTIFY these channels when a job becomes queued or a delivery becomes pending; the NOTIFY is delivered at COMMIT.
// One listener per process holds a DEDICATED connection (not taken from the pool, so it never reduces db.max_conns
// for requests and jobs, but it is one more server connection per replica: replicas x (max_conns + 1), see
// docs/PERF.md "Sizing"). While it is connected idle loops sleep up to ListenFallback (or until the next due row),
// otherwise they fall back to the old exponential poll (PollInterval .. IdleMax).
const (
	chanJobs   = "webkit_jobs"
	chanEvents = "webkit_events"

	// DefaultListenFallback is the safety poll interval while LISTEN is connected (a lost NOTIFY, clock skew).
	DefaultListenFallback = 30 * time.Second
	// DefaultListenKeepalive is how often an idle LISTEN connection is checked with a query (pglisten.Wait).
	DefaultListenKeepalive = 25 * time.Second
	listenAppName          = "webkit-listener"
)

// signal is a broadcast: every waiter of C() is released by Broadcast (all job workers wake, not just one).
type signal struct {
	mu sync.Mutex
	ch chan struct{}
}

func newSignal() *signal { return &signal{ch: make(chan struct{})} }

func (s *signal) C() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ch
}

func (s *signal) Broadcast() {
	s.mu.Lock()
	close(s.ch)
	s.ch = make(chan struct{})
	s.mu.Unlock()
}

// waker owns the LISTEN connection state shared by the loops of Run.
type waker struct {
	jobs, events *signal
	connected    atomic.Bool
	connects     atomic.Int64 // successful (re)connects, for tests and logs
}

func newWaker() *waker { return &waker{jobs: newSignal(), events: newSignal()} }

// ListenerConnected reports whether the LISTEN connection is up (tests, diagnostics).
func (s *Service) ListenerConnected() bool { w := s.wake.Load(); return w != nil && w.connected.Load() }

// ListenerConnects is the number of successful LISTEN (re)connects since Run started.
func (s *Service) ListenerConnects() int64 {
	if w := s.wake.Load(); w != nil {
		return w.connects.Load()
	}
	return 0
}

// listen keeps one LISTEN connection open until ctx ends, reconnecting with backoff (1 s .. 30 s). After each
// (re)connect it wakes every loop once, so rows inserted while it was down are not left to the fallback poll.
func (s *Service) listen(ctx context.Context, w *waker) {
	backoff := time.Second
	for ctx.Err() == nil {
		before := w.connects.Load()
		err := s.listenOnce(ctx, w)
		w.connected.Store(false)
		if ctx.Err() != nil {
			return
		}
		if w.connects.Load() > before { // it was up: retry soon
			backoff = time.Second
		}
		s.logger().Warn("job/event LISTEN connection lost; polling until it reconnects", "err", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}

func (s *Service) listenOnce(ctx context.Context, w *waker) error {
	cc, err := db.ListenConnConfig(s.DB, s.ListenURL) // Q2: db.listen_url bypasses a transaction pooler
	if err != nil {
		return err
	}
	cc.RuntimeParams["application_name"] = listenAppName
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	conn, err := pgx.ConnectConfig(cctx, cc)
	cancel()
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, c := context.WithTimeout(context.Background(), 2*time.Second)
		_ = conn.Close(closeCtx)
		c()
	}()
	for _, ch := range []string{chanJobs, chanEvents} {
		if _, err := conn.Exec(ctx, "LISTEN "+ch); err != nil {
			return err
		}
	}
	w.connected.Store(true)
	w.connects.Add(1)
	w.jobs.Broadcast()
	w.events.Broadcast()
	keepalive, kto := s.ListenKeepalive, s.ListenKeepaliveTimeout
	if keepalive <= 0 {
		keepalive = DefaultListenKeepalive
	}
	if kto <= 0 {
		kto = 5 * time.Second
	}
	for {
		n, err := pglisten.Wait(ctx, conn, keepalive, kto)
		if err != nil {
			return err
		}
		if n == nil {
			continue
		}
		switch n.Channel {
		case chanJobs:
			w.jobs.Broadcast()
		case chanEvents:
			w.events.Broadcast()
		}
	}
}

// idleWait is how long an idle loop sleeps. With LISTEN up: until the next due row (a NOTIFY wakes it earlier), at
// least poll and at most ListenFallback. Without: the exponential poll backoff it was given.
func (s *Service) idleWait(ctx context.Context, w *waker, ch string, backoff, poll time.Duration) time.Duration {
	if w == nil || !w.connected.Load() {
		return backoff
	}
	fallback := s.ListenFallback
	if fallback <= 0 {
		fallback = DefaultListenFallback
	}
	q := store.New(s.DB)
	var next time.Time
	var err error
	if ch == chanJobs {
		next, err = q.NextJobDue(ctx)
	} else {
		next, err = q.NextDeliveryDue(ctx)
	}
	if err != nil {
		if db.IsNoRows(err) {
			return fallback
		}
		return backoff
	}
	return min(max(next.Sub(s.now()), poll), fallback)
}
