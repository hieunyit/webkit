// Package notify implements NTF-01..04: in-app notifications, email delivery via job queue,
// per-type preferences with mandatory security alerts, vi/en templates, weekly digest, and 90d retention.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/notify/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	logx "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/mail"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

const (
	JobSendEmail    = "notify.send_email"
	JobWeeklyDigest = "notify.weekly_digest"
	JobRetention    = "notify.retention"
	jobFinishedType = "core.job_finished"
)

// EmailMessage is the payload for the notify.send_email job.
type EmailMessage struct {
	To       string         `json:"to"`
	Locale   string         `json:"locale,omitempty"`
	Template string         `json:"template,omitempty"`
	Subject  string         `json:"subject,omitempty"`
	BodyText string         `json:"body_text,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
	// Sealed carries an encrypted {subject, body_text, data} blob for one-time-link emails (SECREV-H2): the job row
	// never holds the token in clear. Opened by Service.Opener when the job runs.
	Sealed string `json:"sealed,omitempty"`
}

// SealedContent is the plaintext inside EmailMessage.Sealed.
type SealedContent struct {
	Subject  string         `json:"subject"`
	BodyText string         `json:"body_text"`
	Data     map[string]any `json:"data,omitempty"`
}

// SMTPConfig mirrors the core.smtp system setting.
type SMTPConfig struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"-"` // never read from / written to the DB setting: comes from WEBKIT_SMTP_URL (SEC-06)
	From     string `json:"from"`
	TLSMode  string `json:"tls_mode"` // starttls | tls | none (none only when app.deploy_env=dev, SEC-18)
	// Guarded marks a host chosen through the core.smtp setting (not the operator's WEBKIT_SMTP_URL): the dial is
	// vetted by SMTPDialAllowed (EXT H2, SEC-25). AllowLoopback relaxes that for dev only.
	Guarded       bool `json:"-"`
	AllowLoopback bool `json:"-"`
}

// MailSender abstracts actual SMTP transport for testability.
type MailSender interface {
	SendMail(ctx context.Context, cfg SMTPConfig, msg EmailMessage) error
}

type smtpSender struct{}

// SendMail delivers through platform/mail.SMTPSender (one SMTP implementation): tls_mode starttls = STARTTLS
// required (SEC-18), tls = implicit TLS, none = plaintext allowed (dev/Mailpit only, set explicitly).
func (smtpSender) SendMail(ctx context.Context, cfg SMTPConfig, msg EmailMessage) error {
	if cfg.Host == "" {
		return errors.New("smtp host not configured")
	}
	port := cfg.Port
	if port == 0 {
		port = 587
	}
	from := cfg.From
	if from == "" {
		from = "noreply@webkit.local"
	}
	s := &mail.SMTPSender{Host: cfg.Host, Port: strconv.Itoa(port), Username: cfg.Username, Password: cfg.Password, From: from,
		ImplicitTLS: cfg.TLSMode == "tls", AllowNoSTARTTLS: cfg.TLSMode == "none", DialTimeout: 10 * time.Second}
	if cfg.Guarded {
		allowLoop := cfg.AllowLoopback
		s.DialControl = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			return SMTPDialAllowed(net.ParseIP(host), allowLoop)
		}
	}
	return s.SendMessage(ctx, mail.Message{To: msg.To, Subject: msg.Subject, TextBody: msg.BodyText})
}

// SMTPFromURL turns WEBKIT_SMTP_URL (smtp://user:pass@host:587, smtps://..., optional ?tls=none for dev) plus
// smtp.from into the default SMTP config used when the core.smtp setting has no host.
func SMTPFromURL(raw, from string) (SMTPConfig, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "smtp" && u.Scheme != "smtps") {
		return SMTPConfig{}, errors.New("smtp url must be smtp://host[:port] or smtps://host[:port]")
	}
	c := SMTPConfig{Host: u.Hostname(), From: from, TLSMode: "starttls", Port: 587}
	if u.Scheme == "smtps" {
		c.TLSMode, c.Port = "tls", 465
	}
	if u.Query().Get("tls") == "none" {
		c.TLSMode = "none"
	}
	if p := u.Port(); p != "" {
		if c.Port, err = strconv.Atoi(p); err != nil {
			return SMTPConfig{}, err
		}
	}
	if u.User != nil {
		c.Username = u.User.Username()
		c.Password, _ = u.User.Password()
	}
	return c, nil
}

