package config

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

// This file is the one list of configuration keys the framework reads (COR-07). Adding a c.String("a.b", ...) style
// read anywhere in go/ without a row here fails TestCOR07_RegistryMatchesCode.

// Kinds of a KeySpec. A value that does not parse as its kind is ignored and the default applies.
const (
	KindString   = "string"
	KindBool     = "bool"
	KindInt      = "int"
	KindDuration = "duration"
	KindList     = "list" // YAML sequence, or comma-separated in env
)

// Statuses of a KeySpec.
const (
	KeyActive = "active"
	KeyDead   = "dead" // accepted and without effect
)

// KeySpec describes one configuration key. Its environment variable is WEBKIT_<KEY>, dots as underscores.
type KeySpec struct {
	Key     string
	Kind    string
	Default string // as written in YAML; "" when empty or computed
	Status  string
	Desc    string
}

// Env returns the environment variable that overrides the key.
func (k KeySpec) Env() string { return "WEBKIT_" + envName(k.Key) }

var keyRows = []struct{ key, kind, def, desc string }{
	{"app.name", KindString, "", "application name (required)"},
	{"app.base_url", KindString, "", "public base URL (required)"},
	{"app.deploy_env", KindString, "production", "production, staging, test, ci, local, development or dev"},
	{"app.token_prefix", KindString, "", "prefix of API tokens; default the first 3 letters of app.name"},
	{"app.security_contact", KindString, "", "contact published in /.well-known/security.txt"},
	{"brand.logo", KindString, "", "logo path or URL"},
	{"brand.primary", KindString, "", "primary colour, hex"},
	{"locales", KindList, "vi,en", "supported locales"},
	{"default_locale", KindString, "vi", "locale used when the user has none"},

	{"http.addr", KindString, ":8080", "listen address"},
	{"http.read_timeout", KindDuration, "30s", "HTTP read timeout"},
	{"http.write_timeout", KindDuration, "30s", "HTTP write timeout"},
	{"http.read_header_timeout", KindDuration, "10s", "HTTP read header timeout"},
	{"server.trusted_proxies", KindList, "", "CIDRs or IPs allowed to set X-Forwarded-For"},
	{"server.shutdown_delay", KindDuration, "0s", "wait before closing listeners"},
	{"server.request_timeout", KindDuration, "30s", "deadline of an API request"},
	{"server.ops_addr", KindString, ":9090", "address of /metrics and /readyz; - shares http.addr"},
	{"tls.cert_file", KindString, "", "server certificate of the direct HTTPS listener"},
	{"tls.key_file", KindString, "", "key of tls.cert_file"},
	{"machine_ca.file", KindString, "", "client CA bundle of machine_tx"},
	{"machine_ca.key_file", KindString, "", "signing CA key of machine_tx"},

	{"db.url", KindString, "", "PostgreSQL DSN (env only)"},
	{"db.privacy_url", KindString, "", "DSN of the privacy role (env only)"},
	{"db.migrate_url", KindString, "", "DSN of the migrate role (env only)"},
	{"db.listen_url", KindString, "", "direct DSN for LISTEN (env only)"},
	{"db.max_conns", KindInt, "10", "pool size per pod"},
	{"db.min_conns", KindInt, "0", "idle connections kept"},
	{"db.max_conn_lifetime", KindDuration, "30m", "connection lifetime"},
	{"db.max_conn_idle_time", KindDuration, "5m", "idle connection timeout"},
	{"db.health_check_period", KindDuration, "1m", "pool health check interval"},
	{"db.statement_timeout", KindDuration, "10s", "statement timeout"},
	{"db.migrate_lock_timeout", KindDuration, "5s", "lock timeout of migrations"},
	{"db.query_exec_mode", KindString, "cache_statement", "pgx query exec mode"},
	{"db.expected_replicas", KindInt, "1", "pods assumed by the connection budget"},
	{"db.reserved_conns", KindInt, "3", "connections left out of the budget"},
	{"db.allow_overcommit", KindBool, "false", "start although the budget exceeds max_connections"},
	{"redis.url", KindString, "", "Redis URL (env only)"},
	{"redis.prefix", KindString, "", "key prefix; default wk:<app.name>:<app.deploy_env>:"},
	{"redis.principal_cache", KindBool, "true", "cache principals in Redis"},
	{"smtp.url", KindString, "", "SMTP URL (env only)"},
	{"smtp.from", KindString, "", "sender address"},
	{"smtp.allowed_hosts", KindList, "", "SMTP hosts an admin may configure"},

	{"policies.mfa_required", KindBool, "true", "require MFA"},
	{"policies.step_up", KindBool, "false", "ask the MFA code again before admin changes (15-minute window)"},
	{"policies.session_idle", KindDuration, "30m", "session idle timeout"},
	{"policies.session_absolute", KindDuration, "12h", "session absolute timeout"},
	{"policies.personal_token_max_days", KindInt, "90", "longest personal token"},
	{"policies.sa_token_max_days", KindInt, "365", "longest service account token"},
	{"policies.inactive_lock_days", KindInt, "90", "lock idle accounts; 0 off"},
	{"policies.unused_token_days", KindInt, "90", "report idle tokens; 0 off"},

	{"audit.retention_months", KindInt, "12", "audit retention"},
	{"audit.tamper_evidence", KindString, "none", "none or hash_chain (audit hash chain); left unset in production, a startup warning says the chain is off"},
	{"audit.forward", KindString, "", "stdout or an http(s) destination"},
	{"audit.forward_include_pii", KindBool, "false", "add PII to forwarded events"},
	{"audit.forward_batch_size", KindInt, "100", "events per request"},
	{"audit.forward_timeout", KindDuration, "10s", "timeout per attempt"},
	{"audit.forward_max_attempts", KindInt, "10", "attempts before dead letter"},
	{"audit.forward_tls_verify", KindBool, "true", "verify the destination certificate"},
	{"audit.forward_ca_file", KindString, "", "extra CA bundle"},
	{"audit.forward_auth_header", KindString, "Authorization", "header of the credential"},
	{"audit.forward_auth_env", KindString, "WEBKIT_AUDIT_FORWARD_AUTH", "env var holding the credential"},

	{"limits.import_max_mb", KindInt, "10", "largest import file"},
	{"limits.import_max_rows", KindInt, "5000", "rows per import"},
	{"limits.upload_max_mb", KindInt, "", "multipart body ceiling; default max(10, limits.import_max_mb)"},
	{"limits.page_size_max", KindInt, "200", "largest page size"},
	{"limits.api_per_minute", KindInt, "600", "API rate limit per actor"},
	{"limits.rate_limit_store", KindString, "redis", "redis, postgres or memory"},
	{"limits.bulk_read_flush_interval", KindDuration, "5s", "flush interval of the bulk read counter"},
	{"limits.bulk_read_flush_keys", KindInt, "500", "actors per bulk read flush"},
	{"api.validate_requests", KindString, "", "off, log or enforce"},

	{"observability.tracing", KindString, "false", "bool, or an OTLP endpoint"},
	{"observability.otlp_endpoint", KindString, "", "OTLP endpoint"},
	{"observability.log_level", KindString, "info", "debug, info, warn or error"},
	{"observability.log_allowlist_extra", KindList, "", "extra log attribute keys kept in production"},
	{"observability.pprof", KindBool, "false", "serve CPU/heap/goroutine/trace profiles on the ops listener (server.ops_addr) only"},

	{"sso.mode", KindString, "off", "off, optional or enforced"},
	{"sso.provisioning", KindString, "invite_only", "invite_only or jit"},
	{"sso.providers", KindList, "", "identity providers"},
	{"sso.provider_ids", KindList, "", "legacy form of sso.providers"},
	{"sso.allowed_domains", KindList, "", "e-mail domains of jit provisioning"},
	{"sso.mfa_source", KindString, "app", "app or idp"},
	{"sso.mfa_amr_values", KindList, "mfa,otp,hwk", "amr values counted as MFA"},
	{"sso.break_glass_users", KindList, "", "emergency accounts"},
	{"sso.scim_grantable_permissions", KindList, "", "permissions SCIM may grant"},
	{"sso.rp_logout", KindBool, "true", "log out at the identity provider too"},
	{"privacy.notice", KindBool, "true", "privacy notice gate"},
	{"migrate.on_start", KindBool, "false", "migrate at start"},

	{"keys.page_token", KindString, "", "page token and download signing secret (env only)"},
	{"keys.totp", KindString, "", "keyring of TOTP secrets (env only)"},
	{"keys.csrf", KindString, "", "keyring of CSRF tokens (env only)"},
	{"keys.sso_cookie", KindString, "", "keyring of SSO cookies (env only)"},
	{"keys.job_seal", KindString, "", "keyring of job payloads (env only)"},
	{"keys.audit_hmac", KindString, "", "audit HMAC key (env only)"},
	{"keys.audit_hmac_previous", KindString, "", "previous audit HMAC keys (env only)"},

	{"jobs.concurrency", KindInt, "4", "job workers per pod"},
	{"jobs.handler_timeout", KindDuration, "0", "default timeout of job and event handlers; 0 = none (handlers may set their own)"},
	{"jobs.lease_duration", KindDuration, "5m", "how long a running job stays claimed without a renewal (renewed every third of it while the handler runs); a job whose worker stopped is taken over after it; a JobHandler.Lease overrides it"},
	{"jobs.unregistered_fail_after", KindDuration, "24h", "a worker that claims a job or event delivery whose job or subscription its build does not register puts it back without using an attempt, for a replica that runs it (rolling update, plugin missing on a pod); work that has been put back for this long, so that no replica ran it, is failed (code unregistered_job or unregistered_subscription) unless its plugin is still installed; values under 1h are raised to 1h"},
	{"jobs.redis_redispatch_after", KindDuration, "1m", "Redis transport: a job published to the stream and still queued after this long is published again"},
	{"jobs.redis_dispatch_claim_timeout", KindDuration, "5s", "Redis transport: a publish claim not confirmed within this long (dispatcher stopped) is taken over by another pod; capped to jobs.redis_redispatch_after; pod clocks must agree within it, otherwise a job may be published twice (it still runs once)"},
	{"events.concurrency", KindInt, "1", "event dispatchers per pod; only unordered subscriptions run in parallel with each other"},

	{"storage.backend", KindString, "db", "db or s3"},
	{"storage.s3.endpoint", KindString, "", "S3 endpoint"},
	{"storage.s3.region", KindString, "us-east-1", "S3 region"},
	{"storage.s3.bucket", KindString, "", "S3 bucket"},
	{"storage.s3.prefix", KindString, "", "object name prefix"},
	{"storage.s3.virtual_host", KindBool, "false", "virtual host style URLs"},
	{"storage.s3.access_key_id", KindString, "", "S3 access key (env only)"},
	{"storage.s3.secret_access_key", KindString, "", "S3 secret key (env only)"},
	{"storage.max_quota_mb", KindInt, "10240", "ceiling of a namespace quota"},
	{"storage.max_object_mb", KindInt, "100", "ceiling of an object"},
	{"storage.max_objects", KindInt, "100000", "ceiling of objects per namespace"},
	{"storage.scan.clamav_addr", KindString, "", "clamd host:port"},
	{"storage.scan.timeout", KindDuration, "1m", "scan timeout"},
	{"storage.pending_ttl", KindDuration, "1h", "age of abandoned uploads"},
	{"storage.orphan_gc.schedule", KindString, "*/15 * * * *", "cron schedule"},
	{"storage.orphan_gc.limit", KindInt, "500", "objects per run"},
	{"storage.orphan_gc.timeout", KindDuration, "2m", "timeout per run"},

	{"plugins.provisioning", KindString, "managed", "how plugin database roles are provisioned"},
	{"plugins.approval.dev_auto_approve", KindBool, "false", "approve plugins on first install (never production)"},
	{"plugins.init_timeout", KindDuration, "30s", "deadline of a plugin Init"},
	{"plugins.max_pods", KindInt, "10", "pods that open plugin pools"},
	{"plugins.max_concurrency", KindInt, "256", "ceiling of plugin concurrency"},
	{"plugins.max_db_pool", KindInt, "8", "ceiling of a plugin pool"},
	{"plugins.max_rate_limit", KindInt, "5000", "ceiling of a plugin rate limit"},
	{"plugins.max_lock_timeout", KindDuration, "10s", "ceiling of plugin lock_timeout"},
	{"plugins.max_idle_in_transaction_timeout", KindDuration, "1m", "ceiling of plugin idle in transaction"},
	{"plugins.db_pool_idle_time", KindDuration, "2m", "idle time of plugin connections"},
	{"plugins.audit_max_pending", KindInt, "10000", "queued audit entries per plugin"},
	{"plugins.cache_ttl", KindDuration, "30s", "plugin state cache"},
	{"plugins.breaker.threshold", KindInt, "20", "failures that trip the breaker"},
	{"plugins.breaker.window", KindDuration, "1m", "breaker window"},
	{"plugins.breaker.cooldown", KindDuration, "5m", "first cooldown of a tripped plugin before it recovers"},
	{"plugins.breaker.max_cooldown", KindDuration, "1h", "ceiling of the doubling cooldown"},
	{"plugins.breaker.reset_after", KindDuration, "30m", "healthy time after which the trip streak resets"},
	{"plugins.breaker.max_recoveries", KindInt, "5", "trips in a streak before the plugin needs an operator"},
	{"plugins.breaker.auto_recover", KindBool, "true", "recover tripped plugins automatically; false keeps them tripped until enabled"},
	{"plugins.watchdog.enabled", KindBool, "true", "database watchdog"},
	{"plugins.watchdog.interval", KindDuration, "5s", "watchdog interval"},
	{"plugins.watchdog.advisory_hold", KindDuration, "30s", "longest advisory lock"},
	{"plugins.watchdog.max_transaction_age", KindDuration, "5m", "longest plugin transaction"},
	{"plugins.strict_env_namespace", KindBool, "true", "refuse a plugin secret in the env namespace of another plugin"},
	{"plugins.workspace.dir", KindString, "", "workspace directory"},
	{"plugins.workspace.deployment", KindString, "", "deployment id of a shared workspace"},
	{"plugins.workspace.quota_mb", KindInt, "256", "workspace quota per plugin"},
	{"plugins.workspace.max_file_mb", KindInt, "0", "largest workspace file"},
	{"plugins.workspace.ttl", KindDuration, "1h", "age of removed files"},
	{"plugins.workspace.cleanup_interval", KindDuration, "10m", "cleanup interval"},

	{"config.warn_unknown", KindBool, "true", "warn about unknown keys and WEBKIT_* variables"},
	{"config.strict", KindBool, "true", "fail the start on every configuration warning; false only logs them (transition opt-out; a short keys.page_token still refuses the start in production)"},
}

