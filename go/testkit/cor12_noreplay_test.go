package testkit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/testkit"
)

// cor12SecretRoutes are the core /api/v1 routes outside /auth/ whose 2xx response carries a one-time secret (API token,
// SCIM token, TOTP secret, recovery codes). They must set module.NoReplayStore, and no other core route does (COR-12).
var cor12SecretRoutes = []string{
	"POST /api/v1/me/api-tokens",
	"POST /api/v1/me/mfa-factors",
	"POST /api/v1/me/recovery-codes:regenerate",
	"POST /api/v1/scim-tokens",
	"POST /api/v1/service-accounts/{service_account_id}/tokens",
}

// COR-12 end to end on the whole server: the secret routes carry NoReplayStore, the other routes keep the default, and
// creating an API token with an Idempotency-Key stores no token in core.idempotency_keys; the retry with the same key
// is refused instead of replaying the token or minting a second one. Needs Postgres.
func TestCOR12_SecretRoutesNotStored(t *testing.T) {
	base, app := startFullServer(t, nil)
	ctx := context.Background()

	var marked []string
	for _, ri := range app.Registry().Routes {
		if ri.Spec.NoReplayStore {
			marked = append(marked, ri.Method+" "+ri.Path)
		}
	}
	slices.Sort(marked)
	want := slices.Sorted(slices.Values(cor12SecretRoutes))
	if !slices.Equal(marked, want) {
		t.Fatalf("NoReplayStore routes:\n got %v\nwant %v", marked, want)
	}

	pool := app.Pool()
	_, _ = pool.Exec(ctx, `TRUNCATE core.privacy_acknowledgements, core.privacy_notices CASCADE`) // see the SQL budget test
	email := fmt.Sprintf("cor12-%s@example.com", uuid.NewString()[:8])
	hash, _ := auth.HashPassword("correct horse battery staple")
	var uid uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO core.users(email,name,status) VALUES($1,'COR12','active') RETURNING id`, email).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.credentials(user_id,password_hash) VALUES($1,$2)`, uid, hash); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id) SELECT gen_random_uuid(),'user',$1,id FROM core.roles WHERE code='owner'`, uid); err != nil {
		t.Fatal(err)
	}
	do := func(method, path string, body any, cookie, csrf, key string) (*http.Response, []byte) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, base+path, bytes.NewReader(b))
		req.Header.Set("Origin", base)
		req.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
			req.Header.Set("Csrf-Token", csrf)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp, out
	}
	resp, b := do("POST", "/api/v1/auth/sessions", map[string]string{"email": email, "password": "correct horse battery staple"}, "", "", "")
	if resp.StatusCode != 200 && resp.StatusCode != 201 {
		t.Fatalf("login: %d %s", resp.StatusCode, b)
	}
	var sess struct {
		CsrfToken string `json:"csrf_token"`
	}
	_ = json.Unmarshal(b, &sess)
	var cookie string
	for _, c := range resp.Cookies() {
		cookie = c.Name + "=" + c.Value
	}

	if resp, b = do("POST", "/api/v1/auth/sessions/current:reauthenticate", map[string]string{"password": "correct horse battery staple"},
		cookie, sess.CsrfToken, ""); resp.StatusCode >= 300 {
		t.Fatalf("reauthenticate: %d %s", resp.StatusCode, b)
	}
	for _, c := range resp.Cookies() { // the session may be rotated on elevation
		cookie = c.Name + "=" + c.Value
	}
	key := uuid.NewString()
	body := map[string]any{"name": "cor12", "permissions": []string{"audit:read"},
		"expires_at": time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)}
	resp, b = do("POST", "/api/v1/me/api-tokens", body, cookie, sess.CsrfToken, key)
	var created struct {
		Token string `json:"token"`
	}
	if resp.StatusCode != 201 || json.Unmarshal(b, &created) != nil || created.Token == "" {
		t.Fatalf("create token: %d %s", resp.StatusCode, b)
	}
	var status string
	var stored []byte
	var hdr string
	if err := pool.QueryRow(ctx, `SELECT status, response_body, coalesce(response_headers::text, '') FROM core.idempotency_keys
		WHERE key = $1 AND caller_key LIKE $2`, key, "user:"+uid.String()+"%").Scan(&status, &stored, &hdr); err != nil {
		t.Fatalf("idempotency row: %v", err)
	}
	if status != "completed" || stored != nil || strings.Contains(hdr, created.Token) || strings.Contains(hdr, "Location") {
		t.Fatalf("stored: status=%s body=%q headers=%s", status, stored, hdr)
	}
	var leaked bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.idempotency_keys
		WHERE position($1 in coalesce(convert_from(response_body, 'UTF8'), '') || coalesce(response_headers::text, '')) > 0)`,
		created.Token).Scan(&leaked); err != nil || leaked {
		t.Fatalf("token found in core.idempotency_keys (err=%v)", err)
	}

	resp, b = do("POST", "/api/v1/me/api-tokens", body, cookie, sess.CsrfToken, key)
	if resp.StatusCode != 422 || bytes.Contains(b, []byte(created.Token)) || !bytes.Contains(b, []byte("idempotency_key_reused")) {
		t.Fatalf("retry: %d %s", resp.StatusCode, b)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.api_tokens WHERE owner_id = $1`, uid).Scan(&n); err != nil || n != 1 {
		t.Fatalf("api tokens of the user: %d (err=%v)", n, err)
	}
}

type cor12KitMod struct {
	module.Base
	calls *int
}

func (cor12KitMod) Name() string { return "cor12kit" }
func (cor12KitMod) Permissions() []module.Permission {
	return []module.Permission{{Code: "cor12kit:write", Description: module.I18n{"vi": "Ghi", "en": "Write"}}}
}
func (m cor12KitMod) Routes(r module.Router) {
	h := func(w http.ResponseWriter, _ *http.Request) {
		*m.calls++
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"token":"cor12kit-secret"}`))
	}
	r.POST("/cor12kit-credentials", h, module.Require("cor12kit:write"), module.NoReplayStore())
	r.POST("/cor12kit-items", h, module.Require("cor12kit:write"))
}