// IsSecurityType reports whether a notification type is a mandatory security alert (NTF-02).
func IsSecurityType(code string) bool {
	return strings.HasPrefix(code, "security.")
}

type Preference struct {
	Type        string      `json:"type"`
	Label       module.I18n `json:"label,omitempty"`
	InApp       bool        `json:"is_in_app_enabled"`
	Email       bool        `json:"is_email_enabled"`
	Digest      bool        `json:"is_digest_enabled"`
	IsMandatory bool        `json:"is_mandatory"`
}

type EmailTemplate struct {
	Code      string    `json:"code"`
	Locale    string    `json:"locale"`
	Subject   string    `json:"subject"`
	BodyText  string    `json:"body_text"`
	BodyHTML  string    `json:"body_html,omitempty"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Service struct {
	// Plugins (P5): a queued plugin notification is dropped while its plugin is not enabled (disabled, tripped...).
	Plugins      plugingate.Gate
	DB           *pgxpool.Pool
	Tx           module.TxRunner
	Jobs         module.Jobs
	Users        module.UserReader
	Settings     module.Settings
	Clock        module.Clock
	Sender       MailSender
	DefaultSMTP  *SMTPConfig // from WEBKIT_SMTP_URL; used when core.smtp.host is empty
	InboxEnabled bool
	// Opener decrypts EmailMessage.Sealed (SECREV-H2). Wired by the framework from the keyring.
	Opener func(sealed string) ([]byte, error)
	// StrictTLS refuses tls_mode=none (plaintext SMTP). Set at Init from webkit.yaml unless app.deploy_env=dev (SEC-18).
	StrictTLS bool
	// AllowedHosts is smtp.allowed_hosts from webkit.yaml / Helm (EXT H2, SEC-25): the only hosts the core.smtp
	// setting may point to besides the WEBKIT_SMTP_URL host. An admin with system:manage can pick among them but
	// cannot send mail (with reset/invite links) to a server of their choosing.
	AllowedHosts []string
	// BaseURL is app.base_url; every absolute link in an outgoing email must point to it (SEC-26).
	BaseURL string
	// Audit records email template changes (EXT H2). ElevatedCheck overrides the step-up check (tests, framework).
	Audit         module.Audit
	ElevatedCheck func(ctx context.Context) bool

	mu    sync.RWMutex
	types map[string]module.NotificationType
	order []string
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) mailSender() MailSender {
	if s.Sender != nil {
		return s.Sender
	}
	return smtpSender{}
}

// defaultPrefs is the channel set of a type before the user's own choice: the DefaultChannels of the registered
// NotificationType (in_app only for an unknown type). It reads no database.
func (s *Service) defaultPrefs(ntype string) (inApp, email, digest bool) {
	// Defaults from registered NotificationType
	s.mu.RLock()
	def, ok := s.types[ntype]
	s.mu.RUnlock()
	if !ok {
		return true, false, false
	}
	return preferenceChannels(def.DefaultChannels)
}

func preferenceChannels(channels []string) (inApp, email, digest bool) {
	for _, ch := range channels {
		switch ch {
		case "in_app":
			inApp = true
		case "email":
			email = true
		case "digest":
			digest = true
		}
	}
	return inApp, email, digest
}

func (s *Service) effectivePrefs(ctx context.Context, q store.DBTX, userID uuid.UUID, ntype string) (inApp, email, digest bool) {
	if IsSecurityType(ntype) {
		return true, true, false
	}
	inApp, email, digest = s.defaultPrefs(ntype)
	if p, err := store.New(q).GetNotificationPrefs(ctx, store.GetNotificationPrefsParams{UserID: userID, NotificationType: ntype}); err == nil {
		return p.InApp, p.Email, p.Digest
	}
	return inApp, email, digest
}

// Send implements module.Notifier (NTF-01/02/03): writes in-app notification and/or enqueues email job in tx.
// JobPluginSend delivers a notification a plugin sent through core_api.notify_send (P2): the function validated
// the capability, the "<plugin>." type, the recipient, the link and the rate, and queued this job in the plugin's
// transaction; delivery then follows the core path (preferences, inbox, e-mail with SEC-26 links).
const JobPluginSend = "notify.plugin_send"

// HandlePluginSend is the JobPluginSend handler. It re-checks what the queueing function guaranteed (defence in
// depth: the payload is written by core_api.notify_send only, but a job row is still data).
func (s *Service) HandlePluginSend(ctx context.Context, j module.Job) error {
	var p struct {
		Plugin string         `json:"plugin"`
		UserID uuid.UUID      `json:"user_id"`
		Type   string         `json:"type"`
		Title  module.I18n    `json:"title"`
		Body   module.I18n    `json:"body"`
		Link   string         `json:"link"`
		Data   map[string]any `json:"data"`
	}
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return err
	}
	if p.Plugin == "" || !strings.HasPrefix(p.Type, p.Plugin+".") ||
		(p.Link != "" && (!strings.HasPrefix(p.Link, "/") || strings.HasPrefix(p.Link, "//"))) {
		return fmt.Errorf("notify: invalid plugin notification (plugin %q, type %q)", p.Plugin, p.Type)
	}
	if !plugingate.Active(s.Plugins, p.Plugin) { // P5: a disabled/tripped plugin does not reach users
		metrics.PluginNotifications.WithLabelValues(p.Plugin, "gated").Inc()
		logx.FromContext(ctx).Info("plugin notification dropped: plugin not enabled", "plugin", p.Plugin, "kind", p.Type)
		return nil
	}
	return s.Send(ctx, nil, module.Notification{UserID: p.UserID, Type: p.Type, Title: p.Title, Body: p.Body, Link: p.Link, Data: p.Data})
}

func (s *Service) Send(ctx context.Context, tx pgx.Tx, n module.Notification) error {
	if n.UserID == uuid.Nil || n.Type == "" {
		return errors.New("notification user_id and type are required")
	}
	q := store.DBTX(s.DB)
	if tx != nil {
		q = tx
	}
	inApp, email, digest := s.effectivePrefs(ctx, q, n.UserID, n.Type)
	if !IsSecurityType(n.Type) {
		global, err := store.New(q).GetGlobalNotificationPrefs(ctx, n.UserID)
		if err != nil {
			return err
		}
		if n.Type == jobFinishedType && !global.JobFinished {
			return nil
		}
		inApp = inApp && global.InApp
		email = email && global.Email
		digest = digest && global.Email
	}
	inApp = inApp && s.InboxEnabled

	now := s.now()
	if inApp || digest {
		id, err := uuid.NewV7()
		if err != nil {
			id = uuid.New()
		}
		titleB, err := json.Marshal(n.Title)
		if err != nil {
			return fmt.Errorf("notification title: %w", err)
		}
		bodyB, err := json.Marshal(n.Body)
		if err != nil {
			return fmt.Errorf("notification body: %w", err)
		}
		dataB, err := json.Marshal(n.Data)
		if err != nil {
			return fmt.Errorf("notification data: %w", err)
		}
		if err := store.New(q).InsertNotification(ctx, store.InsertNotificationParams{
			ID: id, UserID: n.UserID, Type: n.Type, Title: titleB, Body: bodyB, Link: n.Link, Data: dataB, InApp: inApp, CreatedAt: now,
		}); err != nil {
			return err
		}
	}

	if email && s.Jobs != nil && s.smtpConfigured(ctx) { // no SMTP: in-app only, no job, no error (NTF-02)
		to, locale := s.resolveRecipient(ctx, q, n.UserID, n.Data)
		if to != "" {
			if locale == "" {
				locale = "vi"
			}
			subj := pickLocale(n.Title, locale)
			body := pickLocale(n.Body, locale)
			if n.Link != "" {
				link := n.Link
				if strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//") && s.BaseURL != "" {
					link = strings.TrimRight(s.BaseURL, "/") + link // SEC-26: links in email point to app.base_url
				}
				body += "\n\n" + link
			}
			msg := EmailMessage{
				To:       to,
				Locale:   locale,
				Template: n.Type,
				Subject:  subj,
				BodyText: body,
				Data:     n.Data,
			}
			if err := s.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{Name: JobSendEmail, Payload: msg}); err != nil {
				return err
			}
		}
	}
	return nil
}

// smtpConfigured reports whether mail can be sent: core.smtp.host set, or WEBKIT_SMTP_URL given.
func (s *Service) smtpConfigured(ctx context.Context) bool {
	if s.DefaultSMTP != nil && s.DefaultSMTP.Host != "" {
		return true
	}
	if s.Settings != nil {
		var cfg SMTPConfig
		if err := s.Settings.GetInto(ctx, "core.smtp", &cfg); err == nil && cfg.Host != "" {
			return true
		}
	}
	return false
}

func (s *Service) resolveRecipient(ctx context.Context, q store.DBTX, userID uuid.UUID, data map[string]any) (string, string) {
	if s.Users != nil {
		if u, err := s.Users.Get(ctx, userID); err == nil && u != nil && u.Email != "" {
			return u.Email, u.Locale
		}
	}
	if c, err := store.New(q).GetUserContact(ctx, userID); err == nil && c.Email != "" {
		return c.Email, c.Locale
	}
	if data != nil {
		if e, ok := data["email"].(string); ok {
			return e, "vi"
		}
	}
	return "", "vi"
}

func pickLocale(m module.I18n, locale string) string {
	if v := m[locale]; v != "" {
		return v
	}
	if v := m["vi"]; v != "" {
		return v
	}
	if v := m["en"]; v != "" {
		return v
	}
	for _, v := range m {
		return v
	}
	return ""
}

// HandleSendEmail executes the notify.send_email job (NTF-01).
func (s *Service) HandleSendEmail(ctx context.Context, j module.Job) error {
	var msg EmailMessage
	if err := json.Unmarshal(j.Payload, &msg); err != nil {
		return err
	}
	if msg.To == "" {
		return errors.New("email recipient missing")
	}
	if msg.Sealed != "" {
		if s.Opener == nil {
			return errors.New("sealed email payload but no opener configured")
		}
		plain, err := s.Opener(msg.Sealed)
		if err != nil {
			return errors.New("cannot open sealed email payload")
		}
		var sc SealedContent
		if err := json.Unmarshal(plain, &sc); err != nil {
			return err
		}
		msg.Subject, msg.BodyText, msg.Data, msg.Sealed = sc.Subject, sc.BodyText, sc.Data, ""
	}
	if msg.Locale == "" {
		msg.Locale = "vi"
	}
	// Apply DB template override if present.
	if msg.Template != "" && s.DB != nil {
		tpl, err := store.New(s.DB).GetEmailTemplateTexts(ctx, store.GetEmailTemplateTextsParams{Code: msg.Template, Locale: msg.Locale})
		// EXT3 H2: a stored override that misuses link/token fields (stored before this check existed, or written
		// straight to the table) is ignored; the built-in text is sent instead.
		if err == nil && (CheckTemplateLinkUsage(tpl.Subject) != nil || CheckTemplateLinkUsage(tpl.BodyText) != nil) {
			err = errors.New("unsafe template")
		}
		if err == nil {
			if rendered, rerr := renderText(tpl.Subject, msg.Data); rerr == nil && rendered != "" {
				msg.Subject = rendered
			}
			if rendered, rerr := renderText(tpl.BodyText, msg.Data); rerr == nil && rendered != "" {
				msg.BodyText = rendered
			}
		}
	}
	// SEC-26 (EXT H2): every absolute link in the message (data fields and the rendered text, incl. DB template
	// overrides) must point to app.base_url, on every send path (auth mail, notifications, digest, test email).
	if err := CheckEmailLinks(s.BaseURL, msg); err != nil {
		return err
	}
	var cfg SMTPConfig
	if s.Settings != nil {
		// An unreadable setting must not send mail through a partly read or the fallback server.
		if err := s.Settings.GetInto(ctx, "core.smtp", &cfg); err != nil && !errors.Is(err, module.ErrNotFound) {
			return fmt.Errorf("smtp settings: %w", err)
		}
	}
	if cfg.Host == "" && s.DefaultSMTP != nil { // setting not configured: fall back to WEBKIT_SMTP_URL
		cfg = *s.DefaultSMTP
	} else if cfg.Host != "" {
		guarded, err := s.checkSMTPHost(cfg.Host, cfg.Port)
		if err != nil {
			return err
		}
		if s.DefaultSMTP != nil {
			cfg = bindSMTPCredentials(cfg, *s.DefaultSMTP)
		}
		cfg.Guarded, cfg.AllowLoopback = guarded, !s.StrictTLS
	}
	if s.StrictTLS && cfg.TLSMode == "none" {
		return errors.New("smtp tls_mode=none is only allowed when app.deploy_env=dev: use starttls or tls")
	}
	return s.mailSender().SendMail(ctx, cfg, msg)
}

func renderText(tpl string, data map[string]any) (string, error) {
	t, err := template.New("email").Option("missingkey=zero").Parse(tpl)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

const (
	digestUserPage     = 500
	digestMaxLines     = 100 // of one e-mail; the rest is counted ("... and N more")
	retentionBatchSize = 5000
)

// RunWeeklyDigest aggregates low-priority notifications into one weekly email per user (NTF-04). Each user is one
// transaction, so memory is bounded by digestMaxLines and one failing user does not cost the others their digest: the
// errors come back joined, and the retry only finds the users that are still unmarked.
func (s *Service) RunWeeklyDigest(ctx context.Context) (int, error) {
	if s.Jobs == nil {
		return 0, nil
	}
	now := s.now()
	var (
		sent  int
		errs  []error
		after uuid.UUID
	)
	for {
		users, err := store.New(s.DB).ListDigestUsers(ctx, store.ListDigestUsersParams{AfterUserID: after, MaxRows: digestUserPage})
		if err != nil {
			return sent, errors.Join(append(errs, err)...)
		}
		for _, uid := range users {
			ok, err := s.sendDigest(ctx, uid, now)
			switch {
			case ctx.Err() != nil:
				return sent, errors.Join(append(errs, ctx.Err())...)
			case err != nil && len(errs) < 10: // enough to diagnose; the count of users is not bounded
				errs = append(errs, fmt.Errorf("digest for user %s: %w", uid, err))
			case ok:
				sent++
			}
		}
		if len(users) < digestUserPage {
			return sent, errors.Join(errs...)
		}
		after = users[len(users)-1]
	}
}

func (s *Service) sendDigest(ctx context.Context, uid uuid.UUID, now time.Time) (sent bool, err error) {
	to, locale := s.resolveRecipient(ctx, s.DB, uid, nil)
	if to == "" {
		return false, nil
	}
	err = s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		global, err := q.GetGlobalNotificationPrefs(ctx, uid)
		if err != nil || !global.Email {
			return err
		}
		rows, err := q.TakeDigestItems(ctx, store.TakeDigestItemsParams{
			SentAt: now, UserID: uid, Since: now.AddDate(0, 0, -7), MaxRows: digestMaxLines, IncludeJobFinished: global.JobFinished})
		if err != nil || len(rows) == 0 {
			return err
		}
		total := rows[0].Total
		lines := make([]string, 0, len(rows)+1)
		for _, r := range rows {
			title := besteffort.Decode[module.I18n](ctx, "notification.title", r.Title, "user_id", uid.String())
			line := "- " + pickLocale(title, locale)
			if r.Link != "" {
				line += " (" + r.Link + ")"
			}
			lines = append(lines, line)
		}
		subj, more := "Bản tin tổng hợp hàng tuần", "... và %d thông báo khác"
		if locale == "en" {
			subj, more = "Weekly Notification Digest", "... and %d more"
		}
		if rest := total - int64(len(rows)); rest > 0 {
			lines = append(lines, fmt.Sprintf(more, rest))
		}
		sent = true
		return s.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{
			Name: JobSendEmail,
			Payload: EmailMessage{
				To:       to,
				Locale:   locale,
				Template: "core.weekly_digest",
				Subject:  subj,
				BodyText: strings.Join(lines, "\n"),
				Data:     map[string]any{"count": total},
			},
		})
	})
	return sent && err == nil, err
}

// RunRetention deletes in-app notifications older than 90 days in bounded batches (NTF-03, spec 7.4).
func (s *Service) RunRetention(ctx context.Context) (int64, error) {
	cutoff := s.now().AddDate(0, 0, -90)
	q := store.New(s.DB)
	var total int64
	for {
		n, err := q.DeleteNotificationsBefore(ctx, store.DeleteNotificationsBeforeParams{
			Cutoff:  cutoff,
			MaxRows: retentionBatchSize,
		})
		total += n
		if err != nil {
			return total, err
		}
		if n < retentionBatchSize || ctx.Err() != nil {
			return total, ctx.Err()
		}
	}
}

// Module is the core notifications component.
// SetPluginGate implements plugingate.Aware (P5).
func (m *Module) SetPluginGate(g plugingate.Gate) { m.svc.Plugins = g }

type Module struct {
	module.Base
	svc *Service
}

func New() *Module {
	return &Module{svc: &Service{
		InboxEnabled: true,
		types:        map[string]module.NotificationType{},
	}}
}

func Component() module.Module { return New() }

func (m *Module) Name() string      { return "notify" }
func (m *Module) IsCore()           {}
func (m *Module) Service() *Service { return m.svc }

func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		{Code: "email_template.updated", Label: module.I18n{"vi": "Sửa mẫu email", "en": "Update email template"}},
	}
}

func (m *Module) Extensions() module.Extensions {
	return module.Extensions{
		Notifications: []module.NotificationType{
			{Code: "security.new_device_login", Label: module.I18n{"vi": "Đăng nhập từ thiết bị mới", "en": "New device login"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.password_changed", Label: module.I18n{"vi": "Đổi mật khẩu", "en": "Password changed"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.mfa_changed", Label: module.I18n{"vi": "Thay đổi MFA", "en": "MFA changed"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.email_changed", Label: module.I18n{"vi": "Đổi email", "en": "Email changed"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.api_token_created", Label: module.I18n{"vi": "Tạo API token mới", "en": "API token created"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.api_token_revoked", Label: module.I18n{"vi": "Thu hồi API token", "en": "API token revoked"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: jobFinishedType, Label: module.I18n{"vi": "Tác vụ nền hoàn tất", "en": "Background job finished"}, DefaultChannels: []string{"in_app"}},
			{Code: "core.system_announcement", Label: module.I18n{"vi": "Thông báo hệ thống", "en": "System announcement"}, DefaultChannels: []string{"in_app", "email"}},
		},
	}
}

func (m *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{Name: JobSendEmail, Handle: m.svc.HandleSendEmail},
		{Name: JobPluginSend, Handle: m.svc.HandlePluginSend},
		{Name: JobWeeklyDigest, Schedule: "0 8 * * 1", Handle: func(ctx context.Context, _ module.Job) error {
			_, err := m.svc.RunWeeklyDigest(ctx)
			return err
		}},
		{Name: JobRetention, Schedule: "0 3 * * *", Handle: func(ctx context.Context, _ module.Job) error {
			_, err := m.svc.RunRetention(ctx)
			return err
		}},
	}
}

func (m *Module) Provide(d *module.Deps) error {
	d.Notify = m.svc
	return nil
}

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	m.svc.types = map[string]module.NotificationType{}
	m.svc.order = nil
	for _, ext := range r.Extensions {
		for _, nt := range ext.Notifications {
			if _, exists := m.svc.types[nt.Code]; !exists {
				m.svc.order = append(m.svc.order, nt.Code)
			}
			m.svc.types[nt.Code] = nt
		}
	}
	return nil
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Jobs = d.Jobs
	m.svc.Users = d.Users
	m.svc.Settings = d.Settings
	m.svc.Audit = d.Audit
	m.svc.Clock = d.Clock
	if root := config.RootOf(d.Config); root != nil {
		m.svc.InboxEnabled = root.Feature("inbox") // features.inbox (NTF-03)
		m.svc.StrictTLS = root.Loaded() && !root.IsDev()
		m.svc.AllowedHosts = root.List("smtp.allowed_hosts", nil)
		m.svc.BaseURL = root.App.BaseURL
	} else if d.Config != nil {
		m.svc.InboxEnabled = d.Config.Bool("inbox", true)
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	p := module.Authenticated()
	inbox := func() bool { return m.svc.InboxEnabled } // features.inbox=false turns the inbox routes off (NTF-03)
	r.GET("/me/notifications", httpx.Gate(inbox, m.handleList), p)
	r.GET("/me/notifications:count", httpx.Gate(inbox, m.handleCount), p)
	r.POST("/me/notifications:markRead", httpx.Gate(inbox, m.handleMarkRead), p)
	r.GET("/me/notification-preferences", m.handleGetPrefs, p)
	r.PATCH("/me/notification-preferences", m.handlePatchPrefs, p, module.MergePatch())
	r.GET("/email-templates", m.handleListTemplates, module.Require("system:manage"))
	r.PUT("/email-templates/{code}/{locale}", m.handlePutTemplate, module.Require("system:manage"))
}

// bindSMTPCredentials attaches the WEBKIT_SMTP_URL credentials to the setting-derived config (SEC-06, SECREV M6).
// The password lives only in the environment, so it must follow the server it was issued for: when the setting
// changes host, port or username away from the env URL, the env username and password are NOT sent (the message
// goes out unauthenticated, which a hostile relay gains nothing from), so a system:manage admin cannot redirect
// the secret by editing core.smtp. Re-pointing to a new server therefore requires an operator to change the env.
func bindSMTPCredentials(cfg, def SMTPConfig) SMTPConfig {
	port := cfg.Port
	if port == 0 {
		port = def.Port
	}
	sameServer := strings.EqualFold(strings.TrimSpace(cfg.Host), strings.TrimSpace(def.Host)) && port == def.Port
	sameUser := cfg.Username == "" || cfg.Username == def.Username
	if sameServer && sameUser {
		cfg.Username, cfg.Password = def.Username, def.Password
		return cfg
	}
	cfg.Username, cfg.Password = "", ""
	return cfg
}

// checkSMTPHost decides whether the core.smtp setting may point to host (EXT H2, SEC-25). The WEBKIT_SMTP_URL host is
// the operator's choice and always allowed (unguarded); any other host must be listed in smtp.allowed_hosts
// (webkit.yaml / Helm) and its connection is guarded against loopback and link-local/metadata addresses.
// Private ranges stay reachable: the spec's mail relay is an internal SMTP server.
//
// EXT3 (low): the env host is not IP-checked at dial, so on that host the setting may only use the env port or a
// standard mail port (25, 465, 587, 2525); otherwise an admin could reach any other service listening on it.
func (s *Service) checkSMTPHost(host string, port int) (guarded bool, err error) {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if s.DefaultSMTP != nil && strings.EqualFold(h, strings.TrimSuffix(strings.TrimSpace(s.DefaultSMTP.Host), ".")) {
		switch port {
		case 0, s.DefaultSMTP.Port, 25, 465, 587, 2525:
			return false, nil
		}
		return false, fmt.Errorf("smtp port %d on the WEBKIT_SMTP_URL host is not allowed (only %d, 25, 465, 587, 2525) (SEC-25)", port, s.DefaultSMTP.Port)
	}
	for _, a := range s.AllowedHosts {
		if strings.EqualFold(h, strings.TrimSuffix(strings.TrimSpace(a), ".")) {
			return true, nil
		}
	}
	return false, fmt.Errorf("smtp host %q is not WEBKIT_SMTP_URL and not in smtp.allowed_hosts (SEC-25)", host)
}

// SMTPDialAllowed is the connect-time SSRF guard for an admin-chosen SMTP host (EXT H2, SEC-25): loopback (unless
// allowLoopback, dev only), link-local incl. cloud metadata 169.254.169.254 / fd00:ec2::254, unspecified and
// multicast addresses are refused.
func SMTPDialAllowed(ip net.IP, allowLoopback bool) error {
	if ip == nil {
		return errors.New("smtp dial: unresolved address")
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.Equal(net.ParseIP("fd00:ec2::254")) || (ip.IsLoopback() && !allowLoopback) {
		return fmt.Errorf("smtp dial to %s refused (SEC-25)", ip)
	}
	return nil
}

var absURLRe = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.\-]*://[^\s<>"'()]+`)

