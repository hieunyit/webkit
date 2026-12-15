package reqvalidate

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/hieunyit/webkit/api"
)

const testSpec = `
openapi: 3.1.0
info: {title: t, version: 1.0.0}
servers: [{url: /api/v1}]
paths:
  /things:
    get:
      parameters:
        - {name: page_size, in: query, schema: {type: integer, minimum: 1, maximum: 200}}
        - {name: state, in: query, schema: {type: string, enum: [on, off]}}
        - {name: If-Match, in: header, required: true, schema: {type: string}}
      responses: {'200': {description: ok}}
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name, kind]
              additionalProperties: false
              properties:
                name: {type: string, minLength: 1, maxLength: 5}
                kind: {type: string, enum: [a, b]}
                tags: {type: array, maxItems: 2, items: {type: string}}
                labels:
                  type: object
                  additionalProperties: {type: string}
                  propertyNames: {pattern: '^[a-z]+$'}
          multipart/form-data:
            schema: {type: object, required: [file], properties: {file: {type: string, format: binary}}}
      responses: {'201': {description: ok}}
  /things/{thing_id}:
    get:
      parameters:
        - {name: thing_id, in: path, required: true, schema: {type: string, pattern: '^[0-9a-f-]{36}$'}}
      responses: {'200': {description: ok}}
`

type problem struct {
	Status int    `json:"status"`
	Code   string `json:"code"`
	Errors []struct {
		Pointer, Parameter, Code, Message string
	} `json:"errors"`
}

// serve mounts the wrapped echo handler on a chi router like the app does (/api/v1 + route template).
func serve(t testing.TB, mode Mode, o RouteOptions) http.Handler {
	t.Helper()
	v, err := New([]byte(testSpec), mode, nil)
	if err != nil {
		t.Fatal(err)
	}
	echo := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.WriteHeader(299) // reached the handler; echoes the body it got
		_, _ = w.Write(b)
	})
	api := chi.NewRouter()
	for _, rt := range []struct{ m, p string }{{"GET", "/things"}, {"POST", "/things"}, {"GET", "/things/{id}"}, {"DELETE", "/things/{id}"}} {
		api.Method(rt.m, rt.p, v.Wrap(rt.m, "/api/v1"+rt.p, o, echo))
	}
	root := chi.NewRouter()
	root.Mount("/api/v1", api)
	return root
}

func do(h http.Handler, method, url, ctype, body string) (*httptest.ResponseRecorder, problem) {
	r := httptest.NewRequest(method, url, strings.NewReader(body))
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var p problem
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return w, p
}

func TestM_8_EnforceBodyPointers(t *testing.T) {
	h := serve(t, Enforce, RouteOptions{})
	w, p := do(h, "POST", "/api/v1/things", "application/json", `{"kind":"c","name":"toolong","x":1,"tags":["a","b","c"],"labels":{"Bad":"v"}}`)
	if w.Code != 422 || p.Code != "validation_failed" {
		t.Fatalf("want 422 validation_failed, got %d %s", w.Code, w.Body.String())
	}
	got := map[string]string{}
	for _, e := range p.Errors {
		got[e.Pointer] = e.Code
	}
	want := map[string]string{"/name": "too_long", "/kind": "not_in_enum", "/x": "unknown_field", "/tags": "out_of_range", "/labels/Bad": "invalid_format"}
	for ptr, code := range want {
		if got[ptr] != code {
			t.Errorf("%s: code %q, want %q (all: %v)", ptr, got[ptr], code, got)
		}
	}
	w, p = do(h, "POST", "/api/v1/things", "application/json", `{"kind":"a"}`)
	if w.Code != 422 || len(p.Errors) != 1 || p.Errors[0].Pointer != "/name" || p.Errors[0].Code != "required" {
		t.Fatalf("missing name: %d %s", w.Code, w.Body.String())
	}
	if p.Errors[0].Message == "" {
		t.Fatal("every violation carries a message")
	}
	// A valid body reaches the handler intact.
	w, _ = do(h, "POST", "/api/v1/things", "application/json", `{"name":"ok","kind":"a"}`)
	if w.Code != 299 || w.Body.String() != `{"name":"ok","kind":"a"}` {
		t.Fatalf("valid body: %d %q", w.Code, w.Body.String())
	}
}

