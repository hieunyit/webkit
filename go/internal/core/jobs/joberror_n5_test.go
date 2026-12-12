package jobs

import (
	"encoding/json"
	"strings"
	"testing"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// TestN_9_JobErrorTypeIsAbsoluteURI: the Problem of a failed job (GET /jobs) has the same absolute `type` URI as an
// HTTP problem (spec: Problem.type format uri). schemathesis found "/errors/internal" (relative) in GET /jobs.
func TestN_9_JobErrorTypeIsAbsoluteURI(t *testing.T) {
	apierr.SetBaseURL("https://app.example.com/")
	t.Cleanup(func() { apierr.SetBaseURL("") })
	b, err := json.Marshal(JobRecord{Kind: "dataio.import", Error: json.RawMessage(`{"code":"internal","detail":"x"}`)})
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Error struct {
			Type string `json:"type"`
		} `json:"error"`
	}
	_ = json.Unmarshal(b, &v)
	if v.Error.Type != "https://app.example.com/errors/internal" || !strings.HasPrefix(v.Error.Type, "https://") {
		t.Fatalf("job error type = %q, want the absolute https://app.example.com/errors/internal", v.Error.Type)
	}
}
