package reqvalidate

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

const n3Spec = `
openapi: 3.1.0
info: {title: t, version: 1.0.0}
servers: [{url: /api/v1}]
paths:
  /gadgets:
    post:
      operationId: createGadget
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              additionalProperties: false
              required: [name]
              properties:
                id: {type: string, readOnly: true}
                name: {type: string, maxLength: 5}
                kind: {type: string, enum: [a, b]}
      responses: {'201': {description: ok}}
  /old-gadgets:
    get:
      operationId: listOldGadgets
      deprecated: true
      x-deprecated-at: '2026-12-01'
      x-sunset: '2027-06-30'
      x-replaced-by: listGadgetsV2
      responses: {'200': {description: ok}}
  /gadgets-v2:
    get:
      operationId: listGadgetsV2
      responses: {'200': {description: ok}}
`

func n3serve(t *testing.T, mode Mode) *chi.Mux {
	t.Helper()
	v, err := New([]byte(n3Spec), mode, nil)
	if err != nil {
		t.Fatal(err)
	}
	api := chi.NewRouter()
	api.Method("POST", "/gadgets", v.Wrap("POST", "/api/v1/gadgets", RouteOptions{}, echoHandler()))
	root := chi.NewRouter()
	root.Mount("/api/v1", api)
	return root
}

// #3: log mode (production default) still refuses fields a client may never send; other violations pass.
func TestN_3_LogModeRefusesReadOnlyAndUnknown(t *testing.T) {
	h := n3serve(t, Log)
	for _, body := range []string{`{"name":"ok","x":1}`, `{"name":"ok","id":"abc"}`} {
		w, p := do(h, "POST", "/api/v1/gadgets", "application/json", body)
		if w.Code != 422 || p.Code != "validation_failed" {
			t.Fatalf("%s: log mode must refuse with 422, got %d %s", body, w.Code, w.Body.String())
		}
		code := p.Errors[0].Code
		if code != "unknown_field" && code != "read_only_field" {
			t.Fatalf("%s: code %q", body, code)
		}
	}
	// a bound violation is only logged in log mode
	if w, _ := do(h, "POST", "/api/v1/gadgets", "application/json", `{"name":"toolong","kind":"z"}`); w.Code != 299 {
		t.Fatalf("log mode passes other violations: %d %s", w.Code, w.Body.String())
	}
	// off stays off
	if w, _ := do(n3serve(t, Off), "POST", "/api/v1/gadgets", "application/json", `{"name":"ok","x":1}`); w.Code != 299 {
		t.Fatalf("off: %d", w.Code)
	}
}

// #13 A26/A35 (user decision, DECISIONS N3): field messages are English only, whatever Accept-Language says.
func TestN_13_MessagesEnglishOnly(t *testing.T) {
	h := n3serve(t, Enforce)
	for _, lang := range []string{"", "vi", "en-US,en;q=0.9"} {
		r := httptest.NewRequest("POST", "/api/v1/gadgets", strings.NewReader(`{"name":"toolong","kind":"z","x":1}`))
		r.Header.Set("Content-Type", "application/json")
		if lang != "" {
			r.Header.Set("Accept-Language", lang)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		_, p := decode(w)
		got := map[string]string{}
		for _, e := range p.Errors {
			got[e.Pointer] = e.Message
		}
		want := map[string]string{"/name": "At most 5 characters", "/kind": "Value must be one of: a, b", "/x": "Unsupported field"}
		for ptr, m := range want {
			if got[ptr] != m {
				t.Errorf("%q %s: %q, want %q", lang, ptr, got[ptr], m)
			}
		}
	}
}

// #7: operations are indexed in every mode with their deprecation metadata; x-replaced-by resolves an operationId.
func TestN_7_OperationMeta(t *testing.T) {
	for _, mode := range []Mode{Off, Log, Enforce} {
		v, err := New([]byte(n3Spec), mode, nil)
		if err != nil {
			t.Fatal(err)
		}
		m, ok := v.Operation("GET", "/api/v1/old-gadgets")
		if !ok || !m.Deprecated || m.OperationID != "listOldGadgets" || m.Key != "GET /old-gadgets" {
			t.Fatalf("%s: %+v %v", mode, m, ok)
		}
		if !m.Sunset.Equal(time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC)) || !m.DeprecatedAt.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("dates: %+v", m)
		}
		if m.ReplacedBy != "/api/v1/gadgets-v2" {
			t.Fatalf("replaced by: %q", m.ReplacedBy)
		}
		if m, _ := v.Operation("POST", "/api/v1/gadgets"); m.Deprecated || !m.Sunset.IsZero() {
			t.Fatalf("not deprecated: %+v", m)
		}
	}
	if _, ok := (*Validator)(nil).Operation("GET", "/x"); ok {
		t.Fatal("nil validator")
	}
}

func echoHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.WriteHeader(299)
		_, _ = w.Write(b)
	})
}

func decode(w *httptest.ResponseRecorder) (*httptest.ResponseRecorder, problem) {
	var p problem
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return w, p
}
