package jobs

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSECREV_H2_JobPayloadRedacted(t *testing.T) {
	j := JobRecord{Kind: "notify.send_email", Payload: json.RawMessage(`{"data":{"link":"https://x?token=SECRET"}}`)}
	b, _ := json.Marshal(j)
	if strings.Contains(string(b), "SECRET") {
		t.Fatalf("payload leaked: %s", b)
	}
	j2 := JobRecord{Kind: "dataio.import", Payload: json.RawMessage(`{"a":1}`)}
	b2, _ := json.Marshal(j2)
	if !strings.Contains(string(b2), `"a":1`) {
		t.Fatalf("other kinds must keep payload: %s", b2)
	}
}
