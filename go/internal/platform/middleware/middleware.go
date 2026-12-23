// Package middleware implements the standard webkit HTTP middleware chain (PLT-01, SEC-02/03/04/10/11/12/20/21, OPS-02/05).
package middleware

import (
	"context"
	"encoding/base64"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	platotel "github.com/hieunyit/webkit/go/internal/platform/otel"
	"github.com/hieunyit/webkit/go/module"
)

type ctxKey int

const (
	clientIPKey ctxKey = iota
	logFieldsKey
)

// LogFields is the mutable per-request holder AccessLog puts into the context (OPS-02, §2 #19). Inner layers run
// with a derived context that the access log never sees, so they record what the log line needs here instead:
// auth.Middleware the actor (SetLogActor), the router the owning module (SetLogModule).
type LogFields struct {
	mu          sync.Mutex
	userID      string
	subjectType string
	module      string
}

// WithLogFields returns ctx carrying a fresh LogFields holder.
func WithLogFields(ctx context.Context) (context.Context, *LogFields) {
	f := &LogFields{}
	return context.WithValue(ctx, logFieldsKey, f), f
}

func logFieldsFrom(ctx context.Context) *LogFields {
	f, _ := ctx.Value(logFieldsKey).(*LogFields)
	return f
}

// SetLogActor records the authenticated subject for the access log line. No-op without a holder (jobs, tests).
func SetLogActor(ctx context.Context, subjectType string, id uuid.UUID) {
	if f := logFieldsFrom(ctx); f != nil {
		f.mu.Lock()
		f.subjectType = subjectType
		if id != uuid.Nil {
			f.userID = id.String()
		}
		f.mu.Unlock()
	}
}

// SetLogModule records the module owning the matched route for the access log line. No-op without a holder.
func SetLogModule(ctx context.Context, name string) {
	if f := logFieldsFrom(ctx); f != nil {
		f.mu.Lock()
		f.module = name
		f.mu.Unlock()
	}
}

func (f *LogFields) snapshot() (userID, subjectType, mod string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.userID, f.subjectType, f.module
}

var validReqIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Chain composes middlewares outermost-first (mws[0] runs first).
func Chain(mws ...func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		for i := len(mws) - 1; i >= 0; i-- {
			if mws[i] != nil {
				h = mws[i](h)
			}
		}
		return h
	}
}