// COR-12 review: testkit.NewWithDB installs Idempotency-Key per route like Serve, so a plugin route with
// module.NoReplayStore stores no response and refuses the retry, while a default route still replays.
func TestCOR12_TestkitHonoursNoReplayStore(t *testing.T) {
	calls := 0
	e := testkit.NewWithDB(t, testkit.Allow("cor12kit:write"), cor12KitMod{calls: &calls})
	ctx := context.Background()
	key := uuid.NewString()
	if r := e.Do("POST", "/api/v1/cor12kit-credentials", map[string]any{}, testkit.Header("Idempotency-Key", key)); r.Code != 201 {
		t.Fatalf("first: %d %s", r.Code, r.Body)
	}
	var body []byte
	var hdr string
	if err := e.Pool.QueryRow(ctx, `SELECT response_body, coalesce(response_headers::text, '') FROM core.idempotency_keys
		WHERE caller_key = $1 AND key = $2`, "user:"+e.Actor.String(), key).Scan(&body, &hdr); err != nil {
		t.Fatalf("idempotency row: %v", err)
	}
	if body != nil || strings.Contains(hdr, "cor12kit-secret") || strings.Contains(hdr, "Content-Type") {
		t.Fatalf("stored: body=%q headers=%s", body, hdr)
	}
	if r := e.Do("POST", "/api/v1/cor12kit-credentials", map[string]any{}, testkit.Header("Idempotency-Key", key)); r.Code != 422 ||
		r.ProblemCode() != "idempotency_key_reused" || strings.Contains(r.Body.String(), "cor12kit-secret") || calls != 1 {
		t.Fatalf("retry: %d %s (calls=%d)", r.Code, r.Body, calls)
	}
	key = uuid.NewString()
	e.Do("POST", "/api/v1/cor12kit-items", map[string]any{}, testkit.Header("Idempotency-Key", key))
	if r := e.Do("POST", "/api/v1/cor12kit-items", map[string]any{}, testkit.Header("Idempotency-Key", key)); r.Code != 201 ||
		r.Header().Get("Idempotent-Replayed") != "true" || calls != 2 {
		t.Fatalf("default route: %d %v (calls=%d)", r.Code, r.Header(), calls)
	}
}
