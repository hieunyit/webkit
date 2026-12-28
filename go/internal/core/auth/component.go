package auth

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Module is the core auth module. Register with App.UseCore(auth.Component(cfg)) and add
// comp.Middleware to App.Middleware after request-id/logging (see docs/internal/progress/A2.md).
type Module struct {
	module.Base
	cfg *config.Config
	svc *Service
	// Hooks the wiring (A7) may set before Init.
	SSOMode func() string
	Mailer  Mailer
	Hooks   func(*Service)
	mu      sync.Mutex // guards svc between Init and the first requests
}

func Component(cfg *config.Config) *Module { return &Module{cfg: cfg} }

func (c *Module) Name() string { return "auth" }
func (c *Module) IsCore()      {}

func (c *Module) Jobs() []module.JobHandler {
	return []module.JobHandler{{Name: "auth.human_tx_proof_cleanup", Schedule: "*/15 * * * *", Handle: func(ctx context.Context, _ module.Job) error {
		s := c.svcLoad()
		// Independent: a failure of one cleanup never skips the other.
		_, herr := s.CleanupHumanProofs(ctx)
		_, merr := s.CleanupMachineProofs(ctx)
		return errors.Join(herr, merr)
	}}}
}

// Service is valid after Init.
func (c *Module) Service() *Service { return c.svcLoad() }

// Middleware is the authentication middleware (cookie + Bearer). Safe to pass to App.Middleware before Init.
// The inner handler is built once, race-free (EXT2 R2-S7: the previous lazy init wrote a shared variable from
// concurrent requests).
func (c *Module) Middleware(next http.Handler) http.Handler {
	var h atomic.Pointer[http.Handler]
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hp := h.Load()
		if hp == nil {
			mu.Lock()
			if hp = h.Load(); hp == nil {
				svc := c.svcLoad()
				if svc == nil {
					mu.Unlock()
					apierr.Write(w, r, apierr.New("unavailable"))
					return
				}
				built := svc.Middleware(next)
				hp = &built
				h.Store(hp)
			}
			mu.Unlock()
		}
		(*hp).ServeHTTP(w, r)
	})
}

func (c *Module) svcLoad() *Service {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.svc
}

func (c *Module) Init(ctx context.Context, d module.Deps) error {
	apierr.Register("invalid_token", 422, "Invalid or expired link")
	apierr.Register("weak_password", 422, "Password is too weak")
	apierr.Register("breached_password", 422, "Password appears in a breach list")
	cfg := c.cfg
	keys, err := ParseKeyring(os.Getenv("WEBKIT_KEYS_TOTP"))
	if err != nil {
		return errors.New("WEBKIT_KEYS_TOTP: " + err.Error())
	}
	csrf, err := ParseKeyring(os.Getenv("WEBKIT_KEYS_CSRF"))
	if err != nil {
		return errors.New("WEBKIT_KEYS_CSRF: " + err.Error())
	}
	proxies := cfg.Server.TrustedProxyPrefixes
	if len(proxies) == 0 { // a Config built without Load (tests) has only the raw list
		proxies = middleware.ParseTrustedProxies(cfg.List("server.trusted_proxies", nil))
	}
	sc := Config{BaseURL: cfg.App.BaseURL, SystemName: cfg.App.Name, TokenPrefix: cfg.App.TokenPrefix,
		IdleTimeout: cfg.Policies.SessionIdle, AbsTimeout: cfg.Policies.SessionAbsolute, // policies.session_idle / session_absolute (initial values)
		PersonalTokenMaxDays: cfg.Policies.PersonalTokenMaxDays, SATokenMaxDays: cfg.Policies.SATokenMaxDays,
		MFARequired: cfg.Policies.MFARequired || !cfg.Loaded(), StepUp: cfg.Bool("policies.step_up", false) || !cfg.Loaded(), WebAuthn: cfg.Feature("webauthn"), APITokens: cfg.Feature("api_tokens"),
		TrustedProxies: proxies, SSOMode: c.SSOMode, TOTPKeys: keys, CSRFKey: csrf.Key(csrf.Current())}
	for _, v := range csrf.Versions() {
		if v != csrf.Current() {
			sc.CSRFOldKeys = append(sc.CSRFOldKeys, csrf.Key(v))
		}
	}
	for _, e := range cfg.List("sso.break_glass_users", nil) {
		sc.BreakGlass = append(sc.BreakGlass, strings.ToLower(strings.TrimSpace(e)))
	}
	s, err := NewService(d.DB, d.Tx, sc, d.Log)
	if err != nil {
		return err
	}
	s.Audit, s.Settings, s.Notify = d.Audit, d.Settings, d.Notify
	if err := s.LoadMachineCA(cfg.MachineCA.File, cfg.MachineCA.KeyFile); err != nil {
		return err
	}
	if d.Clock != nil {
		s.Clock = d.Clock
	}
	if c.Mailer != nil {
		s.Mailer = c.Mailer
	}
	if c.Hooks != nil {
		c.Hooks(s)
	}
	c.mu.Lock()
	c.svc = s
	c.mu.Unlock()
	return nil
}

