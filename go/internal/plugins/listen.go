package plugins

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Channel is the NOTIFY channel of core.plugins changes (trigger plugins_notify).
const Channel = "webkit_plugins"

// AuditChannel is NOTIFYed by core_api.audit_append when a plugin queues an audit entry (P7): the drain loop chains
// it right after the plugin's commit instead of waiting for its next tick. A notification carries no data; a plugin
// can only make the core look at the queue sooner.
const AuditChannel = "webkit_audit_pending"

// SetAuditDrain wires the core audit service's DrainPlugin (P7): called after every committed Deps.Tx transaction of
// a plugin (read-your-writes for the audit trail), on each AuditChannel notification and every second by Run.
func (m *Manager) SetAuditDrain(drain func(context.Context) (int, error)) {
	m.auditMu.Lock()
	m.auditDrain = drain
	m.auditMu.Unlock()
}

// drainAudit chains queued plugin audit entries now (no-op without SetAuditDrain). Errors are logged: the entries
// stay queued and the loop retries.
func (m *Manager) drainAudit(ctx context.Context) {
	m.auditMu.RLock()
	d := m.auditDrain
	m.auditMu.RUnlock()
	if d == nil {
		return
	}
	// Bounded: a drain that waits (the head is locked by a long core transaction) never stalls the plugin request;
	// the entries stay queued and the loop chains them.
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if _, err := d(dctx); err != nil {
		m.log.Warn("plugin audit entries not chained yet", "err", err)
	}
}

// SetWatchdog configures the DB watchdog started by Run (P7).
func (m *Manager) SetWatchdog(cfg WatchdogConfig) { m.watchdog = cfg }

func (m *Manager) auditLoop(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		m.drainAudit(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.auditWake:
		}
	}
}

func (m *Manager) wakeAudit() {
	select {
	case m.auditWake <- struct{}{}:
	default:
	}
}

// Listening reports whether the LISTEN connection is up (tests, diagnostics).
func (m *Manager) Listening() bool { return m.listening.Load() }

// Run keeps the gate cache fresh: a dedicated LISTEN webkit_plugins connection refreshes it on every change
// (all pods within ~1 s); the cache TTL (30 s) covers lost notifications. It also refreshes the backlog gauge.
// It returns when ctx is done.
func (m *Manager) Run(ctx context.Context) error {
	if m.db == nil || len(m.plugins) == 0 {
		<-ctx.Done()
		return nil
	}
	go m.backlogLoop(ctx)
	go m.auditLoop(ctx)
	go func() { _ = m.NewWatchdog(m.watchdog).Run(ctx) }()
	backoff := time.Second
	for ctx.Err() == nil {
		err := m.listenOnce(ctx)
		m.listening.Store(false)
		if ctx.Err() != nil {
			return nil
		}
		m.log.Warn("plugin LISTEN connection lost; retrying", "err", err, "backoff", backoff.String())
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 30*time.Second)
	}
	return nil
}

func (m *Manager) listenOnce(ctx context.Context) error {
	cfg, err := db.ListenConnConfig(m.db, m.listenURL) // Q2: db.listen_url bypasses a transaction pooler
	if err != nil {
		return err
	}
	cfg.RuntimeParams["application_name"] = "webkit-plugins-listener"
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	for _, ch := range []string{Channel, AuditChannel} {
		if _, err := conn.Exec(ctx, "LISTEN "+ch); err != nil {
			return err
		}
	}
	m.listening.Store(true)
	if err := m.Refresh(ctx); err != nil { // changes missed while disconnected
		m.log.Warn("plugin state refresh failed", "err", err)
	}
	for {
		wctx, cancel := context.WithTimeout(ctx, m.cfg.CacheTTL)
		n, err := conn.WaitForNotification(wctx)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if err != nil && wctx.Err() == nil {
			return err
		}
		if n != nil && n.Channel == AuditChannel {
			m.wakeAudit()
			continue
		}
		// a notification, or the TTL elapsed: reload (cheap, a handful of rows)
		if err := m.Refresh(ctx); err != nil {
			m.log.Warn("plugin state refresh failed", "err", err)
		}
	}
}

// backlogLoop updates webkit_plugin_backlog every 30 s: deliveries pending for the subscriptions of gated plugins
// plus their queued jobs (they are processed after the plugin is enabled again).
func (m *Manager) backlogLoop(ctx context.Context) {
	t := time.NewTicker(m.cfg.CacheTTL)
	defer t.Stop()
	for {
		m.UpdateBacklog(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// UpdateBacklog computes webkit_plugin_backlog once.
func (m *Manager) UpdateBacklog(ctx context.Context) {
	if m.db == nil {
		return
	}
	for _, id := range m.order {
		p := m.plugins[id]
		if m.State(id) == plugingate.Enabled {
			metrics.PluginBacklog.WithLabelValues(id).Set(0)
			continue
		}
		var subs, jobs []string
		for _, s := range p.Module.Events() {
			subs = append(subs, s.Name)
		}
		for _, j := range p.Module.Jobs() {
			jobs = append(jobs, j.Name)
		}
		var n int64
		err := m.db.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM core.event_deliveries WHERE status = 'pending' AND subscription = ANY($1::text[])) +
			(SELECT count(*) FROM core.jobs WHERE status = 'queued' AND name = ANY($2::text[]))`, subs, jobs).Scan(&n)
		if err != nil {
			if ctx.Err() == nil {
				m.log.Warn("plugin backlog query failed", "plugin", id, "err", err)
			}
			continue
		}
		metrics.PluginBacklog.WithLabelValues(id).Set(float64(n))
	}
}
