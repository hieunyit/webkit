package iam_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam"
	"github.com/hieunyit/webkit/go/internal/core/settings"
	"github.com/hieunyit/webkit/go/module"
)

// cor04Notify is a module.Notifier that fails while fail is set and records what it sent.
type cor04Notify struct {
	mu   sync.Mutex
	fail error
	sent []uuid.UUID
}

func (n *cor04Notify) Send(_ context.Context, _ pgx.Tx, m module.Notification) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.fail != nil {
		return n.fail
	}
	if m.Type == "core.inactive_warning" {
		n.sent = append(n.sent, m.UserID)
	}
	return nil
}

func (n *cor04Notify) count(id uuid.UUID) int {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := 0
	for _, u := range n.sent {
		if u == id {
			c++
		}
	}
	return c
}

// cor04Days is a module.Settings serving policies.inactive_lock_days.
type cor04Days int

func (d cor04Days) Get(context.Context, string) (json.RawMessage, error) {
	return json.Marshal(int(d))
}
func (d cor04Days) GetInto(_ context.Context, _ string, into any) error {
	b, _ := json.Marshal(int(d))
	return json.Unmarshal(b, into)
}

type cor04Env struct {
	*iamEnv
	notify *cor04Notify
	logs   *bytes.Buffer
}

func setupCOR04(t *testing.T) *cor04Env {
	t.Helper()
	e := setupIAM(t)
	n := &cor04Notify{}
	logs := &bytes.Buffer{}
	prevLog, prevNotify, prevSettings := e.iamSvc.Log, e.iamSvc.Notify, e.iamSvc.Settings
	e.iamSvc.Notify = n
	e.iamSvc.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	t.Cleanup(func() { e.iamSvc.Log, e.iamSvc.Notify, e.iamSvc.Settings = prevLog, prevNotify, prevSettings })
	return &cor04Env{iamEnv: e, notify: n, logs: logs}
}

// idle creates an active user whose last sign-in was days ago.
func (e *cor04Env) idle(t *testing.T, name string, days int) uuid.UUID {
	t.Helper()
	id := e.createUser(t, name, false)
	if _, err := e.pool.Exec(context.Background(), `UPDATE core.users SET created_at=now()-interval '2 years', last_login_at=now()-make_interval(days => $2) WHERE id=$1`, id, days); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *cor04Env) warnedAt(t *testing.T, id uuid.UUID) *time.Time {
	t.Helper()
	var at *time.Time
	if err := e.pool.QueryRow(context.Background(), `SELECT inactive_warned_at FROM core.users WHERE id=$1`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func (e *cor04Env) setWarned(t *testing.T, id uuid.UUID, daysAgo int) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `UPDATE core.users SET inactive_warned_at=now()-make_interval(days => $2) WHERE id=$1`, id, daysAgo); err != nil {
		t.Fatal(err)
	}
}