// deadKeys are accepted and do nothing. An empty, false or zero value asks for nothing and is not reported.
var deadKeys = []KeySpec{
	{Key: "http.max_body_bytes", Kind: KindInt, Status: KeyDead, Desc: "the JSON body limit is fixed at 1 MiB"},
	{Key: "seed.roles", Kind: KindString, Status: KeyDead, Desc: "roles are not seeded from the configuration"},
	{Key: "observability.tracing.enabled", Kind: KindBool, Status: KeyDead, Desc: "set observability.tracing"},
	{Key: "observability.tracing.endpoint", Kind: KindString, Status: KeyDead, Desc: "set observability.otlp_endpoint"},
}

// Registry returns every configuration key the framework knows, sorted by key. Module keys (modules.<name>.*) and
// plugins.integrations are not listed.
func Registry() []KeySpec {
	out := make([]KeySpec, 0, len(keyRows)+len(deadKeys)+len(defaultFeatures))
	for _, r := range keyRows {
		out = append(out, KeySpec{Key: r.key, Kind: r.kind, Default: r.def, Status: KeyActive, Desc: r.desc})
	}
	for name, def := range defaultFeatures {
		out = append(out, KeySpec{Key: "features." + name, Kind: KindBool, Default: fmt.Sprint(def), Status: KeyActive, Desc: "feature flag"})
	}
	out = append(out, deadKeys...)
	slices.SortFunc(out, func(a, b KeySpec) int { return strings.Compare(a.Key, b.Key) })
	return out
}

