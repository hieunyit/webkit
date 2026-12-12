// Package contract validates every HTTP exchange of a test against the OpenAPI documents (runtime contract test).
// Add Middleware(t, ...) as the OUTERMOST app middleware of a test app: each request/response that matches a documented
// operation is checked with kin-openapi, and any mismatch fails the test. Paths not in any document (healthz, metrics,
// scim, static files) are skipped.
//
// Request violations are reported only when the server accepted the request (status < 400): tests that send bad input
// on purpose get their 4xx without noise. Responses are always checked, including problem+json error bodies.
package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/hieunyit/webkit/api"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

type doc struct {
	router  routers.Router   // strict: request validation (unknown fields are rejected, spec 6)
	lenient routers.Router   // response validation: unknown response fields are allowed (spec 6: clients ignore them)
	problem *openapi3.Schema // components.schemas.Problem: any undeclared 4xx/5xx must still be one
}

var (
	mu          sync.Mutex
	cache       = map[string]*doc{}
	coreProblem *openapi3.Schema // components.schemas.Problem of the core document
)

// load reads a spec from bytes (path "") or from a file; files may reference the core document (external refs).
func load(spec []byte, path string) (*doc, error) {
	key := fmt.Sprintf("%s|%d:%x", path, len(spec), spec[:min(len(spec), 64)])
	mu.Lock()
	defer mu.Unlock()
	if d, ok := cache[key]; ok {
		return d, nil
	}
	read := func() (*openapi3.T, error) {
		l := openapi3.NewLoader()
		l.IsExternalRefsAllowed = true
		if path != "" {
			return l.LoadFromFile(path)
		}
		return l.LoadFromData(spec)
	}
	s, err := read()
	if err != nil {
		return nil, err
	}
	r, err := gorillamux.NewRouter(s)
	if err != nil {
		return nil, err
	}
	ls, err := read()
	if err != nil {
		return nil, err
	}
	allowExtraProperties(ls)
	lr, err := gorillamux.NewRouter(ls)
	if err != nil {
		return nil, err
	}
	d := &doc{router: r, lenient: lr}
	if ref := s.Components.Schemas["Problem"]; ref != nil {
		d.problem = ref.Value
	} else if coreProblem != nil { // a module document usually $refs the core one
		d.problem = coreProblem
	}
	if path == "" && d.problem != nil {
		coreProblem = d.problem
	}
	cache[key] = d
	return d, nil
}

// Middleware returns an http middleware validating against api.CoreSpec plus any module spec files (paths relative to the
// test's package directory, e.g. "api/inventory.openapi.yaml").
func Middleware(t testing.TB, moduleSpecFiles ...string) func(http.Handler) http.Handler {
	t.Helper()
	core, err := load(api.CoreSpec, "")
	if err != nil {
		t.Fatalf("contract: load core spec: %v", err)
	}
	docs := []*doc{core}
	for _, f := range moduleSpecFiles {
		abs, err := filepath.Abs(f)
		if err != nil {
			t.Fatalf("contract: %v", err)
		}
		d, err := load(nil, abs)
		if err != nil {
			t.Fatalf("contract: load %s: %v", f, err)
		}
		docs = append(docs, d)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var reqBody []byte
			if r.Body != nil && r.Body != http.NoBody {
				reqBody, _ = io.ReadAll(r.Body)
				_ = r.Body.Close()
				r.Body = io.NopCloser(bytes.NewReader(reqBody))
			}
			if apierr.RequestID(r.Context()) == "" { // the real chain sets it; test apps often skip that middleware
				r = r.WithContext(apierr.WithRequestID(r.Context(), uuid.NewString()))
			}
			rec := &recorder{ResponseWriter: w, status: 200}
			next.ServeHTTP(rec, r)
			check(t, docs, r, reqBody, rec)
		})
	}
}

