package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// smtpMailer delivers through a real SMTP server (Mailpit) so the test sees what a super admin would receive.
type smtpMailer struct{ addr string }

func (m smtpMailer) Send(_ context.Context, to, _ string, data map[string]any) error {
	subj, _ := data["subject"].(string)
	body, _ := data["body"].(string)
	msg := "From: webkit@example.com\r\nTo: " + to + "\r\nSubject: " + subj + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body
	return smtp.SendMail(m.addr, nil, "webkit@example.com", []string{to}, []byte(msg))
}

// SSO-11: a break-glass password login while SSO is enforced records sso.break_glass and warns every active super
// admin by email; a normal user is refused (local_login_disabled) and triggers nothing. Needs Postgres + Mailpit.
func TestSSO11_BreakGlassLoginAuditsAndAlertsSuperAdmins(t *testing.T) {
	api, smtpAddr := os.Getenv("WEBKIT_TEST_MAILPIT"), os.Getenv("WEBKIT_TEST_SMTP")
	if api == "" || smtpAddr == "" {
		t.Skip("WEBKIT_TEST_MAILPIT / WEBKIT_TEST_SMTP not set")
	}
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	f.s.Cfg.SSOMode = func() string { return "enforced" }
	f.s.Mailer = smtpMailer{addr: smtpAddr}
	rec := &outcomeRec{}
	f.s.Audit = rec

	tag := fmt.Sprint(time.Now().UnixNano())
	bg := "bg-" + tag + "@example.com"
	admin := "admin-" + tag + "@example.com"
	plain := "plain-" + tag + "@example.com"
	f.user(t, bg, "active")
	adminID := f.user(t, admin, "active")
	f.user(t, plain, "active")
	if _, err := f.pool.Exec(f.ctx, `UPDATE core.users SET is_super_admin=true WHERE id=$1`, adminID); err != nil {
		t.Fatal(err)
	}
	f.s.Cfg.BreakGlass = []string{bg}

	// Not a break-glass account: refused, no audit, no mail.
	if _, _, err := f.s.Login(f.ctx, plain, goodPW, ReqMeta{IP: "198.51.100.7"}); errCode(err) != "local_login_disabled" {
		t.Fatalf("plain user in enforced SSO: %v", err)
	}
	for _, e := range rec.entries {
		if e.Action == "sso.break_glass" {
			t.Fatal("sso.break_glass recorded for a non break-glass account")
		}
	}

	if _, _, err := f.s.Login(f.ctx, bg, goodPW, ReqMeta{IP: "198.51.100.8", UserAgent: "UA/1"}); err != nil {
		t.Fatalf("break-glass login: %v", err)
	}
	var found bool
	for i, e := range rec.entries {
		if e.Action == "sso.break_glass" {
			found = rec.results[i] == "success" && e.TargetID != [16]byte{}
		}
	}
	if !found {
		t.Fatalf("no successful sso.break_glass audit entry: %+v", rec.entries)
	}

	// The alert is sent asynchronously to every active super admin.
	deadline := time.Now().Add(5 * time.Second)
	for {
		var res struct {
			Messages []struct{ ID string } `json:"messages"`
		}
		resp, err := http.Get(api + "/api/v1/search?query=" + url.QueryEscape("to:"+admin))
		if err != nil {
			t.Fatal(err)
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		resp.Body.Close()
		if len(res.Messages) > 0 {
			var msg struct{ Subject, Text string }
			r2, err := http.Get(api + "/api/v1/message/" + res.Messages[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			_ = json.NewDecoder(r2.Body).Decode(&msg)
			r2.Body.Close()
			if !strings.Contains(msg.Subject, "break-glass") || !strings.Contains(msg.Text, bg) || !strings.Contains(msg.Text, "198.51.100.8") {
				t.Fatalf("alert content: %+v", msg)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("break-glass alert never reached the super admin mailbox in Mailpit")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
