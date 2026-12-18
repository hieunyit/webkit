package pluginiso

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
)

// EgressRule allows one host (exact, or "*.example.com" for any subdomain) on the listed ports (default 443).
type EgressRule struct {
	Host  string
	Ports []int
	// AllowPrivate lets this rule reach loopback/private/link-local addresses (an on-cluster service declared on
	// purpose). Cloud metadata addresses stay blocked whatever the rule says.
	AllowPrivate bool
	// CIDRs, when non-empty (integration profiles with allow_private, A4), restrict AllowPrivate: a non-public address
	// must lie in one of them. Public addresses are unaffected; nil keeps the plain AllowPrivate behaviour.
	CIDRs []netip.Prefix
}

// blocked reports why ip may not be dialled under rule r ("" = allowed).
func (r EgressRule) blocked(ip netip.Addr) string {
	why := blockedAddr(ip, r.AllowPrivate)
	if why != "" || !r.AllowPrivate || len(r.CIDRs) == 0 || blockedAddr(ip, false) == "" {
		return why
	}
	a := ip.Unmap().WithZone("")
	for _, p := range r.CIDRs {
		if p.Contains(a) {
			return ""
		}
	}
	return "cidr"
}

// EgressOptions configure Deps.HTTP of one plugin.
type EgressOptions struct {
	Rules           []EgressRule
	Timeout         time.Duration // whole request, default 30s
	DialTimeout     time.Duration // default 5s
	MaxResponseBody int64         // bytes read from a response body before ErrResponseTooLarge, default 10 MiB
	MaxRedirects    int           // default 5; every hop is re-checked against the allowlist
	// Resolver and Dial are test seams (default net.DefaultResolver / net.Dialer).
	Resolver interface {
		LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	}
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// TLSClientConfig is a test seam (root CAs of an httptest TLS server); nil = system roots.
	TLSClientConfig *tls.Config
	// RulesFn, when set, replaces Rules and is read on every request and dial (integration profiles, A4: the
	// effective policy follows an approval or a narrowing without a new client).
	RulesFn func() []EgressRule
	// Allow, when set, must also accept host:port: the effective (approved) egress capability, read on every request
	// and dial (P7, review H3). Rules still decide AllowPrivate.
	Allow func(host string, port int) bool
}

// ErrEgressDenied is returned (wrapped in *url.Error by http.Client) for a request outside the allowlist.
var ErrEgressDenied = errors.New("pluginiso: egress denied")

// ErrResponseTooLarge is returned by a response body read past EgressOptions.MaxResponseBody.
var ErrResponseTooLarge = errors.New("pluginiso: response body exceeds the plugin egress limit")

var (
	egressDenied   = metrics.PluginEgressDenied
	egressRequests = metrics.PluginEgressRequests
)

// metadataAddrs are cloud instance-metadata endpoints: never reachable, even by a rule with AllowPrivate.
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("169.254.169.254"), // AWS, GCP, Azure, OpenStack, DigitalOcean, Oracle (v2)
	netip.MustParseAddr("169.254.170.2"),   // ECS task metadata
	netip.MustParseAddr("169.254.170.23"),  // EKS Pod Identity agent
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IMDS over IPv6
	netip.MustParseAddr("fd00:ec2::23"),    // EKS Pod Identity over IPv6
	netip.MustParseAddr("100.100.100.200"), // Alibaba Cloud
	netip.MustParseAddr("168.63.129.16"),   // Azure WireServer / host agent
	netip.MustParseAddr("192.0.0.192"),     // Oracle Cloud (legacy)
	netip.MustParseAddr("100.100.100.100"), // Tencent / Alibaba DNS-metadata
}

// metadataPrefixes are never reachable either, whatever the rule (P7, review M4): all of IPv4 link-local (cloud
// metadata, ECS/EKS credential agents, APIPA), IPv6 link-local and the AWS IPv6 metadata /64.
var metadataPrefixes = []netip.Prefix{
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("fd00:ec2::/64"),
}

