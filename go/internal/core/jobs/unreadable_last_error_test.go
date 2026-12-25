package jobs

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestCQ05_UnreadableLastError: a damaged last_error still renders as an "internal" problem.
func TestCQ05_UnreadableLastError(t *testing.T) {
	b, err := JobRecord{Error: json.RawMessage(`{"code":"x","detail":1}`)}.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"code":"internal"`) {
		t.Fatalf("%s", b)
	}
}
