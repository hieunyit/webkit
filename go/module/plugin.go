package module

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	corecatalog "github.com/hieunyit/webkit/contracts/core-api"
)

// Plugin is a Module shipped as a drop-in plugin (plugins/<id>, PLATFORM-EXT-PLAN §1). Manifest returns the raw
// plugin.yaml, embedded with go:embed by the plugin's root package. Register it with App.UsePlugin: the core then
// gates its routes, jobs, events and extensions by the plugin state (enabled, disabled, failed, tripped, missing,
// pending_approval) and checks at startup that everything it registers is declared in Manifest().capabilities.
type Plugin interface {
	Module
	Manifest() []byte
}

// PluginManifest is the parsed plugin.yaml (docs/plans/plugin-contract.md §2).
type PluginManifest struct {
	ID               string         `yaml:"id" json:"id"`
	Name             I18n           `yaml:"name" json:"name"`
	Description      I18n           `yaml:"description" json:"description"`
	Version          string         `yaml:"version" json:"version"`
	WebkitCompat     string         `yaml:"webkit_compat" json:"webkit_compat"`
	DefaultEnabled   bool           `yaml:"default_enabled" json:"default_enabled"`
	CanDisable       *bool          `yaml:"can_disable" json:"can_disable"` // nil = true
	Critical         bool           `yaml:"critical" json:"critical"`       // Init/Deps failure stops the server
	SecurityRelevant bool           `yaml:"security_relevant" json:"security_relevant"`
	Requires         []string       `yaml:"requires" json:"requires"`
	Backend          PluginBackend  `yaml:"backend" json:"backend"`
	Frontend         PluginFrontend `yaml:"frontend" json:"frontend"`
	OpenAPI          string         `yaml:"openapi" json:"openapi"`
	ProvidesServices []string       `yaml:"provides_services" json:"provides_services"`
	RequiresServices []string       `yaml:"requires_services" json:"requires_services"`
	// Dependencies are the third-party Go module paths the plugin backend may import (P7 re-review): pluginlint
	// refuses any other non-std, non-webkit import. Part of ApprovalHash, so a new dependency needs an approval.
	Dependencies []string `yaml:"dependencies" json:"dependencies"`
	// Isolation is trusted | isolated | remote ("" = isolated), plugin-contract §R.2: trusted plugins run on the core
	// role and pool like a core module; isolated plugins get their own role and pool; remote plugins run out of
	// process (not available in this build: a compiled remote plugin is failed).
	Isolation string `yaml:"isolation" json:"isolation"`
	// ApprovalMode is git | ui ("" = git in process, ui for remote), §R.5: in git mode a capability set equal to the
	// committed plugins.capabilities.json is approved at startup by the deploy.
	ApprovalMode string `yaml:"approval_mode" json:"approval_mode"`
	// Tier is light | standard | heavy ("" = standard), §R.7: the default limits (pool, concurrency, rate limit).
	Tier   string       `yaml:"tier" json:"tier"`
	Limits PluginLimits `yaml:"limits" json:"limits"`
	// Profile is "<id>@<version>" (contracts/core-api/profiles.yaml, PR-06): the vocabulary of capabilities.use.
	// It grants nothing by itself and is not part of ApprovalHash: ParseManifest expands capabilities.use into the
	// explicit capabilities, and those are hashed. isolation: isolated only.
	Profile      string       `yaml:"profile" json:"profile,omitempty"`
	Capabilities Capabilities `yaml:"capabilities" json:"capabilities"`
}

// Disablable reports can_disable (default true).
func (m *PluginManifest) Disablable() bool { return m.CanDisable == nil || *m.CanDisable }

// PluginBackend locates the Go package of a plugin (used by tools/webkit-plugin sync).
type PluginBackend struct {
	Package     string   `yaml:"package" json:"package"`
	Constructor string   `yaml:"constructor" json:"constructor"`
	CSVLists    []string `yaml:"csv_lists" json:"csv_lists"` // list paths opted into Accept: text/csv (⊆ capabilities.csv_exports)
}

// PluginFrontend locates the frontend entry of a plugin.
type PluginFrontend struct {
	Entry string `yaml:"entry" json:"entry"`
}

