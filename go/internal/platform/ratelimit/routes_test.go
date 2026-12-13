package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/internal/platform/listrows"
	"github.com/hieunyit/webkit/go/module"
)

func TestPLT06_RouteRulesSearchAndClientErrors(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	h := RouteRules(NewMemoryLimiter(), nil)(ok)
	do := func(m, p string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(m, p, nil))
		return w.Code
	}
	for i := 0; i < 60; i++ {
		if c := do("GET", "/api/v1/search"); c != 200 {
			t.Fatalf("search %d: %d", i, c)
		}
	}
	if c := do("GET", "/api/v1/search"); c != 429 {
		t.Fatalf("search 61st = %d", c)
	}
	for i := 0; i < 30; i++ {
		do("POST", "/api/v1/client-errors")
	}
	if c := do("POST", "/api/v1/client-errors"); c != 204 {
		t.Fatalf("client-errors silent drop = %d", c)
	}
	for i := 0; i < 20; i++ {
		do("POST", "/api/v1/exports")
	}
	if c := do("POST", "/api/v1/exports"); c != 429 {
		t.Fatalf("exports 21st = %d", c)
	}
	for i := 0; i < 30; i++ {
		do("GET", "/api/v1/auth/sso/kc/authorize")
	}
	if c := do("GET", "/api/v1/auth/sso/kc/callback"); c != 429 {
		t.Fatalf("sso 31st = %d", c)
	}
}

func TestPLT06_BulkReadAlert(t *testing.T) {
	var alerts int
	h := BulkReadAlert(20000, nil, func(*http.Request, string, int) { alerts++ })(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		listrows.Report(r.Context(), 200)
	}))
	id := uuid.New()
	for i := 0; i < 101; i++ {
		r := httptest.NewRequest("GET", "/api/v1/users?page_size=200", nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: id}))
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if alerts != 1 {
		t.Fatalf("alerts = %d, want 1", alerts)
	}
	_ = time.Now
}

// TestR_2_DatasetsRateLimited (review R-M3): GET /datasets and POST /datasets/{id}:query share a per-actor limit of
// 60 per minute; another actor keeps its own budget.
func TestR_2_DatasetsRateLimited(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) })
	h := RouteRules(NewMemoryLimiter(), nil)(ok)
	a, b := uuid.New(), uuid.New()
	do := func(id uuid.UUID, m, p string) int {
		r := httptest.NewRequest(m, p, nil)
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: id}))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for i := 0; i < 30; i++ {
		if do(a, "GET", "/api/v1/datasets") != 200 || do(a, "POST", "/api/v1/datasets/core.jobs:query") != 200 {
			t.Fatalf("request %d refused", i)
		}
	}
	if c := do(a, "POST", "/api/v1/datasets/core.jobs:query"); c != 429 {
		t.Fatalf("61st dataset request = %d, want 429", c)
	}
	if c := do(b, "POST", "/api/v1/datasets/core.jobs:query"); c != 200 {
		t.Fatalf("another actor = %d", c)
	}
}