// Warning is a configuration problem that does not stop the start. It never contains the configured value.
type Warning struct {
	Key     string // dotted key, or the name of an unknown environment variable
	Line    int    // line in webkit.yaml; 0 when the value comes from the environment
	Message string
}

// Key prefixes whose names are chosen by the operator, a module or a plugin.
var dynamicKeyPrefixes = []string{"modules.", "features.", "plugins.integrations.", "sso.providers."}

var (
	// WEBKIT_* variables that are not configuration keys: read elsewhere by the framework, by its tooling and
	// docker-compose files, or named by an operator or plugin.
	knownEnv = []string{"WEBKIT_CONFIG", "WEBKIT_WEB_DIR", "WEBKIT_AUDIT_FORWARD_AUTH", "WEBKIT_PASSWORD_LIST",
		"WEBKIT_ROOT", "WEBKIT_IMAGE", "WEBKIT_GO_IMAGE", "WEBKIT_VERSION", "WEBKIT_COMMIT", "WEBKIT_BUILT_AT",
		"WEBKIT_API"} // WEBKIT_API: dev proxy target of a scaffolded app (vite.config)
	knownEnvPrefixes = []string{"WEBKIT_PLUGIN_", "WEBKIT_MODULES_", "WEBKIT_INTEGRATION_", "WEBKIT_FEATURES_",
		"WEBKIT_SSO_PROVIDERS_", "WEBKIT_TEST_", "WEBKIT_CORE_"}
	ssoClientKeyEnv = regexp.MustCompile(`^WEBKIT_SSO_.+_CLIENT_KEY$`)
	// Kubernetes adds these for every Service named webkit*; docker-compose uses *_PORT for published ports.
	serviceLinkEnv = regexp.MustCompile(`(_SERVICE_HOST|_SERVICE_PORT(_[A-Z0-9_]+)?|_PORT|_PORT_[0-9]+_(TCP|UDP|SCTP)(_(PROTO|PORT|ADDR))?)$`)
)

