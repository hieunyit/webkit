package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/platform/db"
)

const (
	StatePendingMFA   = "pending_mfa"
	StateEnrollment   = "mfa_enrollment_required"
	StatePendingLink  = "pending_link"
	StateActive       = "active"
	MaxMFAAttempts    = 5
	ElevationDuration = 15 * time.Minute
)

var ErrSessionInvalid = errors.New("session invalid or expired")

type Session struct {
	IDHash        []byte
	UserID        uuid.UUID
	State         string
	CreatedAt     time.Time
	LastSeenAt    time.Time
	ExpiresAt     time.Time
	IP, UserAgent string
	MFAAttempts   int
	ElevatedUntil *time.Time
	AuthMethod    string
	AMR           []string
	SSOIssuer     string
	SSOSid        string
	Pending       map[string]json.RawMessage
	user          *userRow   // set by Login so View does not reload the user (spec 9.2 SQL budget)
	principal     *principal // the cache entry this request may use for permission answers; nil = PostgreSQL only
	// owner fields read in the same query as the session (P2). Writes always read them fresh; reads may get them from
	// PrincipalCache when Redis is configured.
	userName, userEmail string
	userSuper           bool
	userStatus          string
	// noStepUp: policies.step_up is off, so the session counts as elevated without Reauthenticate. Set per request
	// by the auth middleware.
	noStepUp bool
}

// Elevated reports the step-up window, or true when policies.step_up is off. Callers check State themselves.
func (s *Session) Elevated(now time.Time) bool {
	return s.noStepUp || s.ElevatedUntil != nil && s.ElevatedUntil.After(now)
}

// SessionID is the opaque cookie value; only its SHA-256 is stored (AUTH-06).
func newSessionID() (raw string, hash []byte) {
	raw = randToken(32)
	return raw, sha([]byte(raw))
}

// CSRFToken derives the per-session token (HMAC of the session id hash).
func (s *Service) CSRFToken(sess *Session) string {
	return csrfMAC(s.Cfg.CSRFKey, sess.IDHash)
}

