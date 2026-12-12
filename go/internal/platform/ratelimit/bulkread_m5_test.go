package ratelimit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/internal/platform/csvlist"
	"github.com/hieunyit/webkit/go/internal/platform/listrows"
	"github.com/hieunyit/webkit/go/module"
)

// bulkTotal runs one list GET through BulkReadAlert (limit 0, so any counted row fires the alert) and returns the
// total the alert saw, i.e. the rows counted (0 when it did not fire).
func bulkTotal(t *testing.T, h http.Handler, path string) int {
	t.Helper()
	counted := 0
	chain := BulkReadAlert(0, nil, func(_ *http.Request, _ string, n int) { counted = n })(h)
	r := httptest.NewRequest("GET", path, nil)
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
	chain.ServeHTTP(httptest.NewRecorder(), r)
	return counted
}

// TestM_5_BulkReadCountsReportedRows: a ServeList-style handler reports 3 rows for page_size=200: 3 are counted.
func TestM_5_BulkReadCountsReportedRows(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		listrows.Report(r.Context(), 3)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{},{},{},{},{}]}`)) // the report wins over the body
	})
	if n := bulkTotal(t, h, "/api/v1/users?page_size=200"); n != 3 {
		t.Fatalf("counted %d, want 3", n)
	}
}

// TestM_5_BulkReadCountsBodyItems: a hand-rolled list handler (no report) is counted by its "items" length; error
// responses and non-list JSON count nothing.
func TestM_5_BulkReadCountsBodyItems(t *testing.T) {
	items := func(n int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": make([]struct{}, n), "next_page_token": ""})
		})
	}
	if n := bulkTotal(t, items(7), "/api/v1/audit-events?page_size=200"); n != 7 {
		t.Fatalf("counted %d, want 7", n)
	}
	var fired bool
	for _, h := range []http.Handler{
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"items":[1,2,3]}`))
		}),
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"x"}`))
		}),
	} {
		chain := BulkReadAlert(0, nil, func(*http.Request, string, int) { fired = true })(h)
		r := httptest.NewRequest("GET", "/api/v1/me?page_size=200", nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
		chain.ServeHTTP(httptest.NewRecorder(), r)
	}
	if fired {
		t.Fatal("errors and non-list bodies must count 0 rows")
	}
}

// TestM_5_BulkReadSmallPagesDoNotAlert: 101 page_size=200 reads that return 10 rows each (1,010 rows) stay under
// 20,000; the old page_size counting fired here.
func TestM_5_BulkReadSmallPagesDoNotAlert(t *testing.T) {
	alerts := 0
	h := BulkReadAlert(BulkReadLimit, nil, func(*http.Request, string, int) { alerts++ })(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		listrows.Report(r.Context(), 10)
	}))
	id := uuid.New()
	for i := 0; i < 101; i++ {
		r := httptest.NewRequest("GET", "/api/v1/users?page_size=200", nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: id}))
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if alerts != 0 {
		t.Fatalf("alerts = %d, want 0", alerts)
	}
}

// TestM_5_BulkReadCountsCSVPages: Accept: text/csv (csvlist, outside BulkReadAlert as in serve.go) re-enters the
// chain page by page; every page's real rows are counted: 200 + 50 = 250 (limit 249: only the second page fires).
func TestM_5_BulkReadCountsCSVPages(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, next := 200, "p2"
		if r.URL.Query().Get("page_token") == "p2" {
			n, next = 50, ""
		}
		items := make([]map[string]string, n)
		for i := range items {
			items[i] = map[string]string{"id": "x"}
		}
		listrows.Report(r.Context(), n)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "next_page_token": next})
	})
	csv := func(next http.Handler) http.Handler {
		return csvlist.Middleware(csvlist.Options{Routes: []csvlist.Route{{Path: "/users"}}})(next)
	}
	var counted int
	chain := csv(BulkReadAlert(249, nil, func(_ *http.Request, _ string, n int) { counted = n })(h))
	r := httptest.NewRequest("GET", "/api/v1/users", nil)
	r.Header.Set("Accept", "text/csv")
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
	w := httptest.NewRecorder()
	chain.ServeHTTP(w, r)
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") {
		t.Fatalf("csv status %d %q: %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if counted != 250 {
		t.Fatalf("counted %d, want 250", counted)
	}
}
