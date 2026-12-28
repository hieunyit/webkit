// Package auth implements authentication: password + MFA login, server-side sessions, CSRF, API tokens,
// passkeys (AUTH-01..17) and the middleware that puts module.Actor into the request context.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/netip"
	"net/url"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/auth/store"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/securepolicy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Config holds static settings; dynamic ones (timeouts, mfa_required) come from module.Settings when available.
type Config struct {
	BaseURL     string
	SystemName  string
	TokenPrefix string
	CookieName  string // default "__Host-session"
	IdleTimeout time.Duration
	AbsTimeout  time.Duration
	MFARequired bool
	// StepUp: admin changes need an elevated session (Reauthenticate). When false every active session counts as
	// elevated (policies.step_up, off by default).
	StepUp         bool
	WebAuthn       bool
	APITokens      bool
	TrustedProxies []netip.Prefix
	SSOMode        func() string // "off" | "optional" | "enforced"
	BreakGlass     []string      // lower-case emails allowed to use password when SSO is enforced
	TOTPKeys       *Keyring
	CSRFKey        []byte
	// CSRFOldKeys are the previous WEBKIT_KEYS_CSRF versions (EXT2 R2-S7): tokens minted before a rotation still
	// verify, new tokens use CSRFKey.
	CSRFOldKeys [][]byte
	Policy      PolicyConfig
	// Max lifetime (days) of personal / service-account API tokens: policies.personal_token_max_days, policies.sa_token_max_days.
	PersonalTokenMaxDays int
	SATokenMaxDays       int
}

// Mailer sends transactional email (A4 notify provides the real one). Never log the data.
type Mailer interface {
	Send(ctx context.Context, to, template string, data map[string]any) error
}

type noopMailer struct{ log *slog.Logger }

func (m noopMailer) Send(_ context.Context, to, template string, _ map[string]any) error {
	m.log.Warn("mailer not configured; email dropped", "template", template)
	return nil
}

// Service is the auth core. Construct with NewService.
type Service struct {
	machineCA *machineCA
	DB        *pgxpool.Pool
	Tx        module.TxRunner
	Audit     module.Audit
	Notify    module.Notifier // security notices to the user themself (NTF-02); optional
	Mailer    Mailer
	Log       *slog.Logger
	Clock     module.Clock
	Cfg       Config
	Bloom     *Bloom
	// ServiceAccountActive reports whether a service account may still use tokens; nil = always active (iam sets it).
	ServiceAccountActive func(ctx context.Context, id uuid.UUID) (bool, error)
	// IsAdmin reports admin permissions (user:manage, ...) so MFA stays mandatory for them (SEC-05); nil = only is_super_admin.
	IsAdmin  func(ctx context.Context, userID uuid.UUID) (bool, error)
	Settings module.Settings
	// Principals caches sessions and permission answers of read requests in Redis; nil = every request reads PostgreSQL.
	Principals *PrincipalCache
	wa         *webauthn.WebAuthn
}

func NewService(db *pgxpool.Pool, tx module.TxRunner, cfg Config, log *slog.Logger) (*Service, error) {
	dummyHash() // warm: the first unknown-account check must cost the same as any other (AUTH-05)
	if cfg.CookieName == "" {
		cfg.CookieName = "__Host-session"
	}
	if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = securepolicy.IdleTimeout
	}
	if cfg.AbsTimeout == 0 {
		cfg.AbsTimeout = securepolicy.AbsTimeout
	}
	if cfg.PersonalTokenMaxDays <= 0 {
		cfg.PersonalTokenMaxDays = MaxUserTokenDays
	}
	if cfg.SATokenMaxDays <= 0 {
		cfg.SATokenMaxDays = MaxSATokenDays
	}
	if cfg.Policy.Max == 0 {
		cfg.Policy = DefaultPolicy(cfg.SystemName)
	}
	if cfg.SSOMode == nil {
		cfg.SSOMode = func() string { return "off" }
	}
	if log == nil {
		log = slog.Default()
	}
	s := &Service{DB: db, Tx: tx, Cfg: cfg, Log: log, Bloom: DefaultBloom(),
		Clock: module.ClockFunc(time.Now), Mailer: noopMailer{log}}
	if cfg.WebAuthn {
		u, err := url.Parse(cfg.BaseURL)
		if err != nil {
			return nil, err
		}
		s.wa, err = webauthn.New(&webauthn.Config{RPDisplayName: cfg.SystemName, RPID: u.Hostname(), RPOrigins: []string{u.Scheme + "://" + u.Host}})
		if err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Service) now() time.Time { return s.Clock.Now() }

