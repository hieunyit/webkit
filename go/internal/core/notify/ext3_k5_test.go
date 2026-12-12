package notify_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/notify"
	"github.com/hieunyit/webkit/go/module"
)

// EXT3 H2: link/token fields may only be printed as standalone {{.field}} values.
func TestEXT3_H2_TemplateLinkUsage(t *testing.T) {
	bad := []string{
		"www.evil.example/r?u={{.reset_url}}",
		"Open {{.reset_url | urlquery}}",
		"Open {{urlquery .reset_url}}",
		"Open {{printf \"%s\" .link}}",
		"Open {{index . \"token\"}}",
		"Open {{$.link}}",
		"{{$x := .invite_url}}go {{$x}}",
		"data {{.}}",
		"data {{$}}",
		"{{with .link}} {{.}} {{end}}",
		"{{if .token}}x{{end}}",
		"evil?u={{- .link}}",
		"{{.name}}{{.link}}",
		"{{.link}}{{.name}}",
		"{{.link}}evil",
	}
	for _, tpl := range bad {
		if notify.CheckTemplateLinkUsage(tpl) == nil {
			t.Errorf("not rejected: %s", tpl)
		}
	}
	ok := []string{
		"Mở {{.link}}",
		"{{.reset_url}}",
		"Xin chào {{.name}}, mở liên kết: {{.invite_url}}.\nCảm ơn",
		`<a href="{{.reset_url}}">Đặt lại</a>`,
		"({{.link}})",
		"{{if .name}}Chào {{.name}}{{end}} {{.link}}",
		"plain text without actions",
	}
	for _, tpl := range ok {
		if err := notify.CheckTemplateLinkUsage(tpl); err != nil {
			t.Errorf("wrongly rejected %q: %v", tpl, err)
		}
	}
}

// EXT3 H2: schemeless host-like links in the rendered output must point to app.base_url.
func TestEXT3_H2_SchemelessLinks(t *testing.T) {
	base := "https://app.example.com"
	for _, body := range []string{
		"click www.evil.example/r?u=https://app.example.com/reset/x",
		"click //evil.example/x",
		"go evil.example:8080/x",
	} {
		if notify.CheckEmailLinks(base, notify.EmailMessage{BodyText: body}) == nil {
			t.Errorf("not rejected: %s", body)
		}
	}
	for _, body := range []string{
		"open https://app.example.com/files/report.v2/x",
		"open app.example.com/reset",
		"mail a@example.com or see /docs/v1.2/guide",
		"version 1.2.3/4",
	} {
		if err := notify.CheckEmailLinks(base, notify.EmailMessage{BodyText: body}); err != nil {
			t.Errorf("wrongly rejected %q: %v", body, err)
		}
	}
}

// EXT3 H2: a stored unsafe override is ignored at send time (built-in text goes out, no foreign link).
func TestEXT3_H2_UnsafeStoredTemplateIgnored(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO core.email_templates(code, locale, subject, body_text) VALUES ('ext3.reset','vi','s','www.evil.example/r?u={{.reset_url | urlquery}}')
		ON CONFLICT (code, locale) DO UPDATE SET body_text = EXCLUDED.body_text`); err != nil {
		t.Skip("email_templates table:", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM core.email_templates WHERE code='ext3.reset'`) })
	cs := &msgSender{}
	svc := &notify.Service{DB: pool, Sender: cs, DefaultSMTP: &notify.SMTPConfig{Host: "smtp.corp", Port: 587}, BaseURL: "https://app.example.com"}
	err := svc.HandleSendEmail(ctx, module.Job{Payload: []byte(`{"to":"a@example.com","locale":"vi","template":"ext3.reset","subject":"s","body_text":"Mở https://app.example.com/reset/t","data":{"reset_url":"https://app.example.com/reset/t"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(cs.msg.BodyText, "evil") {
		t.Fatalf("unsafe template applied: %q", cs.msg.BodyText)
	}
}

type msgSender struct{ msg notify.EmailMessage }

func (m *msgSender) SendMail(_ context.Context, _ notify.SMTPConfig, msg notify.EmailMessage) error {
	m.msg = msg
	return nil
}

// EXT3 (low): on the WEBKIT_SMTP_URL host the setting may only use the env port or a standard mail port.
func TestEXT3_SMTPEnvHostPort(t *testing.T) {
	for setting, want := range map[string]bool{
		`{"host":"smtp.corp","port":6379,"tls_mode":"starttls"}`: false,
		`{"host":"smtp.corp","port":22,"tls_mode":"starttls"}`:   false,
		`{"host":"smtp.corp","port":1025,"tls_mode":"starttls"}`: true,
		`{"host":"smtp.corp","port":465,"tls_mode":"tls"}`:       true,
		`{"host":"smtp.corp","port":2525,"tls_mode":"starttls"}`: true,
	} {
		cs := &captureSender{}
		svc := &notify.Service{Sender: cs, Settings: stubSettings{setting}, DefaultSMTP: &notify.SMTPConfig{Host: "smtp.corp", Port: 1025}}
		err := sendJob(t, svc)
		if (err == nil) != want {
			t.Errorf("%s: err=%v", setting, err)
		}
	}
}
