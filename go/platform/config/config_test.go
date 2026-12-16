package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLoadEnvOverridesAndSecrets(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "w.yaml")
	os.WriteFile(p, []byte("app:\n  name: Demo\n  base_url: http://x\nfeatures:\n  api_tokens: false\n"), 0o600)
	t.Setenv("WEBKIT_APP_NAME", "Env")
	c, err := Load(p)
	if err != nil || c.App.Name != "Env" || c.App.DeployEnv != "production" || c.Feature("api_tokens") {
		t.Fatalf("%v %+v", err, c.App)
	}
	os.WriteFile(p, []byte("db:\n  url: postgres://x\n"), 0o600)
	if _, err := Load(p); err == nil {
		t.Fatal("secret in file must fail")
	}
}

func TestSEC06_SecretRejectionInYAML(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"db.url", "db:\n  url: postgres://u:p@h/db\n"},
		{"db.migrate_url", "db:\n  migrate_url: postgres://u:p@h/db\n"},
		{"smtp.url", "smtp:\n  url: smtp://u:p@mail:587\n"},
		{"keys.page_token", "keys:\n  page_token: 1:abc\n"},
		{"keys.totp", "keys:\n  totp: 1:abc\n"},
		{"client_secret", "modules:\n  pay:\n    client_secret: s\n"},
		{"password", "modules:\n  ldap:\n    bind_password: p\n"},
		{"api_key", "modules:\n  ext:\n    api_key: k\n"},
		{"sso_provider_secret", "sso:\n  providers:\n    - id: corp\n      client_secret: leaked\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "webkit.yaml")
			_ = os.WriteFile(p, []byte(tc.yaml), 0o600)
			_, err := Load(p)
			if err == nil {
				t.Fatalf("expected secret rejection for %s", tc.name)
			}
			if !strings.Contains(err.Error(), "webkit.yaml:") {
				t.Fatalf("expected line number in error, got %v", err)
			}
		})
	}
}

func TestConfig_DefaultsAndValidation(t *testing.T) {
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	yml := `
app:
  name: Inventory
  base_url: https://inv.example.com
  deploy_env: staging
locales: [vi, en]
default_locale: vi
server:
  trusted_proxies: ["10.0.0.0/8", "192.168.1.1"]
policies:
  session_idle: 45m
  session_absolute: 8h
audit:
  tamper_evidence: hash_chain
limits:
  page_size_max: 100
  api_per_minute: 300
sso:
  mode: optional
  break_glass_users: ["a@ex.com", "b@ex.com"]
`
	_ = os.WriteFile(p, []byte(yml), 0o600)
	t.Setenv("WEBKIT_DB_URL", "postgres://webkit:webkit@localhost:5432/webkit")
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "0123456789abcdef0123456789abcdef")
	t.Setenv("WEBKIT_FEATURES_SCIM", "true")

	c, err := Load(p)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if c.App.TokenPrefix != "inv" {
		t.Fatalf("token prefix = %q", c.App.TokenPrefix)
	}
	if c.Policies.SessionIdle != 45*time.Minute || c.Policies.SessionAbsolute != 8*time.Hour {
		t.Fatalf("sessions = %v / %v", c.Policies.SessionIdle, c.Policies.SessionAbsolute)
	}
	if len(c.Server.TrustedProxyPrefixes) != 2 {
		t.Fatalf("trusted proxies = %v", c.Server.TrustedProxyPrefixes)
	}
	if !c.Feature("scim") || !c.Feature("webauthn") {
		t.Fatalf("features = %v", c.Features)
	}
	for _, method := range []string{"client_secret_basic", "client_secret_post", "private_key_jwt"} {
		cp := *c
		cp.SSO.Providers = []SSOProviderConfig{{ID: "corp", Issuer: "https://idp.example.com", ClientID: "webkit", ClientAuth: method}}
		if err := cp.Validate(); err != nil {
			t.Errorf("client_auth %q rejected: %v", method, err)
		}
	}
	if err := func() error {
		cp := *c
		cp.SSO.Providers = []SSOProviderConfig{{ID: "corp", Issuer: "http://idp.example.com", ClientID: "webkit"}}
		return cp.Validate()
	}(); err == nil {
		t.Error("production-like deploy_env must reject an HTTP OIDC issuer")
	}
	dev := *c
	dev.App.DeployEnv = "dev"
	dev.SSO.Providers = []SSOProviderConfig{{ID: "corp", Issuer: "http://idp.local", ClientID: "webkit"}}
	if err := dev.Validate(); err != nil {
		t.Errorf("dev deploy_env should allow an HTTP local OIDC issuer: %v", err)
	}
	withWrongKeyID := *c
	withWrongKeyID.SSO.Providers = []SSOProviderConfig{{ID: "corp", Issuer: "https://idp.example.com", ClientID: "webkit", ClientAuth: "client_secret_post", ClientKeyID: "key-1"}}
	if err := withWrongKeyID.Validate(); err == nil {
		t.Error("client_key_id should be rejected unless client_auth=private_key_jwt")
	}

	// Invalid cases
	bad := []struct {
		name   string
		mutate func(*Config)
	}{
		{"bad_base_url", func(x *Config) { x.App.BaseURL = "javascript:alert(1)" }},
		{"bad_locale", func(x *Config) { x.DefaultLocale = "fr" }},
		{"bad_cidr", func(x *Config) { x.Server.TrustedProxies = []string{"not-a-cidr"} }},
		{"too_many_break_glass", func(x *Config) { x.SSO.BreakGlassUsers = []string{"1@a.example", "2@a.example", "3@a.example"} }},
		{"bad_break_glass_email", func(x *Config) { x.SSO.BreakGlassUsers = []string{"admin@localhost"} }},
		{"bad_brand_logo", func(x *Config) { x.Brand.Logo = "javascript:alert(1)" }},
		{"bad_brand_primary", func(x *Config) { x.Brand.Primary = "blue" }},
		{"page_size_too_large", func(x *Config) { x.Limits.PageSizeMax = 500 }},
		{"bad_tamper", func(x *Config) { x.Audit.TamperEvidence = "magic" }},
		{"bad_sso_mode", func(x *Config) { x.SSO.Mode = "always" }},
		{"abs_lt_idle", func(x *Config) { x.Policies.SessionAbsolute = 10 * time.Minute }},
		// TestP_P4a: pool settings
		{"max_conns_zero", func(x *Config) { x.DB.MaxConns = 0 }},
		{"min_gt_max", func(x *Config) { x.DB.MinConns = x.DB.MaxConns + 1 }},
		{"min_negative", func(x *Config) { x.DB.MinConns = -1 }},
		{"lifetime_too_short", func(x *Config) { x.DB.MaxConnLifetime = 10 * time.Second }},
		{"idle_zero", func(x *Config) { x.DB.MaxConnIdleTime = 0 }},
		{"health_zero", func(x *Config) { x.DB.HealthCheckPeriod = 0 }},
		{"health_gt_lifetime", func(x *Config) { x.DB.HealthCheckPeriod = 2 * time.Hour }},
	}
	if c.DB.MaxConns != 10 || c.DB.MinConns != 0 || c.DB.MaxConnLifetime != 30*time.Minute || c.DB.MaxConnIdleTime != 5*time.Minute || c.DB.HealthCheckPeriod != time.Minute {
		t.Fatalf("pool defaults = %+v", c.DB)
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			cp := *c
			tc.mutate(&cp)
			if err := cp.Validate(); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}

	// SSOClientKey helper (spec 8.2)
	t.Setenv("WEBKIT_SSO_CORP_IDP_CLIENT_KEY", "secret-val")
	if got := c.SSOClientKey("corp-idp"); got != "secret-val" {
		t.Fatalf("SSOClientKey = %q", got)
	}
}

