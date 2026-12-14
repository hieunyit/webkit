package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pquerna/otp/totp"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Integration tests need Postgres: WEBKIT_TEST_DB_URL=postgres://postgres:x@localhost:55432/t
type fixture struct {
	s    *Service
	pool *pgxpool.Pool
	now  *time.Time
	mu   sync.Mutex
	mail []string
	ctx  context.Context
}

func (f *fixture) Send(_ context.Context, to, tpl string, data map[string]any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mail = append(f.mail, tpl+"|"+to)
	if l, ok := data["link"].(string); ok {
		f.mail = append(f.mail, "link|"+l)
	}
	return nil
}

func (f *fixture) lastLinkToken() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.mail) - 1; i >= 0; i-- {
		if strings.HasPrefix(f.mail[i], "link|") {
			return f.mail[i][strings.LastIndex(f.mail[i], "/")+1:]
		}
	}
	return ""
}

func gooseUp(t *testing.T, path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	s = s[strings.Index(s, "-- +goose Up")+len("-- +goose Up"):]
	if i := strings.Index(s, "-- +goose Down"); i >= 0 {
		s = s[:i]
	}
	return s
}

func newFixture(t *testing.T) *fixture {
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
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS core CASCADE`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS core CASCADE`) })
	for _, p := range []string{"../../migrations/core/202612010000_init.sql", "../../migrations/core/202612010002_auth.sql", "../../migrations/core/202612111400_spec_contract_columns.sql"} {
		if _, err := pool.Exec(ctx, gooseUp(t, p)); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	ring, _ := ParseKeyring("1:" + "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=")
	now := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	f := &fixture{pool: pool, now: &now, ctx: ctx}
	cfg := Config{BaseURL: "https://app.example.com", SystemName: "Webkit", TokenPrefix: "wk", MFARequired: true, APITokens: true,
		TOTPKeys: ring, CSRFKey: randBytes(32)}
	s, err := NewService(pool, db.Tx{Pool: pool}, cfg, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})))
	if err != nil {
		t.Fatal(err)
	}
	s.Clock = module.ClockFunc(func() time.Time { return *f.now })
	s.Mailer = f
	f.s = s
	return f
}

const goodPW = "correct horse battery staple"

func (f *fixture) user(t *testing.T, email, status string) uuid.UUID {
	var id uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO core.users(email,name,status) VALUES($1,'T',$2) RETURNING id`, email, status).Scan(&id); err != nil {
		t.Fatal(err)
	}
	h, _ := HashPassword(goodPW)
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO core.credentials(user_id,password_hash) VALUES($1,$2)`, id, h); err != nil {
		t.Fatal(err)
	}
	return id
}

// withTOTP enrols and confirms a TOTP factor directly; returns the secret.
func (f *fixture) withTOTP(t *testing.T, id uuid.UUID, email string) string {
	fid, _, secret, err := f.s.CreateTOTPFactor(f.ctx, f.pool, id, email, "t")
	if err != nil {
		t.Fatal(err)
	}
	code, _ := totp.GenerateCode(secret, *f.now)
	if ok, err := f.s.ConfirmTOTPFactor(f.ctx, id, fid, code); err != nil || !ok {
		t.Fatalf("confirm: %v %v", ok, err)
	}
	return secret
}

func (f *fixture) code(secret string, off time.Duration) string {
	c, _ := totp.GenerateCode(secret, f.now.Add(off))
	return c
}

func errCode(err error) string {
	var e *apierr.Error
	if errors.As(err, &e) {
		return e.Code
	}
	if err == nil {
		return ""
	}
	return "other:" + err.Error()
}

var meta = ReqMeta{IP: "203.0.113.5", UserAgent: "UA/1"}

