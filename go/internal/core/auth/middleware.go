package auth

import (
	"context"
	"errors"
	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/module"
)

type ctxKey int

const (
	sessionKey ctxKey = iota
	tokenKey
	requestKey
)

type requestInfo struct {
	method, path string
	human        *humanAuditLog
	ctx          context.Context // cancelled when the request ends: a proof is never issued after it
}

// SessionFrom returns the cookie session (any state, incl. pending) the middleware resolved.
func SessionFrom(ctx context.Context) (*Session, bool) {
	s, ok := ctx.Value(sessionKey).(*Session)
	return s, ok
}

// TokenFrom returns the API token info when the request authenticated with a Bearer token. Authz implementations
// (A3) MUST intersect their result with TokenInfo.Permissions/Scope: effective = token perms ∩ owner's current perms.
// WithToken returns ctx carrying t as the authenticating token. Background jobs use it to re-apply the restrictions
// of the token that created the work (SECREV L6).
func WithToken(ctx context.Context, t *TokenInfo) context.Context {
	return context.WithValue(ctx, tokenKey, t)
}

func TokenFrom(ctx context.Context) (*TokenInfo, bool) {
	t, ok := ctx.Value(tokenKey).(*TokenInfo)
	return t, ok
}

func requestFrom(ctx context.Context) (requestInfo, bool) {
	r, ok := ctx.Value(requestKey).(requestInfo)
	return r, ok
}

// IsElevated reports the elevated window of the request's session.
func (s *Service) IsElevated(ctx context.Context) bool {
	sess, ok := SessionFrom(ctx)
	return ok && sess.State == StateActive && sess.Elevated(s.now())
}

func (s *Service) RequireElevated(ctx context.Context) error {
	if !s.IsElevated(ctx) {
		return apierr.New("reauthentication_required")
	}
	return nil
}

// ClientIP honours X-Forwarded-For only from trusted proxies (SEC-12).
func (s *Service) ClientIP(r *http.Request) string {
	return middleware.ResolveClientIP(r, s.Cfg.TrustedProxies)
}

func (s *Service) Meta(r *http.Request) ReqMeta {
	return ReqMeta{IP: s.ClientIP(r), UserAgent: r.UserAgent(), RequestID: apierr.RequestID(r.Context())}
}

func apiPath(r *http.Request) string { return strings.TrimPrefix(r.URL.Path, "/api/v1") }

func isUnsafe(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// csrfExempt: public pre-session steps that cannot hold a session-bound token yet (AUTH-08: the Origin header is
// mandatory and must match app.base_url for them, and for every other unsafe request without a bearer token).
func csrfExempt(p string) bool {
	switch p {
	case "/auth/sessions", "/auth/password-reset-requests", "/auth/password-resets", "/auth/invitation-acceptances", "/auth/email-change-confirmations":
		return true
	}
	return false
}

func machineEndpoint(p string) bool {
	return strings.HasPrefix(p, "/scim/") || (strings.HasPrefix(p, "/auth/sso/") && strings.HasSuffix(p, "/backchannel-logout"))
}

// OriginOK checks the Origin header against app.base_url (no CORS, SEC-03). A missing Origin is accepted only if
// the caller opts in (non-browser clients without cookies).
func (s *Service) OriginOK(r *http.Request, allowMissing bool) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return allowMissing
	}
	ou, err1 := url.Parse(o)
	bu, err2 := url.Parse(s.Cfg.BaseURL)
	return err1 == nil && err2 == nil && ou.Scheme == bu.Scheme && strings.EqualFold(ou.Host, bu.Host)
}