func csrfMAC(key, idHash []byte) string {
	m := hmac.New(sha256.New, key)
	m.Write(idHash)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// CheckCSRF accepts a token from the current key or any previous keyring version (rotation, EXT2 R2-S7).
func (s *Service) CheckCSRF(sess *Session, tok string) bool {
	if tok == "" {
		return false
	}
	if hmac.Equal([]byte(tok), []byte(s.CSRFToken(sess))) {
		return true
	}
	for _, k := range s.Cfg.CSRFOldKeys {
		if hmac.Equal([]byte(tok), []byte(csrfMAC(k, sess.IDHash))) {
			return true
		}
	}
	return false
}

type NewSession struct {
	UserID     uuid.UUID
	State      string
	AuthMethod string
	AMR        []string
	SSOIssuer  string
	SSOSid     string
	Pending    map[string]any
	CreatedAt  time.Time // keep the original absolute deadline when rotating
	// PasswordHash is the stored hash a password login was checked against: if it changed since, no session is created.
	PasswordHash string
}

// CreateSession inserts a session and returns the raw cookie value; the user must be active (account_locked otherwise).
// In a transaction it locks the user row until commit. Exported for the SSO package.
func (s *Service) CreateSession(ctx context.Context, q dbq, n NewSession, meta ReqMeta) (string, *Session, error) {
	raw, h := newSessionID()
	created := n.CreatedAt
	if created.IsZero() {
		created = s.now()
	}
	if n.AuthMethod == "" {
		n.AuthMethod = "password"
	}
	if n.Pending == nil {
		n.Pending = map[string]any{}
	}
	pj, err := json.Marshal(n.Pending)
	if err != nil {
		return "", nil, fmt.Errorf("session pending: %w", err)
	}
	// Decoded before the insert: the returned session holds the pending data exactly as it is stored.
	var pending map[string]json.RawMessage
	if err := json.Unmarshal(pj, &pending); err != nil {
		return "", nil, fmt.Errorf("session pending: %w", err)
	}
	exp := created.Add(s.absTimeout(ctx))
	seen := s.now()
	amr := n.AMR
	if amr == nil {
		amr = []string{}
	}
	inserted, err := store.New(q).SessionInsert(ctx, store.SessionInsertParams{IDHash: h, UserID: n.UserID, State: n.State, CreatedAt: created,
		LastSeenAt: seen, ExpiresAt: exp, Ip: meta.IP, UserAgent: trunc(meta.UserAgent, 300), AuthMethod: n.AuthMethod, Amr: amr,
		SsoIssuer: n.SSOIssuer, SsoSid: n.SSOSid, Pending: pj, PasswordHash: n.PasswordHash})
	if err != nil {
		return "", nil, err
	}
	if inserted != 1 { // the user is locked, disabled or gone, possibly since the caller read it (EXTERNAL-7 #2)
		if n.PasswordHash != "" {
			if st, err := store.New(q).UserLockStatus(ctx, n.UserID); err == nil && st == "active" {
				return "", nil, apierr.New("invalid_credentials") // the password was reset or changed meanwhile
			}
		}
		return "", nil, apierr.New("account_locked")
	}
	// Built from what was just inserted instead of re-reading the row (one query less per login, PERF G6b).
	us := func(t time.Time) time.Time { return t.Truncate(time.Microsecond) } // Postgres timestamptz precision
	sess := &Session{IDHash: h, UserID: n.UserID, State: n.State, CreatedAt: us(created), LastSeenAt: us(seen), ExpiresAt: us(exp),
		IP: meta.IP, UserAgent: trunc(meta.UserAgent, 300), AuthMethod: n.AuthMethod, AMR: amr, SSOIssuer: n.SSOIssuer, SSOSid: n.SSOSid, Pending: pending}
	return raw, sess, nil
}

func trunc(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (s *Service) loadSession(ctx context.Context, q dbq, h []byte) (*Session, error) {
	r, err := store.New(q).SessionGet(ctx, h)
	if err != nil {
		if db.IsNoRows(err) {
			return nil, ErrSessionInvalid
		}
		return nil, err
	}
	x := Session{IDHash: r.IDHash, UserID: r.UserID, State: r.State, CreatedAt: r.CreatedAt, LastSeenAt: r.LastSeenAt, ExpiresAt: r.ExpiresAt,
		IP: r.Ip, UserAgent: r.UserAgent, MFAAttempts: int(r.MfaAttempts), ElevatedUntil: r.ElevatedUntil, AuthMethod: r.AuthMethod, AMR: r.Amr,
		userName: r.UserName, userEmail: r.UserEmail, userSuper: r.UserSuper, userStatus: r.UserStatus}
	if r.SsoIssuer != nil {
		x.SSOIssuer = *r.SsoIssuer
	}
	if r.SsoSid != nil {
		x.SSOSid = *r.SsoSid
	}
	// Pending holds the state of an unfinished sign-in step: a session whose pending data cannot be read is not usable.
	if len(r.Pending) > 0 {
		if err := json.Unmarshal(r.Pending, &x.Pending); err != nil {
			s.Log.Warn("session refused: stored pending data is unreadable", "user_id", r.UserID, "err", err)
			s.dropInvalidSession(ctx, h) // it can never be used again
			return nil, ErrSessionInvalid
		}
	}
	return &x, nil
}

// cachedSession is LookupSession for reads: from PrincipalCache when an entry can answer without any write or doubt.
func (s *Service) cachedSession(ctx context.Context, raw string, background bool) (*Session, error) {
	c := s.Principals
	if c == nil || c.aead == nil || len(raw) < 20 || len(raw) > 128 {
		return s.LookupSession(ctx, raw, background)
	}
	p, fill := c.get(ctx, sha([]byte(raw)))
	if p != nil {
		now := s.now()
		sess := p.session()
		idle := now.Sub(sess.LastSeenAt)
		// Past a minute last_seen_at has to be written, and expired or inactive sessions deleted: PostgreSQL's job.
		if sess.State == StateActive && sess.userStatus == "active" && now.Before(sess.ExpiresAt) &&
			(idle <= time.Minute || (background && idle <= s.idleTimeout(ctx))) {
			metrics.PrincipalCache.WithLabelValues("hit").Inc()
			return sess, nil
		}
		metrics.PrincipalCache.WithLabelValues("miss").Inc()
	}
	sess, err := s.LookupSession(ctx, raw, background)
	if err == nil && sess.State == StateActive {
		sess.principal = c.put(ctx, sess, fill)
	}
	return sess, err
}

// LookupSession resolves a cookie value: idle (30 min) and absolute (12 h) limits apply; background requests do not extend idle time.
func (s *Service) LookupSession(ctx context.Context, raw string, background bool) (*Session, error) {
	if len(raw) < 20 || len(raw) > 128 {
		return nil, ErrSessionInvalid
	}
	h := sha([]byte(raw))
	sess, err := s.loadSession(ctx, s.DB, h)
	if err != nil {
		return nil, err
	}
	if sess.userStatus != "active" {
		s.dropInvalidSession(ctx, h)
		return nil, ErrSessionInvalid
	}
	now := s.now()
	idle := s.idleTimeout(ctx)
	if !now.Before(sess.ExpiresAt) || now.Sub(sess.LastSeenAt) > idle {
		s.dropInvalidSession(ctx, h)
		return nil, ErrSessionInvalid
	}
	if !background && now.Sub(sess.LastSeenAt) > time.Minute {
		besteffort.Do(ctx, besteffort.OpHousekeeping, s.q().SessionTouch(ctx, store.SessionTouchParams{IDHash: h, LastSeenAt: now}), "kind", "session_touch")
		sess.LastSeenAt = now
	}
	return sess, nil
}

// dropInvalidSession removes a session that was just refused. The refusal stands either way.
func (s *Service) dropInvalidSession(ctx context.Context, h []byte) {
	_, err := s.q().SessionDelete(ctx, h)
	besteffort.Do(ctx, besteffort.OpHousekeeping, err, "kind", "session_delete")
}

func (s *Service) idleTimeout(ctx context.Context) time.Duration {
	if n := s.sessionPolicy(ctx).IdleSeconds; n > 0 {
		return time.Duration(n) * time.Second
	}
	return s.Cfg.IdleTimeout
}
func (s *Service) absTimeout(ctx context.Context) time.Duration {
	if n := s.sessionPolicy(ctx).AbsoluteSeconds; n > 0 {
		return time.Duration(n) * time.Second
	}
	return s.Cfg.AbsTimeout
}

// RotateSession replaces the id (after MFA, AUTH-06), keeping the original creation time so the absolute limit holds.
func (s *Service) RotateSession(ctx context.Context, old *Session, state string, amr []string, meta ReqMeta) (string, *Session, error) {
	var raw string
	var ns *Session
	err := s.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		// The user row first (lock order), then the session: lock/disable does the same.
		if _, err := q.UserLockStatus(ctx, old.UserID); err != nil && !db.IsNoRows(err) {
			return err
		}
		n, err := q.SessionDelete(ctx, old.IDHash)
		if err != nil {
			return err
		}
		if n != 1 { // revoked meanwhile (logout, lock, password reset): do not resurrect it
			return apierr.New("session_expired")
		}
		raw, ns, err = s.CreateSession(ctx, tx, NewSession{UserID: old.UserID, State: state, AuthMethod: old.AuthMethod, AMR: amr,
			SSOIssuer: old.SSOIssuer, SSOSid: old.SSOSid, CreatedAt: old.CreatedAt}, meta)
		return err
	})
	return raw, ns, err
}

