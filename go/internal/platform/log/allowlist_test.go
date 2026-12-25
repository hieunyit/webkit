package log

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

// COMPLIANCE v5 gap #11 (SEC-11): with the allowlist (production) an attribute outside DefaultAllowedKeys and
// observability.log_allowlist_extra keeps its key but logs "[FILTERED]"; allowlisted keys, the built-in
// time/level/msg, With() attributes and group members are checked the same way; the denylist still redacts a
// sensitive key even when it is allowlisted. Without the allowlist (dev) nothing is filtered.
func TestN_11_LogAllowlist(t *testing.T) {
	var buf bytes.Buffer
	l := NewWithOptions(&buf, Options{Level: "info", Allowlist: true, ExtraKeys: []string{" Sku ", "api_token"}})
	l = l.With("module", "inventory", "tenant_email", "a@b.c")
	l.Info("http request", "request_id", "r1", "status", 200, "user_email", "x@y.z", "sku", "S-1",
		"api_token", "wk_secret", slog.Group("db", "rows", 3, "dsn", "postgres://u:p@h/db"),
		"changes", map[string]any{"name": "n", "password": "P"})
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("json: %v %s", err, buf.String())
	}
	want := map[string]any{
		"msg": "http request", "level": "INFO", "module": "inventory", "request_id": "r1", "status": float64(200),
		"sku": "S-1", "tenant_email": Filtered, "user_email": Filtered, "api_token": "[REDACTED]",
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %v", k, m[k], v)
		}
	}
	if m["time"] == nil {
		t.Error("time lost")
	}
	if db, _ := m["db"].(map[string]any); db["rows"] != float64(3) || db["dsn"] != Filtered {
		t.Errorf("group: %v", m["db"])
	}
	if ch, _ := m["changes"].(map[string]any); ch != nil {
		t.Errorf("changes is not allowlisted: %v", ch)
	}
	for _, leak := range []string{"x@y.z", "a@b.c", "wk_secret", "u:p@h"} {
		if strings.Contains(buf.String(), leak) {
			t.Errorf("leaked %s: %s", leak, buf.String())
		}
	}

	buf.Reset()
	NewWithOptions(&buf, Options{Level: "info"}).Info("dev", "user_email", "x@y.z", "password", "P")
	if !strings.Contains(buf.String(), `"user_email":"x@y.z"`) || strings.Contains(buf.String(), `"P"`) {
		t.Fatalf("without the allowlist only the denylist applies: %s", buf.String())
	}
}
