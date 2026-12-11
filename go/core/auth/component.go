package auth

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// Module is the core auth module. Register with App.UseCore(auth.Component(cfg)) and add
// comp.Middleware to App.Middleware after request-id/logging (see docs/progress/A2.md).
type Module struct {
	module.Base
	cfg *config.Config
	svc *Service
	// Hooks the wiring (A7) may set before Init.
	SSOMode func() string
	Mailer  Mailer
	Hooks   func(*Service)
}

func Component(cfg *config.Config) *Module { return &Module{cfg: cfg} }

func (c *Module) Name() string { return "auth" }
func (c *Module) IsCore()      {}

// Service is valid after Init.
func (c *Module) Service() *Service { return c.svc }

// Middleware is the authentication middleware (cookie + Bearer). Safe to pass to App.Middleware before Init.
func (c *Module) Middleware(next http.Handler) http.Handler {
	var h http.Handler
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h == nil || c.svc == nil {
			if c.svc == nil {
				apierr.Write(w, r, apierr.New("unavailable"))
				return
			}
			h = c.svc.Middleware(next)
		}
		h.ServeHTTP(w, r)
	})
}

func (c *Module) Init(ctx context.Context, d module.Deps) error {
	apierr.Register("invalid_token", 422, "Liên kết không hợp lệ hoặc đã hết hạn")
	apierr.Register("weak_password", 422, "Mật khẩu quá yếu")
	apierr.Register("breached_password", 422, "Mật khẩu nằm trong danh sách bị lộ")
	cfg := c.cfg
	keys, err := ParseKeyring(os.Getenv("WEBKIT_KEYS_TOTP"))
	if err != nil {
		return errors.New("WEBKIT_KEYS_TOTP: " + err.Error())
	}
	csrf, err := ParseKeyring(os.Getenv("WEBKIT_KEYS_CSRF"))
	if err != nil {
		return errors.New("WEBKIT_KEYS_CSRF: " + err.Error())
	}
	var proxies []netip.Prefix
	for _, p := range cfg.List("server.trusted_proxies", nil) {
		if pf, err := netip.ParsePrefix(strings.TrimSpace(p)); err == nil {
			proxies = append(proxies, pf)
		}
	}
	sc := Config{BaseURL: cfg.App.BaseURL, SystemName: cfg.App.Name, TokenPrefix: cfg.App.TokenPrefix,
		IdleTimeout: cfg.Policies.SessionIdle, AbsTimeout: cfg.Policies.SessionAbsolute, // policies.session_idle / session_absolute (initial values)
		PersonalTokenMaxDays: cfg.Policies.PersonalTokenMaxDays, SATokenMaxDays: cfg.Policies.SATokenMaxDays,
		MFARequired: cfg.Policies.MFARequired || !cfg.Loaded(), WebAuthn: cfg.Feature("webauthn"), APITokens: cfg.Feature("api_tokens"),
		TrustedProxies: proxies, SSOMode: c.SSOMode, TOTPKeys: keys, CSRFKey: csrf.Key(csrf.Current())}
	for _, e := range cfg.List("sso.break_glass_users", nil) {
		sc.BreakGlass = append(sc.BreakGlass, strings.ToLower(strings.TrimSpace(e)))
	}
	s, err := NewService(d.DB, d.Tx, sc, d.Log)
	if err != nil {
		return err
	}
	s.Audit, s.Settings = d.Audit, d.Settings
	if d.Clock != nil {
		s.Clock = d.Clock
	}
	if c.Mailer != nil {
		s.Mailer = c.Mailer
	}
	if c.Hooks != nil {
		c.Hooks(s)
	}
	c.svc = s
	return nil
}

func (c *Module) AuditActions() []module.AuditAction {
	var out []module.AuditAction
	for _, a := range []string{"auth.login", "auth.login_failed", "auth.mfa_failed", "auth.logout", "auth.password_changed", "auth.password_reset", "auth.invitation_accepted",
		"auth.mfa_enrolled", "auth.mfa_factor_added", "auth.mfa_factor_removed", "auth.mfa_reset", "auth.recovery_codes_regenerated",
		"auth.reauthenticated", "auth.session_revoked", "auth.email_change_requested", "auth.email_changed", "auth.api_token_created",
		"auth.api_token_revoked", "auth.admin_created", "me.profile_updated", "me.preferences_updated"} {
		out = append(out, module.AuditAction{Code: a, Label: module.I18n{"vi": a, "en": a}})
	}
	return out
}

// SetService injects a prebuilt Service (tests, or a wiring that builds it itself).
func (c *Module) SetService(s *Service) { c.svc = s }