func writeCfg(t *testing.T, yml string) *Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	_ = os.WriteFile(p, []byte(yml), 0o600)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// CFG-8.1: every spec 8.1 key reaches the effective Config (defaults < yaml < env).
func TestCFG81_KeysTakeEffect(t *testing.T) {
	c := writeCfg(t, `
app: {name: Demo, base_url: "https://x.example.com", deploy_env: staging}
features: {csv_import: false, inbox: false, saved_filters: false, custom_roles: false}
privacy: {notice: false}
policies:
  mfa_required: false
  session_idle: 10m
  session_absolute: 2h
  personal_token_max_days: 30
  sa_token_max_days: 60
  inactive_lock_days: 0
audit: {retention_months: 24, forward: "https://os.example.com", tamper_evidence: hash_chain}
`)
	if c.Feature("csv_import") || c.Feature("inbox") || c.Feature("saved_filters") || c.Feature("custom_roles") || !c.Feature("api_tokens") {
		t.Fatalf("features: %+v", c.Features)
	}
	if c.Privacy.Notice || c.Policies.MFARequired || c.Policies.SessionIdle != 10*time.Minute || c.Policies.SessionAbsolute != 2*time.Hour ||
		c.Policies.PersonalTokenMaxDays != 30 || c.Policies.SATokenMaxDays != 60 || c.Policies.InactiveLockDays != 0 {
		t.Fatalf("policies/privacy: %+v %+v", c.Policies, c.Privacy)
	}
	if c.Audit.RetentionMonths != 24 || c.Audit.Forward == "" || c.Audit.TamperEvidence != "hash_chain" {
		t.Fatalf("audit: %+v", c.Audit)
	}
	if !c.Loaded() || RootOf(c.Section("audit")) != c {
		t.Fatal("RootOf/Loaded")
	}
	if RootOf(nil) != nil || (&Config{}).Loaded() {
		t.Fatal("zero config must not look loaded")
	}
}

