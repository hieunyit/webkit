package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/auth/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/validate"
)

type userRow struct {
	ID     uuid.UUID
	Email  string
	Name   string
	Status string
	Super  bool
	Hash   string
}

func (s *Service) userByEmail(ctx context.Context, email string) (*userRow, error) {
	r, err := s.q().UserByEmail(ctx, email)
	if err != nil {
		return nil, err
	}
	return &userRow{ID: r.ID, Email: r.Email, Name: r.Name, Status: r.Status, Super: r.IsSuperAdmin, Hash: deref(r.PasswordHash)}, nil
}

func (s *Service) userByID(ctx context.Context, id uuid.UUID) (*userRow, error) {
	r, err := s.q().UserByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &userRow{ID: r.ID, Email: r.Email, Name: r.Name, Status: r.Status, Super: r.IsSuperAdmin, Hash: deref(r.PasswordHash)}, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func retrySecs(d time.Duration) int {
	n := int(math.Ceil(d.Seconds()))
	if n < 1 {
		n = 1
	}
	return n
}

// Login is step 1 (AUTH-01): the same error and the same Argon2 work for unknown email and wrong password (AUTH-05).
func (s *Service) Login(ctx context.Context, email, password string, meta ReqMeta) (string, *Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if ok, retry, err := s.Hit(ctx, "ip", throttleKey(meta.IP), 20, time.Minute); err != nil {
		return "", nil, err
	} else if !ok {
		return "", nil, apierr.RateLimited(retrySecs(retry))
	}
	akey := throttleKey(email, meta.IP)
	u, err := s.userByEmail(ctx, email)
	if err != nil && !db.IsNoRows(err) {
		return "", nil, err
	}
	good, has, err := s.checkPassword(ctx, akey, u, password, true)
	if err != nil {
		return "", nil, err
	}
	if !good {
		var uid uuid.UUID
		if u != nil {
			uid = u.ID
		}
		metrics.LoginFailures.WithLabelValues("invalid_credentials").Inc()
		s.auditOutcome(ctx, audit.ResultFailure, "auth.login_failed", uid, email, meta, map[string]any{"method": "password"})
		return "", nil, apierr.New("invalid_credentials")
	}
	if u.Status != "active" {
		return "", nil, apierr.New("account_locked")
	}
	if s.Cfg.SSOMode() == "enforced" && !s.isBreakGlass(u.Email) {
		return "", nil, apierr.New("local_login_disabled")
	}
	if err := s.MaintenanceDenied(ctx, u.Super); err != nil { // COR-03: after the password, before any write
		return "", nil, err
	}
	state := StateActive
	switch {
	case has:
		state = StatePendingMFA
	case s.mfaRequiredFor(ctx, u.ID, u.Super):
		state = StateEnrollment
	}
	ctx = asUser(ctx, u.ID, meta)
	var raw string
	var sess *Session
	var newDev bool
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var e error
		raw, sess, e = s.CreateSession(ctx, tx, NewSession{UserID: u.ID, State: state, AMR: []string{"pwd"}, PasswordHash: u.Hash}, meta)
		if e == nil && state == StateActive {
			newDev, e = s.completeLogin(ctx, tx, u, "password", meta)
		}
		return e
	})
	if err == nil && newDev {
		s.sendNewDeviceAlert(ctx, u.Email, meta.IP)
	}
	if sess != nil {
		sess.user = u
	}
	if err == nil && s.Cfg.SSOMode() == "enforced" && s.isBreakGlass(u.Email) {
		s.breakGlassAlert(ctx, u, meta)
	}
	return raw, sess, err
}

// breakGlassAlert records sso.break_glass and warns every active super admin by email (SSO-11).
func (s *Service) breakGlassAlert(ctx context.Context, u *userRow, meta ReqMeta) {
	s.auditOutcome(ctx, audit.ResultSuccess, "sso.break_glass", u.ID, u.Email, meta, map[string]any{"method": "password"})
	to, err := s.q().SuperAdminEmails(ctx)
	if err != nil {
		return
	}
	at := time.Now().UTC().Format(time.RFC3339)
	for _, e := range to {
		s.sendAlert(ctx, e, "auth.break_glass", map[string]any{"account": u.Email, "ip": meta.IP, "at": at,
			"subject": "[Cảnh báo] Đăng nhập tài khoản khẩn cấp (break-glass)",
			"body":    "Tài khoản khẩn cấp " + u.Email + " vừa đăng nhập bằng mật khẩu từ IP " + meta.IP + " lúc " + at + " trong chế độ SSO enforced.\n"})
	}
}

