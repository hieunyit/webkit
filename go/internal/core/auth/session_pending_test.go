package auth

import (
	"errors"
	"testing"
)

// A session whose stored pending data cannot be read is not usable: it must not come back with empty pending data.
func TestSessionWithUnreadablePendingIsRefused(t *testing.T) {
	f := newFixture(t)
	id := f.user(t, "pending@x.vn", "active")
	raw, _, err := f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: id, State: StatePendingMFA}, meta)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.LookupSession(f.ctx, raw, false); err != nil {
		t.Fatalf("intact session: %v", err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE core.sessions SET pending='["x"]'::jsonb WHERE user_id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if sess, err := f.s.LookupSession(f.ctx, raw, false); !errors.Is(err, ErrSessionInvalid) {
		t.Fatalf("unreadable pending: session=%v err=%v, want ErrSessionInvalid", sess != nil, err)
	}
	var n int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM core.sessions WHERE user_id=$1`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("refused session still stored: rows=%d err=%v", n, err)
	}
}
