package metrics

import "github.com/prometheus/client_golang/prometheus"

// R3: Deps.Storage and the orphan collectors. namespace = module or plugin id.
var (
	StorageOps = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "storage_operations_total",
		Help: "Deps.Storage calls by namespace, operation (put, get, stat, delete, list, presign, download) and result."},
		[]string{"namespace", "op", "result"})
	StorageBytesWritten = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "storage_bytes_written_total",
		Help: "Bytes committed to Deps.Storage by namespace."}, []string{"namespace"})
	StorageBytesRead = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "storage_bytes_read_total",
		Help: "Bytes served from Deps.Storage (Get and presigned downloads) by namespace."}, []string{"namespace"})
	StorageUsageBytes = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "storage_usage_bytes",
		Help: "Committed bytes per storage namespace (updated on every write)."}, []string{"namespace"})
	StorageUsageObjects = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "storage_usage_objects",
		Help: "Committed objects per storage namespace (updated on every write)."}, []string{"namespace"})
	StorageQuotaBytes = prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "webkit", Name: "storage_quota_bytes",
		Help: "Effective byte quota per storage namespace."}, []string{"namespace"})
	StorageScans = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "storage_scans_total",
		Help: "Antivirus scans of stored objects by result (clean, infected, error)."}, []string{"namespace", "result"})
	StorageReconciled = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "storage_reconciled_total",
		Help: "Stale pending or deleting objects cleaned by storage.reconcile, by outcome."}, []string{"outcome"})
	OrphanCollected = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "orphan_gc_collected_total",
		Help: "Orphans removed by each registered OrphanCollector."}, []string{"collector"})
	OrphanErrors = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "orphan_gc_errors_total",
		Help: "Failed OrphanCollector runs (error, panic or deadline)."}, []string{"collector"})
	OrphanDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: "webkit", Name: "orphan_gc_duration_seconds",
		Help: "Duration of OrphanCollector runs.", Buckets: []float64{0.01, 0.1, 0.5, 1, 5, 15, 60}}, []string{"collector"})
	TwoPhaseReconciled = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "webkit", Name: "twophase_reconciled_total",
		Help: "Stale pending two-phase operations resolved by the reconciler, by table and outcome (committed, rolled_back, error)."},
		[]string{"table", "outcome"})
)

func storageCollectors() []prometheus.Collector {
	return []prometheus.Collector{StorageOps, StorageBytesWritten, StorageBytesRead, StorageUsageBytes, StorageUsageObjects,
		StorageQuotaBytes, StorageScans, StorageReconciled, OrphanCollected, OrphanErrors, OrphanDuration, TwoPhaseReconciled}
}
