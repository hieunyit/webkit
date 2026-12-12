package metrics

import (
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Plugin isolation metrics (P2, plugin-contract §7): egress decisions and the per-plugin DB pools.
var (
	PluginEgressDenied = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_egress_denied_total",
		Help: "Outbound requests of a plugin refused by its egress allowlist or the private/metadata address guard (reason: host, scheme, redirect, loopback, private, link_local, metadata, special)."},
		[]string{"plugin", "reason"})
	PluginNotifications = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_notifications_total",
		Help: "Notifications sent by a plugin through core_api.notify_send (outcome: queued, denied, error)."}, []string{"plugin", "outcome"})
	PluginEgressRequests = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_egress_requests_total",
		Help: "Outbound requests of a plugin through Deps.HTTP, by outcome (ok, error, denied)."}, []string{"plugin", "outcome"})
	// P7 (review H1): the watchdog terminated a plugin DB backend (reason: idle_in_transaction, statement_timeout,
	// advisory_lock, blocking_core).
	PluginWatchdogTerminations = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_watchdog_terminations_total",
		Help: "Plugin DB backends terminated by the core watchdog (reason: idle_in_transaction, statement_timeout, advisory_lock, blocking_core)."},
		[]string{"plugin", "reason"})
	// P7: queued plugin audit entries dropped because their entry MAC did not verify (raw SQL on core_api.audit_append).
	AuditPluginForged = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "audit_plugin_forged_total",
		Help: "Queued plugin audit entries dropped because their entry MAC did not verify (written with raw SQL instead of Deps.Audit)."},
		[]string{"plugin"})
	// P7 re-review: queued plugin audit entries moved to core.audit_plugin_quarantine (reason: mac, duplicate, append).
	AuditPluginQuarantined = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "audit_plugin_quarantined_total",
		Help: "Queued plugin audit entries the core could not chain, moved to core.audit_plugin_quarantine (reason: mac, duplicate, append)."},
		[]string{"plugin", "reason"})
	// P7 re-review: queued plugin audit entries whose id was already recorded (replay or double submit).
	AuditPluginDuplicates = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "audit_plugin_duplicates_total",
		Help: "Queued plugin audit entries skipped because their id was already recorded (replay or double submit)."},
		[]string{"plugin"})
	// P7: plugin audit entries waiting to be chained by the core.
	AuditPluginPending = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "webkit", Name: "audit_plugin_pending",
		Help: "Plugin audit entries queued in core.audit_plugin_pending and not chained yet (sampled by the drain loop)."})
)

// PluginPoolStat is one plugin pool snapshot for webkit_plugin_db_pool_*.
type PluginPoolStat struct {
	Plugin              string
	Acquired, Idle, Max float64
	// Stat is the full pool snapshot (Q2): webkit_db_pool_*{plugin="<id>"} (waits, totals). nil = gauges only.
	Stat *pgxpool.Stat
}

var (
	pluginPoolMu  sync.RWMutex
	pluginPoolSrc func() []PluginPoolStat
)

// SetPluginPoolSource installs the source of webkit_plugin_db_pool_* (the plugin Deps builder).
func SetPluginPoolSource(f func() []PluginPoolStat) {
	pluginPoolMu.Lock()
	pluginPoolSrc = f
	pluginPoolMu.Unlock()
}

type pluginPoolCollector struct{ acquired, idle, max *prometheus.Desc }

func newPluginPoolCollector() *pluginPoolCollector {
	l := []string{"plugin"}
	return &pluginPoolCollector{
		acquired: prometheus.NewDesc("webkit_plugin_db_pool_acquired", "Acquired connections of the plugin's own DB pool.", l, nil),
		idle:     prometheus.NewDesc("webkit_plugin_db_pool_idle", "Idle connections of the plugin's own DB pool.", l, nil),
		max:      prometheus.NewDesc("webkit_plugin_db_pool_max", "Max connections of the plugin's own DB pool (limits.db_pool after the core ceiling).", l, nil),
	}
}

func (c *pluginPoolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.acquired
	ch <- c.idle
	ch <- c.max
}

func (c *pluginPoolCollector) Collect(ch chan<- prometheus.Metric) {
	pluginPoolMu.RLock()
	src := pluginPoolSrc
	pluginPoolMu.RUnlock()
	if src == nil {
		return
	}
	for _, s := range src() {
		ch <- prometheus.MustNewConstMetric(c.acquired, prometheus.GaugeValue, s.Acquired, s.Plugin)
		ch <- prometheus.MustNewConstMetric(c.idle, prometheus.GaugeValue, s.Idle, s.Plugin)
		ch <- prometheus.MustNewConstMetric(c.max, prometheus.GaugeValue, s.Max, s.Plugin)
	}
}

func pluginIsoCollectors() []prometheus.Collector {
	return []prometheus.Collector{PluginEgressDenied, PluginEgressRequests, PluginNotifications, PluginWatchdogTerminations,
		AuditPluginForged, AuditPluginPending, AuditPluginQuarantined, AuditPluginDuplicates, newPluginPoolCollector()}
}
