// Package plugins is the plugin runtime of the core (PLATFORM-EXT-PLAN §1.3, §1.9; docs/plans/plugin-contract.md):
// the startup registry synced with core.plugins, the capability check, the gate consulted by the router and the core
// components, fault isolation (recover, semaphore, rate limit, worker cap, circuit breaker), LISTEN/NOTIFY cache
// invalidation across pods and the /plugins admin API.
package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
)

// DB values of core.plugins.state (the API state adds enabled/disabled from the enabled column).
const (
	dbActive = "active"
)

// State reasons (API state_reason).
const (
	ReasonInitFailed          = "init_failed"
	ReasonDepsFailed          = "deps_failed"
	ReasonCapabilityViolation = "capability_violation"
	ReasonIncompatible        = "incompatible"
	ReasonDependencyMissing   = "dependency_missing"
	ReasonBreakerTripped      = "breaker_tripped"   // tripped, returns to service by itself at tripped_until
	ReasonBreakerExhausted    = "breaker_exhausted" // tripped, no automatic recovery: an operator must :enable it
)

// AllStates lists the API states (metrics, OpenAPI enum).
var AllStates = []string{plugingate.Enabled, plugingate.Disabled, plugingate.Failed, plugingate.Tripped,
	plugingate.Missing, plugingate.PendingApproval}

// Violation is one registration or call outside the declared capabilities.
type Violation struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Row is one core.plugins row.
type Row struct {
	ID               string
	Enabled          bool
	State            string
	StateReason      string
	Violations       []Violation
	VersionInstalled string
	ApprovedHash     string
	Approved         json.RawMessage
	TrippedAt        *time.Time
	TrippedUntil     *time.Time // cooldown deadline of a tripped row; nil = no automatic recovery
	TripStreak       int        // consecutive trips (backoff exponent); 0 after a manual :enable
	RecoveredAt      *time.Time // last automatic recovery
	UpdatedBy        *uuid.UUID
	UpdatedAt        time.Time
	Version          int64
}

// Plugin is one compiled plugin.
type Plugin struct {
	ID       string
	Manifest *module.PluginManifest
	Module   module.Module
	Limits   Limits
	Hash     string

	mu         sync.Mutex
	failReason string // local startup failure (this build/pod); takes precedence over the DB state
	violations []Violation
	failDetail string
	rt         *runtime
}

// Failed returns the local startup failure ("" when healthy).
func (p *Plugin) Failed() (reason string, violations []Violation) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failReason, slices.Clone(p.violations)
}

// Config are the core ceilings and breaker settings (webkit.yaml plugins.*).
type Config struct {
	MaxConcurrency   int           // ceiling of limits.concurrency (default 256)
	RequestTimeout   time.Duration // ceiling of limits.timeout (server.request_timeout)
	MaxDBPool        int           // ceiling of limits.db_pool (default 8, Q2)
	MaxJobWorkers    int           // ceiling of limits.job_workers (jobs.concurrency)
	MaxRateLimit     float64       // ceiling of limits.rate_limit (default 5000, R1; was 1000)
	BreakerThreshold int           // panics/5xx within BreakerWindow that trip the plugin (default 20)
	BreakerWindow    time.Duration // default 60s
	// Automatic recovery (docs/DECISIONS.md "2026-12-23: cầu dao plugin tự phục hồi"): a trip lasts BreakerCooldown, a
	// re-trip within BreakerResetAfter of the last recovery doubles it up to BreakerMaxCooldown, and the plugin stays
	// tripped for an operator after BreakerMaxRecoveries consecutive trips. BreakerManual restores the old behaviour.
	BreakerCooldown      time.Duration // default 5m, bounded [30s, 1h]
	BreakerMaxCooldown   time.Duration // default 1h, bounded [BreakerCooldown, 24h]
	BreakerResetAfter    time.Duration // healthy period that resets the backoff (default 30m, min 1m)
	BreakerMaxRecoveries int           // consecutive automatic recoveries before an operator is required (default 5)
	BreakerManual        bool          // true: never recover automatically (plugins.breaker.auto_recover: false)
	BreakerRecoverEvery  time.Duration // how often a pod checks for expired cooldowns (default 5s; tests shorten it)
	CacheTTL             time.Duration // gate cache TTL when NOTIFY is lost (default 30s)
	CoreVersion          string        // webkit version checked against webkit_compat
	// DevAutoApprove (R-04, plugins.approval.dev_auto_approve, never in production): the first install of an isolated
	// plugin is approved by the deploy, as before R-04, for local development and test harnesses. Trusted plugins
	// still need the committed snapshot.
	DevAutoApprove bool
	// LenientEnvNamespace (plugins.strict_env_namespace=false) only logs a declared secret inside the env namespace of
	// another plugin (inv declaring WEBKIT_PLUGIN_INV_X_* while inv_x is registered) instead of refusing the start;
	// Deps.Secrets refuses to read it either way (COR-06).
	LenientEnvNamespace bool
}