func (s *Service) DeleteSession(ctx context.Context, h []byte) error {
	_, err := s.q().SessionDelete(ctx, h)
	return err
}

// VoidOneTimeTokens voids every unused invitation, password reset, reactivation and email change of the user: a link
// mailed before a lock, disable or reset must not work afterwards (EXTERNAL-7 #9). Call it in the tx of that change.
func (s *Service) VoidOneTimeTokens(ctx context.Context, q dbq, userID uuid.UUID) error {
	st := store.New(q)
	if err := st.InvitationRevokeOpen(ctx, userID); err != nil {
		return err
	}
	if err := st.PasswordResetDeleteOpen(ctx, userID); err != nil {
		return err
	}
	return st.EmailChangeDeleteOpen(ctx, userID)
}

// RevokeUserSessions deletes all sessions of a user except `except` (nil = none) — AUTH-13. Call it in the same tx as the
// change (disable, password change, MFA reset, admin role change). Exported for iam/rbac.
func (s *Service) RevokeUserSessions(ctx context.Context, q dbq, userID uuid.UUID, except []byte) (int64, error) {
	return store.New(q).SessionDeleteForUser(ctx, store.SessionDeleteForUserParams{UserID: userID, Except: except})
}

// TakeMFAAttempt reserves one second-factor attempt before the code is checked: one per user and one of the session's
// MaxMFAAttempts. Reserving first is what bounds parallel guesses (EXTERNAL-7 #9): a counter bumped after the check lets
// every request that passed the gate test a code.
// SEC-REV M2: the user counter spans sessions, so logging in again does not reset it. Its first MaxMFAAttempts attempts
// are free; beyond that the delay doubles from 30 s up to 15 min. MFAClear resets it after a right factor.
func (s *Service) TakeMFAAttempt(ctx context.Context, sess *Session) error {
	if err := s.take(ctx, "mfa_user", throttleKey(sess.UserID.String()), mfaUserPolicy); err != nil {
		return err
	}
	n, err := s.q().SessionTakeMFAAttempt(ctx, store.SessionTakeMFAAttemptParams{IDHash: sess.IDHash, State: sess.State, MaxAttempts: MaxMFAAttempts})
	if db.IsNoRows(err) {
		return apierr.New("session_expired")
	}
	sess.MFAAttempts = int(n)
	return err
}

// FailMFAAttempt ends an attempt taken by TakeMFAAttempt that was wrong; the last one destroys the session.
func (s *Service) FailMFAAttempt(ctx context.Context, sess *Session) error {
	if sess.MFAAttempts < MaxMFAAttempts {
		return apierr.New("invalid_credentials")
	}
	if err := s.DeleteSession(ctx, sess.IDHash); err != nil {
		return err
	}
	return apierr.New("session_expired")
}

func (s *Service) Elevate(ctx context.Context, sess *Session) (time.Time, error) {
	until := s.now().Add(ElevationDuration)
	return until, s.q().SessionElevate(ctx, store.SessionElevateParams{IDHash: sess.IDHash, Until: &until})
}

// MFAClear resets the per-user MFA failure counter after a successful second factor.
func (s *Service) MFAClear(ctx context.Context, userID uuid.UUID) {
	s.Clear(ctx, "mfa_user", throttleKey(userID.String()))
}
