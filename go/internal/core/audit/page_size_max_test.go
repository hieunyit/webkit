package audit

import (
	"testing"

	"github.com/hieunyit/webkit/go/platform/pagination"
)

// TestAuditQueryHonoursPageSizeMax: the audit query follows limits.page_size_max like every other list.
func TestAuditQueryHonoursPageSizeMax(t *testing.T) {
	old := pagination.EffectiveMaxPageSize()
	t.Cleanup(func() { pagination.SetMaxPageSize(old) })

	cases := []struct {
		max, in, want int
	}{
		{max: 200, in: 0, want: 50},
		{max: 200, in: 120, want: 120},
		{max: 200, in: 500, want: 200},
		{max: 25, in: 0, want: 25},
		{max: 25, in: 10, want: 10},
		{max: 25, in: 200, want: 25},
	}
	for _, c := range cases {
		pagination.SetMaxPageSize(c.max)
		if got := clampPageSize(c.in); got != c.want {
			t.Errorf("page_size_max=%d, page_size=%d: got %d, want %d", c.max, c.in, got, c.want)
		}
	}
}
