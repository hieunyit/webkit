package sso

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

var allowedAlgs = []string{oidc.RS256, oidc.ES256, oidc.PS256} // none and HS* are rejected (SSO-03)

const clockSkew = 60 * time.Second

type runtime struct {
	p        Provider
	mu       sync.Mutex
	oidcP    *oidc.Provider
	endSess  string
	issParam bool
}

// connect performs discovery lazily and caches it (the JWKS cache and kid-miss refetch live in go-oidc's RemoteKeySet).
func (r *runtime) connect(ctx context.Context) (*oidc.Provider, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.oidcP != nil {
		return r.oidcP, nil
	}
	p, err := oidc.NewProvider(ctx, r.p.Issuer)
	if err != nil {
		return nil, err
	}
	var d struct {
		EndSession string `json:"end_session_endpoint"`
		ISSParam   bool   `json:"authorization_response_iss_parameter_supported"`
	}
	_ = p.Claims(&d)
	r.oidcP, r.endSess, r.issParam = p, d.EndSession, d.ISSParam
	return p, nil
}

func (r *runtime) oauth(p *oidc.Provider, redirect string) *oauth2.Config {
	return &oauth2.Config{ClientID: r.p.ClientID, ClientSecret: r.p.ClientSecret, Endpoint: p.Endpoint(), RedirectURL: redirect, Scopes: r.p.Scopes}
}

func (r *runtime) verifier(p *oidc.Provider, now func() time.Time) *oidc.IDTokenVerifier {
	return p.Verifier(&oidc.Config{ClientID: r.p.ClientID, SupportedSigningAlgs: allowedAlgs, Now: now})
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

func (c Claims) groups(claim string) []string {
	var m map[string]json.RawMessage
	if json.Unmarshal(c.Raw, &m) != nil {
		return nil
	}
	var g []string
	_ = json.Unmarshal(m[claim], &g)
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
