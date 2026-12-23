// Package settings implements SET-02/SET-03: system settings with module schema validation,
// ETag optimistic concurrency, SMTP password redaction, relaxed security default warnings, and test email.
package settings

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/settings/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/platform/securepolicy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/validate"
)

func init() {
}

type SecurityWarning struct {
	Code    string      `json:"code"`
	Setting string      `json:"setting"`
	Message module.I18n `json:"message"`
}

type SettingsResponse struct {
	Sections map[string]map[string]any `json:"sections"`
	Warnings []SecurityWarning         `json:"warnings"`
	Version  int64                     `json:"version"`
}

type Service struct {
	DB            *pgxpool.Pool
	Tx            module.TxRunner
	Audit         module.Audit
	Jobs          module.Jobs
	Clock         module.Clock
	ElevatedCheck func(ctx context.Context) bool

	// Cfg is the loaded webkit.yaml (nil in isolated tests). Priority of a setting value: DB override (edited on
	// the System page) > value derived from webkit.yaml (spec 8.1 "giá trị ban đầu") > SettingDef.Default.
	Cfg *config.Config

	// RuntimeWarnings (optional) adds relaxed-configuration warnings that come from the process configuration
	// rather than from settings, e.g. api.validate_requests not enforced (DECISIONS N3); the app sets it.
	RuntimeWarnings func() []SecurityWarning

	mu      sync.RWMutex
	cache   valueCache // short-TTL read cache of GetSettingValue (PERF G6b)
	defs    map[string]module.SettingDef
	initial map[string]json.RawMessage
	// gate and pluginKeys (P5): settings declared by a plugin are served only by /plugins/{id}/settings (gated,
	// secrets env-only); the core /settings endpoints neither list nor accept them.
	gate       plugingate.Gate
	pluginKeys map[string]string // key -> plugin id
}

// coreOwned reports whether key is served by the core /settings endpoints (not a plugin's setting).
func (s *Service) coreOwned(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, plugin := s.pluginKeys[key]
	return !plugin
}

// IsSecretSchema: a setting marked x-secret, writeOnly or format password is environment-only (SEC-06): never
// returned by an API, refused on write (secret_env_only).
func IsSecretSchema(schema []byte) bool {
	var m map[string]any
	if json.Unmarshal(schema, &m) != nil {
		return false
	}
	if b, _ := m["x-secret"].(bool); b {
		return true
	}
	if b, _ := m["writeOnly"].(bool); b {
		return true
	}
	f, _ := m["format"].(string)
	return f == "password"
}

// InitialFromConfig maps webkit.yaml keys (spec 8.1) to the initial value of runtime settings.
func InitialFromConfig(c *config.Config) map[string]json.RawMessage {
	if !c.Loaded() {
		return nil
	}
	enc := func(v any) json.RawMessage { b, _ := json.Marshal(v); return b } //nolint:errcheck // maps of ints, bools and strings cannot fail to marshal
	out := map[string]json.RawMessage{
		"core.session": enc(map[string]any{
			"idle_timeout_seconds":     int(c.Policies.SessionIdle / time.Second),
			"absolute_timeout_seconds": int(c.Policies.SessionAbsolute / time.Second),
			"mfa_required":             c.Policies.MFARequired,
		}),
		"core.audit": enc(map[string]any{
			"retention_months": c.Audit.RetentionMonths,
			"tamper_evidence":  c.Audit.TamperEvidence != "" && c.Audit.TamperEvidence != "none",
			"forward":          c.Audit.Forward != "",
		}),
		"core.privacy":                enc(map[string]any{"notice_enabled": c.Privacy.Notice}),
		"policies.inactive_lock_days": enc(c.Policies.InactiveLockDays),
	}
	// core.smtp.from is a bare address (format: email); smtp.from may carry a display name ("Webkit <noreply@example.com>").
	if a, err := mail.ParseAddress(c.SMTP.From); err == nil {
		if addr, ok := validate.NormalizeEmail(a.Address); ok {
			out["core.smtp"] = enc(map[string]any{"host": "", "port": 587, "username": "", "from": addr, "tls_mode": "starttls"})
		}
	}
	brandName := strings.TrimSpace(c.App.Name)
	if brandName == "" {
		brandName = "Webkit"
	}
	brandLogo := strings.TrimSpace(c.Brand.Logo)
	if brandLogo == "" {
		brandLogo = "/brand/logo.svg"
	}
	brandPrimary := strings.TrimSpace(c.Brand.Primary)
	if brandPrimary == "" {
		brandPrimary = "#2563eb"
	}
	out["core.brand"] = enc(map[string]any{"name": brandName, "logo": brandLogo, "primary": brandPrimary})
	return out
}

