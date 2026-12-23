package middleware_test

// PRF-08: allocation baseline of the HTTP chain in front of every request (no DB, no Redis). Compared with
// tools/perf/bench/baseline.txt by tools/perf/benchcmp.sh; see docs/PERF.md "Gate microbench".

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
)

func benchLogger() *slog.Logger { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }

// benchServe runs GET /api/v1/users through mws, a chi router and a stub handler, and checks the status.
func benchServe(b *testing.B, want int, h http.HandlerFunc, mws ...func(http.Handler) http.Handler) {
	b.Helper()
	r := chi.NewRouter()
	r.Use(mws...)
	r.Get("/api/v1/users", h)
	b.ReportAllocs()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users?page_size=50", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			b.Fatalf("status %d, want %d", w.Code, want)
		}
	}
}

// benchChain is the pre-auth chain of the server plus the per-pod API rate limit (memory backend).
func benchChain() []func(http.Handler) http.Handler {
	ipFn := func(r *http.Request) string { return middleware.ClientIPFrom(r.Context()) }
	mws := middleware.StandardPreAuth(middleware.StandardPreAuthOptions{
		ServiceName:     "bench",
		BaseURL:         "https://app.example.com",
		Logger:          benchLogger(),
		Metrics:         metrics.New(),
		SecurityHeaders: middleware.SecurityHeadersOptions{EnableHSTS: true, NoStoreDefault: true},
		JSONMaxBytes:    1 << 20,
		RequestTimeout:  time.Minute,
	})
	return append(mws, ratelimit.Middleware(ratelimit.NewMemoryLimiter(), ratelimit.RegularAPIRule(1<<30, ipFn)))
}

func benchOK(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]any{"items": []any{}})
}

func BenchmarkChain_GetUsers(b *testing.B) { benchServe(b, http.StatusOK, benchOK, benchChain()...) }

func BenchmarkChain_Unauthenticated(b *testing.B) {
	benchServe(b, http.StatusUnauthorized, func(w http.ResponseWriter, r *http.Request) {
		apierr.Write(w, r, apierr.Unauthenticated())
	}, benchChain()...)
}

// The single-middleware cases include the same request, recorder and router, so BenchmarkChain_Bare is their floor.
func BenchmarkChain_Bare(b *testing.B) { benchServe(b, http.StatusOK, benchOK) }

func BenchmarkSecurityHeaders(b *testing.B) {
	benchServe(b, http.StatusOK, benchOK, middleware.SecurityHeaders(middleware.SecurityHeadersOptions{EnableHSTS: true}))
}

func BenchmarkAccessLog(b *testing.B) {
	benchServe(b, http.StatusOK, benchOK, middleware.AccessLog(benchLogger()))
}
