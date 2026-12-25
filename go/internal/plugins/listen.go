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
func (m *Manager) drainAudit(ctx context.Context) (chained int) {
	return m.drainAuditWithin(ctx, drainTimeout)
}

// drainTimeout bounds one drain started by drainAudit (a request's read-your-writes drain, a drain loop pass).
const drainTimeout = 3 * time.Second

// drainAuditWithin is drainAudit with the drain bounded by limit instead of drainTimeout.
func (m *Manager) drainAuditWithin(ctx context.Context, limit time.Duration) (chained int) {
	m.auditMu.RLock()
	d := m.auditDrain
	m.auditMu.RUnlock()
	if d == nil {
		return 0
	}
	// Bounded: a drain that waits (the head is locked by a long core transaction) never stalls the plugin request;
	// the entries stay queued and the loop chains them.
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	n, err := d(dctx)
	if n > 0 {
		for {
			b := m.auditBehind.Load()
			if m.auditBehind.CompareAndSwap(b, max(0, b-int64(n))) {
				break
			}
		}
	}
	if err != nil {
		m.log.Warn("plugin audit entries not chained yet", "err", err)
	}
	return n
}

// drainFlight is the drain in flight on this pod (drainShared): the drain loop's pass or a drainBehind.
type drainFlight struct {
	done    chan struct{}
	chained int // set before done is closed
}

// drainShared runs one drain, or waits for the one in flight on this pod and returns what that one chained. The
// drain loop and the machine requests that found it behind (drainBehind) share it: concurrent drains on one pod would
// only skip each other's rows (DrainPlugin claims them with SKIP LOCKED) or queue on the chain head lock. Waiting on a
// channel, not on a database lock, cannot deadlock with the drain loop. A drain it starts is bounded by limit.
func (m *Manager) drainShared(ctx context.Context, limit time.Duration) int {
	m.auditMu.Lock()
	if f := m.auditFlight; f != nil {
		m.auditMu.Unlock()
		select {
		case <-f.done:
			return f.chained
		case <-ctx.Done():
			return 0
		}
	}
	f := &drainFlight{done: make(chan struct{})}
	m.auditFlight = f
	m.auditMu.Unlock()
	defer func() {
		m.auditMu.Lock()
		m.auditFlight = nil
		m.auditMu.Unlock()
		close(f.done)
	}()
	f.chained = m.drainAuditWithin(ctx, limit)
	return f.chained
}

// drainBehindWait bounds how long one machine request waits in drainBehind, and drainBehindRetry the pause between
// two tries when a drain chained nothing.
const (
	drainBehindWait  = time.Second
	drainBehindRetry = 50 * time.Millisecond
)

// drainBehind holds back a machine request that found the drain loop behind (P4-02): it waits for the drain in flight
// on this pod (usually the loop's pass) or runs one (drainShared). A drain that chained nothing while the estimate is
// still above machineDrainLag found the oldest rows claimed by a drain on another pod (SKIP LOCKED returns at once):
// the request pauses and tries again rather than go on as if the queue had moved. The wait is bounded by
// drainBehindWait (about one drain loop tick), including a drain the request starts itself, so a stale estimate costs
// a request at most that much; the loop measures the queue and corrects the estimate.
func (m *Manager) drainBehind(ctx context.Context) {
	wctx, cancel := context.WithTimeout(ctx, drainBehindWait)
	defer cancel()
	deadline, _ := wctx.Deadline()
	for {
		// A drain this request starts gets what is left of the budget, not drainTimeout: the bound holds either way.
		left := time.Until(deadline)
		if left < drainBehindRetry {
			return
		}
		if m.drainShared(wctx, min(left, drainTimeout)) != 0 || m.auditBehind.Load() <= machineDrainLag {
			return
		}
		select {
		case <-wctx.Done():
			return
		case <-time.After(drainBehindRetry):
		}
	}
}

// machineDrainLag bounds the entries machine requests leave to the drain loop (DrainingTx, an estimate per pod) before
// they wait for a drain on the request path again (drainBehind).
const machineDrainLag = 200

// SetAuditPending wires the count of queued plugin audit entries (audit.Service.PluginPending): the drain loop sets
// its estimate of how far behind it is (machineDrainLag) from it after a pass that did not bring the estimate to 0,
// and at least every auditMeasureEvery, and publishes it as webkit_audit_plugin_pending.
func (m *Manager) SetAuditPending(pending func(context.Context) (int, error)) {
	m.auditMu.Lock()
	m.auditPending = pending
	m.auditMu.Unlock()
}

// measureAuditBehind sets the drain loop's backlog estimate from the queue and publishes the count as
// webkit_audit_plugin_pending (no-op without SetAuditPending).
func (m *Manager) measureAuditBehind(ctx context.Context) {
	m.auditMu.RLock()
	p := m.auditPending
	m.auditMu.RUnlock()
	if p == nil {
		return
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	if n, err := p(pctx); err == nil {
		m.auditBehind.Store(int64(n))
		metrics.AuditPluginPending.Set(float64(n))
	}
}

// auditMeasureEvery bounds the time between two measures of the queue by the drain loop when its estimate is 0: the
// gauge stays fresh for the WebkitAuditPluginPending alert, and an estimate that drifted (entries queued outside a
// tracked machine transaction, other pods) is corrected. One count(*) per pod per interval.
const auditMeasureEvery = 15 * time.Second

// SetWatchdog configures the DB watchdog started by Run (P7).
func (m *Manager) SetWatchdog(cfg WatchdogConfig) { m.watchdog = cfg }

// RunAuditLoop chains queued plugin audit entries every second and whenever woken (wakeAudit: an AuditChannel
// notification, a machine request's commit), until ctx is done. Run starts it; harnesses without Run may start it.
func (m *Manager) RunAuditLoop(ctx context.Context) {
	m.auditLoopOn.Store(true)
	defer m.auditLoopOn.Store(false)
	t := time.NewTicker(time.Second)
	defer t.Stop()
	var measured time.Time
	for {
		n := m.drainShared(ctx, drainTimeout)
		// What this pass chained did not cover the estimate, or the last measure is old: measure the queue.
		if m.auditBehind.Load() > 0 || time.Since(measured) >= auditMeasureEvery {
			m.measureAuditBehind(ctx)
			measured = time.Now()
		}
		if n > 0 && m.auditBehind.Load() > 0 && ctx.Err() == nil {
			continue // behind (a drain chains at most a batch share per plugin): go on at once
		}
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
	go func() { defer wg.Done(); m.RunAuditLoop(ctx) }()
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
