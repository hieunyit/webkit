package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
	platlog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/module"
)

func TestPLT01_SecurityHeadersNoCORSRecoverAndRequestID(t *testing.T) {
	var logBuf bytes.Buffer
	logger := platlog.New(&logBuf, "info")

	chain := Chain(
		RequestID,
		Recover(logger),
		AccessLog(logger),
		SecurityHeaders(SecurityHeadersOptions{EnableHSTS: true, NoStoreDefault: true}),
		NoCORS("https://app.example.com"),
	)

	// Panic recovery never leaks panic message (SEC-10)
	hPanic := chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("secret internal boom")
	}))
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/boom", nil)
	r.Header.Set("Request-Id", "req_custom_123")
	hPanic.ServeHTTP(w, r)

	if w.Code != 500 || w.Header().Get("Request-Id") != "req_custom_123" {
		t.Fatalf("panic status=%d rid=%q", w.Code, w.Header().Get("Request-Id"))
	}
	if strings.Contains(w.Body.String(), "secret internal boom") {
		t.Fatal("panic message leaked in response")
	}

	// Mandatory security headers (SEC-02, SEC-03, SEC-21)
	hOK := chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	w2 := httptest.NewRecorder()
	hOK.ServeHTTP(w2, httptest.NewRequest("GET", "/api/v1/ok", nil))
	if strings.Contains(w2.Header().Get("Content-Security-Policy"), "unsafe-inline") {
		t.Fatal("CSP must not allow unsafe-inline")
	}
	for k, want := range map[string]string{
		"X-Content-Type-Options":       "nosniff",
		"Cross-Origin-Opener-Policy":   "same-origin",
		"Cross-Origin-Resource-Policy": "same-origin",
		"Cache-Control":                "no-store",
	} {
		if w2.Header().Get(k) != want {
			t.Errorf("header %s = %q, want %q", k, w2.Header().Get(k), want)
		}
	}
	if w2.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("SEC-03 forbids Access-Control-Allow-Origin")
	}

	// Cross-origin request blocked (SEC-03)
	rCross := httptest.NewRequest("POST", "/api/v1/ok", nil)
	rCross.Header.Set("Origin", "https://evil.example.com")
	wCross := httptest.NewRecorder()
	hOK.ServeHTTP(wCross, rCross)
	if wCross.Code != 403 {
		t.Fatalf("cross-origin expected 403, got %d", wCross.Code)
	}
}

func TestSEC12_ClientIPTrustedProxies(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}

	// Untrusted peer -> ignore spoofed XFF
	r1 := httptest.NewRequest("GET", "/", nil)
	r1.RemoteAddr = "203.0.113.5:1234"
	r1.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := ResolveClientIP(r1, trusted); got != "203.0.113.5" {
		t.Fatalf("untrusted peer: got %q", got)
	}

	// Trusted proxy chain -> pick first untrusted right-to-left
	r2 := httptest.NewRequest("GET", "/", nil)
	r2.RemoteAddr = "10.0.0.2:443"
	r2.Header.Set("X-Forwarded-For", "9.9.9.9, 198.51.100.7, 10.0.0.1")
	if got := ResolveClientIP(r2, trusted); got != "198.51.100.7" {
		t.Fatalf("trusted proxy: got %q", got)
	}
}