// alwaysBlocked are transition / tunneling / "this network" prefixes that can embed arbitrary IPv4 addresses (including
// cloud metadata) or route ambiguously: never reachable, even by a rule with AllowPrivate.
var alwaysBlocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 well-known prefix (RFC 6052)
	netip.MustParsePrefix("64:ff9b:1::/48"),  // NAT64 local-use prefix (RFC 8215)
	netip.MustParsePrefix("2002::/16"),       // 6to4
	netip.MustParsePrefix("2001::/32"),       // Teredo
	netip.MustParsePrefix("::ffff:0:0:0/96"), // IPv4-translated / SIIT (RFC 2765)
}

// ipv4CompatPrefix is the deprecated IPv4-compatible IPv6 range (::/96); checked excluding ::1 (loopback).
var ipv4CompatPrefix = netip.MustParsePrefix("::/96")

var extraBlocked = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// blockedAddr reports why ip may not be dialled ("" = allowed).
func blockedAddr(ip netip.Addr, allowPrivate bool) string {
	if !ip.IsValid() {
		return "special"
	}
	hasZone := ip.Zone() != ""
	ip = ip.Unmap().WithZone("")
	if slices.Contains(metadataAddrs, ip) {
		return "metadata"
	}
	for _, p := range metadataPrefixes {
		if p.Contains(ip) {
			return "metadata"
		}
	}
	if hasZone {
		return "special"
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() || ip.IsLinkLocalMulticast() {
		return "special"
	}
	for _, p := range alwaysBlocked {
		if p.Contains(ip) {
			return "special"
		}
	}
	if !ip.IsLoopback() && ipv4CompatPrefix.Contains(ip) {
		return "special"
	}
	if allowPrivate {
		return ""
	}
	switch {
	case ip.IsLoopback():
		return "loopback"
	case ip.IsLinkLocalUnicast():
		return "link_local"
	case ip.IsPrivate():
		return "private"
	}
	for _, p := range extraBlocked {
		if p.Contains(ip) {
			return "special"
		}
	}
	return ""
}

// egress enforces the allowlist of one plugin.
type egress struct {
	plugin string
	o      EgressOptions
}

func (e *egress) rule(host string, port int) (EgressRule, bool) {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if e.o.Allow != nil && !e.o.Allow(host, port) {
		return EgressRule{}, false
	}
	rules := e.o.Rules
	if e.o.RulesFn != nil {
		rules = e.o.RulesFn()
	}
	for _, r := range rules {
		h := strings.ToLower(r.Host)
		match := h == host || (strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:]) && len(host) > len(h)-1)
		if !match {
			continue
		}
		ports := r.Ports
		if len(ports) == 0 {
			ports = []int{443}
		}
		if slices.Contains(ports, port) {
			return r, true
		}
	}
	return EgressRule{}, false
}

func (e *egress) deny(reason, format string, args ...any) error {
	egressDenied.WithLabelValues(e.plugin, reason).Inc()
	return fmt.Errorf("%w: plugin %s: %s", ErrEgressDenied, e.plugin, fmt.Sprintf(format, args...))
}

// dialContext resolves the host itself and dials only checked IPs, so the address checked is the address connected
// to (no DNS rebinding between check and connect).
func (e *egress) dialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, portS, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portS)
	if err != nil {
		return nil, err
	}
	r, ok := e.rule(host, port)
	if !ok {
		return nil, e.deny("host", "%s is not in capabilities.egress", addr)
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		res := e.o.Resolver
		if res == nil {
			res = net.DefaultResolver
		}
		ips, err = res.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}
	dial := e.o.Dial
	if dial == nil {
		d := &net.Dialer{Timeout: e.o.DialTimeout, Control: e.control(r)}
		dial = d.DialContext
	}
	var lastErr error
	for _, ip := range ips {
		if why := r.blocked(ip); why != "" {
			lastErr = e.deny(why, "%s resolves to %s (%s address)", host, ip, why)
			continue
		}
		c, err := dial(ctx, network, net.JoinHostPort(ip.Unmap().WithZone("").String(), portS))
		if err == nil {
			return c, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("pluginiso: %s: no address", host)
	}
	return nil, lastErr
}

