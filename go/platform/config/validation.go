package config

import (
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hieunyit/webkit/go/platform/validate"
)

// Validate checks required keys and schema constraints (spec 8.1).
func (c *Config) Validate() error {
	var errs []string
	addErr := func(key, msg string) {
		if line := c.lines[key]; line > 0 {
			errs = append(errs, fmt.Sprintf("%s (line %d): %s", key, line, msg))
		} else {
			errs = append(errs, fmt.Sprintf("%s: %s", key, msg))
		}
	}

	c.validateApp(addErr)
	c.validateAudit(addErr)
	c.validateSSO(addErr)
	c.validateBrand(addErr)
	c.validateSSOProviders(addErr)
	c.validateDatabase(addErr)
	c.validateRuntime(addErr)
	if c.IsProduction() {
		c.validateProduction(addErr)
	}
	c.validateServiceURLs(addErr)
	errs = c.appendWarningProblems(errs)
	// Advice, not a Warning: nothing configured is ignored, and config.strict must never refuse the start over it
	// (a deployment that never set the key has to keep starting after an upgrade).
	if c.auditChainNotChosen() {
		slog.Warn("config audit.tamper_evidence: "+auditChainAdvice, "key", "audit.tamper_evidence")
	}
	if len(errs) > 0 {
		return &ValidationError{Problems: errs}
	}
	return nil
}

func (c *Config) validateApp(addErr func(key, msg string)) {
	if strings.TrimSpace(c.App.Name) == "" {
		addErr("app.name", "required")
	}
	if strings.TrimSpace(c.App.BaseURL) == "" {
		addErr("app.base_url", "required")
	} else if u, err := url.Parse(c.App.BaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		addErr("app.base_url", "must be a valid http/https URL")
	}
	if strings.TrimSpace(c.DB.URL) == "" {
		addErr("db.url", "required (env WEBKIT_DB_URL)")
	}
	if len(c.Locales) > 0 && c.DefaultLocale != "" && !slices.Contains(c.Locales, c.DefaultLocale) {
		addErr("default_locale", fmt.Sprintf("%q must be in locales %v", c.DefaultLocale, c.Locales))
	}
	for _, raw := range c.Server.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if _, err := netip.ParsePrefix(raw); err != nil {
			if _, err2 := netip.ParseAddr(raw); err2 != nil {
				addErr("server.trusted_proxies", fmt.Sprintf("invalid CIDR/IP %q", raw))
			}
		}
	}
}

func (c *Config) validateAudit(addErr func(key, msg string)) {
	// Set but empty (webkit.yaml "" or null, or an empty env var) is not "not chosen": refuse it rather than guess
	// whether the chain was meant to be on. The field of a Config built without Load stays "" and passes.
	switch raw, set := c.lookup("audit.tamper_evidence"); {
	case set && (raw == nil || raw == ""):
		addErr("audit.tamper_evidence", "is set but empty: use none or hash_chain, or remove the key from webkit.yaml and env WEBKIT_AUDIT_TAMPER_EVIDENCE")
	case c.Audit.TamperEvidence != "" && !slices.Contains([]string{"none", "hash_chain"}, c.Audit.TamperEvidence):
		addErr("audit.tamper_evidence", "must be one of none, hash_chain")
	}
	if c.Audit.RetentionMonths < 0 {
		addErr("audit.retention_months", "must be >= 0")
	}
}

func (c *Config) validateSSO(addErr func(key, msg string)) {
	if c.SSO.Mode != "" && !slices.Contains([]string{"off", "optional", "enforced"}, c.SSO.Mode) {
		addErr("sso.mode", "must be one of off, optional, enforced")
	}
	if c.SSO.Provisioning != "" && !slices.Contains([]string{"invite_only", "jit"}, c.SSO.Provisioning) {
		addErr("sso.provisioning", "must be one of invite_only, jit")
	}
	if c.SSO.MFASource != "" && !slices.Contains([]string{"app", "idp"}, c.SSO.MFASource) {
		addErr("sso.mfa_source", "must be one of app, idp")
	}
	if len(c.SSO.BreakGlassUsers) > 2 {
		addErr("sso.break_glass_users", "at most 2 emergency emails allowed")
	}
	for i, raw := range c.SSO.BreakGlassUsers {
		if _, ok := validate.NormalizeEmail(raw); !ok {
			addErr(fmt.Sprintf("sso.break_glass_users[%d]", i), fmt.Sprintf("must be a valid email address with domain (got %q)", raw))
		}
	}
}

