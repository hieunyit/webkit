package config

import (
	"strings"
	"testing"
	"time"
)

// A4: plugins.integrations decodes the example of the decision; an unknown key is a load error (strict); a secret
// value under the profile is refused like anywhere else in webkit.yaml.
func TestA4_Integrations(t *testing.T) {
	c := writeCfg(t, `plugins:
  max_db_pool: 4
  integrations:
    company_erp:
      hosts:
        - host: erp.company.internal
          ports: [443]
      allow_private: true
      allowed_cidrs:
        - 10.20.30.0/24
      auth:
        type: bearer
        secret_ref: ERP_API_TOKEN
      timeout: 10s
      max_response_mb: 10
`)
	ic, ok := c.Plugins.Integrations["company_erp"]
	if !ok || len(ic.Hosts) != 1 || ic.Hosts[0].Host != "erp.company.internal" || ic.Hosts[0].Ports[0] != 443 ||
		!ic.AllowPrivate || ic.AllowedCIDRs[0] != "10.20.30.0/24" || ic.Auth == nil || ic.Auth.SecretRef != "ERP_API_TOKEN" ||
		ic.Timeout != 10*time.Second || ic.MaxResponseMB != 10 || c.Int("plugins.max_db_pool", 8) != 4 {
		t.Fatalf("decoded %+v", c.Plugins)
	}
	if c := writeCfg(t, "app: {name: D}\n"); c.Plugins.Integrations != nil {
		t.Fatalf("absent: %+v", c.Plugins.Integrations)
	}
	if _, err := Load(writeFile(t, "plugins:\n  integrations:\n    x:\n      allow_privat: true\n")); err == nil ||
		!strings.Contains(err.Error(), "allow_privat") {
		t.Fatalf("unknown key accepted: %v", err)
	}
	if _, err := Load(writeFile(t, "plugins:\n  integrations:\n    x:\n      auth: {type: bearer, secret: abc}\n")); err == nil ||
		!strings.Contains(err.Error(), "secret") {
		t.Fatalf("inline secret accepted: %v", err)
	}
}
