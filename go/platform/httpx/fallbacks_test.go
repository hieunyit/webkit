package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// API-404/405/422: unknown route, wrong method and unknown body field are problem+json with catalog codes.
func TestAPI_RouterFallbacksAndDecode(t *testing.T) {
	mux := chi.NewRouter()
	SetRouterFallbacks(mux)
	mux.Get("/things", func(w http.ResponseWriter, r *http.Request) {})
	mux.Post("/things", func(w http.ResponseWriter, r *http.Request) {})

	cases := []struct {
		name, method, path, body string
		status                   int
		code, allow              string
	}{
		{"404 unknown route", "GET", "/nope", "", 404, "not_found", ""},
		{"405 wrong method with Allow", "DELETE", "/things", "", 405, "method_not_allowed", "GET, POST"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
			if w.Code != c.status {
				t.Fatalf("status %d want %d", w.Code, c.status)
			}
			if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
				t.Fatalf("content-type %q", ct)
			}
			var p struct{ Code string }
			_ = json.Unmarshal(w.Body.Bytes(), &p)
			if p.Code != c.code {
				t.Fatalf("code %q want %q", p.Code, c.code)
			}
			if c.allow != "" && w.Header().Get("Allow") != c.allow {
				t.Fatalf("Allow %q want %q", w.Header().Get("Allow"), c.allow)
			}
		})
	}

	// 422 unknown_field and 400 for syntax errors via MapJSONError.
	var dst struct {
		Name string `json:"name"`
	}
	for _, c := range []struct {
		body   string
		status int
	}{{`{"name":"a","x":1}`, 422}, {`{"name":`, 400}, {`{"name":1}`, 400}} {
		r := httptest.NewRequest("POST", "/things", strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		err := Decode(r, &dst)
		w := httptest.NewRecorder()
		Fail(w, r, err)
		if w.Code != c.status {
			t.Fatalf("body %s: status %d want %d", c.body, w.Code, c.status)
		}
	}
}