// SEC-18: sslmode=verify-full in production, tls=none SMTP only in dev; SEC-06: audit HMAC key only from env.
func TestSEC18_ProductionTLSAndSMTP(t *testing.T) {
	base := "app: {name: Demo, base_url: \"https://x.example.com\"%s}\n"
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "0123456789abcdef0123456789abcdef")
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=require")
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", "")).Validate(); err == nil || !strings.Contains(err.Error(), "verify-full") {
		t.Fatalf("production must demand verify-full, got %v", err)
	}
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=verify-full")
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", "")).Validate(); err != nil {
		t.Fatalf("verify-full ok: %v", err)
	}
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=disable")
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", ", deploy_env: dev")).Validate(); err != nil {
		t.Fatalf("dev may use sslmode=disable: %v", err)
	}
	t.Setenv("WEBKIT_SMTP_URL", "smtp://mail:1025?tls=none")
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", ", deploy_env: staging")).Validate(); err == nil || !strings.Contains(err.Error(), "tls=none") {
		t.Fatalf("tls=none outside dev must fail, got %v", err)
	}
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", ", deploy_env: dev")).Validate(); err != nil {
		t.Fatalf("tls=none in dev ok: %v", err)
	}
	t.Setenv("WEBKIT_SMTP_URL", "")
	yml := strings.ReplaceAll(base, "%s", ", deploy_env: dev") + "audit: {tamper_evidence: hash_chain}\n"
	if err := writeCfg(t, yml).Validate(); err == nil || !strings.Contains(err.Error(), "WEBKIT_KEYS_AUDIT_HMAC") {
		t.Fatalf("tamper_evidence without key must fail, got %v", err)
	}
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "0123456789abcdef0123456789abcdef")
	if err := writeCfg(t, yml).Validate(); err != nil {
		t.Fatalf("with key ok: %v", err)
	}
	p := filepath.Join(t.TempDir(), "webkit.yaml")
	_ = os.WriteFile(p, []byte("modules:\n  audit:\n    hmac_key: abc\n"), 0o600)
	if _, err := Load(p); err == nil {
		t.Fatal("hmac_key in yaml must be rejected (SEC-06)")
	}
}

func TestMCPDeploymentConfig(t *testing.T) {
	base := `app:
  name: Demo
  base_url: https://app.example.com
mcp:
  enabled: true
  issuer: https://idp.example.com/
  authorization_server: https://idp.example.com/
  jwks_url: https://idp.example.com/keys
  resource_uri: https://app.example.com/mcp
  audience: https://app.example.com/mcp
  user_id_claim: webkit_user_id
`
	c := writeCfg(t, base)
	if c.MCP.AuthorizationServer != "https://idp.example.com/" || c.MCP.ResourceURI != "https://app.example.com/mcp" {
		t.Fatalf("MCP URLs were changed: authorization_server=%q resource_uri=%q", c.MCP.AuthorizationServer, c.MCP.ResourceURI)
	}

	for name, invalid := range map[string]string{
		"http issuer":         strings.Replace(base, "https://idp.example.com/", "http://idp.example.com/", 1),
		"audience mismatch":   strings.Replace(base, "audience: https://app.example.com/mcp", "audience: https://other.example.com/mcp", 1),
		"blank user claim":    strings.Replace(base, "user_id_claim: webkit_user_id", "user_id_claim: ''", 1),
		"blank JWKS endpoint": strings.Replace(base, "jwks_url: https://idp.example.com/keys", "jwks_url: ''", 1),
	} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "webkit.yaml")
			if err := os.WriteFile(p, []byte(invalid), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(p); err == nil {
				t.Fatal("expected invalid MCP config to be rejected")
			}
		})
	}
}

// SECREV L1: production refuses to start without WEBKIT_KEYS_PAGE_TOKEN (the fallback signing key is a source constant).
func TestSECREV_L1_PageTokenKeyRequiredInProduction(t *testing.T) {
	base := "app: {name: Demo, base_url: \"https://x.example.com\"%s}\n"
	t.Setenv("WEBKIT_DB_URL", "postgres://u:p@h/db?sslmode=verify-full")
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "")
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", "")).Validate(); err == nil || !strings.Contains(err.Error(), "WEBKIT_KEYS_PAGE_TOKEN") {
		t.Fatalf("production without page token key must fail, got %v", err)
	}
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", ", deploy_env: dev")).Validate(); err != nil {
		t.Fatalf("dev without key is fine: %v", err)
	}
	t.Setenv("WEBKIT_KEYS_PAGE_TOKEN", "0123456789abcdef0123456789abcdef")
	if err := writeCfg(t, strings.ReplaceAll(base, "%s", "")).Validate(); err != nil {
		t.Fatalf("production with key ok: %v", err)
	}
}

// M5: api.validate_requests accepts off | log | enforce only.
func TestM_8_ValidateRequestsConfig(t *testing.T) {
	for v, ok := range map[string]bool{"off": true, "log": true, "enforce": true, "strict": false} {
		t.Setenv("WEBKIT_API_VALIDATE_REQUESTS", v)
		c, err := Load("")
		if err == nil {
			err = c.Validate()
		}
		if got := err == nil || !strings.Contains(err.Error(), "api.validate_requests"); got != ok {
			t.Errorf("%s: err=%v", v, err)
		}
	}
}
