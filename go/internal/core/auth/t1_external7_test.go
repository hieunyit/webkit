package auth

import (
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Regression tests of docs/internal/review-ext/EXTERNAL-7.md section 2 and 4.5: each covers the attack and the legitimate path.

var t1Meta = ReqMeta{IP: "198.51.100.7", UserAgent: "t1"}

func (f *fixture) status(t *testing.T, id uuid.UUID) (s string) {
	t.Helper()
	if err := f.pool.QueryRow(f.ctx, `SELECT status FROM core.users WHERE id=$1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (f *fixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(f.ctx, q, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) count(t *testing.T, q string, args ...any) (n int) {
	t.Helper()
	if err := f.pool.QueryRow(f.ctx, q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// parallel runs fn n times at once and counts the error codes ("" = success).
func parallel(n int, fn func(i int) error) map[string]int {
	var mu sync.Mutex
	var wg sync.WaitGroup
	out := map[string]int{}
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			c := ""
			if err := fn(i); err != nil {
				if c = errCode(err); c == "" {
					c = err.Error()
				}
			}
			mu.Lock()
			out[c]++
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()
	return out
}

// 2.1: an open invitation must not unlock an account, nor open a local session with sso.mode=enforced.
func TestT_1_InvitationOnlyForInvitedUsers(t *testing.T) {
	f := newFixture(t)
	mode := "optional"
	f.s.Cfg.SSOMode = func() string { return mode }
	f.s.Cfg.BreakGlass = []string{"glass@corp.vn"}
	invite := func(email, status string) (uuid.UUID, string) {
		id := f.user(t, email, status)
		tok, err := f.s.IssueInvitation(f.ctx, f.pool, id)
		if err != nil {
			t.Fatal(err)
		}
		return id, tok
	}
	const pw = "another horse battery staple"
	for _, st := range []string{"locked", "disabled", "active"} {
		id, tok := invite(st+"@corp.vn", st)
		if _, _, err := f.s.AcceptInvitation(f.ctx, tok, pw, "X", t1Meta); errCode(err) != "invalid_token" {
			t.Errorf("%s user accepted an invitation: %v", st, err)
		}
		if got := f.status(t, id); got != st {
			t.Errorf("%s user became %s", st, got)
		}
		if n := f.count(t, `SELECT count(*) FROM core.sessions WHERE user_id=$1`, id); n != 0 {
			t.Errorf("%s user got a session", st)
		}
	}
	ann, tok := invite("ann@corp.vn", "invited")
	if _, sess, err := f.s.AcceptInvitation(f.ctx, tok, pw, "Ann", t1Meta); err != nil || sess == nil || f.status(t, ann) != "active" {
		t.Fatalf("invited user: %v", err)
	}
	if _, _, err := f.s.Login(f.ctx, "ann@corp.vn", pw, t1Meta); err != nil {
		t.Fatalf("login with the new password: %v", err)
	}

	mode = "enforced"
	bob, tok := invite("bob@corp.vn", "invited")
	if _, _, err := f.s.AcceptInvitation(f.ctx, tok, pw, "Bob", t1Meta); errCode(err) != "local_login_disabled" || f.status(t, bob) != "invited" {
		t.Fatalf("sso enforced: %v", err)
	}
	_, tok = invite("glass@corp.vn", "invited")
	if _, _, err := f.s.AcceptInvitation(f.ctx, tok, pw, "Glass", t1Meta); err != nil {
		t.Fatalf("break-glass account: %v", err)
	}
}

// 2.2: no session for a user that is not active, and a revoked session is not resurrected by a rotation.
func TestT_1_SessionNeedsActiveUser(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ann@corp.vn", "active")
	raw, sess, err := f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: id, State: StateActive}, t1Meta)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.LookupSession(f.ctx, raw, false); err != nil {
		t.Fatalf("active user: %v", err)
	}
	if _, _, err := f.s.RotateSession(f.ctx, sess, StateActive, nil, t1Meta); err != nil {
		t.Fatalf("first rotation: %v", err)
	}
	if _, _, err := f.s.RotateSession(f.ctx, sess, StateActive, nil, t1Meta); errCode(err) != "session_expired" {
		t.Fatalf("a session deleted meanwhile was rotated: %v", err)
	}
	raw, sess, _ = f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: id, State: StateActive}, t1Meta)
	f.exec(t, `UPDATE core.users SET status='locked' WHERE id=$1`, id)
	if _, _, err := f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: id, State: StateActive}, t1Meta); errCode(err) != "account_locked" {
		t.Fatalf("session created for a locked user: %v", err)
	}
	if _, _, err := f.s.RotateSession(f.ctx, sess, StateActive, nil, t1Meta); errCode(err) != "account_locked" {
		t.Fatalf("session rotated for a locked user: %v", err)
	}
	if _, err := f.s.LookupSession(f.ctx, raw, false); err == nil {
		t.Fatal("a locked user's session still resolves")
	}
}

// 2.2, the race: the lock commits while the login waits. The login must see it once the lock transaction ends.
func TestT_1_LoginRacingLock(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ann@corp.vn", "active")
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.ctx) }()
	if _, err := tx.Exec(f.ctx, `UPDATE core.users SET status='locked' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.RevokeUserSessions(f.ctx, tx, id, nil); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, t1Meta); done <- err }()
	for deadline := time.Now().Add(10 * time.Second); f.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the login does not wait for the lock transaction")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; errCode(err) != "account_locked" {
		t.Fatalf("login that raced the lock: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM core.sessions`); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
}

// Parallel logins of one user must not deadlock on the user row.
func TestT_1_ParallelLogins(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	f.user(t, "ann@corp.vn", "active")
	got := parallel(12, func(i int) error {
		_, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, ReqMeta{IP: "198.51.100." + string(rune('0'+i%10)), UserAgent: "t1"})
		return err
	})
	for code := range got {
		if code != "" && code != "rate_limited" {
			t.Fatalf("parallel logins: %v", got)
		}
	}
	if got[""] == 0 {
		t.Fatalf("no login succeeded: %v", got)
	}
}

