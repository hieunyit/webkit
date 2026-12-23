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

// planTrip decides the cooldown of a trip of row r at now: the first trip (or one more than BreakerResetAfter after the
// last automatic recovery) lasts BreakerCooldown; each consecutive re-trip doubles it up to BreakerMaxCooldown. Past
// BreakerMaxRecoveries consecutive trips, or with BreakerManual, there is no deadline: an operator must :enable.
func (m *Manager) planTrip(r Row, now time.Time) (TripInfo, *time.Time) {
	streak := 1
	if r.TripStreak > 0 && r.RecoveredAt != nil && now.Sub(*r.RecoveredAt) < m.cfg.BreakerResetAfter {
		streak = r.TripStreak + 1
	}
	info := TripInfo{Streak: streak}
	if m.cfg.BreakerManual || streak > m.cfg.BreakerMaxRecoveries {
		return info, nil
	}
	cd := m.cfg.BreakerCooldown
	for i := 1; i < streak && cd < m.cfg.BreakerMaxCooldown; i++ {
		cd *= 2
	}
	info.Cooldown, info.AutoRecovers = min(cd, m.cfg.BreakerMaxCooldown), true
	until := now.Add(info.Cooldown)
	return info, &until
}

// clockNow is the time the breaker compares deadlines with. Cooldowns are written and checked against the database
// clock, so a pod with a skewed clock can neither trip with a wrong deadline nor recover early; only a test that
// injected a clock (SetClock) uses that clock instead.
func (m *Manager) clockNow(ctx context.Context) (time.Time, error) {
	if m.db == nil || m.clockSet {
		return m.now().UTC(), nil
	}
	var t time.Time
	if err := m.db.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&t); err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// Trip opens the circuit breaker: state tripped cluster-wide with a cooldown deadline (tripped_until), audit