// RequestID honours a safe client Request-Id or generates a UUIDv7, sets response header and context (PLT-01).
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := strings.TrimSpace(r.Header.Get("Request-Id"))
		if !validReqIDRe.MatchString(rid) {
			rid = uuid.Must(uuid.NewV7()).String()
		}
		w.Header().Set("Request-Id", rid)
		ctx := apierr.WithRequestID(r.Context(), rid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// ParseTrustedProxies reads server.trusted_proxies: CIDRs or bare addresses. Entries that are neither are skipped.
func ParseTrustedProxies(list []string) []netip.Prefix {
	var out []netip.Prefix
	for _, raw := range list {
		raw = strings.TrimSpace(raw)
		if p, err := netip.ParsePrefix(raw); err == nil {
			out = append(out, p)
		} else if a, err := netip.ParseAddr(raw); err == nil {
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	return out
}

// AddrIn reports whether a is in one of the prefixes. IPv4-mapped IPv6 (what a dual-stack listener reports) and IPv4 are
// the same address here, and an IPv6 zone is ignored: netip.Prefix.Contains treats both as a mismatch, which made every
// request behind such a proxy share the proxy's IP (EXTERNAL-7 #8).
func AddrIn(prefixes []netip.Prefix, a netip.Addr) bool {
	a = plainAddr(a)
	for _, p := range prefixes {
		if p.Addr().Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
		}
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func plainAddr(a netip.Addr) netip.Addr { return a.Unmap().WithZone("") }

// ResolveClientIP honours X-Forwarded-For ONLY from trusted proxies (SEC-12). auth.Service.ClientIP uses it too, so the
// access log, rate limits, sessions and audit agree on the address.
func ResolveClientIP(r *http.Request, trusted []netip.Prefix) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return host
	}
	addr = plainAddr(addr)
	if !AddrIn(trusted, addr) {
		return addr.String()
	}
	// EXT M1: a client can send its own X-Forwarded-For line before the proxy appends one, so all header lines are
	// joined (in order) and walked from the right; Header.Get would only see the client-controlled first line.
	parts := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for i := len(parts) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
		if err != nil {
			break
		}
		if a = plainAddr(a); !AddrIn(trusted, a) || i == 0 {
			return a.String()
		}
	}
	return addr.String()
}

// ClientIP attaches the SEC-12 resolved client IP to the request context.
func ClientIP(trusted []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := ResolveClientIP(r, trusted)
			ctx := context.WithValue(r.Context(), clientIPKey, ip)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ClientIPFrom returns the resolved client IP stored by ClientIP, falling back to RemoteAddr.
func ClientIPFrom(ctx context.Context) string {
	if s, ok := ctx.Value(clientIPKey).(string); ok {
		return s
	}
	return ""
}

// Recover catches panics, logs stack trace internally, and returns 500 problem+json without leaking internals (SEC-10).
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					if logger != nil {
						logger.Error("http panic recovered",
							"panic", rec,
							"request_id", apierr.RequestID(r.Context()),
							"method", r.Method,
							"path", platotel.RedactPath(r.URL.Path), // COR-13: no presigned token in the log
							"stack", string(debug.Stack()),
						)
					}
					apierr.Write(w, r, apierr.New(apierr.CodeInternal))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// AccessLog writes structured JSON access logs containing request_id, user_id, subject_type, module, route, status
// and latency (OPS-02, SEC-11). user_id/module come from the LogFields holder filled by the inner layers.
func AccessLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := &logWriter{ResponseWriter: w, status: http.StatusOK}
			ctx, fields := WithLogFields(r.Context())
			r = r.WithContext(ctx)
			next.ServeHTTP(rw, r)
			if logger == nil {
				return
			}
			route := ""
			if rc := chi.RouteContext(r.Context()); rc != nil {
				route = rc.RoutePattern()
			}
			ip := ClientIPFrom(r.Context())
			if ip == "" {
				ip = r.RemoteAddr
			}
			attrs := []any{
				"request_id", apierr.RequestID(r.Context()),
				"method", r.Method,
				"path", platotel.RedactPath(r.URL.Path), // COR-13: no presigned token in the log
				"route", route,
				"status", rw.status,
				"bytes", rw.bytes,
				"duration_ms", time.Since(start).Milliseconds(),
				"ip", ip,
			}
			uid, st, mod := fields.snapshot()
			if a, ok := module.ActorFrom(r.Context()); ok && st == "" { // actor set by an outer layer (tests)
				uid, st = a.ID.String(), a.SubjectType
			}
			if st != "" {
				attrs = append(attrs, "user_id", uid, "subject_type", st)
			}
			if mod != "" {
				attrs = append(attrs, "module", mod)
			}
			if tid := platotel.TraceID(r.Context()); tid != "" {
				attrs = append(attrs, "trace_id", tid)
			}
			switch {
			case rw.status >= 500:
				logger.Error("http request", attrs...)
			case rw.status >= 400:
				logger.Warn("http request", attrs...)
			default:
				logger.Info("http request", attrs...)
			}
		})
	}
}

type SecurityHeadersOptions struct {
	CSP            string // overrides default strict CSP if non-empty
	EnableHSTS     bool   // true for HTTPS deployments
	NoStoreDefault bool   // sets Cache-Control: no-store by default (true for API)
}

const DefaultStrictCSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'"