// sendAlert mails a security alert about something already committed. Mailer.Send only queues a job, so it runs here
// instead of in a goroutine that shutdown would drop (EXTERNAL-7 4.4); it outlives a client that hangs up, bounded.
func (s *Service) sendAlert(ctx context.Context, to, template string, data map[string]any) {
	mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.Mailer.Send(mctx, to, template, data); err != nil {
		s.Log.Error("security alert mail not queued", "template", template, "err", err)
	}
}

func (s *Service) sendNewDeviceAlert(ctx context.Context, email, ip string) {
	s.sendAlert(ctx, email, "auth.new_device", map[string]any{"ip": ip, "at": time.Now().UTC().Format(time.RFC3339)})
}

func (s *Service) isBreakGlass(email string) bool {
	for _, b := range s.Cfg.BreakGlass {
		if strings.EqualFold(b, email) {
			return true
		}
	}
	return false
}

// IsBreakGlass is used by SSO/login to alert super admins (SSO-11).
func (s *Service) IsBreakGlass(email string) bool { return s.isBreakGlass(email) }

// completeLogin runs when a session becomes active: audit, history, last_login_at and returns whether a new-device alert should be sent after commit (AUTH-12).
func (s *Service) completeLogin(ctx context.Context, tx pgx.Tx, u *userRow, method string, meta ReqMeta) (bool, error) {
	q := store.New(tx)
	rec, err := q.LoginRecord(ctx, store.LoginRecordParams{UserID: u.ID, Ip: meta.IP, UserAgent: trunc(meta.UserAgent, 300), Method: method,
		Fingerprints: [][]byte{sha([]byte("ip:" + meta.IP)), sha([]byte("ua:" + meta.UserAgent))}})
	if err != nil {
		return false, err
	}
	known, fresh := rec.Known, rec.Fresh
	newDev := known > 0 && fresh > 0
	action := "auth.login"
	if method == "sso" {
		action = "sso.login"
	}
	return newDev, s.audit(ctx, tx, action, "user", u.ID, map[string]any{"method": method, "new_device": newDev})
}

// FinishLogin is for the SSO package: activates a session for u (already rotated/created) with audit and history.
func (s *Service) FinishLogin(ctx context.Context, userID uuid.UUID, method string, meta ReqMeta) error {
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return err
	}
	ctx = asUser(ctx, u.ID, meta)
	var newDev bool
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var e error
		newDev, e = s.completeLogin(ctx, tx, u, method, meta)
		return e
	})
	if err == nil && newDev {
		s.sendNewDeviceAlert(ctx, u.Email, meta.IP)
	}
	return err
}

type MFAInput struct {
	Code         string          `json:"code"`
	RecoveryCode string          `json:"recovery_code"`
	WebAuthn     json.RawMessage `json:"webauthn_assertion"`
}