func TestSEC04_CSRFMiddleware(t *testing.T) {
	ring, err := keys.NewFromMap(map[int][]byte{1: bytes.Repeat([]byte{0x42}, 32)})
	if err != nil {
		t.Fatal(err)
	}
	h := CSRF(CSRFConfig{BaseURL: "https://app.example.com", Keys: ring})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	sessID := uuid.NewString()
	validTok, err := SignCSRFToken(ring, sessID)
	if err != nil {
		t.Fatal(err)
	}

	// Bearer token skips CSRF
	rBearer := httptest.NewRequest("POST", "/api/v1/items", nil)
	rBearer.Header.Set("Authorization", "Bearer wk_1234567890")
	wB := httptest.NewRecorder()
	h.ServeHTTP(wB, rBearer)
	if wB.Code != 200 {
		t.Fatalf("bearer expected 200, got %d", wB.Code)
	}

	// Both cookie and Bearer -> 400 invalid_request (spec 3.1)
	rBoth := httptest.NewRequest("POST", "/api/v1/items", nil)
	rBoth.Header.Set("Authorization", "Bearer wk_1234567890")
	rBoth.AddCookie(&http.Cookie{Name: "__Host-session", Value: sessID})
	wBoth := httptest.NewRecorder()
	h.ServeHTTP(wBoth, rBoth)
	if wBoth.Code != 400 {
		t.Fatalf("both expected 400, got %d", wBoth.Code)
	}

	// Both cookie and Bearer on GET -> 400 invalid_request (spec 3.1)
	rBothGet := httptest.NewRequest("GET", "/api/v1/items", nil)
	rBothGet.Header.Set("Authorization", "Bearer wk_1234567890")
	rBothGet.AddCookie(&http.Cookie{Name: "__Host-session", Value: sessID})
	wBothGet := httptest.NewRecorder()
	h.ServeHTTP(wBothGet, rBothGet)
	if wBothGet.Code != 400 {
		t.Fatalf("both on GET expected 400, got %d", wBothGet.Code)
	}

	// Cookie without Csrf-Token -> 403 csrf_failed
	rNoTok := httptest.NewRequest("POST", "/api/v1/items", nil)
	rNoTok.Header.Set("Origin", "https://app.example.com")
	rNoTok.AddCookie(&http.Cookie{Name: "__Host-session", Value: sessID})
	wNoTok := httptest.NewRecorder()
	h.ServeHTTP(wNoTok, rNoTok)
	if wNoTok.Code != 403 {
		t.Fatalf("missing csrf expected 403, got %d", wNoTok.Code)
	}

	// Valid Origin + valid signed Csrf-Token -> 200
	rOK := httptest.NewRequest("POST", "/api/v1/items", nil)
	rOK.Header.Set("Origin", "https://app.example.com")
	rOK.Header.Set("Csrf-Token", validTok)
	rOK.AddCookie(&http.Cookie{Name: "__Host-session", Value: sessID})
	wOK := httptest.NewRecorder()
	h.ServeHTTP(wOK, rOK)
	if wOK.Code != 200 {
		t.Fatalf("valid csrf expected 200, got %d (%s)", wOK.Code, wOK.Body.String())
	}
}

func TestOPS05_MaintenanceMode(t *testing.T) {
	h := Maintenance(func(context.Context) bool { return true }, 30)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// GET allowed
	wGet := httptest.NewRecorder()
	h.ServeHTTP(wGet, httptest.NewRequest("GET", "/api/v1/items", nil))
	if wGet.Code != 200 {
		t.Fatalf("GET expected 200, got %d", wGet.Code)
	}

	// Regular user write -> 503 unavailable + Retry-After
	rUser := httptest.NewRequest("POST", "/api/v1/items", nil)
	rUser = rUser.WithContext(module.WithActor(rUser.Context(), module.Actor{ID: uuid.New(), Super: false}))
	wUser := httptest.NewRecorder()
	h.ServeHTTP(wUser, rUser)
	var prob map[string]any
	_ = json.Unmarshal(wUser.Body.Bytes(), &prob)
	if wUser.Code != 503 || prob["code"] != apierr.CodeUnavailable || prob["is_maintenance"] != true || wUser.Header().Get("Retry-After") != "30" {
		t.Fatalf("regular user maintenance: %d %v", wUser.Code, prob)
	}

	// A dataset query is a read sent as POST: it keeps working; a lookalike path does not.
	for path, want := range map[string]int{"/api/v1/datasets/core.jobs:query": 200, "/api/v1/jobs:batchCancel": 503, "/api/v1/datasets/core.jobs:other": 503} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, nil).WithContext(rUser.Context()))
		if w.Code != want {
			t.Errorf("POST %s during maintenance: %d, want %d", path, w.Code, want)
		}
	}

	// Super admin write -> 200
	rSuper := httptest.NewRequest("POST", "/api/v1/items", nil)
	rSuper = rSuper.WithContext(module.WithActor(rSuper.Context(), module.Actor{ID: uuid.New(), Super: true}))
	wSuper := httptest.NewRecorder()
	h.ServeHTTP(wSuper, rSuper)
	if wSuper.Code != 200 {
		t.Fatalf("super admin expected 200, got %d", wSuper.Code)
	}
}

