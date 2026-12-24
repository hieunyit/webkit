package sso

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/oauth2"

	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
)

var allowedAlgs = []string{oidc.RS256, oidc.ES256, oidc.PS256} // none and HS* are rejected (SSO-03)

const clockSkew = 60 * time.Second

type runtime struct {
	p          Provider
	signingKey *rsa.PrivateKey
	mu         sync.Mutex
	oidcP      *oidc.Provider
	endSess    string
	issParam   bool
}

// connect performs discovery lazily and caches it (the JWKS cache and kid-miss refetch live in go-oidc's RemoteKeySet).
func (r *runtime) connect(ctx context.Context) (*oidc.Provider, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.oidcP != nil {
		return r.oidcP, nil
	}
	// Before discovery: outside dev nothing is fetched over plain HTTP. Private addresses stay allowed (on-prem IdPs).
	if err := validateOIDCEndpoint(r.p.Issuer, r.p.AllowInsecure); err != nil {
		return nil, fmt.Errorf("OIDC issuer: %w", err)
	}
	p, err := oidc.NewProvider(ctx, r.p.Issuer)
	if err != nil {
		return nil, err
	}
	var d struct {
		EndSession string `json:"end_session_endpoint"`
		JWKS       string `json:"jwks_uri"`
		ISSParam   bool   `json:"authorization_response_iss_parameter_supported"`
	}
	if err := p.Claims(&d); err != nil {
		return nil, fmt.Errorf("OIDC discovery document: %w", err)
	}
	endpoint := p.Endpoint()
	for name, raw := range map[string]string{"authorization": endpoint.AuthURL, "token": endpoint.TokenURL, "jwks": d.JWKS} {
		if err := validateOIDCEndpoint(raw, r.p.AllowInsecure); err != nil {
			return nil, fmt.Errorf("OIDC %s endpoint: %w", name, err)
		}
	}
	r.oidcP, r.endSess, r.issParam = p, d.EndSession, d.ISSParam
	return p, nil
}

func (r *runtime) oauth(p *oidc.Provider, redirect string) *oauth2.Config {
	endpoint := p.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInParams
	secret := ""
	if r.clientAuth() == "client_secret_post" || r.clientAuth() == "client_secret_basic" {
		secret = r.p.ClientSecret
	}
	if r.clientAuth() == "client_secret_basic" {
		endpoint.AuthStyle = oauth2.AuthStyleInHeader
	}
	return &oauth2.Config{ClientID: r.p.ClientID, ClientSecret: secret, Endpoint: endpoint, RedirectURL: redirect, Scopes: r.p.Scopes}
}

func (r *runtime) clientAuth() string {
	if r.p.ClientAuth == "" {
		return "client_secret_post"
	}
	return r.p.ClientAuth
}

// exchange uses OIDC Core's configured token endpoint authentication method. For private_key_jwt,
// each exchange gets a fresh RFC 7523 client assertion with the token endpoint as audience.
func (r *runtime) exchange(ctx context.Context, p *oidc.Provider, redirect, code, verifier string) (*oauth2.Token, error) {
	cfg := r.oauth(p, redirect)
	opts := []oauth2.AuthCodeOption{oauth2.VerifierOption(verifier)}
	if r.clientAuth() == "private_key_jwt" {
		if r.signingKey == nil {
			return nil, errors.New("private_key_jwt signing key is not configured")
		}
		endpoint, err := url.Parse(p.Endpoint().TokenURL)
		if err != nil || validateOIDCEndpoint(endpoint.String(), r.p.AllowInsecure) != nil {
			return nil, errors.New("invalid OIDC token endpoint URL")
		}
		assertion, err := makeClientAssertion(r.p.ClientID, endpoint.String(), r.signingKey, r.p.ClientKeyID, time.Now())
		if err != nil {
			return nil, fmt.Errorf("sign private_key_jwt assertion: %w", err)
		}
		opts = append(opts,
			oauth2.SetAuthURLParam("client_assertion_type", "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"),
			oauth2.SetAuthURLParam("client_assertion", assertion),
		)
	}
	return cfg.Exchange(ctx, code, opts...)
}

func validateOIDCEndpoint(raw string, allowInsecure bool) error {
	u, err := url.Parse(raw)
	if err != nil || u == nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("must be an absolute http/https URL without userinfo or fragment")
	}
	if u.Scheme == "https" || allowInsecure {
		return nil
	}
	return errors.New("must use HTTPS outside deploy_env=dev")
}

