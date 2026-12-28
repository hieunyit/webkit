// Package config loads webkit.yaml + WEBKIT_<KEY> env overrides (defaults < yaml < env).
// Secret keys are rejected if found in webkit.yaml (SEC-06, spec 8.2). Module sections live under `modules.<name>`.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"gopkg.in/yaml.v3"

	"github.com/hieunyit/webkit/go/platform/validate"
)

type SSOProviderConfig struct {
	ID          string   `yaml:"id" json:"id"`
	Name        string   `yaml:"name" json:"name"`
	Issuer      string   `yaml:"issuer" json:"issuer"`
	ClientID    string   `yaml:"client_id" json:"client_id"`
	ClientAuth  string   `yaml:"client_auth" json:"client_auth"`     // client_secret_post (default), client_secret_basic or private_key_jwt
	ClientKeyID string   `yaml:"client_key_id" json:"client_key_id"` // optional kid header for private_key_jwt
	Scopes      []string `yaml:"scopes" json:"scopes"`
	GroupClaim  string   `yaml:"group_claim" json:"group_claim"`
	AcceptAMR   []string `yaml:"accept_amr" json:"accept_amr"`
	AcceptACR   []string `yaml:"accept_acr" json:"accept_acr"`
	IPRanges    []string `yaml:"ip_ranges" json:"ip_ranges"` // CIDRs the IdP calls back-channel logout from
}

type Config struct {
	App struct {
		Name        string
		BaseURL     string
		DeployEnv   string
		TokenPrefix string
	}
	Brand struct {
		Logo    string
		Primary string
	}
	Locales       []string
	DefaultLocale string
	HTTP          struct {
		Addr              string
		ReadTimeout       time.Duration
		WriteTimeout      time.Duration
		ReadHeaderTimeout time.Duration
	}
	// `serve` requires the URL (docs/adr/ADR-redis.md); the other commands run without it.
	Redis struct {
		URL            string // secret: env only (WEBKIT_REDIS_URL)
		Prefix         string // of every key; default wk:<app.name>:<app.deploy_env>:
		PrincipalCache bool   // session + permission cache of reads, at most 5 s behind when an invalidation is lost
	}
	Server struct {
		TrustedProxies       []string
		TrustedProxyPrefixes []netip.Prefix
	}
	DB struct {
		URL              string // secret: env only (WEBKIT_DB_URL)
		PrivacyURL       string // secret: env only (WEBKIT_DB_PRIVACY_URL)
		MigrateURL       string // secret: env only (WEBKIT_DB_MIGRATE_URL)
		MaxConns         int
		StatementTimeout time.Duration
		// Pool tuning (P4a, docs/PERF.md "Sizing"): MinConns warm connections kept open; MaxConnLifetime recycles
		// connections (failover, PgBouncer rebalancing, server memory); MaxConnIdleTime closes idle ones;
		// HealthCheckPeriod is how often idle connections are checked and min_conns is topped up.
		MinConns          int
		MaxConnLifetime   time.Duration
		MaxConnIdleTime   time.Duration
		HealthCheckPeriod time.Duration
		// Q2 (docs/en/guides/pgbouncer.md): ListenURL is the DSN of the dedicated LISTEN connections (jobs wake-up,
		// plugin state); "" = URL. Behind a transaction pooler it must point at Postgres directly (secret: env only,
		// WEBKIT_DB_LISTEN_URL). QueryExecMode is the pgx exec mode: cache_statement (default) | cache_describe |
		// describe_exec | exec | simple_protocol; transaction pooling needs exec or simple_protocol (or PgBouncer
		// >= 1.21 with max_prepared_statements).
		ListenURL     string
		QueryExecMode string
		// Q2 connection budget, checked at serve start: ExpectedReplicas pods (Helm: replicaCount, or
		// autoscaling.maxReplicas, plus maxSurge) × (max_conns + LISTEN + privacy pool + Σ plugin pools) + ReservedConns (migrate Job,
		// partitions CronJob, psql) against max_connections and the role's CONNECTION LIMIT: warn above 80%, refuse
		// above 100% unless AllowOvercommit (e.g. behind PgBouncer, whose pool bounds the server connections).
		ExpectedReplicas int
		ReservedConns    int
		AllowOvercommit  bool
	}
	SMTP struct {
		URL  string // secret: env only (WEBKIT_SMTP_URL)
		From string
	}
	Policies struct {
		MFARequired          bool
		SessionIdle          time.Duration
		SessionAbsolute      time.Duration
		PersonalTokenMaxDays int
		SATokenMaxDays       int
		InactiveLockDays     int
		UnusedTokenDays      int // IAM-11: tokens idle this long are listed and reported (0 = off)
	}
	Audit struct {
		RetentionMonths int
		Forward         string
		TamperEvidence  string // none | hash_chain
	}
	Limits struct {
		ImportMaxMB   int
		ImportMaxRows int
		PageSizeMax   int
		APIPerMinute  int
	}
	Observability ObservabilityConfig
	SSO           struct {
		Mode            string // off | optional | enforced
		Providers       []SSOProviderConfig
		Provisioning    string // invite_only | jit
		AllowedDomains  []string
		MFASource       string // app | idp
		BreakGlassUsers []string
		RPLogout        bool
	}
	Privacy struct {
		Notice bool
	}
	Migrate struct {
		OnStart bool
	}
	Keys struct {
		PageToken string // secret: env only (WEBKIT_KEYS_PAGE_TOKEN)
		TOTP      string // secret: env only (WEBKIT_KEYS_TOTP)
		CSRF      string // secret: env only (WEBKIT_KEYS_CSRF)
		SSOCookie string // secret: env only (WEBKIT_KEYS_SSO_COOKIE)
		JobSeal   string // secret: env only (WEBKIT_KEYS_JOB_SEAL), seals queued job payloads; unset = HKDF sub-key of TOTP
		AuditHMAC string // secret: env only (WEBKIT_KEYS_AUDIT_HMAC), pii_digest / hash chain key (AUD-07)
	}
	// TLS is the direct HTTPS listener (env WEBKIT_TLS_CERT_FILE, WEBKIT_TLS_KEY_FILE); MachineCA configures machine_tx
	// (env WEBKIT_MACHINE_CA_FILE: client CA bundle, WEBKIT_MACHINE_CA_KEY_FILE: the dedicated signing CA key). Paths
	// only, never key material. All four unset keeps the plain HTTP listener; all four are required together (Validate).
	TLS struct {
		CertFile string
		KeyFile  string
	}
	MachineCA struct {
		File    string
		KeyFile string
	}
	Features map[string]bool
	// Strict (config.strict, env WEBKIT_CONFIG_STRICT; default true since COR-14) makes Validate fail on every Warning
	// instead of logging it (COR-08), the short WEBKIT_KEYS_PAGE_TOKEN of COR-05 included. config.strict=false is the
	// transition opt-out that only logs the warnings, as before.
	Strict bool
	// Plugins holds the structured part of plugins.* (the scalar keys are read with Int/Duration/String).
	Plugins struct {
		// Integrations are the integration profiles plugins may use (A4, plugins.integrations.<id>): operator-owned,
		// validated and approved by the plugin runtime (internal/plugins.PolicyFromConfig). Decoded strictly: an
		// unknown key is a load error.
		Integrations map[string]IntegrationConfig
	}

	loaded bool
	flat   map[string]any // dotted key -> scalar/list from yaml
	lines  map[string]int // dotted key -> 1-based line number in yaml
}