func (c *Config) validateBrand(addErr func(key, msg string)) {
	if logo := strings.TrimSpace(c.Brand.Logo); logo != "" && !validBrandLogo(logo) {
		addErr("brand.logo", "must be a relative /path or http/https URL")
	}
	if primary := strings.TrimSpace(c.Brand.Primary); primary != "" && !validHexColor(primary) {
		addErr("brand.primary", "must be a hex color (#rgb or #rrggbb)")
	}
}

func (c *Config) validateSSOProviders(addErr func(key, msg string)) {
	if c.SSO.Mode == "optional" || c.SSO.Mode == "enforced" {
		for i, p := range c.SSO.Providers {
			pfx := fmt.Sprintf("sso.providers[%d]", i)
			if strings.TrimSpace(p.ID) == "" {
				addErr(pfx+".id", "required")
			}
			if strings.TrimSpace(p.ClientID) == "" {
				addErr(pfx+".client_id", "required")
			}
			u, err := url.Parse(p.Issuer)
			if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				addErr(pfx+".issuer", "must be an http/https issuer URL without userinfo, query or fragment")
			} else if !c.IsDev() && u.Scheme != "https" {
				addErr(pfx+".issuer", "must use HTTPS outside deploy_env=dev")
			}
			if p.ClientAuth != "" && p.ClientAuth != "client_secret_post" && p.ClientAuth != "client_secret_basic" && p.ClientAuth != "private_key_jwt" {
				addErr(pfx+".client_auth", "must be client_secret_basic, client_secret_post or private_key_jwt")
			}
			if strings.TrimSpace(p.ClientKeyID) != "" && p.ClientAuth != "private_key_jwt" {
				addErr(pfx+".client_key_id", "is only valid with client_auth=private_key_jwt")
			}
		}
	}
}

func (c *Config) validateDatabase(addErr func(key, msg string)) {
	// P4a: pool settings. Every replica opens up to max_conns (plus 1 for the LISTEN connection), see docs/PERF.md.
	if c.DB.MaxConns < 1 || c.DB.MaxConns > 1000 {
		addErr("db.max_conns", "must be between 1 and 1000")
	}
	if c.DB.MinConns < 0 || c.DB.MinConns > c.DB.MaxConns {
		addErr("db.min_conns", "must be between 0 and db.max_conns")
	}
	if c.DB.MaxConnLifetime < time.Minute {
		addErr("db.max_conn_lifetime", "must be >= 1m")
	}
	if c.DB.MaxConnIdleTime < time.Second {
		addErr("db.max_conn_idle_time", "must be >= 1s")
	}
	if c.DB.HealthCheckPeriod < time.Second || c.DB.HealthCheckPeriod > c.DB.MaxConnLifetime {
		addErr("db.health_check_period", "must be >= 1s and <= db.max_conn_lifetime")
	}
	switch c.DB.QueryExecMode {
	case "cache_statement", "cache_describe", "describe_exec", "exec", "simple_protocol":
	default:
		addErr("db.query_exec_mode", "must be one of cache_statement, cache_describe, describe_exec, exec, simple_protocol")
	}
	if c.DB.ExpectedReplicas < 1 || c.DB.ExpectedReplicas > 1000 {
		addErr("db.expected_replicas", "must be between 1 and 1000")
	}
	if c.DB.ReservedConns < 0 {
		addErr("db.reserved_conns", "must be >= 0")
	}
	if c.DB.StatementTimeout < 0 {
		addErr("db.statement_timeout", "must be >= 0")
	}
}