func TestAUTH01_05_LoginTwoStepAndNoEnumeration(t *testing.T) {
	f := newFixture(t)
	f.user(t, "ok@x.vn", "active")
	f.user(t, "locked@x.vn", "disabled")
	cases := []struct{ name, email, pw, want string }{
		{"wrong password", "ok@x.vn", "nope-nope-nope", "invalid_credentials"},
		{"unknown email same error", "ghost@x.vn", goodPW, "invalid_credentials"},
		{"unknown email wrong pw same error", "ghost@x.vn", "nope", "invalid_credentials"},
		{"empty", "", "", "invalid_credentials"},
		{"locked with wrong pw is NOT revealed", "locked@x.vn", "wrong-wrong-wrong", "invalid_credentials"},
		{"locked with right pw", "locked@x.vn", goodPW, "account_locked"},
	}
	for i, c := range cases {
		m := ReqMeta{IP: fmt.Sprintf("198.51.100.%d", i+1)}
		_, _, err := f.s.Login(f.ctx, c.email, c.pw, m)
		if errCode(err) != c.want {
			t.Errorf("%s: got %q want %q", c.name, errCode(err), c.want)
		}
	}
	// step 1 ok with MFA required and none enrolled -> enrollment session
	raw, sess, err := f.s.Login(f.ctx, "OK@x.vn", goodPW, meta)
	if err != nil || raw == "" || sess.State != StateEnrollment {
		t.Fatalf("expected enrollment session, got %v %v", sess, err)
	}
	var stored int
	f.pool.QueryRow(f.ctx, `SELECT count(*) FROM core.sessions WHERE encode(id_hash,'escape') = $1`, raw).Scan(&stored)
	if stored != 0 {
		t.Error("raw session id must never be stored")
	}
}

func TestAUTH05_UnknownAccountDoesSameArgonWork(t *testing.T) {
	f := newFixture(t)
	f.user(t, "ok@x.vn", "active")
	measure := func(email string, ip string) time.Duration {
		st := time.Now()
		_, _, _ = f.s.Login(f.ctx, email, "wrong-wrong-wrong", ReqMeta{IP: ip})
		return time.Since(st)
	}
	measure("ok@x.vn", "192.0.2.1") // warm up
	// The fastest run is what the work costs; a busy CI machine only adds to the others.
	known, unknown := time.Hour, time.Hour
	for i := 0; i < 4; i++ {
		known = min(known, measure("ok@x.vn", fmt.Sprintf("192.0.2.%d", 10+i)))
		unknown = min(unknown, measure("ghost@x.vn", fmt.Sprintf("192.0.2.%d", 20+i)))
	}
	ratio := float64(unknown) / float64(known)
	if ratio < 0.5 || ratio > 2 {
		t.Errorf("unknown-account login must cost about the same as a wrong password: known=%v unknown=%v", known, unknown)
	}
	if unknown < 5*time.Millisecond {
		t.Errorf("unknown account skipped Argon2 (%v)", unknown)
	}
}