// defaultFor returns the initial value of key: yaml-derived when present, else the registered default.
func (s *Service) defaultFor(key string, def module.SettingDef) json.RawMessage {
	if raw, ok := s.initial[key]; ok {
		return raw
	}
	return def.Default
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) q() *store.Queries { return store.New(s.DB) }

// version reads the settings ETag counter; it is 1 when no database is connected or the row is unreadable.
func (s *Service) version(ctx context.Context) int64 {
	if s.DB == nil {
		return 1
	}
	if v, err := s.q().GetSettingsVersion(ctx); err == nil {
		return v
	}
	return 1
}

// Get implements module.Settings: returns DB override or SettingDef default.
func (s *Service) Get(ctx context.Context, key string) (json.RawMessage, error) {
	s.mu.RLock()
	def, known := s.defs[key]
	def.Default = s.defaultFor(key, def)
	s.mu.RUnlock()
	if !known {
		return nil, module.ErrNotFound
	}
	if s.DB != nil {
		raw, found, hit := s.cache.get(key)
		if !hit {
			v, err := s.q().GetSettingValue(ctx, key)
			switch {
			case err == nil:
				raw, found = v, true
			case db.IsNoRows(err):
				raw, found = nil, false
			default:
				return nil, err
			}
			s.cache.put(key, raw, found)
		}
		if found {
			return append(json.RawMessage(nil), raw...), nil
		}
	}
	if len(def.Default) == 0 {
		return json.RawMessage("{}"), nil
	}
	return append(json.RawMessage(nil), def.Default...), nil
}

// GetInto implements module.Settings.
func (s *Service) GetInto(ctx context.Context, key string, into any) error {
	raw, err := s.Get(ctx, key)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// SecurityWarnings computes warnings when security defaults are relaxed (SET-03).
func (s *Service) SecurityWarnings(ctx context.Context) []SecurityWarning {
	var out []SecurityWarning
	var sess struct {
		MFARequired bool `json:"mfa_required"`
	}
	if err := s.GetInto(ctx, "core.session", &sess); err == nil && !sess.MFARequired {
		out = append(out, SecurityWarning{
			Code:    "mfa_not_required",
			Setting: "core.session.mfa_required",
			Message: module.I18n{
				"vi": "Cảnh báo: Bắt buộc MFA đang tắt (mfa_required = false)",
				"en": "Warning: Mandatory MFA is disabled (mfa_required = false)",
			},
		})
	}
	var pw struct {
		MinLength     int  `json:"min_length"`
		CheckBreached bool `json:"check_breached"`
	}
	if err := s.GetInto(ctx, "core.password_policy", &pw); err == nil {
		if pw.MinLength < 12 {
			out = append(out, SecurityWarning{
				Code:    "weak_password_min_length",
				Setting: "core.password_policy.min_length",
				Message: module.I18n{
					"vi": "Cảnh báo: Độ dài mật khẩu tối thiểu dưới 12 ký tự",
					"en": "Warning: Minimum password length is below 12 characters",
				},
			})
		}
		if !pw.CheckBreached {
			out = append(out, SecurityWarning{
				Code:    "breached_password_check_disabled",
				Setting: "core.password_policy.check_breached",
				Message: module.I18n{
					"vi": "Cảnh báo: Kiểm tra mật khẩu lộ lọt đang tắt",
					"en": "Warning: Breached password check is disabled",
				},
			})
		}
	}
	var lock int
	if err := s.GetInto(ctx, "policies.inactive_lock_days", &lock); err == nil && lock <= 0 {
		out = append(out, SecurityWarning{
			Code:    "inactive_lock_disabled",
			Setting: "policies.inactive_lock_days",
			Message: module.I18n{
				"vi": "Cảnh báo: Khoá tài khoản không hoạt động đang tắt (inactive_lock_days = 0)",
				"en": "Warning: Inactive account locking is disabled (inactive_lock_days = 0)",
			},
		})
	}
	if s.RuntimeWarnings != nil {
		out = append(out, s.RuntimeWarnings()...)
	}
	if out == nil {
		out = []SecurityWarning{}
	}
	return out
}

func (s *Service) isElevated(ctx context.Context) bool {
	if s.ElevatedCheck != nil {
		return s.ElevatedCheck(ctx)
	}
	a, ok := module.ActorFrom(ctx)
	if !ok || a.SessionID == uuid.Nil || s.DB == nil {
		return false
	}
	return ElevatedSession(ctx, s.DB, a.ID, s.now())
}

// ElevatedSession reports whether userID has an active session that re-authenticated (step-up) and whose
// elevation has not expired at now. Shared with the privacy component.
func ElevatedSession(ctx context.Context, db store.DBTX, userID uuid.UUID, now time.Time) bool {
	until, err := store.New(db).GetElevatedUntil(ctx, store.GetElevatedUntilParams{UserID: userID, Now: now})
	return err == nil && until != nil && until.After(now)
}

func (s *Service) snapshot(ctx context.Context) (*SettingsResponse, error) {
	ver := s.version(ctx)
	overrides := map[string]json.RawMessage{}
	if s.DB != nil {
		rows, err := s.q().ListSettings(ctx)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			overrides[row.Key] = json.RawMessage(row.Value)
		}
	}

	s.mu.RLock()
	defs := make(map[string]module.SettingDef, len(s.defs))
	for k, d := range s.defs {
		defs[k] = d
	}
	s.mu.RUnlock()

	sections := map[string]map[string]any{}
	for key, def := range defs {
		if !s.coreOwned(key) || IsSecretSchema(def.Schema) { // plugin settings: /plugins/{id}/settings; secrets: env only
			continue
		}
		raw := s.defaultFor(key, def)
		if ov, ok := overrides[key]; ok {
			raw = ov
		}
		var val any
		if len(raw) > 0 {
			var err error
			if val, err = decodeSetting(key, raw); err != nil {
				s.recordUnreadable(ctx, key, err)
				val = s.enforcedValue(key, raw, def)
			}
		}
		// Never expose SMTP password (SET-02).
		if key == "core.smtp" {
			if m, ok := val.(map[string]any); ok {
				delete(m, "password") // legacy rows; the SMTP password only lives in WEBKIT_SMTP_URL (SEC-06)
				m["has_password"] = s.Cfg != nil && smtpURLHasPassword(s.Cfg.SMTP.URL)
				val = m
			}
		}
		sec, field, ok := strings.Cut(key, ".")
		if !ok {
			sec, field = "core", key
		}
		if sections[sec] == nil {
			sections[sec] = map[string]any{}
		}
		sections[sec][field] = val
	}
	return &SettingsResponse{
		Sections: sections,
		Warnings: s.SecurityWarnings(ctx),
		Version:  ver,
	}, nil
}