// 4.5: the attempt is taken before the password is checked, so parallel guesses do not share one gate.
func TestT_1_ParallelPasswordGuesses(t *testing.T) {
	f := newFixture(t)
	f.user(t, "ann@corp.vn", "active")
	got := parallel(15, func(int) error { _, _, err := f.s.Login(f.ctx, "ann@corp.vn", "wrong", t1Meta); return err })
	if got["invalid_credentials"] != 3 || got["rate_limited"] != 12 {
		t.Fatalf("guesses checked: %v, want 3 checked and 12 refused", got)
	}
	if _, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, t1Meta); errCode(err) != "rate_limited" {
		t.Fatalf("during the delay: %v", err)
	}
	f.exec(t, `UPDATE core.auth_throttle SET next_allowed_at=now() WHERE scope='acct_ip'`)
	if _, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, t1Meta); err != nil {
		t.Fatalf("after the delay: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM core.auth_throttle WHERE scope='acct_ip'`); n != 0 {
		t.Fatal("a right password must clear the throttle")
	}
}

// 4.5: a full Argon2id limiter answers 503 after a bounded wait and burns no attempt.
func TestT_1_PasswordSlots(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ann@corp.vn", "active")
	_, sess, err := f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: id, State: StateActive}, t1Meta)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := f.s.issueOneTime(f.ctx, f.pool, "password_resets", "reset", id, time.Hour)
	old := passwordSlotWait
	passwordSlotWait = 50 * time.Millisecond
	defer func() { passwordSlotWait = old }()
	var held []func()
	for range cap(passwordSlots) {
		rel, err := acquirePasswordSlot(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, rel)
	}
	const next = "another horse battery staple"
	for name, fn := range map[string]func() error{
		"login":  func() error { _, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, t1Meta); return err },
		"change": func() error { return f.s.ChangePassword(f.ctx, sess, goodPW, next) },
		"reauth": func() error { _, err := f.s.Reauthenticate(f.ctx, sess, MFAInput{}, goodPW); return err },
		"reset":  func() error { _, _, err := f.s.ResetPassword(f.ctx, tok, next, t1Meta); return err },
		"link":   func() error { _, err := f.s.CheckLinkPassword(f.ctx, id, goodPW, t1Meta); return err },
	} {
		if err := fn(); errCode(err) != "unavailable" {
			t.Errorf("%s with every slot taken: %v", name, err)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM core.auth_throttle WHERE scope='acct_ip'`); n != 0 {
		t.Error("a refused check burned a password attempt")
	}
	for _, rel := range held {
		rel()
	}
	if _, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, t1Meta); err != nil {
		t.Fatalf("with free slots: %v", err)
	}
	if len(passwordSlots) != 0 {
		t.Fatalf("%d slots leaked", len(passwordSlots))
	}
}

// 2.9: N parallel codes may use no more than the five attempts of a session, nor more than five across sessions.
func TestT_1_ParallelMFAGuesses(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ann@corp.vn", "active")
	secret := f.withTOTP(t, id, "ann@corp.vn")
	pending := func() *Session {
		_, s, err := f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: id, State: StatePendingMFA}, t1Meta)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	guess := func(s *Session, code string) error {
		cp := *s
		_, _, err := f.s.VerifyMFA(f.ctx, &cp, MFAInput{Code: code}, t1Meta)
		return err
	}
	one := pending()
	checked := func(got map[string]int) int { return got["invalid_credentials"] + got["session_expired"] }
	if got := parallel(20, func(int) error { return guess(one, "000000") }); checked(got) != MaxMFAAttempts || got["rate_limited"] != 20-MaxMFAAttempts {
		t.Fatalf("one session: %v", got)
	}
	if _, err := f.s.loadSession(f.ctx, f.pool, one.IDHash); err == nil {
		t.Fatal("the session survived its five failures")
	}
	f.exec(t, `DELETE FROM core.auth_throttle`)
	many := make([]*Session, 10)
	for i := range many {
		many[i] = pending()
	}
	if got := parallel(20, func(i int) error { return guess(many[i%10], "000000") }); checked(got) != MaxMFAAttempts {
		t.Fatalf("ten sessions: %v", got)
	}
	f.exec(t, `DELETE FROM core.auth_throttle`)
	// Legitimate: four typos, then the right code; an empty request is refused without using an attempt.
	s := pending()
	*f.now = f.now.Add(time.Minute)
	for range 4 {
		if err := guess(s, "000000"); errCode(err) != "invalid_credentials" {
			t.Fatalf("typo: %v", err)
		}
	}
	if _, _, err := f.s.VerifyMFA(f.ctx, s, MFAInput{}, t1Meta); errCode(err) != "invalid_request" {
		t.Fatalf("empty input: %v", err)
	}
	if err := guess(s, f.code(secret, 0)); err != nil {
		t.Fatalf("right code on the fifth attempt: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM core.auth_throttle WHERE scope='mfa_user'`); n != 0 {
		t.Fatal("a right code must clear the per-user throttle")
	}
}