func (c *Config) defaults() {
	if c.MaxConcurrency <= 0 {
		c.MaxConcurrency = 256
	}
	if c.RequestTimeout <= 0 {
		c.RequestTimeout = 30 * time.Second
	}
	if c.MaxDBPool <= 0 {
		c.MaxDBPool = 8
	}
	if c.MaxJobWorkers <= 0 {
		c.MaxJobWorkers = 4
	}
	if c.MaxRateLimit <= 0 {
		c.MaxRateLimit = 5000
	}
	if c.BreakerThreshold <= 0 {
		c.BreakerThreshold = 20
	}
	if c.BreakerWindow <= 0 {
		c.BreakerWindow = time.Minute
	}
	if c.CacheTTL <= 0 {
		c.CacheTTL = 30 * time.Second
	}
	if c.BreakerCooldown <= 0 {
		c.BreakerCooldown = 5 * time.Minute
	}
	c.BreakerCooldown = min(max(c.BreakerCooldown, MinBreakerCooldown), time.Hour)
	if c.BreakerMaxCooldown <= 0 {
		c.BreakerMaxCooldown = time.Hour
	}
	c.BreakerMaxCooldown = min(max(c.BreakerMaxCooldown, c.BreakerCooldown), 24*time.Hour)
	if c.BreakerResetAfter <= 0 {
		c.BreakerResetAfter = 30 * time.Minute
	}
	c.BreakerResetAfter = max(c.BreakerResetAfter, time.Minute)
	if c.BreakerMaxRecoveries <= 0 {
		c.BreakerMaxRecoveries = 5
	}
	if c.BreakerRecoverEvery <= 0 {
		c.BreakerRecoverEvery = 5 * time.Second
	}
}

// MinBreakerCooldown is the shortest cooldown: shorter than this a failing plugin would flap faster than the gate
// cache (30 s TTL when NOTIFY is lost) and the failure window (default 1 min) can observe.
const MinBreakerCooldown = 30 * time.Second

// DefaultDBPool is the plugin pool size of the light tier (Q2: 2). A manifest without a tier is standard (R1).
const DefaultDBPool = 2

// TierDefaults are the default limits of a tier (plugin-contract §R.7); 0 = the core ceiling (heavy). A manifest's
// limits.* override each value, always clamped by the core ceilings.
type TierDefaults struct {
	DBPool, Concurrency, JobWorkers int
	RateLimit                       float64
	Burst                           int
}

// Tiers are the defaults per tier: light (small, mostly idle plugins), standard (the default; was 50 req/s for every
// plugin, which throttled inventory at 200 req/s in the Q1 run) and heavy (up to the core ceilings).
var Tiers = map[string]TierDefaults{
	module.TierLight:    {DBPool: 2, Concurrency: 16, JobWorkers: 1, RateLimit: 200, Burst: 400},
	module.TierStandard: {DBPool: 4, Concurrency: 64, JobWorkers: 2, RateLimit: 500, Burst: 1000},
	module.TierHeavy:    {DBPool: 0, Concurrency: 0, JobWorkers: 0, RateLimit: 2000, Burst: 4000},
}

// TierDBPool is the default pool size of tier (DefaultDBPool → max for heavy), before the ceiling maxDBPool.
func TierDBPool(tier string, maxDBPool int) int {
	t, ok := Tiers[tier]
	if !ok {
		t = Tiers[module.TierStandard]
	}
	if t.DBPool == 0 {
		return maxDBPool
	}
	return min(t.DBPool, maxDBPool)
}

