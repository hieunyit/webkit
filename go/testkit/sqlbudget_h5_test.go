package testkit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/examples/inventory"
	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/testkit"
	"github.com/hieunyit/webkit/go/webkit"
)

// Spec 9.2: each request runs at most 10 SQL statements. The whole server runs (migrations, core + inventory, standard
// middleware) with a pgx tracer on the pool; every request below is measured on a warm server. Needs Postgres.
func TestSpec92_SQLPerRequestBudget(t *testing.T) {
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
	t.Setenv("WEBKIT_HTTP_ADDR", addr)
	t.Setenv("WEBKIT_APP_BASE_URL", base)
	t.Setenv("WEBKIT_SERVER_OPS_ADDR", "-")
	t.Setenv("WEBKIT_LIMITS_API_PER_MINUTE", "100000")
	t.Setenv("WEBKIT_POLICIES_MFA_REQUIRED", "false")
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	counter := &testkit.QueryCounter{}
	app := webkit.New(cfg).Use(inventory.Module()).SetDBTracer(counter)
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.RunCommand(ctx, "serve", nil) }()
	t.Cleanup(cancel)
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
		if i > 100 {
			t.Fatal("server did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}

	pool := app.Pool()
	// other packages publish notices into the shared test DB; the PRIV-01 gate would answer 403 to a fresh user
	_, _ = pool.Exec(ctx, `TRUNCATE core.privacy_acknowledgements, core.privacy_notices CASCADE`)
	email := fmt.Sprintf("budget-%s@example.com", uuid.NewString()[:8])
	hash, _ := auth.HashPassword("correct horse battery staple")
	var uid uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO core.users(email,name,status) VALUES($1,'Budget','active') RETURNING id`, email).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.credentials(user_id,password_hash) VALUES($1,$2)`, uid, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id) SELECT gen_random_uuid(),'user',$1,id FROM core.roles WHERE code='owner'`, uid); err != nil {
		t.Fatal(err)
	}

	do := func(method, path string, body any, cookie, csrf string) (*http.Response, []byte) {
		var rd io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rd = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, base+path, rd)
		req.Header.Set("Origin", base)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
			req.Header.Set("Csrf-Token", csrf)
		}
		if method == http.MethodPost && cookie != "" {
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}

	var cookie, csrf string
	login := func() {
		resp, b := do("POST", "/api/v1/auth/sessions", map[string]string{"email": email, "password": "correct horse battery staple"}, "", "")
		if resp.StatusCode != 200 && resp.StatusCode != 201 {
			t.Fatalf("login: %d %s", resp.StatusCode, b)
		}
		var v struct {
			CsrfToken string `json:"csrf_token"`
		}
		_ = json.Unmarshal(b, &v)
		csrf = v.CsrfToken
		for _, c := range resp.Cookies() {
			cookie = c.Name + "=" + c.Value
		}
		if cookie == "" || csrf == "" {
			t.Fatalf("login gave no cookie/csrf: %s", b)
		}
	}
	login() // warm up (argon2 params, caches)

	const budget = 10
	counter.Budget(t, "POST /auth/sessions (login)", budget, login)
	check := func(label, method, path string, body any, want int) {
		counter.Budget(t, label, budget, func() {
			resp, b := do(method, path, body, cookie, csrf)
			if resp.StatusCode != want {
				t.Errorf("%s: status %d, want %d: %s", label, resp.StatusCode, want, b)
			}
		})
	}
	for i := 0; i < 2; i++ { // second round: after caches are warm
		check("GET /me", "GET", "/api/v1/me", nil, 200)
		check("GET /users", "GET", "/api/v1/users?page_size=20&q=budget", nil, 200)
		check("POST /resources", "POST", "/api/v1/resources", map[string]any{"name": "budget-" + uuid.NewString()[:8], "kind": "server"}, 201)
	}
}
