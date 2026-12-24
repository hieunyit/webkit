// Package metrics provides Prometheus HTTP and DB pool instrumentation keyed by route pattern (OPS-02).
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Collector struct {
	Registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	inFlight prometheus.Gauge
}

func New() *Collector {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)
	c := &Collector{
		Registry: reg,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "webkit",
			Name:      "http_requests_total",
			Help:      "Total HTTP requests partitioned by method, route pattern, and status code.",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "webkit",
			Name:      "http_request_duration_seconds",
			Help:      "HTTP request latency in seconds partitioned by method and route pattern.",
			// 0.3 = the spec 9.2 p95 budget of list/write APIs: the OPS-08 latency SLO counts requests with le="0.3".
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.3, 0.5, 1, 2.5, 5, 10},
		}, []string{"method", "route"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: "webkit",
			Name:      "http_in_flight_requests",
			Help:      "Current number of in-flight HTTP requests.",
		}),
	}
	reg.MustRegister(c.requests, c.duration, c.inFlight, AuditEvents, LoginFailures, JobsFailed, JobDuration, HandlerTimeouts, ClientErrors,
		SecurityEvents, AuditForwarded, AuditForwardFailures, RequestValidationFailures, DeprecatedCalls, ExportFileDeleteFailures, BestEffortFailures, newAuditOutboxCollector())
	reg.MustRegister(pluginCollectors()...)
	reg.MustRegister(pluginIsoCollectors()...) // P2: egress + plugin DB pools
	reg.MustRegister(storageCollectors()...)   // R3: Deps.Storage, orphan GC
	reg.MustRegister(redisCollectors()...)     // optional Redis
	return c
}

// poolLabels: webkit_db_pool_* carry plugin="" for the core pool (Prometheus drops the empty label, so existing
// queries see the same series) and plugin="<id>" for each plugin's own pool (Q2, SetPluginPoolSource).
var poolLabels = []string{"plugin"}

// RegisterDBPool registers pgxpool connection statistics gauges on the collector's registry: the core pool and
// every plugin pool (label plugin).
func (c *Collector) RegisterDBPool(pool *pgxpool.Pool) {
	if pool == nil {
		return
	}
	c.Registry.MustRegister(&poolCollector{
		pool: pool,
		total: prometheus.NewDesc(
			"webkit_db_pool_total_conns", "Total connections in pgx pool.", poolLabels, nil,
		),
		acquired: prometheus.NewDesc(
			"webkit_db_pool_acquired_conns", "Currently acquired connections in pgx pool.", poolLabels, nil,
		),
		idle: prometheus.NewDesc(
			"webkit_db_pool_idle_conns", "Currently idle connections in pgx pool.", poolLabels, nil,
		),
		max: prometheus.NewDesc(
			"webkit_db_pool_max_conns", "Configured max connections in pgx pool.", poolLabels, nil,
		),
		// P4a: acquire waits (pgxpool Stat, cumulative since start, so counters).
		waitCount: prometheus.NewDesc(
			"webkit_db_pool_wait_count_total", "Acquires that had to wait because the pool was empty: successful after waiting plus canceled while waiting.", poolLabels, nil,
		),
		waitDuration: prometheus.NewDesc(
			"webkit_db_pool_wait_duration_seconds_total", "Total time successful acquires waited for a connection because the pool was empty.", poolLabels, nil,
		),
		canceled: prometheus.NewDesc(
			"webkit_db_pool_canceled_acquire_total", "Acquires canceled by their context (request deadline or client gone) before getting a connection.", poolLabels, nil,
		),
		emptyAcquire: prometheus.NewDesc(
			"webkit_db_pool_empty_acquire_total", "Successful acquires that waited because the pool was empty (pgx EmptyAcquireCount).", poolLabels, nil,
		),
	})
}

// Handler serves Prometheus metrics for /metrics.
func (c *Collector) Handler() http.Handler {
	return promhttp.HandlerFor(c.Registry, promhttp.HandlerOpts{})
}