// Warnings lists what the configuration holds and the framework ignores: values that do not parse, dead keys, a weak
// page token key and (unless config.warn_unknown=false) unknown YAML keys and WEBKIT_* variables. Keys a project
// reads for itself outside modules.<name> count as unknown. Validate logs the list.
func (c *Config) Warnings() []Warning {
	return c.warnings(true)
}

func (c *Config) warnings(includeWeakPageToken bool) []Warning {
	if c == nil {
		return nil
	}
	var out []Warning
	specs := map[string]KeySpec{}
	envs := map[string]bool{}
	for _, k := range Registry() {
		specs[k.Key] = k
		envs[k.Env()] = true
	}
	// add reports key, with the place its effective value comes from.
	add := func(key, msg string) {
		w := Warning{Key: key, Message: msg}
		if env := "WEBKIT_" + envName(key); hasEnv(env) {
			w.Message += " (env " + env + ")"
		} else if w.Line = c.lines[key]; w.Line > 0 {
			w.Message += fmt.Sprintf(" (webkit.yaml line %d)", w.Line)
		}
		out = append(out, w)
	}
	for key, spec := range specs {
		v, ok := c.lookup(key)
		if !ok {
			continue
		}
		if spec.Status == KeyDead {
			if !isZeroValue(v) {
				add(key, "ignored, it has no effect: "+spec.Desc)
			}
			continue
		}
		if msg := parseProblem(spec.Kind, v); msg != "" {
			add(key, msg)
		}
	}
	for k := range c.flat { // features.<name> of a project: still a bool
		if _, known := specs[k]; !known && strings.HasPrefix(k, "features.") {
			v, _ := c.lookup(k)
			if msg := parseProblem(KindBool, v); msg != "" {
				add(k, msg)
			}
		}
	}
	if includeWeakPageToken {
		if msg := c.weakPageToken(); msg != "" {
			out = append(out, Warning{Key: "keys.page_token", Message: msg})
		}
	}
	if c.Bool("config.warn_unknown", true) {
		out = append(out, c.unknownWarnings(specs, envs)...)
	}
	slices.SortFunc(out, func(a, b Warning) int { return strings.Compare(a.Key, b.Key) })
	return out
}