var defaultFeatures = map[string]bool{
	"service_accounts":  true,
	"api_tokens":        true,
	"custom_roles":      true,
	"saved_filters":     true,
	"csv_import":        true,
	"inbox":             true,
	"webauthn":          true,
	"sso_group_mapping": false,
	"scim":              false,
}

// Load reads path (missing file is ok) and applies defaults and env overrides.
func Load(path string) (*Config, error) {
	c := &Config{
		flat:  map[string]any{},
		lines: map[string]int{},
	}
	var rootNode yaml.Node
	if b, err := os.ReadFile(path); err == nil { // #nosec G703 -- config path chosen by the operator
		if err := yaml.Unmarshal(b, &rootNode); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if len(rootNode.Content) > 0 {
			if err := scanNodeSecrets(path, "", rootNode.Content[0]); err != nil {
				return nil, err
			}
			flattenNode("", rootNode.Content[0], c.flat, c.lines)
		}
		var ssoWrap struct {
			SSO struct {
				Providers []SSOProviderConfig `yaml:"providers"`
			} `yaml:"sso"`
		}
		if err := yaml.Unmarshal(b, &ssoWrap); err == nil {
			c.SSO.Providers = ssoWrap.SSO.Providers
		}
		if len(rootNode.Content) > 0 {
			ints, err := decodeIntegrations(rootNode.Content[0])
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			c.Plugins.Integrations = ints
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	for k := range c.flat {
		if isSecretKey(k) {
			line := c.lines[k]
			if line > 0 {
				return nil, fmt.Errorf("%s:%d: secret key %q must not be in webkit.yaml; use env WEBKIT_%s", path, line, k, envName(k))
			}
			return nil, fmt.Errorf("secret key %q must not be in webkit.yaml; use env WEBKIT_%s", k, envName(k))
		}
	}
	c.populate()
	if err := c.normalizeDeployEnv(); err != nil {
		return nil, err
	}
	if c.Audit.TamperEvidence == "object_lock" { // AUD-07: removed option; old files keep starting (hash chain stays on)
		slog.Warn("config audit.tamper_evidence=object_lock is unsupported, ignored (using hash_chain)")
		c.Audit.TamperEvidence = "hash_chain"
	}
	return c, nil
}

// Loaded reports that the Config came from Load (defaults + yaml + env applied), not a zero value built in a test.
func (c *Config) Loaded() bool { return c != nil && c.loaded }

func (c *Config) populate() {
	c.loaded = true
	c.App.Name = c.String("app.name", "")
	c.App.BaseURL = strings.TrimRight(c.String("app.base_url", ""), "/")
	c.App.DeployEnv = c.String("app.deploy_env", "production")
	c.App.TokenPrefix = c.String("app.token_prefix", "")
	if c.App.TokenPrefix == "" && len(c.App.Name) >= 3 {
		c.App.TokenPrefix = strings.ToLower(c.App.Name[:3])
	}

	c.Strict = c.Bool("config.strict", true)

	c.Brand.Logo = c.String("brand.logo", "")
	c.Brand.Primary = c.String("brand.primary", "")

	c.Locales = c.List("locales", []string{"vi", "en"})
	c.DefaultLocale = c.String("default_locale", "vi")

	c.HTTP.Addr = c.String("http.addr", ":8080")
	c.HTTP.ReadTimeout = c.Duration("http.read_timeout", 30*time.Second)
	c.HTTP.WriteTimeout = c.Duration("http.write_timeout", 30*time.Second)
	c.HTTP.ReadHeaderTimeout = c.Duration("http.read_header_timeout", 10*time.Second)

	c.Server.TrustedProxies = c.List("server.trusted_proxies", nil)
	c.Server.TrustedProxyPrefixes = nil
	for _, raw := range c.Server.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if p, err := netip.ParsePrefix(raw); err == nil {
			c.Server.TrustedProxyPrefixes = append(c.Server.TrustedProxyPrefixes, p)
		} else if a, err := netip.ParseAddr(raw); err == nil {
			c.Server.TrustedProxyPrefixes = append(c.Server.TrustedProxyPrefixes, netip.PrefixFrom(a, a.BitLen()))
		}
	}

	c.DB.URL = c.String("db.url", "")
	c.DB.PrivacyURL = os.Getenv("WEBKIT_DB_PRIVACY_URL")
	c.DB.MigrateURL = c.String("db.migrate_url", "")
	c.DB.MaxConns = c.Int("db.max_conns", 10)
	c.DB.StatementTimeout = c.Duration("db.statement_timeout", 10*time.Second)
	c.DB.MinConns = c.Int("db.min_conns", 0)
	c.DB.MaxConnLifetime = c.Duration("db.max_conn_lifetime", 30*time.Minute)
	c.DB.MaxConnIdleTime = c.Duration("db.max_conn_idle_time", 5*time.Minute)
	c.DB.HealthCheckPeriod = c.Duration("db.health_check_period", time.Minute)
	c.DB.ListenURL = c.String("db.listen_url", "")
	c.DB.QueryExecMode = c.String("db.query_exec_mode", "cache_statement")
	c.DB.ExpectedReplicas = c.Int("db.expected_replicas", 1)
	c.DB.ReservedConns = c.Int("db.reserved_conns", 3)
	c.DB.AllowOvercommit = c.Bool("db.allow_overcommit", false)

	c.Redis.URL = strings.TrimSpace(c.String("redis.url", ""))
	c.Redis.Prefix = c.String("redis.prefix", "wk:"+c.App.Name+":"+c.App.DeployEnv+":")
	c.Redis.PrincipalCache = c.Bool("redis.principal_cache", true)

	c.SMTP.URL = c.String("smtp.url", "")
	c.SMTP.From = c.String("smtp.from", "")

	c.Policies.MFARequired = c.Bool("policies.mfa_required", true)
	c.Policies.SessionIdle = c.Duration("policies.session_idle", 30*time.Minute)
	c.Policies.SessionAbsolute = c.Duration("policies.session_absolute", 12*time.Hour)
	c.Policies.PersonalTokenMaxDays = c.Int("policies.personal_token_max_days", 90)
	c.Policies.SATokenMaxDays = c.Int("policies.sa_token_max_days", 365)
	c.Policies.InactiveLockDays = c.Int("policies.inactive_lock_days", 90)
	c.Policies.UnusedTokenDays = c.Int("policies.unused_token_days", 90)

	c.Audit.RetentionMonths = c.Int("audit.retention_months", 12)
	c.Audit.Forward = c.String("audit.forward", "")
	c.Audit.TamperEvidence = c.String("audit.tamper_evidence", "none")

	c.Limits.ImportMaxMB = c.Int("limits.import_max_mb", 10)
	c.Limits.ImportMaxRows = c.Int("limits.import_max_rows", 5000)
	c.Limits.PageSizeMax = c.Int("limits.page_size_max", 200)
	c.Limits.APIPerMinute = c.Int("limits.api_per_minute", 600)

	c.Observability.Tracing = c.Bool("observability.tracing", false)
	c.Observability.OTLPEndpoint = c.String("observability.otlp_endpoint", "")
	if !c.Observability.Tracing && c.Observability.OTLPEndpoint == "" {
		// Spec 8.1 allows observability.tracing to be an endpoint URL or bool.
		if raw := strings.TrimSpace(c.String("observability.tracing", "")); raw != "" && raw != "false" && raw != "0" && raw != "off" && raw != "true" && raw != "1" {
			c.Observability.Tracing = true
			c.Observability.OTLPEndpoint = raw
		}
	}
	c.Observability.LogLevel = c.String("observability.log_level", "info")
	c.Observability.Pprof = c.Bool("observability.pprof", false)

	c.SSO.Mode = c.String("sso.mode", "off")
	c.SSO.Provisioning = c.String("sso.provisioning", "invite_only")
	c.SSO.AllowedDomains = c.List("sso.allowed_domains", nil)
	c.SSO.MFASource = c.String("sso.mfa_source", "app")
	c.SSO.BreakGlassUsers = c.List("sso.break_glass_users", nil)
	c.SSO.RPLogout = c.Bool("sso.rp_logout", true)
	c.Privacy.Notice = c.Bool("privacy.notice", true)
	c.Migrate.OnStart = c.Bool("migrate.on_start", false) // OPS-03: production migrates with the Helm Job; dev sets it in webkit.yaml

	c.Keys.PageToken = c.String("keys.page_token", "")
	c.Keys.TOTP = c.String("keys.totp", "")
	c.Keys.CSRF = c.String("keys.csrf", "")
	c.Keys.SSOCookie = c.String("keys.sso_cookie", "")
	c.Keys.JobSeal = c.String("keys.job_seal", "")
	c.Keys.AuditHMAC = c.String("keys.audit_hmac", "")

	c.TLS.CertFile = strings.TrimSpace(c.String("tls.cert_file", ""))
	c.TLS.KeyFile = strings.TrimSpace(c.String("tls.key_file", ""))
	c.MachineCA.File = strings.TrimSpace(c.String("machine_ca.file", ""))
	c.MachineCA.KeyFile = strings.TrimSpace(c.String("machine_ca.key_file", ""))

	c.Features = map[string]bool{}
	for name, def := range defaultFeatures {
		c.Features[name] = c.Bool("features."+name, def)
	}
	for k := range c.flat {
		if strings.HasPrefix(k, "features.") {
			name := strings.TrimPrefix(k, "features.")
			c.Features[name] = c.Bool(k, true)
		}
	}
}

// MustLoad loads $WEBKIT_CONFIG or ./webkit.yaml and exits on error.
func MustLoad() *Config {
	p := os.Getenv("WEBKIT_CONFIG")
	if p == "" {
		p = "webkit.yaml"
	}
	c, err := Load(p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}
	return c
}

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
	if logo := strings.TrimSpace(c.Brand.Logo); logo != "" && !validBrandLogo(logo) {
		addErr("brand.logo", "must be a relative /path or http/https URL")
	}
	if primary := strings.TrimSpace(c.Brand.Primary); primary != "" && !validHexColor(primary) {
		addErr("brand.primary", "must be a hex color (#rgb or #rrggbb)")
	}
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
	// SECREV L1: without WEBKIT_KEYS_PAGE_TOKEN the page-token signing key is a constant in the source, so tokens are
	// forgeable. CQ-10: the messages name the key first and say what to do; ticket ids stay in these comments.
	if c.IsProduction() && strings.TrimSpace(c.Keys.PageToken) == "" {
		addErr("keys.page_token", "requires env WEBKIT_KEYS_PAGE_TOKEN when app.deploy_env=production: set it to 32 random bytes, e.g. $(openssl rand -base64 32)"+devHint)
	}
	// SEC4-05: a short key is as unacceptable in production as a missing one, so config.strict=false does not apply.
	weakPageTokenErr := ""
	if c.IsProduction() {
		if weakPageTokenErr = c.weakPageToken(); weakPageTokenErr != "" {
			addErr("keys.page_token", weakPageTokenErr+" (required when app.deploy_env=production, whatever config.strict says)")
		}
	}
	// SEC-18: Postgres must be verified TLS in production; SMTP must use STARTTLS/TLS (tls=none only in dev).
	if c.IsProduction() {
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
	// COR-07: what is ignored is only reported, in every environment, so a running deployment keeps starting.
	// COR-08/COR-14: config.strict (the default) turns the whole list, the short page token key of COR-05 included,
	// into errors; config.strict=false only logs it. The message of a Warning already names its place (webkit.yaml
	// line or env), so it is not passed through addErr.
	strictErrs := 0
	for _, w := range c.Warnings() {
		if weakPageTokenErr != "" && w.Message == weakPageTokenErr {
			continue // already a hard error above
		}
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

// DeployEnv is the normalized app.deploy_env (B1). Load trims and lower-cases the value, maps the alias "prod" and an
// empty value to EnvProduction, and rejects anything else outside the enum, so every module sees the same answer.
type DeployEnv string

const (
	EnvProduction  DeployEnv = "production" // default; enforces verify-full TLS, required keys, log allowlist
	EnvStaging     DeployEnv = "staging"
	EnvTest        DeployEnv = "test"
	EnvCI          DeployEnv = "ci"
	EnvLocal       DeployEnv = "local"
	EnvDevelopment DeployEnv = "development"
	EnvDev         DeployEnv = "dev" // the only value that allows plaintext SMTP and http IdP endpoints
)

// DeployEnvs lists the accepted values of app.deploy_env (besides the alias "prod").
var DeployEnvs = []DeployEnv{EnvProduction, EnvStaging, EnvTest, EnvCI, EnvLocal, EnvDevelopment, EnvDev}

// ParseDeployEnv normalizes raw (trim, lower-case). "" and "prod" give EnvProduction; an unknown value is an error.
func ParseDeployEnv(raw string) (DeployEnv, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "prod":
		return EnvProduction, nil
	}
	if e := DeployEnv(v); slices.Contains(DeployEnvs, e) {
		return e, nil
	}
	names := make([]string, len(DeployEnvs))
	for i, e := range DeployEnvs {
		names[i] = string(e)
	}
	return "", fmt.Errorf("unknown value %q: must be one of %s (alias: prod)", raw, strings.Join(names, ", "))
}

// IsProductionEnv reports whether raw names production. It fails closed: an unknown value counts as production.
// For code that only holds the raw string; code with a *Config uses Config.IsProduction.
func IsProductionEnv(raw string) bool {
	e, err := ParseDeployEnv(raw)
	return err != nil || e == EnvProduction
}

// AllowsDerivedSecrets reports the local environments (dev, development, local, test, ci) where a missing plugin DB
// password may be derived instead of read from a Secret.
func (e DeployEnv) AllowsDerivedSecrets() bool {
	switch e {
	case EnvDev, EnvDevelopment, EnvLocal, EnvTest, EnvCI:
		return true
	}
	return false
}

func (c *Config) normalizeDeployEnv() error {
	e, err := ParseDeployEnv(c.App.DeployEnv)
	if err != nil {
		src := "app.deploy_env"
		if _, ok := os.LookupEnv("WEBKIT_APP_DEPLOY_ENV"); ok {
			src = "app.deploy_env (env WEBKIT_APP_DEPLOY_ENV)"
		}
		return fmt.Errorf("invalid config: %s: %w", src, err)
	}
	c.App.DeployEnv = string(e)
	// The default Redis prefix embeds the canonical value ("prod" and "production" share keys).
	c.Redis.Prefix = c.String("redis.prefix", "wk:"+c.App.Name+":"+c.App.DeployEnv+":")
	return nil
}

// Env returns the normalized deploy environment. A bare Config{} built in a Go test (no Load, empty deploy_env)
// returns "" and is neither production nor dev; any other value that does not parse counts as production.
func (c *Config) Env() DeployEnv {
	if c == nil || (!c.loaded && strings.TrimSpace(c.App.DeployEnv) == "") {
		return ""
	}
	e, err := ParseDeployEnv(c.App.DeployEnv)
	if err != nil {
		return EnvProduction
	}
	return e
}

// IsProduction reports app.deploy_env=production (the default; "prod" and any case/spacing of it included).
func (c *Config) IsProduction() bool { return c.Env() == EnvProduction }

// IsDev reports app.deploy_env=dev (the only environment where plaintext SMTP and http IdP endpoints are allowed).
func (c *Config) IsDev() bool { return c.Env() == EnvDev }

// RequireVerifiedPostgresTLS checks the configured mode and all effective pgx targets.
func RequireVerifiedPostgresTLS(dsn string) error {
	errTLS := errors.New("sslmode must be verify-full on every PostgreSQL host")
	if sslMode(dsn) != "verify-full" {
		return errTLS
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return errTLS
	}
	tls := cfg.ConnConfig.TLSConfig
	if tls == nil || tls.InsecureSkipVerify || tls.ServerName == "" {
		return errTLS
	}
	for _, fallback := range cfg.ConnConfig.Fallbacks {
		tls := fallback.TLSConfig
		if tls == nil || tls.InsecureSkipVerify || tls.ServerName == "" {
			return errTLS
		}
	}
	return nil
}

// sslMode extracts sslmode from a postgres URL or key=value DSN ("" when absent). Like pgx, the last occurrence wins.
func sslMode(raw string) string {
	raw = strings.TrimSpace(raw)
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" {
		if v := u.Query()["sslmode"]; len(v) > 0 {
			return v[len(v)-1]
		}
		return ""
	}
	mode := ""
	for _, f := range strings.Fields(raw) {
		if v, ok := strings.CutPrefix(f, "sslmode="); ok {
			mode = v
		}
	}
	return mode
}

// Root returns the whole configuration behind a module section (components use it to read global keys: features.*, policies.*, audit.*, privacy.*).
func (s *Section) Root() *Config { return s.c }

// ObservabilityConfig is observability.* of webkit.yaml (Config.Observability).
type ObservabilityConfig struct {
	Tracing      bool
	OTLPEndpoint string
	LogLevel     string
	Pprof        bool // /debug/pprof on the ops listener, off by default (PRF-01)
}

// RootOf extracts the root *Config from the value handed as Deps.Config (nil when it is not a config section, e.g. in unit tests).
func RootOf(v any) *Config {
	if r, ok := v.(interface{ Root() *Config }); ok {
		return r.Root()
	}
	return nil
}

func (c *Config) Feature(name string) bool {
	if c != nil && c.Features != nil {
		if v, ok := c.Features[name]; ok {
			return v
		}
	}
	if def, ok := defaultFeatures[name]; ok {
		return def
	}
	return true
}

// SSOClientKey returns the secret env var WEBKIT_SSO_<ID>_CLIENT_KEY for an IdP (spec 8.2).
func (c *Config) SSOClientKey(providerID string) string {
	return os.Getenv("WEBKIT_SSO_" + envName(providerID) + "_CLIENT_KEY")
}

// Line returns the 1-based line number of key in webkit.yaml (0 if absent).
func (c *Config) Line(key string) int {
	if c == nil || c.lines == nil {
		return 0
	}
	return c.lines[key]
}

func envName(k string) string {
	return strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(k))
}

