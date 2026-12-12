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
	reg.MustRegister(c.requests, c.duration, c.inFlight, AuditEvents, LoginFailures, JobsFailed, ClientErrors,
		SecurityEvents, AuditForwarded, AuditForwardFailures, RequestValidationFailures, DeprecatedCalls, newAuditOutboxCollector())
	return c
}

// RegisterDBPool registers pgxpool connection statistics gauges on the collector's registry.
func (c *Collector) RegisterDBPool(pool *pgxpool.Pool) {
	if pool == nil {
		return
	}
	c.Registry.MustRegister(&poolCollector{
		pool: pool,
		total: prometheus.NewDesc(
			"webkit_db_pool_total_conns", "Total connections in pgx pool.", nil, nil,
		),
		acquired: prometheus.NewDesc(
			"webkit_db_pool_acquired_conns", "Currently acquired connections in pgx pool.", nil, nil,
		),
		idle: prometheus.NewDesc(
			"webkit_db_pool_idle_conns", "Currently idle connections in pgx pool.", nil, nil,
		),
		max: prometheus.NewDesc(
			"webkit_db_pool_max_conns", "Configured max connections in pgx pool.", nil, nil,
		),
		// P4a: acquire waits (pgxpool Stat, cumulative since start, so counters).
		waitCount: prometheus.NewDesc(
			"webkit_db_pool_wait_count_total", "Acquires that had to wait because the pool was empty: successful after waiting plus canceled while waiting.", nil, nil,
		),
		waitDuration: prometheus.NewDesc(
			"webkit_db_pool_wait_duration_seconds_total", "Total time successful acquires waited for a connection because the pool was empty.", nil, nil,
		),
		canceled: prometheus.NewDesc(
			"webkit_db_pool_canceled_acquire_total", "Acquires canceled by their context (request deadline or client gone) before getting a connection.", nil, nil,
		),
		emptyAcquire: prometheus.NewDesc(
			"webkit_db_pool_empty_acquire_total", "Successful acquires that waited because the pool was empty (pgx EmptyAcquireCount).", nil, nil,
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
	st := p.pool.Stat()
	ch <- prometheus.MustNewConstMetric(p.total, prometheus.GaugeValue, float64(st.TotalConns()))
	ch <- prometheus.MustNewConstMetric(p.acquired, prometheus.GaugeValue, float64(st.AcquiredConns()))
	ch <- prometheus.MustNewConstMetric(p.idle, prometheus.GaugeValue, float64(st.IdleConns()))
	ch <- prometheus.MustNewConstMetric(p.max, prometheus.GaugeValue, float64(st.MaxConns()))
	ch <- prometheus.MustNewConstMetric(p.waitCount, prometheus.CounterValue, float64(st.EmptyAcquireCount()+st.CanceledAcquireCount()))
	ch <- prometheus.MustNewConstMetric(p.waitDuration, prometheus.CounterValue, st.EmptyAcquireWaitTime().Seconds())
	ch <- prometheus.MustNewConstMetric(p.canceled, prometheus.CounterValue, float64(st.CanceledAcquireCount()))
	ch <- prometheus.MustNewConstMetric(p.emptyAcquire, prometheus.CounterValue, float64(st.EmptyAcquireCount()))
}