// Module is the core system settings component.
type Module struct {
	module.Base
	svc *Service
}

func New() *Module {
	return &Module{svc: &Service{defs: map[string]module.SettingDef{}}}
}

func Component() module.Module { return New() }

func (m *Module) Name() string      { return "settings" }
func (m *Module) IsCore()           {}
func (m *Module) Service() *Service { return m.svc }

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{
			Code:         "system:manage",
			Description:  module.I18n{"vi": "Quản trị cài đặt hệ thống", "en": "Manage system settings"},
			GlobalOnly:   true,
			DefaultRoles: []string{module.RoleSuperAdmin},
		},
	}
}

func (m *Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		{Code: "settings.update", Label: module.I18n{"vi": "Cập nhật cài đặt hệ thống", "en": "Update system settings"}},
		{Code: "settings.test_email", Label: module.I18n{"vi": "Gửi email thử nghiệm", "en": "Send test email"}},
	}
}

// Setting schemas (JSON Schema subset, see schema.go). They are mirrored field for field by the Settings* schemas of
// api/core.openapi.yaml (GET/PATCH /settings): change both together. Every field is required after the merge-patch, so
// a patch can neither remove a field (null) nor leave the value half-defined.
const (
	i18nMessage = `{"type":"object","additionalProperties":false,"required":["vi","en"],"properties":{"vi":{"type":"string","maxLength":500},"en":{"type":"string","maxLength":500}}}`

	schemaBrand          = `{"type":"object","additionalProperties":false,"required":["name","logo","primary"],"properties":{"name":{"type":"string","minLength":1,"maxLength":80},"logo":{"type":"string","maxLength":262144},"primary":{"type":"string","maxLength":7,"pattern":"^$|^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$"}}}`
	schemaPasswordPolicy = `{"type":"object","additionalProperties":false,"required":["min_length","check_breached","max_age_days"],"properties":{"min_length":{"type":"integer","minimum":8,"maximum":128},"check_breached":{"type":"boolean"},"max_age_days":{"type":"integer","minimum":0,"maximum":3650}}}` // #nosec G101 -- a JSON Schema, not a credential
	schemaSession        = `{"type":"object","additionalProperties":false,"required":["idle_timeout_seconds","absolute_timeout_seconds","mfa_required"],"properties":{"idle_timeout_seconds":{"type":"integer","minimum":60,"maximum":86400},"absolute_timeout_seconds":{"type":"integer","minimum":300,"maximum":604800},"mfa_required":{"type":"boolean"}}}`
	schemaSMTP           = `{"type":"object","additionalProperties":false,"required":["host","port","username","from","tls_mode"],"properties":{"host":{"type":"string","maxLength":253,"pattern":"^$|^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$"},"port":{"type":"integer","minimum":1,"maximum":65535},"username":{"type":"string","maxLength":256},"from":{"anyOf":[{"type":"string","format":"email","maxLength":254},{"type":"string","maxLength":0}]},"tls_mode":{"type":"string","enum":["starttls","tls","none"]}}}`
	schemaBanner         = `{"type":"object","additionalProperties":false,"required":["enabled","level","message"],"properties":{"enabled":{"type":"boolean"},"level":{"type":"string","enum":["info","warning","critical"]},"message":` + i18nMessage + `}}`
	schemaMaintenance    = `{"type":"object","additionalProperties":false,"required":["enabled","message"],"properties":{"enabled":{"type":"boolean"},"message":` + i18nMessage + `}}`
	schemaAudit          = `{"type":"object","additionalProperties":false,"required":["retention_months","tamper_evidence","forward"],"properties":{"retention_months":{"type":"integer","minimum":1,"maximum":120},"tamper_evidence":{"type":"boolean"},"forward":{"type":"boolean"}}}`
	schemaPrivacy        = `{"type":"object","additionalProperties":false,"required":["notice_enabled"],"properties":{"notice_enabled":{"type":"boolean"}}}`
	schemaMCP            = `{"type":"object","additionalProperties":false,"required":["is_enabled"],"properties":{"is_enabled":{"type":"boolean"}}}`
)