// SecurityHeaders applies mandatory SEC-02 and SEC-21 headers.
func SecurityHeaders(opts SecurityHeadersOptions) func(http.Handler) http.Handler {
	csp := opts.CSP
	if csp == "" {
		csp = DefaultStrictCSP
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", csp)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			h.Set("Cross-Origin-Resource-Policy", "same-origin")
			if opts.EnableHSTS || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				h.Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
			}
			if opts.NoStoreDefault {
				h.Set("Cache-Control", "no-store")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// NoCORS enforces SEC-03: never emits Access-Control-Allow-Origin, rejects cross-origin preflights and writes.
func NoCORS(baseURL string) func(http.Handler) http.Handler {
	bu, _ := url.Parse(strings.TrimRight(baseURL, "/"))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" && bu != nil && bu.Host != "" {
				if !sameOrigin(origin, bu) {
					apierr.Write(w, r, apierr.CSRFFailed())
					return
				}
			}
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				apierr.Write(w, r, apierr.CSRFFailed())
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type CSRFConfig struct {
	BaseURL     string
	Keys        *keys.Keyring // versioned HMAC keys for signing/verifying Csrf-Token
	CookieName  string        // defaults to "__Host-session"
	ExemptPaths map[string]bool
	AllowNoAuth bool // if true, requests without session cookie skip token check (Origin still checked)
}

// SignCSRFToken generates a versioned HMAC CSRF token bound to sessionID (format "<ver>.<b64sig>").
func SignCSRFToken(ring *keys.Keyring, sessionID string) (string, error) {
	ver, sig, err := ring.Sign([]byte("csrf:" + sessionID))
	if err != nil {
		return "", err
	}
	return strconv.Itoa(ver) + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// VerifyCSRFToken verifies a token generated by SignCSRFToken against any version in ring.
func VerifyCSRFToken(ring *keys.Keyring, sessionID, token string) bool {
	verStr, sigB64, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok {
		return false
	}
	ver, err := strconv.Atoi(verStr)
	if err != nil || ver <= 0 {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return false
	}
	return ring.Verify(ver, []byte("csrf:"+sessionID), sig)
}

// CSRF enforces SEC-04 on unsafe methods authenticated via session cookie: Origin check + Csrf-Token verification.
// Requests authenticated solely via Authorization: Bearer skip CSRF (spec 3.1).
func CSRF(cfg CSRFConfig) func(http.Handler) http.Handler {
	cookieName := cfg.CookieName
	if cookieName == "" {
		cookieName = "__Host-session"
	}
	bu, _ := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hasBearer := strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ")
			_, cookieErr := r.Cookie(cookieName)
			hasCookie := cookieErr == nil

			// Spec 3.1: sending both cookie and Bearer token -> 400 invalid_request (even on GET).
			if hasBearer && hasCookie {
				apierr.Write(w, r, apierr.InvalidRequest("Send either a session cookie or a Bearer token, not both"))
				return
			}
			if isSafeMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			if hasBearer {
				next.ServeHTTP(w, r)
				return
			}

			// Check Origin against app.base_url whenever present (or required if cookie present).
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if bu != nil && bu.Host != "" {
				if origin != "" && !sameOrigin(origin, bu) {
					apierr.Write(w, r, apierr.CSRFFailed())
					return
				}
				if hasCookie && origin == "" {
					apierr.Write(w, r, apierr.CSRFFailed())
					return
				}
			}

			if cfg.ExemptPaths[r.URL.Path] || cfg.ExemptPaths[strings.TrimPrefix(r.URL.Path, "/api/v1")] {
				next.ServeHTTP(w, r)
				return
			}
			if !hasCookie && cfg.AllowNoAuth {
				next.ServeHTTP(w, r)
				return
			}

			tok := strings.TrimSpace(r.Header.Get("Csrf-Token"))
			if tok == "" {
				apierr.Write(w, r, apierr.CSRFFailed())
				return
			}
			if cfg.Keys != nil {
				sessID := ""
				if a, ok := module.ActorFrom(r.Context()); ok && a.SessionID != uuid.Nil {
					sessID = a.SessionID.String()
				} else if c, err := r.Cookie(cookieName); err == nil {
					sessID = c.Value
				}
				if !VerifyCSRFToken(cfg.Keys, sessID, tok) {
					apierr.Write(w, r, apierr.CSRFFailed())
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit enforces a maximum request body size (default 1 MB, SEC-20), rejecting oversized bodies with 413.
func BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	if maxBytes <= 0 {
		maxBytes = httpx.MaxBody
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > maxBytes {
				apierr.Write(w, r, apierr.PayloadTooLarge())
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimitByContentType enforces SEC-20: 1 MB default for JSON/regular bodies and uploadMaxBytes for multipart/form-data.
func BodyLimitByContentType(jsonMaxBytes, uploadMaxBytes int64) func(http.Handler) http.Handler {
	if jsonMaxBytes <= 0 {
		jsonMaxBytes = httpx.MaxBody
	}
	if uploadMaxBytes <= 0 {
		uploadMaxBytes = 10 << 20 // 10 MB default (limits.import_max_mb)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := jsonMaxBytes
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type"))), "multipart/form-data") {
				limit = uploadMaxBytes
			}
			if r.ContentLength > limit {
				apierr.Write(w, r, apierr.PayloadTooLarge())
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}

// StandardPreAuthOptions configures the outer PLT-01 middleware chain that runs before authentication.
type StandardPreAuthOptions struct {
	ServiceName     string
	BaseURL         string
	TrustedProxies  []netip.Prefix
	Logger          *slog.Logger
	Metrics         *metrics.Collector
	SecurityHeaders SecurityHeadersOptions
	JSONMaxBytes    int64
	UploadMaxBytes  int64
	RequestTimeout  time.Duration
}

// StandardPreAuth returns the ordered PLT-01 pre-auth middlewares:
// RequestID -> ClientIP -> OTel -> Metrics -> AccessLog -> Recover -> SecurityHeaders -> NoCORS -> BodyLimit -> Timeout.
func StandardPreAuth(opts StandardPreAuthOptions) []func(http.Handler) http.Handler {
	mws := []func(http.Handler) http.Handler{
		RequestID,
		ClientIP(opts.TrustedProxies),
		platotel.Middleware(opts.ServiceName),
	}
	if opts.Metrics != nil {
		mws = append(mws, opts.Metrics.Middleware)
	}
	mws = append(mws,
		AccessLog(opts.Logger),
		Recover(opts.Logger),
		SecurityHeaders(opts.SecurityHeaders),
		NoCORS(opts.BaseURL),
		BodyLimitByContentType(opts.JSONMaxBytes, opts.UploadMaxBytes),
		Timeout(opts.RequestTimeout),
	)
	return mws
}

// Timeout applies a request context deadline (default 30s, SEC-20).
func Timeout(d time.Duration) func(http.Handler) http.Handler {
	if d <= 0 {
		d = 30 * time.Second
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Maintenance blocks unsafe API writes with 503 unavailable when active, while allowing super admins (OPS-05). The
// problem carries is_maintenance: true, which tells it apart from the 503s of a busy or timed-out dependency. Dataset
// queries are POST requests that only read, so they keep working like every other read. The sign-in steps of
// MaintenanceAuthExempt pass too (COR-03): without them a super admin with no session could never sign in to turn
// maintenance off.
func Maintenance(active func(ctx context.Context) bool, retryAfterSeconds int) func(http.Handler) http.Handler {
	if retryAfterSeconds <= 0 {
		retryAfterSeconds = 60
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) || isDatasetQuery(r) || MaintenanceAuthExempt(r) || active == nil || !active(r.Context()) {
				next.ServeHTTP(w, r)
				return
			}
			if a, ok := module.ActorFrom(r.Context()); ok && a.Super {
				next.ServeHTTP(w, r)
				return
			}
			apierr.Write(w, r, apierr.Unavailable(retryAfterSeconds).With("is_maintenance", true))
		})
	}
}

// MaintenanceAuthExempt reports whether r is one of the sign-in and sign-out steps that stay open during maintenance
// (COR-03, owner default COR-Q3): sign in (POST /auth/sessions), the second factor of that sign-in (verify, first
// enrollment and confirmation, passkey challenge) and sign out (DELETE /auth/sessions/current, the IdP back-channel
// logout). The list is exact method + path, nothing else under /auth: password reset, invitation and email-change
// links, reauthentication and the machine enrollment and renewal exchanges stay blocked, and so does every write a
// signed-in user who is not a super admin makes afterwards. Each step still enforces its own checks (Origin, CSRF,
// session state, throttling); this only lifts the maintenance block. Who may sign in is decided by the auth service
// once the credentials are proven (auth.Service.MaintenanceDenied): super admins only.
//
// The match runs on the escaped path, case-sensitive: an encoded or differently cased spelling of an allowed path is
// not exempt (fail closed), whatever the router later makes of it.
func MaintenanceAuthExempt(r *http.Request) bool {
	p, ok := strings.CutPrefix(r.URL.EscapedPath(), "/api/v1/auth/")
	if !ok {
		return false
	}
	switch r.Method {
	case http.MethodPost:
		switch p {
		case "sessions", "sessions/current:verifyMfa", "sessions/current:enrollMfa", "sessions/current:confirmMfa", "sessions/current:webauthnChallenge":
			return true
		}
		// /auth/sso/{provider_id}/backchannel-logout: the IdP ends sessions; blocking it would keep them alive.
		id, ok := strings.CutPrefix(p, "sso/")
		if ok {
			id, ok = strings.CutSuffix(id, "/backchannel-logout")
		}
		return ok && isProviderID(id)
	case http.MethodDelete:
		return p == "sessions/current"
	}
	return false
}

// isProviderID: one path segment of letters, digits, '.', '_' or '-' (no escapes), and not "." or "..".
func isProviderID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	for _, c := range id {
		if !providerIDRune(c) {
			return false
		}
	}
	return true
}

// providerIDRune reports whether c may appear in an SSO provider id: [A-Za-z0-9._-].
func providerIDRune(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-'
}

func isDatasetQuery(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v1/datasets/") && strings.HasSuffix(r.URL.Path, ":query")
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func sameOrigin(origin string, base *url.URL) bool {
	ou, err := url.Parse(origin)
	return err == nil && strings.EqualFold(ou.Scheme, base.Scheme) && strings.EqualFold(ou.Host, base.Host)
}

type logWriter struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (l *logWriter) WriteHeader(code int) {
	if !l.wroteHeader {
		l.status = code
		l.wroteHeader = true
	}
	l.ResponseWriter.WriteHeader(code)
}

func (l *logWriter) Write(p []byte) (int, error) {
	if !l.wroteHeader {
		l.wroteHeader = true
	}
	n, err := l.ResponseWriter.Write(p)
	l.bytes += n
	return n, err
}

func (l *logWriter) Unwrap() http.ResponseWriter { return l.ResponseWriter }
