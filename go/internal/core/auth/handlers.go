package auth

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/jackc/pgx/v5"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/hieunyit/webkit/go/api/coreapi"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/module"
)

// SessionView is the spec Session (api/core.openapi.yaml), generated model.
type SessionView = coreapi.Session

func (s *Service) View(r *http.Request, sess *Session) SessionView {
	v := SessionView{Id: SessionPublicID(sess.IDHash), Status: coreapi.SessionStatus(sess.State), CsrfToken: s.CSRFToken(sess),
		CreatedAt: sess.CreatedAt, ExpiresAt: sess.ExpiresAt, IdleExpiresAt: sess.LastSeenAt.Add(s.idleTimeout(r.Context()))}
	stepUp := s.Cfg.StepUp
	v.IsStepUpRequired = &stepUp
	if sess.State == StateActive {
		u, err := sess.user, error(nil)
		if u == nil {
			u, err = s.userByID(r.Context(), sess.UserID)
		}
		if err == nil {
			v.User = &coreapi.UserRef{Id: u.ID, Name: u.Name, Email: openapi_types.Email(u.Email)}
		}
	}
	if sess.ElevatedUntil != nil && sess.ElevatedUntil.After(s.now()) { // the window itself, also with policies.step_up off
		v.ElevatedUntil = sess.ElevatedUntil
	}
	if sess.State == StatePendingMFA {
		if fs, err := s.ListFactors(r.Context(), sess.UserID); err == nil {
			seen := map[string]bool{}
			types := []coreapi.SessionMfaTypes{}
			for _, f := range fs {
				if f.Confirmed && !seen[f.Type] {
					seen[f.Type] = true
					types = append(types, coreapi.SessionMfaTypes(f.Type))
				}
			}
			v.MfaTypes = &types
		}
	}
	return v
}

// CurrentSession returns the cookie session in the request context, optionally restricted to states.
func CurrentSession(r *http.Request, states ...string) (*Session, error) {
	sess, ok := SessionFrom(r.Context())
	if !ok {
		return nil, apierr.Unauthenticated()
	}
	if len(states) == 0 {
		return sess, nil
	}
	for _, st := range states {
		if sess.State == st {
			return sess, nil
		}
	}
	if sess.State == StateActive {
		return nil, apierr.New("invalid_state_transition")
	}
	return nil, apierr.New("mfa_required")
}

// Active returns the active session of the request (401 otherwise).
func Active(r *http.Request) (*Session, error) {
	sess, ok := SessionFrom(r.Context())
	if !ok || sess.State != StateActive {
		return nil, apierr.Unauthenticated()
	}
	return sess, nil
}

// Authenticated wraps a handler so it requires an authenticated Actor (session or token). Routes that need only a
// logged-in user (no permission) are registered Public() because module.Require demands a permission; this guard
// then answers 401 itself.
func Authenticated(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := module.ActorFrom(r.Context()); !ok {
			apierr.Write(w, r, apierr.Unauthenticated())
			return
		}
		h(w, r)
	}
}

// Routes: every route is Public on purpose. Login and the one-time-link flows have no session yet, and the
// /sessions/current routes serve a *partial* session (pending_mfa, mfa_enrollment_required): the middleware only
// builds an Actor for active sessions, so module.Authenticated would always answer 401. Each handler instead
// demands the exact session state (CurrentSession/Active); testkit/xpermission_test.go documents the same reason.
func (c *Module) Routes(r module.Router) {
	p := module.Public()
	a := r.Group("/auth")
	a.POST("/machine-enrollments", func(w http.ResponseWriter, r *http.Request) { c.svc.ExchangeMachine(w, r) }, p, module.TransactionalReplay())
	a.POST("/machine-renewals", func(w http.ResponseWriter, r *http.Request) { c.svc.ExchangeMachine(w, r) }, p, module.TransactionalReplay())
	a.POST("/sessions", c.login, p)
	a.POST("/sessions/current:verifyMfa", c.verifyMfa, p)
	a.POST("/sessions/current:enrollMfa", c.enrollMfa, p)
	a.POST("/sessions/current:confirmMfa", c.confirmMfa, p)
	a.POST("/sessions/current:webauthnChallenge", c.webauthnChallenge, p)
	a.POST("/sessions/current:reauthenticate", c.reauthenticate, p)
	a.GET("/sessions/current", c.current, p)
	a.DELETE("/sessions/current", c.logout, p)
	a.POST("/password-reset-requests", c.pwResetRequest, p)
	a.POST("/password-resets", c.pwReset, p)
	a.POST("/invitation-acceptances", c.invitation, p)
	a.POST("/email-change-confirmations", c.emailConfirm, p)
}

func (c *Module) startSession(w http.ResponseWriter, r *http.Request, status int, raw string, sess *Session) {
	c.svc.SetCookie(w, raw)
	w.Header().Set("Cache-Control", "no-store")
	if status == http.StatusCreated {
		w.Header().Set("Location", "/api/v1/auth/sessions/current")
	}
	httpx.JSON(w, status, c.svc.View(r, sess))
}