func TestM_8_EnforceParams(t *testing.T) {
	h := serve(t, Enforce, RouteOptions{})
	w, p := do(h, "GET", "/api/v1/things?page_size=0&state=maybe", "", "")
	if w.Code != 422 {
		t.Fatalf("query: %d %s", w.Code, w.Body.String())
	}
	got := map[string]string{}
	for _, e := range p.Errors {
		got[e.Parameter] = e.Code
	}
	if got["page_size"] != "out_of_range" || got["state"] != "not_in_enum" {
		t.Fatalf("query errors: %v", got)
	}
	if _, ok := got["If-Match"]; ok {
		t.Fatal("header parameters are left to the handler (428 if_match_required)")
	}
	if w, _ := do(h, "GET", "/api/v1/things?page_size=10&state=on", "", ""); w.Code != 299 {
		t.Fatalf("valid query: %d", w.Code)
	}
	w, p = do(h, "GET", "/api/v1/things/not-a-uuid", "", "")
	if w.Code != 404 || p.Code != "not_found" { // O1: a malformed path id is 404, like the handlers answer
		t.Fatalf("path param (spec name, chi name differs): %d %s", w.Code, w.Body.String())
	}
}

// Requests the handler answers itself pass through: wrong media type (415), malformed JSON (400), missing body,
// multipart (body never read), undocumented operation, Batch routes' bodies.
func TestM_8_PassThrough(t *testing.T) {
	h := serve(t, Enforce, RouteOptions{})
	for _, c := range []struct{ name, ctype, body string }{
		{"text/plain", "text/plain", "hello"},
		{"malformed", "application/json", `{"name":`},
		{"no body", "", ""},
		{"multipart", "multipart/form-data; boundary=x", "--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a\"\r\n\r\nabc\r\n--x--\r\n"},
	} {
		w, _ := do(h, "POST", "/api/v1/things", c.ctype, c.body)
		if w.Code != 299 || w.Body.String() != c.body {
			t.Errorf("%s: %d %q (handler must get the untouched body)", c.name, w.Code, w.Body.String())
		}
	}
	if w, _ := do(h, "DELETE", "/api/v1/things/x", "", ""); w.Code != 299 {
		t.Errorf("undocumented operation: %d", w.Code)
	}
	if w, _ := do(serve(t, Enforce, RouteOptions{SkipBody: true}), "POST", "/api/v1/things", "application/json", `{"ids":[1]}`); w.Code != 299 {
		t.Errorf("SkipBody: %d", w.Code)
	}
	if w, _ := do(serve(t, Enforce, RouteOptions{Skip: true}), "GET", "/api/v1/things?page_size=0", "", ""); w.Code != 299 {
		t.Errorf("Skip (streaming): %d", w.Code)
	}
}

func TestM_8_Modes(t *testing.T) {
	bad := `{"kind":"zzz"}`
	if w, _ := do(serve(t, Log, RouteOptions{}), "POST", "/api/v1/things", "application/json", bad); w.Code != 299 || w.Body.String() != bad {
		t.Fatalf("log mode lets the request through: %d", w.Code)
	}
	if w, _ := do(serve(t, Off, RouteOptions{}), "POST", "/api/v1/things", "application/json", bad); w.Code != 299 {
		t.Fatalf("off: %d", w.Code)
	}
	for in, want := range map[string]Mode{"": Log, "OFF": Off, " enforce ": Enforce, "log": Log} {
		if m, err := ParseMode(in, Log); err != nil || m != want {
			t.Errorf("ParseMode(%q) = %q, %v", in, m, err)
		}
	}
	if _, err := ParseMode("strict", Log); err == nil {
		t.Error("unknown mode must fail")
	}
}