// VerifyMFA is step 2: five failures destroy the pending session (session_expired).
func (s *Service) VerifyMFA(ctx context.Context, sess *Session, in MFAInput, meta ReqMeta) (string, *Session, error) {
	if sess.State != StatePendingMFA {
		return "", nil, apierr.New("invalid_state_transition")
	}
	if err := s.MaintenanceDeniedFor(ctx, sess.UserID); err != nil { // COR-03
		return "", nil, err
	}
	if len(in.WebAuthn) == 0 && in.RecoveryCode == "" && in.Code == "" {
		return "", nil, apierr.InvalidRequest("code, recovery_code or webauthn_assertion is required")
	}
	if err := s.TakeMFAAttempt(ctx, sess); err != nil {
		return "", nil, err
	}
	var ok bool
	var err error
	amr := append([]string{}, sess.AMR...)
	switch {
	case len(in.WebAuthn) > 0:
		ok, err = s.VerifyWebAuthn(ctx, sess.UserID, sess.Pending["webauthn_login"], in.WebAuthn)
		amr = append(amr, "hwk", "mfa")
	case in.RecoveryCode != "":
		ok, err = s.VerifyRecovery(ctx, sess.UserID, in.RecoveryCode)
		amr = append(amr, "otp", "mfa")
	default:
		ok, err = s.VerifyTOTP(ctx, sess.UserID, in.Code)
		amr = append(amr, "otp", "mfa")
	}
	if err != nil {
		return "", nil, err
	}
	if !ok {
		metrics.LoginFailures.WithLabelValues("mfa_failed").Inc()
		s.auditOutcome(ctx, audit.ResultFailure, "auth.mfa_failed", sess.UserID, "", meta, map[string]any{"amr": amr})
		return "", nil, s.FailMFAAttempt(ctx, sess)
	}
	return s.activate(ctx, sess, amr, meta)
}

func (s *Service) activate(ctx context.Context, sess *Session, amr []string, meta ReqMeta) (string, *Session, error) {
	u, err := s.userByID(ctx, sess.UserID)
	if err != nil {
		return "", nil, err
	}
	if u.Status != "active" {
		besteffort.Do(ctx, besteffort.OpHousekeeping, s.DeleteSession(ctx, sess.IDHash), "kind", "session_delete")
		return "", nil, apierr.New("account_locked")
	}
	raw, ns, err := s.RotateSession(ctx, sess, StateActive, amr, meta)
	if err != nil {
		return "", nil, err
	}
	s.MFAClear(ctx, u.ID)
	ctx = asUser(ctx, u.ID, meta)
	var newDev bool
	if err := s.inTx(ctx, func(tx pgx.Tx) error {
		var e error
		newDev, e = s.completeLogin(ctx, tx, u, sess.AuthMethod, meta)
		return e
	}); err != nil {
		return "", nil, err
	}
	if newDev {
		s.sendNewDeviceAlert(ctx, u.Email, meta.IP)
	}
	return raw, ns, nil
}

// StartWebAuthnChallenge stores assertion session data in the pending session.
func (s *Service) StartWebAuthnChallenge(ctx context.Context, sess *Session) (any, error) {
	if sess.State != StatePendingMFA {
		return nil, apierr.New("invalid_state_transition")
	}
	if err := s.MaintenanceDeniedFor(ctx, sess.UserID); err != nil { // COR-03
		return nil, err
	}
	opts, sd, err := s.BeginWebAuthnLogin(ctx, sess.UserID)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(map[string]json.RawMessage{"webauthn_login": sd})
	if err != nil {
		return nil, err
	}
	return opts, s.q().SessionMergePending(ctx, store.SessionMergePendingParams{IDHash: sess.IDHash, Patch: b})
}

// SetPending merges keys into the session's pending data.
func (s *Service) SetPending(ctx context.Context, sess *Session, kv map[string]any) error {
	b, err := json.Marshal(kv)
	if err != nil {
		return err
	}
	return s.q().SessionMergePending(ctx, store.SessionMergePendingParams{IDHash: sess.IDHash, Patch: b})
}

func (s *Service) EnrollMFA(ctx context.Context, sess *Session) (uri, secret string, err error) {
	if sess.State != StateEnrollment {
		return "", "", apierr.New("invalid_state_transition")
	}
	if err := s.MaintenanceDeniedFor(ctx, sess.UserID); err != nil { // COR-03: no MFA factor for a non-super admin
		return "", "", err
	}
	u, err := s.userByID(ctx, sess.UserID)
	if err != nil {
		return "", "", err
	}
	if err := s.q().FactorDeletePendingTOTP(ctx, u.ID); err != nil {
		return "", "", err
	}
	_, uri, secret, err = s.CreateTOTPFactor(ctx, s.DB, u.ID, u.Email, "Authenticator")
	return
}