func (c *Config) unknownWarnings(specs map[string]KeySpec, envs map[string]bool) []Warning {
	var out []Warning
	var keys, envNames []string
	for k, s := range specs {
		keys = append(keys, k)
		envNames = append(envNames, s.Env())
	}
	slices.Sort(keys)
	slices.Sort(envNames)
	for k := range c.flat {
		if _, ok := specs[k]; ok || slices.ContainsFunc(dynamicKeyPrefixes, func(p string) bool { return strings.HasPrefix(k, p) }) {
			continue
		}
		w := Warning{Key: k, Line: c.lines[k], Message: "unknown key, ignored by the framework"}
		if s := closest(k, keys); s != "" {
			w.Message += "; did you mean " + s + "?"
		}
		if w.Line > 0 {
			w.Message += fmt.Sprintf(" (webkit.yaml line %d)", w.Line)
		}
		out = append(out, w)
	}
	// Variables whose name the configuration itself chooses.
	chosen := []string{c.String("audit.forward_auth_env", "")}
	for _, in := range c.Plugins.Integrations {
		if in.Auth != nil {
			chosen = append(chosen, in.Auth.SecretRef)
		}
	}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, "WEBKIT_") || envs[name] || slices.Contains(knownEnv, name) || slices.Contains(chosen, name) ||
			slices.ContainsFunc(knownEnvPrefixes, func(p string) bool { return strings.HasPrefix(name, p) }) ||
			ssoClientKeyEnv.MatchString(name) || serviceLinkEnv.MatchString(name) {
			continue
		}
		w := Warning{Key: name, Message: "unknown environment variable, ignored by the framework"}
		if s := closest(name, envNames); s != "" {
			w.Message += "; did you mean " + s + "?"
		}
		out = append(out, w)
	}
	return out
}

