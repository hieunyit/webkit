package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
)

func TestPLT06_MemoryRateLimitAndHeaders(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	lim := NewMemoryLimiter(func() time.Time { return now })
	rule := Rule{Scope: "api", Limit: 2, Window: time.Minute, KeyFn: func(*http.Request) string { return "u1" }}

	h := Middleware(lim, rule)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1st request allowed
	w1 := httptest.NewRecorder()
	h.ServeHTTP(w1, httptest.NewRequest("GET", "/api/v1/items", nil))
	if w1.Code != 200 || w1.Header().Get("RateLimit-Policy") != "2;w=60" || w1.Header().Get("RateLimit") == "" {
		t.Fatalf("req1: code=%d policy=%q rl=%q", w1.Code, w1.Header().Get("RateLimit-Policy"), w1.Header().Get("RateLimit"))
	}

	// 2nd request allowed
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, httptest.NewRequest("GET", "/api/v1/items", nil))
	if w2.Code != 200 {
		t.Fatalf("req2: %d", w2.Code)
	}

	// 3rd request -> 429 + Retry-After
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, httptest.NewRequest("GET", "/api/v1/items", nil))
	if w3.Code != 429 || w3.Header().Get("Retry-After") == "" {
		t.Fatalf("req3: code=%d retry=%q", w3.Code, w3.Header().Get("Retry-After"))
	}

	// Window resets after 61s
	now = now.Add(61 * time.Second)
	w4 := httptest.NewRecorder()
	h.ServeHTTP(w4, httptest.NewRequest("GET", "/api/v1/items", nil))
	if w4.Code != 200 {
		t.Fatalf("after reset: %d", w4.Code)
	}

	// SilentDrop (OPS-10 /client-errors) returns 204 instead of 429
	silentRule := Rule{Scope: "ce", Limit: 1, Window: time.Minute, KeyFn: func(*http.Request) string { return "s1" }, SilentDrop: true}
	hSilent := Middleware(lim, silentRule)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	wS1 := httptest.NewRecorder()
	hSilent.ServeHTTP(wS1, httptest.NewRequest("POST", "/client-errors", nil))
	wS2 := httptest.NewRecorder()
	hSilent.ServeHTTP(wS2, httptest.NewRequest("POST", "/client-errors", nil))
	if wS1.Code != 201 || wS2.Code != 204 {
		t.Fatalf("silent drop: first=%d second=%d", wS1.Code, wS2.Code)
	}
}

func TestPLT06_PGRateLimitIntegration(t *testing.T) {
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	lim := NewPGLimiter(pool, func() time.Time { return now })
	scope := "test_rl"
	key := uuid.NewString()
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.rate_limits WHERE scope = $1 AND key = $2`, scope, key)
	}()

	d1, err := lim.Allow(ctx, scope, key, 2, time.Minute)
	if err != nil || !d1.Allowed || d1.Remaining != 1 {
		t.Fatalf("d1: %+v %v", d1, err)
	}
	d2, err := lim.Allow(ctx, scope, key, 2, time.Minute)
	if err != nil || !d2.Allowed || d2.Remaining != 0 {
		t.Fatalf("d2: %+v %v", d2, err)
	}
	d3, err := lim.Allow(ctx, scope, key, 2, time.Minute)
	if err != nil || d3.Allowed || d3.RetryAfterSeconds < 1 {
		t.Fatalf("d3: %+v %v", d3, err)
	}

	// Advance past window -> resets cleanly
	now = now.Add(61 * time.Second)
	d4, err := lim.Allow(ctx, scope, key, 2, time.Minute)
	if err != nil || !d4.Allowed || d4.Remaining != 1 {
		t.Fatalf("d4 after window: %+v %v", d4, err)
	}
}
