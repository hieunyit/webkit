package webkit

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/platform/config"
)

// A logger taken from a context without one (log.FromContext → slog.Default) must be the app's redacting
// logger, not slog's unconfigured text logger.
func TestNewSetsRedactingDefaultLogger(t *testing.T) {
	old := slog.Default()
	t.Cleanup(func() { slog.SetDefault(old) })

	a := New(&config.Config{})
	if slog.Default() != a.log {
		t.Fatal("slog.Default() is not the app logger")
	}
	if wklog.FromContext(context.Background()) != a.log {
		t.Fatal("log.FromContext without a logger does not fall back to the app logger")
	}

	var buf bytes.Buffer
	l := newLogger(&buf, &config.Config{})
	l.Info("x", "password", "hunter2")
	if strings.Contains(buf.String(), "hunter2") {
		t.Fatalf("redaction missing: %s", buf.String())
	}
}