// COR-03: during maintenance the sign-in and sign-out steps stay open for everyone (a super admin without a session
// must be able to sign in), nothing else under /auth does, and every other write is still refused unless the actor
// is a super admin.
func TestCOR03_MaintenanceExemptsSignInOnly(t *testing.T) {
	h := Maintenance(func(context.Context) bool { return true }, 30)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	type actor int
	const (
		anonymous actor = iota
		user
		super
	)
	open := []struct{ method, path string }{
		{"POST", "/api/v1/auth/sessions"},
		{"POST", "/api/v1/auth/sessions/current:verifyMfa"},
		{"POST", "/api/v1/auth/sessions/current:enrollMfa"},
		{"POST", "/api/v1/auth/sessions/current:confirmMfa"},
		{"POST", "/api/v1/auth/sessions/current:webauthnChallenge"},
		{"DELETE", "/api/v1/auth/sessions/current"},
		{"POST", "/api/v1/auth/sso/corp/backchannel-logout"},
	}
	blocked := []struct{ method, path string }{
		{"POST", "/api/v1/auth/sessions/current:reauthenticate"},
		{"POST", "/api/v1/auth/sessions/current:confirmLink"},
		{"POST", "/api/v1/auth/password-reset-requests"},
		{"POST", "/api/v1/auth/password-resets"},
		{"POST", "/api/v1/auth/invitation-acceptances"},
		{"POST", "/api/v1/auth/email-change-confirmations"},
		{"POST", "/api/v1/auth/machine-enrollments"},
		{"POST", "/api/v1/auth/machine-renewals"},
		{"DELETE", "/api/v1/auth/sessions"},
		{"PUT", "/api/v1/auth/sessions"},
		{"PATCH", "/api/v1/auth/sessions/current"},
		{"POST", "/api/v1/auth/sessions/"},
		{"POST", "/api/v1/auth/sessions/current:verifyMfa/x"},
		{"POST", "/api/v1/auth/sso//backchannel-logout"},
		{"POST", "/api/v1/auth/sso/../backchannel-logout"},
		{"POST", "/api/v1/auth/sso/a/b/backchannel-logout"},
		{"POST", "/api/v1/auth/sso/corp/logout"},
		// encoded, differently cased or doubled spellings fail closed
		{"POST", "/api/v1/auth/%73essions"},
		{"POST", "/api/v1/auth/sessions%2F"},
		{"POST", "/api/v1/auth/sso/a%2Fb/backchannel-logout"},
		{"POST", "/api/v1/auth/sso/a%2e/backchannel-logout"},
		{"POST", "/API/V1/AUTH/SESSIONS"},
		{"POST", "/api/v1/Auth/sessions"},
		{"POST", "//api/v1/auth/sessions"},
		{"POST", "/api/v1//auth/sessions"},
		{"DELETE", "/api/v1/auth/sessions/%63urrent"},
		{"POST", "/auth/sessions"},
		{"POST", "/api/v2/auth/sessions"},
		{"POST", "/api/v1/users"},
		{"DELETE", "/api/v1/users/x"},
		{"PATCH", "/api/v1/settings"},
	}
	run := func(method, path string, a actor) int {
		r := httptest.NewRequest(method, path, nil)
		switch a {
		case user:
			r = r.WithContext(module.WithActor(r.Context(), module.Actor{ID: uuid.New()}))
		case super:
			r = r.WithContext(module.WithActor(r.Context(), module.Actor{ID: uuid.New(), Super: true}))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == 503 {
			var prob map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &prob)
			if prob["is_maintenance"] != true {
				t.Errorf("%s %s: 503 without is_maintenance: %v", method, path, prob)
			}
		}
		return w.Code
	}
	for _, c := range open {
		for _, a := range []actor{anonymous, user, super} {
			if got := run(c.method, c.path, a); got != 200 {
				t.Errorf("%s %s (actor %d) during maintenance: %d, want 200", c.method, c.path, a, got)
			}
		}
	}
	for _, c := range blocked {
		for _, a := range []actor{anonymous, user} {
			if got := run(c.method, c.path, a); got != 503 {
				t.Errorf("%s %s (actor %d) during maintenance: %d, want 503", c.method, c.path, a, got)
			}
		}
		if got := run(c.method, c.path, super); got != 200 {
			t.Errorf("%s %s (super) during maintenance: %d, want 200", c.method, c.path, got)
		}
	}
	// Maintenance off: the allowlist changes nothing.
	off := Maintenance(func(context.Context) bool { return false }, 30)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	w := httptest.NewRecorder()
	off.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/auth/password-resets", nil))
	if w.Code != 200 {
		t.Fatalf("maintenance off: %d", w.Code)
	}
}

