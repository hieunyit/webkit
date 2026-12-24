package plugins

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// WatchdogConfig bounds what a plugin DB session may hold (P7, docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md H1/H2). The
// per-role guards (statement_timeout, lock_timeout, idle_in_transaction_session_timeout) are set with ALTER ROLE, but
// a plugin can lift them with SET in its own session (Postgres cannot forbid it): the watchdog enforces the ceilings
// from outside, with pg_terminate_backend.
type WatchdogConfig struct {
	Interval      time.Duration // default 5s (plugins.watchdog.interval)
	IdleInTx      time.Duration // idle in transaction longer than this: terminate (default 60s, the idle-in-tx ceiling)
	Statement     time.Duration // one statement running longer: terminate (default 2 × db.statement_timeout, min 30s)
	Blocking      time.Duration // blocking a core session longer: terminate (default 10s, the lock ceiling)
	AdvisoryHold  time.Duration // a role holding an advisory lock longer (any of its backends, continuously): terminate (default 30s)
	MaxXact       time.Duration // a plugin transaction open longer (whatever it does, e.g. pg_sleep loops): terminate (default 5m)
	Disabled      bool
	OnTermination func(plugin, reason string) // tests; default: metric + breaker
}

func (c *WatchdogConfig) defaults() {
	if c.Interval <= 0 {
		c.Interval = 5 * time.Second
	}
	if c.IdleInTx <= 0 {
		c.IdleInTx = time.Minute
	}
	if c.Statement <= 0 {
		c.Statement = time.Minute
	}
	if c.Blocking <= 0 {
		c.Blocking = 10 * time.Second
	}
	if c.AdvisoryHold <= 0 {
		c.AdvisoryHold = 30 * time.Second
	}
	if c.MaxXact <= 0 {
		c.MaxXact = 5 * time.Minute
	}
}

// Watchdog reasons (label reason of webkit_plugin_watchdog_terminations_total).
const (
	WatchdogIdleInTx  = "idle_in_transaction"
	WatchdogStatement = "statement_timeout"
	WatchdogXactAge   = "transaction_age"
	WatchdogAdvisory  = "advisory_lock"
	WatchdogBlocking  = "blocking_core"
)

// backend is one row of core.plugin_backends().
type backend struct {
	pid                        int32
	role                       string
	start                      time.Time
	state                      string
	stateSecs, xactSecs, qSecs float64
	advisory, blocksCore       bool
}

// Watchdog terminates plugin DB backends that hold the core hostage (H1): idle in transaction past the ceiling (a
// plugin that SET idle_in_transaction_session_timeout = 0), a statement past the ceiling (SET statement_timeout = 0),
// an advisory lock held continuously past AdvisoryHold (a plugin blocking a migration or another pod), or a lock a
// core session waits on past Blocking. Each termination is logged, counted (webkit_plugin_watchdog_terminations_total,
// alert PluginWatchdogTerminations) and fed to the plugin's breaker.
type Watchdog struct {
	m   *Manager
	cfg WatchdogConfig

	mu sync.Mutex
	// Per role, not per backend (P7 re-review): a lock passed between two connections of the same plugin, each
	// holding it for less than the limit, still counts as one continuous hold.
	advisory map[string]time.Time // role first seen with some backend holding an advisory lock
	blocking map[string]time.Time // role first seen with some backend blocking a core session
}

// NewWatchdog returns the watchdog of m (core pool m.db).
func (m *Manager) NewWatchdog(cfg WatchdogConfig) *Watchdog {
	cfg.defaults()
	return &Watchdog{m: m, cfg: cfg, advisory: map[string]time.Time{}, blocking: map[string]time.Time{}}
}

