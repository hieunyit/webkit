package config

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// AUD-07: the removed object_lock option still loads, logs a warning and is replaced by hash_chain.
func TestAUD07_ObjectLockIgnoredWithWarning(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	c := writeCfg(t, "audit: {tamper_evidence: object_lock}\n")
	if !strings.Contains(buf.String(), "unsupported, ignored") {
		t.Fatalf("no warning: %q", buf.String())
	}
	if c.Audit.TamperEvidence != "hash_chain" {
		t.Fatalf("got %q", c.Audit.TamperEvidence)
	}
}
