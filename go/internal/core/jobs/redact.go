package jobs

import (
	"context"
	"encoding/json"

	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// redactedKinds never expose their payload through the API (SECREV-H2): email jobs carry (sealed) one-time links.
var redactedKinds = map[string]bool{"notify.send_email": true}

// MarshalJSON renders the spec Job: progress is {total, processed} (queue progress is a 0..100 percentage, so total is
// 100) and error a Problem built from the stored last error; operational extras (attempt, run_at, ...) stay. It also
// hides the payload of sensitive job kinds from GET /jobs and GET /jobs/{id} (SECREV-H2).
func (j JobRecord) MarshalJSON() ([]byte, error) {
	type plain JobRecord
	p := plain(j)
	if redactedKinds[p.Kind] && len(p.Payload) > 0 {
		p.Payload = json.RawMessage(`{"redacted":true}`)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	m["module"], _ = json.Marshal(j.Module)                                                //nolint:errcheck // strings, ints and maps of them cannot fail to marshal
	m["progress"], _ = json.Marshal(map[string]int{"total": 100, "processed": j.Progress}) //nolint:errcheck // strings, ints and maps of them cannot fail to marshal
	delete(m, "error")
	if len(j.Error) > 0 && string(j.Error) != "null" {
		e := besteffort.Decode[struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		}](context.Background(), "job.last_error", j.Error, "job_id", j.ID.String())
		if e.Code == "" {
			e.Code = "internal"
		}
		m["error"], _ = json.Marshal(map[string]any{"type": apierr.TypeURI(e.Code), "title": "Job failed", "status": 500, "code": e.Code, "detail": e.Detail, "request_id": ""}) //nolint:errcheck // strings, ints and maps of them cannot fail to marshal
	}
	return json.Marshal(m)
}
