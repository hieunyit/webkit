// Package mail is the SMTP transport (STARTTLS/TLS 1.2+, SEC-18), link validation (SEC-26) and built-in templates.
// Queued delivery is NOT here: the single path is the notify.send_email job (go/internal/core/notify), which uses SMTPSender.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

var msgSeq atomic.Uint64

type Message struct {
	To       string         `json:"to"`
	Subject  string         `json:"subject,omitempty"`
	TextBody string         `json:"text_body,omitempty"`
	Template string         `json:"template,omitempty"`
	Data     map[string]any `json:"data,omitempty"`
}

// Sender actually transmits a rendered email (SMTPSender in production, fake in tests).
type Sender interface {
	SendMessage(ctx context.Context, msg Message) error
}

// Renderer turns a template + data into (subject, textBody).
type Renderer func(template string, data map[string]any) (subject, textBody string, err error)

// DefaultSendTimeout bounds the SMTP conversation of one message.
const DefaultSendTimeout = 30 * time.Second

// SMTPSender sends mail over SMTP enforcing TLS 1.2+ and STARTTLS (SEC-18).
type SMTPSender struct {
	Host            string
	Port            string
	Username        string
	Password        string
	From            string
	BaseURL         string
	ImplicitTLS     bool // true for smtps:// (port 465)
	DialTimeout     time.Duration
	SendTimeout     time.Duration // of one message after the dial (default DefaultSendTimeout); an earlier ctx deadline wins
	AllowNoSTARTTLS bool          // ONLY for local unit tests against an in-memory mock SMTP server
	// DialControl, when set, vets the resolved address right before connect (SEC-25 / EXT H2: refuse loopback,
	// link-local/metadata IPs for an admin-chosen host; checked on the IP actually dialled, so DNS rebinding is covered).
	DialControl func(network, address string, c syscall.RawConn) error
}

