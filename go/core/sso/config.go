// Package sso implements OIDC relying-party login (SSO-01..12), SCIM 2.0 provisioning and the admin endpoints of 8.10.
package sso

import (
	"net/netip"
	"net/url"
	"os"
	"strings"

	"github.com/hieunyit/webkit/go/platform/config"
)

type Provider struct {
	ID           string
	Name         string
	Issuer       string
	ClientID     string
	ClientSecret string // env WEBKIT_SSO_<ID>_CLIENT_KEY; private_key_jwt is not supported (see docs/progress/A2.md)
	Scopes       []string
	GroupsClaim  string
	IPRanges     []string // optional CIDRs the IdP calls back-channel logout from (spec 7); empty = any
}

type Config struct {
	Mode           string // off | optional | enforced
	Provisioning   string // invite_only | jit
	AllowedDomains []string
	MFASource      string // app | idp
	AMRValues      []string
	RPLogout       bool
	GroupMapping   bool
	SCIM           bool
	BaseURL        string
	Providers      []Provider
}

func LoadConfig(c *config.Config) Config {
	cfg := Config{
		Mode: c.String("sso.mode", "off"), Provisioning: c.String("sso.provisioning", "invite_only"),
		MFASource: c.String("sso.mfa_source", "app"), RPLogout: c.Bool("sso.rp_logout", true),
		GroupMapping: c.Feature("sso_group_mapping"), SCIM: c.Bool("features.scim", false), BaseURL: strings.TrimRight(c.App.BaseURL, "/"),
		AMRValues: c.List("sso.mfa_amr_values", []string{"mfa", "otp", "hwk"}),
	}
	for _, d := range c.List("sso.allowed_domains", nil) {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			cfg.AllowedDomains = append(cfg.AllowedDomains, d)
		}
	}
	for _, id := range c.List("sso.provider_ids", nil) {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		k := "sso.providers." + id + "."
		cfg.Providers = append(cfg.Providers, Provider{ID: id, Name: c.String(k+"name", id), Issuer: c.String(k+"issuer", ""),
			ClientID: c.String(k+"client_id", ""), ClientSecret: os.Getenv("WEBKIT_SSO_" + strings.ToUpper(strings.NewReplacer("-", "_").Replace(id)) + "_CLIENT_KEY"),
			Scopes: c.List(k+"scopes", []string{"openid", "profile", "email"}), GroupsClaim: c.String(k+"groups_claim", "groups"), IPRanges: c.List(k+"ip_ranges", nil)})
	}
	return cfg
}

func (c Config) Enabled() bool { return c.Mode != "off" && len(c.Providers) > 0 }

func (c Config) provider(id string) *Provider {
	for i := range c.Providers {
		if c.Providers[i].ID == id {
			return &c.Providers[i]
		}
	}
	return nil
}

func (c Config) domainAllowed(email string) bool {
	_, d, ok := strings.Cut(strings.ToLower(email), "@")
	if !ok {
		return false
	}
	for _, a := range c.AllowedDomains {
		if a == d {
			return true
		}
	}
	return false
}

// SafeReturnTo accepts only an in-app relative path (SSO-02, open redirect protection).
func SafeReturnTo(s string) string {
	if s == "" || s[0] != '/' || strings.HasPrefix(s, "//") || strings.ContainsAny(s, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return s
}

// ipAllowed reports whether ip is inside one of the CIDRs (or equals a bare address). An empty list allows all.
func ipAllowed(ranges []string, ip string) bool {
	if len(ranges) == 0 {
		return true
	}
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return false
	}
	for _, r := range ranges {
		r = strings.TrimSpace(r)
		if pf, err := netip.ParsePrefix(r); err == nil && pf.Contains(addr) {
			return true
		}
		if a, err := netip.ParseAddr(r); err == nil && a == addr {
			return true
		}
	}
	return false
}
