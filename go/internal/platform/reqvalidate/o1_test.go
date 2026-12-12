package reqvalidate

import (
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/hieunyit/webkit/api"
)

// O1 B2 + C: against the real core spec, :reauthenticate takes password and recovery_code (what the handler reads),
// and a malformed path id is never a 422.
func TestO_B2_CoreSpecAgreesWithHandlers(t *testing.T) {
	v, err := New(api.CoreSpec, Enforce, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Method("POST", "/api/v1/auth/sessions/current:reauthenticate", v.Wrap("POST", "/api/v1/auth/sessions/current:reauthenticate", RouteOptions{}, echoHandler()))
	r.Method("GET", "/api/v1/users/{user_id}", v.Wrap("GET", "/api/v1/users/{user_id}", RouteOptions{}, echoHandler()))
	for _, body := range []string{`{"password":"secret"}`, `{"recovery_code":"abcd-efgh"}`, `{"code":"123456"}`} {
		if w, _ := do(r, "POST", "/api/v1/auth/sessions/current:reauthenticate", "application/json", body); w.Code != 299 {
			t.Fatalf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
	// The validator either answers 404 itself or leaves the id to the handler (which answers 404): never 422/400.
	if w, _ := do(r, "GET", "/api/v1/users/not-a-uuid", "", ""); w.Code != 404 && w.Code != 299 {
		t.Fatalf("malformed path id: %d %s", w.Code, w.Body.String())
	}
}
