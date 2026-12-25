package webkit

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
)

func TestR4_LazyAuthzFailsClosed(t *testing.T) {
	l := lazyAuthz{&App{}}
	if err := l.Check(context.Background(), "x:read", nil); err == nil {
		t.Fatal("Check without an authorizer must be refused")
	}
	set, err := l.ScopeFilter(context.Background(), "x:read", "team")
	if err == nil || set.All || len(set.IDs) != 0 {
		t.Fatalf("ScopeFilter without an authorizer: %+v %v", set, err)
	}
}

// A call made before the pool exists uses the per-pod limiter and does not leave the database limiter without a pool.
func TestR4_LazyPGLimiterBeforePool(t *testing.T) {
	var pool *pgxpool.Pool
	l := &lazyPGLimiter{pool: func() *pgxpool.Pool { return pool }, fallback: ratelimit.NewMemoryLimiter(), log: slog.New(slog.DiscardHandler)}
	ctx := context.Background()
	if d, err := l.Allow(ctx, "r4", "k", 1, time.Minute); err != nil || !d.Allowed {
		t.Fatalf("Allow: %+v %v", d, err)
	}
	if n, err := l.Add(ctx, "r4", "c", 2, time.Minute); err != nil || n != 2 {
		t.Fatalf("Add: %d %v", n, err)
	}
	if n, err := l.AddBatch(ctx, "r4", []string{"c"}, []int{3}, time.Minute); err != nil || len(n) != 1 || n[0] != 5 {
		t.Fatalf("AddBatch: %v %v", n, err)
	}
	p, err := pgxpool.New(ctx, "postgres://nobody:x@127.0.0.1:1/none?connect_timeout=1&sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	pool = p
	if l.limiter() == nil {
		t.Fatal("the database limiter is not used once the pool exists")
	}
}

func TestR4_SPABareAPIIsNotFound(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/index.html", []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/api", "/api/", "/api/x"} {
		w := httptest.NewRecorder()
		spaHandler(dir).ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s = %d", p, w.Code)
		}
	}
}

func TestR4_SecurityTxtContactHost(t *testing.T) {
	w := httptest.NewRecorder()
	securityTxt("", "https://app.example.com:8443/portal/").ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/.well-known/security.txt", nil))
	if !strings.Contains(w.Body.String(), "Contact: mailto:security@app.example.com\n") {
		t.Fatalf("body = %q", w.Body.String())
	}
}
