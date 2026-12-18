package pluginiso_test

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// a4Server is an httptest TLS server recording the Authorization header of every request it receives.
type a4Server struct {
	*httptest.Server
	mu    sync.Mutex
	auths []string
	hits  atomic.Int32
}

func newA4Server(t *testing.T, h func(s *a4Server, w http.ResponseWriter, r *http.Request)) *a4Server {
	s := &a4Server{}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		s.mu.Lock()
		s.auths = append(s.auths, r.Header.Get("Authorization")+r.Header.Get("X-Api-Key"))
		s.mu.Unlock()
		h(s, w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *a4Server) port() int {
	_, p, _ := net.SplitHostPort(strings.TrimPrefix(s.URL, "https://"))
	n, _ := strconv.Atoi(p)
	return n
}

func (s *a4Server) seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.auths...)
}

// a4Policy is the policy of the integration: example.com on the test port, loopback allowed through 127.0.0.0/8.
func a4Policy(port int) plugins.IntegrationPolicy {
	return plugins.IntegrationPolicy{
		Hosts:         []plugins.IntegrationHost{{Host: "example.com", Ports: []int{port}}},
		AllowPrivate:  true,
		AllowedCIDRs:  []string{"127.0.0.0/8"},
		Auth:          &plugins.IntegrationAuth{Type: plugins.AuthBearer, SecretRef: "ERP_API_TOKEN"},
		TimeoutMS:     5000,
		MaxResponseMB: 1,
	}.Canonical()
}

type policyBox struct {
	mu sync.Mutex
	p  plugins.IntegrationPolicy
	ok bool
}

func (b *policyBox) get() (plugins.IntegrationPolicy, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.p, b.ok
}

func (b *policyBox) set(p plugins.IntegrationPolicy, ok bool) {
	b.mu.Lock()
	b.p, b.ok = p, ok
	b.mu.Unlock()
}

