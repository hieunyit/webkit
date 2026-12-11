package log

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestSEC11_RedactsSensitiveFields(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, "info")
	l.Info("auth attempt",
		"user_id", "u-1",
		"password", "hunter2",
		"api_token", "wk_secret123",
		"token_prefix", "wk",
		slog.Group("nested", "client_secret", "topsecret", "safe", "ok"),
	)
	out := buf.String()
	for _, leaked := range []string{"hunter2", "wk_secret123", "topsecret"} {
		if strings.Contains(out, leaked) {
			t.Fatalf("log leaked %q in %s", leaked, out)
		}
	}
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("invalid json log: %v", err)
	}
	if m["password"] != "[REDACTED]" || m["token_prefix"] != "wk" {
		t.Fatalf("unexpected log fields: %v", m)
	}
}
