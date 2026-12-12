package webkit

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestM_5_RateLimitStoreDefault: unset limits.rate_limit_store is postgres in production and memory elsewhere; an
// explicit value always wins (PLT-06/A64).
func TestM_5_RateLimitStoreDefault(t *testing.T) {
	cases := []struct{ yaml, want string }{
		{"app:\n  deploy_env: production\n", "postgres"},
		{"app:\n  deploy_env: dev\n", "memory"},
		{"app:\n  deploy_env: staging\n", "memory"},
		{"app:\n  deploy_env: production\nlimits:\n  rate_limit_store: memory\n", "memory"},
		{"app:\n  deploy_env: dev\nlimits:\n  rate_limit_store: postgres\n", "postgres"},
	}
	for _, c := range cases {
		p := filepath.Join(t.TempDir(), "webkit.yaml")
		if err := os.WriteFile(p, []byte(c.yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := rateLimitStore(mustLoad(t, p)); got != c.want {
			t.Errorf("%q: store=%s want %s", c.yaml, got, c.want)
		}
	}
}

// TestM_5_LazyPGLimiterDefersPoolAndFailsOpen: the pool is looked up on the first Allow only (it exists after Build),
// and a database error falls back to the per-pod limiter instead of failing the request.
func TestM_5_LazyPGLimiterDefersPoolAndFailsOpen(t *testing.T) {
	pool, err := pgxpool.New(context.Background(), "postgres://nobody:x@127.0.0.1:1/none?connect_timeout=1&sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	calls := 0
	l := &lazyPGLimiter{pool: func() *pgxpool.Pool { calls++; return pool }, fallback: ratelimit.NewMemoryLimiter(), log: slog.New(slog.DiscardHandler)}
	if calls != 0 {
		t.Fatal("pool looked up before first use")
	}
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		d, err := l.Allow(ctx, "m5", "k", 2, time.Minute)
		cancel()
		if err != nil {
			t.Fatalf("fail-open must not return the DB error: %v", err)
		}
		if want := i < 2; d.Allowed != want { // the memory fallback still enforces the limit
			t.Fatalf("request %d allowed=%v want %v", i+1, d.Allowed, want)
		}
	}
	if calls != 1 {
		t.Fatalf("pool looked up %d times, want once", calls)
	}
}
