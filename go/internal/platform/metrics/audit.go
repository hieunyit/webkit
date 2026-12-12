package metrics

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// SecurityEventActions are the label values of webkit_security_events_total (SEC-27). Each is pre-initialized at 0 so
// increase() sees the first event.
var SecurityEventActions = []string{
	"sso.break_glass", "rbac.super_admin_granted", "mfa.disabled", "mfa.reset", "security.bulk_read",
	"export.created", "export.downloaded", "sso.id_token_invalid", "plugin.security_disabled", "plugin.tripped",
}

// Security and audit-forwarding counters (M1: SEC-27, AUD-05).
var (
	SecurityEvents = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "webkit_security_events_total",
		Help: "Security-relevant audit events (SEC-27 alerts), by normalized action."}, []string{"action"})
	AuditForwarded = prometheus.NewCounter(prometheus.CounterOpts{Name: "webkit_audit_forwarded_total",
		Help: "Audit events delivered to the audit.forward destination."})
	AuditForwardFailures = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "webkit_audit_forward_failures_total",
		Help: "Failed audit.forward delivery attempts, by reason (network, timeout, http_4xx, http_5xx, disabled, load)."}, []string{"reason"})
)

func init() {
	for _, a := range SecurityEventActions {
		SecurityEvents.WithLabelValues(a).Add(0)
	}
	for _, r := range []string{"network", "timeout", "http_4xx", "http_5xx", "disabled", "load"} {
		AuditForwardFailures.WithLabelValues(r).Add(0)
	}
}

// AuditOutboxStats is the state of the audit.forward outbox subscription.
type AuditOutboxStats struct {
	Pending       float64 // deliveries pending or running
	OldestSeconds float64 // age of the oldest pending delivery (0 when none)
	DeadLetter    float64 // deliveries that exhausted their attempts (status failed)
}

var auditOutboxSource atomic.Pointer[func(context.Context) (AuditOutboxStats, error)]

// SetAuditOutboxSource installs the query behind webkit_audit_outbox_* (the audit component, at Init).
func SetAuditOutboxSource(fn func(context.Context) (AuditOutboxStats, error)) {
	if fn == nil {
		auditOutboxSource.Store(nil)
		return
	}
	auditOutboxSource.Store(&fn)
}

type auditOutboxCollector struct {
	pending, oldest, dead *prometheus.Desc
	mu                    sync.Mutex
	at                    time.Time
	last                  AuditOutboxStats
}

func newAuditOutboxCollector() *auditOutboxCollector {
	return &auditOutboxCollector{
		pending: prometheus.NewDesc("webkit_audit_outbox_pending", "Audit events waiting to be forwarded to audit.forward (pending or running deliveries).", nil, nil),
		oldest:  prometheus.NewDesc("webkit_audit_outbox_oldest_pending_seconds", "Age of the oldest audit event waiting to be forwarded (forwarder lag).", nil, nil),
		dead:    prometheus.NewDesc("webkit_audit_outbox_dead_letter", "Audit events whose forwarding gave up after the maximum attempts (dead letters).", nil, nil),
	}
}

func (c *auditOutboxCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.pending
	ch <- c.oldest
	ch <- c.dead
}

func (c *auditOutboxCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	if src := auditOutboxSource.Load(); src != nil && time.Since(c.at) >= 15*time.Second {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if st, err := (*src)(ctx); err == nil {
			c.last, c.at = st, time.Now()
		}
		cancel()
	}
	st := c.last
	c.mu.Unlock()
	ch <- prometheus.MustNewConstMetric(c.pending, prometheus.GaugeValue, st.Pending)
	ch <- prometheus.MustNewConstMetric(c.oldest, prometheus.GaugeValue, st.OldestSeconds)
	ch <- prometheus.MustNewConstMetric(c.dead, prometheus.GaugeValue, st.DeadLetter)
}
