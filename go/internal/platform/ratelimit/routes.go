package ratelimit

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/listrows"
	"github.com/hieunyit/webkit/go/module"
)

// RouteRules applies the per-route rules of spec section 7 (search, imports/exports, client-errors, SSO authorize and
// callback) and of the dataset registry (R2) by method and path (path relative to /api/v1). SCIM (per token) and
// back-channel logout are enforced in the sso module because they key on the SCIM token and need the IdP CIDR check first.
func RouteRules(limiter Limiter, ipFn func(*http.Request) string) func(http.Handler) http.Handler {
	search := Middleware(limiter, SearchRule(ipFn))
	dataio := Middleware(limiter, ImportExportRule(ipFn))
	clientErrors := Middleware(limiter, ClientErrorsRule(ipFn))
	ssoAuth := Middleware(limiter, SSOAuthRule(ipFn))
	datasets := Middleware(limiter, DatasetsRule(ipFn))
	return func(next http.Handler) http.Handler {
		s, d, c, a, ds := search(next), dataio(next), clientErrors(next), ssoAuth(next), datasets(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := strings.TrimPrefix(r.URL.Path, "/api/v1")
			switch {
			case r.Method == http.MethodGet && p == "/search":
				s.ServeHTTP(w, r)
			case r.Method == http.MethodPost && (p == "/imports" || p == "/exports"):
				d.ServeHTTP(w, r)
			case (r.Method == http.MethodGet && (p == "/datasets" || p == "/reports/datasets" ||
				(strings.HasPrefix(p, "/reports/") && strings.HasSuffix(p, "/results") && strings.Count(p, "/") == 3))) ||
				(r.Method == http.MethodPost && (p == "/reports:preview" || (strings.HasPrefix(p, "/datasets/") && strings.HasSuffix(p, ":query")))):
				ds.ServeHTTP(w, r) // R2 (R-M3)
			case r.Method == http.MethodPost && p == "/client-errors":
				c.ServeHTTP(w, r)
			case r.Method == http.MethodGet && strings.HasPrefix(p, "/auth/sso/") && (strings.HasSuffix(p, "/authorize") || strings.HasSuffix(p, "/callback")):
				a.ServeHTTP(w, r)
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}

// BulkReadLimit is the hourly per-actor list-read volume that raises a security alert (spec section 7).
const BulkReadLimit = 20000

// BulkReadScope is the Counter scope of BulkReadAlert (core.rate_limits.scope with the postgres store).
const BulkReadScope = "bulk_read"

// BulkReadAlert counts the rows each actor's list reads (GET on collection endpoints) actually returned over a
// rolling hour and calls alert once per actor per hour when the total exceeds limit (PLT-06/A64). It counts per
// replica (in memory); BulkReadAlertCounter counts in a shared store.
//
// The count comes, in order of preference, from listrows.Report (pagination.ServeList and WriteSlice report
// len(items)), else from the length of the top-level "items" array of a 200 JSON response (hand-rolled list
// handlers), else, when that body is larger than the capture cap, from the requested page_size. Responses other than
// 200 and bodies without "items" count 0. Accept: text/csv lists (csvlist) re-enter the chain page by page, so each
// page is counted here as it is read.
func BulkReadAlert(limit int, now func() time.Time, alert func(r *http.Request, actor string, total int)) func(http.Handler) http.Handler {
	return BulkReadAlertCounter(NewMemoryLimiter(now), limit, alert)
}

// CounterOf returns l as a Counter, nil when it is not one (BulkReadAlertCounter then counts per replica).
func CounterOf(l Limiter) Counter {
	c, _ := l.(Counter)
	return c
}

// BulkReadAlertCounter is BulkReadAlert counting through c (A65, COMPLIANCE v5 gap #4): with the PGLimiter (or any
// Counter backed by core.rate_limits) the 20,000 rows/hour are counted across every replica, scope BulkReadScope,
// key "<subject_type>:<id>", each list read adding the rows it returned. alert fires on the read whose add moves the
// total over limit, i.e. once per actor per window cluster-wide. An error of c skips the count of that read (the
// caller wraps c with its own fallback, see webkit's lazyPGLimiter); nil c counts per replica.
func BulkReadAlertCounter(c Counter, limit int, alert func(r *http.Request, actor string, total int)) func(http.Handler) http.Handler {
	if c == nil {
		c = NewMemoryLimiter()
	}
	return bulkReadMiddleware(func(r *http.Request, key string, n int) {
		total, err := c.Add(r.Context(), BulkReadScope, key, n, time.Hour)
		if err != nil {
			return
		}
		if total > limit && total-n <= limit && alert != nil {
			alert(r, key, total)
		}
	})
}

// bulkReadMiddleware counts the rows each list GET of an actor returned (see BulkReadAlert) and hands them to record
// with the actor key "<subject_type>:<id>"; reads that returned no row are not recorded.
func bulkReadMiddleware(record func(r *http.Request, key string, n int)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				next.ServeHTTP(w, r)
				return
			}
			act, ok := module.ActorFrom(r.Context())
			if !ok || !r.URL.Query().Has("page_size") && !isList(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			ctx, sink := listrows.With(r.Context())
			r = r.WithContext(ctx)
			rw := &rowWriter{ResponseWriter: w, sink: sink}
			next.ServeHTTP(rw, r)
			if n := rw.rows(r); n > 0 {
				record(r, act.SubjectType+":"+act.ID.String(), n)
			}
		})
	}
}

// rowCaptureMax caps the list body BulkReadAlert keeps to count "items" when the handler did not report its rows.
const rowCaptureMax = 4 << 20

// rowWriter records the status and, unless the handler already reported its rows, a copy of the body (up to
// rowCaptureMax) so BulkReadAlert can count the returned items.
type rowWriter struct {
	http.ResponseWriter
	sink     *listrows.Sink
	status   int
	buf      bytes.Buffer
	overflow bool
}

func (w *rowWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *rowWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if _, reported := w.sink.Rows(); !reported && !w.overflow && w.status == http.StatusOK {
		if w.buf.Len()+len(p) > rowCaptureMax {
			w.overflow = true
			w.buf = bytes.Buffer{}
		} else {
			w.buf.Write(p)
		}
	}
	return w.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the underlying writer (Flush, deadlines).
func (w *rowWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush forwards to the underlying writer when it supports it.
func (w *rowWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// rows is the number of rows the response returned (see BulkReadAlert for the order of sources).
func (w *rowWriter) rows(r *http.Request) int {
	if n, ok := w.sink.Rows(); ok {
		return n
	}
	if w.status != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "json") {
		return 0
	}
	if w.overflow {
		if v, err := strconv.Atoi(r.URL.Query().Get("page_size")); err == nil && v > 0 {
			return v
		}
		return 50
	}
	var body struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(w.buf.Bytes(), &body); err != nil {
		return 0
	}
	return len(body.Items)
}

// isList reports whether the path looks like a collection (no trailing id segment is checked cheaply: even
// segment count after /api/v1 means a collection such as /users or /users/{id}/groups).
func isList(path string) bool {
	segs := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/v1"), "/"), "/")
	return len(segs)%2 == 1
}
