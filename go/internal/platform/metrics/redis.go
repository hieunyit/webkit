package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	// PrincipalCache counts reads of the session/permission cache (hit, miss, error) and invalidations that did not
	// reach Redis (invalidation_lost: other reads may be up to 5 s behind).
	PrincipalCache = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "webkit_principal_cache_total",
		Help: "Session/permission cache results: hit, miss, error, invalidation_lost.",
	}, []string{"result"})

	redisDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "webkit_redis_operation_duration_seconds",
		Help:    "Time of one Redis operation, failed ones included.",
		Buckets: []float64{0.0002, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1},
	}, []string{"op"})

	redisErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "webkit_redis_errors_total",
		Help: "Redis operations that failed or timed out; the caller fell back to PostgreSQL or memory.",
	}, []string{"op"})
)

// ObserveRedis is rediskit.Options.Observe.
func ObserveRedis(op string, d time.Duration, err error) {
	redisDuration.WithLabelValues(op).Observe(d.Seconds())
	if err != nil {
		redisErrors.WithLabelValues(op).Inc()
	}
}

func redisCollectors() []prometheus.Collector {
	return []prometheus.Collector{PrincipalCache, redisDuration, redisErrors}
}
