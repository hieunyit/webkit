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
	Dependencies []string     `yaml:"dependencies" json:"dependencies"`
	Limits       PluginLimits `yaml:"limits" json:"limits"`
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

var (
	pluginIDRe  = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}$`)
	semverRe    = regexp.MustCompile(`^v?\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
	capNameRe   = regexp.MustCompile(`^[a-z][a-z0-9_]*([.:][a-z0-9_*]+)*([.:]\*)?$`)
	routePathRe = regexp.MustCompile(`^(/[A-Za-z0-9_.{}:-]+)+$`)
)

// corePrefixes are the /api/v1 path prefixes owned by the core; plugin route prefixes must not overlap them.
var corePrefixes = []string{"/auth", "/me", "/users", "/groups", "/service-accounts", "/roles", "/role-bindings",
	"/permissions", "/audit-events", "/settings", "/jobs", "/imports", "/exports", "/search", "/saved-filters",
	"/notifications", "/meta", "/plugins", "/sso-providers", "/sso-group-mappings", "/scim", "/privacy-notice",
	"/client-errors", "/api-tokens", "/unused-api-tokens", "/sessions", "/invitations", "/scopes", "/dashboard",
	"/nav", "/health", "/system", "/api"}

// reservedPluginNames are the core's permission/audit/event/job prefixes and names: no plugin id or
// capabilities.resources entry may use one, or its actions would pass for core ones ("user.updated"). Shared with
// go/internal/platform/pluginiso (provisioning) through IsReservedPluginName.
var reservedPluginNames = []string{
	"api_token", "audit", "auth", "authz", "core", "core_api", "dataio", "email_template", "export", "group", "iam",
	"import", "invitation", "job", "jobs", "me", "meta", "notification", "notify", "plugin", "plugins", "privacy",
	"public", "rbac", "role", "role_binding", "saved_filter", "scim", "search", "security", "service_account",
	"session", "settings", "sso", "system", "user", "webkit",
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
	if len(m.Capabilities.Routes) == 0 && m.ID != "" {
		m.Capabilities.Routes = []string{"/" + m.ID}
	}
	if m.Backend.Constructor == "" {
		m.Backend.Constructor = "New"
	}
	if m.Frontend.Entry == "" {
		m.Frontend.Entry = "frontend/index.ts"
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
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
	prefix := "WEBKIT_PLUGIN_" + strings.ToUpper(m.ID) + "_"
	for _, s := range c.Secrets {
		if !strings.HasPrefix(s, prefix) || len(s) == len(prefix) {
			bad("capabilities.secrets: %q must start with %s", s, prefix)
		}
	}
	for _, p := range m.Backend.CSVLists {
		if !slices.Contains(c.CSVExports, p) {
			bad("backend.csv_lists: %q is not declared in capabilities.csv_exports", p)
		}
	}
	return errors.Join(errs...)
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

// Canonical returns a copy with every list sorted and deduplicated (the form hashed and stored as approved).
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
	o.Routes, o.Permissions, o.Resources, o.AuditActions = s(c.Routes), s(c.Permissions), s(c.Resources), s(c.AuditActions)
	o.EventsPublish, o.EventsSubscribe, o.Jobs, o.CoreRead = s(c.EventsPublish), s(c.EventsSubscribe), s(c.Jobs), s(c.CoreRead)
	o.Secrets, o.CSVExports, o.SavedFilters, o.Slots, o.Settings = s(c.Secrets), s(c.CSVExports), s(c.SavedFilters), s(c.Slots), s(c.Settings)
	o.PublicRoutes = slices.Clone(c.PublicRoutes)
	slices.SortFunc(o.PublicRoutes, func(a, b PublicRoute) int { return strings.Compare(a.Method+" "+a.Path, b.Method+" "+b.Path) })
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
	slices.SortFunc(o.Egress, func(a, b EgressRule) int { return strings.Compare(a.Host, b.Host) })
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
	Limits           PluginLimits `json:"limits"`
	CSVLists         []string     `json:"csv_lists"`
	WebkitCompat     string       `json:"webkit_compat"`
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
		ProvidesServices: sorted(m.ProvidesServices), RequiresServices: sorted(m.RequiresServices), Dependencies: sorted(m.Dependencies), Limits: m.Limits,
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
