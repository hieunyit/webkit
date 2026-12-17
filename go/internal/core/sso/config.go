// Package sso implements OIDC relying-party login (SSO-01..12), SCIM 2.0 provisioning and the admin endpoints of 8.10.
package sso

import (
	"net/netip"
	"net/url"
	"os"
	"strings"

	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/platform/config"
)

type Provider struct {
	ID            string
	Name          string
	Issuer        string
	ClientID      string
	ClientSecret  string // env WEBKIT_SSO_<ID>_CLIENT_KEY; secret for client_secret_basic/post, PEM private key for private_key_jwt
	ClientKeyID   string // optional JWK key id sent as the private_key_jwt header kid
	Scopes        []string
	GroupsClaim   string
	ClientAuth    string   // client_secret_post (default), client_secret_basic or private_key_jwt
	AllowInsecure bool     // deploy_env=dev only: http IdP endpoints are accepted (any other env requires https, loopback included)
	AcceptAMR     []string // amr values this IdP is trusted to assert for MFA (both lists empty = Config.AMRValues)
	AcceptACR     []string // acr values, same rule
	IPRanges      []string // optional CIDRs the IdP calls back-channel logout from (spec 7); empty = any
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
	DeployEnv      string // app.deploy_env, for the environment badge of the sign-in page
	AppName        string // app.name, overrides UI brand.name before login
	BrandLogo      string // brand.logo, overrides UI brand.logo before login
	BrandPrimary   string // brand.primary, overrides UI brand.primaryColor before login
	// SCIMGrantable (sso.scim_grantable_permissions) is the permission set a SCIM token acts with when feeding
	// groups (EXT2 R2-S4): SCIM may add members only to groups whose every active role binding is within it.
	SCIMGrantable []string
}

func LoadConfig(c *config.Config) Config {
	cfg := Config{
		Mode: c.String("sso.mode", "off"), Provisioning: c.String("sso.provisioning", "invite_only"),
		MFASource: c.String("sso.mfa_source", "app"), RPLogout: c.Bool("sso.rp_logout", true),
		GroupMapping: c.Feature("sso_group_mapping"), SCIM: c.Bool("features.scim", false), BaseURL: strings.TrimRight(c.App.BaseURL, "/"),
		DeployEnv:     c.App.DeployEnv,
		AppName:       c.App.Name,
		BrandLogo:     c.Brand.Logo,
		BrandPrimary:  c.Brand.Primary,
		AMRValues:     c.List("sso.mfa_amr_values", []string{"mfa", "otp", "hwk"}),
		SCIMGrantable: c.List("sso.scim_grantable_permissions", nil),
	}
	for _, d := range c.List("sso.allowed_domains", nil) {
		if d = strings.ToLower(strings.TrimSpace(d)); d != "" {
			cfg.AllowedDomains = append(cfg.AllowedDomains, d)
		}
	}
	// W1: the standard YAML form is the list sso.providers[] (spec 8.1); provider_ids + map form stays as a legacy fallback.
	for _, sp := range c.SSO.Providers {
		id := strings.TrimSpace(sp.ID)
		if id == "" {
			continue
		}
		p := Provider{ID: id, Name: sp.Name, Issuer: sp.Issuer, ClientID: sp.ClientID, ClientSecret: providerSecret(id), ClientKeyID: sp.ClientKeyID, AllowInsecure: c.App.DeployEnv == "dev",
			Scopes: sp.Scopes, GroupsClaim: sp.GroupClaim,
			ClientAuth: sp.ClientAuth, AcceptAMR: sp.AcceptAMR, AcceptACR: sp.AcceptACR, IPRanges: sp.IPRanges}
		if p.Name == "" {
			p.Name = id
		}
		if len(p.Scopes) == 0 {
			p.Scopes = []string{"openid", "profile", "email"}
		}
		if p.GroupsClaim == "" {
			p.GroupsClaim = "groups"
		}
		cfg.Providers = append(cfg.Providers, p)
	}
	for _, id := range c.List("sso.provider_ids", nil) {
		if len(c.SSO.Providers) > 0 {
			break
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		k := "sso.providers." + id + "."
		cfg.Providers = append(cfg.Providers, Provider{ID: id, Name: c.String(k+"name", id), Issuer: c.String(k+"issuer", ""), ClientAuth: c.String(k+"client_auth", "client_secret_post"), ClientKeyID: c.String(k+"client_key_id", ""), AllowInsecure: c.App.DeployEnv == "dev",
			ClientID: c.String(k+"client_id", ""), ClientSecret: providerSecret(id),
			Scopes: c.List(k+"scopes", []string{"openid", "profile", "email"}), GroupsClaim: c.String(k+"groups_claim", "groups"), IPRanges: c.List(k+"ip_ranges", nil)})
	}
	return cfg
}

func providerSecret(id string) string {
	return os.Getenv("WEBKIT_SSO_" + strings.ToUpper(strings.NewReplacer("-", "_").Replace(id)) + "_CLIENT_KEY")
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
	return middleware.AddrIn(middleware.ParseTrustedProxies(ranges), addr)
}
