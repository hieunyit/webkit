package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// M2: MFA failures count per user across sessions; re-logging in does not reset them.
func TestSECREV_M2_MFAFailuresPerUser(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "m2@x.vn", "active")
	secret := f.withTOTP(t, id, "m2@x.vn")
	*f.now = f.now.Add(60 * time.Second)
	_, sess, err := f.s.Login(f.ctx, "m2@x.vn", goodPW, meta)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 5; i++ {
		f.s.VerifyMFA(f.ctx, sess, MFAInput{Code: "000000"}, meta)
	}
	// fresh login from another IP: even the right code is throttled for this user
	_, sess2, err := f.s.Login(f.ctx, "m2@x.vn", goodPW, ReqMeta{IP: "198.51.100.9"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.VerifyMFA(f.ctx, sess2, MFAInput{Code: f.code(secret, 0)}, meta); errCode(err) != "rate_limited" {
		t.Fatalf("per-user MFA throttle expected, got %v", err)
	}
	// the delay is progressive, not a hard lock: clearing the delay lets the right code through
	f.pool.Exec(f.ctx, `UPDATE core.auth_throttle SET next_allowed_at = now() - interval '1 second' WHERE scope='mfa_user'`)
	if _, _, err := f.s.VerifyMFA(f.ctx, sess2, MFAInput{Code: f.code(secret, 0)}, meta); err != nil {
		t.Fatalf("after the delay the right code must pass: %v", err)
	}
	var n int
	f.pool.QueryRow(f.ctx, `SELECT count(*) FROM core.auth_throttle WHERE scope='mfa_user'`).Scan(&n)
	if n != 0 {
		t.Error("counter must reset after success")
	}
}

// L7: PUT /me/password throttles current_password guesses per user.
func TestSECREV_L7_ChangePasswordThrottled(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	id := f.user(t, "l7@x.vn", "active")
	_, a, err := f.s.Login(f.ctx, "l7@x.vn", goodPW, meta)
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for i := 0; i < 7; i++ {
		got = errCode(f.s.ChangePassword(f.ctx, a, "wrong-wrong-wrong", "another-long-password-1"))
	}
	if got != "rate_limited" {
		t.Fatalf("want rate_limited, got %s (%v)", got, id)
	}
}

// L4: a WebAuthn reauth challenge is single use, whatever the outcome.
func TestSECREV_L4_WebAuthnChallengeCleared(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	f.user(t, "l4@x.vn", "active")
	_, a, _ := f.s.Login(f.ctx, "l4@x.vn", goodPW, meta)
	if err := f.s.SetPending(f.ctx, a, map[string]any{"webauthn_login": map[string]any{"challenge": "abc"}}); err != nil {
		t.Fatal(err)
	}
	f.s.Reauthenticate(f.ctx, a, MFAInput{WebAuthn: []byte(`{"id":"x"}`)}, "")
	var p string
	f.pool.QueryRow(f.ctx, `SELECT coalesce(pending->>'webauthn_login','<null>') FROM core.sessions WHERE id_hash=$1`, a.IDHash).Scan(&p)
	if p != "<null>" {
		t.Fatalf("challenge must be cleared, got %q", p)
	}
}

// Reactivation link (AUTH-11): MFA reset mails /reactivate/<token>; it sets a new password and opens MFA enrolment,
// is single use, and the ordinary /reset path keeps working.
func TestSECREV_Reactivate_LinkPath(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "re@x.vn", "active")
	f.withTOTP(t, id, "re@x.vn")
	var tok string
	if err := f.s.Do(f.ctx, func(tx pgx.Tx) error { var e error; tok, e = f.s.ResetMFA(f.ctx, tx, id); return e }); err != nil {
		t.Fatal(err)
	}
	if err := f.s.SendLink(f.ctx, "re@x.vn", "auth.mfa_reset", "/reactivate", tok); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(f.mail, ",")
	if !strings.Contains(joined, "link|https://app.example.com/reactivate/"+tok) {
		t.Fatalf("link must point to /reactivate/<token>: %s", joined)
	}
	var kind string
	f.pool.QueryRow(f.ctx, `SELECT kind FROM core.password_resets WHERE user_id=$1 AND used_at IS NULL`, id).Scan(&kind)
	if kind != "reactivate" {
		t.Fatalf("kind %q", kind)
	}
	if _, _, err := f.s.ResetPassword(f.ctx, tok, "short", meta); errCode(err) != "validation_failed" {
		t.Fatalf("weak password: %v", err)
	}
	raw, sess, err := f.s.ResetPassword(f.ctx, f.lastLinkToken(), "after-reactivate-password-1", meta)
	if err != nil || sess == nil || sess.State != StateEnrollment || raw == "" {
		t.Fatalf("reactivation must open an enrolment session: %v %v", sess, err)
	}
	if _, _, err := f.s.ResetPassword(f.ctx, tok, "after-reactivate-password-2", meta); errCode(err) != "invalid_token" {
		t.Fatalf("single use: %v", err)
	}
	// finish enrolment: new factor, then an active session
	_, secret, err := f.s.EnrollMFA(f.ctx, sess)
	if err != nil {
		t.Fatal(err)
	}
	*f.now = f.now.Add(60 * time.Second)
	_, act, codes, err := f.s.ConfirmMFA(f.ctx, sess, f.code(secret, 0), meta)
	if err != nil || act.State != StateActive || len(codes) == 0 {
		t.Fatalf("enrolment after reactivation: %v %v", act, err)
	}
}
