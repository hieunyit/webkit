package plugins

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	platotel "github.com/hieunyit/webkit/go/internal/platform/otel"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
)

// runtime is the per-plugin fault-isolation state (PLATFORM-EXT-PLAN §1.9.3).
type runtime struct {
	m    *Manager
	p    *Plugin
	sem  chan struct{} // HTTP concurrency
	jobs chan struct{} // job + delivery worker cap

	mu       sync.Mutex
	tokens   float64
	last     time.Time
	failures []time.Time // panics / 5xx inside the breaker window
	tripping bool        // a trip is being written (or was written); reset when every attempt failed, and on :enable
}

// Trip retry when writing the tripped state fails (database down): attempts with exponential backoff, then the
// breaker is re-armed so the next failure retries (P6, EXTERNAL-6 7). Variables so tests can shorten them.
var (
	tripAttempts = 5
	tripBackoff  = time.Second
)

func newRuntime(m *Manager, p *Plugin) *runtime {
	return &runtime{m: m, p: p, sem: make(chan struct{}, p.Limits.Concurrency),
		jobs: make(chan struct{}, p.Limits.JobWorkers), tokens: float64(p.Limits.Burst)}
}

// allow takes one token from the route-group bucket; it returns the wait until the next token when empty.
func (rt *runtime) allow() (bool, time.Duration) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	now := rt.m.now()
	if !rt.last.IsZero() {
		rt.tokens = math.Min(float64(rt.p.Limits.Burst), rt.tokens+now.Sub(rt.last).Seconds()*rt.p.Limits.RateLimit)
	}
	rt.last = now
	if rt.tokens >= 1 {
		rt.tokens--
		return true, 0
	}
	return false, time.Duration((1 - rt.tokens) / rt.p.Limits.RateLimit * float64(time.Second))
}

func (rt *runtime) resetBreaker() {
	rt.mu.Lock()
	rt.failures, rt.tripping = nil, false
	rt.mu.Unlock()
}

// fail records a panic or 5xx; reaching the threshold within the window trips the plugin (once).
func (rt *runtime) fail(cause string) {
	cfg := rt.m.cfg
	rt.mu.Lock()
	now := rt.m.now()
	cut := now.Add(-cfg.BreakerWindow)
	keep := rt.failures[:0]
	for _, t := range rt.failures {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	rt.failures = append(keep, now)
	trip := len(rt.failures) >= cfg.BreakerThreshold && !rt.tripping
	if trip {
		rt.tripping = true
	}
	rt.mu.Unlock()
	if trip {
		go rt.tripWithRetry(cause)
	}
}

// tripWithRetry writes the tripped state, retrying a transient failure with backoff. When every attempt fails,
// `tripping` is reset so a later failure starts a new trip instead of the breaker staying silently disarmed.
func (rt *runtime) tripWithRetry(cause string) {
	trip := rt.m.trip
	if trip == nil {
		trip = rt.m.Trip
	}
	wait := tripBackoff
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := trip(ctx, rt.p.ID, cause)
		cancel()
		if err == nil {
			return
		}
		rt.m.log.Error("plugin trip failed", "plugin", rt.p.ID, "attempt", attempt, "err", err)
		if attempt >= tripAttempts {
			break
		}
		time.Sleep(wait)
		wait *= 2
	}
	rt.mu.Lock()
	rt.tripping = false
	rt.mu.Unlock()
}

// Trip opens the circuit breaker: state tripped cluster-wide, audit plugin.tripped, alert via webkit_plugin_tripped.
// Only a manual :enable clears it.
func (m *Manager) Trip(ctx context.Context, id, cause string) error {
	p := m.plugins[id]
	if p == nil {
		return fmt.Errorf("unknown plugin %q", id)
	}
	m.log.Error("plugin circuit breaker tripped", "plugin", id, "cause", cause)
	now := m.now().UTC()
	if m.db == nil {
		m.mu.Lock()
		r := m.rows[id]
		r.ID, r.State, r.StateReason, r.TrippedAt = id, plugingate.Tripped, ReasonBreakerTripped, &now
		if r.Version == 0 {
			r.Enabled, r.Version = p.Manifest.DefaultEnabled, 1
		}
		m.rows[id] = r
		m.mu.Unlock()
		m.publishStateMetrics()
		return nil
	}
	var row Row
	err := pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		var err error
		row, err = scanRow(tx.QueryRow(ctx, `UPDATE core.plugins SET state='tripped', state_reason=$2, tripped_at=$3,
			updated_at=$3, version=version+1 WHERE id=$1 AND state <> 'tripped' RETURNING `+rowCols, id, ReasonBreakerTripped, now))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // already tripped by another pod
		}
		if err != nil {
			return err
		}
		// Review of wave R: a tripped plugin loses its plugin_read grants (as reader and as target). In a savepoint: a
		// failed REVOKE must not keep the plugin active.
		if gerr := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return m.applyPluginRead(ctx, sp) }); gerr != nil {
			m.log.Error("plugin tripped but its plugin_read grants were not re-applied", "plugin", id, "err", gerr)
		}
		if m.hooks.OnTrip != nil {
			return m.hooks.OnTrip(ctx, tx, id, cause)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if row.ID != "" {
		m.setRow(row)
	}
	return m.Refresh(ctx)
}