func (s *Service) ConfirmMFA(ctx context.Context, sess *Session, code string, meta ReqMeta) (string, *Session, []string, error) {
	if sess.State != StateEnrollment {
		return "", nil, nil, apierr.New("invalid_state_transition")
	}
	if err := s.MaintenanceDeniedFor(ctx, sess.UserID); err != nil { // COR-03
		return "", nil, nil, err
	}
	fid, err := s.PendingTOTPFactor(ctx, sess.UserID)
	if err != nil {
		return "", nil, nil, err
	}
	if err := s.TakeMFAAttempt(ctx, sess); err != nil {
		return "", nil, nil, err
	}
	// The factor, its recovery codes and the audit entry commit together: a failure leaves the factor pending.
	actx := asUser(ctx, sess.UserID, meta)
	var codes []string
	ok, err := s.ConfirmTOTPFactor(actx, sess.UserID, fid, code, func(tx pgx.Tx) error {
		var e error
		if codes, e = s.GenerateRecoveryCodes(actx, tx, sess.UserID); e != nil {
			return e
		}
		return s.audit(actx, tx, "auth.mfa_enrolled", "user", sess.UserID, map[string]any{"type": "totp"})
	})
	if err != nil {
		return "", nil, nil, err
	}
	if !ok {
		return "", nil, nil, s.FailMFAAttempt(ctx, sess)
	}
	raw, ns, err := s.activate(actx, sess, append(append([]string{}, sess.AMR...), "otp", "mfa"), meta)
	return raw, ns, codes, err
}

// Reauthenticate opens a 15-minute elevated window (AUTH-07); max 5 attempts per 15 minutes per account.
func (s *Service) Reauthenticate(ctx context.Context, sess *Session, in MFAInput, password string) (time.Time, error) {
	if sess.State != StateActive {
		return time.Time{}, apierr.New("mfa_required")
	}
	if ok, retry, err := s.Hit(ctx, "reauth", sess.UserID.String(), 5, 15*time.Minute); err != nil {
		return time.Time{}, err
	} else if !ok {
		return time.Time{}, apierr.RateLimited(retrySecs(retry))
	}
	var ok bool
	var err error
	switch {
	case len(in.WebAuthn) > 0:
		ok, err = s.VerifyWebAuthn(ctx, sess.UserID, sess.Pending["webauthn_login"], in.WebAuthn)
		// SEC-REV L4: the challenge is single-use whatever the outcome.
		if e := s.SetPending(ctx, sess, map[string]any{"webauthn_login": nil}); e != nil {
			return time.Time{}, e // the challenge could not be spent: nothing is granted on it
		}
	case in.RecoveryCode != "":
		ok, err = s.VerifyRecovery(ctx, sess.UserID, in.RecoveryCode)
	case in.Code != "":
		ok, err = s.VerifyTOTP(ctx, sess.UserID, in.Code)
	case password != "":
		has, e := s.HasConfirmedFactor(ctx, sess.UserID)
		if e != nil || has {
			return time.Time{}, apierr.New("invalid_credentials") // users with MFA must use a code
		}
		u, e := s.userByID(ctx, sess.UserID)
		if e != nil {
			return time.Time{}, e
		}
		ok, err = verifyPasswordLimited(ctx, password, u.Hash)
	default:
		return time.Time{}, apierr.InvalidRequest("code is required")
	}
	if err != nil {
		return time.Time{}, err
	}
	if !ok {
		return time.Time{}, apierr.New("invalid_credentials")
	}
	until, err := s.Elevate(ctx, sess)
	if err == nil {
		err = s.inTx(asUser(ctx, sess.UserID, ReqMeta{}), func(tx pgx.Tx) error {
			return s.audit(ctx, tx, "auth.reauthenticated", "user", sess.UserID, nil)
		})
	}
	return until, err
}

// ---- password policy helpers and flows ----

// CheckPassword returns an API error (422) when pw violates the policy for the user; the field is /new_password
// (PUT /me/password).
func (s *Service) CheckPassword(ctx context.Context, userID uuid.UUID, email, pw string) error {
	has, err := s.HasConfirmedFactor(ctx, userID)
	if err != nil {
		return err
	}
	return s.checkPasswordFor(ctx, "/new_password", email, pw, has || s.mfaRequired(ctx))
}