// TestA4_IntegrationTransport covers the A4.2 conditions on the integration client: the credential is injected by the
// transport and invisible to the plugin, the actual IP is checked at connect time (CIDR, private, metadata) including
// DNS rebinding through the resolver, redirects are re-checked and never carry the credential outside the policy,
// HTTPS only, and the effective policy is read on every request (narrowing and revocation apply at once).
func TestA4_IntegrationTransport(t *testing.T) {
	other := newA4Server(t, func(_ *a4Server, w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("other")) })
	var erp *a4Server
	erp = newA4Server(t, func(_ *a4Server, w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect-out": // another host, same loopback address: outside the policy
			http.Redirect(w, r, "https://attacker.example.net:"+strconv.Itoa(other.port())+"/steal", http.StatusFound)
		case "/redirect-private":
			http.Redirect(w, r, "https://10.0.0.5:"+strconv.Itoa(erp.port())+"/", http.StatusFound)
		case "/redirect-meta":
			http.Redirect(w, r, "https://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/redirect-http":
			http.Redirect(w, r, "http://example.com:"+strconv.Itoa(erp.port())+"/", http.StatusFound)
		case "/redirect-self":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/big":
			_, _ = w.Write([]byte(strings.Repeat("x", 2<<20)))
		default:
			_, _ = w.Write([]byte("ok"))
		}
	})
	roots := erp.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	dns := fakeDNS{
		"example.com":          "127.0.0.1",
		"attacker.example.net": "127.0.0.1",
		"rebind.example.com":   "10.9.9.9",        // private, outside allowed_cidrs
		"meta.example.com":     "169.254.169.254", // cloud metadata
	}
	box := &policyBox{p: a4Policy(erp.port()), ok: true}
	secret := "s3cr3t-1"
	var secretMu sync.Mutex
	getenv := func(k string) string {
		secretMu.Lock()
		defer secretMu.Unlock()
		if k == "ERP_API_TOKEN" {
			return secret
		}
		return ""
	}
	base := pluginiso.EgressOptions{Resolver: dns, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	cli := module.NewHTTPClient(pluginiso.NewIntegrationClient("a4p", "company_erp", box.get, getenv, base))
	erpURL := "https://example.com:" + strconv.Itoa(erp.port())

	get := func(u string) (*http.Response, string, error) {
		resp, err := cli.Get(u)
		if err != nil {
			return nil, "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, err := io.ReadAll(resp.Body)
		return resp, string(b), err
	}

	// inside the policy: works, bearer injected, the plugin never sees it
	resp, body, err := get(erpURL + "/ok")
	if err != nil || body != "ok" {
		t.Fatalf("in policy: %q %v", body, err)
	}
	if got := erp.seen(); len(got) != 1 || got[0] != "Bearer s3cr3t-1" {
		t.Fatalf("credential not injected: %q", got)
	}
	if resp.Request.Header.Get("Authorization") != "" {
		t.Fatal("resp.Request exposes the injected credential to the plugin")
	}
	// secret rotation: the next request uses the new value, no approval
	secretMu.Lock()
	secret = "s3cr3t-2"
	secretMu.Unlock()
	if _, _, err := get(erpURL + "/ok"); err != nil {
		t.Fatal(err)
	}
	if got := erp.seen(); got[len(got)-1] != "Bearer s3cr3t-2" {
		t.Fatalf("rotated secret not used: %q", got)
	}
	// redirect inside the policy keeps working (credential re-injected for the in-policy hop)
	if _, body, err := get(erpURL + "/redirect-self"); err != nil || body != "ok" {
		t.Fatalf("in-policy redirect: %q %v", body, err)
	}

	denied := map[string]string{
		erpURL + "/redirect-out":     "redirect to a host outside the policy (credential must not follow)",
		erpURL + "/redirect-private": "redirect to a private IP literal",
		erpURL + "/redirect-meta":    "redirect to cloud metadata",
		erpURL + "/redirect-http":    "redirect from HTTPS to HTTP",
		"https://attacker.example.net:" + strconv.Itoa(other.port()) + "/": "host outside the policy",
		"https://example.com:" + strconv.Itoa(other.port()) + "/":          "port outside the policy",
		"http://example.com:" + strconv.Itoa(erp.port()) + "/":             "plain HTTP (allow_http false)",
		"https://169.254.169.254/latest/meta-data/":                        "metadata IP literal",
		"https://127.0.0.1:" + strconv.Itoa(erp.port()) + "/":              "IP literal instead of the host name",
	}
	before := erp.hits.Load()
	for u, why := range denied {
		if _, _, err := get(u); err == nil || !errors.Is(err, pluginiso.ErrEgressDenied) {
			t.Errorf("%s (%s): got %v, want ErrEgressDenied", u, why, err)
		}
	}
	if n := other.hits.Load(); n != 0 {
		t.Fatalf("the destination outside the policy was reached %d times: %q", n, other.seen())
	}
	if hits := erp.hits.Load() - before; hits != 4 { // only the four redirecting requests reached the server
		t.Errorf("in-policy server hits %d, want 4", hits)
	}

	// DNS rebinding style: the policy host resolves to a private address outside allowed_cidrs, or to metadata
	// (always blocked, even when a CIDR would cover it).
	for _, host := range []string{"rebind.example.com", "meta.example.com"} {
		p := a4Policy(erp.port())
		p.Hosts = append(p.Hosts, plugins.IntegrationHost{Host: host, Ports: []int{erp.port()}})
		p.AllowedCIDRs = append(p.AllowedCIDRs, "169.254.0.0/16")
		box.set(p.Canonical(), true)
		if _, _, err := get("https://" + host + ":" + strconv.Itoa(erp.port()) + "/"); !errors.Is(err, pluginiso.ErrEgressDenied) {
			t.Errorf("%s: got %v, want ErrEgressDenied", host, err)
		}
	}
	// allow_private narrowed away (approved policy without it): the loopback server is no longer reachable
	p := a4Policy(erp.port())
	p.AllowPrivate, p.AllowedCIDRs = false, nil
	box.set(p.Canonical(), true)
	if _, _, err := get(erpURL + "/ok"); !errors.Is(err, pluginiso.ErrEgressDenied) {
		t.Errorf("private address after narrowing: %v", err)
	}
	// response cap of the policy
	box.set(a4Policy(erp.port()), true)
	if _, _, err := get(erpURL + "/big"); !errors.Is(err, pluginiso.ErrResponseTooLarge) {
		t.Errorf("response cap: %v", err)
	}
	// credential not set: the request is not sent unauthenticated
	secretMu.Lock()
	secret = ""
	secretMu.Unlock()
	n := erp.hits.Load()
	if _, _, err := get(erpURL + "/ok"); !errors.Is(err, module.ErrIntegrationUnavailable) || erp.hits.Load() != n {
		t.Errorf("missing credential: %v (hits %d -> %d)", err, n, erp.hits.Load())
	}
	// no approved policy (revoked / pending first approval): refused at once
	box.set(plugins.IntegrationPolicy{}, false)
	if _, _, err := get(erpURL + "/ok"); !errors.Is(err, module.ErrIntegrationUnavailable) {
		t.Errorf("unapproved: %v", err)
	}
}

// TestA4_IntegrationHeaderAuthAndFronting: type header puts the secret in the configured header only, and a Host
// header naming another site (domain fronting) is refused before any credential is added.
func TestA4_IntegrationHeaderAuthAndFronting(t *testing.T) {
	erp := newA4Server(t, func(_ *a4Server, w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	roots := erp.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	p := a4Policy(erp.port())
	p.Auth = &plugins.IntegrationAuth{Type: plugins.AuthHeader, SecretRef: "ERP_KEY", Header: "x-api-key"}
	box := &policyBox{p: p, ok: true}
	cli := module.NewHTTPClient(pluginiso.NewIntegrationClient("a4h", "company_erp", box.get,
		func(string) string { return "k1" }, pluginiso.EgressOptions{Resolver: fakeDNS{"example.com": "127.0.0.1"},
			TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}))
	u := "https://example.com:" + strconv.Itoa(erp.port()) + "/"
	resp, err := cli.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := erp.seen(); len(got) != 1 || got[0] != "k1" {
		t.Fatalf("header credential: %q", got)
	}
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	req.Host = "attacker.example.net"
	if _, err := cli.Do(req); !errors.Is(err, pluginiso.ErrEgressDenied) {
		t.Fatalf("domain fronting: %v", err)
	}
	if erp.hits.Load() != 1 {
		t.Fatal("fronted request reached the server")
	}
}

// TestA4_IntegrationNoPolicy: a client whose policy source has nothing approved fails closed.
func TestA4_IntegrationNoPolicy(t *testing.T) {
	cli := pluginiso.NewIntegrationClient("a4d", "x", func() (plugins.IntegrationPolicy, bool) {
		return plugins.IntegrationPolicy{}, false
	}, nil, pluginiso.EgressOptions{})
	if _, err := cli.Get("https://example.com/"); !errors.Is(err, module.ErrIntegrationUnavailable) {
		t.Fatalf("no policy: %v", err)
	}
}
