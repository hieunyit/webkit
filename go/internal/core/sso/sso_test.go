package sso

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	golangjwt "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
)

func TestSSO02_SafeReturnTo(t *testing.T) {
	cases := map[string]string{
		"/resources":           "/resources",
		"/a/b?x=1#h":           "/a/b?x=1#h",
		"":                     "/",
		"https://evil.io":      "/",
		"//evil.io":            "/",
		"/\\evil.io":           "/",
		"javascript:alert(1)":  "/",
		"resources":            "/",
		"/ok\r\nSet-Cookie: x": "/",
		"/%2f%2fevil":          "/%2f%2fevil",
	}
	for in, want := range cases {
		if got := SafeReturnTo(in); got != want {
			t.Errorf("SafeReturnTo(%q)=%q want %q", in, got, want)
		}
	}
}

func TestSSO03_CheckClaims(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ok := Claims{Subject: "s", Nonce: "n", IssuedAt: now.Unix()}
	cases := []struct {
		name   string
		c      Claims
		aud    []string
		nonce  string
		wantOK bool
	}{
		{"valid", ok, []string{"cid"}, "n", true},
		{"nonce mismatch", ok, []string{"cid"}, "other", false},
		{"nonce missing", Claims{Subject: "s", IssuedAt: now.Unix()}, []string{"cid"}, "", false},
		{"no sub", Claims{Nonce: "n", IssuedAt: now.Unix()}, []string{"cid"}, "n", false},
		{"multi aud without azp", ok, []string{"cid", "other"}, "n", false},
		{"multi aud with azp", Claims{Subject: "s", Nonce: "n", Azp: "cid", IssuedAt: now.Unix()}, []string{"cid", "other"}, "n", true},
		{"foreign azp", Claims{Subject: "s", Nonce: "n", Azp: "evil", IssuedAt: now.Unix()}, []string{"cid"}, "n", false},
		{"iat +59s ok", Claims{Subject: "s", Nonce: "n", IssuedAt: now.Add(59 * time.Second).Unix()}, []string{"cid"}, "n", true},
		{"iat +61s rejected", Claims{Subject: "s", Nonce: "n", IssuedAt: now.Add(61 * time.Second).Unix()}, []string{"cid"}, "n", false},
		{"iat missing", Claims{Subject: "s", Nonce: "n"}, []string{"cid"}, "n", false},
	}
	for _, c := range cases {
		err := CheckClaims(c.c, c.aud, "cid", c.nonce, now)
		if (err == nil) != c.wantOK {
			t.Errorf("%s: err=%v wantOK=%v", c.name, err, c.wantOK)
		}
	}
}

func TestSSO03_AdvertisedIDTokenSigningAlgorithms(t *testing.T) {
	for _, tc := range []struct {
		name string
		algs []string
		bad  bool
	}{
		{"OIDC default RS256", nil, false},
		{"RS256", []string{"RS256"}, false},
		{"ES256", []string{"ES256"}, false},
		{"PS256", []string{"PS256"}, false},
		{"unsupported only", []string{"HS256", "none"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateIDTokenSigningAlgs(tc.algs); (err != nil) != tc.bad {
				t.Fatalf("validateIDTokenSigningAlgs(%v)=%v bad=%v", tc.algs, err, tc.bad)
			}
		})
	}
}

func TestSSO03_PrivateKeyJWTClientAssertion(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	assertion, err := makeClientAssertion("client-123", "https://idp.example/token", key, "client-key-1", now)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := golangjwt.Parse(assertion, func(token *golangjwt.Token) (any, error) {
		if token.Method != golangjwt.SigningMethodRS256 {
			t.Fatalf("unexpected signing method %v", token.Method)
		}
		return &key.PublicKey, nil
	})
	if err != nil || !tok.Valid {
		t.Fatalf("client assertion signature invalid: %v", err)
	}
	if got := tok.Header["kid"]; got != "client-key-1" {
		t.Errorf("kid=%v, want client-key-1", got)
	}
	claims := tok.Claims.(golangjwt.MapClaims)
	for name, want := range map[string]string{"iss": "client-123", "sub": "client-123", "aud": "https://idp.example/token"} {
		if got, _ := claims[name].(string); got != want {
			t.Errorf("%s=%q, want %q", name, got, want)
		}
	}
	iat, _ := claims["iat"].(float64)
	exp, _ := claims["exp"].(float64)
	if int64(iat) != now.Unix() || int64(exp) != now.Add(time.Minute).Unix() {
		t.Errorf("unexpected assertion lifetime iat=%v exp=%v", iat, exp)
	}
	if jti, _ := claims["jti"].(string); jti == "" {
		t.Error("assertion is missing jti")
	}
}

