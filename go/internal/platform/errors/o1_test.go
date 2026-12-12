package errors

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

// O1 D: problems are English whatever Accept-Language says; a root body error has pointer "" (RFC 6901); a
// parameter error has no pointer; a role requirement is required_role, never required_permission.
func TestO_D_EnglishProblemPointersRole(t *testing.T) {
	for _, al := range []string{"vi", "en", ""} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/v1/x", nil)
		r.Header.Set("Accept-Language", al)
		Write(w, r, Validation(Field("", FieldInvalidFormat, "Send only one of ids, items or filter"), Param("q", FieldTooShort, "too short")))
		var p struct {
			Title  string           `json:"title"`
			Detail string           `json:"detail"`
			Errors []map[string]any `json:"errors"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		if p.Title != "Validation failed" || p.Detail != "2 invalid field(s)" {
			t.Fatalf("Accept-Language %q: %q / %q", al, p.Title, p.Detail)
		}
		if ptr, ok := p.Errors[0]["pointer"]; !ok || ptr != "" {
			t.Fatalf("root pointer: %v", p.Errors[0])
		}
		if _, ok := p.Errors[1]["pointer"]; ok || p.Errors[1]["parameter"] != "q" {
			t.Fatalf("parameter error: %v", p.Errors[1])
		}
	}
	w := httptest.NewRecorder()
	Write(w, httptest.NewRequest("GET", "/", nil), RoleRequired("super_admin"))
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	if w.Code != 403 || m["code"] != "permission_denied" || m["required_role"] != "super_admin" || m["required_permission"] != nil {
		t.Fatalf("RoleRequired: %d %v", w.Code, m)
	}
	for code, d := range catalog {
		if d.titleEN == "" {
			t.Errorf("code %s has no English title", code)
		}
	}
}