// The core spec loads and every documented core operation is indexed under its /api/v1 path.
func TestM_8_CoreSpecIndexed(t *testing.T) {
	v, err := New(api.CoreSpec, Enforce, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"POST /api/v1/users", "PATCH /api/v1/users/{id}", "GET /api/v1/audit-events"} {
		m, p, _ := strings.Cut(k, " ")
		if !v.Documented(m, p) {
			t.Errorf("%s not indexed", k)
		}
	}
}

// BenchmarkM_8_Overhead measures the cost the schema check adds per request on the core spec: a typical create
// body (POST /users) and a list query (GET /audit-events), against the same handler unwrapped. See docs/PERF.md.
func BenchmarkM_8_Overhead(b *testing.B) {
	v, err := New(api.CoreSpec, Enforce, nil)
	if err != nil {
		b.Fatal(err)
	}
	nop := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.Copy(io.Discard, r.Body) })
	body := []byte(`{"email":"an.nguyen@example.com","name":"Nguyễn Văn An","locale":"vi"}`)
	cases := []struct {
		name, method, tmpl, url string
		body                    []byte
	}{
		{"POST_users", "POST", "/users", "/api/v1/users", body},
		{"GET_audit_events", "GET", "/audit-events", "/api/v1/audit-events?page_size=50&result=success&action=user.login", nil},
	}
	for _, c := range cases {
		for _, wrapped := range []bool{false, true} {
			h := http.Handler(nop)
			if wrapped {
				h = v.Wrap(c.method, "/api/v1"+c.tmpl, RouteOptions{}, nop)
			}
			r := chi.NewRouter()
			r.Method(c.method, "/api/v1"+c.tmpl, h)
			name := c.name + "/baseline"
			if wrapped {
				name = c.name + "/validated"
			}
			b.Run(name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					req := httptest.NewRequest(c.method, c.url, bytes.NewReader(c.body))
					if c.body != nil {
						req.Header.Set("Content-Type", "application/json")
					}
					w := httptest.NewRecorder()
					r.ServeHTTP(w, req)
					if w.Code >= 400 {
						b.Fatalf("%d %s", w.Code, w.Body.String())
					}
				}
			})
		}
	}
}

// SSO-05: confirmLink for an account without local MFA sends only the password (the form leaves code empty or
// omits it); the schema must not reject it in enforce mode. The handler still requires a valid code when MFA exists.
func TestM_8_ConfirmLinkWithoutMFA(t *testing.T) {
	v, err := New(api.CoreSpec, Enforce, nil)
	if err != nil {
		t.Fatal(err)
	}
	reached := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	h := v.Wrap("POST", "/api/v1/auth/sessions/current:confirmLink", RouteOptions{}, reached)
	for _, body := range []string{`{"password":"pw"}`, `{"password":"pw","code":""}`, `{"password":"pw","code":"123456"}`} {
		r := httptest.NewRequest("POST", "/api/v1/auth/sessions/current:confirmLink", bytes.NewReader([]byte(body)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 299 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body.String())
		}
	}
}

func TestEmailFormatMatchesStrictDomainRule(t *testing.T) {
	v, err := New(api.CoreSpec, Enforce, nil)
	if err != nil {
		t.Fatal(err)
	}
	reached := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	h := v.Wrap("POST", "/api/v1/auth/sessions", RouteOptions{}, reached)
	for _, tc := range []struct {
		email string
		want  int
	}{
		{"admin@example.com", 299},
		{"admin@localhost", 422},
		{"not-an-email", 422},
	} {
		r := httptest.NewRequest("POST", "/api/v1/auth/sessions", bytes.NewReader([]byte(`{"email":"`+tc.email+`","password":"p"}`)))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("email %q: got %d, want %d (%s)", tc.email, w.Code, tc.want, w.Body.String())
		}
	}
}
