package webkit

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp/totp"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/platform/config"
)

// cor03DB creates a migrated database of its own (<WEBKIT_TEST_DB name>_cor03) and points WEBKIT_DB_URL at it:
// maintenance mode would block the writes of every other test sharing WEBKIT_TEST_DB.
func cor03DB(t *testing.T) {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.TrimPrefix(u.Path, "/") + "_cor03"
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`DROP DATABASE IF EXISTS ` + pgx.Identifier{name}.Sanitize() + ` WITH (FORCE)`, `CREATE DATABASE ` + pgx.Identifier{name}.Sanitize()} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	_ = admin.Close(ctx)
	t.Cleanup(func() { // registered first: runs after the apps closed
		if c, err := pgx.Connect(context.Background(), dsn); err == nil {
			_, _ = c.Exec(context.Background(), `DROP DATABASE IF EXISTS `+pgx.Identifier{name}.Sanitize()+` WITH (FORCE)`)
			_ = c.Close(context.Background())
		}
	})
	u.Path = "/" + name
	p5Keys(t)
	t.Setenv("WEBKIT_DB_URL", u.String())
	if err := cor03App(t).RunCommand(ctx, "migrate", nil); err != nil {
		t.Fatal(err)
	}
}

func cor03App(t *testing.T) *App {
	t.Helper()
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	a := New(cfg)
	a.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	return a
}

// cor03Serve runs `serve` (the whole middleware chain, Maintenance included) on a free port against the database of
// cor03DB and returns its base URL.
func cor03Serve(t *testing.T) (string, *App) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	base := "http://localhost:" + addr[strings.LastIndex(addr, ":")+1:]
	t.Setenv("WEBKIT_REDIS_URL", "redis://127.0.0.1:1/0") // nothing listens: the server runs on its fallbacks
	t.Setenv("WEBKIT_HTTP_ADDR", addr)
	t.Setenv("WEBKIT_APP_BASE_URL", base)
	t.Setenv("WEBKIT_SERVER_OPS_ADDR", "-")
	t.Setenv("WEBKIT_POLICIES_MFA_REQUIRED", "false")
	app := cor03App(t)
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
			return base, app
		}
		select {
		case err := <-done:
			t.Fatalf("server stopped: %v", err)
		case <-time.After(100 * time.Millisecond):
		}
		if i > 150 {
			t.Fatal("server did not start")
		}
	}
}

// cor03CLI runs `maintenance args...` in a fresh App (the command closes it) and returns what it printed.
func cor03CLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	runErr := cor03App(t).RunCommand(context.Background(), "maintenance", args)
	os.Stdout = stdout
	_ = w.Close()
	out, _ := io.ReadAll(r)
	return string(out), runErr
}

