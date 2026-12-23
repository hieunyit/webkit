package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
	dto "github.com/prometheus/client_model/go"
)

type downAudit struct{}

func (downAudit) InTx(context.Context, pgx.Tx, module.AuditEntry) error {
	return errors.New("audit store down")
}
func (downAudit) RecordOutcome(context.Context, string, module.AuditEntry) error {
	return errors.New("audit store down")
}

// CQ-03: the outcome of a failed login and the logout entry are best effort: the answer is unchanged and each lost
// entry is counted.
func TestCQ03_LostLoginAndLogoutAuditAreCounted(t *testing.T) {
	f := newFixture(t)
	uid := f.user(t, "cq@x.vn", "active")
	f.s.Audit = downAudit{}

	before := bestEffortCount(t, metrics.OpOutcomeAudit)
	_, _, err := f.s.Login(f.ctx, "cq@x.vn", "wrong-wrong-wrong", ReqMeta{IP: "198.51.100.9"})
	if errCode(err) != "invalid_credentials" {
		t.Fatalf("login: %v", err)
	}
	if d := bestEffortCount(t, metrics.OpOutcomeAudit) - before; d != 1 {
		t.Fatalf("outcome counter delta = %v, want 1", d)
	}

	_, sess, err := f.s.CreateSession(f.ctx, f.pool, NewSession{UserID: uid, State: StateActive}, ReqMeta{})
	if err != nil {
		t.Fatal(err)
	}
	before = bestEffortCount(t, metrics.OpLogoutAudit)
	r := httptest.NewRequest(http.MethodDelete, "/api/v1/sessions/current", nil)
	w := httptest.NewRecorder()
	(&Module{svc: f.s}).logout(w, r.WithContext(WithSession(r.Context(), sess)))
	if w.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", w.Code, w.Body.String())
	}
	if d := bestEffortCount(t, metrics.OpLogoutAudit) - before; d != 1 {
		t.Fatalf("logout counter delta = %v, want 1", d)
	}
}

// CQ-03: a passkey is not registered when what commits with it fails.
func TestCQ03_PasskeyNotStoredWhenItsAuditFails(t *testing.T) {
	f := newFixture(t)
	f.s.Cfg.WebAuthn = true
	s, err := NewService(f.pool, f.s.Tx, f.s.Cfg, f.s.Log)
	if err != nil {
		t.Fatal(err)
	}
	s.Clock = f.s.Clock
	u := f.user(t, "cq-passkey@x.vn", "active")
	key := newSoftKey(t)
	fid, opts, sd, err := s.BeginWebAuthnRegistration(f.ctx, u, "")
	if err != nil {
		t.Fatal(err)
	}
	down := errors.New("audit store down")
	err = s.FinishWebAuthnRegistration(f.ctx, u, fid, sd, key.attest(opts, "https://app.example.com"), func(pgx.Tx) error { return down })
	if !errors.Is(err, down) {
		t.Fatalf("finish: %v", err)
	}
	if ok, err := s.HasConfirmedFactor(f.ctx, u); err != nil || ok {
		t.Fatalf("confirmed factor = %v, %v", ok, err)
	}
}

type enrollAudit struct{ err error }

func (a *enrollAudit) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	if e.Action == "auth.mfa_enrolled" {
		return a.err
	}
	return nil
}

// CQ-03: enrollment at sign-in commits factor, recovery codes and audit entry together; a failed entry leaves the
// factor pending and the same session can retry.
func TestCQ03_SignInEnrollmentNeedsItsAudit(t *testing.T) {
	f := newFixture(t)
	uid := f.user(t, "enroll@x.vn", "active")
	rec := &enrollAudit{err: errors.New("audit store down")}
	f.s.Audit = rec
	_, sess, err := f.s.Login(f.ctx, "enroll@x.vn", goodPW, meta)
	if err != nil || sess.State != StateEnrollment {
		t.Fatalf("login: %v %v", sess, err)
	}
	_, secret, err := f.s.EnrollMFA(f.ctx, sess)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.s.ConfirmMFA(f.ctx, sess, f.code(secret, 0), meta); !errors.Is(err, rec.err) {
		t.Fatalf("confirm with audit down: %v", err)
	}
	var codes int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM core.recovery_codes WHERE user_id=$1`, uid).Scan(&codes); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.s.HasConfirmedFactor(f.ctx, uid); err != nil || ok || codes != 0 {
		t.Fatalf("audit down: confirmed=%v codes=%d err=%v", ok, codes, err)
	}
	rec.err = nil
	_, active, recovery, err := f.s.ConfirmMFA(f.ctx, sess, f.code(secret, 0), meta)
	if err != nil || active.State != StateActive || len(recovery) != 10 {
		t.Fatalf("retry: %v %v %d", active, err, len(recovery))
	}
}

func bestEffortCount(t *testing.T, op string) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.BestEffortFailures.WithLabelValues(op).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}
