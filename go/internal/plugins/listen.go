package plugins

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/pglisten"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Channel is the NOTIFY channel of core.plugins changes (trigger plugins_notify).
const Channel = "webkit_plugins"

// AuditChannel wakes the drain loop (P7). core_api.audit_append sent it for every queued entry until migration
// 202612290931 (a NOTIFY serializes commits on a cluster-wide lock); the host still listens, for databases where an
// older function body runs. A notification carries no data; a plugin can only make the core look at the queue sooner.
const AuditChannel = "webkit_audit_pending"

// SetAuditDrain wires the core audit service's DrainPlugin (P7): called after every committed Deps.Tx transaction of
// a plugin that queued an entry (read-your-writes for the audit trail, see DrainingTx), on each AuditChannel
// notification and every second by Run.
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
	if len(m.plugins) == 0 {
		<-ctx.Done()
		return nil
	}
	if m.db == nil { // harness without a database: only the breaker's cooldown needs a loop
		m.breakerLoop(ctx)
		return nil
	}
	var wg sync.WaitGroup
	wg.Add(4)
	go func() { defer wg.Done(); m.breakerLoop(ctx) }()
	go func() { defer wg.Done(); m.backlogLoop(ctx) }()
	go func() { defer wg.Done(); m.auditLoop(ctx) }()
	go func() { defer wg.Done(); _ = m.NewWatchdog(m.watchdog).Run(ctx) }()
	defer wg.Wait()
	backoff := time.Second
	for ctx.Err() == nil {
		hadConn, err := m.listenOnce(ctx)
		m.listening.Store(false)
		if ctx.Err() != nil {
			return nil
		}
		if hadConn {
			backoff = time.Second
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

func (m *Manager) listenOnce(ctx context.Context) (bool, error) {
	cfg, err := db.ListenConnConfig(m.db, m.listenURL) // Q2: db.listen_url bypasses a transaction pooler
	if err != nil {
		return false, err
	}
	cfg.RuntimeParams["application_name"] = "webkit-plugins-listener"
	cctx, ccancel := context.WithTimeout(ctx, 10*time.Second)
	conn, err := pgx.ConnectConfig(cctx, cfg)
	ccancel()
	if err != nil {
		return false, err
	}
	defer func() {
		closeCtx, c := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		_ = conn.Close(closeCtx)
		c()
	}()
	for _, ch := range []string{Channel, AuditChannel} {
		if _, err := conn.Exec(ctx, "LISTEN "+ch); err != nil {
			return false, err
		}
	}
	if err := m.Refresh(ctx); err != nil { // changes missed while disconnected
		m.log.Warn("plugin state refresh failed", "err", err)
	}
	// Listening means caught up: a missing row reads as disabled (R-02 L2), so a reader must not act on the cache
	// before this first refresh. NOTIFYs sent meanwhile are queued on conn and handled below.
	m.listening.Store(true)
	ttl := m.cfg.CacheTTL
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	for {
		n, err := pglisten.Wait(ctx, conn, ttl, 5*time.Second)
		if ctx.Err() != nil {
			return true, nil
		}
		if err != nil {
			return true, err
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