func (c *Config) lookup(key string) (any, bool) {
	if v, ok := os.LookupEnv("WEBKIT_" + envName(key)); ok {
		return v, true
	}
	if c == nil || c.flat == nil {
		return nil, false
	}
	v, ok := c.flat[key]
	return v, ok
}

// The parsers of the typed getters; Warnings uses the same ones to report what the getters ignore.
func parseBool(v any) (bool, bool) {
	b, err := strconv.ParseBool(fmt.Sprint(v))
	return b, err == nil
}

func parseInt(v any) (int, bool) {
	n, err := strconv.Atoi(fmt.Sprint(v))
	return n, err == nil
}

func parseDuration(v any) (time.Duration, bool) {
	d, err := time.ParseDuration(strings.TrimSpace(fmt.Sprint(v)))
	return d, err == nil
}

func (c *Config) String(key, def string) string {
	if v, ok := c.lookup(key); ok {
		return fmt.Sprint(v)
	}
	return def
}

func (c *Config) Bool(key string, def bool) bool {
	if v, ok := c.lookup(key); ok {
		if b, ok := parseBool(v); ok {
			return b
		}
	}
	return def
}

func (c *Config) Int(key string, def int) int {
	if v, ok := c.lookup(key); ok {
		if n, ok := parseInt(v); ok {
			return n
		}
	}
	return def
}