func hasEnv(name string) bool { _, ok := os.LookupEnv(name); return ok }

func isZeroValue(v any) bool {
	switch s := strings.TrimSpace(fmt.Sprint(v)); s {
	case "", "<nil>", "false", "0", "[]":
		return true
	}
	return false
}

// parseProblem says why the getter of kind falls back to the default for v ("" when it does not). An empty value
// asks for the default.
func parseProblem(kind string, v any) string {
	if v == nil || v == "" {
		return ""
	}
	ok := true
	switch kind {
	case KindBool:
		_, ok = parseBool(v)
	case KindInt:
		_, ok = parseInt(v)
	case KindDuration:
		_, ok = parseDuration(v)
	case KindList:
		switch v.(type) {
		case []any, []string, string:
		default:
			ok = false
		}
	}
	if ok {
		return ""
	}
	return "not a valid " + kind + ", using the default"
}

// closest returns the candidate within edit distance 2 of s ("" when there is none).
func closest(s string, candidates []string) string {
	best, bestD := "", 3
	for _, c := range candidates {
		if d := editDistance(s, c); d < bestD {
			best, bestD = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diag := prev[0]
		prev[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			diag, prev[j] = prev[j], min(prev[j]+1, prev[j-1]+1, diag+cost)
		}
	}
	return prev[len(b)]
}
