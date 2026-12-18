package pluginiso

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// IntegrationSource returns the effective policy plugin may use for integration id (A4): plugins.Manager.Integration,
// the intersection of the approved policy and the current configuration, empty when the plugin's approval does not
// cover id. ok false = unusable.
type IntegrationSource func(plugin, id string) (plugins.IntegrationPolicy, bool)

// integrationRules turns an effective policy into egress rules: exact hosts and ports, private addresses only with
// allow_private and inside allowed_cidrs (metadata and special ranges stay blocked by the egress transport).
func integrationRules(p plugins.IntegrationPolicy) []EgressRule {
	cidrs := p.Prefixes()
	out := make([]EgressRule, 0, len(p.Hosts))
	for _, h := range p.Hosts {
		r := EgressRule{Host: h.Host, Ports: slices.Clone(h.Ports)}
		if p.AllowPrivate && len(cidrs) > 0 {
			r.AllowPrivate, r.CIDRs = true, cidrs
		}
		out = append(out, r)
	}
	return out
}

// inPolicy reports whether u (scheme, host, port) is a destination of policy p.
func inPolicy(p plugins.IntegrationPolicy, u *url.URL) bool {
	switch u.Scheme {
	case "https":
	case "http":
		if !p.AllowHTTP {
			return false
		}
	default:
		return false
	}
	port := 443
	if u.Scheme == "http" {
		port = 80
	}
	if s := u.Port(); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			return false
		}
		port = n
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	for _, h := range p.Hosts {
		if h.Host == host && slices.Contains(h.Ports, port) {
			return true
		}
	}
	return false
}

// NewIntegrationClient returns the client of integration id for plugin: the egress transport (IP checked at dial
// time, every redirect re-checked, metadata and special ranges never reachable, no proxy) driven by the effective
// policy read on every request, HTTPS only unless the policy allows HTTP, the credential (env auth.secret_ref, read
// through getenv at request time) added only to a request whose destination is in the policy and never visible to the
// plugin (resp.Request is the plugin's own request), the policy timeout per hop and its response cap. base supplies
// the test seams (Resolver, Dial, TLSClientConfig).
func NewIntegrationClient(plugin, id string, policy func() (plugins.IntegrationPolicy, bool), getenv func(string) string,
	base EgressOptions) *http.Client {
	eo := base
	eo.Rules, eo.Allow = nil, nil
	eo.RulesFn = func() []EgressRule {
		p, ok := policy()
		if !ok {
			return nil
		}
		return integrationRules(p)
	}
	eo.Timeout = plugins.MaxIntegrationTimeout
	eo.MaxResponseBody = int64(plugins.MaxIntegrationMaxMB) << 20
	c, tr := newHTTPClient(plugin, eo)
	it := &integrationTransport{plugin: plugin, id: id, policy: policy, getenv: getenv, rt: c.Transport, tr: tr}
	c.Transport = it
	check := c.CheckRedirect
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := check(req, via); err != nil {
			return err
		}
		p, ok := policy()
		if !ok || !inPolicy(p, req.URL) {
			return it.deny("redirect", "redirect to %s is outside integration %s", req.URL.Redacted(), id)
		}
		return nil
	}
	return c
}

type integrationTransport struct {
	plugin, id string
	policy     func() (plugins.IntegrationPolicy, bool)
	getenv     func(string) string
	rt         http.RoundTripper // egress limitTransport
	tr         *http.Transport

	mu   sync.Mutex
	last string // hash of the policy the pooled connections were opened under
}

func (t *integrationTransport) deny(reason, format string, args ...any) error {
	egressDenied.WithLabelValues(t.plugin, reason).Inc()
	return fmt.Errorf("%w: plugin %s: %s", ErrEgressDenied, t.plugin, fmt.Sprintf(format, args...))
}

func (t *integrationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	p, ok := t.policy()
	if !ok {
		egressDenied.WithLabelValues(t.plugin, "integration").Inc()
		return nil, fmt.Errorf("%w: plugin %s: integration %s", module.ErrIntegrationUnavailable, t.plugin, t.id)
	}
	if !inPolicy(p, req.URL) {
		return nil, t.deny("integration", "%s is outside integration %s (scheme, host or port)", req.URL.Redacted(), t.id)
	}
	if h := (&url.URL{Host: req.Host}).Hostname(); req.Host != "" && !strings.EqualFold(h, req.URL.Hostname()) {
		return nil, t.deny("host", "Host header %q differs from the integration destination", req.Host)
	}
	// Connections opened under a wider policy (another CIDR, host) are not reused after a narrowing.
	if h := p.Hash(); h != t.swapLast(h) {
		t.tr.CloseIdleConnections()
	}
	ctx, cancel := context.WithTimeout(req.Context(), time.Duration(p.TimeoutMS)*time.Millisecond)
	out := req.Clone(ctx)
	if a := p.Auth; a != nil {
		secret := ""
		if t.getenv != nil {
			secret = t.getenv(a.SecretRef)
		}
		if secret == "" {
			cancel()
			return nil, fmt.Errorf("%w: plugin %s: integration %s: credential %s is not set", module.ErrIntegrationUnavailable,
				t.plugin, t.id, a.SecretRef)
		}
		switch a.Type {
		case plugins.AuthBearer:
			out.Header.Set("Authorization", "Bearer "+secret)
		case plugins.AuthBasic:
			out.SetBasicAuth(a.Username, secret)
		case plugins.AuthHeader:
			out.Header.Set(a.Header, secret)
		}
	}
	resp, err := t.rt.RoundTrip(out)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Request = req // never the clone carrying the credential
	limit := int64(p.MaxResponseMB) << 20
	if resp.ContentLength > limit {
		_ = resp.Body.Close()
		cancel()
		return nil, ErrResponseTooLarge
	}
	resp.Body = &cancelBody{ReadCloser: &capped{rc: resp.Body, left: limit}, cancel: cancel}
	return resp, nil
}

func (t *integrationTransport) swapLast(h string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	prev := t.last
	t.last = h
	if prev == "" {
		return h
	}
	return prev
}

// cancelBody releases the per-request timeout once the plugin closes the body.
type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// integrationClients is Deps.Integrations of one plugin: one client per declared integration, created on first use.
type integrationClients struct {
	plugin   string
	declared []string
	src      IntegrationSource
	getenv   func(string) string
	base     EgressOptions

	mu      sync.Mutex
	clients map[string]module.HTTPClient
}

func (b *Builder) integrations(id string, m *module.PluginManifest) module.Integrations {
	return &integrationClients{plugin: id, declared: slices.Clone(m.Capabilities.Integrations), src: b.cfg.Integrations,
		getenv: b.cfg.Getenv, base: b.cfg.Egress, clients: map[string]module.HTTPClient{}}
}

func (c *integrationClients) Client(id string) (module.HTTPClient, error) {
	if !slices.Contains(c.declared, id) {
		return nil, fmt.Errorf("integration %q: %w", id, module.ErrIntegrationNotDeclared)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cl, ok := c.clients[id]; ok {
		return cl, nil
	}
	src := c.src
	policy := func() (plugins.IntegrationPolicy, bool) {
		if src == nil {
			return plugins.IntegrationPolicy{}, false
		}
		return src(c.plugin, id)
	}
	cl := module.NewHTTPClient(NewIntegrationClient(c.plugin, id, policy, c.getenv, c.base))
	c.clients[id] = cl
	return cl, nil
}