func (c *Config) Duration(key string, def time.Duration) time.Duration {
	if v, ok := c.lookup(key); ok {
		if d, ok := parseDuration(v); ok {
			return d
		}
	}
	return def
}

func (c *Config) List(key string, def []string) []string {
	v, ok := c.lookup(key)
	if !ok {
		return def
	}
	switch t := v.(type) {
	case []any:
		out := make([]string, len(t))
		for i, x := range t {
			out[i] = fmt.Sprint(x)
		}
		return out
	case []string:
		return slices.Clone(t)
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		parts := strings.Split(t, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return def
}

// Section returns the view of `modules.<name>.*`, implementing module.ConfigSection.
func (c *Config) Section(name string) *Section {
	return &Section{c: c, prefix: "modules." + name + "."}
}

type Section struct {
	c      *Config
	prefix string
}

func (s *Section) String(key, def string) string  { return s.c.String(s.prefix+key, def) }
func (s *Section) Bool(key string, def bool) bool { return s.c.Bool(s.prefix+key, def) }
func (s *Section) Int(key string, def int) int    { return s.c.Int(s.prefix+key, def) }

// Decode maps the section into a struct via json tags, strictly (an unknown YAML key is an error).
//
// Values come from webkit.yaml and from env WEBKIT_MODULES_<NAME>_<KEY>, env winning. Keys are taken from both the
// YAML section and the struct's own json tags, so a key can be set in env only, without a YAML placeholder (L1,
// review X4); nested structs map to dotted keys (WEBKIT_MODULES_<NAME>_<FIELD>_<SUBFIELD>). Env strings are
// converted to the field type: numbers and bools, time.Duration ("30s"), []string ("a,b" or a JSON array), or any
// JSON value.
func (s *Section) Decode(into any) error {
	m := map[string]any{}
	if s.c != nil && s.c.flat != nil {
		for k := range s.c.flat {
			if strings.HasPrefix(k, s.prefix) {
				v, _ := s.c.lookup(k)
				setPath(m, strings.Split(strings.TrimPrefix(k, s.prefix), "."), v)
			}
		}
	}
	if t := reflect.TypeOf(into); t != nil && t.Kind() == reflect.Pointer {
		s.overlayFields(m, t.Elem(), "")
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("config %s*: %w", s.prefix, err)
	}
	return nil
}

// Keys lists the section's keys set in YAML (relative, dotted); env-only keys are found through Decode's struct.
func (s *Section) Keys() []string {
	var out []string
	if s.c != nil {
		for k := range s.c.flat {
			if strings.HasPrefix(k, s.prefix) {
				out = append(out, strings.TrimPrefix(k, s.prefix))
			}
		}
	}
	slices.Sort(out)
	return out
}

var durationType = reflect.TypeFor[time.Duration]()

// overlayFields walks the json-tagged fields of t and sets every key present in yaml or env, converted to the
// field type.
func (s *Section) overlayFields(m map[string]any, t reflect.Type, path string) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		key := path + name
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct && ft != reflect.TypeFor[time.Time]() {
			s.overlayFields(m, ft, key+".")
			continue
		}
		if v, ok := s.c.lookup(s.prefix + key); ok {
			setPath(m, strings.Split(key, "."), coerce(v, ft))
		}
	}
}

