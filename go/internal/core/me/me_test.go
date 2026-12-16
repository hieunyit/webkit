package me

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
)

type fakeAuthz struct{ allow map[string]bool }

func (f fakeAuthz) Check(_ context.Context, p string, _ *module.ScopeRef) error {
	if f.allow[p] {
		return nil
	}
	return &module.PermissionError{Permission: p}
}
func (fakeAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{}, nil
}

type env struct {
	t    *testing.T
	pool *pgxpool.Pool
	svc  *auth.Service
	h    http.Handler
	uid  uuid.UUID
	raw  string
	sess *auth.Session
}

func setup(t *testing.T) *env {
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
	for _, p := range []string{"../../migrations/core/202612010000_init.sql", "../../migrations/core/202612010002_auth.sql", "../../migrations/core/202612010003_iam_rbac.sql", "../../migrations/core/202612111400_spec_contract_columns.sql"} {
		b, _ := os.ReadFile(p)
		s := string(b)
		s = s[strings.Index(s, "-- +goose Up")+12:]
		s = s[:strings.Index(s, "-- +goose Down")]
		if _, err := pool.Exec(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	ring, _ := auth.ParseKeyring("1:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	svc, err := auth.NewService(pool, db.Tx{Pool: pool}, auth.Config{BaseURL: "https://app.example.com", SystemName: "Webkit", TokenPrefix: "wk", APITokens: true, MFARequired: false, TOTPKeys: ring, CSRFKey: make([]byte, 32)},
		slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	if err != nil {
		t.Fatal(err)
	}
	a := auth.Component(nil)
	a.SetService(svc)
	m := Component(a)
	m.Init(ctx, module.Deps{Authz: fakeAuthz{allow: map[string]bool{"resource:read": true}}})
	e := &env{t: t, pool: pool, svc: svc}
	pool.QueryRow(ctx, `INSERT INTO core.users(email,name) VALUES('me@x.vn','Me') RETURNING id`).Scan(&e.uid)
	hh, _ := auth.HashPassword("correct horse battery staple")
	pool.Exec(ctx, `INSERT INTO core.credentials(user_id,password_hash) VALUES($1,$2)`, e.uid, hh)
	e.raw, e.sess, _ = svc.Login(ctx, "me@x.vn", "correct horse battery staple", auth.ReqMeta{IP: "203.0.113.1"})
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if c, err := req.Cookie("s"); err == nil {
				if sess, err := svc.LookupSession(req.Context(), c.Value, false); err == nil {
					ctx := auth.WithSession(req.Context(), sess)
					ctx = module.WithActor(ctx, module.Actor{SubjectType: "user", ID: sess.UserID})
					req = req.WithContext(ctx)
				}
			}
			next.ServeHTTP(w, req)
		})
	})
	rt := &router{r: r}
	m.Routes(rt)
	e.h = contract.Middleware(t)(r)
	return e
}

type router struct{ r chi.Router }

func (x *router) Handle(method, path string, h http.Handler, _ ...module.RouteOption) {
	x.r.Method(method, "/api/v1/me"+path, h)
}
func (x *router) GET(p string, h http.HandlerFunc, o ...module.RouteOption) {
	x.Handle("GET", p, h, o...)
}
func (x *router) POST(p string, h http.HandlerFunc, o ...module.RouteOption) {
	x.Handle("POST", p, h, o...)
}
func (x *router) PUT(p string, h http.HandlerFunc, o ...module.RouteOption) {
	x.Handle("PUT", p, h, o...)
}
func (x *router) PATCH(p string, h http.HandlerFunc, o ...module.RouteOption) {
	x.Handle("PATCH", p, h, o...)
}
func (x *router) DELETE(p string, h http.HandlerFunc, o ...module.RouteOption) {
	x.Handle("DELETE", p, h, o...)
}
func (x *router) Group(string) module.Router { return x }
func (x *router) Batch(p string, h http.HandlerFunc, o ...module.RouteOption) {
	x.Handle("POST", p, h, o...)
}

func (e *env) do(method, path, body string, hdr map[string]string, anon bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", bodyContentType(method))
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	if !anon {
		r.AddCookie(&http.Cookie{Name: "s", Value: e.raw})
	}
	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, r)
	return w
}