// Limits are the effective per-plugin limits after the core ceilings.
type Limits struct {
	Tier        string
	Concurrency int
	Timeout     time.Duration
	DBPool      int
	JobWorkers  int
	RateLimit   float64
	Burst       int
}

func (c Config) effective(l module.PluginLimits, tier string) Limits {
	t, ok := Tiers[tier]
	if !ok {
		tier, t = module.TierStandard, Tiers[module.TierStandard]
	}
	pick := func(v, def, ceil int) int {
		if v <= 0 {
			v = def
		}
		if v <= 0 { // heavy: the ceiling
			v = ceil
		}
		return min(v, ceil)
	}
	out := Limits{
		Tier:        tier,
		Concurrency: pick(l.Concurrency, t.Concurrency, c.MaxConcurrency),
		DBPool:      pick(l.DBPool, t.DBPool, c.MaxDBPool),
		JobWorkers:  pick(l.JobWorkers, t.JobWorkers, c.MaxJobWorkers),
		Timeout:     c.RequestTimeout,
		RateLimit:   l.RateLimit,
	}
	if l.Timeout > 0 && l.Timeout < c.RequestTimeout {
		out.Timeout = l.Timeout
	}
	if out.RateLimit <= 0 {
		out.RateLimit = t.RateLimit
	}
	out.RateLimit = min(out.RateLimit, c.MaxRateLimit)
	out.Burst = l.Burst
	if out.Burst <= 0 {
		out.Burst = t.Burst
		if l.RateLimit > 0 || out.RateLimit < t.RateLimit {
			out.Burst = int(2 * out.RateLimit)
		}
	}
	maxBurst := max(int(2*c.MaxRateLimit), 1)
	out.Burst = min(max(out.Burst, 1), maxBurst)
	return out
}

// TripInfo describes a breaker transition for the audit hooks.
type TripInfo struct {
	Cause        string        // panic, http_5xx, watchdog_*; empty on recovery
	Streak       int           // consecutive trips including this one
	Cooldown     time.Duration // 0 when no automatic recovery follows
	AutoRecovers bool
}

// Hooks are the callbacks the app wires (audit of plugin.tripped and plugin.recovered).
type Hooks struct {
	// OnTrip writes the plugin.tripped audit row (system actor) once a breaker opens.
	OnTrip func(ctx context.Context, tx pgx.Tx, id string, info TripInfo) error
	// OnRecover writes the plugin.recovered audit row (system actor) when the cooldown ended and the plugin was
	// returned to service by the breaker (not by an operator: that is plugin.enabled).
	OnRecover func(ctx context.Context, tx pgx.Tx, id string, info TripInfo) error
	// OnGitApprove writes plugin.capabilities_approved for an approval by the deploy (R1, approval_mode git).
	OnGitApprove func(ctx context.Context, tx pgx.Tx, id, prevHash, newHash, fileSHA256, commit string) error
}

// Manager owns the compiled plugins and their cluster-wide state. It implements plugingate.Gate and
// plugingate.Jobs. All methods are safe for concurrent use.
type Manager struct {
	cfg Config
	log *slog.Logger
	db  *pgxpool.Pool
	// listenURL is db.listen_url (Q2): the DSN of the LISTEN webkit_plugins connection ("" = the pool's).
	listenURL   string
	hooks       Hooks
	ws          Workspaces    // plan v2 A5: per-plugin scratch directories (nil = no Deps.Workspace)
	git         *GitApprovals // R1: committed plugins.capabilities.json (nil = none)
	now         func() time.Time
	clockSet    bool                                              // SetClock was called (tests): the breaker uses m.now instead of the database clock
	grantsDirty atomic.Bool                                       // a breaker state change committed but its grants were not re-applied (retried by breakerLoop)
	trip        func(ctx context.Context, id, cause string) error // nil = Trip; tests inject failures

	plugins map[string]*Plugin
	order   []string

	mu         sync.RWMutex
	rows       map[string]Row
	fetched    time.Time
	refreshing atomic.Bool
	listening  atomic.Bool
	// A4: the validated plugins.integrations profiles and the approvals of core.plugin_integrations (refreshed with
	// rows; the same NOTIFY channel).
	integrations    map[string]IntegrationPolicy
	integrationRows map[string]IntegrationRow

	// P7: plugin audit entries are chained by the core (audit.Service.DrainPlugin), see SetAuditDrain.
	auditMu    sync.RWMutex
	auditDrain func(context.Context) (int, error)
	auditWake  chan struct{}
	// auditLoopOn: the drain loop runs (RunAuditLoop), so a machine request may wake it instead of draining itself.
	auditLoopOn atomic.Bool
	// auditBehind estimates the entries left to the drain loop: measured after a loop pass that left it positive (auditPending), plus the
	// entries each machine commit queued, minus the entries each drain chained.
	auditPending func(context.Context) (int, error)
	auditBehind  atomic.Int64
	auditFlight  *drainFlight // the drain in flight on this pod, of the drain loop or drainBehind (guarded by auditMu)
	watchdog     WatchdogConfig
}

