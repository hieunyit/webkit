package notify_test

import (
	"testing"

	"go.uber.org/goleak"
)

// TestMain fails the run when a test of this package leaves a goroutine behind (TST-11).
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
