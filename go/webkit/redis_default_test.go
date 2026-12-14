package webkit

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
)

func TestRedis_ServeRequiresURL(t *testing.T) {
	t.Setenv("WEBKIT_REDIS_URL", "")
	err := New(mustLoad(t, "../../webkit.yaml")).RunCommand(t.Context(), "serve", nil)
	if err == nil || !strings.Contains(err.Error(), "WEBKIT_REDIS_URL") {
		t.Fatalf("serve without Redis: %v", err)
	}
}

// Two pods share a limit through Redis and write nothing to core.rate_limits; with Redis down they share it through
// PostgreSQL.
func TestRedis_RouteLimiter(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for name, url := range map[string]string{"up": os.Getenv("WEBKIT_TEST_REDIS"), "down": "redis://127.0.0.1:1/0"} {
		t.Run(name, func(t *testing.T) {
			if url == "" {
				t.Skip("WEBKIT_TEST_REDIS not set")
			}
			prefix, scope := "wktest:"+uuid.NewString()+":", "redis-"+uuid.NewString()[:8]
			pod := func() *redisLimiter {
				c, err := rediskit.New(rediskit.Options{URL: url, Prefix: prefix, KeySecret: []byte("0123456789abcdef")})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = c.Close() })
				log := slog.New(slog.DiscardHandler)
				return &redisLimiter{client: func() *rediskit.Client { return c }, log: log,
					fallback: &lazyPGLimiter{pool: func() *pgxpool.Pool { return pool }, fallback: ratelimit.NewMemoryLimiter(), log: log}}
			}
			pods := []*redisLimiter{pod(), pod()}
			for i := range 3 {
				d, err := pods[i%2].Allow(t.Context(), scope, "k", 2, time.Hour)
				if err != nil || d.Allowed != (i < 2) {
					t.Fatalf("request %d: allowed=%v err=%v", i+1, d.Allowed, err)
				}
			}
			if n, err := pods[0].Add(t.Context(), scope, "rows", 5, time.Hour); err != nil || n != 5 {
				t.Fatalf("add: %d %v", n, err)
			}
			if n, err := pods[1].AddBatch(t.Context(), scope, []string{"rows"}, []int{2}, time.Hour); err != nil || n[0] != 7 {
				t.Fatalf("batch on the other pod: %v %v", n, err)
			}
			var rows int
			if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM core.rate_limits WHERE scope=$1`, scope).Scan(&rows); err != nil {
				t.Fatal(err)
			}
			if (rows > 0) != (name == "down") {
				t.Fatalf("rows in core.rate_limits: %d", rows)
			}
		})
	}
}