func (e *cor04Env) run(t *testing.T) {
	t.Helper()
	if err := e.iamSvc.RunInactiveLock(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// COR-04: a user past the lock cutoff who was never warned is warned (not locked) on that run, and locked only once
// the warning is at least 7 days old; a warning from before the last sign-in does not count.
func TestCOR04_LockOnlyAfterWarning(t *testing.T) {
	e := setupCOR04(t)
	never := e.idle(t, "C4Never", 200)
	e.run(t)
	if st := e.userStatus(t, never); st != "active" {
		t.Fatalf("never-warned user past the cutoff: %s, want active (warned first)", st)
	}
	if e.warnedAt(t, never) == nil || e.notify.count(never) != 1 {
		t.Fatalf("never-warned user: warned_at %v, notifications %d", e.warnedAt(t, never), e.notify.count(never))
	}
	e.run(t) // the next night: warned less than 7 days ago, nothing changes and no second notification
	if st := e.userStatus(t, never); st != "active" || e.notify.count(never) != 1 {
		t.Fatalf("inside the warning window: %s, notifications %d", st, e.notify.count(never))
	}
	e.setWarned(t, never, 6)
	e.run(t)
	if st := e.userStatus(t, never); st != "active" {
		t.Fatalf("warned 6 days ago: %s, want active", st)
	}
	e.setWarned(t, never, 7)
	e.run(t)
	if st := e.userStatus(t, never); st != "locked" {
		t.Fatalf("warned 7 days ago: %s, want locked", st)
	}

	// A warning older than the last sign-in belongs to an earlier idle period: warn again, do not lock.
	stale := e.idle(t, "C4Stale", 120)
	e.setWarned(t, stale, 130)
	e.run(t)
	at := e.warnedAt(t, stale)
	if st := e.userStatus(t, stale); st != "active" || at == nil || time.Since(*at) > time.Hour {
		t.Fatalf("stale warning: %s, warned_at %v (want active, warned again now)", st, at)
	}
}

// COR-04: a failed send leaves inactive_warned_at NULL, logs a warning with the user id and is retried on the next
// run; the user is not locked meanwhile.
func TestCOR04_FailedWarningIsLoggedAndRetried(t *testing.T) {
	e := setupCOR04(t)
	u := e.idle(t, "C4Fail", 95)
	e.notify.fail = errors.New("smtp down")
	e.run(t)
	if at := e.warnedAt(t, u); at != nil {
		t.Fatalf("send failed but warned_at = %v", at)
	}
	if st := e.userStatus(t, u); st != "active" {
		t.Fatalf("send failed: %s, want active", st)
	}
	if l := e.logs.String(); !strings.Contains(l, "inactive warning not sent") || !strings.Contains(l, u.String()) || !strings.Contains(l, "smtp down") {
		t.Fatalf("no warn log with the user id: %q", l)
	}
	e.notify.fail = nil
	e.run(t)
	if e.warnedAt(t, u) == nil || e.notify.count(u) != 1 {
		t.Fatalf("retry: warned_at %v, notifications %d", e.warnedAt(t, u), e.notify.count(u))
	}
}

// COR-Q2: a policy below 8 days stored before the validation is raised to 8, so the warning window still holds.
func TestCOR04_ShortPolicyKeepsWarningWindow(t *testing.T) {
	e := setupCOR04(t)
	e.iamSvc.Settings = cor04Days(3)
	u := e.idle(t, "C4Short", 7) // idle 7 days and warned 7 days ago: lockable under 3 days, not under the minimum 8
	e.setWarned(t, u, 7)
	e.run(t)
	if st := e.userStatus(t, u); st != "active" {
		t.Fatalf("policy 3 days, idle 7, warned 7 days ago: %s, want active", st)
	}
	if !strings.Contains(e.logs.String(), "below the minimum") {
		t.Fatalf("no warning about the short policy: %q", e.logs.String())
	}
}

// COR-Q2: the setting accepts 0 (off) and 8..3650 and refuses 1..7 with a field error.
func TestCOR04_InactiveLockDaysValidation(t *testing.T) {
	smod := settings.New()
	if err := smod.SetRegistry(module.Registry{Settings: iam.Component().Settings()}); err != nil {
		t.Fatal(err)
	}
	svc := smod.Service()
	for v, ok := range map[float64]bool{0: true, 8: true, 90: true, 3650: true, -1: false, 1: false, 7: false, 3651: false} {
		_, errs, err := svc.MergeAndValidate(context.Background(), "/policies/inactive_lock_days", "policies.inactive_lock_days", v)
		if err != nil {
			t.Fatal(err)
		}
		if (len(errs) == 0) != ok {
			t.Errorf("inactive_lock_days=%v: errors %v, want ok=%v", v, errs, ok)
		}
		if !ok && len(errs) > 0 && errs[0].Pointer != "/policies/inactive_lock_days" {
			t.Errorf("inactive_lock_days=%v: pointer %q", v, errs[0].Pointer)
		}
	}
}
