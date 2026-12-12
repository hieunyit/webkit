package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/hieunyit/webkit/go/module"
)

func TestAUTH03_Argon2idParamsAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("params not embedded: %s", h)
	}
	h2, _ := HashPassword("correct horse battery staple")
	if h == h2 {
		t.Fatal("salt must differ")
	}
	cases := []struct {
		name, pw string
		hash     string
		want     bool
	}{
		{"ok", "correct horse battery staple", h, true},
		{"wrong", "correct horse battery stapl", h, false},
		{"unicode normalised", "ｃorrect horse battery staple", h, true}, // fullwidth c -> NFKC
		{"garbage hash", "x", "not-a-hash", false},
		{"other algo", "x", "$argon2i$v=19$m=1,t=1,p=1$AAAA$AAAA", false},
		{"absurd memory rejected", "x", "$argon2id$v=19$m=4294967295,t=2,p=1$AAAA$AAAA", false},
	}
	for _, c := range cases {
		if got := VerifyPassword(c.pw, c.hash); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestAUTH03_PolicyTable(t *testing.T) {
	p := DefaultPolicy("Webkit")
	b := DefaultBloom()
	cases := []struct {
		name, pw, email string
		mfa             bool
		want            string
	}{
		{"8 chars ok with MFA", "xk3!9Qz#", "a@b.vn", true, ""},
		{"7 chars short with MFA", "xk3!9Qz", "a@b.vn", true, "too_short"},
		{"14 chars short without MFA", "xk3!9Qz#xk3!9Q", "a@b.vn", false, "too_short"},
		{"15 chars ok without MFA", "xk3!9Qz#xk3!9Qz", "a@b.vn", false, ""},
		{"too long", strings.Repeat("a1B", 50), "a@b.vn", true, "too_long"},
		{"64 chars allowed", strings.Repeat("aB3$", 16), "a@b.vn", true, ""},
		{"unicode counts runes", "mậtkhẩu-việt-2024", "a@b.vn", true, ""},
		{"no composition rule", "alllowercaseletters", "a@b.vn", true, ""},
		{"common password", "password123", "a@b.vn", true, "breached_password"},
		{"common password case-insens", "PassWord123", "a@b.vn", true, "breached_password"},
		{"contains own email", "x-nguyen@corp.vn-x", "nguyen@corp.vn", true, "weak_password"},
		{"system name", "webkitwebkit", "a@b.vn", true, "weak_password"},
	}
	for _, c := range cases {
		if got := p.Check(c.pw, c.email, c.mfa, b); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestAUTH03_Bloom(t *testing.T) {
	b, err := LoadBloom(strings.NewReader("alpha\nBeta\n\ngamma\n"), 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"alpha", "beta", "GAMMA"} {
		if !b.Test(w) {
			t.Errorf("%s should be present (no false negatives)", w)
		}
	}
	fp := 0
	for i := 0; i < 2000; i++ {
		if b.Test("never-added-" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + time.Duration(i).String()) {
			fp++
		}
	}
	if fp > 5 {
		t.Errorf("too many false positives: %d", fp)
	}
}

func TestAUTH04_DelayProgression(t *testing.T) {
	cases := map[int]time.Duration{0: 0, 1: 0, 2: 0, 3: time.Second, 4: 2 * time.Second, 5: 4 * time.Second, 8: 32 * time.Second, 30: 15 * time.Minute}
	for n, want := range cases {
		if got := Delay(n); got != want {
			t.Errorf("Delay(%d)=%v want %v", n, got, want)
		}
	}
	for n := 1; n < 40; n++ {
		if Delay(n+1) < Delay(n) {
			t.Fatalf("delay must not decrease at %d", n)
		}
	}
}

func TestAUTH02_TOTPMatchAndStep(t *testing.T) {
	key, err := NewTOTPKey("Webkit", "a@b.vn")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_010, 0)
	code, _ := totp.GenerateCode(key.Secret(), now)
	step, ok := MatchTOTP(key.Secret(), code, now)
	if !ok || step != now.Unix()/30 {
		t.Fatalf("current code must match step %d, got %d %v", now.Unix()/30, step, ok)
	}
	prev, _ := totp.GenerateCode(key.Secret(), now.Add(-30*time.Second))
	if s, ok := MatchTOTP(key.Secret(), prev, now); !ok || s != now.Unix()/30-1 {
		t.Error("previous step within skew must match with its own step")
	}
	old, _ := totp.GenerateCode(key.Secret(), now.Add(-120*time.Second))
	if _, ok := MatchTOTP(key.Secret(), old, now); ok {
		t.Error("code 4 steps old must fail")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := MatchTOTP(key.Secret(), bad, now); ok {
			t.Errorf("%q must fail", bad)
		}
	}
}

func TestAUTH02_KeyringSealOpen(t *testing.T) {
	k1 := base64.StdEncoding.EncodeToString(randBytes(32))
	k2 := base64.StdEncoding.EncodeToString(randBytes(32))
	ring, err := ParseKeyring("1:" + k1 + ",2:" + k2)
	if err != nil {
		t.Fatal(err)
	}
	ct, ver, _ := ring.Seal([]byte("SECRET"), []byte("aad"))
	if ver != 2 || strings.Contains(string(ct), "SECRET") {
		t.Fatal("must use newest key and not leak plaintext")
	}
	if pt, err := ring.Open(ct, ver, []byte("aad")); err != nil || string(pt) != "SECRET" {
		t.Fatal("roundtrip failed")
	}
	if _, err := ring.Open(ct, ver, []byte("other")); err == nil {
		t.Error("AAD must bind ciphertext to its factor")
	}
	if _, err := ring.Open(ct, 1, []byte("aad")); err == nil {
		t.Error("wrong key version must fail")
	}
	for _, bad := range []string{"", "x", "1:short", "0:" + k1} {
		if _, err := ParseKeyring(bad); err == nil {
			t.Errorf("keyring %q must be rejected", bad)
		}
	}
}

func testSvc() *Service {
	s := &Service{Cfg: Config{BaseURL: "https://app.example.com", CookieName: "__Host-session", TokenPrefix: "wk", CSRFKey: randBytes(32)}, Log: nil}
	return s
}

func TestAUTH08_OriginAndCSRF(t *testing.T) {
	s := testSvc()
	cases := []struct {
		name, origin string
		allowMissing bool
		want         bool
	}{
		{"same origin", "https://app.example.com", false, true},
		{"other host", "https://evil.example.com", false, false},
		{"other scheme", "http://app.example.com", false, false},
		{"suffix trick", "https://app.example.com.evil.io", false, false},
		{"null origin", "null", false, false},
		{"missing strict", "", false, false},
		{"missing allowed", "", true, true},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/api/v1/x", nil)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := s.OriginOK(r, c.allowMissing); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	sess := &Session{IDHash: sha([]byte("a"))}
	other := &Session{IDHash: sha([]byte("b"))}
	tok := s.CSRFToken(sess)
	if !s.CheckCSRF(sess, tok) || s.CheckCSRF(other, tok) || s.CheckCSRF(sess, "") || s.CheckCSRF(sess, tok+"x") {
		t.Error("csrf token must bind to the session")
	}
}

func TestAUTH08_MiddlewareRejectsBeforeDB(t *testing.T) {
	s := testSvc()
	s.Cfg.APITokens = true
	called := false
	h := s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	cases := []struct {
		name, method, path string
		hdr                map[string]string
		cookie             bool
		want               int
	}{
		{"cookie and bearer -> 400", "GET", "/api/v1/users", map[string]string{"Authorization": "Bearer wk_x"}, true, 400},
		{"bearer on /auth -> 403", "POST", "/api/v1/auth/sessions", map[string]string{"Authorization": "Bearer wk_" + strings.Repeat("a", 32)}, false, 403},
		{"bearer on /me/sessions -> 403", "GET", "/api/v1/me/sessions", map[string]string{"Authorization": "Bearer wk_" + strings.Repeat("a", 32)}, false, 403},
		{"bearer PATCH /me -> 403", "PATCH", "/api/v1/me", map[string]string{"Authorization": "Bearer wk_" + strings.Repeat("a", 32)}, false, 403},
		{"basic scheme -> 401", "GET", "/api/v1/users", map[string]string{"Authorization": "Basic abc"}, false, 401},
		{"malformed token -> 401", "GET", "/api/v1/users", map[string]string{"Authorization": "Bearer nope"}, false, 401},
		{"AUTH-08 login without Origin -> 403", "POST", "/api/v1/auth/sessions", nil, false, 403},
		{"AUTH-08 password-reset without Origin -> 403", "POST", "/api/v1/auth/password-reset-requests", nil, false, 403},
		{"AUTH-08 invitation without Origin -> 403", "POST", "/api/v1/auth/invitation-acceptances", nil, false, 403},
		{"wrong origin public POST -> 403", "POST", "/api/v1/auth/sessions", map[string]string{"Origin": "https://evil.io"}, false, 403},
	}
	for _, c := range cases {
		called = false
		r := httptest.NewRequest(c.method, c.path, nil)
		for k, v := range c.hdr {
			r.Header.Set(k, v)
		}
		if c.cookie {
			r.AddCookie(&http.Cookie{Name: "__Host-session", Value: strings.Repeat("a", 43)})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want || called {
			t.Errorf("%s: got %d (handler called=%v) want %d", c.name, w.Code, called, c.want)
		}
		if c.want == 401 && w.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s: 401 must carry WWW-Authenticate", c.name)
		}
	}
}

func TestSEC12_ClientIPTrustedProxies(t *testing.T) {
	s := testSvc()
	s.Cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct{ name, remote, xff, want string }{
		{"direct client ignores XFF", "203.0.113.9:1234", "1.2.3.4", "203.0.113.9"},
		{"trusted proxy uses XFF", "10.1.1.1:80", "198.51.100.7", "198.51.100.7"},
		{"spoofed leftmost ignored", "10.1.1.1:80", "6.6.6.6, 198.51.100.7", "198.51.100.7"},
		{"chain of proxies", "10.1.1.1:80", "198.51.100.7, 10.2.2.2", "198.51.100.7"},
		{"no XFF from proxy", "10.1.1.1:80", "", "10.1.1.1"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := s.ClientIP(r); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestAUTH15_RandAlnumAndFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		s := randAlnum(32)
		if len(s) != 32 || strings.Trim(s, alnum) != "" || seen[s] {
			t.Fatalf("bad token %q", s)
		}
		seen[s] = true
	}
}

func TestAUTH10_RecoveryNormalisation(t *testing.T) {
	for _, c := range []string{"abcde-fghjk", "ABCDE-FGHJK", " abcde fghjk ", "abcdefghjk"} {
		if normRecovery(c) != "abcdefghjk" {
			t.Errorf("%q not normalised", c)
		}
	}
}

// AUTH-03: embedded ~1M-entry Bloom filter, round-trip format, and no false negatives on sampled entries.
func TestAUTH03_EmbeddedBloom1M(t *testing.T) {
	b := DefaultBloom()
	if b.N() < 900_000 {
		t.Fatalf("embedded filter has %d entries, want ~1M", b.N())
	}
	for _, pw := range []string{"password123", "qwertyuiop", "iloveyou2", "letmein123", "football1", "baseball1", "trustno1"} {
		if !b.Test(pw) {
			t.Errorf("%q must be in the filter", pw)
		}
	}
	for _, pw := range []string{"xk3!9Qz#xk3!9Qz", "tôi-yêu-lập-trình-2026!", "correct-horse-battery-staple-zebra-9"} {
		if b.Test(pw) {
			t.Errorf("%q should not be flagged", pw)
		}
	}
	var buf bytes.Buffer
	small, _ := LoadBloom(strings.NewReader("alpha\nbeta\n"), 10)
	if _, err := small.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	rt, err := ReadBloom(buf.Bytes())
	if err != nil || !rt.Test("ALPHA") || rt.Test("zzz") || rt.N() != 2 {
		t.Fatalf("round trip: %v", err)
	}
	if _, err := ReadBloom([]byte("garbage")); err == nil {
		t.Fatal("corrupt data must fail")
	}
}

type memSettings map[string]string

func (m memSettings) Get(_ context.Context, k string) (json.RawMessage, error) {
	if v, ok := m[k]; ok {
		return json.RawMessage(v), nil
	}
	return nil, module.ErrNotFound
}
func (m memSettings) GetInto(ctx context.Context, k string, into any) error {
	raw, err := m.Get(ctx, k)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}

// AUTH-03 / SET-02: core.password_policy (System page) is read by auth.
func TestAUTH03_PolicyFromSystemSetting(t *testing.T) {
	ctx := context.Background()
	s, _ := NewService(nil, nil, Config{SystemName: "Webkit"}, nil)
	s.Settings = memSettings{"core.password_policy": `{"min_length":20,"check_breached":false}`}
	if err := s.checkPasswordFor(ctx, "/new_password", "a@b.vn", "xk3!9Qz#xk3!9Qz", false); err == nil {
		t.Fatal("min_length 20 must reject a 15-char password without MFA")
	}
	if err := s.checkPasswordFor(ctx, "/new_password", "a@b.vn", "xk3!9Qz#xk3!9Qz!9Qzw", false); err != nil {
		t.Fatalf("20 chars ok: %v", err)
	}
	if err := s.checkPasswordFor(ctx, "/new_password", "a@b.vn", "password123", true); err != nil {
		t.Fatalf("check_breached=false must skip the common-password filter: %v", err)
	}
	s.Settings = memSettings{"core.password_policy": `{"min_length":12,"check_breached":true}`}
	if err := s.checkPasswordFor(ctx, "/new_password", "a@b.vn", "password123", true); err == nil {
		t.Fatal("breached password must be rejected when check_breached=true")
	}
	if err := s.checkPasswordFor(ctx, "/new_password", "a@b.vn", "xk3!9Qz#xk3!", false); err != nil {
		t.Fatalf("min_length 12 without MFA ok: %v", err)
	}
}

// SET-02 + policies.*: session timeouts and mfa_required come from yaml initial values and the core.session setting.
func TestCFG81_SessionPolicyPriority(t *testing.T) {
	ctx := context.Background()
	s, _ := NewService(nil, nil, Config{IdleTimeout: 10 * time.Minute, AbsTimeout: 2 * time.Hour, MFARequired: false}, nil)
	if s.idleTimeout(ctx) != 10*time.Minute || s.absTimeout(ctx) != 2*time.Hour || s.mfaRequired(ctx) {
		t.Fatal("yaml values must apply when there is no setting")
	}
	s.Settings = memSettings{"core.session": `{"idle_timeout_seconds":300,"absolute_timeout_seconds":3600,"mfa_required":true}`}
	if s.idleTimeout(ctx) != 5*time.Minute || s.absTimeout(ctx) != time.Hour || !s.mfaRequired(ctx) {
		t.Fatal("core.session (System page) must win over yaml")
	}
}

// AUTH-15: policies.personal_token_max_days / sa_token_max_days bound the token lifetime.
func TestCFG81_TokenMaxDays(t *testing.T) {
	s, _ := NewService(nil, nil, Config{TokenPrefix: "wk", PersonalTokenMaxDays: 30, SATokenMaxDays: 60}, nil)
	now := time.Now()
	for _, tc := range []struct {
		owner string
		days  int
	}{{OwnerUser, 45}, {OwnerServiceAccount, 90}} {
		_, _, err := s.IssueToken(context.Background(), nil, IssueTokenParams{OwnerType: tc.owner, Name: "t", ExpiresAt: now.AddDate(0, 0, tc.days)})
		if err == nil {
			t.Fatalf("%s: %d days must exceed the yaml maximum", tc.owner, tc.days)
		}
	}
	d, _ := NewService(nil, nil, Config{TokenPrefix: "wk"}, nil)
	if d.Cfg.PersonalTokenMaxDays != 90 || d.Cfg.SATokenMaxDays != 365 {
		t.Fatalf("defaults must stay 90/365: %+v", d.Cfg)
	}
}

// EXT M1: a client-supplied X-Forwarded-For line followed by the proxy's own line must not win.
func TestEXT_M1_XFFMultipleHeaderLines(t *testing.T) {
	s := testSvc()
	s.Cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.1.1.1:80"
	r.Header.Add("X-Forwarded-For", "6.6.6.6")      // sent by the client
	r.Header.Add("X-Forwarded-For", "198.51.100.7") // appended by the trusted proxy as a separate line
	if got := s.ClientIP(r); got != "198.51.100.7" {
		t.Fatalf("got %s want 198.51.100.7", got)
	}
}

// EXT2 R2-S7: CSRF tokens minted under a previous WEBKIT_KEYS_CSRF version still verify after rotation; other keys do not.
func TestEXT2_S7_CSRFKeyRotation(t *testing.T) {
	old := testSvc()
	sess := &Session{IDHash: randBytes(32)}
	tok := old.CSRFToken(sess)
	rotated := testSvc()
	if rotated.CheckCSRF(sess, tok) {
		t.Fatal("token from an unknown key must fail")
	}
	rotated.Cfg.CSRFOldKeys = [][]byte{old.Cfg.CSRFKey}
	if !rotated.CheckCSRF(sess, tok) {
		t.Fatal("token from the previous key must verify")
	}
	if rotated.CSRFToken(sess) == tok {
		t.Fatal("new tokens must use the current key")
	}
}

// EXT2 R2-S7: the auth middleware wrapper initializes once without a data race (run with -race to see the old bug).
func TestEXT2_S7_MiddlewareInitConcurrent(t *testing.T) {
	c := Component(nil)
	h := c.Middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	c.SetService(testSvc())
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		}()
	}
	wg.Wait()
}