func (m *Module) Settings() []module.SettingDef {
	return []module.SettingDef{
		{
			Key:     "core.brand",
			Label:   module.I18n{"vi": "Thương hiệu", "en": "Branding"},
			Default: []byte(`{"name":"Webkit","logo":"/brand/logo.svg","primary":"#2563eb"}`),
			Schema:  []byte(schemaBrand),
		},
		{
			Key:     "core.password_policy",
			Label:   module.I18n{"vi": "Chính sách mật khẩu", "en": "Password policy"},
			Default: []byte(`{"min_length":12,"check_breached":true,"max_age_days":0}`),
			Schema:  []byte(schemaPasswordPolicy),
		},
		{
			Key:     "core.session",
			Label:   module.I18n{"vi": "Phiên làm việc", "en": "Session policy"},
			Default: []byte(`{"idle_timeout_seconds":1800,"absolute_timeout_seconds":28800,"mfa_required":true}`),
			Schema:  []byte(schemaSession),
		},
		{
			Key:     "core.smtp",
			Label:   module.I18n{"vi": "Máy chủ SMTP", "en": "SMTP server"},
			Default: []byte(`{"host":"","port":587,"username":"","from":"","tls_mode":"starttls"}`),
			Schema:  []byte(schemaSMTP),
		},
		{
			Key:     "core.banner",
			Label:   module.I18n{"vi": "Biểu ngữ thông báo", "en": "System banner"},
			Default: []byte(`{"enabled":false,"level":"info","message":{"vi":"","en":""}}`),
			Schema:  []byte(schemaBanner),
		},
		{
			Key:     "core.maintenance",
			Label:   module.I18n{"vi": "Chế độ bảo trì", "en": "Maintenance mode"},
			Default: []byte(`{"enabled":false,"message":{"vi":"","en":""}}`),
			Schema:  []byte(schemaMaintenance),
		},
		{
			Key:     "core.audit",
			Label:   module.I18n{"vi": "Nhật ký audit", "en": "Audit settings"},
			Default: []byte(`{"retention_months":12,"tamper_evidence":true,"forward":false}`),
			Schema:  []byte(schemaAudit),
		},
		{
			Key:     "core.privacy",
			Label:   module.I18n{"vi": "Quyền riêng tư", "en": "Privacy settings"},
			Default: []byte(`{"notice_enabled":true}`),
			Schema:  []byte(schemaPrivacy),
		},
		{
			Key:     "core.mcp",
			Label:   module.I18n{"vi": "MCP", "en": "MCP"},
			Default: []byte(`{"is_enabled":false}`),
			Schema:  []byte(schemaMCP),
		},
	}
}