// passwordMessages are the English messages of the password policy codes (API messages are English, DECISIONS O1).
var passwordMessages = map[string]string{
	"too_short":         "Password is too short",
	"too_long":          "Password is too long",
	"weak_password":     "Password is too weak",
	"breached_password": "Password appears in a list of breached passwords",
}

// checkPasswordFor applies the password policy; ptr is the JSON pointer of the password field of the calling
// endpoint (/new_password for change and reset, /password for invitation accept).
func (s *Service) checkPasswordFor(ctx context.Context, ptr, email, pw string, hasMFA bool) error {
	pol, bloom := s.passwordPolicy(ctx)
	c := pol.Check(pw, email, hasMFA, bloom)
	if c == "" {
		return nil
	}
	msg := passwordMessages[c]
	if msg == "" {
		msg = "Password does not meet the password policy"
	}
	fe := apierr.Field(ptr, c, msg)
	switch c {
	case "breached_password", "weak_password":
		return apierr.New(c).WithDetail("Password does not meet the password policy").With("errors", []apierr.FieldError{fe})
	default:
		return apierr.Validation(fe)
	}
}

func upsertPassword(ctx context.Context, tx pgx.Tx, id uuid.UUID, hash string) error {
	return store.New(tx).CredentialUpsert(ctx, store.CredentialUpsertParams{UserID: id, PasswordHash: hash})
}

// ChangePassword (PUT /me/password): verifies the current password, applies policy, revokes the other sessions (AUTH-13).
func (s *Service) ChangePassword(ctx context.Context, sess *Session, current, next string) error {
	// SEC-REV L7: throttle current_password guesses per user, like reauth.
	if ok, retry, err := s.Hit(ctx, "chgpw", sess.UserID.String(), 5, 15*time.Minute); err != nil {
		return err
	} else if !ok {
		return apierr.RateLimited(retrySecs(retry))
	}
	u, err := s.userByID(ctx, sess.UserID)
	if err != nil {
		return err
	}
	want := u.Hash
	if want == "" {
		want = dummyHash()
	}
	ok, err := verifyPasswordLimited(ctx, current, want)
	if err != nil {
		return err
	}
	if !ok || u.Hash == "" {
		return apierr.New("invalid_credentials").WithDetail("Current password is incorrect")
	}
	if err := s.CheckPassword(ctx, u.ID, u.Email, next); err != nil {
		return err
	}
	hash, err := hashPasswordLimited(ctx, next)
	if err != nil {
		return err
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		n, err := store.New(tx).CredentialReplace(ctx, store.CredentialReplaceParams{UserID: u.ID, OldHash: u.Hash, PasswordHash: hash})
		if err != nil {
			return err
		}
		if n != 1 { // reset or changed while this request hashed: do not bring a password back (review T-2)
			return apierr.New("invalid_credentials").WithDetail("Current password is incorrect")
		}
		if _, err := s.RevokeUserSessions(ctx, tx, u.ID, sess.IDHash); err != nil {
			return err
		}
		if err := s.audit(ctx, tx, "auth.password_changed", "user", u.ID, nil); err != nil {
			return err
		}
		return s.SecurityNotice(ctx, tx, u.ID, "security.password_changed")
	})
}

func (s *Service) issueOneTime(ctx context.Context, q dbq, table, kind string, userID uuid.UUID, ttl time.Duration) (string, error) {
	tok := randToken(32)
	st := store.New(q)
	hash, exp := sha([]byte(tok)), s.now().Add(ttl)
	var err error
	if table == "invitations" {
		if err = st.InvitationRevokeOpen(ctx, userID); err == nil {
			err = st.InvitationInsert(ctx, store.InvitationInsertParams{UserID: userID, TokenHash: hash, ExpiresAt: exp})
		}
	} else {
		err = st.PasswordResetInsert(ctx, store.PasswordResetInsertParams{UserID: userID, Kind: kind, TokenHash: hash, ExpiresAt: exp})
	}
	return tok, err
}

// IssueInvitation creates a 72 h single-use invitation link token (AUTH-10); iam calls it in the user-creation tx.
func (s *Service) IssueInvitation(ctx context.Context, q dbq, userID uuid.UUID) (string, error) {
	return s.issueOneTime(ctx, q, "invitations", "", userID, 72*time.Hour)
}