// Run checks every Interval until ctx ends.
func (w *Watchdog) Run(ctx context.Context) error {
	if w.cfg.Disabled || w.m.db == nil {
		<-ctx.Done()
		return nil
	}
	t := time.NewTicker(w.cfg.Interval)
	defer t.Stop()
	for {
		if _, err := w.Check(ctx); err != nil && !errors.Is(err, context.Canceled) {
			w.m.log.Warn("plugin watchdog check failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

// Check runs one pass and returns the number of backends terminated.
func (w *Watchdog) Check(ctx context.Context) (int, error) {
	if w.m.db == nil {
		return 0, nil
	}
	// A core.plugin_migrating row whose backend is gone must not exempt a later backend that reuses the pid (the
	// exemption is keyed on pid and backend_start anyway); forget it.
	_, _ = w.m.db.Exec(ctx, `DELETE FROM core.plugin_migrating m WHERE NOT EXISTS (SELECT 1 FROM pg_stat_activity a
		WHERE a.pid = m.pid)`)
	rows, err := w.m.db.Query(ctx, `SELECT pid, role, backend_start, state, state_secs, xact_secs, query_secs, advisory, blocks_core
		FROM core.plugin_backends()`)
	if err != nil {
		return 0, err
	}
	var bs []backend
	for rows.Next() {
		var b backend
		if err := rows.Scan(&b.pid, &b.role, &b.start, &b.state, &b.stateSecs, &b.xactSecs, &b.qSecs, &b.advisory, &b.blocksCore); err != nil {
			rows.Close()
			return 0, err
		}
		bs = append(bs, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	now := w.m.now()
	w.mu.Lock()
	type kill struct {
		b      backend
		reason string
	}
	var kills []kill
	secs := func(d time.Duration) float64 { return d.Seconds() }
	advRoles, blockRoles := map[string]bool{}, map[string]bool{}
	for _, b := range bs {
		if b.advisory {
			advRoles[b.role] = true
		}
		if b.blocksCore {
			blockRoles[b.role] = true
		}
	}
	since := func(m map[string]time.Time, on map[string]bool) {
		for r := range on {
			if _, ok := m[r]; !ok {
				m[r] = now
			}
		}
		for r := range m {
			if !on[r] {
				delete(m, r)
			}
		}
	}
	since(w.advisory, advRoles)
	since(w.blocking, blockRoles)
	for _, b := range bs {
		reason := ""
		switch {
		case strings.HasPrefix(b.state, "idle in transaction") && b.stateSecs > secs(w.cfg.IdleInTx):
			reason = WatchdogIdleInTx
		case b.state == "active" && b.qSecs > secs(w.cfg.Statement):
			reason = WatchdogStatement
		case b.xactSecs > secs(w.cfg.MaxXact):
			reason = WatchdogXactAge
		case b.advisory && now.Sub(w.advisory[b.role]) > w.cfg.AdvisoryHold:
			reason = WatchdogAdvisory
		case b.blocksCore && now.Sub(w.blocking[b.role]) > w.cfg.Blocking:
			reason = WatchdogBlocking
		}
		if reason != "" {
			kills = append(kills, kill{b, reason})
		}
	}
	w.mu.Unlock()
	n := 0
	for _, k := range kills {
		var ok bool
		if err := w.m.db.QueryRow(ctx, `SELECT core.plugin_terminate($1)`, k.b.pid).Scan(&ok); err != nil {
			w.m.log.Error("plugin watchdog: terminate failed", "plugin", strings.TrimPrefix(k.b.role, "webkit_plugin_"), "err", err)
			continue
		}
		if !ok {
			continue
		}
		n++
		id := strings.TrimPrefix(k.b.role, "webkit_plugin_")
		w.m.log.Error("plugin watchdog terminated a DB backend", "plugin", id, "reason", k.reason,
			"detail", fmt.Sprintf("pid=%d state=%q state_secs=%.0f query_secs=%.0f", k.b.pid, k.b.state, k.b.stateSecs, k.b.qSecs))
		metrics.PluginWatchdogTerminations.WithLabelValues(id, k.reason).Inc()
		if w.cfg.OnTermination != nil {
			w.cfg.OnTermination(id, k.reason)
		}
		if p := w.m.plugins[id]; p != nil {
			p.rt.fail("watchdog_" + k.reason)
		}
	}
	return n, nil
}
