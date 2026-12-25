package iam_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

// IAM-11: the nightly job locks accounts idle for 90 days and ends their sessions. Recent users, break-glass accounts
// and the last super admin are exempt, and an account an admin just unlocked or re-enabled gets a fresh 90 days.
// COR-04: an account is locked only once it was warned at least 7 days before; the first night only warns.
func TestSTAB_InactiveLock(t *testing.T) {
	e := setupIAM(t)
	ctx := context.Background()
	e.authOps.elevated = true
	if _, err := e.pool.Exec(ctx, `UPDATE core.users SET status='disabled'`); err != nil { // leftovers of other tests
		t.Fatal(err)
	}
	idle := func(name string, super bool, days int) uuid.UUID {
		t.Helper()
		id := e.createUser(t, name, super)
		if _, err := e.pool.Exec(ctx, `UPDATE core.users SET created_at=now()-interval '2 years', last_login_at=now()-make_interval(days => $2) WHERE id=$1`, id, days); err != nil {
			t.Fatal(err)
		}
		e.openSession(t, id)
		return id
	}
	lastSuper := idle("InSuper", true, 400)
	old, recent, soon := idle("InOld", false, 91), idle("InRecent", false, 10), idle("InSoon", false, 85)
	glass := idle("InGlass", false, 200)
	if err := e.pool.QueryRow(ctx, `UPDATE core.users SET email='break@glass.test' WHERE id=$1 RETURNING id`, glass).Scan(&glass); err != nil {
		t.Fatal(err)
	}
	e.iamSvc.BreakGlass = []string{"break@glass.test"}
	run := func(step string, want map[uuid.UUID]string) {
		t.Helper()
		if err := e.iamSvc.RunInactiveLock(ctx); err != nil {
			t.Fatal(err)
		}
		for id, st := range want {
			if got := e.userStatus(t, id); got != st {
				t.Errorf("%s: user %s is %s, want %s", step, id, got, st)
			}
		}
	}
	// backdate moves the warnings of ids 8 days back, as if the job had warned them a week ago.
	backdate := func(ids ...uuid.UUID) {
		t.Helper()
		if _, err := e.pool.Exec(ctx, `UPDATE core.users SET inactive_warned_at = inactive_warned_at - interval '8 days' WHERE id = ANY($1) AND inactive_warned_at IS NOT NULL`, ids); err != nil {
			t.Fatal(err)
		}
	}
	run("first night: warn only", map[uuid.UUID]string{old: "active", recent: "active", soon: "active", glass: "active", lastSuper: "active"})
	backdate(old, glass, lastSuper, soon)
	run("a week after the warning", map[uuid.UUID]string{old: "locked", recent: "active", soon: "active", glass: "active", lastSuper: "active"})
	if n, m := e.sessions(t, old), e.sessions(t, recent); n != 0 || m != 1 {
		t.Errorf("sessions: locked user %d, active user %d", n, m)
	}
	if en, ok := e.lastEntry("user.locked", old); !ok || en.Reason != "inactive_lock" {
		t.Errorf("audit entry: %+v", en)
	}
	var warned int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM core.users WHERE inactive_warned_at IS NOT NULL AND id = ANY($1)`, []uuid.UUID{soon, recent}).Scan(&warned); err != nil || warned != 1 {
		t.Errorf("warned %d users, want only the one at 85 days (%v)", warned, err)
	}

	sup := &module.Actor{SubjectType: "user", ID: lastSuper, Super: true}
	if rec := e.doReq(t, sup, http.MethodPost, "/api/v1/users/"+old.String()+":unlock", nil, e.ifm(t, "users", old)); rec.Code != http.StatusOK {
		t.Fatalf("unlock: %d %s", rec.Code, rec.Body.String())
	}
	back := idle("InBack", false, 300)
	if _, err := e.pool.Exec(ctx, `UPDATE core.users SET status='disabled' WHERE id=$1`, back); err != nil {
		t.Fatal(err)
	}
	if rec := e.doReq(t, sup, http.MethodPost, "/api/v1/users/"+back.String()+":enable", nil, e.ifm(t, "users", back)); rec.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", rec.Code, rec.Body.String())
	}
	run("night after reactivation", map[uuid.UUID]string{old: "active", back: "active"})
	if _, err := e.pool.Exec(ctx, `UPDATE core.users SET reactivated_at=now()-interval '91 days', inactive_warned_at=NULL WHERE id=$1`, old); err != nil {
		t.Fatal(err)
	}
	run("91 days after reactivation: warned", map[uuid.UUID]string{old: "active", back: "active"})
	backdate(old)
	run("a week later", map[uuid.UUID]string{old: "locked", back: "active"})
}