// IssueInvitations is IssueInvitation for many brand-new users at once (POST /users:batchInvite, P3b): one INSERT for
// every token instead of a revoke + insert pair per user. The users must have no open invitation (they were just created
// in tx). Tokens are returned in the order of userIDs.
func (s *Service) IssueInvitations(ctx context.Context, q dbq, userIDs []uuid.UUID) ([]string, error) {
	toks := make([]string, len(userIDs))
	hashes := make([][]byte, len(userIDs))
	for i := range userIDs {
		toks[i] = randToken(32)
		hashes[i] = sha([]byte(toks[i]))
	}
	err := store.New(q).InvitationInsertMany(ctx, store.InvitationInsertManyParams{UserIds: userIDs, TokenHashes: hashes, ExpiresAt: s.now().Add(72 * time.Hour)})
	return toks, err
}

// IssueReactivation creates a 24 h activation token that sets password and MFA anew (AUTH-11).
func (s *Service) IssueReactivation(ctx context.Context, q dbq, userID uuid.UUID) (string, error) {
	return s.issueOneTime(ctx, q, "password_resets", "reactivate", userID, 24*time.Hour)
}

// ResetMFA (AUTH-11, caller must have required an elevated session): voids password, factors and recovery codes,
// revokes sessions and returns the activation token. Mail the link with SendLink.
func (s *Service) ResetMFA(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (string, error) {
	q := store.New(tx)
	for _, del := range []func(context.Context, uuid.UUID) error{q.FactorDeleteAll, q.RecoveryDeleteAll, q.CredentialDelete} {
		if err := del(ctx, userID); err != nil {
			return "", err
		}
	}
	if _, err := s.RevokeUserSessions(ctx, tx, userID, nil); err != nil {
		return "", err
	}
	if err := s.VoidOneTimeTokens(ctx, tx, userID); err != nil {
		return "", err
	}
	tok, err := s.IssueReactivation(ctx, tx, userID)
	if err != nil {
		return "", err
	}
	if err := s.audit(ctx, tx, "auth.mfa_reset", "user", userID, nil); err != nil {
		return "", err
	}
	return tok, s.SecurityNotice(ctx, tx, userID, "security.mfa_changed")
}

// SendLink emails a one-time link (path under app.base_url; SEC-26: only links to our own base URL).
func (s *Service) SendLink(ctx context.Context, to, template, path, token string) error {
	return s.Mailer.Send(ctx, to, template, map[string]any{"link": fmt.Sprintf("%s%s/%s", strings.TrimRight(s.Cfg.BaseURL, "/"), path, token)})
}

func (s *Service) RequestPasswordReset(ctx context.Context, email string, meta ReqMeta) error {
	email = strings.ToLower(strings.TrimSpace(email))
	ok, _, err := s.Hit(ctx, "pwreset", throttleKey(email), 3, time.Hour)
	if err != nil || !ok {
		return err
	}
	u, err := s.userByEmail(ctx, email)
	if err != nil {
		if db.IsNoRows(err) {
			return nil
		}
		return err
	}
	if u.Status != "active" {
		return nil
	}
	var tok string
	if err := s.inTx(asUser(ctx, u.ID, meta), func(tx pgx.Tx) error {
		var e error
		tok, e = s.issueOneTime(ctx, tx, "password_resets", "reset", u.ID, 30*time.Minute)
		return e
	}); err != nil {
		return err
	}
	return s.SendLink(ctx, u.Email, "auth.password_reset", "/reset", tok)
}

// ResetPassword (AUTH-09): returns a new enrollment session when the token is a reactivation, else nil (also nil
// for a reactivation while sso.mode=enforced, except break-glass accounts).
func (s *Service) ResetPassword(ctx context.Context, token, newPassword string, meta ReqMeta) (string, *Session, error) {
	if ok, retry, err := s.Hit(ctx, "oneshot", throttleKey(meta.IP), 10, time.Hour); err != nil {
		return "", nil, err
	} else if !ok {
		return "", nil, apierr.RateLimited(retrySecs(retry))
	}
	pr, err := s.q().PasswordResetOpen(ctx, store.PasswordResetOpenParams{TokenHash: sha([]byte(token)), Now: s.now()})
	if err != nil {
		if db.IsNoRows(err) {
			return "", nil, apierr.New("invalid_token")
		}
		return "", nil, err
	}
	id, kind := pr.UserID, pr.Kind
	u, err := s.userByID(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if u.Status != "active" {
		return "", nil, apierr.New("account_locked")
	}
	if err := s.checkPasswordFor(ctx, "/new_password", u.Email, newPassword, kind == "reactivate" || s.mfaRequired(ctx)); err != nil {
		return "", nil, err
	}
	hash, err := hashPasswordLimited(ctx, newPassword)
	if err != nil {
		return "", nil, err
	}
	// With sso.mode=enforced a link must not open a local session either: the password is set, sign-in stays with the IdP.
	ssoOnly := s.Cfg.SSOMode() == "enforced" && !s.isBreakGlass(u.Email)
	var raw string
	var sess *Session
	ctx = asUser(ctx, id, meta)
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		st, e := q.UserLockStatus(ctx, id)
		if e != nil {
			if db.IsNoRows(e) {
				return apierr.New("account_locked")
			}
			return e
		}
		if st != "active" {
			return apierr.New("account_locked")
		}
		n, e := q.PasswordResetUse(ctx, store.PasswordResetUseParams{TokenHash: sha([]byte(token)), Now: s.now()})
		if e != nil {
			return e
		}
		if n != 1 {
			return apierr.New("invalid_token")
		}
		if e = upsertPassword(ctx, tx, id, hash); e != nil {
			return e
		}
		if e = s.VoidOneTimeTokens(ctx, tx, id); e != nil { // older reset links, or an email change a thief requested
			return e
		}
		if _, e = s.RevokeUserSessions(ctx, tx, id, nil); e != nil {
			return e
		}
		if kind == "reactivate" && !ssoOnly {
			if raw, sess, e = s.CreateSession(ctx, tx, NewSession{UserID: id, State: StateEnrollment, AMR: []string{"pwd"}}, meta); e != nil {
				return e
			}
		}
		if err := s.audit(ctx, tx, "auth.password_reset", "user", id, map[string]any{"kind": kind}); err != nil {
			return err
		}
		return s.SecurityNotice(ctx, tx, id, "security.password_changed")
	})
	return raw, sess, err
}