// coerce converts an env string (yaml values are already typed) to a JSON-friendly value of type t.
func coerce(v any, t reflect.Type) any {
	str, ok := v.(string)
	if t == durationType {
		if ok {
			if d, err := time.ParseDuration(strings.TrimSpace(str)); err == nil {
				return int64(d)
			}
		}
		return v
	}
	if !ok || t.Kind() == reflect.String {
		return v
	}
	str = strings.TrimSpace(str)
	if t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.String && !strings.HasPrefix(str, "[") {
		out := []string{}
		for _, p := range strings.Split(str, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
		return out
	}
	var x any
	if json.Unmarshal([]byte(str), &x) == nil {
		return x
	}
	return v
}

// setPath stores v at the dotted path in nested maps (a scalar in the way is replaced).
func setPath(m map[string]any, parts []string, v any) {
	for i, p := range parts {
		if i == len(parts)-1 {
			m[p] = v
			return
		}
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
}

// scanNodeSecrets rejects secret keys anywhere in webkit.yaml, including inside sequences such as sso.providers[] (SEC-06).
func scanNodeSecrets(path, prefix string, n *yaml.Node) error {
	if n == nil {
		return nil
	}
	switch n.Kind {
	case yaml.DocumentNode:
		for _, ch := range n.Content {
			if err := scanNodeSecrets(path, prefix, ch); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			kn, vn := n.Content[i], n.Content[i+1]
			key := kn.Value
			if prefix != "" {
				key = prefix + "." + key
			}
			if isSecretKey(key) {
				return fmt.Errorf("%s:%d: secret key %q must not be in webkit.yaml; use env WEBKIT_%s", path, kn.Line, key, envName(key))
			}
			if err := scanNodeSecrets(path, key, vn); err != nil {
				return err
			}
		}
	case yaml.SequenceNode:
		for i, item := range n.Content {
			if err := scanNodeSecrets(path, fmt.Sprintf("%s[%d]", prefix, i), item); err != nil {
				return err
			}
		}
	}
	return nil
}

func flattenNode(prefix string, n *yaml.Node, out map[string]any, lines map[string]int) {
	if n == nil {
		return
	}
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		flattenNode(prefix, n.Content[0], out, lines)
		return
	}
	if n.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		kn, vn := n.Content[i], n.Content[i+1]
		key := kn.Value
		if prefix != "" {
			key = prefix + "." + key
		}
		switch vn.Kind {
		case yaml.MappingNode:
			flattenNode(key, vn, out, lines)
		case yaml.SequenceNode:
			var list []any
			_ = vn.Decode(&list)
			out[key] = list
			lines[key] = kn.Line
		default:
			var val any
			_ = vn.Decode(&val)
			out[key] = val
			lines[key] = kn.Line
		}
	}
}