func (c *Config) validateRuntime(addErr func(key, msg string)) {
	if d := c.Duration("server.shutdown_delay", 0); d < 0 || d > time.Minute {
		addErr("server.shutdown_delay", "must be >= 0 and <= 1m")
	}
	if d := c.Duration("db.migrate_lock_timeout", 5*time.Second); d <= 0 || d > 10*time.Minute {
		addErr("db.migrate_lock_timeout", "must be > 0 and <= 10m")
	}
	// PLT-01 schema step (M5): runtime request validation against the merged OpenAPI document. Empty = default
	// (log when app.deploy_env=production, enforce elsewhere), see docs/DECISIONS.md.
	switch strings.ToLower(strings.TrimSpace(c.String("api.validate_requests", ""))) {
	case "", "off", "log", "enforce":
	default:
		addErr("api.validate_requests", "must be off, log or enforce")
	}
	if c.Limits.PageSizeMax < 1 || c.Limits.PageSizeMax > 200 {
		addErr("limits.page_size_max", "must be between 1 and 200")
	}
	if c.Limits.APIPerMinute < 0 {
		addErr("limits.api_per_minute", "must be positive")
	}
	if c.Limits.ImportMaxMB < 0 {
		addErr("limits.import_max_mb", "must be positive")
	}
	if c.Limits.ImportMaxRows < 0 {
		addErr("limits.import_max_rows", "must be positive")
	}
	if c.Policies.SessionIdle > 0 && c.Policies.SessionAbsolute > 0 && c.Policies.SessionAbsolute < c.Policies.SessionIdle {
		addErr("policies.session_absolute", "must be >= policies.session_idle")
	}
	if c.Policies.InactiveLockDays < 0 {
		addErr("policies.inactive_lock_days", "must be >= 0")
	} else if c.Policies.InactiveLockDays > 0 && c.Policies.InactiveLockDays < 8 { // COR-Q2: the 7-day warning comes first
		addErr("policies.inactive_lock_days", "must be 0 (off) or >= 8")
	}
	if c.Policies.UnusedTokenDays < 0 {
		addErr("policies.unused_token_days", "must be >= 0")
	}
	if c.Policies.PersonalTokenMaxDays < 0 {
		addErr("policies.personal_token_max_days", "must be >= 0")
	}
	if c.Policies.SATokenMaxDays < 0 {
		addErr("policies.sa_token_max_days", "must be >= 0")
	}
	c.validateMachineTLS(addErr)
	// PRF-01: profiles expose process memory, so production never serves them on the port the ingress routes to.
	if ops := c.String("server.ops_addr", ":9090"); c.Observability.Pprof && c.IsProduction() && (ops == "" || ops == "-") {
		addErr("observability.pprof", "requires a separate ops listener (server.ops_addr) when app.deploy_env=production")
	}
	// SEC-06: signing key of the audit hash chain / pii_digest comes only from env, never a default in code.
	if c.Audit.TamperEvidence == "hash_chain" && strings.TrimSpace(c.Keys.AuditHMAC) == "" {
		addErr("audit.tamper_evidence", "requires env WEBKIT_KEYS_AUDIT_HMAC when not \"none\": set it to a random secret, e.g. $(openssl rand -base64 32)")
	}
}

func (c *Config) validateProduction(addErr func(key, msg string)) {
	// SECREV L1: without WEBKIT_KEYS_PAGE_TOKEN the page-token signing key is a constant in the source, so tokens are
	// forgeable. CQ-10: the messages name the key first and say what to do; ticket ids stay in these comments.
	if strings.TrimSpace(c.Keys.PageToken) == "" {
		addErr("keys.page_token", "requires env WEBKIT_KEYS_PAGE_TOKEN when app.deploy_env=production: set it to 32 random bytes, e.g. $(openssl rand -base64 32)"+devHint)
	}
	// SEC4-05: a short key is as unacceptable in production as a missing one, so config.strict=false does not apply.
	if msg := c.weakPageToken(); msg != "" {
		addErr("keys.page_token", msg+" (required when app.deploy_env=production, whatever config.strict says)")
	}
	// SEC-18: Postgres must use verified TLS in production.
	if c.DB.PrivacyURL != "" && RequireVerifiedPostgresTLS(c.DB.PrivacyURL) != nil {
		addErr("db.privacy_url", "WEBKIT_DB_PRIVACY_URL must use sslmode=verify-full on every host when app.deploy_env=production"+devHint)
	}
	for _, u := range []struct{ key, val string }{{"db.url", c.DB.URL}, {"db.migrate_url", c.DB.MigrateURL}, {"db.listen_url", c.DB.ListenURL}} {
		if strings.TrimSpace(u.val) == "" {
			continue
		}
		// Check what pgx will actually use (last sslmode wins, a trailing ssl=true means require, every fallback
		// host), not the first sslmode in the string.
		if RequireVerifiedPostgresTLS(u.val) != nil {
			addErr(u.key, fmt.Sprintf("sslmode must be verify-full on every host when app.deploy_env=production (got %q)", sslMode(u.val))+devHint)
		}
	}
}