func TestAUTH04_ProgressiveDelayAndIPRate(t *testing.T) {
	f := newFixture(t)
	f.user(t, "v@x.vn", "active")
	ip := ReqMeta{IP: "203.0.113.77"}
	for i := 1; i <= 2; i++ {
		if _, _, err := f.s.Login(f.ctx, "v@x.vn", "bad-bad-bad-bad", ip); errCode(err) != "invalid_credentials" {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	// 3rd failure sets a 1 s delay; the 4th immediate attempt is throttled even with the CORRECT password
	_, _, _ = f.s.Login(f.ctx, "v@x.vn", "bad-bad-bad-bad", ip)
	_, _, err := f.s.Login(f.ctx, "v@x.vn", goodPW, ip)
	var e *apierr.Error
	if !errors.As(err, &e) || e.Code != "rate_limited" || e.Header.Get("Retry-After") == "" {
		t.Fatalf("expected rate_limited with Retry-After, got %v", err)
	}
	// another IP is not affected (counter is per account+IP) and no hard lock: correct password works
	if _, _, err := f.s.Login(f.ctx, "v@x.vn", goodPW, ReqMeta{IP: "203.0.113.78"}); err != nil {
		t.Fatalf("other IP must still log in: %v", err)
	}
	// delay passes (DB clock): rewind next_allowed_at; success clears the counter
	f.pool.Exec(f.ctx, `UPDATE core.auth_throttle SET next_allowed_at = now() - interval '1 second'`)
	if _, _, err := f.s.Login(f.ctx, "v@x.vn", goodPW, ip); err != nil {
		t.Fatalf("after the delay the account is not locked: %v", err)
	}
	var n int
	f.pool.QueryRow(f.ctx, `SELECT count(*) FROM core.auth_throttle WHERE scope='acct_ip'`).Scan(&n)
	if n != 0 {
		t.Error("success must clear the (account, IP) counter")
	}
	// 20/min/IP: the 21st request from one IP is rejected regardless of the account
	burst := ReqMeta{IP: "203.0.113.99"}
	var limited int
	for i := 0; i < 25; i++ {
		_, _, err := f.s.Login(f.ctx, fmt.Sprintf("u%d@x.vn", i), "x", burst)
		if errCode(err) == "rate_limited" {
			limited++
		}
	}
	if limited < 4 {
		t.Errorf("expected >=4 rate_limited of 25 from one IP, got %d", limited)
	}
}

func TestAUTH02_06_MFAFlowRotationReplayAndAttempts(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "m@x.vn", "active")
	secret := f.withTOTP(t, id, "m@x.vn")
	*f.now = f.now.Add(60 * time.Second) // new step so the enrol code is not "last used"

	raw, sess, err := f.s.Login(f.ctx, "m@x.vn", goodPW, meta)
	if err != nil || sess.State != StatePendingMFA {
		t.Fatalf("want pending_mfa: %v %v", sess, err)
	}
	// wrong code x4 keeps session; 5th destroys it -> session_expired; 6th gets nothing (session gone)
	for i := 1; i <= 4; i++ {
		if _, _, err := f.s.VerifyMFA(f.ctx, sess, MFAInput{Code: "000000"}, meta); errCode(err) != "invalid_credentials" {
			t.Fatalf("wrong code %d: %v", i, err)
		}
	}
	if _, _, err := f.s.VerifyMFA(f.ctx, sess, MFAInput{Code: "000000"}, meta); errCode(err) != "session_expired" {
		t.Fatalf("5th wrong must destroy the session: %v", err)
	}
	if _, err := f.s.LookupSession(f.ctx, raw, false); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("session must be gone, got %v", err)
	}

	// SEC-REV M2: the per-user delay now applies; simulate waiting it out
	f.pool.Exec(f.ctx, `DELETE FROM core.auth_throttle WHERE scope='mfa_user'`)
	// correct flow: id rotates, replay of the same code is refused
	raw, sess, _ = f.s.Login(f.ctx, "m@x.vn", goodPW, ReqMeta{IP: "203.0.113.6", UserAgent: "UA/1"})
	code := f.code(secret, 0)
	raw2, active, err := f.s.VerifyMFA(f.ctx, sess, MFAInput{Code: code}, meta)
	if err != nil || active.State != StateActive {
		t.Fatalf("verify: %v", err)
	}
	if raw2 == raw {
		t.Fatal("session id must change after MFA (AUTH-06)")
	}
	if _, err := f.s.LookupSession(f.ctx, raw, false); !errors.Is(err, ErrSessionInvalid) {
		t.Fatal("old session id must be dead")
	}
	_, sess2, _ := f.s.Login(f.ctx, "m@x.vn", goodPW, ReqMeta{IP: "203.0.113.7"})
	if _, _, err := f.s.VerifyMFA(f.ctx, sess2, MFAInput{Code: code}, meta); errCode(err) != "invalid_credentials" {
		t.Fatalf("replayed TOTP code must be rejected, got %v", err)
	}
	// previous step is also refused (step <= last used)
	if _, _, err := f.s.VerifyMFA(f.ctx, sess2, MFAInput{Code: f.code(secret, -30*time.Second)}, meta); errCode(err) != "invalid_credentials" {
		t.Fatalf("older step must be rejected, got %v", err)
	}
	// next step is accepted
	*f.now = f.now.Add(30 * time.Second)
	if _, _, err := f.s.VerifyMFA(f.ctx, sess2, MFAInput{Code: f.code(secret, 0)}, meta); err != nil {
		t.Fatalf("fresh step must pass: %v", err)
	}
}