// SetBreachedList replaces the embedded list with a larger one (LoadBloom).
func (s *Service) SetBreachedList(b *Bloom) { s.Bloom = b }

// dbq is what a pool or a transaction offers; exported methods accept either so callers can join their own tx.
type dbq = store.DBTX

// q returns the sqlc queries bound to the pool.
func (s *Service) q() *store.Queries { return store.New(s.DB) }

// audit writes an audit entry in tx; a nil Audit (tests) is skipped.
func (s *Service) audit(ctx context.Context, tx pgx.Tx, action, targetType string, target uuid.UUID, changes map[string]any) error {
	if s.Audit == nil {
		return nil
	}
	return s.Audit.InTx(ctx, tx, module.AuditEntry{Action: action, TargetType: targetType, TargetID: target, Changes: changes})
}

// auditOutcome records a failed/denied attempt in its own transaction (AUD-02). It never masks the caller's error.
// email (the attempted login) goes to audit_pii only; userID may be uuid.Nil for unknown accounts.
func (s *Service) auditOutcome(ctx context.Context, result, action string, userID uuid.UUID, email string, meta ReqMeta, changes map[string]any) {
	rec, ok := auditport.Outcome(s.Audit)
	if !ok {
		return
	}
	ctx = audit.WithUserAgent(ctx, meta.UserAgent)
	ctx = actorctx.With(ctx, module.Actor{SubjectType: "user", ID: userID, IP: meta.IP, RequestID: meta.RequestID})
	if email != "" {
		ctx = audit.WithActorInfo(ctx, "", email)
	}
	besteffort.Do(wklog.WithLogger(ctx, s.Log), besteffort.OpOutcomeAudit,
		rec.RecordOutcome(ctx, result, module.AuditEntry{Action: action, TargetType: "user", TargetID: userID, Changes: changes}),
		"action", action, "user_id", userID.String())
}

// inTx runs fn in a transaction with an audit entry attributed to userID (for flows before an Actor exists).
func (s *Service) inTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return s.Tx.WithTx(ctx, fn)
}

func asUser(ctx context.Context, id uuid.UUID, meta ReqMeta) context.Context {
	if meta.UserAgent != "" {
		ctx = audit.WithUserAgent(ctx, meta.UserAgent) // AUD-03
	}
	if _, ok := module.ActorFrom(ctx); ok {
		return ctx
	}
	return actorctx.With(ctx, module.Actor{SubjectType: "user", ID: id, IP: meta.IP, RequestID: meta.RequestID})
}

// ReqMeta is the request context the flows need.
type ReqMeta struct {
	IP        string
	UserAgent string
	RequestID string
}

// unreadableSetting reports whether err means the stored value of key cannot be decoded, and records it if so.
func (s *Service) unreadableSetting(ctx context.Context, key string, err error) bool {
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError
	if !errors.As(err, &typeErr) && !errors.As(err, &syntaxErr) {
		return false
	}
	return besteffort.Do(wklog.WithLogger(ctx, s.Log), besteffort.OpStoredDecode, err, "kind", key)
}

// sessionPolicy is the effective core.session setting: DB override (System page) > webkit.yaml policies.* > default.
type sessionPolicy struct {
	IdleSeconds     int  `json:"idle_timeout_seconds"`
	AbsoluteSeconds int  `json:"absolute_timeout_seconds"`
	MFARequired     bool `json:"mfa_required"`
}

