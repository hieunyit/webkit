package webkit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Needs Postgres (WEBKIT_TEST_DB) and Mailpit (WEBKIT_TEST_MAILPIT=http://localhost:8025, WEBKIT_TEST_SMTP=localhost:1025).
func TestNTF01_MailpitPasswordResetRetryAndLink(t *testing.T) {
	api, smtpAddr := os.Getenv("WEBKIT_TEST_MAILPIT"), os.Getenv("WEBKIT_TEST_SMTP")
	if api == "" || smtpAddr == "" {
		t.Skip("WEBKIT_TEST_MAILPIT / WEBKIT_TEST_SMTP not set")
	}
	dsn := testdb.URL(t)
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	for _, k := range []string{"TOTP", "CSRF", "SSO_COOKIE", "PAGE_TOKEN"} {
		t.Setenv("WEBKIT_KEYS_"+k, ring)
	}
	t.Setenv("WEBKIT_DB_URL", dsn)
	t.Setenv("WEBKIT_SMTP_URL", "smtp://"+smtpAddr+"?tls=none")
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	app := New(cfg)
	app.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
	app.installCore()
	c := app.core
	if err := app.Start(ctx, true); err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	pool := app.Pool()
	js := c.jobs.Service()

	email := fmt.Sprintf("mailpit-%s@example.com", uuid.NewString()[:8])
	if _, err := pool.Exec(ctx, `INSERT INTO core.users(id,email,name,status,locale) VALUES($1,$2,'Mp','active','vi')`, uuid.New(), email); err != nil {
		t.Fatal(err)
	}
	good := *c.notify.Service().DefaultSMTP
	if good.Host == "" || good.TLSMode != "none" {
		t.Fatalf("WEBKIT_SMTP_URL not applied: %+v", good)
	}
	c.notify.Service().DefaultSMTP = &notify.SMTPConfig{Host: "127.0.0.1", Port: 1, TLSMode: "none", From: good.From} // nothing listens

	if err := c.auth.Service().RequestPasswordReset(ctx, email, auth.ReqMeta{}); err != nil {
		t.Fatal(err)
	}
	var jobID uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT id FROM core.jobs WHERE name='notify.send_email' AND payload->>'to'=$1`, email).Scan(&jobID); err != nil {
		t.Fatalf("job not enqueued: %v", err)
	}
	// ProcessOnce runs the job that is due the longest, and other tests leave due jobs in the shared database: put ours
	// first. (The inbox is shared too, so it is searched by this run's unique address and never emptied.)
	first := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE core.jobs SET run_at='2000-01-01' WHERE id=$1`, jobID); err != nil {
			t.Fatal(err)
		}
	}
	first()
	// Two failures: job stays queued, attempt counts up, run_at grows exponentially (2s then 4s base backoff).
	for attempt, want := range []time.Duration{2 * time.Second, 4 * time.Second} {
		if ok, err := js.ProcessOnce(ctx); !ok || err != nil {
			t.Fatalf("process: %v %v", ok, err)
		}
		var st, lastErr string
		var n int
		var delay float64
		if err := pool.QueryRow(ctx, `SELECT status, attempt, coalesce(last_error::text,''), extract(epoch FROM run_at-updated_at) FROM core.jobs WHERE id=$1`, jobID).Scan(&st, &n, &lastErr, &delay); err != nil {
			t.Fatal(err)
		}
		if st != "queued" || n != attempt+1 || lastErr == "" || delay < want.Seconds()-0.5 || delay > want.Seconds()+0.5 {
			t.Fatalf("attempt %d: status=%s attempt=%d delay=%.1fs err=%q (want queued, backoff ~%s)", attempt+1, st, n, delay, lastErr, want)
		}
		first()
	}
	// SMTP recovers: third attempt delivers.
	c.notify.Service().DefaultSMTP = &good
	if ok, err := js.ProcessOnce(ctx); !ok || err != nil {
		t.Fatalf("process: %v %v", ok, err)
	}
	var st string
	pool.QueryRow(ctx, `SELECT status FROM core.jobs WHERE id=$1`, jobID).Scan(&st)
	if st != "succeeded" {
		t.Fatalf("job status %s", st)
	}

	// Message arrived in Mailpit; link points to a real SPA route.
	var msgID string
	for i := 0; i < 20 && msgID == ""; i++ {
		var res struct {
			Messages []struct{ ID string } `json:"messages"`
		}
		getJSON(t, api+"/api/v1/search?query="+url.QueryEscape("to:"+email), &res)
		if len(res.Messages) > 0 {
			msgID = res.Messages[0].ID
		} else {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if msgID == "" {
		t.Fatal("mail never reached Mailpit")
	}
	var msg struct {
		Subject string
		Text    string
		To      []struct{ Address string }
	}
	getJSON(t, api+"/api/v1/message/"+msgID, &msg)
	if !strings.Contains(msg.Subject, "Đặt lại mật khẩu") || len(msg.To) != 1 || msg.To[0].Address != email {
		t.Fatalf("subject/to: %+v", msg)
	}
	m := regexp.MustCompile(`(http\S+)`).FindStringSubmatch(msg.Text)
	if m == nil {
		t.Fatalf("no link in body: %q", msg.Text)
	}
	link, _ := url.Parse(m[1])
	base, _ := url.Parse(cfg.App.BaseURL)
	if link.Host != base.Host || !regexp.MustCompile(`^/reset/[A-Za-z0-9_-]{20,}$`).MatchString(link.Path) {
		t.Fatalf("link %s does not match base_url %s and /reset/<token>", link, base)
	}
	spa, err := os.ReadFile("../../web/packages/webkit-app/src/app/publicRoutes.tsx")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(spa), "path: '/reset/$token'") {
		t.Fatal("SPA has no /reset/$token route")
	}
}

func getJSON(t *testing.T, u string, v any) {
	resp, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatal(err)
	}
}
