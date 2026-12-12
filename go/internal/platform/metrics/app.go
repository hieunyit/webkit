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
	ClientErrors  = prometheus.NewCounter(prometheus.CounterOpts{Name: "webkit_client_errors_total", Help: "Browser errors reported to /client-errors."})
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