func TestAUTH02_EnrollmentRecoveryCodesAndLastFactor(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "e@x.vn", "active")
	_, sess, _ := f.s.Login(f.ctx, "e@x.vn", goodPW, meta)
	uri, secret, err := f.s.EnrollMFA(f.ctx, sess)
	if err != nil || !strings.HasPrefix(uri, "otpauth://totp/") {
		t.Fatalf("enroll: %v %q", err, uri)
	}
	var enc []byte
	f.pool.QueryRow(f.ctx, `SELECT secret_enc FROM core.mfa_factors WHERE user_id=$1`, id).Scan(&enc)
	if strings.Contains(string(enc), secret) || len(enc) == 0 {
		t.Fatal("TOTP secret must be stored encrypted (AUTH-02)")
	}
	if _, _, _, err := f.s.ConfirmMFA(f.ctx, sess, "000000", meta); errCode(err) != "invalid_credentials" {
		t.Fatalf("bad confirm: %v", err)
	}
	raw, active, codes, err := f.s.ConfirmMFA(f.ctx, sess, f.code(secret, 0), meta)
	if err != nil || active.State != StateActive || raw == "" {
		t.Fatalf("confirm: %v", err)
	}
	if len(codes) != 10 {
		t.Fatalf("want 10 recovery codes, got %d", len(codes))
	}
	// recovery code is single use
	_, s2, _ := f.s.Login(f.ctx, "e@x.vn", goodPW, ReqMeta{IP: "203.0.113.50"})
	if _, _, err := f.s.VerifyMFA(f.ctx, s2, MFAInput{RecoveryCode: strings.ToUpper(codes[0])}, meta); err != nil {
		t.Fatalf("recovery code: %v", err)
	}
	_, s3, _ := f.s.Login(f.ctx, "e@x.vn", goodPW, ReqMeta{IP: "203.0.113.51"})
	if _, _, err := f.s.VerifyMFA(f.ctx, s3, MFAInput{RecoveryCode: codes[0]}, meta); errCode(err) != "invalid_credentials" {
		t.Fatalf("recovery code reuse must fail: %v", err)
	}
	// the last factor cannot be removed; a second one can be, then the first becomes last
	fs, _ := f.s.ListFactors(f.ctx, id)
	if err := f.s.DeleteFactor(f.ctx, f.pool, id, fs[0].ID); errCode(err) != "in_use" {
		t.Fatalf("last factor must be in_use: %v", err)
	}
	// 10 devices maximum
	for i := 0; i < 9; i++ {
		if _, _, _, err := f.s.CreateTOTPFactor(f.ctx, f.pool, id, "e@x.vn", "d"); err != nil {
			t.Fatalf("factor %d: %v", i, err)
		}
	}
	if _, _, _, err := f.s.CreateTOTPFactor(f.ctx, f.pool, id, "e@x.vn", "d"); err == nil {
		t.Error("11th factor must be refused (AUTH-17 limit)")
	}
}

func TestAUTH06_SessionTimeoutsAndBackground(t *testing.T) {
	f := newFixture(t)
	f.user(t, "s@x.vn", "active")
	f.s.Cfg.MFARequired = false
	raw, sess, err := f.s.Login(f.ctx, "s@x.vn", goodPW, meta)
	if err != nil || sess.State != StateActive {
		t.Fatalf("login without MFA when not required: %v %v", sess, err)
	}
	if _, err := f.s.LookupSession(f.ctx, raw, false); err != nil {
		t.Fatal(err)
	}
	// background requests do not extend idle time
	*f.now = f.now.Add(20 * time.Minute)
	if _, err := f.s.LookupSession(f.ctx, raw, true); err != nil {
		t.Fatal(err)
	}
	*f.now = f.now.Add(15 * time.Minute) // 35 min since the last *real* activity? (last_seen was login time)
	if _, err := f.s.LookupSession(f.ctx, raw, false); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("idle 35 min must expire: %v", err)
	}
	// activity keeps it alive until the 12 h absolute limit
	raw, _, _ = f.s.Login(f.ctx, "s@x.vn", goodPW, ReqMeta{IP: "203.0.113.60"})
	start := *f.now
	for i := 0; i < 40; i++ {
		*f.now = f.now.Add(29 * time.Minute)
		if _, err := f.s.LookupSession(f.ctx, raw, false); err != nil {
			if f.now.Sub(start) < 12*time.Hour {
				t.Fatalf("active session died early after %v: %v", f.now.Sub(start), err)
			}
			return
		}
	}
	t.Fatal("absolute 12 h limit not enforced")
}