// New returns an empty manager.
func New(cfg Config, log *slog.Logger) *Manager {
	cfg.defaults()
	if log == nil {
		log = slog.Default()
	}
	return &Manager{cfg: cfg, log: log, plugins: map[string]*Plugin{}, rows: map[string]Row{}, now: time.Now,
		auditWake: make(chan struct{}, 1)}
}

// Configure replaces the ceilings (before Register).
func (m *Manager) Configure(cfg Config) { cfg.defaults(); m.cfg = cfg }

// Config returns the effective configuration.
func (m *Manager) Config() Config { return m.cfg }

// SetDB attaches the pool used for core.plugins (nil = memory only, tests without a database).
func (m *Manager) SetDB(p *pgxpool.Pool) { m.db = p }

// SetListenURL sets the DSN of the LISTEN connection (db.listen_url, Q2); "" uses the pool's config.
func (m *Manager) SetListenURL(u string) { m.listenURL = u }

// SetHooks sets the app callbacks.
func (m *Manager) SetHooks(h Hooks) { m.hooks = h }

// SetLogger sets the logger.
func (m *Manager) SetLogger(l *slog.Logger) {
	if l != nil {
		m.log = l
	}
}

// SetClock overrides time (tests).
func (m *Manager) SetClock(f func() time.Time) { m.now, m.clockSet = f, true }

// Register parses and validates a plugin's manifest. A broken manifest or id != Name() is a startup error.
func (m *Manager) Register(mod module.Plugin) (*Plugin, error) {
	man, err := module.ParseManifest(mod.Manifest())
	if err != nil {
		return nil, fmt.Errorf("plugin %s: %w", mod.Name(), err)
	}
	if man.ID != mod.Name() {
		return nil, fmt.Errorf("plugin %s: manifest id %q differs from Module.Name()", mod.Name(), man.ID)
	}
	if _, dup := m.plugins[man.ID]; dup {
		return nil, fmt.Errorf("plugin %s registered twice", man.ID)
	}
	if err := m.checkEnvNamespace(man); err != nil {
		return nil, err
	}
	p := &Plugin{ID: man.ID, Manifest: man, Module: mod, Limits: m.cfg.effective(man.Limits, man.EffectiveTier()), Hash: man.ApprovalHash()}
	p.rt = newRuntime(m, p)
	m.plugins[p.ID] = p
	m.order = append(m.order, p.ID)
	return p, nil
}

// IDs returns the ids of the registered plugins in registration order.
func (m *Manager) IDs() []string { return slices.Clone(m.order) }

// checkEnvNamespace compares man with every registered plugin (COR-06, N-11). Plugin ids may contain "_", so the
// WEBKIT_PLUGIN_INV_ prefix of plugin inv also covers WEBKIT_PLUGIN_INV_X_*, the variables of plugin inv_x. A secret
// of the shorter id inside the longer id's prefix is refused (logged with plugins.strict_env_namespace=false).
func (m *Manager) checkEnvNamespace(man *module.PluginManifest) error {
	for _, id := range m.order {
		short, long := m.plugins[id].Manifest, man
		if len(man.ID) < len(id) {
			short, long = man, m.plugins[id].Manifest
		}
		if !strings.HasPrefix(long.ID, short.ID+"_") {
			continue
		}
		m.log.Warn("plugin ids are prefix-ambiguous for env secrets", "plugin", short.ID, "name", long.ID)
		longPrefix := "WEBKIT_PLUGIN_" + strings.ToUpper(long.ID) + "_"
		for _, s := range short.Capabilities.Secrets {
			if !strings.HasPrefix(s, longPrefix) {
				continue
			}
			err := fmt.Errorf("plugin %s: capabilities.secrets: %s is in the env namespace of plugin %s (%s*); rename the secret, or set plugins.strict_env_namespace=false to start while refusing to read it",
				short.ID, s, long.ID, longPrefix)
			if !m.cfg.LenientEnvNamespace {
				return err
			}
			m.log.Error("plugin secret in another plugin's env namespace, reads refused", "plugin", short.ID, "name", s, "detail", long.ID)
		}
	}
	return nil
}

