package log

import (
	"bytes"
	"strings"
	"testing"
)

// SEC-11 (M1): a map logged as one attribute is redacted key by key.
func TestM_6_LogRedactsNestedMaps(t *testing.T) {
	var buf bytes.Buffer
	l := New(&buf, "info")
	l.Info("x", "changes", map[string]any{"name": "n", "nested": map[string]any{"client_secret": "S1"}, "list": []any{map[string]any{"password": "P1"}}},
		"labels", map[string]string{"api_key": "K1", "env": "prod"})
	out := buf.String()
	for _, leak := range []string{"S1", "P1", "K1"} {
		if strings.Contains(out, leak) {
			t.Fatalf("leaked %s: %s", leak, out)
		}
	}
	if !strings.Contains(out, `"name":"n"`) || !strings.Contains(out, `"env":"prod"`) {
		t.Fatalf("non-sensitive keys lost: %s", out)
	}
}