// PluginLimits are per-plugin ceilings (PLATFORM-EXT-PLAN §1.9.3); 0 = the core default; values above the core
// ceiling are clamped.
type PluginLimits struct {
	Concurrency int           `yaml:"concurrency" json:"concurrency"` // in-flight HTTP requests
	Timeout     time.Duration `yaml:"timeout" json:"timeout"`         // per-request deadline (≤ server.request_timeout)
	DBPool      int           `yaml:"db_pool" json:"db_pool"`         // max connections of the plugin pool
	JobWorkers  int           `yaml:"job_workers" json:"job_workers"` // concurrent jobs + event deliveries
	RateLimit   float64       `yaml:"rate_limit" json:"rate_limit"`   // req/s for the whole route group
	Burst       int           `yaml:"burst" json:"burst"`
	// Session guards of the plugin's DB role (Q2), clamped to the core ceilings (db.statement_timeout,
	// plugins.max_lock_timeout, plugins.max_idle_in_transaction_timeout) and set with ALTER ROLE at migrate time.
	// Zero = the core default (statement: min(db.statement_timeout, timeout); lock 5s; idle in transaction 30s).
	StatementTimeout         time.Duration `yaml:"statement_timeout" json:"statement_timeout"`
	LockTimeout              time.Duration `yaml:"lock_timeout" json:"lock_timeout"`
	IdleInTransactionTimeout time.Duration `yaml:"idle_in_transaction_timeout" json:"idle_in_transaction_timeout"`
}

// Capabilities is everything a plugin may do (PLATFORM-EXT-PLAN §1.9.1). What the plugin actually registers must
// be a subset, or the plugin is marked failed at startup. A change of Hash() since the last approval puts the
// plugin in pending_approval.
type Capabilities struct {
	// Use are bundles of the manifest's profile (PR-06), as written; ParseManifest has already added what they stand
	// for to the explicit fields below. Never serialized: the canonical form, the approved set and the approval hash
	// only see the expansion, so a manifest written with use and one written with the same explicit fields are equal.
	Use             []string      `yaml:"use" json:"-"`
	Routes          []string      `yaml:"routes" json:"routes"`
	PublicRoutes    []PublicRoute `yaml:"public_routes" json:"public_routes"`
	Permissions     []string      `yaml:"permissions" json:"permissions"`
	Resources       []string      `yaml:"resources" json:"resources"`
	AuditActions    []string      `yaml:"audit_actions" json:"audit_actions"`
	EventsPublish   []string      `yaml:"events_publish" json:"events_publish"`
	EventsSubscribe []string      `yaml:"events_subscribe" json:"events_subscribe"`
	Jobs            []string      `yaml:"jobs" json:"jobs"`
	CoreRead        []string      `yaml:"core_read" json:"core_read"`
	Egress          []EgressRule  `yaml:"egress" json:"egress"`
	Secrets         []string      `yaml:"secrets" json:"secrets"`
	PersonalData    bool          `yaml:"personal_data" json:"personal_data"`
	CSVExports      []string      `yaml:"csv_exports" json:"csv_exports"`
	Search          bool          `yaml:"search" json:"search"`
	SavedFilters    []string      `yaml:"saved_filters" json:"saved_filters"`
	Slots           []string      `yaml:"slots" json:"slots"`
	Settings        []string      `yaml:"settings" json:"settings"`
	// Notify lets the plugin send in-app/email notifications (Deps.Notify, core_api.notify_send): recipients are
	// users only and every NotificationType code must start with "<id>.". Without it Deps.Notify is refused.
	Notify bool `yaml:"notify" json:"notify"`
	// HumanTx allows the plugin to request transaction-bound human authorization through Deps.Human.
	// This is a separate reviewed capability from route permissions and audit writes.
	//
	// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
	HumanTx bool `yaml:"human_tx" json:"human_tx,omitempty"`
	// MachineTx enables the separately approved machine credential adapter for isolated plugins.
	//
	// Experimental: may change or be removed in a MINOR release (docs/en/guides/public-api.md, section Experimental).
	MachineTx bool `yaml:"machine_tx" json:"machine_tx,omitempty"`
	// Storage is the plugin's object-store quota (R3, Deps.Storage); nil = no storage. A pointer with omitempty so the
	// approval hash of a plugin without storage is unchanged.
	Storage *StorageCapability `yaml:"storage" json:"storage,omitempty"`
	// PluginRead are "<plugin>.<object>" entries (isolated plugins, §R.4): SELECT on <plugin>_api.<object>, an object
	// the other plugin lists in its Exports; <plugin> must be in requires.
	PluginRead []string `yaml:"plugin_read" json:"plugin_read,omitempty"`
	// Exports are the objects of schema <id>_api other plugins may read with plugin_read (§R.4).
	Exports []string `yaml:"exports" json:"exports,omitempty"`
	// CoreReferences ⊆ {users, groups}: REFERENCES on core.users(id) / core.groups(id), so a plugin migration may
	// declare a foreign key to them (ON DELETE CASCADE or SET NULL only), §R.4.
	CoreReferences []string `yaml:"core_references" json:"core_references,omitempty"`
	// Datasets are the "<id>.<name>" ids of the reporting datasets the plugin serves (Extensions.Datasets, R2);
	// each registered DatasetProvider must be listed.
	Datasets []string `yaml:"datasets" json:"datasets,omitempty"`
	// DatasetsRead are the dataset ids the plugin may query through Deps.Datasets on behalf of the current actor
	// (exact, "<module>.*" or "*"; R2). The actor's own permissions still apply.
	DatasetsRead []string `yaml:"datasets_read" json:"datasets_read,omitempty"`
	// MCPTools are explicit module.tool names approved for the core MCP gateway; unapproved plugin tools are rejected.
	MCPTools []string `yaml:"mcp_tools" json:"mcp_tools,omitempty"`
	// Integrations are ids of operator-configured integration profiles (webkit.yaml plugins.integrations.<id>, A4):
	// Deps.Integrations.Client(id) reaches only the hosts, ports and networks of that profile's approved policy, with
	// the credential injected by the transport. Omitted when empty, so the approval hash of a plugin without them is
	// unchanged.
	Integrations []string `yaml:"integrations" json:"integrations,omitempty"`
}

