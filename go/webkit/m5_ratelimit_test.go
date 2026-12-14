package webkit

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestM_5_RateLimitStoreDefault: unset limits.rate_limit_store is redis in every environment; an explicit value wins and
// an unknown one is refused (PLT-06/A64).
func TestM_5_RateLimitStoreDefault(t *testing.T) {
	cases := []struct{ yaml, want string }{
		{"app:\n  deploy_env: production\n", "*webkit.redisLimiter"},
		{"app:\n  deploy_env: dev\n", "*webkit.redisLimiter"},
		{"app:\n  deploy_env: production\nlimits:\n  rate_limit_store: memory\n", "*ratelimit.MemoryLimiter"},
		{"app:\n  deploy_env: dev\nlimits:\n  rate_limit_store: postgres\n", "*webkit.lazyPGLimiter"},
		{"limits:\n  rate_limit_store: redsi\n", "<nil>"},
	}
	for _, c := range cases {
		p := filepath.Join(t.TempDir(), "webkit.yaml")
		if err := os.WriteFile(p, []byte(c.yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		l, err := New(mustLoad(t, p)).routeLimiter(ratelimit.NewMemoryLimiter())
		if got := fmt.Sprintf("%T", l); got != c.want || (err != nil) != (c.want == "<nil>") {
			t.Errorf("%q: store=%s err=%v want %s", c.yaml, got, err, c.want)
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