// checkSMTP enforces SEC-06/SEC-18 on the core.smtp setting: no password in the DB, tls_mode none only in dev.
func (s *Service) checkSMTP(v any) *apierr.FieldError {
	mp, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if _, has := mp["password"]; has {
		e := apierr.Field("/core/smtp/password", "forbidden", "The SMTP password can only be set through WEBKIT_SMTP_URL")
		return &e
	}
	if mode, _ := mp["tls_mode"].(string); mode == "none" && (s.Cfg == nil || !s.Cfg.IsDev()) {
		e := apierr.Field("/core/smtp/tls_mode", "forbidden", "tls_mode=none is only allowed when app.deploy_env=dev")
		return &e
	}
	return nil
}

func smtpURLHasPassword(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User == nil {
		return false
	}
	p, ok := u.User.Password()
	return ok && p != ""
}

func (m *Module) Provide(d *module.Deps) error {
	d.Settings = m.svc
	return nil
}

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	m.svc.defs = map[string]module.SettingDef{}
	for _, sd := range r.Settings {
		m.svc.defs[sd.Key] = sd
	}
	m.svc.pluginKeys = map[string]string{}
	for _, mod := range r.Modules {
		if m.svc.gate == nil || !m.svc.gate.IsPlugin(mod.Name()) {
			continue
		}
		for _, sd := range mod.Settings() {
			m.svc.pluginKeys[sd.Key] = mod.Name()
		}
	}
	return nil
}

