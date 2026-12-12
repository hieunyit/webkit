package webkit

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
)

// COMPLIANCE v5 gap #4 (A65): the route limiter of serve.go is the bulk-read Counter. With rate_limit_store=postgres
// two pods add to one row; when the database fails the rows are counted in the per-pod memory fallback (fail open).
func TestN_4_LazyPGLimiterCounterSharedAndFallback(t *testing.T) {
	pool := extPool(t)
	ctx := context.Background()
	key := "user:" + uuid.NewString()
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.rate_limits WHERE scope = 'n4_test' AND key = $1`, key)
	}()
	podA := &lazyPGLimiter{pool: func() *pgxpool.Pool { return pool }, fallback: ratelimit.NewMemoryLimiter(), log: slog.Default()}
	podB := &lazyPGLimiter{pool: func() *pgxpool.Pool { return pool }, fallback: ratelimit.NewMemoryLimiter(), log: slog.Default()}
	if ratelimit.CounterOf(podA) == nil || ratelimit.CounterOf(ratelimit.NewMemoryLimiter()) == nil {
		t.Fatal("both stores must count rows")
	}
	if n, err := podA.Add(ctx, "n4_test", key, 15000, time.Hour); err != nil || n != 15000 {
		t.Fatalf("pod A: %d %v", n, err)
	}
	if n, err := podB.Add(ctx, "n4_test", key, 15000, time.Hour); err != nil || n != 30000 {
		t.Fatalf("pod B sees pod A's rows: %d %v", n, err)
	}

	closed, err := pgxpool.New(ctx, "postgres://nobody:x@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	down := &lazyPGLimiter{pool: func() *pgxpool.Pool { return closed }, fallback: ratelimit.NewMemoryLimiter(), log: slog.Default()}
	for want := 7; want <= 14; want += 7 {
		if n, err := down.Add(ctx, "n4_test", key, 7, time.Hour); err != nil || n != want {
			t.Fatalf("fallback: %d %v want %d", n, err, want)
		}
	}
}