func TestME_Endpoints(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	future := time.Now().AddDate(0, 0, 30).UTC().Format(time.RFC3339)
	tooLong := time.Now().AddDate(0, 0, 100).UTC().Format(time.RFC3339)

	if w := e.do("GET", "/me", "", nil, true); w.Code != 401 {
		t.Fatalf("anonymous GET /me: %d", w.Code)
	}
	w := e.do("GET", "/me", "", nil, false)
	etag := w.Header().Get("ETag")
	if w.Code != 200 || etag != `"v1"` || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /me: %d etag=%s", w.Code, etag)
	}
	cases := []struct {
		name, method, path, body string
		hdr                      map[string]string
		want                     int
		contains                 string
	}{
		{"PATCH /me needs If-Match", "PATCH", "/me", `{"name":"New"}`, nil, 428, ""},
		{"PATCH /me stale If-Match", "PATCH", "/me", `{"name":"New"}`, map[string]string{"If-Match": `"v9"`}, 412, ""},
		{"PATCH /me bad locale", "PATCH", "/me", `{"locale":"fr"}`, map[string]string{"If-Match": etag}, 422, "not_in_enum"},
		{"PATCH /me unknown field", "PATCH", "/me", `{"is_super_admin":true}`, map[string]string{"If-Match": etag}, 422, `"unknown_field"`},
		{"PATCH /me ok", "PATCH", "/me", `{"name":"New"}`, map[string]string{"If-Match": etag}, 200, `"New"`},
		{"prefs: cannot disable security alerts", "PATCH", "/me/preferences", `{"notifications":{"security_alerts":false},"theme":"dark"}`, map[string]string{"If-Match": `"v1"`, "Content-Type": "application/merge-patch+json"}, 200, `"security_alerts":true`},
		{"email change needs elevation", "POST", "/me/email-changes", `{"new_email":"n@x.vn"}`, nil, 403, "reauthentication_required"},
		{"create MFA factor needs elevation", "POST", "/me/mfa-factors", `{"type":"totp"}`, nil, 403, "reauthentication_required"},
		{"create api token needs elevation", "POST", "/me/api-tokens", `{"name":"x","permissions":["resource:read"],"expires_at":"` + future + `"}`, nil, 403, "reauthentication_required"},
		{"regenerate recovery needs elevation", "POST", "/me/recovery-codes:regenerate", `{}`, nil, 403, "reauthentication_required"},
		{"delete own current session forbidden", "DELETE", "/me/sessions/" + auth.SessionPublicID(e.sess.IDHash).String(), "", nil, 409, "self_action_forbidden"},
		{"delete unknown session", "DELETE", "/me/sessions/" + uuid.NewString(), "", nil, 404, ""},
		{"password wrong current", "PUT", "/me/password", `{"current_password":"nope","new_password":"another-long-password-1"}`, nil, 422, "invalid_credentials"},
		{"password breached", "PUT", "/me/password", `{"current_password":"correct horse battery staple","new_password":"password12345"}`, nil, 422, ""},
		{"sessions list", "GET", "/me/sessions", "", nil, 200, `"is_current":true`},
		{"permissions list", "GET", "/me/permissions", "", nil, 200, `"permissions":[]`},
		{"permissions bad scope", "GET", "/me/permissions?scope=x", "", nil, 422, `"parameter":"scope"`},
		{"login history", "GET", "/me/login-history", "", nil, 200, `"items"`},
		{"api tokens list", "GET", "/me/api-tokens", "", nil, 200, `"items"`},
		// API-PAGE: core lists page by signed token; a forged token or bad page_size is 400 invalid_request.
		{"sessions forged page_token", "GET", "/me/sessions?page_token=forged.token", "", nil, 400, `"invalid_request"`},
		{"api-tokens forged page_token", "GET", "/me/api-tokens?page_token=forged.token", "", nil, 400, `"invalid_request"`},
		{"identities bad page_size", "GET", "/me/identities?page_size=0", "", nil, 400, `"invalid_request"`},
		{"mfa-factors bad page_size", "GET", "/me/mfa-factors?page_size=abc", "", nil, 400, `"invalid_request"`},
	}
	for _, c := range cases {
		w := e.do(c.method, c.path, c.body, c.hdr, false)
		if w.Code != c.want || !strings.Contains(w.Body.String(), c.contains) {
			t.Errorf("%s: %d %s (want %d containing %q)", c.name, w.Code, strings.TrimSpace(w.Body.String()), c.want, c.contains)
		}
	}

	// elevated: token rules (AUTH-15) and factor rules (AUTH-02/17)
	e.svc.Elevate(ctx, e.sess)
	tok := e.do("POST", "/me/api-tokens", `{"name":"ci","permissions":["resource:read"],"expires_at":"`+future+`"}`, nil, false)
	var tr struct {
		Token string `json:"token"`
		ID    string `json:"id"`
	}
	json.Unmarshal(tok.Body.Bytes(), &tr)
	if tok.Code != 201 || !strings.HasPrefix(tr.Token, "wk_") {
		t.Fatalf("create token: %d %s", tok.Code, tok.Body.String())
	}
	if w := e.do("GET", "/me/api-tokens", "", nil, false); strings.Contains(w.Body.String(), tr.Token) {
		t.Error("token value must be shown only once")
	}
	for name, body := range map[string]string{
		"exceeding the creator's permissions": `{"name":"x","permissions":["user:manage"],"expires_at":"` + future + `"}`,
		"lifetime over 90 days":               `{"name":"x","permissions":["resource:read"],"expires_at":"` + tooLong + `"}`,
	} {
		if w := e.do("POST", "/me/api-tokens", body, nil, false); w.Code != 403 && w.Code != 422 {
			t.Errorf("%s must be refused, got %d", name, w.Code)
		}
	}
	if w := e.do("DELETE", "/me/api-tokens/"+tr.ID, "", nil, false); w.Code != 204 {
		t.Errorf("revoke token: %d", w.Code)
	}
	if w := e.do("DELETE", "/me/api-tokens/"+tr.ID, "", nil, false); w.Code != 404 {
		t.Errorf("revoke twice: %d", w.Code)
	}
	var fid struct{ ID string }
	fw := e.do("POST", "/me/mfa-factors", `{"type":"totp","label":"phone"}`, nil, false)
	json.Unmarshal(fw.Body.Bytes(), &fid)
	if fw.Code != 201 || !strings.Contains(fw.Body.String(), "otpauth_uri") {
		t.Fatalf("create factor: %d %s", fw.Code, fw.Body.String())
	}
	if w := e.do("POST", "/me/mfa-factors/"+fid.ID+":confirm", `{"code":"000000"}`, nil, false); w.Code != 401 {
		t.Errorf("wrong confirm code: %d", w.Code)
	}
	if w := e.do("POST", "/me/recovery-codes:regenerate", `{}`, nil, false); w.Code != 200 || strings.Count(w.Body.String(), "-") < 10 {
		t.Errorf("regenerate: %d %s", w.Code, w.Body.String())
	}
	// revokeOthers keeps the current session
	e.svc.CreateSession(ctx, e.pool, auth.NewSession{UserID: e.uid, State: auth.StateActive}, auth.ReqMeta{})
	if w := e.do("POST", "/me/sessions:revokeOthers", `{}`, nil, false); w.Code != 200 || !strings.Contains(w.Body.String(), `"revoked_count":1`) {
		t.Errorf("revokeOthers: %d %s", w.Code, w.Body.String())
	}
	if w := e.do("GET", "/me", "", nil, false); w.Code != 200 {
		t.Error("current session must survive revokeOthers")
	}
}

func TestME_ProfileAuditKeepsBeforeAndAfter(t *testing.T) {
	changes := profileAuditChanges("Old Name", "vi", "New Name", "en")
	for field, want := range map[string][2]string{"name": {"Old Name", "New Name"}, "locale": {"vi", "en"}} {
		pair, ok := changes[field].(map[string]any)
		if !ok || pair["before"] != want[0] || pair["after"] != want[1] {
			t.Fatalf("%s audit diff = %#v, want before=%q after=%q", field, changes[field], want[0], want[1])
		}
	}
}

// bodyContentType is the media type the spec requires for a request body: merge-patch for PATCH, JSON otherwise.
func bodyContentType(method string) string {
	if method == "PATCH" {
		return "application/merge-patch+json"
	}
	return "application/json"
}