// SetPluginGate implements plugingate.Aware (P5): plugin settings are left to /plugins/{id}/settings.
func (m *Module) SetPluginGate(g plugingate.Gate) {
	m.svc.mu.Lock()
	m.svc.gate = g
	m.svc.mu.Unlock()
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Audit = d.Audit
	m.svc.Jobs = d.Jobs
	m.svc.Clock = d.Clock
	if root := config.RootOf(d.Config); root != nil {
		m.svc.Cfg = root
		m.svc.initial = InitialFromConfig(root)
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	r.GET("/settings", m.handleGet, module.Require("system:manage"))
	r.PATCH("/settings", m.handlePatch, module.Require("system:manage"), module.MergePatch())
	r.POST("/settings:testEmail", m.handleTestEmail, module.Require("system:manage"))
}

func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
	snap, err := m.svc.snapshot(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	tag := etag.Format(snap.Version)
	if strings.TrimSpace(r.Header.Get("If-None-Match")) == tag {
		w.Header().Set("ETag", tag)
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, snap)
}

func (m *Module) handlePatch(w http.ResponseWriter, r *http.Request) {
	if !m.svc.isElevated(r.Context()) {
		httpx.Fail(w, r, apierr.New("reauthentication_required"))
		return
	}
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/merge-patch+json") {
		httpx.Fail(w, r, apierr.New("unsupported_media_type"))
		return
	}
	var patch map[string]map[string]any
	if err := httpx.DecodeMergePatch(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	curVer := m.svc.version(r.Context())
	if err := etag.CheckIfMatch(r, curVer); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	a, _ := module.ActorFrom(r.Context())
	var ferrs []apierr.FieldError
	merged := map[string]json.RawMessage{}
	auditDiff := map[string]any{}
	var reset []string

	for sec, fields := range patch {
		for field, patchVal := range fields {
			key := sec + "." + field
			m.svc.mu.RLock()
			def, known := m.svc.defs[key]
			m.svc.mu.RUnlock()
			if !known || !m.svc.coreOwned(key) { // P5: a plugin's setting is changed through /plugins/{id}/settings
				ferrs = append(ferrs, apierr.Field("/"+sec+"/"+field, "unknown_field", "Unknown setting"))
				continue
			}
			if IsSecretSchema(def.Schema) {
				ferrs = append(ferrs, apierr.Field("/"+sec+"/"+field, "secret_env_only", "Secrets are set through environment variables only"))
				continue
			}
			if patchVal == nil { // RFC 7396: null removes the override, the key falls back to its default
				reset = append(reset, key)
				auditDiff[key] = nil
				continue
			}
			curVal, err := m.svc.mergeBase(r.Context(), key, def, patchVal)
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			if key == "core.smtp" {
				if cm, ok := curVal.(map[string]any); ok {
					delete(cm, "password") // legacy plaintext row must not be carried over (SEC-06)
					delete(cm, "has_password")
				}
			}
			// has_password is read-only (GET only): sending it is an unknown field (422), as in the OpenAPI schema.
			nextVal := mergeValue(curVal, patchVal)
			if errs := validateAgainstSchema("/"+sec+"/"+field, def.Schema, nextVal); len(errs) > 0 {
				ferrs = append(ferrs, errs...)
				continue
			}
			if key == "core.smtp" {
				if e := m.svc.checkSMTP(nextVal); e != nil {
					ferrs = append(ferrs, *e)
					continue
				}
			}
			if key == "core.brand" {
				if e := checkBrand(nextVal); e != nil {
					ferrs = append(ferrs, *e)
					continue
				}
			}
			b, err := json.Marshal(nextVal)
			if err != nil {
				ferrs = append(ferrs, apierr.Field("/"+sec+"/"+field, "invalid_format", "Invalid value"))
				continue
			}
			merged[key] = b
			auditDiff[key] = nextVal
		}
	}
	if len(ferrs) > 0 {
		httpx.Fail(w, r, apierr.Validation(ferrs...))
		return
	}

	now := m.svc.now()
	err := m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.BumpSettingsVersion(r.Context(), store.BumpSettingsVersionParams{Now: now, Version: curVer})
		if err != nil {
			return err
		}
		if n == 0 {
			return apierr.New("etag_mismatch")
		}
		for k, v := range merged {
			if err := q.UpsertSetting(r.Context(), store.UpsertSettingParams{Key: k, Value: v, UpdatedBy: &a.ID, UpdatedAt: now}); err != nil {
				return err
			}
		}
		for _, k := range reset {
			if err := q.DeleteSetting(r.Context(), k); err != nil {
				return err
			}
		}
		if m.svc.Audit != nil {
			if err := m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{
				Action:     "settings.update",
				TargetType: "settings",
				Changes:    auditDiff,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	m.svc.cache.invalidate() // after commit: this instance sees the change at once, others within cacheTTL
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	snap, err := m.svc.snapshot(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, snap.Version)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, snap)
}

func (m *Module) handleTestEmail(w http.ResponseWriter, r *http.Request) {
	var body struct {
		To string `json:"to"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var ok bool
	if body.To, ok = validate.NormalizeEmail(body.To); !ok {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/to", "invalid_format", "Invalid email")))
		return
	}
	err := m.svc.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
		if m.svc.Jobs != nil {
			if err := m.svc.Jobs.Enqueue(r.Context(), tx, module.EnqueueRequest{
				Name: "notify.send_email",
				Payload: map[string]any{
					"to":        body.To,
					"locale":    "vi",
					"subject":   "Webkit SMTP Test",
					"body_text": "Đây là email kiểm tra cấu hình SMTP từ Webkit.",
				},
			}); err != nil {
				return err
			}
		}
		if m.svc.Audit != nil {
			return m.svc.Audit.InTx(r.Context(), tx, module.AuditEntry{
				Action:     "settings.test_email",
				TargetType: "settings",
				Changes:    map[string]any{"to": body.To},
			})
		}
		return nil
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusAccepted, map[string]any{"status": "queued", "to": body.To})
}

func mergeValue(cur, patch any) any {
	cm, cok := cur.(map[string]any)
	pm, pok := patch.(map[string]any)
	if !cok || !pok {
		return patch
	}
	out := make(map[string]any, len(cm)+len(pm))
	for k, v := range cm {
		out[k] = v
	}
	for k, v := range pm {
		if v == nil {
			delete(out, k)
			continue
		}
		out[k] = mergeValue(out[k], v)
	}
	return out
}

// Version is the settings ETag counter (shared by GET /settings and GET /plugins/{id}/settings).
func (s *Service) Version(ctx context.Context) int64 { return s.version(ctx) }

// DefsWithPrefix returns the registered SettingDefs whose key starts with prefix (a plugin's "<id>."), by key.
func (s *Service) DefsWithPrefix(prefix string) []module.SettingDef {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []module.SettingDef
	for k, d := range s.defs {
		if strings.HasPrefix(k, prefix) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b module.SettingDef) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// MergeAndValidate merges patch (RFC 7396) into the current value of key and validates the result against the
// SettingDef schema; pointer prefixes the field errors.
func (s *Service) MergeAndValidate(ctx context.Context, pointer, key string, patch any) (json.RawMessage, []apierr.FieldError, error) {
	s.mu.RLock()
	def, known := s.defs[key]
	s.mu.RUnlock()
	if !known {
		return nil, []apierr.FieldError{apierr.Field(pointer, "unknown_field", "Unknown setting")}, nil
	}
	cur, err := s.mergeBase(ctx, key, def, patch)
	if err != nil {
		return nil, nil, err
	}
	next := mergeValue(cur, patch)
	if errs := validateAgainstSchema(pointer, def.Schema, next); len(errs) > 0 {
		return nil, errs, nil
	}
	b, err := json.Marshal(next)
	if err != nil {
		return nil, []apierr.FieldError{apierr.Field(pointer, "invalid_format", "Invalid value")}, nil
	}
	return b, nil, nil
}

// mergeBase is the value patch is merged into. A patch that is not an object replaces the value (RFC 7396), so the
// stored one is not read.
func (s *Service) mergeBase(ctx context.Context, key string, def module.SettingDef, patch any) (any, error) {
	if _, ok := patch.(map[string]any); !ok {
		return nil, nil
	}
	return s.current(ctx, key, def)
}

// current is the value an update of key is merged into. A stored value that cannot be read counts as what GET shows
// for it, so an update repairs it and never writes a looser policy than the one in force.
func (s *Service) current(ctx context.Context, key string, def module.SettingDef) (any, error) {
	raw, err := s.Get(ctx, key)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	cur, err := decodeSetting(key, raw)
	if err == nil {
		return cur, nil
	}
	s.recordUnreadable(ctx, key, err)
	// Through JSON, so the value has the types a stored one decodes to (the schema check expects those).
	b, err := json.Marshal(s.enforcedValue(key, raw, def))
	if err != nil {
		return nil, apierr.Internal(fmt.Errorf("value in force of setting %s: %w", key, err))
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, apierr.Internal(fmt.Errorf("value in force of setting %s: %w", key, err))
	}
	return out, nil
}

// The fields auth reads from the two policies it enforces: a value it cannot decode is unreadable here too.
type storedSessionPolicy struct {
	IdleSeconds     int  `json:"idle_timeout_seconds"`
	AbsoluteSeconds int  `json:"absolute_timeout_seconds"`
	MFARequired     bool `json:"mfa_required"`
}

type storedPasswordPolicy struct {
	MinLength     int  `json:"min_length"`
	CheckBreached bool `json:"check_breached"`
}

// decodeSetting decodes a stored setting.
func decodeSetting(key string, raw []byte) (any, error) {
	switch key {
	case "core.session":
		if err := json.Unmarshal(raw, &storedSessionPolicy{}); err != nil {
			return nil, err
		}
	case "core.password_policy":
		if err := json.Unmarshal(raw, &storedPasswordPolicy{}); err != nil {
			return nil, err
		}
	}
	var val any
	if err := json.Unmarshal(raw, &val); err != nil {
		return nil, err
	}
	return val, nil
}

func (s *Service) recordUnreadable(ctx context.Context, key string, err error) {
	besteffort.Do(ctx, besteffort.OpStoredDecode, err, "kind", "setting.value", "name", key)
}

// enforcedValue is what is shown for a stored value that cannot be read: what the backend applies instead. For the
// session and password policies that is what auth does with raw; every other key shows its default.
func (s *Service) enforcedValue(key string, raw []byte, def module.SettingDef) any {
	s.mu.RLock()
	fallback := s.defaultFor(key, def)
	s.mu.RUnlock()
	var out map[string]any
	if err := json.Unmarshal(fallback, &out); err != nil {
		var val any // a default that is not an object
		if json.Unmarshal(fallback, &val) != nil {
			return nil
		}
		return val
	}
	switch key {
	case "core.session":
		var idle, abs time.Duration
		mfa := true
		if s.Cfg != nil {
			idle, abs = s.Cfg.Policies.SessionIdle, s.Cfg.Policies.SessionAbsolute
			mfa = s.Cfg.Policies.MFARequired || !s.Cfg.Loaded()
		}
		if idle <= 0 {
			idle = securepolicy.IdleTimeout
		}
		if abs <= 0 {
			abs = securepolicy.AbsTimeout
		}
		p := storedSessionPolicy{IdleSeconds: int(idle / time.Second), AbsoluteSeconds: int(abs / time.Second), MFARequired: mfa}
		if json.Unmarshal(raw, &p) != nil {
			p = storedSessionPolicy{
				IdleSeconds:     int(securepolicy.Stricter(idle, securepolicy.IdleTimeout) / time.Second),
				AbsoluteSeconds: int(securepolicy.Stricter(abs, securepolicy.AbsTimeout) / time.Second),
				MFARequired:     true,
			}
		}
		out["idle_timeout_seconds"], out["absolute_timeout_seconds"], out["mfa_required"] = p.IdleSeconds, p.AbsoluteSeconds, p.MFARequired
	case "core.password_policy":
		p := storedPasswordPolicy{CheckBreached: true}
		if json.Unmarshal(raw, &p) != nil {
			p = storedPasswordPolicy{CheckBreached: true}
		}
		if p.MinLength < securepolicy.MinWithMFA { // auth ignores it and keeps the built-in minimum
			p.MinLength = securepolicy.MinWithoutMFA
		}
		out["min_length"], out["check_breached"] = p.MinLength, p.CheckBreached
	}
	return out
}

// Store writes values (key -> JSON) under the settings version curVer (412 etag_mismatch when it moved) and runs
// audit in the same transaction. It returns the new settings version.
func (s *Service) Store(ctx context.Context, curVer int64, values map[string]json.RawMessage, audit func(tx pgx.Tx) error) (int64, error) {
	a, _ := module.ActorFrom(ctx)
	now := s.now()
	err := s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.BumpSettingsVersion(ctx, store.BumpSettingsVersionParams{Now: now, Version: curVer})
		if err != nil {
			return err
		}
		if n == 0 {
			return apierr.New("etag_mismatch")
		}
		for k, v := range values {
			if err := q.UpsertSetting(ctx, store.UpsertSettingParams{Key: k, Value: v, UpdatedBy: &a.ID, UpdatedAt: now}); err != nil {
				return err
			}
		}
		if audit != nil {
			return audit(tx)
		}
		return nil
	})
	s.cache.invalidate()
	if err != nil {
		return 0, err
	}
	return s.version(ctx), nil
}

var svgEventAttrRe = regexp.MustCompile(`(?i)\bon[a-z]+\s*=`)

// checkBrand validates core.brand beyond JSON Schema: non-blank name, safe logo URL/data URI, and WCAG AA contrast
// (>= 4.5:1 with #ffffff) when a custom primary color is set.
func checkBrand(v any) *apierr.FieldError {
	mp, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	if name, _ := mp["name"].(string); strings.TrimSpace(name) == "" {
		e := apierr.Field("/core/brand/name", "invalid_format", "Brand name is required")
		return &e
	}
	if logo, _ := mp["logo"].(string); strings.TrimSpace(logo) != "" && !validBrandLogo(strings.TrimSpace(logo)) {
		e := apierr.Field("/core/brand/logo", "invalid_format", "Logo must be a /path, http(s) URL, or safe base64 image data URI")
		return &e
	}
	if primary, _ := mp["primary"].(string); strings.TrimSpace(primary) != "" && !meetsWCAGAAWhite(strings.TrimSpace(primary)) {
		e := apierr.Field("/core/brand/primary", "invalid_format", "Primary color must meet WCAG AA contrast (>= 4.5:1) against white")
		return &e
	}
	return nil
}

func validBrandLogo(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	if strings.HasPrefix(s, "/") {
		return !strings.HasPrefix(s, "//")
	}
	if strings.HasPrefix(s, "data:image/") {
		for _, prefix := range []string{
			"data:image/png;base64,",
			"data:image/jpeg;base64,",
			"data:image/webp;base64,",
			"data:image/gif;base64,",
		} {
			if strings.HasPrefix(s, prefix) {
				raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, prefix))
				return err == nil && len(raw) > 0
			}
		}
		const svgPrefix = "data:image/svg+xml;base64,"
		if strings.HasPrefix(s, svgPrefix) {
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, svgPrefix))
			if err != nil || len(raw) == 0 {
				return false
			}
			lower := strings.ToLower(string(raw))
			return strings.Contains(lower, "<svg") &&
				!strings.Contains(lower, "<script") &&
				!strings.Contains(lower, "<foreignobject") &&
				!strings.Contains(lower, "javascript:") &&
				!svgEventAttrRe.MatchString(lower)
		}
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func meetsWCAGAAWhite(hex string) bool {
	clean := strings.TrimPrefix(hex, "#")
	var r, g, b uint64
	var err error
	switch len(clean) {
	case 3:
		r, err = strconv.ParseUint(strings.Repeat(clean[0:1], 2), 16, 8)
		if err == nil {
			g, err = strconv.ParseUint(strings.Repeat(clean[1:2], 2), 16, 8)
		}
		if err == nil {
			b, err = strconv.ParseUint(strings.Repeat(clean[2:3], 2), 16, 8)
		}
	case 6:
		r, err = strconv.ParseUint(clean[0:2], 16, 8)
		if err == nil {
			g, err = strconv.ParseUint(clean[2:4], 16, 8)
		}
		if err == nil {
			b, err = strconv.ParseUint(clean[4:6], 16, 8)
		}
	default:
		return false
	}
	if err != nil {
		return false
	}
	chanLum := func(c uint64) float64 {
		v := float64(c) / 255.0
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	lum := 0.2126*chanLum(r) + 0.7152*chanLum(g) + 0.0722*chanLum(b)
	contrast := (1.0 + 0.05) / (lum + 0.05)
	return contrast >= 4.5
}
