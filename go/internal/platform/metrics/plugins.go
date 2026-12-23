package metrics

import "github.com/prometheus/client_golang/prometheus"

// Plugin metrics (PLATFORM-EXT-PLAN §1.9.3, plugin-contract §7). Every series is labelled with the plugin id.
var (
	PluginState = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "plugin_state",
		Help: "1 for the current state of each plugin (enabled, disabled, failed, tripped, missing, pending_approval)."},
		[]string{"plugin", "state"})
	PluginRequests = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_requests_total",
		Help: "HTTP requests served by plugin routes, by status class."}, []string{"plugin", "code"})
	PluginPanics = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_panics_total",
		Help: "Panics recovered in plugin code (kind: http, job, event, runner, go)."}, []string{"plugin", "kind"})
	PluginRejected = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_rejected_total",
		Help: "Plugin requests refused by the gate or the isolation limits (reason: gated, concurrency, rate_limit)."},
		[]string{"plugin", "reason"})
	PluginInflight = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "plugin_inflight",
		Help: "In-flight HTTP requests per plugin (bounded by limits.concurrency)."}, []string{"plugin"})
	PluginTripped = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "plugin_tripped",
		Help: "1 while the plugin circuit breaker is open (state tripped; ends at the cooldown deadline or by a manual enable)."},
		[]string{"plugin"})
	PluginTrippedUntil = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "plugin_tripped_until_timestamp_seconds",
		Help: "Unix time the tripped plugin returns to service by itself; 0 when not tripped or when only an operator can re-enable it."},
		[]string{"plugin"})
	PluginBreakerEvents = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_breaker_events_total",
		Help: "Circuit breaker transitions (event: trip, exhausted = a trip with no automatic recovery, recover = returned to service by the breaker)."},
		[]string{"plugin", "event"})
	PluginGrantApplyFailures = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_grant_apply_failures_total",
		Help: "plugin_read/core_api grants could not be re-applied after a breaker transition (phase: trip = grants may be too wide, recover = too narrow); retried until they succeed."},
		[]string{"plugin", "phase"})
	PluginBacklog = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "plugin_backlog",
		Help: "Pending event deliveries and queued jobs held back while the plugin is not enabled."}, []string{"plugin"})
	PluginViolations = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "plugin_capability_violations_total",
		Help: "Registrations or calls outside the plugin's declared capabilities."}, []string{"plugin", "kind"})
)

func pluginCollectors() []prometheus.Collector {
	return []prometheus.Collector{PluginState, PluginRequests, PluginPanics, PluginRejected, PluginInflight,
		PluginTripped, PluginTrippedUntil, PluginBreakerEvents, PluginGrantApplyFailures, PluginBacklog, PluginViolations}
}
