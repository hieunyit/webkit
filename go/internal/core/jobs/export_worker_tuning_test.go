package jobs

import (
	"testing"
	"time"
)

// Tuning overrides are process-wide. Call these only in sequential tests, before
// starting workers. Stop and join all workers before test cleanup restores tuning.
func SetHeartbeatInterval(t *testing.T, d time.Duration) {
	old := minHeartbeatInterval
	t.Cleanup(func() { minHeartbeatInterval = old })
	minHeartbeatInterval = d
}

func SetRetentionBatch(t *testing.T, n int) {
	old := retentionBatchSize
	t.Cleanup(func() { retentionBatchSize = old })
	retentionBatchSize = n
}

func SetReclaimEvery(t *testing.T, d time.Duration) {
	old := reclaimEvery
	t.Cleanup(func() { reclaimEvery = old })
	reclaimEvery = d
}

func TestWorkerTuningRestoredAfterCleanup(t *testing.T) {
	heartbeat, retention, reclaim := minHeartbeatInterval, retentionBatchSize, reclaimEvery
	t.Run("overrides", func(t *testing.T) {
		SetHeartbeatInterval(t, heartbeat/2)
		SetRetentionBatch(t, retention/2)
		SetReclaimEvery(t, reclaim/2)
		if minHeartbeatInterval != heartbeat/2 || retentionBatchSize != retention/2 || reclaimEvery != reclaim/2 {
			t.Fatal("worker tuning overrides were not applied")
		}
	})
	if minHeartbeatInterval != heartbeat || retentionBatchSize != retention || reclaimEvery != reclaim {
		t.Fatal("worker tuning overrides were not restored")
	}
}