// Middleware authenticates each request: Bearer token or session cookie (both -> 400), CSRF + Origin for cookie writes,
// and puts module.Actor in the context for active sessions/valid tokens. Anonymous requests pass through; the route
// guard answers 401 for non-public routes. Put it after request-id/logging in the chain.
func (s *Service) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := apiPath(r)
		if machineEndpoint(p) || p == enrollPath || p == renewPath {
			next.ServeHTTP(w, r)
			return
		}
		ctx := module.WithRequestMemo(r.Context()) // per-request authz memo (PERF G6b); never shared across requests
		authz := r.Header.Get("Authorization")
		ck, err := r.Cookie(s.Cfg.CookieName)
		if err != nil {
			ck = nil // http.ErrNoCookie: the request carries no session
		}
		meta := s.Meta(r)
		var ticket *machineTicket
		switch {
		case authz != "" && ck != nil:
			apierr.Write(w, r, apierr.InvalidRequest("Send either a session cookie or an API token, not both"))
			return
		case authz != "":
			scheme, tok, ok := strings.Cut(authz, " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") {
				apierr.Write(w, r, apierr.Unauthenticated())
				return
			}
			if strings.HasPrefix(tok, machinePrefix) {
				proof, err := s.authenticateMachine(r, tok)
				if err != nil {
					apierr.Write(w, r, apierr.Unauthenticated())
					return
				}
				proof.meta = meta
				ticket = proof.ticket
				ctx = context.WithValue(ctx, machineKey{}, proof)
				// A credential never reaches a plugin handler.
				r = r.Clone(ctx)
				r.Header.Del("Authorization")
				break
			}
			if !s.Cfg.APITokens { // AUTH-15: features.api_tokens=false rejects every issued Bearer token (SCIM tokens bypass this middleware)
				apierr.Write(w, r, apierr.Unauthenticated())
				return
			}
			if strings.HasPrefix(p, "/auth/") || strings.HasPrefix(p, "/me/") || (p == "/me" && r.Method != http.MethodGet) {
				apierr.Write(w, r, apierr.PermissionDenied("").WithDetail("API tokens cannot call /auth or /me"))
				return
			}
			ti, err := s.VerifyToken(ctx, strings.TrimSpace(tok))
			if err != nil {
				apierr.Write(w, r, err)
				return
			}
			ctx = context.WithValue(ctx, tokenKey, ti)
			ctx = actorctx.With(ctx, module.Actor{SubjectType: ti.OwnerType, ID: ti.OwnerID, IP: meta.IP, RequestID: meta.RequestID, Super: false})
			if ti.OwnerType == OwnerUser {
				a, _ := module.ActorFrom(ctx)
				a.Super = ti.OwnerSuper
				ctx = actorctx.With(ctx, a)
				ctx = audit.WithActorInfo(ctx, ti.OwnerName, ti.OwnerEmail) // audit needs no extra user lookup
			}
		case ck != nil:
			lookup := s.LookupSession
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(p, "/auth/") {
				lookup = s.cachedSession
			}
			sess, err := lookup(ctx, ck.Value, strings.EqualFold(r.Header.Get("Background-Request"), "true"))
			if err != nil {
				if !errors.Is(err, ErrSessionInvalid) {
					apierr.Write(w, r, apierr.Internal(err))
					return
				}
				if isUnsafe(r.Method) && !s.OriginOK(r, false) {
					apierr.Write(w, r, apierr.New("csrf_failed"))
					return
				}
				break
			}
			if isUnsafe(r.Method) {
				if !s.OriginOK(r, false) || (!csrfExempt(p) && !s.CheckCSRF(sess, r.Header.Get("Csrf-Token"))) {
					apierr.Write(w, r, apierr.New("csrf_failed"))
					return
				}
			}
			sess.noStepUp = !s.Cfg.StepUp
			ctx = context.WithValue(ctx, sessionKey, sess)
			if sess.principal != nil {
				defer sess.principal.flush(ctx)
			}
			if sess.State == StateActive {
				// is_super_admin, name and email come from the session lookup's JOIN (P2): no extra query, and audit
				// needs no GetUserRef per write.
				ctx = actorctx.With(ctx, module.Actor{SubjectType: "user", ID: sess.UserID, SessionID: uuidFromHash(sess.IDHash), Super: sess.userSuper, IP: meta.IP, RequestID: meta.RequestID})
				ctx = audit.WithActorInfo(ctx, sess.userName, sess.userEmail)
			}
		default:
			if isUnsafe(r.Method) && !s.OriginOK(r, false) {
				apierr.Write(w, r, apierr.New("csrf_failed"))
				return
			}
		}
		if a, ok := module.ActorFrom(ctx); ok {
			middleware.SetLogActor(ctx, a.SubjectType, a.ID) // OPS-02: the access log runs outside this ctx
		}
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		if ticket != nil {
			defer s.releaseTicket(ctx, ticket) // a ticket no plugin transaction took is deleted with the request
		}
		ctx = context.WithValue(ctx, requestKey, requestInfo{method: r.Method, path: apiPath(r), human: &humanAuditLog{}, ctx: ctx})
		// human_tx outcomes are audited after the handler: its plugin transaction is closed by then.
		defer s.flushHumanAudit(ctx)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func uuidFromHash(h []byte) uuid.UUID {
	var u uuid.UUID
	copy(u[:], h)
	return u
}

// SetCookie / ClearCookie: __Host- prefix requires Secure, Path=/, no Domain (AUTH-06).
func (s *Service) SetCookie(w http.ResponseWriter, raw string) {
	http.SetCookie(w, &http.Cookie{Name: s.Cfg.CookieName, Value: raw, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

func (s *Service) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: s.Cfg.CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}