func TestSEC20_BodyLimitByContentTypeAndStandardChain(t *testing.T) {
	h := BodyLimitByContentType(16, 64)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// JSON > 16 bytes -> 413
	rJSON := httptest.NewRequest("POST", "/api/v1/items", strings.NewReader(strings.Repeat("a", 20)))
	rJSON.Header.Set("Content-Type", "application/json")
	wJSON := httptest.NewRecorder()
	h.ServeHTTP(wJSON, rJSON)
	if wJSON.Code != 413 {
		t.Fatalf("json over limit expected 413, got %d", wJSON.Code)
	}

	// Multipart 20 bytes (<= 64 bytes upload limit) -> 200
	rUp := httptest.NewRequest("POST", "/api/v1/imports", strings.NewReader(strings.Repeat("b", 20)))
	rUp.Header.Set("Content-Type", "multipart/form-data; boundary=abc")
	wUp := httptest.NewRecorder()
	h.ServeHTTP(wUp, rUp)
	if wUp.Code != 200 {
		t.Fatalf("multipart within upload limit expected 200, got %d", wUp.Code)
	}

	// StandardPreAuth logs 500 even on panic (AccessLog wraps Recover)
	var logBuf bytes.Buffer
	logger := platlog.New(&logBuf, "info")
	std := Chain(StandardPreAuth(StandardPreAuthOptions{
		ServiceName:     "test",
		BaseURL:         "https://app.example.com",
		Logger:          logger,
		SecurityHeaders: SecurityHeadersOptions{NoStoreDefault: true},
	})...)
	wPanic := httptest.NewRecorder()
	std(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { panic("boom") })).
		ServeHTTP(wPanic, httptest.NewRequest("GET", "/api/v1/x", nil))
	if wPanic.Code != 500 || !strings.Contains(logBuf.String(), `"status":500`) {
		t.Fatalf("standard chain panic: code=%d log=%s", wPanic.Code, logBuf.String())
	}
}

// EXT M1: every X-Forwarded-For line counts; the first (client-supplied) one must not be trusted alone.
func TestEXT_M1_XFFMultipleHeaderLines(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:443"
	r.Header.Add("X-Forwarded-For", "6.6.6.6")
	r.Header.Add("X-Forwarded-For", "198.51.100.7")
	if got := ResolveClientIP(r, trusted); got != "198.51.100.7" {
		t.Fatalf("got %q", got)
	}
}

type n2Key struct{}

// TestN2_OPS02_LogFieldsHolder: inner layers fill the holder through their derived ctx; the line carries the fields.
func TestN2_OPS02_LogFieldsHolder(t *testing.T) {
	var buf bytes.Buffer
	id := uuid.New()
	h := AccessLog(platlog.New(&buf, "info"))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), n2Key{}, 1) // a derived ctx, as auth.Middleware builds
		SetLogActor(ctx, "service_account", id)
		SetLogModule(ctx, "iam")
		w.WriteHeader(200)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/v1/x", nil))
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &line); err != nil {
		t.Fatal(err)
	}
	if line["user_id"] != id.String() || line["subject_type"] != "service_account" || line["module"] != "iam" {
		t.Fatalf("line: %v", line)
	}
	SetLogActor(context.Background(), "user", id) // no holder: no-op, no panic
	SetLogModule(context.Background(), "x")
}