// control re-checks the exact socket address the kernel is about to connect to.
func (e *egress) control(r EgressRule) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return e.deny("special", "unparsable address %s", address)
		}
		if why := r.blocked(ap.Addr()); why != "" {
			return e.deny(why, "%s (%s address)", address, why)
		}
		return nil
	}
}

// NewHTTPClient returns Deps.HTTP of plugin: requests only reach the egress allowlist (host and port), every
// redirect hop is re-checked, private/loopback/link-local addresses are refused unless the rule allows them, cloud
// metadata never; no proxy from the environment (a proxy would hide the destination); response bodies are capped.
func NewHTTPClient(plugin string, o EgressOptions) *http.Client {
	c, _ := newHTTPClient(plugin, o)
	return c
}

// newHTTPClient is NewHTTPClient also returning the transport (CloseIdleConnections after a policy change).
func newHTTPClient(plugin string, o EgressOptions) (*http.Client, *http.Transport) {
	if o.Timeout <= 0 {
		o.Timeout = 30 * time.Second
	}
	if o.DialTimeout <= 0 {
		o.DialTimeout = 5 * time.Second
	}
	if o.MaxResponseBody <= 0 {
		o.MaxResponseBody = 10 << 20
	}
	if o.MaxRedirects <= 0 {
		o.MaxRedirects = 5
	}
	e := &egress{plugin: plugin, o: o}
	tr := &http.Transport{
		Proxy:                 nil,
		DialContext:           e.dialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: o.Timeout,
		TLSClientConfig:       o.TLSClientConfig,
	}
	return &http.Client{
		Timeout:   o.Timeout,
		Transport: &limitTransport{e: e, rt: tr},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= o.MaxRedirects {
				return e.deny("redirect", "too many redirects")
			}
			if err := e.checkURL(req); err != nil {
				return err
			}
			return nil
		},
	}, tr
}

func (e *egress) checkURL(req *http.Request) error {
	u := req.URL
	if u.Scheme != "https" && u.Scheme != "http" {
		return e.deny("scheme", "scheme %q", u.Scheme)
	}
	port := 443
	if u.Scheme == "http" {
		port = 80
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil {
			return e.deny("host", "bad port %q", p)
		}
		port = n
	}
	// A Host header for another site on an allowed address (domain fronting) needs that site in the allowlist too.
	if h := (&url.URL{Host: req.Host}).Hostname(); req.Host != "" && !strings.EqualFold(h, u.Hostname()) {
		if _, ok := e.rule(h, port); !ok {
			return e.deny("host", "Host header %q is not in capabilities.egress", req.Host)
		}
	}
	if _, ok := e.rule(u.Hostname(), port); !ok {
		return e.deny("host", "%s:%d is not in capabilities.egress", u.Hostname(), port)
	}
	return nil
}

// limitTransport checks the URL before any connection (clear error, metric) and caps the response body.
type limitTransport struct {
	e  *egress
	rt http.RoundTripper
}

func (t *limitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.e.checkURL(req); err != nil {
		egressRequests.WithLabelValues(t.e.plugin, "denied").Inc()
		return nil, err
	}
	resp, err := t.rt.RoundTrip(req)
	if err != nil {
		outcome := "error"
		if errors.Is(err, ErrEgressDenied) {
			outcome = "denied"
		}
		egressRequests.WithLabelValues(t.e.plugin, outcome).Inc()
		return nil, err
	}
	egressRequests.WithLabelValues(t.e.plugin, "ok").Inc()
	if resp.ContentLength > t.e.o.MaxResponseBody {
		_ = resp.Body.Close()
		return nil, ErrResponseTooLarge
	}
	resp.Body = &capped{rc: resp.Body, left: t.e.o.MaxResponseBody}
	return resp, nil
}

type capped struct {
	rc   io.ReadCloser
	left int64
}

func (c *capped) Read(p []byte) (int, error) {
	if c.left <= 0 {
		// one more byte tells a body of exactly the limit from a longer one
		var b [1]byte
		if n, _ := c.rc.Read(b[:]); n > 0 {
			return 0, ErrResponseTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.rc.Read(p)
	c.left -= int64(n)
	return n, err
}

func (c *capped) Close() error { return c.rc.Close() }