// Plugins returns the compiled plugins in registration order.
func (m *Manager) Plugins() []*Plugin {
	out := make([]*Plugin, 0, len(m.order))
	for _, id := range m.order {
		out = append(out, m.plugins[id])
	}
	return out
}

// Get returns a compiled plugin.
func (m *Manager) Get(id string) *Plugin { return m.plugins[id] }

// Fail marks a plugin failed locally (startup). Critical plugins are the caller's concern.
func (m *Manager) Fail(id, reason, detail string, v ...Violation) {
	p := m.plugins[id]
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.failReason == "" {
		p.failReason, p.failDetail = reason, detail
	}
	p.violations = append(p.violations, v...)
	p.mu.Unlock()
	m.log.Error("plugin failed", "plugin", id, "reason", reason, "detail", detail, "violations", len(v))
	m.publishStateMetrics()
}

// ---- Gate ----

// IsPlugin implements plugingate.Gate.
func (m *Manager) IsPlugin(mod string) bool { _, ok := m.plugins[mod]; return ok }

// Active implements plugingate.Gate.
func (m *Manager) Active(mod string) bool {
	p, ok := m.plugins[mod]
	if !ok {
		return true
	}
	// P5: like WrapHTTP, a plugin whose `requires` (transitively) is not enabled is not active either: its menu,
	// slots, search hits and jobs disappear together with its routes.
	return m.State(mod) == plugingate.Enabled && m.requiresActive(p, 0)
}

// State implements plugingate.Gate.
func (m *Manager) State(mod string) string {
	p, ok := m.plugins[mod]
	if !ok {
		if r, ok := m.row(mod); ok && r.State == plugingate.Missing {
			return plugingate.Missing
		}
		return ""
	}
	if reason, _ := p.Failed(); reason != "" {
		return plugingate.Failed
	}
	r, ok := m.row(mod)
	return m.stateFromRow(p, r, ok)
}

// stateFromRow is State for a given row (ok = the row exists): the API write path evaluates rows it locked in its
// transaction instead of the cache.
func (m *Manager) stateFromRow(p *Plugin, r Row, ok bool) string {
	if reason, _ := p.Failed(); reason != "" {
		return plugingate.Failed
	}
	if !ok {
		// R-02 L2: the same rule as Capabilities. With a database every compiled plugin has a row once Prepare ran, so a
		// missing row is a removed approval: not active (HTTP gate, jobs, services, meta), never "enabled with nothing
		// approved". Without a database an unapproved plugin waits like its first install (Prepare).
		if m.db != nil {
			return plugingate.Disabled
		}
		if m.firstInstallUnapproved(p) {
			return plugingate.PendingApproval
		}
		if p.Manifest.DefaultEnabled {
			return plugingate.Enabled
		}
		return plugingate.Disabled
	}
	switch r.State {
	case plugingate.Tripped, plugingate.PendingApproval:
		return r.State
	}
	// DB "failed" written by another pod is informational: this pod's own startup check is authoritative.
	if r.Enabled {
		return plugingate.Enabled
	}
	return plugingate.Disabled
}

// EnabledIDs returns the ids of compiled plugins in state enabled (GET /meta enabled_plugins).
func (m *Manager) EnabledIDs() []string {
	out := []string{}
	for _, id := range m.order {
		if m.Active(id) { // enabled and every (transitive) requirement enabled
			out = append(out, id)
		}
	}
	return out
}

// row returns the cached row, refreshing the cache in the background when it is older than the TTL.
func (m *Manager) row(id string) (Row, bool) {
	m.mu.RLock()
	r, ok := m.rows[id]
	stale := m.db != nil && m.now().Sub(m.fetched) > m.cfg.CacheTTL
	m.mu.RUnlock()
	if stale && m.refreshing.CompareAndSwap(false, true) {
		go func() {
			defer m.refreshing.Store(false)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := m.Refresh(ctx); err != nil {
				m.log.Warn("plugin state refresh failed", "err", err)
			}
		}()
	}
	return r, ok
}