func (c *Module) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !c.svc.OriginOK(r, false) {
		httpx.Fail(w, r, apierr.New("csrf_failed"))
		return
	}
	raw, sess, err := c.svc.Login(r.Context(), in.Email, in.Password, c.svc.Meta(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	c.startSession(w, r, http.StatusCreated, raw, sess)
}

func (c *Module) verifyMfa(w http.ResponseWriter, r *http.Request) {
	sess, err := CurrentSession(r, StatePendingMFA)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in MFAInput
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	raw, ns, err := c.svc.VerifyMFA(r.Context(), sess, in, c.svc.Meta(r))
	if err != nil {
		if apierr.HasCode(err, apierr.CodeSessionExpired) {
			c.svc.ClearCookie(w)
		}
		httpx.Fail(w, r, err)
		return
	}
	c.startSession(w, r, http.StatusOK, raw, ns)
}

func (c *Module) enrollMfa(w http.ResponseWriter, r *http.Request) {
	sess, err := CurrentSession(r, StateEnrollment)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	uri, secret, err := c.svc.EnrollMFA(r.Context(), sess)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]string{"otpauth_uri": uri, "secret": secret})
}

func (c *Module) confirmMfa(w http.ResponseWriter, r *http.Request) {
	sess, err := CurrentSession(r, StateEnrollment)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in struct{ Code string }
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	raw, ns, codes, err := c.svc.ConfirmMFA(r.Context(), sess, in.Code, c.svc.Meta(r))
	if err != nil {
		if apierr.HasCode(err, apierr.CodeSessionExpired) {
			c.svc.ClearCookie(w)
		}
		httpx.Fail(w, r, err)
		return
	}
	v := c.svc.View(r, ns)
	v.RecoveryCodes = &codes
	c.svc.SetCookie(w, raw)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, v)
}

func (c *Module) webauthnChallenge(w http.ResponseWriter, r *http.Request) {
	sess, err := CurrentSession(r, StatePendingMFA, StateActive)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var opts any
	if sess.State == StateActive { // reauthentication with a passkey
		if err := c.svc.MaintenanceDeniedFor(r.Context(), sess.UserID); err != nil { // COR-03: the route is exempt for sign-in only
			httpx.Fail(w, r, err)
			return
		}
		o, sd, e := c.svc.BeginWebAuthnLogin(r.Context(), sess.UserID)
		if e == nil {
			e = c.svc.SetPending(r.Context(), sess, map[string]any{"webauthn_login": json.RawMessage(sd)})
		}
		opts, err = o, e
	} else {
		opts, err = c.svc.StartWebAuthnChallenge(r.Context(), sess)
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, opts)
}

func (c *Module) reauthenticate(w http.ResponseWriter, r *http.Request) {
	sess, err := Active(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in struct {
		MFAInput
		Password string `json:"password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	until, err := c.svc.Reauthenticate(r.Context(), sess, in.MFAInput, in.Password)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"elevated_until": until})
}

func (c *Module) current(w http.ResponseWriter, r *http.Request) {
	sess, err := CurrentSession(r)
	if err != nil {
		httpx.Fail(w, r, apierr.Unauthenticated())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, c.svc.View(r, sess))
}

func (c *Module) logout(w http.ResponseWriter, r *http.Request) {
	sess, err := CurrentSession(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := c.svc.DeleteSession(r.Context(), sess.IDHash); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if sess.State == StateActive {
		ctx := asUser(r.Context(), sess.UserID, c.svc.Meta(r))
		// The session is already gone: a failed entry cannot undo the logout.
		besteffort.Do(wklog.WithLogger(ctx, c.svc.Log), besteffort.OpLogoutAudit,
			c.svc.inTx(ctx, func(tx pgx.Tx) error { return c.svc.audit(ctx, tx, "auth.logout", "user", sess.UserID, nil) }),
			"user_id", sess.UserID.String())
	}
	c.svc.ClearCookie(w)
	httpx.NoContent(w)
}

func (c *Module) pwResetRequest(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email string }
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := c.svc.RequestPasswordReset(r.Context(), in.Email, c.svc.Meta(r)); err != nil {
		c.svc.Log.Error("password reset request", "err", err) // never reveal whether the email exists
	}
	w.WriteHeader(http.StatusAccepted)
}

func (c *Module) pwReset(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	raw, sess, err := c.svc.ResetPassword(r.Context(), in.Token, in.NewPassword, c.svc.Meta(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if sess == nil {
		c.svc.ClearCookie(w)
		httpx.NoContent(w)
		return
	}
	c.startSession(w, r, http.StatusCreated, raw, sess)
}

func (c *Module) invitation(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, Password, Name string }
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	raw, sess, err := c.svc.AcceptInvitation(r.Context(), in.Token, in.Password, in.Name, c.svc.Meta(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	c.startSession(w, r, http.StatusCreated, raw, sess)
}

func (c *Module) emailConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := c.svc.ConfirmEmailChange(r.Context(), in.Token, c.svc.Meta(r)); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// WithSession puts a session into the context (tests and wiring that resolve sessions themselves).
func WithSession(ctx context.Context, s *Session) context.Context {
	return context.WithValue(ctx, sessionKey, s)
}