func TestAUTH07_ReauthenticateWindowAndRateLimit(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "r@x.vn", "active")
	secret := f.withTOTP(t, id, "r@x.vn")
	*f.now = f.now.Add(60 * time.Second)
	_, sess, _ := f.s.Login(f.ctx, "r@x.vn", goodPW, meta)
	_, active, err := f.s.VerifyMFA(f.ctx, sess, MFAInput{Code: f.code(secret, 0)}, meta)
	if err != nil {
		t.Fatal(err)
	}
	if active.Elevated(f.s.now()) {
		t.Fatal("not elevated by default")
	}
	*f.now = f.now.Add(30 * time.Second)
	until, err := f.s.Reauthenticate(f.ctx, active, MFAInput{Code: f.code(secret, 0)}, "")
	if err != nil || until.Sub(f.s.now()) != 15*time.Minute {
		t.Fatalf("reauth: %v %v", until, err)
	}
	cur, _ := f.s.LookupSession(f.ctx, "", false)
	_ = cur
	var el *time.Time
	f.pool.QueryRow(f.ctx, `SELECT elevated_until FROM core.sessions WHERE id_hash=$1`, active.IDHash).Scan(&el)
	if el == nil {
		t.Fatal("elevated_until not stored")
	}
	// max 5 attempts / 15 min / account (wrong codes count)
	got := ""
	for i := 0; i < 7; i++ {
		_, err := f.s.Reauthenticate(f.ctx, active, MFAInput{Code: "000000"}, "")
		got = errCode(err)
	}
	if got != "rate_limited" {
		t.Errorf("6th+ attempt must be rate_limited, got %s", got)
	}
}

func TestAUTH13_RevokeAndPasswordChange(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	id := f.user(t, "p@x.vn", "active")
	rawA, a, _ := f.s.Login(f.ctx, "p@x.vn", goodPW, ReqMeta{IP: "203.0.113.1"})
	rawB, _, _ := f.s.Login(f.ctx, "p@x.vn", goodPW, ReqMeta{IP: "203.0.113.2"})
	cases := []struct{ name, cur, next, want string }{
		{"wrong current", "bad", "another-long-password-1", "invalid_credentials"},
		{"too short", goodPW, "short", "validation_failed"},
		{"breached", goodPW, "password123456", "validation_failed"},
		{"common", goodPW, "iloveyou1", "validation_failed"},
	}
	for _, c := range cases {
		if err := f.s.ChangePassword(f.ctx, a, c.cur, c.next); errCode(err) != c.want && (c.want != "validation_failed" || (errCode(err) != "breached_password" && errCode(err) != "weak_password")) {
			t.Errorf("%s: got %q", c.name, errCode(err))
		}
	}
	if err := f.s.ChangePassword(f.ctx, a, goodPW, "another-long-password-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.LookupSession(f.ctx, rawA, false); err != nil {
		t.Error("current session must survive a password change")
	}
	if _, err := f.s.LookupSession(f.ctx, rawB, false); !errors.Is(err, ErrSessionInvalid) {
		t.Error("other sessions must be revoked immediately (AUTH-13)")
	}
	n, err := f.s.RevokeUserSessions(f.ctx, f.pool, id, nil)
	if err != nil || n != 1 {
		t.Fatalf("revoke all: %d %v", n, err)
	}
}