// IntegrationConfig is one plugins.integrations.<id> profile as written in webkit.yaml (A4). Secrets are never
// here: auth.secret_ref names the environment variable that holds the credential.
type IntegrationConfig struct {
	Hosts         []IntegrationHost `yaml:"hosts"`
	AllowPrivate  bool              `yaml:"allow_private"` // default false; needs allowed_cidrs
	AllowedCIDRs  []string          `yaml:"allowed_cidrs"` // private ranges reachable with allow_private
	AllowHTTP     bool              `yaml:"allow_http"`    // default false: HTTPS only
	Auth          *IntegrationAuth  `yaml:"auth"`
	Timeout       time.Duration     `yaml:"timeout"`
	MaxResponseMB int               `yaml:"max_response_mb"`
}

// IntegrationHost is one exact DNS name with its ports (default 443).
type IntegrationHost struct {
	Host  string `yaml:"host"`
	Ports []int  `yaml:"ports"`
}

// IntegrationAuth is the credential the transport adds to requests inside the policy: type bearer | basic | header,
// SecretRef the environment variable holding the token or password, Header the header name (type header), Username
// the user of type basic.
type IntegrationAuth struct {
	Type      string `yaml:"type"`
	SecretRef string `yaml:"secret_ref"`
	Header    string `yaml:"header"`
	Username  string `yaml:"username"`
}