// CheckEmailLinks enforces SEC-26 on a message about to be sent: absolute URLs in link/url data fields and in the
// rendered subject/body must have the scheme and host of app.base_url. Relative paths are allowed in data.
func CheckEmailLinks(baseURL string, msg EmailMessage) error {
	if strings.TrimSpace(baseURL) == "" {
		return nil
	}
	bu, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || bu.Host == "" {
		return nil
	}
	same := func(raw string) bool {
		u, err := url.Parse(raw)
		return err == nil && strings.EqualFold(u.Scheme, bu.Scheme) && strings.EqualFold(u.Host, bu.Host)
	}
	for k, v := range msg.Data {
		lk := strings.ToLower(k)
		if !strings.Contains(lk, "url") && !strings.Contains(lk, "link") {
			continue
		}
		sv, ok := v.(string)
		sv = strings.TrimSpace(sv)
		if !ok || sv == "" || (strings.HasPrefix(sv, "/") && !strings.HasPrefix(sv, "//")) {
			continue
		}
		if !same(sv) {
			return fmt.Errorf("email link %q must point to app.base_url (SEC-26)", k)
		}
	}
	text := msg.Subject + "\n" + msg.BodyText
	for _, raw := range absURLRe.FindAllString(text, -1) {
		if !same(strings.TrimRight(raw, ".,;:!?")) {
			return errors.New("email text contains a link outside app.base_url (SEC-26)")
		}
	}
	// EXT3 H2: schemeless links (www.evil.example/r?u=...) are links too.
	if h := foreignHostLike(text, bu); h != "" {
		return fmt.Errorf("email text contains a link to %s outside app.base_url (SEC-26)", h)
	}
	return nil
}
