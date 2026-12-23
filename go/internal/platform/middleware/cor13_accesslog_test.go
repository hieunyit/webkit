package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// COR-13: the access log and the panic log never carry the presigned token of /api/v1/files/{token}; the route
// pattern is logged instead and other paths are unchanged.
func TestCOR13_AccessLogRedactsPresignedToken(t *testing.T) {
	const tok = "eyJvIjoiYWJjIn0.c2lnbmF0dXJl"
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	r := chi.NewRouter()
	r.Use(AccessLog(log), Recover(log))
	r.Get("/api/v1/files/{token}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) })
	r.Get("/api/v1/items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })

	for _, p := range []string{"/api/v1/files/" + tok, "/API/V1/FILES/" + tok} {
		buf.Reset()
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, p, nil))
		if got := buf.String(); strings.Contains(got, tok) || !strings.Contains(got, "[redacted]") {
			t.Fatalf("%s: token in the log: %q", p, got)
		}
	}
	buf.Reset()
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/files/"+tok, nil))
	if !strings.Contains(buf.String(), "route=/api/v1/files/{token}") {
		t.Errorf("route pattern missing: %q", buf.String())
	}

	buf.Reset()
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/items/42", nil))
	if !strings.Contains(buf.String(), "path=/api/v1/items/42") {
		t.Errorf("other paths must be unchanged: %q", buf.String())
	}

	// Recover logs the path too: a panic under a files-like path keeps the token out.
	r2 := chi.NewRouter()
	r2.Use(Recover(log))
	r2.Get("/api/v1/files/{token}", func(http.ResponseWriter, *http.Request) { panic("boom") })
	buf.Reset()
	r2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/files/"+tok, nil))
	if got := buf.String(); !strings.Contains(got, "http panic recovered") || strings.Contains(got, tok) {
		t.Fatalf("panic log: %q", got)
	}
}

// COR-13: the instance of a problem answered under /api/v1/files/ does not echo the token either.
func TestCOR13_ProblemInstanceRedacted(t *testing.T) {
	const tok = "eyJvIjoiYWJjIn0.c2lnbmF0dXJl"
	w := httptest.NewRecorder()
	apierr.Write(w, httptest.NewRequest(http.MethodGet, "/api/v1/files/"+tok, nil), apierr.NotFound())
	if b := w.Body.String(); strings.Contains(b, tok) || !strings.Contains(b, `"instance":"/api/v1/files/[redacted]"`) {
		t.Fatalf("problem body: %s", b)
	}
	w = httptest.NewRecorder()
	apierr.Write(w, httptest.NewRequest(http.MethodGet, "/api/v1/items/42", nil), apierr.NotFound())
	if !strings.Contains(w.Body.String(), `"instance":"/api/v1/items/42"`) {
		t.Fatalf("other instance changed: %s", w.Body.String())
	}
}
