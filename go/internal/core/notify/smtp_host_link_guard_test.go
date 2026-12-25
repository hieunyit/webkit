package notify_test

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// EXT H2: the core.smtp setting (system:manage) may only point to the WEBKIT_SMTP_URL host or a host listed in
// smtp.allowed_hosts; anything else is refused before any connection.
func TestEXT_H2_SMTPHostAllowlist(t *testing.T) {
	def := &notify.SMTPConfig{Host: "smtp.corp", Port: 587, Username: "u", Password: "p", TLSMode: "starttls"}
	cases := []struct {
		name, setting string
		allowed       []string
		wantErr       bool
		wantGuarded   bool
	}{
		{"env host", `{"host":"smtp.corp","port":587,"tls_mode":"starttls"}`, nil, false, false},
		{"attacker host refused", `{"host":"mail.attacker.tld","port":587,"tls_mode":"starttls"}`, nil, true, false},
		{"metadata ip refused", `{"host":"169.254.169.254","port":25,"tls_mode":"starttls"}`, nil, true, false},
		{"allowlisted relay", `{"host":"relay2.corp","port":587,"tls_mode":"starttls"}`, []string{"Relay2.corp"}, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cs := &captureSender{}
			svc := &notify.Service{Sender: cs, Settings: stubSettings{c.setting}, DefaultSMTP: def, AllowedHosts: c.allowed, StrictTLS: true}
			err := sendJob(t, svc)
			if (err != nil) != c.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, c.wantErr)
			}
			if c.wantErr {
				if cs.got != nil {
					t.Fatal("message reached the sender for a non-allowlisted host")
				}
				return
			}
			if cs.got.Guarded != c.wantGuarded || cs.got.AllowLoopback {
				t.Fatalf("guarded=%v loopback=%v", cs.got.Guarded, cs.got.AllowLoopback)
			}
		})
	}
}

// EXT H2 / SEC-25: connect-time guard on an admin-chosen host (checked on the dialled IP, so DNS rebinding is covered).
func TestEXT_H2_SMTPDialGuard(t *testing.T) {
	for _, ip := range []string{"169.254.169.254", "fd00:ec2::254", "fe80::1", "127.0.0.1", "::1", "0.0.0.0", "224.0.0.1"} {
		if notify.SMTPDialAllowed(net.ParseIP(ip), false) == nil {
			t.Fatalf("%s must be refused", ip)
		}
	}
	for _, ip := range []string{"10.1.2.3", "192.168.1.10", "203.0.113.7"} { // internal relay allowed (spec: SMTP nội bộ)
		if err := notify.SMTPDialAllowed(net.ParseIP(ip), false); err != nil {
			t.Fatalf("%s: %v", ip, err)
		}
	}
	if notify.SMTPDialAllowed(net.ParseIP("127.0.0.1"), true) != nil {
		t.Fatal("dev may use a loopback relay")
	}
	// End to end through the real SMTP transport: allowlisted "localhost" resolves to loopback and is refused at dial.
	svc := &notify.Service{Settings: stubSettings{`{"host":"localhost","port":1025,"tls_mode":"starttls"}`}, AllowedHosts: []string{"localhost"}, StrictTLS: true}
	err := sendJob(t, svc)
	if err == nil || !strings.Contains(err.Error(), "SEC-25") {
		t.Fatalf("dial to loopback must be refused, got %v", err)
	}
}

// EXT H2 / SEC-26: link validation runs on every send path (the notify job), on data and on rendered text.
func TestEXT_H2_EmailLinksOnEverySend(t *testing.T) {
	cs := &captureSender{}
	svc := &notify.Service{Sender: cs, DefaultSMTP: &notify.SMTPConfig{Host: "smtp.corp", Port: 587}, BaseURL: "https://app.example.com"}
	send := func(payload string) error {
		return svc.HandleSendEmail(context.Background(), module.Job{Payload: []byte(payload)})
	}
	if err := send(`{"to":"a@example.com","subject":"s","body_text":"open https://app.example.com/reset?t=1","data":{"link":"https://app.example.com/x","link_path":"/jobs/1"}}`); err != nil {
		t.Fatalf("own links: %v", err)
	}
	for _, p := range []string{
		`{"to":"a@example.com","subject":"s","body_text":"b","data":{"reset_link":"https://evil.example/x"}}`,
		`{"to":"a@example.com","subject":"s","body_text":"click http://evil.example/r?t=abc"}`,
		`{"to":"a@example.com","subject":"go https://app.example.com.evil.tld/","body_text":"b"}`,
	} {
		cs.got = nil
		if err := send(p); err == nil || cs.got != nil {
			t.Fatalf("foreign link must be refused: %s", p)
		}
	}
}

type auditRec struct {
	mu      sync.Mutex
	actions []string
}

func (a *auditRec) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.actions = append(a.actions, e.Action)
	return nil
}

// EXT H2: PUT /email-templates needs a step-up session, is audited, and may not embed foreign links.
func TestEXT_H2_TemplatePutElevatedAudited(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	elevated := false
	ar := &auditRec{}
	nmod := notify.New()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(nmod).SetDeps(func(d *module.Deps) {
		d.DB = pool
		d.Tx = db.Tx{Pool: pool}
		d.Authz = fakeAuthz{}
		d.Audit = ar
		d.Clock = module.ClockFunc(time.Now)
	})
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	nmod.Service().ElevatedCheck = func(context.Context) bool { return elevated }
	nmod.Service().BaseURL = "https://app.example.com"
	put := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/email-templates/auth.password_reset/vi", bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("If-Match", `"v1"`) // required by the contract; ignored when the template does not exist yet
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
		w := httptest.NewRecorder()
		app.Handler().ServeHTTP(w, r)
		return w
	}
	ok := `{"subject":"Đặt lại mật khẩu","body_text":"Mở {{.link}}"}`
	if w := put(ok); w.Code != http.StatusForbidden && w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "reauthentication_required") {
		t.Fatalf("not elevated: %d %s", w.Code, w.Body.String())
	}
	elevated = true
	if w := put(`{"subject":"x","body_text":"https://evil.example/r?t={{.token}}"}`); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("foreign link: %d %s", w.Code, w.Body.String())
	}
	// EXT3 H2: schemeless prefix and re-encoded link fields are refused at PUT too.
	for _, b := range []string{`{"subject":"x","body_text":"www.evil.example/r?u={{.link}}"}`, `{"subject":"x","body_text":"Mở {{.link | urlquery}}"}`} {
		if w := put(b); w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("EXT3 H2 %s: %d %s", b, w.Code, w.Body.String())
		}
	}
	if w := put(ok); w.Code != http.StatusOK {
		t.Fatalf("elevated: %d %s", w.Code, w.Body.String())
	}
	if len(ar.actions) != 1 || ar.actions[0] != "email_template.updated" {
		t.Fatalf("audit: %v", ar.actions)
	}
}
