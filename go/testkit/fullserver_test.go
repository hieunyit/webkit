package testkit_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/webkit"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

// startFullServer runs the whole server (migrations, default core + inventory, standard middleware, `serve`) on a
// free localhost port against WEBKIT_TEST_DB (skipping when unset) and returns its base URL and the app.
// tracer (optional) is attached to the pool. The server stops when the test ends.
func startFullServer(t testing.TB, tracer pgx.QueryTracer) (string, *webkit.App) {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	base := "http://localhost:" + strings.Split(addr, ":")[1]
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "testkit-audit-hmac-key-0123456789abcdef")
	t.Setenv("WEBKIT_DB_URL", dsn)
	redisURL := os.Getenv("WEBKIT_TEST_REDIS")
	if redisURL == "" {
		redisURL = "redis://127.0.0.1:1/0" // nothing listens: the server must work on its fallbacks
	}
	t.Setenv("WEBKIT_REDIS_URL", redisURL)
	t.Setenv("WEBKIT_REDIS_PREFIX", "wktest:"+addr+":"+time.Now().Format("150405.000000")+":")
	t.Setenv("WEBKIT_HTTP_ADDR", addr)
	t.Setenv("WEBKIT_APP_BASE_URL", base)
	t.Setenv("WEBKIT_SERVER_OPS_ADDR", "-")
	t.Setenv("WEBKIT_LIMITS_API_PER_MINUTE", "100000")
	t.Setenv("WEBKIT_POLICIES_MFA_REQUIRED", "false")
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	app := webkit.New(cfg).Use(inventory.Module())
	if tracer != nil {
		app.SetDBTracer(tracer)
	}
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.RunCommand(ctx, "serve", nil) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
		}
	})
	for i := 0; ; i++ {
		if r, err := http.Get(base + "/healthz"); err == nil {
			_ = r.Body.Close()
			break
		}
		select {
		case err := <-done:
			t.Fatalf("server stopped: %v", err)
		default:
		}
		if i > 600 { // a minute: an empty database is migrated first, and the write benchmark runs on loaded machines
			t.Fatal("server did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	return base, app
}