// Middleware records request count, latency, and in-flight gauge using chi route patterns (low cardinality).
func (c *Collector) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		c.inFlight.Inc()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			c.inFlight.Dec()
			route := "unmatched"
			if rc := chi.RouteContext(r.Context()); rc != nil {
				if p := rc.RoutePattern(); p != "" {
					route = p
				}
			}
			dur := time.Since(start).Seconds()
			c.requests.WithLabelValues(r.Method, route, strconv.Itoa(sw.status)).Inc()
			c.duration.WithLabelValues(r.Method, route).Observe(dur)
		}()
		next.ServeHTTP(sw, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(p []byte) (int, error) {
	if !s.wroteHeader {
		s.wroteHeader = true
	}
	return s.ResponseWriter.Write(p)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

type poolCollector struct {
	pool     *pgxpool.Pool
	total    *prometheus.Desc
	acquired *prometheus.Desc
	idle     *prometheus.Desc
	max      *prometheus.Desc

	waitCount, waitDuration, canceled, emptyAcquire *prometheus.Desc
}

func (p *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- p.total
	ch <- p.acquired
	ch <- p.idle
	ch <- p.max
	ch <- p.waitCount
	ch <- p.waitDuration
	ch <- p.canceled
	ch <- p.emptyAcquire
}

func (p *poolCollector) Collect(ch chan<- prometheus.Metric) {
	p.collect(ch, p.pool.Stat(), "")
	pluginPoolMu.RLock()
	src := pluginPoolSrc
	pluginPoolMu.RUnlock()
	if src == nil {
		return
	}
	for _, s := range src() {
		if s.Stat != nil {
			p.collect(ch, s.Stat, s.Plugin)
		}
	}
}

func (p *poolCollector) collect(ch chan<- prometheus.Metric, st *pgxpool.Stat, plugin string) {
	ch <- prometheus.MustNewConstMetric(p.total, prometheus.GaugeValue, float64(st.TotalConns()), plugin)
	ch <- prometheus.MustNewConstMetric(p.acquired, prometheus.GaugeValue, float64(st.AcquiredConns()), plugin)
	ch <- prometheus.MustNewConstMetric(p.idle, prometheus.GaugeValue, float64(st.IdleConns()), plugin)
	ch <- prometheus.MustNewConstMetric(p.max, prometheus.GaugeValue, float64(st.MaxConns()), plugin)
	ch <- prometheus.MustNewConstMetric(p.waitCount, prometheus.CounterValue, float64(st.EmptyAcquireCount()+st.CanceledAcquireCount()), plugin)
	ch <- prometheus.MustNewConstMetric(p.waitDuration, prometheus.CounterValue, st.EmptyAcquireWaitTime().Seconds(), plugin)
	ch <- prometheus.MustNewConstMetric(p.canceled, prometheus.CounterValue, float64(st.CanceledAcquireCount()), plugin)
	ch <- prometheus.MustNewConstMetric(p.emptyAcquire, prometheus.CounterValue, float64(st.EmptyAcquireCount()), plugin)
}

// RegisterBulkReadBatcher exports the bulk-read counter batching (Q2): list reads counted and the store statements
// (multi-row UPSERTs) they cost. rate(flushes)/rate(reads) is the write reduction.
func (c *Collector) RegisterBulkReadBatcher(stats func() (reads, flushes int64)) {
	c.Registry.MustRegister(
		prometheus.NewCounterFunc(prometheus.CounterOpts{Namespace: "webkit", Name: "bulk_read_counted_reads_total",
			Help: "List reads counted toward the per-actor bulk-read limit (A65)."},
			func() float64 { r, _ := stats(); return float64(r) }),
		prometheus.NewCounterFunc(prometheus.CounterOpts{Namespace: "webkit", Name: "bulk_read_flushes_total",
			Help: "Batched writes of the bulk-read counters to core.rate_limits (one multi-row UPSERT each)."},
			func() float64 { _, f := stats(); return float64(f) }),
	)
}

// RegisterConnBudget exports the Postgres connection plan computed at start (Q2): planned connections of the whole
// deployment (db.expected_replicas × per-pod connections + reserved), the usable server connections and their ratio
// (the larger of it and the app role's CONNECTION LIMIT ratio). Alert WebkitDBConnectionBudgetHigh fires above 0.8.
func (c *Collector) RegisterConnBudget(planned, limit, ratio float64) {
	g := func(name, help string, v float64) prometheus.Collector {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Namespace: "webkit", Name: name, Help: help}, func() float64 { return v })
	}
	c.Registry.MustRegister(
		g("db_connection_budget_planned", "Planned peak Postgres connections of the deployment: expected replicas x (max_conns + LISTEN + plugin pools) + reserved.", planned),
		g("db_connection_budget_limit", "Usable Postgres connections: max_connections - superuser_reserved_connections - reserved_connections.", limit),
		g("db_connection_budget_ratio", "Planned / usable connections (or app role / CONNECTION LIMIT when higher). > 1 refuses to start unless db.allow_overcommit.", ratio),
	)
}