// Rows returns a snapshot of the cached rows (API).
func (m *Manager) Rows() map[string]Row {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]Row, len(m.rows))
	for k, v := range m.rows {
		out[k] = v
	}
	return out
}

// Refresh reloads core.plugins into the cache.
func (m *Manager) Refresh(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	rows, err := loadRows(ctx, m.db)
	if err != nil {
		return err
	}
	m.mu.RLock()
	hasIntegrations := len(m.integrations) > 0
	m.mu.RUnlock()
	var irows map[string]IntegrationRow
	if hasIntegrations { // A4: only read when profiles are configured (no query, no dependency otherwise)
		if irows, err = loadIntegrationRows(ctx, m.db); err != nil {
			return err
		}
	}
	m.mu.Lock()
	prev := m.rows
	for id, cur := range prev { // a snapshot read before a local write (Trip, setRow) must not roll that write back
		if r, ok := rows[id]; ok && cur.Version > r.Version {
			rows[id] = cur
		}
	}
	m.rows, m.integrationRows, m.fetched = rows, irows, m.now()
	m.publishStateMetricsLocked() // with the rows, so a reader that sees the new state also sees its metric
	// rows is now m.rows: setRow may write it as soon as the lock is released, so pick the breakers to reset here.
	var reset []*Plugin
	for id, r := range rows {
		if p := m.plugins[id]; p != nil && r.State != plugingate.Tripped &&
			(prev[id].State == plugingate.Tripped || !sameInstant(r.RecoveredAt, prev[id].RecoveredAt)) {
			reset = append(reset, p)
		}
	}
	m.mu.Unlock()
	for _, p := range reset {
		p.rt.resetBreaker()
	}
	m.purgeInactiveWorkspaces()
	return nil
}

// setRow updates one cached row (after a local write; the NOTIFY refresh follows).
func (m *Manager) setRow(r Row) {
	m.mu.Lock()
	m.rows[r.ID] = r
	m.publishStateMetricsLocked()
	m.mu.Unlock()
}

// publishStateMetrics publishes the state gauges of every plugin.
func (m *Manager) publishStateMetrics() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.publishStateMetricsLocked()
}