// statusWriter records the status of a plugin response.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(c int) {
	if w.status == 0 {
		w.status = c
	}
	w.ResponseWriter.WriteHeader(c)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// GatedError is the 404 plugin_disabled problem.
func GatedError(id, state string) error {
	return apierr.New(apierr.CodePluginDisabled).With("plugin", id).With("state", state)
}

// WrapHTTP is the outermost wrapper of every plugin route (contract §5): gate (404 plugin_disabled), rate limit and
// concurrency (503 plugin_unavailable + Retry-After), deadline, recover (500, plugin label) and breaker accounting.
func (m *Manager) WrapHTTP(id string, streaming bool, h http.Handler) http.Handler {
	p := m.plugins[id]
	if p == nil {
		return h
	}
	rt := p.rt
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if st := m.State(id); st != plugingate.Enabled {
			metrics.PluginRejected.WithLabelValues(id, "gated").Inc()
			apierr.Write(w, r, GatedError(id, st))
			return
		}
		if !m.requiresActive(p, 0) {
			metrics.PluginRejected.WithLabelValues(id, "gated").Inc()
			apierr.Write(w, r, GatedError(id, plugingate.Disabled))
			return
		}
		if ok, wait := rt.allow(); !ok {
			metrics.PluginRejected.WithLabelValues(id, "rate_limit").Inc()
			apierr.Write(w, r, unavailable(id, "rate_limit", wait))
			return
		}
		select {
		case rt.sem <- struct{}{}:
		default:
			metrics.PluginRejected.WithLabelValues(id, "concurrency").Inc()
			apierr.Write(w, r, unavailable(id, "concurrency", time.Second))
			return
		}
		inflight := metrics.PluginInflight.WithLabelValues(id)
		inflight.Inc()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			panicked := false
			<-rt.sem
			inflight.Dec()
			if v := recover(); v != nil {
				if e, ok := v.(error); ok && errors.Is(e, http.ErrAbortHandler) {
					panic(v)
				}
				metrics.PluginPanics.WithLabelValues(id, "http").Inc()
				m.log.Error("plugin handler panicked", "plugin", id, "method", r.Method, "path", platotel.RedactPath(r.URL.Path),
					"panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				if sw.status == 0 {
					apierr.Write(sw, r, apierr.Internal(fmt.Errorf("plugin %s panicked", id)))
				}
				sw.status = http.StatusInternalServerError
				rt.fail("panic")
				panicked = true
			}
			st := sw.status
			if st == 0 {
				st = http.StatusOK
			}
			metrics.PluginRequests.WithLabelValues(id, strconv.Itoa(st/100)+"xx").Inc()
			if st >= 500 && st != http.StatusServiceUnavailable && !panicked { // a panic counts once
				rt.fail("http_5xx")
			}
		}()
		if !streaming && p.Limits.Timeout > 0 {
			ctx, cancel := context.WithTimeout(r.Context(), p.Limits.Timeout)
			defer cancel()
			r = r.WithContext(ctx)
		}
		h.ServeHTTP(sw, r.WithContext(module.WithPluginRequest(actorctx.WithPlugin(r.Context(), id), id)))
	})
}

func unavailable(id, reason string, wait time.Duration) error {
	secs := max(int(math.Ceil(wait.Seconds())), 1)
	return apierr.New(apierr.CodePluginUnavailable).With("plugin", id).With("reason", reason).
		WithHeader("Retry-After", strconv.Itoa(secs))
}

// requiresActive: every plugin in requires is itself enabled (transitively, bounded depth).
func (m *Manager) requiresActive(p *Plugin, depth int) bool {
	if depth > 16 {
		return false
	}
	for _, r := range p.Manifest.Requires {
		q := m.plugins[r]
		if q == nil || m.State(r) != plugingate.Enabled || !m.requiresActive(q, depth+1) {
			return false
		}
	}
	return true
}

// ---- jobs & events (plugingate.Jobs) ----

// Claimable implements plugingate.Jobs: non-plugins always; plugins when enabled (or for obligation jobs) and under
// the worker cap.
func (m *Manager) Claimable(mod string, obligation bool) bool {
	p := m.plugins[mod]
	if p == nil {
		return true
	}
	if !obligation && (m.State(mod) != plugingate.Enabled || !m.requiresActive(p, 0)) {
		return false
	}
	if obligation && m.State(mod) == plugingate.Failed {
		r, _ := p.Failed()
		if r == ReasonInitFailed || r == ReasonDepsFailed { // never initialised: handlers have no deps
			return false
		}
	}
	return len(p.rt.jobs) < cap(p.rt.jobs)
}

// WrapJob implements plugingate.Jobs.
func (m *Manager) WrapJob(mod string, h module.JobHandler) module.JobHandler {
	p := m.plugins[mod]
	if p == nil || h.Handle == nil {
		return h
	}
	inner := h.Handle
	h.Handle = func(ctx context.Context, j module.Job) error {
		return m.runWork(ctx, p, "job", func(ctx context.Context) error { return inner(ctx, j) })
	}
	return h
}