func check(t testing.TB, docs []*doc, r *http.Request, reqBody []byte, rec *recorder) {
	t.Helper()
	vr := r.Clone(r.Context())
	vr.Body = io.NopCloser(bytes.NewReader(reqBody))
	for _, d := range docs {
		route, params, err := d.router.FindRoute(vr)
		if err != nil {
			continue
		}
		lroute, lparams, err := d.lenient.FindRoute(vr)
		if err != nil {
			continue
		}
		in := &openapi3filter.RequestValidationInput{
			Request: vr, PathParams: params, Route: route,
			Options: &openapi3filter.Options{AuthenticationFunc: func(context.Context, *openapi3filter.AuthenticationInput) error { return nil }},
		}
		id := r.Method + " " + r.URL.Path
		if err := openapi3filter.ValidateRequest(context.Background(), in); err != nil && rec.status < 400 {
			t.Errorf("contract: request %s violates spec: %s", id, short(err))
		}
		lin := &openapi3filter.RequestValidationInput{Request: vr, PathParams: lparams, Route: lroute}
		out := &openapi3filter.ResponseValidationInput{
			RequestValidationInput: lin, Status: rec.status, Header: rec.Header(),
			Body:    io.NopCloser(bytes.NewReader(rec.body.Bytes())),
			Options: &openapi3filter.Options{IncludeResponseStatus: true},
		}
		if err := openapi3filter.ValidateResponse(context.Background(), out); err != nil && !undeclaredProblem(d, rec, err) {
			t.Errorf("contract: response %d of %s violates spec: %s\nbody: %s", rec.status, id, short(err), trunc(rec.body.String()))
		}
		return
	}
}

func short(err error) string {
	s := err.Error()
	if len(s) > 1200 {
		s = s[:1200] + "..."
	}
	return strings.ReplaceAll(s, "\n", " | ")
}

func trunc(s string) string {
	if len(s) > 400 {
		return s[:400] + "..."
	}
	return s
}

type recorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	body        bytes.Buffer
}

func (r *recorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.status, r.wroteHeader = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	r.wroteHeader = true
	r.body.Write(b)
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// undeclaredProblem accepts a 4xx/5xx the operation does not list when it is a well-formed application/problem+json
// (RFC 9457): the spec documents the common error statuses once, not per operation.
func undeclaredProblem(d *doc, rec *recorder, err error) bool {
	var re *openapi3filter.ResponseError
	if !errors.As(err, &re) || re.Reason != "status is not supported" || rec.status < 400 || d.problem == nil {
		return false
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") {
		return false
	}
	var v any
	if json.Unmarshal(rec.body.Bytes(), &v) != nil {
		return false
	}
	return d.problem.VisitJSON(v, openapi3.MultiErrors()) == nil
}

// allowExtraProperties lifts `additionalProperties: false` in every schema of the (response-side) copy: spec 6 lets the
// server add response fields without a version bump, so only missing, mistyped or out-of-enum fields are violations.
func allowExtraProperties(doc *openapi3.T) {
	seen := map[*openapi3.Schema]bool{}
	var walk func(r *openapi3.SchemaRef)
	walk = func(r *openapi3.SchemaRef) {
		if r == nil || r.Value == nil || seen[r.Value] {
			return
		}
		sc := r.Value
		seen[sc] = true
		if sc.AdditionalProperties.Has != nil && !*sc.AdditionalProperties.Has {
			sc.AdditionalProperties.Has = nil
		}
		walk(sc.AdditionalProperties.Schema)
		walk(sc.Items)
		walk(sc.Not)
		if len(sc.OneOf) > 0 && len(sc.AnyOf) == 0 { // with extra fields allowed, alternatives overlap: any one matching is enough
			sc.AnyOf, sc.OneOf = sc.OneOf, nil
		}
		for _, g := range [][]*openapi3.SchemaRef{sc.AllOf, sc.AnyOf, sc.OneOf} {
			for _, x := range g {
				walk(x)
			}
		}
		for _, x := range sc.Properties {
			walk(x)
		}
	}
	for _, r := range doc.Components.Schemas {
		walk(r)
	}
	for _, pi := range doc.Paths.Map() {
		for _, op := range pi.Operations() {
			for _, resp := range op.Responses.Map() {
				if resp.Value == nil {
					continue
				}
				for _, mt := range resp.Value.Content {
					walk(mt.Schema)
				}
			}
		}
	}
	for _, resp := range doc.Components.Responses {
		if resp.Value == nil {
			continue
		}
		for _, mt := range resp.Value.Content {
			walk(mt.Schema)
		}
	}
}
