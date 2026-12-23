package notify_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/module"
)

type stubSettings struct{ smtp string }

func (s stubSettings) Get(context.Context, string) (json.RawMessage, error) {
	return json.RawMessage(s.smtp), nil
}
func (s stubSettings) GetInto(_ context.Context, _ string, into any) error {
	return json.Unmarshal([]byte(s.smtp), into)
}

type captureSender struct{ got *notify.SMTPConfig }

func (c *captureSender) SendMail(_ context.Context, cfg notify.SMTPConfig, _ notify.EmailMessage) error {
	c.got = &cfg
	return nil
}

func sendJob(t *testing.T, svc *notify.Service) error {
	t.Helper()
	return svc.HandleSendEmail(context.Background(), module.Job{Payload: []byte(`{"to":"a@example.com","subject":"s","body_text":"b"}`)})
}

// SEC-06: the SMTP password only comes from WEBKIT_SMTP_URL, never from the DB setting; the setting keeps host/port/from/tls_mode.
func TestSEC06_SMTPPasswordOnlyFromEnv(t *testing.T) {
	cs := &captureSender{}
	svc := &notify.Service{
		Sender:      cs,
		Settings:    stubSettings{`{"host":"smtp.corp","port":587,"username":"","password":"from-db","from":"n@corp","tls_mode":"starttls"}`},
		DefaultSMTP: &notify.SMTPConfig{Host: "smtp.corp", Port: 587, Username: "envuser", Password: "env-secret", TLSMode: "starttls"},
	}
	if err := sendJob(t, svc); err != nil {
		t.Fatal(err)
	}
	if cs.got.Host != "smtp.corp" || cs.got.Password != "env-secret" || cs.got.Username != "envuser" {
		t.Fatalf("password must come from env, got %+v", cs.got)
	}
	// no env URL: the DB password is never used either
	cs.got = nil
	svc.DefaultSMTP = nil
	svc.AllowedHosts = []string{"smtp.corp"} // EXT H2: without the env URL the setting host must be allowlisted
	if err := sendJob(t, svc); err != nil {
		t.Fatal(err)
	}
	if cs.got.Password != "" {
		t.Fatalf("DB password leaked into the SMTP config: %+v", cs.got)
	}
}

// SEC-18: tls_mode none (plaintext SMTP) is refused unless the service runs in dev (StrictTLS=false).
func TestSEC18_SMTPPlaintextRefusedOutsideDev(t *testing.T) {
	cs := &captureSender{}
	svc := &notify.Service{Sender: cs, StrictTLS: true, DefaultSMTP: &notify.SMTPConfig{Host: "mailpit", Port: 1025, TLSMode: "none"}}
	err := sendJob(t, svc)
	if err == nil || !strings.Contains(err.Error(), "tls_mode=none") || strings.Contains(err.Error(), "SEC-18") || cs.got != nil {
		t.Fatalf("plaintext must be refused when StrictTLS, got err=%v sent=%v", err, cs.got)
	}
	svc.StrictTLS = false // app.deploy_env=dev
	if err := sendJob(t, svc); err != nil || cs.got == nil {
		t.Fatalf("dev may use tls none: %v", err)
	}
}

// SECREV M6: the env credentials follow the server they were issued for. Re-pointing core.smtp at another host or
// port, or at another username, must not carry WEBKIT_SMTP_URL's username/password along.
func TestSECREV_M6_SMTPCredentialsBoundToServer(t *testing.T) {
	def := &notify.SMTPConfig{Host: "smtp.corp", Port: 587, Username: "envuser", Password: "env-secret", TLSMode: "starttls"}
	cases := []struct {
		name, setting string
		wantCreds     bool
	}{
		{"same host and port", `{"host":"smtp.corp","port":587,"tls_mode":"starttls"}`, true},
		{"host case-insensitive", `{"host":"SMTP.Corp","port":587,"tls_mode":"starttls"}`, true},
		{"setting empty username inherits", `{"host":"smtp.corp","port":587,"username":"","tls_mode":"starttls"}`, true},
		{"other host", `{"host":"mail.attacker.tld","port":587,"tls_mode":"starttls"}`, false},
		{"other port", `{"host":"smtp.corp","port":2525,"tls_mode":"starttls"}`, false},
		{"other username", `{"host":"smtp.corp","port":587,"username":"someone-else","tls_mode":"starttls"}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cs := &captureSender{}
			// EXT H2: another host must also be in smtp.allowed_hosts to be used at all.
			svc := &notify.Service{Sender: cs, Settings: stubSettings{c.setting}, DefaultSMTP: def, AllowedHosts: []string{"mail.attacker.tld"}}
			if err := sendJob(t, svc); err != nil {
				t.Fatal(err)
			}
			has := cs.got.Password != "" || cs.got.Username == "envuser"
			if has != c.wantCreds {
				t.Fatalf("creds sent=%v want %v: %+v", has, c.wantCreds, cs.got)
			}
		})
	}
}
