// Package notify implements NTF-01..04: in-app notifications, email delivery via job queue,
// per-type preferences with mandatory security alerts, vi/en templates, weekly digest, and 90d retention.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/core/notify/store"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/httpx"
	"github.com/hieunyit/webkit/go/platform/mail"
)

const (
	JobSendEmail    = "notify.send_email"
	JobWeeklyDigest = "notify.weekly_digest"
	JobRetention    = "notify.retention"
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

type NotificationRecord struct {
	ID        uuid.UUID      `json:"id"`
	UserID    uuid.UUID      `json:"user_id"`
	Type      string         `json:"type"`
	Title     module.I18n    `json:"title"`
	Body      module.I18n    `json:"body"`
	Link      string         `json:"link,omitempty"`
	Data      map[string]any `json:"data,omitempty"`
	IsRead    bool           `json:"is_read"`
	ReadAt    *time.Time     `json:"read_at,omitempty"`
	CreatedAt time.Time      `json:"created_at"`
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

func (s *Service) effectivePrefs(ctx context.Context, q store.DBTX, userID uuid.UUID, ntype string) (inApp, email, digest bool) {
	if IsSecurityType(ntype) {
		return true, true, false
	}
	// Defaults from registered NotificationType
	s.mu.RLock()
	def, ok := s.types[ntype]
	s.mu.RUnlock()
	if ok {
		for _, ch := range def.DefaultChannels {
			switch ch {
			case "in_app":
				inApp = true
			case "email":
				email = true
			case "digest":
				digest = true
			}
		}
	} else {
		inApp = true
	}
	if p, err := store.New(q).GetNotificationPrefs(ctx, store.GetNotificationPrefsParams{UserID: userID, NotificationType: ntype}); err == nil {
		return p.InApp, p.Email, p.Digest
	}
	return inApp, email, digest
}

// Send implements module.Notifier (NTF-01/02/03): writes in-app notification and/or enqueues email job in tx.
func (s *Service) Send(ctx context.Context, tx pgx.Tx, n module.Notification) error {
	if n.UserID == uuid.Nil || n.Type == "" {
		return errors.New("notification user_id and type are required")
	}
	q := store.DBTX(s.DB)
	if tx != nil {
		q = tx
	}
	inApp, email, _ := s.effectivePrefs(ctx, q, n.UserID, n.Type)

	now := s.now()
	if inApp && s.InboxEnabled {
		id, err := uuid.NewV7()
		if err != nil {
			id = uuid.New()
		}
		titleB, _ := json.Marshal(n.Title)
		bodyB, _ := json.Marshal(n.Body)
		dataB, _ := json.Marshal(n.Data)
		if len(titleB) == 0 {
			titleB = []byte("{}")
		}
		if len(bodyB) == 0 {
			bodyB = []byte("{}")
		}
		if len(dataB) == 0 {
			dataB = []byte("{}")
		}
		if err := store.New(q).InsertNotification(ctx, store.InsertNotificationParams{
			ID: id, UserID: n.UserID, Type: n.Type, Title: titleB, Body: bodyB, Link: n.Link, Data: dataB, CreatedAt: now,
		}); err != nil {
			return err
		}
	}

	if email && s.Jobs != nil {
		to, locale := s.resolveRecipient(ctx, q, n.UserID, n.Data)
		if to != "" {
			if locale == "" {
				locale = "vi"
			}
			subj := pickLocale(n.Title, locale)
			body := pickLocale(n.Body, locale)
			if n.Link != "" {
				body += "\n\n" + n.Link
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
		if err == nil {
			if rendered, rerr := renderText(tpl.Subject, msg.Data); rerr == nil && rendered != "" {
				msg.Subject = rendered
			}
			if rendered, rerr := renderText(tpl.BodyText, msg.Data); rerr == nil && rendered != "" {
				msg.BodyText = rendered
			}
		}
	}
	var cfg SMTPConfig
	if s.Settings != nil {
		_ = s.Settings.GetInto(ctx, "core.smtp", &cfg)
	}
	if cfg.Host == "" && s.DefaultSMTP != nil { // setting not configured: fall back to WEBKIT_SMTP_URL
		cfg = *s.DefaultSMTP
	} else if s.DefaultSMTP != nil {
		cfg = bindSMTPCredentials(cfg, *s.DefaultSMTP)
	}
	if s.StrictTLS && cfg.TLSMode == "none" {
		return errors.New("smtp tls_mode=none is only allowed when app.deploy_env=dev (SEC-18)")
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

// RunWeeklyDigest aggregates low-priority notifications into one weekly email per user (NTF-04).
func (s *Service) RunWeeklyDigest(ctx context.Context) (int, error) {
	if s.Jobs == nil {
		return 0, nil
	}
	since := s.now().AddDate(0, 0, -7)
	rows, err := store.New(s.DB).ListDigestCandidates(ctx, since)
	if err != nil {
		return 0, err
	}

	type item struct {
		id    uuid.UUID
		title module.I18n
		body  module.I18n
		link  string
	}
	byUser := map[uuid.UUID][]item{}
	for _, row := range rows {
		var ti, bo module.I18n
		_ = json.Unmarshal(row.Title, &ti)
		_ = json.Unmarshal(row.Body, &bo)
		byUser[row.UserID] = append(byUser[row.UserID], item{id: row.ID, title: ti, body: bo, link: row.Link})
	}

	sent := 0
	now := s.now()
	for uid, items := range byUser {
		to, locale := s.resolveRecipient(ctx, s.DB, uid, nil)
		if to == "" {
			continue
		}
		var lines []string
		ids := make([]uuid.UUID, 0, len(items))
		for _, it := range items {
			ids = append(ids, it.id)
			line := "- " + pickLocale(it.title, locale)
			if it.link != "" {
				line += " (" + it.link + ")"
			}
			lines = append(lines, line)
		}
		subj := "Bản tin tổng hợp hàng tuần"
		if locale == "en" {
			subj = "Weekly Notification Digest"
		}
		err := s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			if err := s.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{
				Name: JobSendEmail,
				Payload: EmailMessage{
					To:       to,
					Locale:   locale,
					Template: "core.weekly_digest",
					Subject:  subj,
					BodyText: strings.Join(lines, "\n"),
					Data:     map[string]any{"count": len(items)},
				},
			}); err != nil {
				return err
			}
			return store.New(tx).MarkDigestSent(ctx, store.MarkDigestSentParams{SentAt: now, Ids: ids})
		})
		if err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}

// RunRetention deletes in-app notifications older than 90 days (NTF-03, spec 7.4).
func (s *Service) RunRetention(ctx context.Context) (int64, error) {
	cutoff := s.now().AddDate(0, 0, -90)
	return store.New(s.DB).DeleteNotificationsBefore(ctx, cutoff)
}

// Module is the core notifications component.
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

func (m *Module) Extensions() module.Extensions {
	return module.Extensions{
		Notifications: []module.NotificationType{
			{Code: "security.new_device_login", Label: module.I18n{"vi": "Đăng nhập từ thiết bị mới", "en": "New device login"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.password_changed", Label: module.I18n{"vi": "Đổi mật khẩu", "en": "Password changed"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.mfa_changed", Label: module.I18n{"vi": "Thay đổi MFA", "en": "MFA changed"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.email_changed", Label: module.I18n{"vi": "Đổi email", "en": "Email changed"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "security.api_token_created", Label: module.I18n{"vi": "Tạo API token mới", "en": "API token created"}, DefaultChannels: []string{"in_app", "email"}},
			{Code: "core.job_finished", Label: module.I18n{"vi": "Tác vụ nền hoàn tất", "en": "Background job finished"}, DefaultChannels: []string{"in_app"}},
			{Code: "core.system_announcement", Label: module.I18n{"vi": "Thông báo hệ thống", "en": "System announcement"}, DefaultChannels: []string{"in_app", "email"}},
		},
	}
}

func (m *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{
		{Name: JobSendEmail, Handle: m.svc.HandleSendEmail},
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
	m.svc.Clock = d.Clock
	if root := config.RootOf(d.Config); root != nil {
		m.svc.InboxEnabled = root.Feature("inbox") // features.inbox (NTF-03)
		m.svc.StrictTLS = root.Loaded() && !root.IsDev()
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
	r.PATCH("/me/notification-preferences", m.handlePatchPrefs, p)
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