// publishStateMetricsLocked is publishStateMetrics with m.mu held for writing. Callers publish in the same critical
// section that changes m.rows: concurrent publishers cannot interleave their Set calls, and a reader of State never
// sees a state change whose gauges are not yet published.
func (m *Manager) publishStateMetricsLocked() {
	ids := slices.Clone(m.order)
	for id, r := range m.rows {
		if _, ok := m.plugins[id]; !ok && r.State == plugingate.Missing {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		var st string
		if p, ok := m.plugins[id]; ok {
			r, ok := m.rows[id]
			st = m.stateFromRow(p, r, ok)
		} else {
			st = plugingate.Missing
		}
		for _, s := range AllStates {
			v := 0.0
			if s == st {
				v = 1
			}
			metrics.PluginState.WithLabelValues(id, s).Set(v)
		}
		t := 0.0
		if st == plugingate.Tripped {
			t = 1
		}
		metrics.PluginTripped.WithLabelValues(id).Set(t)
		until := 0.0
		if r := m.rows[id]; st == plugingate.Tripped && r.TrippedUntil != nil {
			until = float64(r.TrippedUntil.Unix())
		}
		metrics.PluginTrippedUntil.WithLabelValues(id).Set(until)
	}
}

// ---- startup sync ----

// Prepare resolves and persists the approval state of every compiled plugin before any plugin code runs (plan v2 A2,
// docs/DECISIONS.md "v2 A2", "R-04"): it inserts the core.plugins row of a new plugin with the approval the deploy
// gives it (only a matching committed snapshot of approval_mode git, or plugins.approval.dev_auto_approve for an
// isolated plugin outside production; any other first install is pending_approval with nothing approved), applies a matching committed snapshot to an upgraded plugin,
// puts a plugin whose approval hash differs in pending_approval (its effective capabilities are the intersection of
// the manifest and the last approval), reconciles the plugin_read and core_api privileges of every plugin role with
// those rows and reloads the cache. Plugin.Init then runs on persisted, reconciled approvals: the database no longer
// reads a missing core.plugins row as "approved by the deploy" (migration 202612281000). It takes the same
// core.locks row as Sync, so replicas starting together prepare one after the other. Failures found by Init are
// recorded by Sync (the finalize step) afterwards.
func (m *Manager) Prepare(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	if err := m.reconcile(ctx, false); err != nil {
		return fmt.Errorf("plugins: prepare core.plugins: %w", err)
	}
	return m.Refresh(ctx)
}

// Sync reconciles the compiled plugins with core.plugins after every Init (contract §3; the finalize step of
// Prepare): the reconciliation of Prepare again, now with the failures Init added (failed, state_reason, violations),
// and it marks the rows of plugins absent from this build missing.
func (m *Manager) Sync(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	if err := m.reconcile(ctx, true); err != nil {
		return fmt.Errorf("plugins: sync core.plugins: %w", err)
	}
	return m.Refresh(ctx)
}

// reconcile is Prepare (finalize false) and Sync (finalize true) in one transaction.
func (m *Manager) reconcile(ctx context.Context, finalize bool) error {
	now := m.now().UTC()
	return pgx.BeginFunc(ctx, m.db, func(tx pgx.Tx) error {
		// One prepare or sync at a time across pods starting together.
		if _, err := tx.Exec(ctx, `INSERT INTO core.locks (name) VALUES ('plugins.sync') ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`); err != nil {
			return err
		}
		rows, err := loadRows(ctx, tx)
		if err != nil {
			return err
		}
		for _, id := range m.order {
			p := m.plugins[id]
			reason, viol := p.Failed()
			caps, _ := json.Marshal(p.Manifest.Capabilities.Canonical())
			vj, _ := json.Marshal(nonNil(viol))
			r, ok := rows[id]
			if !ok {
				state := dbActive
				if reason != "" {
					state = plugingate.Failed
				}
				hash, approvedCaps := p.Hash, caps
				if m.firstInstallUnapproved(p) {
					// R-04: a first install is approved only by a matching committed snapshot (approval_mode git,
					// CODEOWNERS); otherwise it waits, gated, with nothing approved, for a super admin (isolated, UI) or a
					// matching deploy (trusted: R-H1). plugins.approval.dev_auto_approve restores the deploy's approval of
					// an isolated plugin outside production.
					hash, approvedCaps = "", []byte(`{}`)
					if state == dbActive {
						state = plugingate.PendingApproval
					}
				}
				if _, err := tx.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, state_reason, violations,
					version_installed, approved_capabilities_hash, approved_capabilities, updated_at)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (id) DO NOTHING`,
					id, p.Manifest.DefaultEnabled, state, reason, vj, p.Manifest.Version, hash, approvedCaps, now); err != nil {
					return err
				}
				continue
			}
			if r.ApprovedHash != p.Hash && legacyApproved(p, r) {
				// P7: approved before the approval hash covered the other security fields (legacy "sha256:" hash of the
				// same capabilities): carry the approval over to the v2 hash once, instead of asking every installation
				// to re-approve unchanged plugins.
				if _, err := tx.Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash=$2 WHERE id=$1`, id, p.Hash); err != nil {
					return err
				}
				r.ApprovedHash = p.Hash
			} else if strings.HasPrefix(r.ApprovedHash, "sha256:") {
				// Not carried over: retire it, or the version recorded below would make it valid at the next start.
				if _, err := tx.Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash='retired:' || approved_capabilities_hash WHERE id=$1`, id); err != nil {
					return err
				}
				r.ApprovedHash = "retired:" + r.ApprovedHash
			}
			if r.ApprovedHash != p.Hash && m.GitApproved(id) { // R1: approval_mode git, file reviewed via CODEOWNERS
				if err := m.gitApprove(ctx, tx, p, r.ApprovedHash); err != nil {
					return err
				}
				r.ApprovedHash = p.Hash
				if r.State == plugingate.PendingApproval {
					r.State = dbActive
				}
			}
			state, why := dbActive, ""
			switch {
			case reason != "":
				state, why = plugingate.Failed, reason
			case r.ApprovedHash != p.Hash:
				// Before the breaker state: a plugin whose capabilities changed while it was tripped waits for approval,
				// and no pod (old or new) can recover it to active.
				state = plugingate.PendingApproval
			case r.State == plugingate.Tripped:
				state, why = plugingate.Tripped, r.StateReason
			}
			if !ok || r.State != state || r.StateReason != why || r.VersionInstalled != p.Manifest.Version ||
				!sameViolations(r.Violations, viol) {
				if state == plugingate.PendingApproval && r.State != plugingate.PendingApproval {
					m.log.Warn("plugin capabilities changed since the last approval; waiting for approval", "plugin", id)
				}
				if _, err := tx.Exec(ctx, `UPDATE core.plugins SET state=$2, state_reason=$3, violations=$4,
					version_installed=$5, updated_at=$6,
					tripped_at=CASE WHEN $2='tripped' THEN tripped_at END, tripped_until=CASE WHEN $2='tripped' THEN tripped_until END,
					version=version+1 WHERE id=$1`,
					id, state, why, vj, p.Manifest.Version, now); err != nil {
					return err
				}
			}
		}
		for id, r := range rows {
			if _, ok := m.plugins[id]; finalize && !ok && r.State != plugingate.Missing {
				if _, err := tx.Exec(ctx, `UPDATE core.plugins SET state='missing', state_reason='', updated_at=$2,
					version=version+1 WHERE id=$1`, id, now); err != nil {
					return err
				}
			}
		}
		return m.applyPluginRead(ctx, tx) // R1: plugin_read grants follow the states and approvals
	})
}

// approvedEqual: the approved capabilities stored in core.plugins are exactly the manifest's (canonical form).
func approvedEqual(raw json.RawMessage, man *module.PluginManifest) bool {
	var c module.Capabilities
	if len(raw) == 0 || json.Unmarshal(raw, &c) != nil {
		return false
	}
	return c.Hash() == man.Capabilities.Hash()
}

func nonNil(v []Violation) []Violation {
	if v == nil {
		return []Violation{}
	}
	return v
}

func sameViolations(a, b []Violation) bool {
	return len(a) == len(b) && (len(a) == 0 || slices.Equal(a, b))
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

const rowCols = `id, enabled, state, state_reason, violations, version_installed, approved_capabilities_hash,
	approved_capabilities, tripped_at, tripped_until, trip_streak, recovered_at, updated_by, updated_at, version`

func scanRow(s pgx.Row) (Row, error) {
	var r Row
	var viol []byte
	err := s.Scan(&r.ID, &r.Enabled, &r.State, &r.StateReason, &viol, &r.VersionInstalled, &r.ApprovedHash,
		&r.Approved, &r.TrippedAt, &r.TrippedUntil, &r.TripStreak, &r.RecoveredAt, &r.UpdatedBy, &r.UpdatedAt, &r.Version)
	if err == nil {
		r.Violations = besteffort.Decode[[]Violation](context.Background(), "plugin.violations", viol, "plugin", r.ID)
	}
	return r, err
}

func loadRows(ctx context.Context, q querier) (map[string]Row, error) {
	rs, err := q.Query(ctx, `SELECT `+rowCols+` FROM core.plugins`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]Row{}
	for rs.Next() {
		r, err := scanRow(rs)
		if err != nil {
			return nil, err
		}
		out[r.ID] = r
	}
	return out, rs.Err()
}

// RequiredBy returns the compiled plugins whose requires lists id, sorted.
func (m *Manager) RequiredBy(id string) []string {
	out := []string{}
	for _, o := range m.order {
		if slices.Contains(m.plugins[o].Manifest.Requires, id) {
			out = append(out, o)
		}
	}
	sort.Strings(out)
	return out
}

// CheckRequires marks plugins failed (dependency_missing) when a required plugin is not compiled in.
func (m *Manager) CheckRequires() {
	for _, id := range m.order {
		var missing []Violation
		for _, r := range m.plugins[id].Manifest.Requires {
			if _, ok := m.plugins[r]; !ok {
				missing = append(missing, Violation{Kind: "requires", Value: r})
			}
		}
		if len(missing) > 0 {
			m.Fail(id, ReasonDependencyMissing, "required plugin not in this build", missing...)
		}
	}
}

// errNoDB is returned by write operations when no database is attached.
var errNoDB = errors.New("plugins: no database")

func sameInstant(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