// COR-03: with maintenance on, a super admin without a session signs in (password, then first MFA enrollment) and
// leaves maintenance through the API; a user who is not a super admin signs in too but every write stays 503
// is_maintenance, and so do the /auth flows outside the allowlist. `webkit maintenance on|off|status` reads and
// writes core.maintenance with an audit entry.
func TestCOR03_MaintenanceSignInAndCLI(t *testing.T) {
	cor03DB(t)
	ctx := context.Background()

	if out, err := cor03CLI(t, "status"); err != nil || strings.TrimSpace(out) != "maintenance: off" {
		t.Fatalf("status: %q %v", out, err)
	}
	if out, err := cor03CLI(t, "on"); err != nil || strings.TrimSpace(out) != "maintenance: on" {
		t.Fatalf("on: %q %v", out, err)
	}
	if out, err := cor03CLI(t, "on"); err != nil || strings.TrimSpace(out) != "maintenance: already on" {
		t.Fatalf("on again: %q %v", out, err)
	}

	base, app := cor03Serve(t)
	pool := app.Pool()
	var msg string
	if err := pool.QueryRow(ctx, `SELECT value::text FROM core.system_settings WHERE key = 'core.maintenance'`).Scan(&msg); err != nil || !strings.Contains(msg, `"enabled": true`) || !strings.Contains(msg, `"message"`) {
		t.Fatalf("core.maintenance after on: %s %v", msg, err)
	}
	const pw = "correct horse battery staple 42"
	hash, err := auth.HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	mkUser := func(super bool) string {
		email := "cor03-" + uuid.NewString()[:8] + "@example.com"
		var id uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO core.users(email,name,status,is_super_admin) VALUES($1,'COR03','active',$2) RETURNING id`, email, super).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO core.credentials(user_id,password_hash) VALUES($1,$2)`, id, hash); err != nil {
			t.Fatal(err)
		}
		return email
	}
	type client struct{ cookie, csrf string }
	do := func(c *client, method, path, body string) (int, map[string]any) {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		r, err := http.NewRequest(method, base+path, rd)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Origin", base)
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if c.cookie != "" {
			r.Header.Set("Cookie", c.cookie)
			r.Header.Set("Csrf-Token", c.csrf)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		for _, ck := range resp.Cookies() {
			if ck.Name == app.core.auth.Service().Cfg.CookieName && ck.Value != "" {
				c.cookie = ck.Name + "=" + ck.Value
			}
		}
		var v map[string]any
		_ = json.Unmarshal(b, &v)
		if tok, ok := v["csrf_token"].(string); ok && tok != "" {
			c.csrf = tok
		}
		return resp.StatusCode, v
	}
	login := func(c *client, email string) map[string]any {
		t.Helper()
		code, v := do(c, "POST", "/api/v1/auth/sessions", `{"email":"`+email+`","password":"`+pw+`"}`)
		if code != http.StatusCreated {
			t.Fatalf("login %s during maintenance: %d %v", email, code, v)
		}
		return v
	}

	// Super admin, no session yet: sign in, then the MFA enrollment step, all while maintenance is on.
	su := &client{}
	if v := login(su, mkUser(true)); v["status"] != auth.StateEnrollment {
		t.Fatalf("super admin login: %v", v)
	}
	code, v := do(su, "POST", "/api/v1/auth/sessions/current:enrollMfa", "")
	secret, _ := v["secret"].(string)
	if code != 200 || secret == "" {
		t.Fatalf("enrollMfa during maintenance: %d %v", code, v)
	}
	otp, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if code, v := do(su, "POST", "/api/v1/auth/sessions/current:confirmMfa", `{"code":"`+otp+`"}`); code != 200 || v["status"] != auth.StateActive {
		t.Fatalf("confirmMfa during maintenance: %d %v", code, v)
	}

	// Not a super admin: signs in (the allowlist does not tell users apart before authentication) but every write
	// stays blocked, and so does every /auth flow outside the allowlist.
	usr := &client{}
	if v := login(usr, mkUser(false)); v["status"] != auth.StateActive {
		t.Fatalf("user login: %v", v)
	}
	for _, c := range []struct{ method, path, body string }{
		{"PATCH", "/api/v1/me", `{"name":"x"}`},
		{"POST", "/api/v1/auth/sessions/current:reauthenticate", `{"code":"000000"}`},
		{"POST", "/api/v1/auth/password-reset-requests", `{"email":"a@example.com"}`},
		{"POST", "/api/v1/auth/machine-enrollments", `{}`},
	} {
		code, v := do(usr, c.method, c.path, c.body)
		if code != http.StatusServiceUnavailable || v["is_maintenance"] != true {
			t.Errorf("%s %s by a user during maintenance: %d %v", c.method, c.path, code, v)
		}
	}
	if code, v := do(&client{}, "POST", "/api/v1/auth/password-resets", `{"token":"x","password":"y"}`); code != http.StatusServiceUnavailable || v["is_maintenance"] != true {
		t.Errorf("anonymous password reset during maintenance: %d %v", code, v)
	}
	if code, _ := do(usr, "DELETE", "/api/v1/auth/sessions/current", ""); code != http.StatusNoContent {
		t.Errorf("logout during maintenance: %d", code)
	}

	// The CLI leaves maintenance; both changes are audited as settings.update by the system actor.
	if out, err := cor03CLI(t, "off"); err != nil || strings.TrimSpace(out) != "maintenance: off" {
		t.Fatalf("off: %q %v", out, err)
	}
	if out, err := cor03CLI(t, "status"); err != nil || strings.TrimSpace(out) != "maintenance: off" {
		t.Fatalf("status after off: %q %v", out, err)
	}
	var audits int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.audit_events WHERE action = 'settings.update' AND actor_type = 'system' AND reason LIKE 'cli: maintenance %' AND changes ? 'core.maintenance'`).Scan(&audits); err != nil || audits != 2 {
		var dump string
		_ = pool.QueryRow(ctx, `SELECT coalesce(string_agg(actor_type || ' ' || coalesce(changes::text, ''), ' | '), '') FROM core.audit_events WHERE action = 'settings.update'`).Scan(&dump)
		t.Fatalf("settings.update audit rows: %d %v (%s)", audits, err, dump)
	}
}

// COR-03: wrong usage and an unreachable database exit non-zero with a clear message.
func TestCOR03_MaintenanceCLIErrors(t *testing.T) {
	for _, args := range [][]string{nil, {"maybe"}, {"on", "off"}} {
		if _, err := cor03CLI(t, args...); err == nil || !strings.Contains(err.Error(), "maintenance on|off|status") {
			t.Errorf("maintenance %v: %v", args, err)
		}
	}
	p5Keys(t)
	t.Setenv("WEBKIT_DB_URL", "postgres://webkit:webkit@127.0.0.1:1/webkit_test_core_cor03_down?sslmode=disable&connect_timeout=2")
	if _, err := cor03CLI(t, "off"); err == nil || !strings.HasPrefix(err.Error(), "maintenance: ") {
		t.Fatalf("maintenance off without a database: %v", err)
	}
}