func (c *Module) AuditActions() []module.AuditAction {
	a := func(code, vi, en string) module.AuditAction {
		return module.AuditAction{Code: code, Label: module.I18n{"vi": vi, "en": en}}
	}
	return []module.AuditAction{
		a("auth.machine_issued", "Cấp chứng thư máy", "Machine credential issued"),
		a("auth.login", "Đăng nhập", "Signed in"),
		a("auth.login_failed", "Đăng nhập thất bại", "Sign-in failed"),
		a("auth.mfa_failed", "Nhập sai mã xác thực", "MFA code rejected"),
		a("auth.logout", "Đăng xuất", "Signed out"),
		a("auth.password_changed", "Đổi mật khẩu", "Password changed"),
		a("auth.password_reset", "Đặt lại mật khẩu", "Password reset"),
		a("auth.invitation_accepted", "Chấp nhận lời mời", "Invitation accepted"),
		a("auth.mfa_enrolled", "Đăng ký xác thực hai lớp", "MFA enrolled"),
		a("auth.mfa_factor_added", "Thêm yếu tố xác thực", "MFA factor added"),
		a("auth.mfa_factor_removed", "Gỡ yếu tố xác thực", "MFA factor removed"),
		a("auth.mfa_reset", "Đặt lại xác thực hai lớp", "MFA reset"),
		a("auth.recovery_codes_regenerated", "Tạo lại mã khôi phục", "Recovery codes regenerated"),
		a("auth.reauthenticated", "Xác thực lại", "Re-authenticated"),
		a("auth.session_revoked", "Thu hồi phiên", "Session revoked"),
		a("auth.email_change_requested", "Yêu cầu đổi email", "Email change requested"),
		a("auth.email_changed", "Đổi email", "Email changed"),
		a("auth.api_token_created", "Tạo token API", "API token created"),
		a("auth.api_token_revoked", "Thu hồi token API", "API token revoked"),
		a("auth.admin_created", "Tạo quản trị viên đầu tiên", "First administrator created"),
		a("me.profile_updated", "Cập nhật hồ sơ cá nhân", "Own profile updated"),
		a("me.preferences_updated", "Cập nhật tuỳ chọn cá nhân", "Own preferences updated"),
		a(AuditHumanTxAuthorized, "Cấp quyền thao tác người dùng cho plugin", "Plugin human authorization granted").
			WithFields("plugin", "permission", "require_elevated"),
		a(AuditHumanTxDenied, "Từ chối quyền thao tác người dùng cho plugin", "Plugin human authorization denied").
			WithFields("plugin", "permission", "require_elevated", "reason"),
	}
}

// SetService injects a prebuilt Service (tests, or a wiring that builds it itself).
func (c *Module) SetService(s *Service) {
	c.mu.Lock()
	c.svc = s
	c.mu.Unlock()
}
