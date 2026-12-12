package sso

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
)

// O1 B3: POST /sso-providers/{id}:test answers checks[].{name, status: ok|failed, detail?} (spec), never ok/message.
func TestO_B3_SsoTestShape(t *testing.T) {
	m, _, _, _, _ := setup(t, nil)
	rc := chi.NewRouteContext()
	rc.URLParams.Add("provider_id", "kc")
	r := httptest.NewRequest("POST", "/api/v1/sso-providers/kc:test", nil)
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
	w := httptest.NewRecorder()
	m.testProvider(w, r)
	var out struct {
		Checks []map[string]any `json:"checks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 || len(out.Checks) == 0 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	for _, c := range out.Checks {
		st := c["status"]
		if c["name"] == "" || (st != "ok" && st != "failed") || c["ok"] != nil || c["message"] != nil {
			t.Fatalf("check shape: %v", c)
		}
		if st == "ok" && c["detail"] != nil {
			t.Fatalf("ok check with detail: %v", c)
		}
	}
}
