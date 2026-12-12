package pluginiso_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
)

// fakeDNS resolves names from a map (a rebinding attacker controls exactly this).
type fakeDNS map[string]string

func (f fakeDNS) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if ip, ok := f[host]; ok {
		return []netip.Addr{netip.MustParseAddr(ip)}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func deniedMeta() float64 {
	var m dto.Metric
	_ = metrics.PluginEgressDenied.WithLabelValues("p2egress", "metadata").Write(&m)
	return m.GetCounter().GetValue()
}

func TestP_P2_EgressBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect-out":
			http.Redirect(w, r, "http://evil.example.net:"+r.URL.Port()+"/", http.StatusFound)
		case "/redirect-meta":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 4096)))
		default:
			_, _ = w.Write([]byte("ok"))
		}
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	var p int
	for _, c := range port {
		p = p*10 + int(c-'0')
	}
	dns := fakeDNS{
		"localhost":           "127.0.0.1",       // declared on purpose: loopback allowed for this rule
		"api.example.com":     "127.0.0.1",       // public name resolving to loopback: refused (not declared private)
		"rebind.example.com":  "169.254.169.254", // rebinding to cloud metadata
		"meta6.example.com":   "fd00:ec2::254",
		"svc.ns.svc":          "169.254.169.254", // even a private-allowed rule never reaches metadata
		"evil.example.net":    "127.0.0.1",
		"private.example.com": "10.0.0.5",
	}
	cli := pluginiso.NewHTTPClient("p2egress", pluginiso.EgressOptions{
		Rules: []pluginiso.EgressRule{
			{Host: "localhost", Ports: []int{p}, AllowPrivate: true},
			{Host: "api.example.com", Ports: []int{p}},
			{Host: "rebind.example.com", Ports: []int{80}},
			{Host: "meta6.example.com", Ports: []int{80}},
			{Host: "svc.ns.svc", Ports: []int{80}, AllowPrivate: true},
			{Host: "private.example.com", Ports: []int{80}},
		},
		Resolver:        dns,
		MaxResponseBody: 1024,
	})
	get := func(u string) (string, error) {
		resp, err := cli.Get(u)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	}
	before := deniedMeta()

	// declared + private allowed on purpose: works
	if body, err := get("http://localhost:" + port + "/"); err != nil || body != "ok" {
		t.Fatalf("declared host: %q %v", body, err)
	}
	denied := map[string]string{
		"http://169.254.169.254/latest/meta-data/":    "metadata IP literal (not declared)",
		"http://[fd00:ec2::254]/":                     "IPv6 metadata literal",
		"http://undeclared.example.org/":              "undeclared host",
		"http://localhost:" + port + "1/":             "declared host, undeclared port",
		"http://api.example.com:" + port + "/":        "public name resolving to loopback",
		"http://rebind.example.com/":                  "DNS rebinding to metadata",
		"http://meta6.example.com/":                   "DNS to IPv6 metadata",
		"http://svc.ns.svc/":                          "private-allowed rule resolving to metadata",
		"http://private.example.com/":                 "RFC1918 address",
		"http://localhost:" + port + "/redirect-out":  "redirect to an undeclared host",
		"http://localhost:" + port + "/redirect-meta": "redirect to metadata",
		"ftp://localhost:" + port + "/":               "scheme",
	}
	for u, why := range denied {
		if _, err := get(u); err == nil || (!errors.Is(err, pluginiso.ErrEgressDenied) && !strings.Contains(err.Error(), "unsupported protocol")) {
			t.Errorf("%s (%s): got %v, want ErrEgressDenied", u, why, err)
		}
	}
	if after := deniedMeta(); after < before+3 {
		t.Errorf("webkit_plugin_egress_denied_total{reason=metadata}: %v -> %v", before, after)
	}
	// response cap
	if _, err := get("http://localhost:" + port + "/big"); !errors.Is(err, pluginiso.ErrResponseTooLarge) {
		t.Errorf("oversized body: %v", err)
	}
	// no proxy from the environment
	t.Setenv("HTTP_PROXY", "http://localhost:"+port)
	if _, err := get("http://undeclared.example.org/"); !errors.Is(err, pluginiso.ErrEgressDenied) {
		t.Errorf("proxy env: %v", err)
	}
}