// decodeIntegrations decodes plugins.integrations of root strictly (nil when absent).
func decodeIntegrations(root *yaml.Node) (map[string]IntegrationConfig, error) {
	n := mappingChild(mappingChild(root, "plugins"), "integrations")
	if n == nil {
		return nil, nil
	}
	raw, err := yaml.Marshal(n)
	if err != nil {
		return nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var out map[string]IntegrationConfig
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("plugins.integrations: %w", err)
	}
	return out, nil
}

func mappingChild(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func isSecretKey(k string) bool {
	lk := strings.ToLower(k)
	if strings.HasPrefix(lk, "keys.") {
		return true
	}
	switch lk {
	case "db.url", "db.migrate_url", "db.listen_url", "db.privacy_url", "smtp.url", "redis.url",
		"storage.s3.access_key_id", "storage.s3.secret_access_key": // R3: env WEBKIT_STORAGE_S3_*
		return true
	}
	for _, s := range []string{"secret", "password", "private_key", "client_key", "api_key", "hmac_key"} {
		if strings.HasSuffix(lk, s) {
			return true
		}
	}
	return false
}

func validBrandLogo(s string) bool {
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	if strings.HasPrefix(s, "/") {
		return !strings.HasPrefix(s, "//")
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func validHexColor(s string) bool {
	if len(s) != 4 && len(s) != 7 {
		return false
	}
	if s[0] != '#' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// MachineTLSConfigured reports whether any of the four machine TLS settings is set.
func (c *Config) MachineTLSConfigured() bool {
	return c.TLS.CertFile != "" || c.TLS.KeyFile != "" || c.MachineCA.File != "" || c.MachineCA.KeyFile != ""
}

// validateMachineTLS fails fast on a partial or unreadable machine TLS setup: the four paths are all or nothing, and
// a configured path must be a readable file (a missing file must never silently downgrade the listener to HTTP).
func (c *Config) validateMachineTLS(addErr func(key, msg string)) {
	if !c.MachineTLSConfigured() {
		return
	}
	for _, f := range []struct{ key, env, val string }{
		{"tls.cert_file", "WEBKIT_TLS_CERT_FILE", c.TLS.CertFile},
		{"tls.key_file", "WEBKIT_TLS_KEY_FILE", c.TLS.KeyFile},
		{"machine_ca.file", "WEBKIT_MACHINE_CA_FILE", c.MachineCA.File},
		{"machine_ca.key_file", "WEBKIT_MACHINE_CA_KEY_FILE", c.MachineCA.KeyFile},
	} {
		if f.val == "" {
			addErr(f.key, "required when any of tls.cert_file, tls.key_file, machine_ca.file, machine_ca.key_file is set (env "+f.env+"); machine TLS is all or nothing")
			continue
		}
		fh, err := os.Open(f.val)
		if err != nil {
			addErr(f.key, fmt.Sprintf("file not readable (env %s): %v", f.env, err))
			continue
		}
		st, err := fh.Stat()
		_ = fh.Close()
		if err != nil || st.IsDir() {
			addErr(f.key, fmt.Sprintf("must be a regular file (env %s)", f.env))
		}
	}
}