// Isolation levels of a plugin (PluginManifest.Isolation, plugin-contract §R.2).
const (
	IsolationTrusted  = "trusted"
	IsolationIsolated = "isolated"
	IsolationRemote   = "remote"
)

// Approval modes (PluginManifest.ApprovalMode, plugin-contract §R.5).
const (
	ApprovalGit = "git"
	ApprovalUI  = "ui"
)

// Tiers (PluginManifest.Tier, plugin-contract §R.7).
const (
	TierLight    = "light"
	TierStandard = "standard"
	TierHeavy    = "heavy"
)

// EffectiveIsolation is Isolation with its default (isolated).
func (m *PluginManifest) EffectiveIsolation() string {
	if m.Isolation == "" {
		return IsolationIsolated
	}
	return m.Isolation
}

// EffectiveApprovalMode is ApprovalMode with its default (git in process, ui for remote).
func (m *PluginManifest) EffectiveApprovalMode() string {
	if m.ApprovalMode != "" {
		return m.ApprovalMode
	}
	if m.EffectiveIsolation() == IsolationRemote {
		return ApprovalUI
	}
	return ApprovalGit
}

// EffectiveTier is Tier with its default (standard).
func (m *PluginManifest) EffectiveTier() string {
	if m.Tier == "" {
		return TierStandard
	}
	return m.Tier
}

// PluginReadTarget splits a plugin_read entry "<plugin>.<object>".
func PluginReadTarget(entry string) (plugin, object string, ok bool) {
	plugin, object, ok = strings.Cut(entry, ".")
	return plugin, object, ok && pluginIDRe.MatchString(plugin) && objectNameRe.MatchString(object)
}

// PublicRoute is a route reachable without authentication; Reason is mandatory.
type PublicRoute struct {
	Method string `yaml:"method" json:"method"`
	Path   string `yaml:"path" json:"path"`
	Reason string `yaml:"reason" json:"reason"`
}

// EgressRule allows outbound calls to Host (exact or "*.example.com") on Ports (default 443).
type EgressRule struct {
	Host  string `yaml:"host" json:"host"`
	Ports []int  `yaml:"ports" json:"ports"`
}

// SecretReader returns the plugin's declared WEBKIT_PLUGIN_<ID>_* environment secrets (Deps.Secrets).
type SecretReader interface {
	Get(name string) (string, error)
}

// ErrSecretNotDeclared is returned by SecretReader.Get for a name outside capabilities.secrets.
var ErrSecretNotDeclared = errors.New("secret not declared in plugin capabilities")

// IsPluginDBCredentialEnv reports whether name has the form of a plugin database credential,
// WEBKIT_PLUGIN_<ID>_DB_PASSWORD or WEBKIT_PLUGIN_<ID>_DB_URL. Because a plugin id may contain "_", such a name below
// the prefix of plugin inv can be the credential of plugin inv_x, so no plugin may declare or read one (COR-06).
func IsPluginDBCredentialEnv(name string) bool {
	return strings.HasPrefix(name, "WEBKIT_PLUGIN_") && (strings.HasSuffix(name, "_DB_PASSWORD") || strings.HasSuffix(name, "_DB_URL"))
}