// WrapSubscription implements plugingate.Jobs.
func (m *Manager) WrapSubscription(mod string, s module.Subscription) module.Subscription {
	p := m.plugins[mod]
	if p == nil || s.Handle == nil {
		return s
	}
	inner := s.Handle
	s.Handle = func(ctx context.Context, e module.Event) error {
		return m.runWork(ctx, p, "event", func(ctx context.Context) error { return inner(ctx, e) })
	}
	return s
}

// RecordPanic implements plugingate.PanicReporter: a panic of plugin code recovered by a core component (search
// fan-out) is logged with the plugin label, counted and fed to the breaker like an HTTP or job panic.
func (m *Manager) RecordPanic(mod, kind string, v any) {
	p := m.plugins[mod]
	if p == nil {
		return
	}
	metrics.PluginPanics.WithLabelValues(p.ID, kind).Inc()
	m.log.Error("plugin "+kind+" panicked", "plugin", p.ID, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
	p.rt.fail("panic")
}

// WrapBatch implements plugingate.Jobs: a plugin's batch subscription handler gets the isolation of a single
// subscription (recover with the plugin label, job worker cap, breaker accounting, panics_total{kind="event"}).
func (m *Manager) WrapBatch(mod string, fn plugingate.BatchFunc) plugingate.BatchFunc {
	p := m.plugins[mod]
	if p == nil || fn == nil {
		return fn
	}
	return func(ctx context.Context, evs []module.Event) error {
		return m.runWork(ctx, p, "event", func(ctx context.Context) error { return fn(ctx, evs) })
	}
}

func (m *Manager) runWork(ctx context.Context, p *Plugin, kind string, fn func(context.Context) error) (err error) {
	select {
	case p.rt.jobs <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() {
		<-p.rt.jobs
		if v := recover(); v != nil {
			metrics.PluginPanics.WithLabelValues(p.ID, kind).Inc()
			m.log.Error("plugin "+kind+" panicked", "plugin", p.ID, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			p.rt.fail("panic")
			err = fmt.Errorf("plugin %s %s panicked: %v", p.ID, kind, v)
		}
	}()
	return fn(ctx)
}

// GoFunc returns Deps.Go for a module: goroutines bound to ctx with recover and the module label (plugins count
// panics toward the breaker).
func (m *Manager) GoFunc(ctx context.Context, mod string, wg *sync.WaitGroup) module.PluginGoFunc {
	return func(name string, fn func(ctx context.Context)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if v := recover(); v != nil {
					m.log.Error("goroutine panicked", "module", mod, "plugin", mod, "name", name, "panic", fmt.Sprint(v),
						"stack", string(debug.Stack()))
					if p := m.plugins[mod]; p != nil {
						metrics.PluginPanics.WithLabelValues(mod, "go").Inc()
						p.rt.fail("panic")
					}
				}
			}()
			fn(ctx)
		}()
	}
}

// RunnerPoll is how often a plugin Runner's gate is re-checked (P5; tests shorten it).
var RunnerPoll = time.Second

// RunPluginRunner runs a plugin's module.Runner only while the plugin is active (enabled, requirements enabled): it
// waits while the plugin is disabled, tripped or pending approval, cancels Run's context when the plugin becomes
// gated, and starts it again once re-enabled (P5). A panic is recovered (plugin label, breaker); a Run that returns
// on its own while active is restarted after a pause. It returns when ctx ends and Run has returned.
func (m *Manager) RunPluginRunner(ctx context.Context, id string, r module.Runner) {
	for ctx.Err() == nil {
		if !m.Active(id) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(RunnerPoll):
			}
			continue
		}
		rctx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); m.runOnce(rctx, id, r) }()
		tick := time.NewTicker(RunnerPoll)
	watch:
		for {
			select {
			case <-done:
				break watch
			case <-ctx.Done():
				cancel()
				<-done
				break watch
			case <-tick.C:
				if !m.Active(id) {
					m.log.Info("plugin runner stopped: plugin gated", "plugin", id, "reason", m.State(id))
					cancel()
					<-done
					break watch
				}
			}
		}
		tick.Stop()
		stopped := rctx.Err() != nil
		cancel()
		if !stopped && ctx.Err() == nil { // returned or panicked by itself: pause before a restart
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * RunnerPoll):
			}
		}
	}
}

func (m *Manager) runOnce(ctx context.Context, id string, r module.Runner) {
	defer func() {
		if v := recover(); v != nil {
			metrics.PluginPanics.WithLabelValues(id, "runner").Inc()
			m.log.Error("plugin runner panicked", "plugin", id, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
			if p := m.plugins[id]; p != nil {
				p.rt.fail("panic")
			}
		}
	}()
	if err := r.Run(ctx); err != nil && ctx.Err() == nil {
		m.log.Error("plugin runner stopped", "plugin", id, "err", err)
	}
}
