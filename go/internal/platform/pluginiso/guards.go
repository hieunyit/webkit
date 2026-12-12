package pluginiso

import (
	"fmt"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// GuardCeilings are the core ceilings of the per-plugin session timeouts (Q2), webkit.yaml:
// db.statement_timeout, plugins.max_lock_timeout, plugins.max_idle_in_transaction_timeout.
type GuardCeilings struct {
	StatementTimeout     time.Duration // default 10s (db.statement_timeout)
	LockTimeout          time.Duration // default 10s
	IdleInTxTimeout      time.Duration // default 60s
	RequestTimeout       time.Duration // server.request_timeout: no statement outlives the request (0 = none)
	DefaultLockTimeout   time.Duration // manifest silent: default 5s
	DefaultIdleInTxLimit time.Duration // manifest silent: default 30s
}

// DBGuards are the timeouts set on a plugin login role (ALTER ROLE ... SET) at migrate time and sent by its pool, so
// one plugin cannot hold locks, a snapshot or an idle transaction long enough to hurt the core or other plugins.
type DBGuards struct {
	StatementTimeout time.Duration
	LockTimeout      time.Duration
	IdleInTxTimeout  time.Duration
}

// Guards returns the effective guards of a plugin: the manifest limits (limits.statement_timeout, lock_timeout,
// idle_in_transaction_timeout; limits.timeout also bounds the statement timeout) clamped to the core ceilings.
func Guards(l module.PluginLimits, c GuardCeilings) DBGuards {
	if c.StatementTimeout <= 0 {
		c.StatementTimeout = 10 * time.Second
	}
	if c.LockTimeout <= 0 {
		c.LockTimeout = 10 * time.Second
	}
	if c.IdleInTxTimeout <= 0 {
		c.IdleInTxTimeout = time.Minute
	}
	if c.DefaultLockTimeout <= 0 {
		c.DefaultLockTimeout = 5 * time.Second
	}
	if c.DefaultIdleInTxLimit <= 0 {
		c.DefaultIdleInTxLimit = 30 * time.Second
	}
	pick := func(v, def, ceil time.Duration) time.Duration {
		if v <= 0 {
			v = def
		}
		return min(v, ceil)
	}
	stCeil := c.StatementTimeout
	if l.Timeout > 0 {
		stCeil = min(stCeil, l.Timeout)
	}
	if c.RequestTimeout > 0 {
		stCeil = min(stCeil, c.RequestTimeout)
	}
	g := DBGuards{
		StatementTimeout: pick(l.StatementTimeout, stCeil, stCeil),
		LockTimeout:      pick(l.LockTimeout, c.DefaultLockTimeout, c.LockTimeout),
		IdleInTxTimeout:  pick(l.IdleInTransactionTimeout, c.DefaultIdleInTxLimit, c.IdleInTxTimeout),
	}
	g.LockTimeout = min(g.LockTimeout, g.StatementTimeout) // a lock wait is part of the statement
	return g
}

// roleSettings are the ALTER ROLE ... SET statements of g (milliseconds, at least 1).
func (g DBGuards) roleSettings(role string) []string {
	ms := func(d time.Duration) int64 { return max(d.Milliseconds(), 1) }
	var out []string
	for _, kv := range []struct {
		name string
		v    time.Duration
	}{{"statement_timeout", g.StatementTimeout}, {"lock_timeout", g.LockTimeout}, {"idle_in_transaction_session_timeout", g.IdleInTxTimeout}} {
		if kv.v > 0 {
			out = append(out, fmt.Sprintf("ALTER ROLE %s SET %s = %d", ident(role), kv.name, ms(kv.v)))
		}
	}
	return out
}
