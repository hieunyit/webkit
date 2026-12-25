package webkit

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/config"
)

// NTF-02: a security notice always lands in-app; the email job exists only when SMTP is configured.
func TestNTF02_SecurityNoticeSMTPOptional(t *testing.T) {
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
	mkUser := func() (uuid.UUID, string) {
		id, email := uuid.New(), fmt.Sprintf("ntf02-%s@example.com", uuid.NewString()[:8])
		if _, err := pool.Exec(ctx, `INSERT INTO core.users(id,email,name,status,locale) VALUES($1,$2,'N','active','en')`, id, email); err != nil {
			t.Fatal(err)
		}
		return id, email
	}
	notice := func(id uuid.UUID, code string) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.auth.Service().SecurityNotice(ctx, tx, id, code); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	count := func(q string, args ...any) (n int) {
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}

	// With SMTP: notification + job + mail in Mailpit.
	id, email := mkUser()
	notice(id, "security.password_changed")
	if count(`SELECT count(*) FROM core.notifications WHERE user_id=$1 AND type='security.password_changed'`, id) != 1 {
		t.Fatal("in-app notification missing")
	}
	if count(`SELECT count(*) FROM core.jobs WHERE name='notify.send_email' AND payload->>'to'=$1`, email) != 1 {
		t.Fatal("email job missing with SMTP configured")
	}
	for i := 0; i < 5; i++ {
		if ok, _ := c.jobs.Service().ProcessOnce(ctx); !ok {
			break
		}
	}
	got := false
	for i := 0; i < 30 && !got; i++ {
		var res struct {
			Messages []struct{ ID string } `json:"messages"`
		}
		getJSON(t, api+"/api/v1/search?query="+url.QueryEscape("to:"+email), &res)
		if got = len(res.Messages) > 0; !got {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !got {
		t.Fatal("mail never reached Mailpit")
	}

	// Without SMTP: notification only, no job, no error.
	c.notify.Service().DefaultSMTP = nil
	id2, email2 := mkUser()
	for _, code := range []string{"security.mfa_changed", "security.api_token_created", "security.api_token_revoked", "security.email_changed"} {
		notice(id2, code)
	}
	if n := count(`SELECT count(*) FROM core.notifications WHERE user_id=$1`, id2); n != 4 {
		t.Fatalf("notifications %d want 4", n)
	}
	if n := count(`SELECT count(*) FROM core.jobs WHERE payload->>'to'=$1`, email2); n != 0 {
		t.Fatalf("%d email jobs queued without SMTP", n)
	}
}