// 2.9: two parallel deletes must not remove the last two factors of a user who needs MFA.
func TestT_1_LastFactorRace(t *testing.T) {
	f := newFixture(t)
	for round := range 5 {
		email := "u" + string(rune('a'+round)) + "@corp.vn"
		id := f.user(t, email, "active")
		f.withTOTP(t, id, email)
		f.withTOTP(t, id, email)
		rows, _ := f.pool.Query(f.ctx, `SELECT id FROM core.mfa_factors WHERE user_id=$1`, id)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil || len(ids) != 2 {
			t.Fatalf("%v %v", ids, err)
		}
		got := parallel(2, func(i int) error {
			return f.s.inTx(f.ctx, func(tx pgx.Tx) error { return f.s.DeleteFactor(f.ctx, tx, id, ids[i]) })
		})
		if got[""] != 1 || f.count(t, `SELECT count(*) FROM core.mfa_factors WHERE user_id=$1 AND confirmed_at IS NOT NULL`, id) != 1 {
			t.Fatalf("round %d: %v", round, got)
		}
	}
}

// 2.9: links mailed before a lock are useless during and after it; for an active user they still work.
func TestT_1_OneTimeLinksAndStatus(t *testing.T) {
	f := newFixture(t)
	mode := "optional"
	f.s.Cfg.SSOMode = func() string { return mode }
	const next = "another horse battery staple"
	id := f.user(t, "ann@corp.vn", "active")
	issue := func(kind string) string {
		tok, err := f.s.issueOneTime(f.ctx, f.pool, "password_resets", kind, id, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	change := func() string {
		if err := f.s.RequestEmailChange(f.ctx, id, "new@corp.vn"); err != nil {
			t.Fatal(err)
		}
		return f.lastLinkToken()
	}
	reset, react, email := issue("reset"), issue("reactivate"), change()
	f.exec(t, `UPDATE core.users SET status='locked' WHERE id=$1`, id)
	for _, tok := range []string{reset, react} {
		if _, _, err := f.s.ResetPassword(f.ctx, tok, next, t1Meta); errCode(err) != "account_locked" {
			t.Errorf("reset of a locked user: %v", err)
		}
	}
	if err := f.s.ConfirmEmailChange(f.ctx, email, t1Meta); errCode(err) != "account_locked" {
		t.Errorf("email change of a locked user: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM core.sessions WHERE user_id=$1`, id); n != 0 {
		t.Error("a locked user got a session")
	}
	if err := f.s.VoidOneTimeTokens(f.ctx, f.pool, id); err != nil { // what :lock does
		t.Fatal(err)
	}
	f.exec(t, `UPDATE core.users SET status='active' WHERE id=$1`, id)
	f.exec(t, `DELETE FROM core.auth_throttle`)
	if _, _, err := f.s.ResetPassword(f.ctx, reset, next, t1Meta); errCode(err) != "invalid_token" {
		t.Errorf("a link from before the lock works after the unlock: %v", err)
	}
	if err := f.s.ConfirmEmailChange(f.ctx, email, t1Meta); errCode(err) != "invalid_token" {
		t.Errorf("an email change from before the lock works after the unlock: %v", err)
	}

	// Legitimate flows. A reset also voids an email change somebody else may have requested.
	email = change()
	if _, _, err := f.s.ResetPassword(f.ctx, issue("reset"), next, t1Meta); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := f.s.ConfirmEmailChange(f.ctx, email, t1Meta); errCode(err) != "invalid_token" {
		t.Errorf("email change survived the reset: %v", err)
	}
	if err := f.s.ConfirmEmailChange(f.ctx, change(), t1Meta); err != nil {
		t.Fatalf("email change: %v", err)
	}
	if _, sess, err := f.s.ResetPassword(f.ctx, issue("reactivate"), next, t1Meta); err != nil || sess == nil || sess.State != StateEnrollment {
		t.Fatalf("reactivation: %v %v", sess, err)
	}
	mode = "enforced"
	if raw, sess, err := f.s.ResetPassword(f.ctx, issue("reactivate"), next, t1Meta); err != nil || sess != nil || raw != "" {
		t.Fatalf("reactivation with sso enforced must set the password without a session: %v %v", sess, err)
	}
}

// 4.4: security alerts are handed to the mail queue before the login returns, so a shutdown cannot lose them.
func TestT_1_AlertQueuedBeforeLoginReturns(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.MFARequired = false
	f.user(t, "ann@corp.vn", "active")
	for _, m := range []ReqMeta{{IP: "198.51.100.1", UserAgent: "a"}, {IP: "198.51.100.2", UserAgent: "b"}} {
		if _, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, m); err != nil {
			t.Fatal(err)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.mail) != 1 || f.mail[0] != "auth.new_device|ann@corp.vn" {
		t.Fatalf("mails when the second login returned: %v", f.mail)
	}
}

// The factor is read after the password check: one confirmed while the login waited for a password slot still counts,
// and a right password both clears the throttle and reports it, in one statement.
func TestT_1_FactorConfirmedWhileLoginWaits(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ann@corp.vn", "active")
	var held []func()
	for range cap(passwordSlots) {
		rel, err := acquirePasswordSlot(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, rel)
	}
	type result struct {
		s   *Session
		err error
	}
	done := make(chan result, 1)
	go func() { _, s, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, t1Meta); done <- result{s, err} }()
	for deadline := time.Now().Add(10 * time.Second); f.count(t, `SELECT count(*) FROM core.auth_throttle WHERE scope='ip'`) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the login has not started")
		}
	}
	time.Sleep(50 * time.Millisecond)
	f.withTOTP(t, id, "ann@corp.vn")
	for _, rel := range held {
		rel()
	}
	if r := <-done; r.err != nil || r.s.State != StatePendingMFA {
		t.Fatalf("login after the factor was confirmed: %+v %v", r.s, r.err)
	}
	if n := f.count(t, `SELECT count(*) FROM core.auth_throttle WHERE scope='acct_ip'`); n != 0 {
		t.Fatal("throttle not cleared")
	}
}