var (
	pluginIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}$`)
	// secretNameRe is the shape of a capabilities.secrets entry (as plugin.schema.json), COR-06.
	secretNameRe = regexp.MustCompile(`^WEBKIT_PLUGIN_[A-Z0-9_]+$`)
	semverRe     = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
	capNameRe    = regexp.MustCompile(`^[a-z][a-z0-9_]*([.:][a-z0-9_*]+)*([.:]\*)?$`)
	routePathRe  = regexp.MustCompile(`^(/[A-Za-z0-9_.{}:-]+)+$`)
	// objectNameRe: a table or view name of a plugin's <id>_api schema (plugin_read, exports).
	objectNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	// IntegrationIDRe is the form of an integration profile id (capabilities.integrations, plugins.integrations.<id>).
	IntegrationIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
)

// corePrefixes are the /api/v1 path prefixes owned by the core; plugin route prefixes must not overlap them.
var corePrefixes = []string{"/auth", "/me", "/users", "/groups", "/service-accounts", "/roles", "/role-bindings",
	"/permissions", "/audit-events", "/settings", "/jobs", "/imports", "/exports", "/search", "/saved-filters",
	"/notifications", "/meta", "/plugins", "/integration-policies", "/sso-providers", "/sso-group-mappings", "/scim",
	"/privacy-notice", "/client-errors", "/api-tokens", "/unused-api-tokens", "/sessions", "/invitations", "/scopes", "/dashboard",
	"/nav", "/health", "/system", "/api", "/files", "/datasets"}

// reservedPluginNames are the core's permission/audit/event/job prefixes and names: no plugin id or
// capabilities.resources entry may use one, or its actions would pass for core ones ("user.updated", "scope.deleted"). Shared with
// go/internal/platform/pluginiso (provisioning) through IsReservedPluginName.
var reservedPluginNames = []string{
	"api_token", "audit", "auth", "authz", "core", "core_api", "dataio", "email_template", "export", "group", "iam",
	"import", "invitation", "job", "jobs", "me", "meta", "notification", "notify", "plugin", "plugins", "privacy",
	"public", "rbac", "role", "role_binding", "saved_filter", "scim", "scope", "search", "security",
	"service_account", "session", "settings", "sso", "storage", "system", "user", "webkit",
}

// IsReservedPluginName reports whether name is reserved by the core and cannot be a plugin id or resource.
func IsReservedPluginName(name string) bool { return slices.Contains(reservedPluginNames, name) }

// ParseManifest decodes plugin.yaml strictly (unknown keys are an error), applies the defaults (routes ["/<id>"],
// backend.constructor "New", frontend.entry "frontend/index.ts") and validates it.
func ParseManifest(raw []byte) (*PluginManifest, error) {
	var m PluginManifest
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("plugin.yaml: %w", err)
	}
	expandErr := m.ExpandProfile() // before anything reads the capabilities
	if len(m.Capabilities.Routes) == 0 && m.ID != "" {
		m.Capabilities.Routes = []string{"/" + m.ID}
	}
	if m.Backend.Constructor == "" {
		m.Backend.Constructor = "New"
	}
	if m.Frontend.Entry == "" {
		m.Frontend.Entry = "frontend/index.ts"
	}
	if err := errors.Join(expandErr, m.Validate()); err != nil {
		return nil, err
	}
	return &m, nil
}

// ExpandProfile adds what the bundles of capabilities.use stand for in profile m.Profile to the explicit capabilities
// (PR-06, contracts/core-api/profiles.yaml; tools/webkit-plugin/lib/profiles.mjs does the same for the CLI). The
// result is the effective set: everything downstream (database grants, plugins.capabilities.json, the approval hash)
// reads the explicit fields only. An unknown, unsupported or other-profile bundle is an error, never ignored. It is
// idempotent; ParseManifest calls it.
func (m *PluginManifest) ExpandProfile() error {
	c := &m.Capabilities
	set := corecatalog.Profiles()
	if m.Profile == "" {
		if len(c.Use) > 0 {
			return fmt.Errorf("capabilities.use needs profile: <profile>@<version> (known: %s)", strings.Join(set.Refs(), ", "))
		}
		return nil
	}
	p, err := set.Lookup(m.Profile)
	if err != nil {
		return fmt.Errorf("profile: %w", err)
	}
	var errs []error
	for _, id := range c.Use {
		if e := set.UseError(p, id); e != "" {
			errs = append(errs, fmt.Errorf("capabilities.use: %s", e))
			continue
		}
		b, _ := p.Bundle(id)
		for _, v := range b.CoreRead {
			if !slices.Contains(c.CoreRead, v) {
				c.CoreRead = append(c.CoreRead, v)
			}
		}
		for _, d := range b.DatasetsRead {
			if !slices.Contains(c.DatasetsRead, d) {
				c.DatasetsRead = append(c.DatasetsRead, d)
			}
		}
		if b.Notify {
			c.Notify = true
		}
	}
	return errors.Join(errs...)
}

// Validate checks the static rules of plugin.yaml (contract §2). It does not compare against the plugin's actual
// registrations; the core does that at startup.
func (m *PluginManifest) Validate() error {
	var errs []error
	bad := func(f string, a ...any) { errs = append(errs, fmt.Errorf(f, a...)) }
	if !pluginIDRe.MatchString(m.ID) {
		bad("id %q must match %s", m.ID, pluginIDRe)
	} else if IsReservedPluginName(m.ID) {
		bad("id %q is reserved by the core", m.ID)
	} else if strings.HasSuffix(m.ID, "_api") {
		bad("id %q must not end in _api (schema <id>_api holds a plugin's exports, R1)", m.ID)
	}
	if m.Name["en"] == "" || m.Name["vi"] == "" {
		bad("name needs vi and en")
	}
	if !semverRe.MatchString(m.Version) {
		bad("version %q is not semver", m.Version)
	}
	if m.WebkitCompat != "" {
		if _, err := ParseSemverRange(m.WebkitCompat); err != nil {
			bad("webkit_compat: %v", err)
		}
	}
	for _, r := range m.Requires {
		if !pluginIDRe.MatchString(r) || r == m.ID {
			bad("requires: invalid plugin id %q", r)
		}
	}
	l := m.Limits
	if l.Concurrency < 0 || l.Timeout < 0 || l.DBPool < 0 || l.JobWorkers < 0 || l.RateLimit < 0 || l.Burst < 0 {
		bad("limits must not be negative")
	}
	c := m.Capabilities
	for _, p := range c.Routes {
		if !routePathRe.MatchString(p) || strings.ContainsAny(p, "{}") {
			bad("capabilities.routes: %q must be a static path prefix", p)
			continue
		}
		for _, cp := range corePrefixes {
			if pathUnder(p, cp) || pathUnder(cp, p) {
				bad("capabilities.routes: %q overlaps the core prefix %q", p, cp)
			}
		}
	}
	for _, pr := range c.PublicRoutes {
		if strings.TrimSpace(pr.Reason) == "" {
			bad("capabilities.public_routes %s %s: reason is required", pr.Method, pr.Path)
		}
		if !slices.Contains([]string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"}, pr.Method) || !strings.HasPrefix(pr.Path, "/") {
			bad("capabilities.public_routes: invalid method/path %q %q", pr.Method, pr.Path)
		}
	}
	owned := func(field, sep string, vals []string) {
		for _, v := range vals {
			if !capNameRe.MatchString(v) {
				bad("capabilities.%s: invalid entry %q", field, v)
				continue
			}
			if !m.ownsName(v, sep) {
				bad("capabilities.%s: %q must start with %q or a declared resource", field, v, m.ID+sep)
			}
		}
	}
	owned("permissions", ":", c.Permissions)
	owned("audit_actions", ".", c.AuditActions)
	owned("events_publish", ".", c.EventsPublish)
	owned("jobs", ".", c.Jobs)
	owned("settings", ".", c.Settings)
	for _, r := range c.Resources {
		if !pluginIDRe.MatchString(r) {
			bad("capabilities.resources: invalid resource %q", r)
		} else if IsReservedPluginName(r) {
			bad("capabilities.resources: %q is reserved by the core", r)
		}
	}
	for _, v := range c.CoreRead { // G11: a typo used to pass every check until the migrate job
		if !corecatalog.IsView(v) {
			bad("capabilities.core_read: %q is not a core_api view (known: %s; see contracts/core-api/catalog.yaml)",
				v, strings.Join(corecatalog.ViewNames(), ", "))
		}
	}
	for _, e := range c.EventsSubscribe {
		if !capNameRe.MatchString(e) {
			bad("capabilities.events_subscribe: invalid event %q", e)
		}
	}
	for _, e := range c.Egress {
		if e.Host == "" || net.ParseIP(strings.Trim(e.Host, "[]")) != nil || strings.ContainsAny(e.Host, "/:@") {
			bad("capabilities.egress: host %q must be a DNS name (no IP literal, port or path)", e.Host)
		}
		for _, p := range e.Ports {
			if p < 1 || p > 65535 {
				bad("capabilities.egress %s: invalid port %d", e.Host, p)
			}
		}
	}
	for _, id := range c.Integrations {
		if !IntegrationIDRe.MatchString(id) {
			bad("capabilities.integrations: %q must match %s", id, IntegrationIDRe)
		}
	}
	prefix := "WEBKIT_PLUGIN_" + strings.ToUpper(m.ID) + "_"
	for _, s := range c.Secrets {
		if !strings.HasPrefix(s, prefix) || len(s) == len(prefix) {
			bad("capabilities.secrets: %q must start with %s", s, prefix)
		} else if !secretNameRe.MatchString(s) {
			// COR-06: os.Getenv is case-insensitive on Windows, so WEBKIT_PLUGIN_INV_x_db_password would read the
			// WEBKIT_PLUGIN_INV_X_DB_PASSWORD of plugin inv_x past every upper-case check below.
			bad("capabilities.secrets: %q must match %s", s, secretNameRe)
		} else if IsPluginDBCredentialEnv(s) {
			// COR-06 (N-11): WEBKIT_PLUGIN_INV_X_DB_PASSWORD of plugin inv is the database password of plugin inv_x.
			bad("capabilities.secrets: %q names a plugin database credential (*_DB_PASSWORD, *_DB_URL), which only the core reads", s)
		}
	}
	for _, p := range m.Backend.CSVLists {
		if !slices.Contains(c.CSVExports, p) {
			bad("backend.csv_lists: %q is not declared in capabilities.csv_exports", p)
		}
	}
	if st := c.Storage; st != nil { // R3
		if st.QuotaMB <= 0 || st.MaxObjectMB <= 0 || st.MaxObjects < 0 {
			bad("capabilities.storage: quota_mb and max_object_mb must be positive, max_objects >= 0")
		} else if st.MaxObjectMB > st.QuotaMB {
			bad("capabilities.storage: max_object_mb %d is larger than quota_mb %d", st.MaxObjectMB, st.QuotaMB)
		}
	}
	m.validateIsolation(bad)
	return errors.Join(errs...)
}

// validateIsolation checks isolation, approval_mode, tier, plugin_read, exports and core_references (§R.1).
func (m *PluginManifest) validateIsolation(bad func(string, ...any)) {
	iso := m.EffectiveIsolation()
	if !slices.Contains([]string{IsolationTrusted, IsolationIsolated, IsolationRemote}, iso) {
		bad("isolation %q must be trusted, isolated or remote", m.Isolation)
	}
	if m.Profile != "" && iso != IsolationIsolated { // PR-06: a profile never changes the trust level
		bad("profile %s is for isolation: isolated plugins (isolation is %s)", m.Profile, iso)
	}
	if mode := m.EffectiveApprovalMode(); mode != ApprovalGit && mode != ApprovalUI {
		bad("approval_mode %q must be git or ui", m.ApprovalMode)
	} else if iso == IsolationTrusted && mode != ApprovalGit {
		bad("isolation: trusted requires approval_mode: git (a trusted plugin is approved by the CODEOWNERS review)")
	} else if iso == IsolationRemote && mode != ApprovalUI {
		bad("isolation: remote requires approval_mode: ui")
	}
	if t := m.EffectiveTier(); !slices.Contains([]string{TierLight, TierStandard, TierHeavy}, t) {
		bad("tier %q must be light, standard or heavy", m.Tier)
	}
	c := m.Capabilities
	if iso != IsolationIsolated {
		if c.MachineTx {
			bad("capabilities.machine_tx is for isolation: isolated only")
		}
		if c.HumanTx {
			bad("capabilities.human_tx is for isolation: isolated only (the transaction check requires a plugin database role)")
		}
		if len(c.PluginRead) > 0 || len(c.Exports) > 0 || len(c.CoreReferences) > 0 {
			bad("capabilities.plugin_read, exports and core_references are for isolation: isolated only (trusted uses the core role)")
		}
	}
	for _, e := range c.PluginRead {
		pid, _, ok := PluginReadTarget(e)
		switch {
		case !ok:
			bad("capabilities.plugin_read: %q must be <plugin>.<table_or_view>", e)
		case pid == m.ID:
			bad("capabilities.plugin_read: %q names the plugin itself", e)
		case !slices.Contains(m.Requires, pid):
			bad("capabilities.plugin_read: %q needs %q in requires", e, pid)
		}
	}
	for _, e := range c.Exports {
		if !objectNameRe.MatchString(e) {
			bad("capabilities.exports: %q must be a table or view name of schema %s_api", e, m.ID)
		}
	}
	for _, r := range c.CoreReferences {
		if r != "users" && r != "groups" {
			bad("capabilities.core_references: %q must be users or groups", r)
		}
	}
	for _, d := range c.Datasets { // R2: datasets served, "<id>.<name>"
		if !datasetIDRe.MatchString(d) || !strings.HasPrefix(d, m.ID+".") {
			bad("capabilities.datasets: %q must be %s.<name>", d, m.ID)
		}
	}
	for _, d := range c.DatasetsRead { // R2: datasets queried through Deps.Datasets
		prefix, isPrefix := strings.CutSuffix(d, ".*")
		if d != "*" && !datasetIDRe.MatchString(d) && (!isPrefix || !pluginIDRe.MatchString(prefix)) {
			bad("capabilities.datasets_read: %q must be a dataset id, <module>.* or *", d)
		}
	}
}

// ownsName: v starts with "<id><sep>" or "<resource><sep>" for a declared resource.
func (m *PluginManifest) ownsName(v, sep string) bool {
	if strings.HasPrefix(v, m.ID+sep) {
		return true
	}
	for _, r := range m.Capabilities.Resources {
		if strings.HasPrefix(v, r+sep) {
			return true
		}
	}
	return false
}

func pathUnder(p, prefix string) bool {
	return p == prefix || strings.HasPrefix(p, strings.TrimSuffix(prefix, "/")+"/")
}

// Canonical returns a copy with every list sorted and deduplicated (the form hashed and stored as approved). Use is
// dropped (its expansion is already in the explicit fields). tools/webkit-plugin/lib/capabilities.mjs builds the same
// JSON (canonicalCapabilities); the fixtures of tools/webkit-plugin/test/fixtures/profiles pin both.
func (c Capabilities) Canonical() Capabilities {
	s := func(v []string) []string {
		out := slices.Clone(v)
		slices.Sort(out)
		out = slices.Compact(out)
		if out == nil {
			out = []string{}
		}
		return out
	}
	o := c
	o.Use = nil
	o.Routes, o.Permissions, o.Resources, o.AuditActions = s(c.Routes), s(c.Permissions), s(c.Resources), s(c.AuditActions)
	o.EventsPublish, o.EventsSubscribe, o.Jobs, o.CoreRead = s(c.EventsPublish), s(c.EventsSubscribe), s(c.Jobs), s(c.CoreRead)
	o.Secrets, o.CSVExports, o.SavedFilters, o.Slots, o.Settings = s(c.Secrets), s(c.CSVExports), s(c.SavedFilters), s(c.Slots), s(c.Settings)
	// R1: omitted when empty, so the hash of a set without them is unchanged (no re-approval on upgrade).
	opt := func(v []string) []string {
		if len(v) == 0 {
			return nil
		}
		return s(v)
	}
	o.PluginRead, o.Exports, o.CoreReferences = opt(c.PluginRead), opt(c.Exports), opt(c.CoreReferences)
	o.Datasets, o.DatasetsRead = opt(c.Datasets), opt(c.DatasetsRead)
	// PR-06 (gap G8): sorted like every other list. Omitted when empty as before, so only a set with mcp_tools
	// declared out of order hashes differently, and that set could never match the sorted git snapshot anyway.
	o.MCPTools = opt(c.MCPTools)
	// A4: omitted when empty, like the R1 lists.
	o.Integrations = opt(c.Integrations)
	if c.Storage != nil { // R3: a copy, so the canonical form never aliases the manifest
		st := *c.Storage
		o.Storage = &st
	}
	o.PublicRoutes = slices.Clone(c.PublicRoutes)
	slices.SortFunc(o.PublicRoutes, func(a, b PublicRoute) int {
		if c := strings.Compare(a.Method+" "+a.Path, b.Method+" "+b.Path); c != 0 {
			return c
		}
		return strings.Compare(a.Reason, b.Reason) // PR-06: declaration order never matters
	})
	if o.PublicRoutes == nil {
		o.PublicRoutes = []PublicRoute{}
	}
	o.Egress = make([]EgressRule, 0, len(c.Egress))
	for _, e := range c.Egress {
		ports := slices.Clone(e.Ports)
		if len(ports) == 0 {
			ports = []int{443}
		}
		slices.Sort(ports)
		o.Egress = append(o.Egress, EgressRule{Host: strings.ToLower(e.Host), Ports: slices.Compact(ports)})
	}
	// Host, then ports: two rules for one host hash the same whatever their declaration order (PR-06).
	slices.SortFunc(o.Egress, func(a, b EgressRule) int {
		if c := strings.Compare(a.Host, b.Host); c != 0 {
			return c
		}
		return slices.Compare(a.Ports, b.Ports)
	})
	return o
}

// Hash is "sha256:<hex>" of the canonical JSON of the capabilities; it changes whenever the declared set changes.
func (c Capabilities) Hash() string {
	b, _ := json.Marshal(c.Canonical())
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ApprovalHashPrefix marks the approval hash of ApprovalHash (P7); a stored hash with the legacy "sha256:" prefix is
// Capabilities.Hash of the same set (approved before P7).
const ApprovalHashPrefix = "sha256v2:"

// approvalDoc is everything security-relevant in a manifest besides the capabilities (P7, review M1): a change of any
// of these fields needs a new approval, like a capability change.
type approvalDoc struct {
	Capabilities     Capabilities `json:"capabilities"`
	CanDisable       bool         `json:"can_disable"`
	Critical         bool         `json:"critical"`
	SecurityRelevant bool         `json:"security_relevant"`
	DefaultEnabled   bool         `json:"default_enabled"`
	Requires         []string     `json:"requires"`
	ProvidesServices []string     `json:"provides_services"`
	RequiresServices []string     `json:"requires_services"`
	Dependencies     []string     `json:"dependencies"`
	// R1: as written (omitted when unset), so a manifest without them keeps its approved hash.
	Isolation    string       `json:"isolation,omitempty"`
	ApprovalMode string       `json:"approval_mode,omitempty"`
	Tier         string       `json:"tier,omitempty"`
	Limits       PluginLimits `json:"limits"`
	CSVLists     []string     `json:"csv_lists"`
	WebkitCompat string       `json:"webkit_compat"`
}

// ApprovalHash is "sha256v2:<hex>" of the canonical JSON of the capabilities plus every other security-relevant
// manifest field (can_disable, critical, security_relevant, default_enabled, requires, provides/requires_services,
// limits, backend.csv_lists, webkit_compat). core.plugins.approved_capabilities_hash stores it: a change of any of
// these fields puts the plugin in pending_approval (P7, review M1).
func (m *PluginManifest) ApprovalHash() string {
	sorted := func(v []string) []string {
		out := slices.Clone(v)
		slices.Sort(out)
		out = slices.Compact(out)
		if out == nil {
			out = []string{}
		}
		return out
	}
	b, _ := json.Marshal(approvalDoc{
		Capabilities: m.Capabilities.Canonical(), CanDisable: m.Disablable(), Critical: m.Critical,
		SecurityRelevant: m.SecurityRelevant, DefaultEnabled: m.DefaultEnabled, Requires: sorted(m.Requires),
		ProvidesServices: sorted(m.ProvidesServices), RequiresServices: sorted(m.RequiresServices), Dependencies: sorted(m.Dependencies),
		Isolation: m.Isolation, ApprovalMode: m.ApprovalMode, Tier: m.Tier, Limits: m.Limits,
		CSVLists: sorted(m.Backend.CSVLists), WebkitCompat: m.WebkitCompat,
	})
	sum := sha256.Sum256(b)
	return ApprovalHashPrefix + hex.EncodeToString(sum[:])
}

// MatchCapability reports whether value is covered by one of the patterns: exact, or a prefix pattern ending in
// ".*" / ":*".
func MatchCapability(patterns []string, value string) bool {
	for _, p := range patterns {
		if p == value || p == "*" {
			return true
		}
		if strings.HasSuffix(p, ".*") || strings.HasSuffix(p, ":*") {
			if strings.HasPrefix(value, p[:len(p)-1]) {
				return true
			}
		}
	}
	return false
}

// AllowsRoute reports whether path (relative to /api/v1) lies under one of the declared route prefixes.
func (c Capabilities) AllowsRoute(path string) bool {
	for _, p := range c.Routes {
		if pathUnder(path, p) || strings.HasPrefix(path, p+":") {
			return true
		}
	}
	return false
}

// AllowsPublicRoute reports whether method+path is a declared public route ({param} names are ignored).
func (c Capabilities) AllowsPublicRoute(method, path string) bool {
	norm := func(p string) string { return paramPattern.ReplaceAllString(p, "{}") }
	for _, pr := range c.PublicRoutes {
		if strings.EqualFold(pr.Method, method) && norm(pr.Path) == norm(path) {
			return true
		}
	}
	return false
}

var paramPattern = regexp.MustCompile(`\{[^}/]*\}`)

// SemverRange is a conjunction of comparisons (">=1.0.0 <2.0.0", "^1.2.0", "~1.2.0", "1.2.3", "*").
type SemverRange []semverCmp

type semverCmp struct {
	op string
	v  [3]int
}

// ParseSemverRange parses a webkit_compat range.
func ParseSemverRange(s string) (SemverRange, error) {
	var out SemverRange
	for _, f := range strings.Fields(strings.ReplaceAll(s, ",", " ")) {
		if f == "*" || f == "x" {
			continue
		}
		op := ""
		for _, o := range []string{">=", "<=", ">", "<", "=", "^", "~"} {
			if strings.HasPrefix(f, o) {
				op, f = o, f[len(o):]
				break
			}
		}
		v, ok := parseSemver(f)
		if !ok {
			return nil, fmt.Errorf("invalid version %q in range %q", f, s)
		}
		switch op {
		case "^":
			hi := [3]int{v[0] + 1, 0, 0}
			if v[0] == 0 {
				hi = [3]int{0, v[1] + 1, 0}
			}
			out = append(out, semverCmp{">=", v}, semverCmp{"<", hi})
		case "~":
			out = append(out, semverCmp{">=", v}, semverCmp{"<", [3]int{v[0], v[1] + 1, 0}})
		case "":
			out = append(out, semverCmp{"=", v})
		default:
			out = append(out, semverCmp{op, v})
		}
	}
	return out, nil
}

// Contains reports whether version satisfies the range; an unparsable version (e.g. "dev") always matches.
func (r SemverRange) Contains(version string) bool {
	v, ok := parseSemver(version)
	if !ok {
		return true
	}
	for _, c := range r {
		d := cmpSemver(v, c.v)
		ok := map[string]bool{">=": d >= 0, "<=": d <= 0, ">": d > 0, "<": d < 0, "=": d == 0}[c.op]
		if !ok {
			return false
		}
	}
	return true
}

func parseSemver(s string) ([3]int, bool) {
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	var v [3]int
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n := 0
		if p == "" {
			return v, false
		}
		for _, ch := range p {
			if ch < '0' || ch > '9' {
				return v, false
			}
			n = n*10 + int(ch-'0')
		}
		v[i] = n
	}
	return v, true
}

func cmpSemver(a, b [3]int) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if x, y := a[i], b[i]; x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// PluginGoFunc is the type of Deps.Go: run fn in a goroutine tied to the app lifetime, with panic recovery and the
// plugin label (plugins must not start bare goroutines, PLATFORM-EXT-PLAN §1.9.4).
type PluginGoFunc func(name string, fn func(ctx context.Context))