// NewSMTPSender parses WEBKIT_SMTP_URL (e.g. smtp://user:pass@smtp.example.com:587 or smtps://...).
func NewSMTPSender(smtpURL, from, baseURL string) (*SMTPSender, error) {
	u, err := url.Parse(strings.TrimSpace(smtpURL))
	if err != nil {
		return nil, fmt.Errorf("smtp url: %w", err)
	}
	if u.Scheme != "smtp" && u.Scheme != "smtps" {
		return nil, fmt.Errorf("smtp url scheme must be smtp or smtps, got %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return nil, errors.New("smtp url missing host")
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "smtps" {
			port = "465"
		} else {
			port = "587"
		}
	}
	var user, pass string
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	if from == "" {
		from = user
	}
	if from == "" || hasCRLF(from) {
		return nil, errors.New("invalid smtp from address")
	}
	return &SMTPSender{
		Host:        host,
		Port:        port,
		Username:    user,
		Password:    pass,
		From:        from,
		BaseURL:     strings.TrimRight(baseURL, "/"),
		ImplicitTLS: u.Scheme == "smtps",
		DialTimeout: 15 * time.Second,
	}, nil
}

// ValidateLinks enforces SEC-26: every link field in email data must point to app.base_url.
func ValidateLinks(baseURL string, data map[string]any) error {
	if baseURL == "" || len(data) == 0 {
		return nil
	}
	bu, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || bu.Host == "" {
		return nil
	}
	for k, v := range data {
		lk := strings.ToLower(k)
		if !strings.Contains(lk, "url") && !strings.Contains(lk, "link") {
			continue
		}
		s, ok := v.(string)
		if !ok || strings.TrimSpace(s) == "" {
			continue
		}
		lu, err := url.Parse(s)
		if err != nil || !strings.EqualFold(lu.Scheme, bu.Scheme) || !strings.EqualFold(lu.Host, bu.Host) {
			return fmt.Errorf("email link %q must point to app.base_url (%s) per SEC-26", k, baseURL)
		}
	}
	return nil
}

func (s *SMTPSender) SendMessage(ctx context.Context, msg Message) error {
	if msg.To == "" || hasCRLF(msg.To) || hasCRLF(msg.Subject) {
		return errors.New("invalid email headers")
	}
	if err := ValidateLinks(s.BaseURL, msg.Data); err != nil {
		return err
	}
	addr := net.JoinHostPort(s.Host, s.Port)
	timeout := s.DialTimeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout, Control: s.DialControl}
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: s.Host,
	}

	var conn net.Conn
	var err error
	if s.ImplicitTLS {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	defer func() { _ = conn.Close() }() // Quit closes it only when the server answers QUIT
	// The whole conversation is bounded, whatever the caller's context: job handlers have no deadline, and a server
	// that accepts the connection and then goes silent would hold the worker forever.
	limit := s.SendTimeout
	if limit <= 0 {
		limit = DefaultSendTimeout
	}
	dl := time.Now().Add(limit)
	if d, ok := ctx.Deadline(); ok && d.Before(dl) {
		dl = d
	}
	_ = conn.SetDeadline(dl)
	defer context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })() // cancelled: stop waiting now
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	defer func() { _ = c.Quit() }()

	if !s.ImplicitTLS {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("smtp starttls: %w", err)
			}
		} else if !s.AllowNoSTARTTLS {
			return errors.New("smtp server does not support required STARTTLS (SEC-18)")
		}
	}

	if s.Username != "" {
		auth := smtp.PlainAuth("", s.Username, s.Password, s.Host)
		if err := c.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := c.Mail(s.From); err != nil {
		return err
	}
	if err := c.Rcpt(msg.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\n", s.From)
	fmt.Fprintf(&buf, "To: %s\r\n", msg.To)
	fmt.Fprintf(&buf, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", msg.Subject))
	fmt.Fprintf(&buf, "Date: %s\r\n", time.Now().UTC().Format(time.RFC1123Z))
	fmt.Fprintf(&buf, "Message-ID: <%d.%d@%s>\r\n", time.Now().UnixNano(), msgSeq.Add(1), s.Host)
	buf.WriteString("MIME-Version: 1.0\r\n")
	buf.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	buf.WriteString("\r\n")
	buf.WriteString(msg.TextBody)
	if _, err := w.Write(buf.Bytes()); err != nil {
		return err
	}
	return w.Close()
}

// DefaultRenderer renders built-in transactional email templates without leaking secrets (SEC-26).
func DefaultRenderer(appName string) Renderer {
	if appName == "" {
		appName = "webkit"
	}
	return func(tmpl string, data map[string]any) (string, string, error) {
		link, _ := data["link"].(string)
		if link == "" {
			link, _ = data["url"].(string)
		}
		switch tmpl {
		case "invitation":
			return fmt.Sprintf("[%s] Lời mời tham gia hệ thống", appName),
				fmt.Sprintf("Bạn được mời tham gia %s.\nTruy cập liên kết sau để kích hoạt tài khoản:\n%s\n", appName, link), nil
		case "password_reset":
			return fmt.Sprintf("[%s] Đặt lại mật khẩu", appName),
				fmt.Sprintf("Yêu cầu đặt lại mật khẩu cho tài khoản %s.\nMở liên kết sau (dùng một lần):\n%s\n", appName, link), nil
		case "email_change":
			return fmt.Sprintf("[%s] Xác nhận đổi địa chỉ email", appName),
				fmt.Sprintf("Xác nhận đổi địa chỉ email tại %s:\n%s\n", appName, link), nil
		case "new_device":
			return fmt.Sprintf("[%s] Cảnh báo đăng nhập từ thiết bị mới", appName),
				fmt.Sprintf("Tài khoản của bạn vừa đăng nhập từ một thiết bị mới trên %s.\nNếu không phải bạn, hãy thu hồi phiên ngay tại:\n%s\n", appName, link), nil
		default:
			subj, _ := data["subject"].(string)
			if subj == "" {
				subj = fmt.Sprintf("[%s] Thông báo", appName)
			}
			body, _ := data["body"].(string)
			if body == "" && link != "" {
				body = link + "\n"
			}
			return subj, body, nil
		}
	}
}

func hasCRLF(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}