// plugin.tripped, alert via webkit_plugin_tripped. Only an active plugin trips (a plugin that is pending approval or
// failed is already gated, and must not be returned to service by a recovery). The plugin returns to service by
// itself at the deadline (RecoverDue) or at once with a manual :enable; a trip past the recovery budget has no
// deadline and only :enable clears it.
func (m *Manager) Trip(ctx context.Context, id, cause string) error {
	p := m.plugins[id]
	if p == nil {
		return fmt.Errorf("unknown plugin %q", id)
	}
	now, err := m.clockNow(ctx)
	if err != nil {
		return err
	}
	if m.db == nil {
		m.mu.Lock()
		r := m.rows[id]
		if r.State != "" && r.State != dbActive {
			m.mu.Unlock()
			return nil
		}
		info, until := m.planTrip(r, now)
		info.Cause = cause
		m.logTrip(id, info)
		r.ID, r.State, r.StateReason, r.TrippedAt, r.TrippedUntil, r.TripStreak = id, plugingate.Tripped, tripReason(info), &now, until, info.Streak
		if r.Version == 0 {
			r.Enabled, r.Version = p.Manifest.DefaultEnabled, 1
		}
		m.rows[id] = r
		m.publishStateMetricsLocked()
		m.mu.Unlock()
		return nil
	}
	var row Row
	var info TripInfo
	err = pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		cur, err := scanRow(tx.QueryRow(ctx, `SELECT `+rowCols+` FROM core.plugins WHERE id=$1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if cur.State != dbActive {
			return nil // already tripped by another pod, or not serving
		}
		var until *time.Time
		info, until = m.planTrip(cur, now)
		info.Cause = cause
		row, err = scanRow(tx.QueryRow(ctx, `UPDATE core.plugins SET state='tripped', state_reason=$2, tripped_at=$3,
			tripped_until=$4, trip_streak=$5, updated_at=$3, version=version+1 WHERE id=$1 RETURNING `+rowCols,
			id, tripReason(info), now, until, info.Streak))
		if err != nil {
			return err
		}
		// Review of wave R: a tripped plugin loses its plugin_read grants (as reader and as target). In a savepoint: a
		// failed REVOKE must not keep the plugin active (the gate closes either way). The failure is counted, alerted
		// (WebkitPluginGrantApplyFailed) and retried by breakerLoop until the grants follow the state.
		if gerr := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return m.applyPluginRead(ctx, sp) }); gerr != nil {
			m.grantApplyFailed(id, "trip", gerr)
		}
		if m.hooks.OnTrip != nil {
			return m.hooks.OnTrip(ctx, tx, id, info)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if row.ID != "" {
		m.logTrip(id, info)
		m.setRow(row)
	}
	return m.Refresh(ctx)
}

// grantApplyFailed records that the plugin_read / core_api grants could not be reconciled with a state change that was
// committed (the gate itself is already right). breakerLoop retries until it succeeds.
func (m *Manager) grantApplyFailed(id, phase string, err error) {
	metrics.PluginGrantApplyFailures.WithLabelValues(id, phase).Inc()
	m.grantsDirty.Store(true)
	m.log.Error("plugin breaker: grants were not re-applied; will retry", "plugin", id, "reason", phase, "err", err)
}

// retryGrants re-applies the grants after a failed attempt (until one succeeds).
func (m *Manager) retryGrants(ctx context.Context) {
	if m.db == nil || !m.grantsDirty.Load() {
		return
	}
	if err := pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error { return m.applyPluginRead(ctx, tx) }); err != nil {
		m.log.Error("plugin breaker: grant retry failed", "err", err)
		return
	}
	m.grantsDirty.Store(false)
}

func tripReason(i TripInfo) string {
	if i.AutoRecovers {
		return ReasonBreakerTripped
	}
	return ReasonBreakerExhausted
}

func (m *Manager) logTrip(id string, i TripInfo) {
	metrics.PluginBreakerEvents.WithLabelValues(id, "trip").Inc()
	if !i.AutoRecovers {
		metrics.PluginBreakerEvents.WithLabelValues(id, "exhausted").Inc()
	}
	m.log.Error("plugin circuit breaker tripped", "plugin", id, "cause", i.Cause, "count", i.Streak,
		"duration", i.Cooldown.String()) // duration 0s: no automatic recovery follows
}

// RecoverDue returns to service every compiled plugin whose cooldown ended, and returns how many this pod recovered.
// Every pod runs it; the transition is one conditional UPDATE on the row (state='tripped' and tripped_until <= now),
// so exactly one pod wins and the others see no row. The other pods learn of it through the usual NOTIFY refresh.
// The plugin comes back "active" (half-open: full traffic, the breaker armed again with an empty failure window), or
// "pending_approval" when its capabilities changed while it was tripped. A manually disabled plugin never reaches
// here: :disable clears the trip and leaves the plugin disabled.
func (m *Manager) RecoverDue(ctx context.Context) (int, error) {
	now, err := m.clockNow(ctx)
	if err != nil {
		return 0, err
	}
	if m.db == nil {
		return m.recoverDueMemory(now), nil
	}
	rs, err := m.db.Query(ctx, `SELECT id FROM core.plugins WHERE state='tripped' AND tripped_until IS NOT NULL
		AND tripped_until <= $1`, now)
	if err != nil {
		return 0, err
	}
	var due []string
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			rs.Close()
			return 0, err
		}
		if m.plugins[id] != nil { // a pod without the plugin cannot judge its approval
			due = append(due, id)
		}
	}
	rs.Close()
	if err := rs.Err(); err != nil {
		return 0, err
	}
	n := 0
	var firstErr error
	for _, id := range due {
		ok, err := m.recoverOne(ctx, m.plugins[id], now)
		if err != nil {
			m.log.Error("plugin breaker recovery failed", "plugin", id, "err", err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if ok {
			n++
		}
	}
	if n > 0 {
		if err := m.Refresh(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return n, firstErr
}

func (m *Manager) recoverOne(ctx context.Context, p *Plugin, now time.Time) (bool, error) {
	var row Row
	won := false
	err := pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		var err error
		row, err = scanRow(tx.QueryRow(ctx, `UPDATE core.plugins SET
			state = CASE WHEN approved_capabilities_hash = $3 THEN 'active' ELSE 'pending_approval' END,
			state_reason='', tripped_at=NULL, tripped_until=NULL, recovered_at=$2, updated_at=$2, version=version+1
			WHERE id=$1 AND state='tripped' AND tripped_until IS NOT NULL AND tripped_until <= $2
			AND version_installed = $4 RETURNING `+rowCols,
			p.ID, now, p.Hash, p.Manifest.Version))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // another pod recovered it, or an operator changed it
		}
		if err != nil {
			return err
		}
		won = true
		if gerr := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { return m.applyPluginRead(ctx, sp) }); gerr != nil {
			m.grantApplyFailed(p.ID, "recover", gerr) // fail closed: the plugin has fewer grants than it should
		}
		if !row.Enabled { // disabled by an operator while tripped (older binary): not a recovery, nothing to audit
			return nil
		}
		if m.hooks.OnRecover != nil {
			return m.hooks.OnRecover(ctx, tx, p.ID, TripInfo{Streak: row.TripStreak})
		}
		return nil
	})
	if err != nil || !won {
		return false, err
	}
	m.setRow(row)
	p.rt.resetBreaker() // the breaker is armed again with an empty failure window (Refresh would see no tripped->active change: setRow wrote it)
	if !row.Enabled {
		return false, nil
	}
	m.logRecover(p.ID, row)
	return true, nil
}

func (m *Manager) logRecover(id string, r Row) {
	metrics.PluginBreakerEvents.WithLabelValues(id, "recover").Inc()
	m.log.Warn("plugin circuit breaker recovered: plugin returned to service", "plugin", id, "count", r.TripStreak)
}

// recoverDueMemory is RecoverDue without a database (test harness): the rows live in the manager.
func (m *Manager) recoverDueMemory(now time.Time) int {
	m.mu.Lock()
	var out []Row
	for id, r := range m.rows {
		if r.State != plugingate.Tripped || r.TrippedUntil == nil || r.TrippedUntil.After(now) || m.plugins[id] == nil {
			continue
		}
		r.State, r.StateReason, r.TrippedAt, r.TrippedUntil, r.RecoveredAt = dbActive, "", nil, nil, &now
		r.Version++
		m.rows[id] = r
		out = append(out, r)
	}
	var reset []*Plugin
	for _, r := range out {
		reset = append(reset, m.plugins[r.ID])
	}
	m.publishStateMetricsLocked()
	m.mu.Unlock()
	for i, p := range reset {
		p.rt.resetBreaker()
		m.logRecover(p.ID, out[i])
	}
	return len(out)
}

// breakerLoop checks for expired cooldowns every BreakerRecoverEvery until ctx ends.
func (m *Manager) breakerLoop(ctx context.Context) {
	t := time.NewTicker(m.cfg.BreakerRecoverEvery)
	defer t.Stop()
	for {
		if _, err := m.RecoverDue(ctx); err != nil && !errors.Is(err, context.Canceled) {
			m.log.Warn("plugin breaker recovery check failed", "err", err)
		}
		m.retryGrants(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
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