// AcceptInvitation (AUTH-10): sets the password and opens an enrollment session.
func (s *Service) AcceptInvitation(ctx context.Context, token, password, name string, meta ReqMeta) (string, *Session, error) {
	if ok, retry, err := s.Hit(ctx, "oneshot", throttleKey(meta.IP), 10, time.Hour); err != nil {
		return "", nil, err
	} else if !ok {
		return "", nil, apierr.RateLimited(retrySecs(retry))
	}
	id, err := s.q().InvitationOpenUser(ctx, store.InvitationOpenUserParams{TokenHash: sha([]byte(token)), Now: s.now()})
	if err != nil {
		if db.IsNoRows(err) {
			return "", nil, apierr.New("invalid_token")
		}
		return "", nil, err
	}
	u, err := s.userByID(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if u.Status != "invited" {
		return "", nil, apierr.New("invalid_token")
	}
	if s.Cfg.SSOMode() == "enforced" && !s.isBreakGlass(u.Email) {
		return "", nil, apierr.New("local_login_disabled")
	}
	if err := s.checkPasswordFor(ctx, "/password", u.Email, password, true); err != nil {
		return "", nil, err
	}
	hash, err := hashPasswordLimited(ctx, password)
	if err != nil {
		return "", nil, err
	}
	var raw string
	var sess *Session
	ctx = asUser(ctx, id, meta)
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, e := q.UserLockStatus(ctx, id); e != nil && !db.IsNoRows(e) {
			return e
		}
		n, e := q.InvitationUse(ctx, store.InvitationUseParams{TokenHash: sha([]byte(token)), Now: s.now()})
		if e != nil {
			return e
		}
		if n != 1 {
			return apierr.New("invalid_token")
		}
		act, e := q.UserActivate(ctx, store.UserActivateParams{ID: id, Name: strings.TrimSpace(name)})
		if e != nil {
			return e
		}
		if act != 1 {
			return apierr.New("invalid_token")
		}
		if e = upsertPassword(ctx, tx, id, hash); e != nil {
			return e
		}
		state := StateEnrollment
		if !s.mfaRequiredFor(ctx, id, u.Super) {
			state = StateActive
		}
		if raw, sess, e = s.CreateSession(ctx, tx, NewSession{UserID: id, State: state, AMR: []string{"pwd"}}, meta); e != nil {
			return e
		}
		if state == StateActive { // this is a completed login: history, known device, last_login_at (mayLinkByEmail reads it)
			if _, e = s.completeLogin(ctx, tx, u, "password", meta); e != nil {
				return e
			}
		}
		return s.audit(ctx, tx, "auth.invitation_accepted", "user", id, nil)
	})
	return raw, sess, err
}