func (c *Config) validateServiceURLs(addErr func(key, msg string)) {
	if c.Redis.URL != "" {
		if u, err := url.Parse(c.Redis.URL); err != nil || (u.Scheme != "redis" && u.Scheme != "rediss") || u.Hostname() == "" {
			addErr("redis.url", "must be redis://[user:pass@]host[:port][/db] or rediss://... (TLS)")
		} else if c.IsProduction() && u.Scheme != "rediss" {
			addErr("redis.url", "must be rediss:// (TLS) when app.deploy_env=production"+devHint)
		}
		if strings.TrimSpace(c.Redis.Prefix) == "" {
			addErr("redis.prefix", "must not be empty")
		}
	}
	if c.SMTP.URL != "" {
		if u, err := url.Parse(strings.TrimSpace(c.SMTP.URL)); err != nil || (u.Scheme != "smtp" && u.Scheme != "smtps") || u.Hostname() == "" {
			addErr("smtp.url", "must be smtp://[user:pass@]host[:port] or smtps://...")
		} else if u.Query().Get("tls") == "none" && !c.IsDev() {
			addErr("smtp.url", "tls=none (plaintext SMTP) is only allowed when app.deploy_env=dev: use tls=starttls or smtps://"+devHint)
		}
	}
}

func (c *Config) appendWarningProblems(errs []string) []string {
	// COR-07: what is ignored is only reported, in every environment, so a running deployment keeps starting.
	// COR-08/COR-14: config.strict (the default) turns the whole list, the short page token key of COR-05 included,
	// into errors; config.strict=false only logs it. The message of a Warning already names its place (webkit.yaml
	// line or env), so it is not passed through addErr.
	strictErrs := 0
	// Production reports the weak page token through validateProduction.
	for _, w := range c.warnings(!c.IsProduction()) {
		if c.Strict {
			errs = append(errs, w.Key+": "+w.Message+" (config.strict)")
			strictErrs++
			continue
		}
		slog.Warn("config "+w.Key+": "+w.Message, "key", w.Key)
	}
	if strictErrs > 0 {
		errs = append(errs, strictHint)
	}
	return errs
}

// auditChainNotChosen reports a production setup that runs without the audit hash chain only because nobody set
// audit.tamper_evidence, neither in webkit.yaml nor in the environment. An explicit none records the choice.
func (c *Config) auditChainNotChosen() bool {
	_, set := c.lookup("audit.tamper_evidence")
	return !set && c.IsProduction() && c.Audit.TamperEvidence == "none"
}

const auditChainAdvice = "the audit hash chain is off (the default) in app.deploy_env=production; to turn it on set " +
	"audit.tamper_evidence: hash_chain and env WEBKIT_KEYS_AUDIT_HMAC, or set audit.tamper_evidence: none to keep it off " +
	"and silence this warning"

// strictHint closes the list once when config.strict turned warnings into errors.
const strictHint = "config.strict: the problems marked (config.strict) refuse the start; fix them, or set WEBKIT_CONFIG_STRICT=false to only log them during the transition"

// devHint ends the messages of checks that only production enforces.
const devHint = "; for local development set WEBKIT_APP_DEPLOY_ENV=dev"

// ValidationError is the error of Validate: every problem found, each "<key>: <what to do>", in a stable order. It never
// contains a configured secret.
type ValidationError struct {
	Problems []string
}

func (e *ValidationError) Error() string { return "invalid config: " + strings.Join(e.Problems, "; ") }

// minPageTokenBytes is the shortest WEBKIT_KEYS_PAGE_TOKEN that does not draw a warning (COR-05). The raw value is
// the HMAC secret, so its own length counts; the base64 or hex form of 32 random bytes is longer still.
const minPageTokenBytes = 32

// weakPageToken describes a set but too short keys.page_token ("" when fine or unset). It never contains the value.
func (c *Config) weakPageToken() string {
	n := len(strings.TrimSpace(c.Keys.PageToken))
	if n == 0 || n >= minPageTokenBytes {
		return ""
	}
	return fmt.Sprintf("WEBKIT_KEYS_PAGE_TOKEN is %d bytes, use at least %d random bytes, e.g. $(openssl rand -base64 32)", n, minPageTokenBytes)
}
