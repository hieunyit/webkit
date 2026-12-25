package plugins

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

func erpConfig() config.IntegrationConfig {
	return config.IntegrationConfig{
		Hosts:         []config.IntegrationHost{{Host: "erp.company.internal", Ports: []int{443}}},
		AllowPrivate:  true,
		AllowedCIDRs:  []string{"10.20.30.0/24"},
		Auth:          &config.IntegrationAuth{Type: "bearer", SecretRef: "ERP_API_TOKEN"},
		Timeout:       10 * time.Second,
		MaxResponseMB: 10,
	}
}

func mustPolicy(t *testing.T, c config.IntegrationConfig) IntegrationPolicy {
	t.Helper()
	p, err := PolicyFromConfig("company_erp", c)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestA4_PolicyFromConfig: the example of the decision validates; unsafe or ambiguous profiles are refused.
func TestA4_PolicyFromConfig(t *testing.T) {
	p := mustPolicy(t, erpConfig())
	if p.TimeoutMS != 10000 || p.MaxResponseMB != 10 || !p.AllowPrivate || p.AllowedCIDRs[0] != "10.20.30.0/24" || p.AllowHTTP {
		t.Fatalf("policy %+v", p)
	}
	d := mustPolicy(t, config.IntegrationConfig{Hosts: []config.IntegrationHost{{Host: "API.Example.com."}}})
	if d.Hosts[0].Host != "api.example.com" || d.Hosts[0].Ports[0] != 443 || d.TimeoutMS != 30000 || d.MaxResponseMB != 10 ||
		d.AllowPrivate || d.Auth != nil {
		t.Fatalf("defaults %+v", d)
	}
	for name, mut := range map[string]func(c *config.IntegrationConfig){
		"no hosts":                 func(c *config.IntegrationConfig) { c.Hosts = nil },
		"wildcard host":            func(c *config.IntegrationConfig) { c.Hosts[0].Host = "*.company.internal" },
		"ip literal":               func(c *config.IntegrationConfig) { c.Hosts[0].Host = "10.20.30.4" },
		"host with port":           func(c *config.IntegrationConfig) { c.Hosts[0].Host = "erp:8443" },
		"bad port":                 func(c *config.IntegrationConfig) { c.Hosts[0].Ports = []int{0} },
		"private without cidrs":    func(c *config.IntegrationConfig) { c.AllowedCIDRs = nil },
		"cidrs without private":    func(c *config.IntegrationConfig) { c.AllowPrivate = false },
		"cidr too broad":           func(c *config.IntegrationConfig) { c.AllowedCIDRs = []string{"0.0.0.0/0"} },
		"bad cidr":                 func(c *config.IntegrationConfig) { c.AllowedCIDRs = []string{"10.20.30.0/33"} },
		"auth type":                func(c *config.IntegrationConfig) { c.Auth.Type = "oauth" },
		"core secret ref":          func(c *config.IntegrationConfig) { c.Auth.SecretRef = "WEBKIT_DB_URL" },
		"plugin secret ref":        func(c *config.IntegrationConfig) { c.Auth.SecretRef = "WEBKIT_PLUGIN_CRM_TOKEN" },
		"lower-case secret ref":    func(c *config.IntegrationConfig) { c.Auth.SecretRef = "erp_token" },
		"basic without user":       func(c *config.IntegrationConfig) { c.Auth.Type = "basic" },
		"header without name":      func(c *config.IntegrationConfig) { c.Auth.Type = "header" },
		"header Host":              func(c *config.IntegrationConfig) { c.Auth.Type, c.Auth.Header = "header", "Host" },
		"secret_ref without type":  func(c *config.IntegrationConfig) { c.Auth.Type = "" },
		"timeout too long":         func(c *config.IntegrationConfig) { c.Timeout = time.Hour },
		"negative max_response_mb": func(c *config.IntegrationConfig) { c.MaxResponseMB = -1 },
	} {
		c := erpConfig()
		a := *c.Auth
		c.Auth = &a
		c.Hosts = append([]config.IntegrationHost(nil), c.Hosts...)
		mut(&c)
		if _, err := PolicyFromConfig("company_erp", c); err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.HasPrefix(err.Error(), "plugins.integrations.company_erp: ") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := PolicyFromConfig("Company-ERP", erpConfig()); err == nil {
		t.Error("bad id accepted")
	}
	if !SecretRefAllowed("WEBKIT_INTEGRATION_ERP_TOKEN") || SecretRefAllowed("WEBKIT_INTEGRATION_") || SecretRefAllowed("WEBKIT_KEYS_CSRF") {
		t.Error("SecretRefAllowed")
	}
}

// TestA4_ChangeMatrix: every row of the A4.1 matrix. A widening change keeps the effective policy at the approved one
// (pending), a narrowing one, a secret rotation or a shorter timeout applies at once (effective == current).
func TestA4_ChangeMatrix(t *testing.T) {
	approved := mustPolicy(t, erpConfig())
	cases := []struct {
		name    string
		mut     func(c *config.IntegrationConfig)
		pending bool
	}{
		{"rotate secret value (same secret_ref)", func(*config.IntegrationConfig) {}, false},
		{"reduce timeout", func(c *config.IntegrationConfig) { c.Timeout = 5 * time.Second }, false},
		{"reduce max_response_mb", func(c *config.IntegrationConfig) { c.MaxResponseMB = 2 }, false},
		{"add host", func(c *config.IntegrationConfig) {
			c.Hosts = append(c.Hosts, config.IntegrationHost{Host: "hrm.company.internal"})
		}, true},
		{"replace hostname", func(c *config.IntegrationConfig) { c.Hosts[0].Host = "erp2.company.internal" }, true},
		{"add port", func(c *config.IntegrationConfig) { c.Hosts[0].Ports = []int{443, 8443} }, true},
		{"https to http", func(c *config.IntegrationConfig) { c.AllowHTTP = true; c.Hosts[0].Ports = []int{443, 80} }, true},
		{"wider cidr", func(c *config.IntegrationConfig) { c.AllowedCIDRs = []string{"10.20.0.0/16"} }, true},
		{"narrower cidr", func(c *config.IntegrationConfig) { c.AllowedCIDRs = []string{"10.20.30.0/28"} }, false},
		{"disable allow_private", func(c *config.IntegrationConfig) { c.AllowPrivate, c.AllowedCIDRs = false, nil }, false},
		{"auth type change", func(c *config.IntegrationConfig) { c.Auth.Type, c.Auth.Header = "header", "X-Api-Key" }, true},
		{"other service account (secret_ref)", func(c *config.IntegrationConfig) { c.Auth.SecretRef = "ERP_ADMIN_TOKEN" }, true},
		{"remove auth", func(c *config.IntegrationConfig) { c.Auth = nil }, false},
		{"longer timeout", func(c *config.IntegrationConfig) { c.Timeout = time.Minute }, true},
	}
	for _, tc := range cases {
		c := erpConfig()
		a := *c.Auth
		c.Auth = &a
		c.Hosts = append([]config.IntegrationHost(nil), c.Hosts...)
		tc.mut(&c)
		cur := mustPolicy(t, c)
		eff := EffectivePolicy(approved, cur)
		pending := eff.Hash() != cur.Hash()
		if pending != tc.pending {
			t.Errorf("%s: pending=%v, want %v (effective %+v)", tc.name, pending, tc.pending, eff)
		}
		// never wider than either side
		if eff.AllowPrivate && (!approved.AllowPrivate || !cur.AllowPrivate) || eff.AllowHTTP && !cur.AllowHTTP ||
			eff.TimeoutMS > approved.TimeoutMS || eff.TimeoutMS > cur.TimeoutMS {
			t.Errorf("%s: effective wider than an input: %+v", tc.name, eff)
		}
		for _, h := range eff.Hosts {
			if h.Host != "erp.company.internal" || len(h.Ports) != 1 || h.Ports[0] != 443 {
				t.Errorf("%s: effective host %+v not approved", tc.name, h)
			}
		}
		if eff.Auth != nil && (cur.Auth == nil || *eff.Auth != *approved.Auth) {
			t.Errorf("%s: credential %+v is not the approved one", tc.name, eff.Auth)
		}
		widen := false
		for _, ch := range PolicyChanges(approved, cur) {
			widen = widen || ch.Kind == "widen"
		}
		if widen != tc.pending {
			t.Errorf("%s: PolicyChanges widen=%v, want %v: %+v", tc.name, widen, tc.pending, PolicyChanges(approved, cur))
		}
	}
	// Narrowing pair: approved two hosts, the configuration drops one -> applied at once, no approval.
	two := erpConfig()
	two.Hosts = append(two.Hosts, config.IntegrationHost{Host: "old.company.internal"})
	ap2 := mustPolicy(t, two)
	if eff := EffectivePolicy(ap2, approved); eff.Hash() != approved.Hash() {
		t.Errorf("removing a host must apply at once: %+v", eff)
	}
	// A pending auth change sends no credential at all (neither the old nor the new one).
	c := erpConfig()
	c.Auth = &config.IntegrationAuth{Type: "bearer", SecretRef: "ERP_ADMIN_TOKEN"}
	if eff := EffectivePolicy(approved, mustPolicy(t, c)); eff.Auth != nil {
		t.Errorf("pending credential change still sends %+v", eff.Auth)
	}
	// Hash pins the content, not the order.
	x, y := erpConfig(), erpConfig()
	x.Hosts = []config.IntegrationHost{{Host: "a.example.com", Ports: []int{8443, 443}}, {Host: "b.example.com"}}
	y.Hosts = []config.IntegrationHost{{Host: "b.example.com"}, {Host: "a.example.com", Ports: []int{443, 8443}}}
	if mustPolicy(t, x).Hash() != mustPolicy(t, y).Hash() {
		t.Error("policy hash depends on order")
	}
}

// TestA4_ManagerIntegration: a plugin gets an integration only when its approved capabilities list the id and the
// integration has an approved policy; the effective policy is the intersection.
func TestA4_ManagerIntegration(t *testing.T) {
	m := New(Config{DevAutoApprove: true}, nil) // R-04: memory-only harness, first install approved from the manifest
	mod := &fakeMod{name: "erpsync", manifest: "id: erpsync\nname: {vi: E, en: E}\nversion: 1.0.0\n" +
		"capabilities:\n  integrations: [company_erp]\n"}
	if _, err := m.Register(mod); err != nil {
		t.Fatal(err)
	}
	approved := mustPolicy(t, erpConfig())
	c := erpConfig()
	c.Hosts = append(c.Hosts, config.IntegrationHost{Host: "new.company.internal"})
	cur := mustPolicy(t, c)
	m.SetIntegrations(map[string]IntegrationPolicy{"company_erp": cur})
	if _, ok := m.Integration("erpsync", "company_erp"); ok {
		t.Fatal("usable before any approval")
	}
	raw, _ := json.Marshal(approved)
	m.integrationRows = map[string]IntegrationRow{"company_erp": {ID: "company_erp", Hash: approved.Hash(), Policy: raw}}
	eff, ok := m.Integration("erpsync", "company_erp")
	if !ok || len(eff.Hosts) != 1 || eff.Hosts[0].Host != "erp.company.internal" {
		t.Fatalf("effective %+v %v", eff, ok)
	}
	if _, ok := m.Integration("erpsync", "other"); ok {
		t.Fatal("undeclared integration usable")
	}
	v, ok := m.IntegrationView("company_erp")
	if !ok || v.Status != IntegrationPending || len(v.UsedBy) != 1 || len(v.Changes) != 1 || v.Changes[0].Kind != "widen" {
		t.Fatalf("view %+v", v)
	}
	// tampered approval row (hash does not match the stored policy): not approved at all
	m.integrationRows["company_erp"] = IntegrationRow{ID: "company_erp", Hash: "sha256:x", Policy: raw}
	if _, ok := m.Integration("erpsync", "company_erp"); ok {
		t.Fatal("tampered approval accepted")
	}
	// the plugin's own approval must cover the id (pending plugin approval narrows it away)
	got := IntersectCapabilities(module.Capabilities{Integrations: []string{"company_erp"}}, module.Capabilities{})
	if len(got.Integrations) != 0 {
		t.Fatalf("intersect kept %v", got.Integrations)
	}
}

// TestA4_ApprovalHashUnchanged: a manifest without integrations keeps its approval hash; declaring one changes it.
func TestA4_ApprovalHashUnchanged(t *testing.T) {
	base := "id: demo\nname: {vi: D, en: D}\nversion: 1.0.0\ncapabilities:\n  routes: [/demo]\n"
	a, err := module.ParseManifest([]byte(base))
	if err != nil {
		t.Fatal(err)
	}
	b, err := module.ParseManifest([]byte(base + "  integrations: [company_erp]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if canon, _ := json.Marshal(a.Capabilities.Canonical()); strings.Contains(string(canon), "integrations") {
		t.Fatalf("canonical without integrations mentions them: %s", canon)
	}
	if a.ApprovalHash() == b.ApprovalHash() {
		t.Fatal("integrations not covered by the approval hash")
	}
	if _, err := module.ParseManifest([]byte(base + "  integrations: [Bad-Id]\n")); err == nil {
		t.Fatal("bad integration id accepted")
	}
}
