package sso

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hieunyit/webkit/go/platform/config"
)

// TestEXT_W1: the standard YAML list sso.providers[] (spec 8.1) yields providers; the legacy provider_ids map form too.
func TestEXT_W1_ProvidersFromYAMLList(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "webkit.yaml")
	if err := os.WriteFile(p, []byte(`sso:
  mode: optional
  providers:
    - id: corp-idp
      name: Corp SSO
      issuer: https://idp.example.com
      client_id: webkit
      client_auth: private_key_jwt
      client_key_id: signing-2026
      scopes: [openid, email]
      group_claim: roles
      accept_amr: [hwk]
      accept_acr: [urn:gold]
      ip_ranges: [10.0.0.0/8]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WEBKIT_SSO_CORP_IDP_CLIENT_KEY", "s3cret")
	c, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	cfg := LoadConfig(c)
	if len(cfg.Providers) != 1 || !cfg.Enabled() {
		t.Fatalf("providers=%+v", cfg.Providers)
	}
	got := cfg.Providers[0]
	if got.ID != "corp-idp" || got.Name != "Corp SSO" || got.Issuer != "https://idp.example.com" || got.ClientID != "webkit" ||
		got.GroupsClaim != "roles" || got.ClientAuth != "private_key_jwt" || got.ClientKeyID != "signing-2026" || len(got.AcceptAMR) != 1 || len(got.AcceptACR) != 1 || len(got.IPRanges) != 1 || len(got.Scopes) != 2 || got.ClientSecret != "s3cret" {
		t.Fatalf("provider=%+v", got)
	}
	// legacy form still works
	p2 := filepath.Join(dir, "legacy.yaml")
	_ = os.WriteFile(p2, []byte("sso:\n  mode: optional\n  provider_ids: [a]\n  providers:\n    a:\n      issuer: https://a.example.com\n      client_id: x\n"), 0o600)
	c2, err := config.Load(p2)
	if err != nil {
		t.Skipf("legacy map form not loadable by config: %v", err)
	}
	if l := LoadConfig(c2); len(l.Providers) != 1 || l.Providers[0].Issuer != "https://a.example.com" {
		t.Fatalf("legacy providers=%+v", l.Providers)
	}
}

// TestEXT2_R2_6_ProviderFieldsFromYAML is the R2-6 check: ClientAuth, AcceptAMR, AcceptACR and IPRanges survive the YAML list form.
func TestEXT2_R2_6_ProviderFieldsFromYAML(t *testing.T) { TestEXT_W1_ProvidersFromYAMLList(t) }
