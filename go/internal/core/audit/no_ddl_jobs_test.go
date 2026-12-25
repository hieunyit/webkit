package audit_test

import (
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/audit"
)

// SEC-14/AUD-05: no DDL job runs in the app/job queue.
func TestSEC14_NoDDLJobs(t *testing.T) {
	if n := len(audit.New().Jobs()); n != 0 {
		t.Fatalf("audit module must register no jobs, got %d", n)
	}
}
