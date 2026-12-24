package pluginiso_test

import (
	"context"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/plugins"
)

// checkUntilTerminated runs the watchdog until it has terminated a backend (the ages it judges are Postgres's own),
// and returns that check's count.
func checkUntilTerminated(t *testing.T, wd *plugins.Watchdog, killed *[]string) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		n, err := wd.Check(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(*killed) > 0 || time.Now().After(deadline) {
			return n
		}
	}
}
