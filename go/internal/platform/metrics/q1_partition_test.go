package metrics

import (
	"testing"
	"time"
)

// TestQ1_PartitionCoverageEnd: coverage runs from the current month through the last contiguous monthly partition;
// a gap stops it, and no partition for the current month is zero (spec 7.3, alert WebkitAuditPartitionMissing).
func TestQ1_PartitionCoverageEnd(t *testing.T) {
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		names []string
		want  time.Time
	}{
		{[]string{"audit_events_default", "audit_events_2026_11", "audit_events_2026_12", "audit_events_2027_01", "audit_events_2027_02"},
			time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)},
		{[]string{"audit_events_2026_12", "audit_events_2027_02"}, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		{[]string{"audit_events_default", "audit_events_2027_01"}, time.Time{}},
		{nil, time.Time{}},
	}
	for i, c := range cases {
		if got := PartitionCoverageEnd(c.names, now); !got.Equal(c.want) {
			t.Errorf("case %d: got %v, want %v", i, got, c.want)
		}
	}
}
