package auth

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// resetWhile starts fn while an MFA reset (which deletes the password) holds its locks, lets fn reach them, commits the
// reset and returns fn's error.
func (f *fixture) resetWhile(t *testing.T, reset func(tx pgx.Tx) error, fn func() error) error {
	t.Helper()
	tx, err := f.pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.ctx) }()
	if err := reset(tx); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- fn() }()
	for deadline := time.Now().Add(10 * time.Second); f.count(t, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`) == 0; {
		if time.Now().After(deadline) {
			t.Fatal("the request does not wait for the reset")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	return <-done
}

// Pre-merge review T-3: a login that checked the old password before it was voided or replaced gets no session.
func TestT_LoginRacingPasswordReset(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ann@corp.vn", "active")
	login := func() error { _, _, err := f.s.Login(f.ctx, "ann@corp.vn", goodPW, t1Meta); return err }
	err := f.resetWhile(t, func(tx pgx.Tx) error {
		if err := upsertPassword(f.ctx, tx, id, "$argon2id$changed"); err != nil {
			return err
		}
		_, err := f.s.RevokeUserSessions(f.ctx, tx, id, nil)
		return err
	}, login)
	if errCode(err) != "invalid_credentials" {
		t.Fatalf("login that raced a new password: %v", err)
	}
	h, err := HashPassword(goodPW)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE core.credentials SET password_hash=$2 WHERE user_id=$1`, id, h)
	if err := f.resetWhile(t, func(tx pgx.Tx) error { _, err := f.s.ResetMFA(f.ctx, tx, id); return err }, login); errCode(err) != "invalid_credentials" {
		t.Fatalf("login that raced :resetMfa: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM core.sessions`); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
}

// Pre-merge review T-2: PUT /me/password that was hashing during :resetMfa does not bring a password back.
func TestT_ChangePasswordRacingReset(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "ann@corp.vn", "active")
	_, sess, err := f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: id, State: StateActive}, t1Meta)
	if err != nil {
		t.Fatal(err)
	}
	err = f.resetWhile(t, func(tx pgx.Tx) error { _, err := f.s.ResetMFA(f.ctx, tx, id); return err },
		func() error { return f.s.ChangePassword(f.ctx, sess, goodPW, "another horse battery staple") })
	if errCode(err) != "invalid_credentials" {
		t.Fatalf("change that raced the reset: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM core.credentials WHERE user_id=$1`, id); n != 0 {
		t.Fatal("the password is back after the reset")
	}
}
