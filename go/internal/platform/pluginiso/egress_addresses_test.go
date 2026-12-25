package pluginiso

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

// TestT_4_ZonesAndTransitionAddresses: EXTERNAL-7 §3.1. netip.Prefix.Contains is false for a zoned address, and
// transition prefixes embed an IPv4 address (cloud metadata): both are refused even by a rule with AllowPrivate.
func TestT_4_ZonesAndTransitionAddresses(t *testing.T) {
	for addr, want := range map[string]string{
		"fd00:ec2::254%eth0":            "metadata",
		"fe80::1%eth0":                  "metadata",
		"fd12::1%eth0":                  "special",
		"2606:4700::1%x":                "special",
		"64:ff9b::169.254.169.254":      "special",
		"64:ff9b::a9fe:a9fe%eth0":       "special",
		"64:ff9b:1::169.254.169.254":    "special",
		"2002:a9fe:a9fe::1":             "special",
		"2001:0:4136:e378:8000:63bf::1": "special",
		"::ffff:0:169.254.169.254":      "special",
		"::169.254.169.254":             "special",
		"::ffff:169.254.169.254":        "metadata",
		"0.1.2.3":                       "special",
	} {
		ip := netip.MustParseAddr(addr)
		for _, private := range []bool{true, false} {
			if got := blockedAddr(ip, private); got != want {
				t.Errorf("blockedAddr(%s, allowPrivate=%v) = %q, want %q", addr, private, got, want)
			}
		}
	}
	for _, addr := range []string{"10.1.2.3", "127.0.0.1", "::1", "fd12::1", "::ffff:10.1.2.3"} {
		if got := blockedAddr(netip.MustParseAddr(addr), true); got != "" {
			t.Errorf("declared private service %s blocked: %s", addr, got)
		}
	}
	for _, addr := range []string{"93.184.216.34", "2606:4700::1"} {
		if got := blockedAddr(netip.MustParseAddr(addr), false); got != "" {
			t.Errorf("public address %s blocked: %s", addr, got)
		}
	}
	if blockedAddr(netip.Addr{}, true) == "" {
		t.Error("the zero address must be refused")
	}
}

type t4DNS struct{ ip string }

func (d t4DNS) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(d.ip)}, nil
}

// TestT_4_ClientRefusesEmbeddedMetadata drives the whole client (as a plugin sees it): no connection is attempted.
func TestT_4_ClientRefusesEmbeddedMetadata(t *testing.T) {
	for _, ip := range []string{"64:ff9b::169.254.169.254", "fd00:ec2::254%eth0"} {
		c := module.NewHTTPClient(NewHTTPClient("t4", EgressOptions{
			Rules:    []EgressRule{{Host: "x.ns.svc", Ports: []int{80}, AllowPrivate: true}},
			Resolver: t4DNS{ip},
			Dial: func(_ context.Context, _, addr string) (net.Conn, error) {
				t.Errorf("dialled %s", addr)
				return nil, errors.New("dialled")
			},
		}))
		std := c.StdClient()
		std.CheckRedirect = nil
		for _, get := range []func(string) (*http.Response, error){c.Get, std.Get} {
			if _, err := get("http://x.ns.svc/"); !errors.Is(err, ErrEgressDenied) {
				t.Errorf("%s: %v", ip, err)
			}
		}
	}
}

// TestT_4_HostHeader: a Host header naming another site must be in the allowlist; the URL's own host always passes.
func TestT_4_HostHeader(t *testing.T) {
	e := &egress{plugin: "t4", o: EgressOptions{Rules: []EgressRule{{Host: "cdn.example.com"}, {Host: "api.example.com"}}}}
	for host, ok := range map[string]bool{"": true, "cdn.example.com": true, "CDN.example.com:443": true, "api.example.com": true, "evil.example.net": false} {
		req, _ := http.NewRequest(http.MethodGet, "https://cdn.example.com/x", nil)
		req.Host = host
		if err := e.checkURL(req); (err == nil) != ok {
			t.Errorf("Host %q: %v", host, err)
		}
	}
}
