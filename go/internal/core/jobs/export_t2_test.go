package jobs

import "time"

// SetHeartbeatInterval lowers the heartbeat floor (tests); it returns the restore func.
func SetHeartbeatInterval(d time.Duration) func() {
	old := minHeartbeatInterval
	minHeartbeatInterval = d
	return func() { minHeartbeatInterval = old }
}

// SetRetentionBatch lowers the rows per retention delete (tests); it returns the restore func.
func SetRetentionBatch(n int) func() {
	old := retentionBatchSize
	retentionBatchSize = n
	return func() { retentionBatchSize = old }
}

// SetReclaimEvery shortens the lease reclaim interval (tests); it returns the restore func.
func SetReclaimEvery(d time.Duration) func() {
	old := reclaimEvery
	reclaimEvery = d
	return func() { reclaimEvery = old }
}