func TestAUTH09_10_11_OneTimeLinks(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	id := f.user(t, "l@x.vn", "active")

	// reset request: unknown and known email both succeed silently; only known sends mail
	if err := f.s.RequestPasswordReset(f.ctx, "ghost@x.vn", meta); err != nil {
		t.Fatal(err)
	}
	if len(f.mail) != 0 {
		t.Fatal("no mail for unknown email")
	}
	if err := f.s.RequestPasswordReset(f.ctx, "l@x.vn", meta); err != nil {
		t.Fatal(err)
	}
	tok := f.lastLinkToken()
	if tok == "" {
		t.Fatal("reset mail with link expected")
	}
	if _, _, err := f.s.ResetPassword(f.ctx, tok, "short", meta); errCode(err) != "validation_failed" {
		t.Fatalf("weak new password: %v", err)
	}
	raw, _, _ := f.s.Login(f.ctx, "l@x.vn", goodPW, ReqMeta{IP: "203.0.113.31"})
	if _, sess, err := f.s.ResetPassword(f.ctx, tok, "brand-new-password-77", meta); err != nil || sess != nil {
		t.Fatalf("reset: %v %v", sess, err)
	}
	if _, err := f.s.LookupSession(f.ctx, raw, false); !errors.Is(err, ErrSessionInvalid) {
		t.Error("reset must revoke all sessions")
	}
	if _, _, err := f.s.ResetPassword(f.ctx, tok, "brand-new-password-88", meta); errCode(err) != "invalid_token" {
		t.Errorf("token is single use: %v", err)
	}
	// expiry 30 min
	f.s.RequestPasswordReset(f.ctx, "l@x.vn", ReqMeta{IP: "203.0.113.40"})
	tok2 := f.lastLinkToken()
	f.pool.Exec(f.ctx, `UPDATE core.password_resets SET expires_at = $1`, f.now.Add(-time.Minute))
	if _, _, err := f.s.ResetPassword(f.ctx, tok2, "brand-new-password-99", meta); errCode(err) != "invalid_token" {
		t.Errorf("expired token: %v", err)
	}
	// 3 requests/hour/email
	f.mail = nil
	for i := 0; i < 6; i++ {
		f.s.RequestPasswordReset(f.ctx, "l@x.vn", meta)
	}
	if n := strings.Count(strings.Join(f.mail, ","), "auth.password_reset"); n > 3 {
		t.Errorf("reset requests must be limited to 3/h, mailed %d", n)
	}

	// AUTH-10 invitation: 72 h, then MFA enrolment session
	var inv uuid.UUID
	f.pool.QueryRow(f.ctx, `INSERT INTO core.users(email,name,status) VALUES('inv@x.vn','','invited') RETURNING id`).Scan(&inv)
	itok, err := f.s.IssueInvitation(f.ctx, f.pool, inv)
	if err != nil {
		t.Fatal(err)
	}
	f.s.Cfg.MFARequired = true
	_, sess, err := f.s.AcceptInvitation(f.ctx, itok, "invited-user-password", "Inv", meta)
	if err != nil || sess.State != StateEnrollment {
		t.Fatalf("invitation: %v %v", sess, err)
	}
	if _, _, err := f.s.AcceptInvitation(f.ctx, itok, "invited-user-password", "Inv", meta); errCode(err) != "invalid_token" {
		t.Errorf("invitation single use: %v", err)
	}
	// AUTH-11: reset MFA voids password+factors+sessions and yields a reactivation token
	f.withTOTP(t, id, "l@x.vn")
	var rtok string
	if err := f.s.Do(f.ctx, func(tx pgx.Tx) error { var e error; rtok, e = f.s.ResetMFA(f.ctx, tx, id); return e }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Login(f.ctx, "l@x.vn", "brand-new-password-77", ReqMeta{IP: "203.0.113.90"}); errCode(err) != "invalid_credentials" {
		t.Errorf("old password must be void after MFA reset: %v", err)
	}
	if has, _ := f.s.HasConfirmedFactor(f.ctx, id); has {
		t.Error("factors must be wiped")
	}
	_, sess, err = f.s.ResetPassword(f.ctx, rtok, "after-reset-password-1", meta)
	if err != nil || sess == nil || sess.State != StateEnrollment {
		t.Fatalf("reactivation must lead to MFA enrolment: %v %v", sess, err)
	}
}

func TestAUTH15_APITokens(t *testing.T) {
	f := newFixture(t)
	uid := f.user(t, "t@x.vn", "active")
	sa := uuid.New()
	now := f.s.now()
	cases := []struct {
		name, owner string
		id          uuid.UUID
		days        int
		wantErr     bool
	}{
		{"personal 90d ok", OwnerUser, uid, 90, false},
		{"personal 91d refused", OwnerUser, uid, 91, true},
		{"service account 365d ok", OwnerServiceAccount, sa, 365, false},
		{"service account 366d refused", OwnerServiceAccount, sa, 366, true},
		{"already expired refused", OwnerUser, uid, -1, true},
	}
	for _, c := range cases {
		_, _, err := f.s.IssueToken(f.ctx, f.pool, IssueTokenParams{OwnerType: c.owner, OwnerID: c.id, Name: "n", ExpiresAt: now.AddDate(0, 0, c.days)})
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err=%v", c.name, err)
		}
	}
	raw, tok, err := f.s.IssueToken(f.ctx, f.pool, IssueTokenParams{OwnerType: OwnerUser, OwnerID: uid, Name: "ci", Permissions: []string{"x:read"}, ExpiresAt: now.AddDate(0, 0, 30)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(raw, "wk_") || len(raw) != 3+32 {
		t.Fatalf("format <prefix>_<32>: %q", raw)
	}
	var stored []byte
	f.pool.QueryRow(f.ctx, `SELECT token_hash FROM core.api_tokens WHERE id=$1`, tok.ID).Scan(&stored)
	if strings.Contains(string(stored), raw[3:]) || len(stored) != 32 {
		t.Fatal("only the hash may be stored")
	}
	info, err := f.s.VerifyToken(f.ctx, raw)
	if err != nil || info.OwnerID != uid || len(info.Permissions) != 1 {
		t.Fatalf("verify: %v %+v", err, info)
	}
	for _, bad := range []string{"", "wk_" + strings.Repeat("a", 32), "xx_" + raw[3:], raw + "a", raw[:len(raw)-1]} {
		if _, err := f.s.VerifyToken(f.ctx, bad); errCode(err) != "unauthenticated" {
			t.Errorf("%q must be 401: %v", bad, err)
		}
	}
	// disabled owner -> every token is 401 (mandatory security test)
	f.pool.Exec(f.ctx, `UPDATE core.users SET status='disabled' WHERE id=$1`, uid)
	if _, err := f.s.VerifyToken(f.ctx, raw); errCode(err) != "unauthenticated" {
		t.Errorf("token of a disabled user must be rejected: %v", err)
	}
	f.pool.Exec(f.ctx, `UPDATE core.users SET status='active' WHERE id=$1`, uid)
	if _, err := f.s.VerifyToken(f.ctx, raw); err != nil {
		t.Fatal(err)
	}
	// expiry and revocation
	*f.now = f.now.AddDate(0, 0, 31)
	f.pool.Exec(f.ctx, `UPDATE core.api_tokens SET expires_at = $2 WHERE id=$1`, tok.ID, f.now.Add(-24*time.Hour))
	if _, err := f.s.VerifyToken(f.ctx, raw); errCode(err) != "unauthenticated" {
		t.Error("expired token must be rejected")
	}
	raw2, t2, _ := f.s.IssueToken(f.ctx, f.pool, IssueTokenParams{OwnerType: OwnerUser, OwnerID: uid, Name: "x", ExpiresAt: f.s.now().AddDate(0, 0, 5)})
	if err := f.s.RevokeToken(f.ctx, f.pool, OwnerUser, uuid.New(), t2.ID); errCode(err) != "not_found" {
		t.Error("cannot revoke someone else's token")
	}
	f.s.RevokeToken(f.ctx, f.pool, OwnerUser, uid, t2.ID)
	if _, err := f.s.VerifyToken(f.ctx, raw2); errCode(err) != "unauthenticated" {
		t.Error("revoked token must be rejected")
	}
	// service account hook
	rawSA, _, _ := f.s.IssueToken(f.ctx, f.pool, IssueTokenParams{OwnerType: OwnerServiceAccount, OwnerID: sa, Name: "sa"})
	f.s.ServiceAccountActive = func(context.Context, uuid.UUID) (bool, error) { return false, nil }
	if _, err := f.s.VerifyToken(f.ctx, rawSA); errCode(err) != "unauthenticated" {
		t.Error("disabled service account must be rejected")
	}
}

func TestAUTH08_MiddlewareSessionCSRFAndActor(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	f.user(t, "c@x.vn", "active")
	raw, sess, _ := f.s.Login(f.ctx, "c@x.vn", goodPW, meta)
	var gotActor module.Actor
	var hasActor bool
	h := f.s.Middleware(httpHandler(func(ctx context.Context) { gotActor, hasActor = module.ActorFrom(ctx) }))
	cases := []struct {
		name, method, origin, csrf string
		want                       int
		actor                      bool
	}{
		{"GET needs no csrf", "GET", "", "", 200, true},
		{"POST without csrf -> 403", "POST", "https://app.example.com", "", 403, false},
		{"POST wrong csrf -> 403", "POST", "https://app.example.com", "zzz", 403, false},
		{"POST good csrf, bad origin -> 403", "POST", "https://evil.io", f.s.CSRFToken(sess), 403, false},
		{"POST good csrf, no origin -> 403", "POST", "", f.s.CSRFToken(sess), 403, false},
		{"POST good csrf + origin", "POST", "https://app.example.com", f.s.CSRFToken(sess), 200, true},
	}
	for _, c := range cases {
		gotActor, hasActor = module.Actor{}, false
		r := newReq(c.method, "/api/v1/things", raw)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if c.csrf != "" {
			r.Header.Set("Csrf-Token", c.csrf)
		}
		w := serve(h, r)
		if w != c.want || hasActor != c.actor {
			t.Errorf("%s: status %d actor %v want %d/%v", c.name, w, hasActor, c.want, c.actor)
		}
	}
	if gotActor.SubjectType != "user" || gotActor.ID == uuid.Nil {
		t.Errorf("actor not populated: %+v", gotActor)
	}
}