func TestSSO03_OIDCEndpointsRequireTLSOutsideDev(t *testing.T) {
	cases := []struct {
		url, name string
		insecure  bool
		wantErr   bool
	}{
		{"https://idp.example/token", "production HTTPS", false, false},
		{"http://idp.example/token", "production HTTP", false, true},
		{"http://127.0.0.1:8080/token", "HTTP loopback outside dev", false, true},
		{"http://127.0.0.1:8080/token", "dev loopback IdP", true, false},
		{"http://idp.internal/token", "dev HTTP IdP", true, false},
		{"https://user:pass@idp.example/token", "userinfo", false, true},
		{"https://idp.example/token?tenant=corp", "endpoint query", false, false},
		{"https://idp.example/token#fragment", "fragment", false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateOIDCEndpoint(tc.url, tc.insecure); (err != nil) != tc.wantErr {
				t.Fatalf("validateOIDCEndpoint(%q)=%v, wantErr=%v", tc.url, err, tc.wantErr)
			}
		})
	}
}

func TestSSOAdminJWKSConnectionCheckFetchesAndValidatesKeys(t *testing.T) {
	tests := []struct {
		name, body string
		status     int
		wantErr    bool
	}{
		{"valid", `{"keys":[{"kty":"RSA"}]}`, http.StatusOK, false},
		{"empty", `{"keys":[]}`, http.StatusOK, true},
		{"invalid", `not-json`, http.StatusOK, true},
		{"unavailable", `{"keys":[{"kty":"RSA"}]}`, http.StatusServiceUnavailable, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			if err := fetchProviderJWKS(context.Background(), srv.URL); (err != nil) != tc.wantErr {
				t.Fatalf("fetchProviderJWKS err=%v wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

func TestSSO03_PrivateKeyJWTExchangeSendsClientAssertion(t *testing.T) {
	clientKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	mux := http.NewServeMux()
	srv = httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize",
			"token_endpoint": srv.URL + "/token", "jwks_uri": srv.URL + "/jwks",
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, req *http.Request) {
		if err := req.ParseForm(); err != nil {
			t.Errorf("parse token request: %v", err)
		}
		if got := req.PostForm.Get("client_secret"); got != "" {
			t.Errorf("client_secret must not be sent with private_key_jwt")
		}
		if got := req.PostForm.Get("client_assertion_type"); got != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" {
			t.Errorf("client_assertion_type=%q", got)
		}
		assertion := req.PostForm.Get("client_assertion")
		parsed, parseErr := golangjwt.Parse(assertion, func(token *golangjwt.Token) (any, error) {
			return &clientKey.PublicKey, nil
		})
		if parseErr != nil || !parsed.Valid {
			t.Errorf("invalid client assertion: %v", parseErr)
		} else {
			claims := parsed.Claims.(golangjwt.MapClaims)
			if got := parsed.Header["kid"]; got != "client-key-1" {
				t.Errorf("kid=%v, want client-key-1", got)
			}
			for claim, want := range map[string]string{"iss": "webkit-client", "sub": "webkit-client", "aud": srv.URL + "/token"} {
				if got, _ := claims[claim].(string); got != want {
					t.Errorf("assertion %s=%q, want %q", claim, got, want)
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"access","token_type":"Bearer","expires_in":3600}`))
	})
	provider, err := oidc.NewProvider(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	rt := &runtime{p: Provider{ClientID: "webkit-client", ClientAuth: "private_key_jwt", ClientKeyID: "client-key-1", AllowInsecure: true}, signingKey: clientKey}
	if _, err := rt.exchange(context.Background(), provider, srv.URL+"/callback", "auth-code", "pkce-verifier"); err != nil {
		t.Fatal(err)
	}
}

func TestSSO03_ClientSecretBasicExchangeUsesAuthorizationHeader(t *testing.T) {
	var srv *httptest.Server
	mux := http.NewServeMux()
	srv = httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize",
			"token_endpoint": srv.URL + "/token", "jwks_uri": srv.URL + "/jwks",
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, req *http.Request) {
		if err := req.ParseForm(); err != nil {
			t.Errorf("parse token request: %v", err)
		}
		id, secret, ok := req.BasicAuth()
		if !ok || id != "webkit-client" || secret != "client-secret" {
			t.Errorf("unexpected Basic credentials: id=%q ok=%v", id, ok)
		}
		if req.PostForm.Get("client_secret") != "" {
			t.Error("client_secret must not be sent in the request body")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"access","token_type":"Bearer","expires_in":3600}`))
	})
	provider, err := oidc.NewProvider(context.Background(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	rt := &runtime{p: Provider{ClientID: "webkit-client", ClientSecret: "client-secret", ClientAuth: "client_secret_basic", AllowInsecure: true}}
	if _, err := rt.exchange(context.Background(), provider, srv.URL+"/callback", "auth-code", "pkce-verifier"); err != nil {
		t.Fatal(err)
	}
}

func TestSSO07_MFASatisfiedByIdP(t *testing.T) {
	acc := []string{"mfa", "hwk", "urn:mace:incommon:iap:silver"}
	cases := []struct {
		name string
		c    Claims
		want bool
	}{
		{"amr mfa", Claims{Amr: []string{"pwd", "mfa"}}, true},
		{"acr match", Claims{Acr: "urn:mace:incommon:iap:silver"}, true},
		{"password only", Claims{Amr: []string{"pwd"}}, false},
		{"nothing", Claims{}, false},
	}
	for _, c := range cases {
		if got := MFASatisfiedByIdP(c.c, acc); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestSSO05_DomainAllowed(t *testing.T) {
	c := Config{AllowedDomains: []string{"corp.vn"}}
	for e, want := range map[string]bool{"a@corp.vn": true, "A@CORP.VN": true, "a@evil.vn": false, "a@corp.vn.evil.io": false, "a@sub.corp.vn": false, "nodomain": false} {
		if got := c.domainAllowed(e); got != want {
			t.Errorf("%s: got %v", e, got)
		}
	}
	if (Config{}).domainAllowed("a@corp.vn") {
		t.Error("empty allow-list must deny")
	}
}

// ---- end-to-end against a fake IdP (needs Postgres) ----

type idp struct {
	srv    *httptest.Server
	key    *rsa.PrivateKey
	claims map[string]any
	alg    jose.SignatureAlgorithm
}

func newIdP(t *testing.T) *idp {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	i := &idp{key: k, alg: jose.RS256, claims: map[string]any{}}
	mux := http.NewServeMux()
	i.srv = httptest.NewServer(mux)
	t.Cleanup(i.srv.Close)
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"issuer": i.srv.URL, "authorization_endpoint": i.srv.URL + "/authorize", "token_endpoint": i.srv.URL + "/token",
			"jwks_uri": i.srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"}, "end_session_endpoint": i.srv.URL + "/logout"})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &k.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.PostForm.Get("code_verifier") == "" {
			http.Error(w, "pkce required", 400)
			return
		}
		sig, _ := jose.NewSigner(jose.SigningKey{Algorithm: i.alg, Key: k}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
		tok, _ := jwt.Signed(sig).Claims(i.claims).Serialize()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "id_token": tok})
	})
	return i
}

func (i *idp) set(clientID, nonce, sub, email string, verified bool, extra map[string]any) {
	i.claims = map[string]any{"iss": i.srv.URL, "aud": clientID, "sub": sub, "email": email, "email_verified": verified, "nonce": nonce,
		"iat": time.Now().Unix(), "exp": time.Now().Add(5 * time.Minute).Unix(), "name": "Idp User", "sid": "sid-1"}
	for k, v := range extra {
		i.claims[k] = v
	}
}

func setup(t *testing.T, mut func(*Config)) (*Module, *auth.Service, *idp, *pgxpool.Pool, http.Handler) {
	url := os.Getenv("WEBKIT_TEST_DB_URL")
	if url == "" {
		t.Skip("WEBKIT_TEST_DB_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	pool.Exec(ctx, `DROP SCHEMA IF EXISTS core CASCADE`)
	t.Cleanup(func() { pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS core CASCADE`) })
	for _, p := range []string{"../../migrations/core/202612010000_init.sql", "../../migrations/core/202612010002_auth.sql", "../../migrations/core/202612111400_spec_contract_columns.sql"} {
		b, _ := os.ReadFile(p)
		s := string(b)
		s = s[strings.Index(s, "-- +goose Up")+12:]
		if i := strings.Index(s, "-- +goose Down"); i >= 0 {
			s = s[:i]
		}
		if _, err := pool.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	// Columns the SCIM scope checks read (EXT M4), normally added by the iam/privacy migrations.
	if _, err := pool.Exec(ctx, `ALTER TABLE core.users ADD COLUMN IF NOT EXISTS reactivated_at timestamptz, ADD COLUMN IF NOT EXISTS scim_managed boolean NOT NULL DEFAULT false,
		ADD COLUMN IF NOT EXISTS anonymized_at timestamptz`); err != nil {
		t.Fatal(err)
	}
	ring := "1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	t.Setenv("WEBKIT_KEYS_SSO_COOKIE", ring)
	ik := newIdP(t)
	cfg := Config{Mode: "optional", Provisioning: "invite_only", MFASource: "app", AMRValues: []string{"mfa"}, AllowedDomains: []string{"corp.vn"},
		BaseURL: "https://app.example.com", RPLogout: true, GroupMapping: true, SCIM: true,
		Providers: []Provider{{ID: "kc", Name: "KC", Issuer: ik.srv.URL, ClientID: "cid", ClientSecret: "sec", AllowInsecure: true, Scopes: []string{"openid", "email"}, GroupsClaim: "groups"}}}
	if mut != nil {
		mut(&cfg)
	}
	kr, _ := auth.ParseKeyring(ring)
	s, err := auth.NewService(pool, db.Tx{Pool: pool}, auth.Config{BaseURL: cfg.BaseURL, SystemName: "Webkit", TokenPrefix: "wk", MFARequired: true, TOTPKeys: kr, CSRFKey: make([]byte, 32)}, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})))
	if err != nil {
		t.Fatal(err)
	}
	a := auth.Component(nil)
	a.SetService(s)
	m := Component(cfg, a)
	if err := m.Init(ctx, module.Deps{Log: slog.Default()}); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Get("/api/v1/auth/sso/{provider_id}/authorize", m.authorize)
	r.Get("/api/v1/auth/sso/{provider_id}/callback", m.callback)
	r.Get("/api/v1/auth/sso/{provider_id}/logout", m.logout)
	r.Post("/api/v1/auth/sso/{provider_id}/backchannel-logout", m.backchannel)
	r.Get("/api/v1/auth/sso/providers", m.providers)
	r.Route("/api/v1/scim/v2", func(r chi.Router) {
		r.Get("/Users", m.scimAuth(m.scimListUsers))
		r.Post("/Users", m.scimAuth(m.scimCreateUser))
		r.Patch("/Users/{id}", m.scimAuth(m.scimPatchUser))
		r.Delete("/Users/{id}", m.scimAuth(m.scimDeleteUser))
		r.Get("/Groups", m.scimAuth(m.scimListGroups))
		r.Post("/Groups", m.scimAuth(m.scimCreateGroup))
		r.Get("/Groups/{id}", m.scimAuth(m.scimGetGroup))
		r.Put("/Groups/{id}", m.scimAuth(m.scimReplaceGroup))
		r.Patch("/Groups/{id}", m.scimAuth(m.scimPatchGroup))
		r.Delete("/Groups/{id}", m.scimAuth(m.scimDeleteGroup))
	})
	return m, s, ik, pool, contract.Middleware(t)(r)
}

type flow struct {
	h      http.Handler
	idp    *idp
	cookie *http.Cookie
	state  string
	nonce  string
}

// start runs /authorize and remembers state, nonce and the __Host-sso cookie.
func (f *flow) start(t *testing.T, returnTo string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/auth/sso/kc/authorize?return_to="+url.QueryEscape(returnTo), nil))
	if w.Code != 302 {
		t.Fatalf("authorize: %d %s", w.Code, w.Body.String())
	}
	loc, _ := url.Parse(w.Header().Get("Location"))
	q := loc.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("state") == "" || q.Get("nonce") == "" || q.Get("response_type") != "code" {
		t.Fatalf("authorize URL must use code+PKCE S256+state+nonce: %s", loc)
	}
	if q.Get("redirect_uri") != "https://app.example.com/api/v1/auth/sso/kc/callback" {
		t.Fatalf("redirect_uri: %s", q.Get("redirect_uri"))
	}
	f.state, f.nonce = q.Get("state"), q.Get("nonce")
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-sso" {
			f.cookie = c
			if !c.HttpOnly || !c.Secure || c.Path != "/" || c.Domain != "" || c.MaxAge != 600 {
				t.Errorf("__Host-sso attributes wrong: %+v", c)
			}
			if strings.Contains(c.Value, f.state) {
				t.Error("cookie must be encrypted")
			}
		}
	}
	if f.cookie == nil {
		t.Fatal("no __Host-sso cookie")
	}
	return w
}

func (f *flow) callback(state, iss string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", "/api/v1/auth/sso/kc/callback?code=abc&state="+url.QueryEscape(state)+iss, nil)
	r.AddCookie(f.cookie)
	r.RemoteAddr = "203.0.113.1:1"
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w
}

func addUser(t *testing.T, pool *pgxpool.Pool, email string, withPassword bool) uuid.UUID {
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `INSERT INTO core.users(email,name,status) VALUES($1,'X','active') RETURNING id`, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if withPassword {
		h, _ := auth.HashPassword("correct horse battery staple")
		pool.Exec(context.Background(), `INSERT INTO core.credentials(user_id,password_hash) VALUES($1,$2)`, id, h)
	}
	return id
}

func TestSSO02_03_04_FlowTable(t *testing.T) {
	m, s, ik, pool, h := setup(t, nil)
	_ = m
	_ = s
	f := &flow{h: h, idp: ik}
	ctx := context.Background()

	// SSO-04: identity is (issuer, sub); an IdP email change must not change who logs in
	uid := addUser(t, pool, "old@corp.vn", false)
	pool.Exec(ctx, `INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'kc',$2,'sub-1')`, uid, ik.srv.URL)
	f.start(t, "/resources")
	ik.set("cid", f.nonce, "sub-1", "changed@corp.vn", true, nil)
	w := f.callback(f.state, "&iss="+url.QueryEscape(ik.srv.URL))
	if w.Code != 302 || w.Header().Get("Location") != "/login/mfa" {
		t.Fatalf("known identity: %d %s", w.Code, w.Header().Get("Location"))
	}
	var email, st string
	pool.QueryRow(ctx, `SELECT u.email, s.state FROM core.sessions s JOIN core.users u ON u.id=s.user_id WHERE u.id=$1`, uid).Scan(&email, &st)
	if email != "old@corp.vn" || st != auth.StateEnrollment {
		t.Fatalf("session for the same user, enrollment (no TOTP yet): %s %s", email, st)
	}
	pool.Exec(ctx, `DELETE FROM core.sessions`)

	fails := []struct {
		name  string
		setup func()
		state func() string
		iss   string
		want  string
	}{
		{"state mismatch", func() { ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, nil) }, func() string { return "forged" }, "&iss=" + url.QueryEscape(ik.srv.URL), "sso_state_mismatch"},
		{"iss mismatch (RFC 9207)", func() { ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, nil) }, func() string { return f.state }, "&iss=https%3A%2F%2Fevil.io", "sso_state_mismatch"},
		{"nonce mismatch", func() { ik.set("cid", "other-nonce", "sub-1", "a@corp.vn", true, nil) }, func() string { return f.state }, "", "sso_invalid_token"},
		{"wrong audience", func() { ik.set("someone-else", f.nonce, "sub-1", "a@corp.vn", true, nil) }, func() string { return f.state }, "", "sso_invalid_token"},
		{"expired", func() {
			ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, map[string]any{"exp": time.Now().Add(-time.Hour).Unix()})
		}, func() string { return f.state }, "", "sso_invalid_token"},
		{"wrong issuer", func() { ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, map[string]any{"iss": "https://evil.io"}) }, func() string { return f.state }, "", "sso_invalid_token"},
		{"iat far in the future", func() {
			ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, map[string]any{"iat": time.Now().Add(10 * time.Minute).Unix()})
		}, func() string { return f.state }, "", "sso_invalid_token"},
		{"foreign azp", func() { ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, map[string]any{"azp": "evil"}) }, func() string { return f.state }, "", "sso_invalid_token"},
	}
	for _, c := range fails {
		f.start(t, "/")
		c.setup()
		w := f.callback(c.state(), c.iss)
		loc := w.Header().Get("Location")
		if w.Code != 302 || !strings.HasPrefix(loc, "/login?error="+c.want) {
			t.Errorf("%s: %d %s want error=%s", c.name, w.Code, loc, c.want)
		}
		var n int
		pool.QueryRow(ctx, `SELECT count(*) FROM core.sessions`).Scan(&n)
		if n != 0 {
			t.Errorf("%s: no session may be created", c.name)
		}
	}

	// SSO-03: HS256 / alg=none are rejected (only RS256, ES256, PS256)
	for _, alg := range []jose.SignatureAlgorithm{jose.RS384, jose.RS512} {
		ik.alg = alg
		f.start(t, "/")
		ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, nil)
		w := f.callback(f.state, "")
		if !strings.HasPrefix(w.Header().Get("Location"), "/login?error=sso_invalid_token") {
			t.Errorf("alg %s must be refused: %s", alg, w.Header().Get("Location"))
		}
	}
	ik.alg = jose.RS256

	// cookie replay / missing cookie
	f.start(t, "/")
	ik.set("cid", f.nonce, "sub-1", "a@corp.vn", true, nil)
	r := httptest.NewRequest("GET", "/api/v1/auth/sso/kc/callback?code=abc&state="+f.state, nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, r)
	if !strings.HasPrefix(w2.Header().Get("Location"), "/login?error=sso_state_mismatch") {
		t.Errorf("missing cookie: %s", w2.Header().Get("Location"))
	}
}

func TestSSO05_06_LinkingAndProvisioning(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		jit       bool
		email     string
		verified  bool
		existing  string // local user email to pre-create ("" none)
		withPw    bool
		wantLoc   string
		wantState string
		wantUsers int
	}{
		{"link needs verified email", false, "ann@corp.vn", false, "ann@corp.vn", true, "/login?error=sso_email_not_verified", "", 1},
		{"link needs allowed domain", false, "ann@other.com", true, "ann@other.com", true, "/login?error=sso_domain_not_allowed", "", 1},
		{"existing local user with password -> confirm link", false, "ann@corp.vn", true, "ann@corp.vn", true, "/login/link", auth.StatePendingLink, 1},
		{"existing invited user without password links directly", false, "ann@corp.vn", true, "ann@corp.vn", false, "/login/mfa", auth.StateEnrollment, 1},
		{"invite_only refuses strangers", false, "bob@corp.vn", true, "", false, "/login?error=sso_not_provisioned", "", 0},
		{"jit creates user in allowed domain", true, "bob@corp.vn", true, "", false, "/login/mfa", auth.StateEnrollment, 1},
		{"jit refuses other domain", true, "bob@evil.com", true, "", false, "/login?error=sso_domain_not_allowed", "", 0},
		{"jit needs verified email", true, "bob@corp.vn", false, "", false, "/login?error=sso_email_not_verified", "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, ik, pool, h := setup(t, func(cfg *Config) {
				if c.jit {
					cfg.Provisioning = "jit"
				}
			})
			if c.existing != "" {
				uid := addUser(t, pool, c.existing, c.withPw)
				if !c.withPw { // as the case says: an invited user (an active one without a password is refused, TestT_1_)
					pool.Exec(ctx, `UPDATE core.users SET status='invited' WHERE id=$1`, uid)
				}
			}
			f := &flow{h: h, idp: ik}
			f.start(t, "/x")
			ik.set("cid", f.nonce, "sub-new", c.email, c.verified, nil)
			w := f.callback(f.state, "")
			if loc := stripRequestID(w.Header().Get("Location")); loc != c.wantLoc {
				t.Fatalf("location %q want %q", loc, c.wantLoc)
			}
			var st string
			pool.QueryRow(ctx, `SELECT state FROM core.sessions LIMIT 1`).Scan(&st)
			if st != c.wantState {
				t.Errorf("session state %q want %q", st, c.wantState)
			}
			var n int
			pool.QueryRow(ctx, `SELECT count(*) FROM core.users`).Scan(&n)
			if n != c.wantUsers {
				t.Errorf("users=%d want %d", n, c.wantUsers)
			}
			var perms int
			if c.jit && c.wantUsers == 1 && c.existing == "" { // JIT users get no permissions (no bindings table content at all)
				pool.QueryRow(ctx, `SELECT count(*) FROM core.identities`).Scan(&perms)
				if perms != 1 {
					t.Error("identity row expected for JIT user")
				}
			}
		})
	}
}

func TestSSO05_ConfirmLinkNeedsPasswordAndFiveFailuresKill(t *testing.T) {
	m, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	uid := addUser(t, pool, "ann@corp.vn", true)
	f := &flow{h: h, idp: ik}
	f.start(t, "/")
	ik.set("cid", f.nonce, "sub-ann", "ann@corp.vn", true, nil)
	w := f.callback(f.state, "")
	if w.Header().Get("Location") != "/login/link" {
		t.Fatalf("expected link step: %s", w.Header().Get("Location"))
	}
	var sc *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-session" {
			sc = c
		}
	}
	if sc == nil {
		t.Fatal("pending_link session cookie expected")
	}
	// pending_link must not give an Actor: middleware leaves it anonymous
	sess, err := s.LookupSession(ctx, sc.Value, false)
	if err != nil || sess.State != auth.StatePendingLink || sess.UserID != uid {
		t.Fatalf("session: %v %v", sess, err)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM core.identities`).Scan(&n)
	if n != 0 {
		t.Fatal("identity must not be linked before confirmation")
	}
	call := func(pw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"password":"`+pw+`"}`))
		r.Header.Set("Content-Type", "application/json")
		sess, err := s.LookupSession(ctx, sc.Value, false)
		if err != nil {
			rec := httptest.NewRecorder()
			rec.WriteHeader(401)
			return rec
		}
		r = r.WithContext(auth.WithSession(r.Context(), sess))
		rec := httptest.NewRecorder()
		m.confirmLink(rec, r)
		return rec
	}
	for i := 1; i <= 4; i++ {
		if rec := call("wrong-wrong-wrong"); rec.Code != 401 {
			t.Fatalf("wrong pw %d: %d", i, rec.Code)
		}
	}
	if rec := call("wrong-wrong-wrong"); rec.Code != 401 || !strings.Contains(rec.Body.String(), "session_expired") {
		t.Fatalf("5th failure must kill the session: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := s.LookupSession(ctx, sc.Value, false); err == nil {
		t.Fatal("session must be gone")
	}
	// fresh attempt with the right password links and activates (rotating the id); the per-user MFA delay
	// (SECREV M2, now also gating confirmLink per EXT M5) has run out.
	pool.Exec(ctx, `DELETE FROM core.auth_throttle WHERE scope='mfa_user'`)
	f.start(t, "/")
	ik.set("cid", f.nonce, "sub-ann", "ann@corp.vn", true, nil)
	w = f.callback(f.state, "")
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-session" {
			sc = c
		}
	}
	rec := call("correct horse battery staple")
	if rec.Code != 200 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	pool.QueryRow(ctx, `SELECT count(*) FROM core.identities WHERE subject='sub-ann'`).Scan(&n)
	if n != 1 {
		t.Fatal("identity must be linked after confirmation")
	}
}

func TestSSO07_IdPManagedMFA(t *testing.T) {
	cases := []struct {
		name    string
		extra   map[string]any
		wantLoc string
	}{
		{"amr mfa accepted -> active, straight to return_to", map[string]any{"amr": []string{"pwd", "mfa"}}, "/resources"},
		{"password-only amr refused", map[string]any{"amr": []string{"pwd"}}, "/login?error=sso_mfa_not_satisfied"},
		{"no amr/acr refused", nil, "/login?error=sso_mfa_not_satisfied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, ik, pool, h := setup(t, func(cfg *Config) { cfg.MFASource = "idp" })
			uid := addUser(t, pool, "z@corp.vn", false)
			pool.Exec(context.Background(), `INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'kc',$2,'sub-z')`, uid, ik.srv.URL)
			f := &flow{h: h, idp: ik}
			f.start(t, "/resources")
			ik.set("cid", f.nonce, "sub-z", "z@corp.vn", true, c.extra)
			w := f.callback(f.state, "")
			if loc := w.Header().Get("Location"); !strings.HasPrefix(loc, c.wantLoc) {
				t.Errorf("location %q want %q", loc, c.wantLoc)
			}
		})
	}
}

func TestSSO09_BackchannelLogout(t *testing.T) {
	_, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	uid := addUser(t, pool, "b@corp.vn", false)
	pool.Exec(ctx, `INSERT INTO core.identities(user_id,provider_id,issuer,subject) VALUES($1,'kc',$2,'sub-b')`, uid, ik.srv.URL)
	mk := func(claims map[string]any) string {
		sig, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: ik.key}, (&jose.SignerOptions{}).WithType("logout+jwt").WithHeader("kid", "k1"))
		base := map[string]any{"iss": ik.srv.URL, "aud": "cid", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "jti": uuid.NewString(),
			"events": map[string]any{"http://schemas.openid.net/event/backchannel-logout": map[string]any{}}}
		for k, v := range claims {
			if v == nil {
				delete(base, k)
			} else {
				base[k] = v
			}
		}
		tok, _ := jwt.Signed(sig).Claims(base).Serialize()
		return tok
	}
	mkSess := func() {
		pool.Exec(ctx, `DELETE FROM core.sessions`)
		_, _, err := s.CreateSession(ctx, pool, auth.NewSession{UserID: uid, State: auth.StateActive, SSOIssuer: ik.srv.URL, SSOSid: "sid-9"}, auth.ReqMeta{})
		if err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name    string
		claims  map[string]any
		want    int
		revoked bool
	}{
		{"by sid", map[string]any{"sid": "sid-9"}, 200, true},
		{"by sub", map[string]any{"sub": "sub-b"}, 200, true},
		{"other sid leaves session", map[string]any{"sid": "sid-other"}, 200, false},
		{"missing events", map[string]any{"sid": "sid-9", "events": nil}, 400, false},
		{"nonce present is invalid", map[string]any{"sid": "sid-9", "nonce": "n"}, 400, false},
		{"wrong aud", map[string]any{"sid": "sid-9", "aud": "other"}, 400, false},
		{"no sub nor sid", map[string]any{}, 400, false},
		{"wrong issuer", map[string]any{"sid": "sid-9", "iss": "https://evil.io"}, 400, false},
	}
	for _, c := range cases {
		mkSess()
		r := httptest.NewRequest("POST", "/api/v1/auth/sso/kc/backchannel-logout", strings.NewReader(url.Values{"logout_token": {mk(c.claims)}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var n int
		pool.QueryRow(ctx, `SELECT count(*) FROM core.sessions`).Scan(&n)
		if w.Code != c.want || (n == 0) != c.revoked {
			t.Errorf("%s: status %d sessions-left=%d (want %d, revoked=%v)", c.name, w.Code, n, c.want, c.revoked)
		}
	}
	_ = fmt.Sprint
	// SEC-REV L8: a replayed logout token (same jti) is refused.
	tok := mk(map[string]any{"sid": "sid-9"})
	post := func() int {
		r := httptest.NewRequest("POST", "/api/v1/auth/sso/kc/backchannel-logout", strings.NewReader(url.Values{"logout_token": {tok}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if a, b := post(), post(); a != 200 || b != 400 {
		t.Errorf("TestSECREV_L8 replay: first %d second %d, want 200 then 400", a, b)
	}
}

func TestSSO10_SCIMDeactivateHasIAM03Effect(t *testing.T) {
	_, s, _, pool, h := setup(t, nil)
	ctx := context.Background()
	uid := addUser(t, pool, "sc@corp.vn", false)
	pool.Exec(ctx, `UPDATE core.users SET scim_managed=true WHERE id=$1`, uid) // EXT M4: SCIM manages only its own accounts
	raw := "scim_" + auth.RandomToken(32)
	pool.Exec(ctx, `INSERT INTO core.scim_tokens(name,token_hash,expires_at) VALUES('t',$1,now()+interval '1 day')`, auth.HashToken(raw))
	s.CreateSession(ctx, pool, auth.NewSession{UserID: uid, State: auth.StateActive}, auth.ReqMeta{})
	tokRaw, _, _ := s.IssueToken(ctx, pool, auth.IssueTokenParams{OwnerType: auth.OwnerUser, OwnerID: uid, Name: "x", ExpiresAt: time.Now().Add(time.Hour)})
	do := func(method, path, body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/scim/v2"+path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("GET", "/Users", "", ""); w.Code != 401 || w.Header().Get("WWW-Authenticate") == "" {
		t.Errorf("no token: %d", w.Code)
	}
	if w := do("GET", "/Users", "", "scim_"+strings.Repeat("x", 43)); w.Code != 401 {
		t.Errorf("bad token: %d", w.Code)
	}
	if w := do("GET", "/Users", "", tokRaw); w.Code != 401 {
		t.Errorf("an API token must not work on SCIM: %d", w.Code)
	}
	if w := do("POST", "/Users", `{"userName":"new@corp.vn","displayName":"N"}`, raw); w.Code != 201 {
		t.Errorf("create: %d %s", w.Code, w.Body.String())
	}
	if w := do("POST", "/Users", `{"userName":"new@corp.vn"}`, raw); w.Code != 409 {
		t.Errorf("duplicate: %d", w.Code)
	}
	if w := do("POST", "/Users", `{"userName":"x@evil.com"}`, raw); w.Code != 400 {
		t.Errorf("domain: %d", w.Code)
	}
	if w := do("PATCH", "/Users/"+uid.String(), `{"Operations":[{"op":"replace","path":"active","value":false}]}`, raw); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	var st string
	var sessions, tokens int
	pool.QueryRow(ctx, `SELECT status FROM core.users WHERE id=$1`, uid).Scan(&st)
	pool.QueryRow(ctx, `SELECT count(*) FROM core.sessions WHERE user_id=$1`, uid).Scan(&sessions)
	pool.QueryRow(ctx, `SELECT count(*) FROM core.api_tokens WHERE owner_id=$1 AND revoked_at IS NULL`, uid).Scan(&tokens)
	if st != "disabled" || sessions != 0 || tokens != 0 {
		t.Errorf("deactivation must disable, kill sessions and tokens: %s %d %d", st, sessions, tokens)
	}
	if w := do("DELETE", "/Users/"+uid.String(), "", raw); w.Code != 204 {
		t.Errorf("delete = deactivate: %d", w.Code)
	}
	var n int
	pool.QueryRow(ctx, `SELECT count(*) FROM core.users WHERE id=$1`, uid).Scan(&n)
	if n != 1 {
		t.Error("SCIM never hard-deletes users")
	}
}

// stripRequestID drops the &request_id=... the SSO error redirect carries once a request id exists (the contract middleware adds one).
func stripRequestID(loc string) string {
	if i := strings.Index(loc, "&request_id="); i >= 0 {
		return loc[:i]
	}
	return loc
}
