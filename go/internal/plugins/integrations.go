package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Integration policy (A4, docs/en/guides/plugin-security-rules.md "Integration profiles"): an operator-owned profile of
// webkit.yaml plugins.integrations.<id> that plugins declaring the id in capabilities.integrations may call through
// Deps.Integrations. The policy is approved on its own (core.plugin_integrations, audit
// plugin.integration_policy_approved): a plugin uses only the intersection of the approved policy and the current
// configuration, so a change that widens it is pending until approved and a narrowing applies at once.

// Integration policy bounds.
const (
	DefaultIntegrationTimeout = 30 * time.Second
	MaxIntegrationTimeout     = 10 * time.Minute
	DefaultIntegrationMaxMB   = 10
	MaxIntegrationMaxMB       = 1024
)

// Auth types of an integration.
const (
	AuthBearer = "bearer"
	AuthBasic  = "basic"
	AuthHeader = "header"
)

// IntegrationHost is one exact DNS name and its ports (sorted).
type IntegrationHost struct {
	Host  string `json:"host"`
	Ports []int  `json:"ports"`
}

// IntegrationAuth identifies the credential the transport injects. The secret itself is never part of the policy:
// rotating the value behind SecretRef keeps the policy (and its approval).
type IntegrationAuth struct {
	Type      string `json:"type"`
	SecretRef string `json:"secret_ref"`
	Header    string `json:"header,omitempty"`
	Username  string `json:"username,omitempty"`
}

// IntegrationPolicy is the canonical, approvable form of one integration profile.
type IntegrationPolicy struct {
	Hosts         []IntegrationHost `json:"hosts"`
	AllowPrivate  bool              `json:"allow_private"`
	AllowedCIDRs  []string          `json:"allowed_cidrs"`
	AllowHTTP     bool              `json:"allow_http"`
	Auth          *IntegrationAuth  `json:"auth"`
	TimeoutMS     int64             `json:"timeout_ms"`
	MaxResponseMB int               `json:"max_response_mb"`
}