func makeClientAssertion(clientID, audience string, key *rsa.PrivateKey, kid string, now time.Time) (string, error) {
	claims := jwt.MapClaims{"iss": clientID, "sub": clientID, "aud": audience, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix(), "jti": uuid.NewString()}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	if kid != "" {
		token.Header["kid"] = kid
	}
	return token.SignedString(key)
}

func (r *runtime) verifier(p *oidc.Provider, now func() time.Time) *oidc.IDTokenVerifier {
	return p.Verifier(&oidc.Config{ClientID: r.p.ClientID, SupportedSigningAlgs: allowedAlgs, Now: now})
}

func validateIDTokenSigningAlgs(advertised []string) error {
	if len(advertised) == 0 { // OIDC Core default when the metadata claim is omitted.
		advertised = []string{oidc.RS256}
	}
	if !slices.ContainsFunc(advertised, func(alg string) bool { return slices.Contains(allowedAlgs, alg) }) {
		return errors.New("provider advertises no supported ID token signing algorithm")
	}
	return nil
}

// Claims is what we read from the ID token.
type Claims struct {
	Issuer        string          `json:"iss"`
	Subject       string          `json:"sub"`
	Email         string          `json:"email"`
	EmailVerified bool            `json:"email_verified"`
	Name          string          `json:"name"`
	Nonce         string          `json:"nonce"`
	Azp           string          `json:"azp"`
	Sid           string          `json:"sid"`
	Acr           string          `json:"acr"`
	Amr           []string        `json:"amr"`
	IssuedAt      int64           `json:"iat"`
	Raw           json.RawMessage `json:"-"`
}

// groups reads the groups claim. A claim that is not a list of strings grants no group at all: the part of it that
// happened to decode is not used.
func (c Claims) groups(ctx context.Context, claim string) []string {
	var m map[string]json.RawMessage
	if json.Unmarshal(c.Raw, &m) != nil {
		return nil
	}
	raw, ok := m[claim]
	if !ok {
		return nil
	}
	var g []string
	if err := json.Unmarshal(raw, &g); err != nil {
		besteffort.Do(ctx, besteffort.OpStoredDecode, err, "kind", "sso.groups_claim")
		return nil
	}
	return g
}

// CheckClaims enforces what go-oidc does not: nonce, azp for multi-audience tokens, iat within 60 s skew (SSO-03).
func CheckClaims(c Claims, audiences []string, clientID, wantNonce string, now time.Time) error {
	if c.Subject == "" {
		return errors.New("missing sub")
	}
	if c.Nonce == "" || c.Nonce != wantNonce {
		return errors.New("nonce mismatch")
	}
	if len(audiences) > 1 && c.Azp != clientID {
		return errors.New("azp mismatch")
	}
	if c.Azp != "" && c.Azp != clientID {
		return errors.New("azp mismatch")
	}
	if c.IssuedAt == 0 {
		return errors.New("missing iat")
	}
	if d := time.Unix(c.IssuedAt, 0).Sub(now); d > clockSkew {
		return fmt.Errorf("iat in the future by %s", d)
	}
	return nil
}

// MFASatisfiedByIdP: with sso.mfa_source=idp, amr or acr must contain an accepted value (SSO-07).
func MFASatisfiedByIdP(c Claims, accepted []string) bool {
	for _, a := range accepted {
		if a == c.Acr {
			return true
		}
		for _, x := range c.Amr {
			if x == a {
				return true
			}
		}
	}
	return false
}

// mfaSatisfied applies the lists of the provider that signed the token: what one IdP is trusted to assert says nothing
// about another. accept_amr / accept_acr, when either is set, replace the global sso.mfa_amr_values (EXTERNAL-7 #9).
func (c Config) mfaSatisfied(p Provider, cl Claims) bool {
	if len(p.AcceptAMR) == 0 && len(p.AcceptACR) == 0 {
		return MFASatisfiedByIdP(cl, c.AMRValues)
	}
	return slices.Contains(p.AcceptACR, cl.Acr) || slices.ContainsFunc(cl.Amr, func(a string) bool { return slices.Contains(p.AcceptAMR, a) })
}