func (s *Service) sessionPolicy(ctx context.Context) sessionPolicy {
	p := sessionPolicy{IdleSeconds: int(s.Cfg.IdleTimeout / time.Second), AbsoluteSeconds: int(s.Cfg.AbsTimeout / time.Second), MFARequired: s.Cfg.MFARequired}
	if s.Settings != nil {
		v := p // fields missing in the stored JSON keep the yaml value
		err := s.Settings.GetInto(ctx, "core.session", &v)
		switch {
		case err == nil:
			p = v
		case s.unreadableSetting(ctx, "core.session", err):
			// What the administrator stored is unknown: take the secure side, not what yaml says.
			p.MFARequired = true
			p.IdleSeconds = int(securepolicy.Stricter(s.Cfg.IdleTimeout, securepolicy.IdleTimeout) / time.Second)
			p.AbsoluteSeconds = int(securepolicy.Stricter(s.Cfg.AbsTimeout, securepolicy.AbsTimeout) / time.Second)
		}
	}
	return p
}

func (s *Service) mfaRequired(ctx context.Context) bool { return s.sessionPolicy(ctx).MFARequired }

// passwordPolicy applies the System page setting core.password_policy (AUTH-03): min_length is the minimum for users
// without MFA (spec 15; with MFA the minimum stays 8), check_breached=false drops the common-password filter.
func (s *Service) passwordPolicy(ctx context.Context) (PolicyConfig, *Bloom) {
	pol, bloom := s.Cfg.Policy, s.Bloom
	if s.Settings != nil {
		var v struct {
			MinLength     int  `json:"min_length"`
			CheckBreached bool `json:"check_breached"`
		}
		v.CheckBreached = true
		err := s.Settings.GetInto(ctx, "core.password_policy", &v)
		switch {
		case err == nil:
			if v.MinLength >= 8 {
				pol.MinWithoutMFA = v.MinLength
				if pol.MinWithMFA > v.MinLength {
					pol.MinWithMFA = v.MinLength
				}
			}
			if !v.CheckBreached {
				bloom = nil
			}
		case s.unreadableSetting(ctx, "core.password_policy", err):
			// The stricter of yaml and the built-in rules; the breached-password check stays on.
			def := DefaultPolicy(pol.SystemName)
			pol.MinWithMFA = max(pol.MinWithMFA, def.MinWithMFA)
			pol.MinWithoutMFA = max(pol.MinWithoutMFA, def.MinWithoutMFA)
		}
	}
	return pol, bloom
}

// MFARequiredFor is the SEC-05 policy (DB setting, super admin, admin roles); exported for the sso package.
func (s *Service) MFARequiredFor(ctx context.Context, userID uuid.UUID) bool {
	super, err := s.q().UserIsSuper(ctx, userID)
	return s.mfaRequiredFor(ctx, userID, super || err != nil)
}

// MFARequiredForNew is MFARequiredFor for an account created in the caller's transaction: it has no role yet.
func (s *Service) MFARequiredForNew(ctx context.Context) bool { return s.mfaRequired(ctx) }

func (s *Service) mfaRequiredFor(ctx context.Context, userID uuid.UUID, super bool) bool {
	if s.mfaRequired(ctx) || super {
		return true
	}
	if s.IsAdmin != nil {
		ok, err := s.IsAdmin(ctx, userID)
		return err != nil || ok
	}
	return false
}

// Do runs fn in a transaction (exported for me/sso).
func (s *Service) Do(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return s.Tx.WithTx(ctx, fn)
}

// Auditf writes an audit entry in tx (no-op when no Audit is wired, e.g. unit tests).
func (s *Service) Auditf(ctx context.Context, tx pgx.Tx, action, targetType string, target uuid.UUID, changes map[string]any) error {
	return s.audit(ctx, tx, action, targetType, target, changes)
}

// AsUser puts a user Actor in ctx for flows that run before authentication completes (SSO callback).
func AsUser(ctx context.Context, id uuid.UUID, meta ReqMeta) context.Context {
	return asUser(ctx, id, meta)
}

// SessionPublicID is the opaque id shown in /me/sessions (first 16 bytes of the stored hash).
func SessionPublicID(h []byte) uuid.UUID { return uuidFromHash(h) }

// UserIsActive reports whether the user exists with status active (EXT M5: re-checked when a pending SSO link is
// confirmed, since the account may have been locked or disabled after the IdP callback).
func (s *Service) UserIsActive(ctx context.Context, userID uuid.UUID) (bool, error) {
	u, err := s.userByID(ctx, userID)
	if err != nil {
		if db.IsNoRows(err) {
			return false, nil
		}
		return false, err
	}
	return u.Status == "active", nil
}