func (s *Service) RequestEmailChange(ctx context.Context, userID uuid.UUID, newEmail string) error {
	var ok bool
	if newEmail, ok = validate.NormalizeEmail(newEmail); !ok {
		return apierr.Validation(apierr.Field("/new_email", "invalid_format", "Invalid email"))
	}
	exists, err := s.q().UserEmailExists(ctx, newEmail)
	if err != nil {
		return err
	}
	if exists {
		return apierr.AlreadyExists("")
	}
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return err
	}
	tok := randToken(32)
	if err := s.inTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		if e := q.EmailChangeDeleteOpen(ctx, userID); e != nil {
			return e
		}
		if e := q.EmailChangeInsert(ctx, store.EmailChangeInsertParams{UserID: userID, NewEmail: newEmail, TokenHash: sha([]byte(tok)), ExpiresAt: s.now().Add(24 * time.Hour)}); e != nil {
			return e
		}
		return s.audit(ctx, tx, "auth.email_change_requested", "user", userID, nil)
	}); err != nil {
		return err
	}
	// The notice to the old address is secondary to the confirmation link below: logged and counted, not returned.
	besteffort.Do(wklog.WithLogger(ctx, s.Log), besteffort.OpEmailChangeNotice,
		s.Mailer.Send(ctx, u.Email, "auth.email_change_notice", map[string]any{}),
		"user_id", userID.String(), "template", "auth.email_change_notice")
	return s.SendLink(ctx, newEmail, "auth.email_change_confirm", "/email", tok)
}

func (s *Service) ConfirmEmailChange(ctx context.Context, token string, meta ReqMeta) error {
	if ok, retry, err := s.Hit(ctx, "oneshot", throttleKey(meta.IP), 10, time.Hour); err != nil {
		return err
	} else if !ok {
		return apierr.RateLimited(retrySecs(retry))
	}
	return s.inTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		open := sha([]byte(token))
		uid, err := q.EmailChangeOpenUser(ctx, store.EmailChangeOpenUserParams{TokenHash: open, Now: s.now()})
		if err != nil {
			if db.IsNoRows(err) {
				return apierr.New("invalid_token")
			}
			return err
		}
		st, err := q.UserLockStatus(ctx, uid)
		if err != nil {
			return err
		}
		if st != "active" {
			return apierr.New("account_locked")
		}
		// Re-checked under the lock: a lock, disable or reset that committed meanwhile voided the token.
		ec, err := q.EmailChangeUse(ctx, store.EmailChangeUseParams{TokenHash: open, Now: s.now()})
		if err != nil {
			if db.IsNoRows(err) {
				return apierr.New("invalid_token")
			}
			return err
		}
		if err = q.UserSetEmail(ctx, store.UserSetEmailParams{ID: ec.UserID, Email: ec.NewEmail}); err != nil {
			return apierr.AlreadyExists("")
		}
		if err := s.audit(asUser(ctx, ec.UserID, meta), tx, "auth.email_changed", "user", ec.UserID, nil); err != nil {
			return err
		}
		return s.SecurityNotice(ctx, tx, ec.UserID, "security.email_changed")
	})
}