var (
	secretRefRe  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,127}$`)
	headerNameRe = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,64}$")
	// forbiddenAuthHeaders are hop-by-hop or routing headers an integration credential must not set.
	forbiddenAuthHeaders = []string{"host", "connection", "content-length", "transfer-encoding", "te", "upgrade",
		"proxy-authorization", "proxy-connection", "keep-alive", "trailer", "cookie"}
)

// SecretRefAllowed reports whether env variable name may hold an integration credential: an upper-case name that is
// not a core or plugin secret (WEBKIT_* except WEBKIT_INTEGRATION_*), so a profile cannot send WEBKIT_DB_URL or
// another plugin's WEBKIT_PLUGIN_* secret to an external host.
func SecretRefAllowed(name string) bool {
	if !secretRefRe.MatchString(name) {
		return false
	}
	return !strings.HasPrefix(name, "WEBKIT_") || (strings.HasPrefix(name, "WEBKIT_INTEGRATION_") && len(name) > len("WEBKIT_INTEGRATION_"))
}

// PolicyFromConfig validates and normalizes one plugins.integrations.<id> profile.
func PolicyFromConfig(id string, c config.IntegrationConfig) (IntegrationPolicy, error) {
	bad := func(format string, args ...any) (IntegrationPolicy, error) {
		return IntegrationPolicy{}, fmt.Errorf("plugins.integrations.%s: "+format, append([]any{id}, args...)...)
	}
	if !module.IntegrationIDRe.MatchString(id) {
		return bad("id must match %s", module.IntegrationIDRe)
	}
	p := IntegrationPolicy{AllowPrivate: c.AllowPrivate, AllowHTTP: c.AllowHTTP}
	if len(c.Hosts) == 0 {
		return bad("hosts must list at least one host")
	}
	for _, h := range c.Hosts {
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(h.Host), "."))
		if host == "" || strings.HasPrefix(host, "*") || net.ParseIP(strings.Trim(host, "[]")) != nil ||
			strings.ContainsAny(host, "/:@ ") {
			return bad("host %q must be an exact DNS name (no wildcard, IP literal, port or path)", h.Host)
		}
		ports := slices.Clone(h.Ports)
		if len(ports) == 0 {
			ports = []int{443}
		}
		for _, pt := range ports {
			if pt < 1 || pt > 65535 {
				return bad("host %s: invalid port %d", host, pt)
			}
		}
		p.Hosts = append(p.Hosts, IntegrationHost{Host: host, Ports: ports})
	}
	for _, raw := range c.AllowedCIDRs {
		pfx, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			return bad("allowed_cidrs: %q is not a CIDR", raw)
		}
		pfx = pfx.Masked()
		if (pfx.Addr().Is4() && pfx.Bits() < 8) || (pfx.Addr().Is6() && pfx.Bits() < 32) {
			return bad("allowed_cidrs: %s is too broad (IPv4 /8 or IPv6 /32 at most)", pfx)
		}
		p.AllowedCIDRs = append(p.AllowedCIDRs, pfx.String())
	}
	if p.AllowPrivate && len(p.AllowedCIDRs) == 0 {
		return bad("allow_private needs allowed_cidrs (the private ranges the integration may reach)")
	}
	if !p.AllowPrivate && len(p.AllowedCIDRs) > 0 {
		return bad("allowed_cidrs needs allow_private: true")
	}
	if a := c.Auth; a != nil && a.Type != "" {
		au := IntegrationAuth{Type: a.Type, SecretRef: a.SecretRef, Header: a.Header, Username: a.Username}
		switch a.Type {
		case AuthBearer:
			if a.Header != "" || a.Username != "" {
				return bad("auth: type bearer takes only secret_ref")
			}
		case AuthBasic:
			if a.Username == "" || a.Header != "" || strings.Contains(a.Username, ":") {
				return bad("auth: type basic needs username (without ':') and secret_ref")
			}
		case AuthHeader:
			if !headerNameRe.MatchString(a.Header) || slices.Contains(forbiddenAuthHeaders, strings.ToLower(a.Header)) ||
				a.Username != "" {
				return bad("auth: type header needs a valid header name (not %s)", strings.Join(forbiddenAuthHeaders, ", "))
			}
			au.Header = canonicalHeader(a.Header)
		default:
			return bad("auth.type %q must be bearer, basic or header", a.Type)
		}
		if !SecretRefAllowed(a.SecretRef) {
			return bad("auth.secret_ref %q must be an upper-case environment variable name outside WEBKIT_* "+
				"(WEBKIT_INTEGRATION_* is allowed)", a.SecretRef)
		}
		p.Auth = &au
	} else if a != nil && (a.SecretRef != "" || a.Header != "" || a.Username != "") {
		return bad("auth.type is required")
	}
	switch {
	case c.Timeout == 0:
		p.TimeoutMS = DefaultIntegrationTimeout.Milliseconds()
	case c.Timeout < 0 || c.Timeout > MaxIntegrationTimeout:
		return bad("timeout %s must be positive and at most %s", c.Timeout, MaxIntegrationTimeout)
	default:
		p.TimeoutMS = max(c.Timeout.Milliseconds(), 1)
	}
	switch {
	case c.MaxResponseMB == 0:
		p.MaxResponseMB = DefaultIntegrationMaxMB
	case c.MaxResponseMB < 0 || c.MaxResponseMB > MaxIntegrationMaxMB:
		return bad("max_response_mb %d must be between 1 and %d", c.MaxResponseMB, MaxIntegrationMaxMB)
	default:
		p.MaxResponseMB = c.MaxResponseMB
	}
	return p.Canonical(), nil
}

// PoliciesFromConfig validates every profile of plugins.integrations.
func PoliciesFromConfig(in map[string]config.IntegrationConfig) (map[string]IntegrationPolicy, error) {
	out := map[string]IntegrationPolicy{}
	ids := make([]string, 0, len(in))
	for id := range in {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p, err := PolicyFromConfig(id, in[id])
		if err != nil {
			return nil, err
		}
		out[id] = p
	}
	return out, nil
}

func canonicalHeader(h string) string { return strings.ToLower(h) }

// Canonical returns a copy with hosts merged and sorted, ports and CIDRs sorted and deduplicated.
func (p IntegrationPolicy) Canonical() IntegrationPolicy {
	o := p
	merged := map[string][]int{}
	for _, h := range p.Hosts {
		host := strings.ToLower(h.Host)
		ports := h.Ports
		if len(ports) == 0 {
			ports = []int{443}
		}
		merged[host] = append(merged[host], ports...)
	}
	o.Hosts = make([]IntegrationHost, 0, len(merged))
	for host, ports := range merged {
		ports = slices.Clone(ports)
		slices.Sort(ports)
		o.Hosts = append(o.Hosts, IntegrationHost{Host: host, Ports: slices.Compact(ports)})
	}
	slices.SortFunc(o.Hosts, func(a, b IntegrationHost) int { return strings.Compare(a.Host, b.Host) })
	cidrs := make([]netip.Prefix, 0, len(p.AllowedCIDRs))
	for _, c := range p.AllowedCIDRs {
		if pfx, err := netip.ParsePrefix(c); err == nil {
			cidrs = append(cidrs, pfx.Masked())
		}
	}
	slices.SortFunc(cidrs, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	cidrs = slices.Compact(cidrs)
	o.AllowedCIDRs = make([]string, 0, len(cidrs))
	for _, c := range cidrs {
		o.AllowedCIDRs = append(o.AllowedCIDRs, c.String())
	}
	if p.Auth != nil {
		a := *p.Auth
		o.Auth = &a
	}
	return o
}

// Hash is "sha256:<hex>" of the canonical JSON of the policy (what an approval pins).
func (p IntegrationPolicy) Hash() string {
	b, _ := json.Marshal(p.Canonical())
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Prefixes returns the parsed allowed_cidrs.
func (p IntegrationPolicy) Prefixes() []netip.Prefix {
	out := make([]netip.Prefix, 0, len(p.AllowedCIDRs))
	for _, c := range p.AllowedCIDRs {
		if pfx, err := netip.ParsePrefix(c); err == nil {
			out = append(out, pfx)
		}
	}
	return out
}

// EffectivePolicy is the intersection of the approved policy and the current one (A4.1): hosts and ports both
// list, allow_private and allow_http only when both allow them, the overlap of the CIDR ranges, the smaller timeout
// and response cap, and the current credential only when it is the approved one (type, secret_ref, header, username);
// a credential removed from the configuration is not sent. A secret rotated behind the same secret_ref is the same
// credential. The result never allows more than either input.
func EffectivePolicy(approved, current IntegrationPolicy) IntegrationPolicy {
	a, c := approved.Canonical(), current.Canonical()
	o := IntegrationPolicy{AllowPrivate: a.AllowPrivate && c.AllowPrivate, AllowHTTP: a.AllowHTTP && c.AllowHTTP,
		TimeoutMS: min(a.TimeoutMS, c.TimeoutMS), MaxResponseMB: min(a.MaxResponseMB, c.MaxResponseMB),
		Hosts: []IntegrationHost{}, AllowedCIDRs: []string{}}
	for _, ch := range c.Hosts {
		for _, ah := range a.Hosts {
			if ah.Host != ch.Host {
				continue
			}
			var ports []int
			for _, pt := range ch.Ports {
				if slices.Contains(ah.Ports, pt) {
					ports = append(ports, pt)
				}
			}
			if len(ports) > 0 {
				o.Hosts = append(o.Hosts, IntegrationHost{Host: ch.Host, Ports: ports})
			}
		}
	}
	if o.AllowPrivate {
		for _, cp := range c.Prefixes() {
			for _, ap := range a.Prefixes() {
				switch {
				case ap.Bits() <= cp.Bits() && ap.Contains(cp.Addr()):
					o.AllowedCIDRs = append(o.AllowedCIDRs, cp.String())
				case cp.Bits() < ap.Bits() && cp.Contains(ap.Addr()):
					o.AllowedCIDRs = append(o.AllowedCIDRs, ap.String())
				}
			}
		}
		if len(o.AllowedCIDRs) == 0 {
			o.AllowPrivate = false
		}
	}
	if c.Auth != nil && a.Auth != nil && *c.Auth == *a.Auth {
		au := *c.Auth
		o.Auth = &au
	}
	return o.Canonical()
}

// PolicyChange is one difference between the approved and the current policy (admin UI).
type PolicyChange struct {
	Field string `json:"field"` // hosts | ports | allow_private | allowed_cidrs | allow_http | auth | timeout_ms | max_response_mb
	Value string `json:"value"` // the host, port, range or new value concerned
	// Kind is "widen" (pending until approved) or "narrow" (applied at once).
	Kind string `json:"kind"`
}

// PolicyChanges lists the differences of current against approved, each marked widen (needs approval) or narrow.
func PolicyChanges(approved, current IntegrationPolicy) []PolicyChange {
	a, c := approved.Canonical(), current.Canonical()
	out := []PolicyChange{}
	add := func(field, value string, widen bool) {
		k := "narrow"
		if widen {
			k = "widen"
		}
		out = append(out, PolicyChange{Field: field, Value: value, Kind: k})
	}
	hostPorts := func(p IntegrationPolicy) map[string][]int {
		m := map[string][]int{}
		for _, h := range p.Hosts {
			m[h.Host] = h.Ports
		}
		return m
	}
	ah, chs := hostPorts(a), hostPorts(c)
	for _, h := range c.Hosts {
		ap, ok := ah[h.Host]
		if !ok {
			add("hosts", h.Host, true)
			continue
		}
		for _, pt := range h.Ports {
			if !slices.Contains(ap, pt) {
				add("ports", fmt.Sprintf("%s:%d", h.Host, pt), true)
			}
		}
		for _, pt := range ap {
			if !slices.Contains(h.Ports, pt) {
				add("ports", fmt.Sprintf("%s:%d", h.Host, pt), false)
			}
		}
	}
	for _, h := range a.Hosts {
		if _, ok := chs[h.Host]; !ok {
			add("hosts", h.Host, false)
		}
	}
	if a.AllowPrivate != c.AllowPrivate {
		add("allow_private", fmt.Sprint(c.AllowPrivate), c.AllowPrivate)
	}
	for _, cidr := range c.AllowedCIDRs {
		if !slices.Contains(a.AllowedCIDRs, cidr) {
			add("allowed_cidrs", cidr, !cidrCovered(cidr, a.AllowedCIDRs))
		}
	}
	for _, cidr := range a.AllowedCIDRs {
		if !slices.Contains(c.AllowedCIDRs, cidr) && !cidrCovered(cidr, c.AllowedCIDRs) {
			add("allowed_cidrs", cidr, false)
		}
	}
	if a.AllowHTTP != c.AllowHTTP {
		add("allow_http", fmt.Sprint(c.AllowHTTP), c.AllowHTTP)
	}
	switch {
	case a.Auth == nil && c.Auth == nil:
	case c.Auth == nil:
		add("auth", "none", false)
	case a.Auth == nil || *a.Auth != *c.Auth:
		add("auth", authLabel(c.Auth), true)
	}
	if a.TimeoutMS != c.TimeoutMS {
		add("timeout_ms", fmt.Sprint(c.TimeoutMS), c.TimeoutMS > a.TimeoutMS)
	}
	if a.MaxResponseMB != c.MaxResponseMB {
		add("max_response_mb", fmt.Sprint(c.MaxResponseMB), c.MaxResponseMB > a.MaxResponseMB)
	}
	return out
}

func cidrCovered(cidr string, in []string) bool {
	p, err := netip.ParsePrefix(cidr)
	if err != nil {
		return false
	}
	for _, s := range in {
		if q, err := netip.ParsePrefix(s); err == nil && q.Bits() <= p.Bits() && q.Contains(p.Addr()) {
			return true
		}
	}
	return false
}

func authLabel(a *IntegrationAuth) string {
	s := a.Type + " " + a.SecretRef
	if a.Header != "" {
		s += " header " + a.Header
	}
	if a.Username != "" {
		s += " user " + a.Username
	}
	return s
}

// Integration approval states (API).
const (
	IntegrationApproved   = "approved"   // current configuration == effective policy
	IntegrationPending    = "pending"    // approved before, the configuration widens it
	IntegrationUnapproved = "unapproved" // never approved: unusable
)

// IntegrationRow is one core.plugin_integrations row.
type IntegrationRow struct {
	ID         string
	Hash       string
	Policy     json.RawMessage
	ApprovedBy *uuid.UUID
	ApprovedAt time.Time
	Version    int64
}

// SetIntegrations installs the validated profiles of webkit.yaml plugins.integrations.
func (m *Manager) SetIntegrations(p map[string]IntegrationPolicy) {
	m.mu.Lock()
	m.integrations = p
	m.mu.Unlock()
}

// IntegrationIDs returns the configured integration ids plus the approved ones no longer configured, sorted.
func (m *Manager) IntegrationIDs() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	set := map[string]bool{}
	for id := range m.integrations {
		set[id] = true
	}
	for id := range m.integrationRows {
		set[id] = true
	}
	out := make([]string, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// IntegrationState returns the current (configured) policy, the approved one (nil when never approved or unreadable)
// and the effective policy of integration id; ok is false when it is not configured (nothing usable).
func (m *Manager) IntegrationState(id string) (current IntegrationPolicy, approved *IntegrationPolicy, eff IntegrationPolicy, ok bool) {
	m.mu.RLock()
	current, ok = m.integrations[id]
	row, hasRow := m.integrationRows[id]
	m.mu.RUnlock()
	if hasRow {
		var ap IntegrationPolicy
		if json.Unmarshal(row.Policy, &ap) == nil && ap.Hash() == row.Hash {
			approved = &ap
		}
	}
	if !ok || approved == nil {
		return current, approved, IntegrationPolicy{}, false
	}
	return current, approved, EffectivePolicy(*approved, current), true
}

// IntegrationRow returns the cached approval row of integration id.
func (m *Manager) IntegrationRow(id string) (IntegrationRow, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.integrationRows[id]
	return r, ok
}

// Integration returns the effective policy plugin may use for integration id: the plugin's approved capabilities must
// list the id, and the integration must be configured with an approved policy whose intersection with the current
// configuration lists at least one host.
func (m *Manager) Integration(plugin, id string) (IntegrationPolicy, bool) {
	if !slices.Contains(m.Capabilities(plugin).Integrations, id) {
		return IntegrationPolicy{}, false
	}
	m.row("") // refresh the cache in the background when it is stale (approvals of other pods)
	_, _, eff, ok := m.IntegrationState(id)
	if !ok || len(eff.Hosts) == 0 {
		return IntegrationPolicy{}, false
	}
	return eff, true
}

// IntegrationUsers returns the compiled plugins whose manifest declares integration id, sorted.
func (m *Manager) IntegrationUsers(id string) []string {
	var out []string
	for _, pid := range m.order {
		if slices.Contains(m.plugins[pid].Manifest.Capabilities.Integrations, id) {
			out = append(out, pid)
		}
	}
	return out
}

func loadIntegrationRows(ctx context.Context, q querier) (map[string]IntegrationRow, error) {
	rs, err := q.Query(ctx, `SELECT `+integrationCols+` FROM core.plugin_integrations`)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	out := map[string]IntegrationRow{}
	for rs.Next() {
		var r IntegrationRow
		if err := rs.Scan(&r.ID, &r.Hash, &r.Policy, &r.ApprovedBy, &r.ApprovedAt, &r.Version); err != nil {
			return nil, err
		}
		out[r.ID] = r
	}
	return out, rs.Err()
}

const integrationCols = `id, approved_policy_hash, approved_policy, approved_by, approved_at, version`
