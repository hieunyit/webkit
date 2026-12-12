package metrics

import (
	"context"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Application counters, shared by every Collector registry. Packages increment them directly
// (audit, auth, jobs, system); they are registered by New().
var (
	AuditEvents   = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "webkit_audit_events_total", Help: "Audit events recorded, by result."}, []string{"result"})
	LoginFailures = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "webkit_auth_login_failures_total", Help: "Failed login steps, by reason (invalid_credentials, mfa_failed)."}, []string{"reason"})
	JobsFailed    = prometheus.NewCounter(prometheus.CounterOpts{Name: "webkit_jobs_failed_total", Help: "Jobs that exhausted their attempts and failed."})
	// ExportFileDeleteFailures counts stored export files the retention job could not delete (P6): the export stays
	// unexpired and is retried on the next run.
	ExportFileDeleteFailures = prometheus.NewCounter(prometheus.CounterOpts{Name: "webkit_export_file_delete_failures_total", Help: "Expired export files whose deletion failed (retried on the next retention run)."})
	ClientErrors             = prometheus.NewCounter(prometheus.CounterOpts{Name: "webkit_client_errors_total", Help: "Browser errors reported to /client-errors."})
	// RequestValidationFailures counts requests that violate the OpenAPI spec (api.validate_requests log|enforce), by
	// operation ("METHOD /path" of the spec) and mode; in log mode it is the drift signal to watch before enforcing.
	RequestValidationFailures = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "webkit_request_validation_failures_total", Help: "Requests violating the OpenAPI spec, by operation and api.validate_requests mode."}, []string{"operation", "mode"})
	// DeprecatedCalls counts calls to operations marked deprecated in the merged OpenAPI document (spec 11, A43), by
	// operation ("METHOD /path" of the spec) and client: "token:<api token id>" (capped, then "token:other"),
	// "user", "service_account" or "anonymous".
	DeprecatedCalls = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "webkit_deprecated_calls_total", Help: "Calls to deprecated API operations, by operation and client (API token id or actor type)."}, []string{"operation", "client"})
)

var startedAt = time.Now()

// RegisterBuildInfo exposes webkit_build_info{version,commit}=1, webkit_up=1 and webkit_uptime_seconds.
func (c *Collector) RegisterBuildInfo(version, commit string) {
	c.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "webkit_up", Help: "1 while the process is serving."}, func() float64 { return 1 }))
	c.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: "webkit_uptime_seconds", Help: "Seconds since process start."}, func() float64 { return time.Since(startedAt).Seconds() }))
	g := prometheus.NewGauge(prometheus.GaugeOpts{Name: "webkit_build_info", Help: "Build metadata; value is always 1.", ConstLabels: prometheus.Labels{"version": version, "commit": commit}})
	g.Set(1)
	c.Registry.MustRegister(g)
}

// RegisterJobs exposes webkit_job_queue_depth{module,state} and webkit_jobs_running, read from core.jobs at scrape time
// but at most once per minInterval (the previous values are served in between).
func (c *Collector) RegisterJobs(pool *pgxpool.Pool, minInterval time.Duration) {
	if pool == nil {
		return
	}
	c.Registry.MustRegister(&jobsCollector{pool: pool, every: minInterval,
		depth:   prometheus.NewDesc("webkit_job_queue_depth", "Jobs waiting or running, by module and state (queued|running).", []string{"module", "state"}, nil),
		running: prometheus.NewDesc("webkit_jobs_running", "Jobs currently running.", nil, nil)})
}

type jobRow struct{ module, state string }

type jobsCollector struct {
	pool           *pgxpool.Pool
	every          time.Duration
	depth, running *prometheus.Desc
	mu             sync.Mutex
	at             time.Time
	last           map[jobRow]float64
}

func (j *jobsCollector) Describe(ch chan<- *prometheus.Desc) { ch <- j.depth; ch <- j.running }

func (j *jobsCollector) Collect(ch chan<- prometheus.Metric) {
	j.mu.Lock()
	if j.last == nil || time.Since(j.at) >= j.every {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		rows, err := j.pool.Query(ctx, `SELECT module, status, count(*) FROM core.jobs WHERE status IN ('queued','running') GROUP BY 1,2`)
		if err == nil {
			m := map[jobRow]float64{{"", "queued"}: 0, {"", "running"}: 0} // keep the series present when idle
			for rows.Next() {
				var r jobRow
				var n int64
				if rows.Scan(&r.module, &r.state, &n) == nil {
					m[r] = float64(n)
				}
			}
			rows.Close()
			j.last, j.at = m, time.Now()
		}
		cancel()
	}
	snap := j.last
	j.mu.Unlock()
	var running float64
	for r, n := range snap {
		ch <- prometheus.MustNewConstMetric(j.depth, prometheus.GaugeValue, n, r.module, r.state)
		if r.state == "running" {
			running += n
		}
	}
	ch <- prometheus.MustNewConstMetric(j.running, prometheus.GaugeValue, running)
}

// RegisterAuditPartitions exposes webkit_audit_partition_coverage_seconds: seconds from now until the end of the
// contiguous run of monthly audit partitions (core.audit_events_YYYY_MM) that starts at the current month; 0 when the
// current month has none (rows would land in the DEFAULT partition). Spec 7.3: warn 7 days before the next month's
// partition is missing (alert WebkitAuditPartitionMissing). Read from pg_inherits at most once per minInterval.
func (c *Collector) RegisterAuditPartitions(pool *pgxpool.Pool, minInterval time.Duration) {
	if pool == nil {
		return
	}
	c.Registry.MustRegister(&partitionCollector{pool: pool, every: minInterval,
		desc: prometheus.NewDesc("webkit_audit_partition_coverage_seconds", "Seconds until the last contiguous monthly audit partition ends (0 = none for the current month).", nil, nil)})
}

type partitionCollector struct {
	pool  *pgxpool.Pool
	every time.Duration
	desc  *prometheus.Desc
	mu    sync.Mutex
	at    time.Time
	end   time.Time
	ok    bool
}

func (p *partitionCollector) Describe(ch chan<- *prometheus.Desc) { ch <- p.desc }

func (p *partitionCollector) Collect(ch chan<- prometheus.Metric) {
	p.mu.Lock()
	if !p.ok || time.Since(p.at) >= p.every {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		rows, err := p.pool.Query(ctx, `SELECT c.relname FROM pg_inherits i
			JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_class pc ON pc.oid = i.inhparent
			JOIN pg_namespace n ON n.oid = pc.relnamespace
			WHERE n.nspname = 'core' AND pc.relname = 'audit_events'`)
		if err == nil {
			var names []string
			for rows.Next() {
				var s string
				if rows.Scan(&s) == nil {
					names = append(names, s)
				}
			}
			rows.Close()
			if rows.Err() == nil {
				p.end, p.ok, p.at = PartitionCoverageEnd(names, time.Now()), true, time.Now()
			}
		}
		cancel()
	}
	end, ok := p.end, p.ok
	p.mu.Unlock()
	if !ok {
		return
	}
	ch <- prometheus.MustNewConstMetric(p.desc, prometheus.GaugeValue, max(time.Until(end).Seconds(), 0))
}

// PartitionCoverageEnd returns the end of the contiguous run of monthly partitions named audit_events_YYYY_MM that
// starts at now's month (UTC); the zero time when that month has no partition.
func PartitionCoverageEnd(names []string, now time.Time) time.Time {
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	m := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	if !have[m.Format("audit_events_2006_01")] {
		return time.Time{}
	}
	for have[m.Format("audit_events_2006_01")] {
		m = m.AddDate(0, 1, 0)
	}
	return m
}
