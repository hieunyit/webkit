package iam_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	dto "github.com/prometheus/client_model/go"

	"github.com/hieunyit/webkit/go/internal/core/iam"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// failingMail rejects every link and quotes the address and the whole link in its error, the worst a mailer can do.
type failingMail struct {
	iam.AuthOps
	tokens []string
}

func (f *failingMail) SendLink(_ context.Context, to, _, path, token string) error {
	f.tokens = append(f.tokens, token)
	return fmt.Errorf("550 rejected %s link=https://app.test%s/%s", to, path, token)
}

func bestEffortCount(t *testing.T, op string) float64 {
	t.Helper()
	var m dto.Metric
	if err := metrics.BestEffortFailures.WithLabelValues(op).Write(&m); err != nil {
		t.Fatal(err)
	}
	return m.GetCounter().GetValue()
}

// CQ-02: every mail sent after a committed change may fail without changing the response; each failure is one Warn
// line (op, user_id, template) and one count, with neither the address nor the token in the log.
func TestCQ02_MailFailureIsLoggedAndCounted(t *testing.T) {
	e := setupIAM(t)
	mail := &failingMail{AuthOps: e.authOps}
	e.iamSvc.AuthOps = mail
	var buf bytes.Buffer
	// The production logger options: an attribute outside the allowlist would show up as [FILTERED].
	e.iamSvc.Log = wklog.NewWithOptions(&buf, wklog.Options{Level: "info", Allowlist: true})
	e.authOps.elevated = true

	adminID := e.createUser(t, "CQ02Admin", true)
	admin := &module.Actor{SubjectType: "user", ID: adminID, Super: true}
	tag := uuid.NewString()[:8]
	addr := func(n string) string { return "cq02-" + n + "-" + tag + "@test.local" }
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.users WHERE email LIKE $1`, "cq02-%-"+tag+"@test.local")
	})
	userID := func(email string) uuid.UUID {
		var id uuid.UUID
		if err := e.pool.QueryRow(context.Background(), `SELECT id FROM core.users WHERE email=$1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	check := func(name, op, template string, wantStatus int, ids func() []uuid.UUID, call func() (int, string)) {
		t.Helper()
		buf.Reset()
		mail.tokens = nil
		before := bestEffortCount(t, op)
		code, body := call()
		if code != wantStatus {
			t.Fatalf("%s: status %d, want %d: %s", name, code, wantStatus, body)
		}
		want := ids()
		if got := bestEffortCount(t, op) - before; got != float64(len(want)) {
			t.Errorf("%s: counter moved by %v, want %d", name, got, len(want))
		}
		var failed []string
		for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			var rec map[string]any
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				continue
			}
			if rec["msg"] != "best-effort step failed" {
				continue
			}
			if rec["level"] != "WARN" || rec["op"] != op || rec["template"] != template {
				t.Errorf("%s: unexpected record %s", name, line)
			}
			failed = append(failed, fmt.Sprint(rec["user_id"]))
		}
		if len(failed) != len(want) {
			t.Fatalf("%s: %d warn lines, want %d: %s", name, len(failed), len(want), buf.String())
		}
		for i, id := range want {
			if failed[i] != id.String() {
				t.Errorf("%s: user_id %s, want %s", name, failed[i], id)
			}
		}
		out := buf.String()
		if strings.Contains(out, "@test.local") {
			t.Errorf("%s: address in the log: %s", name, out)
		}
		if len(mail.tokens) != len(want) {
			t.Fatalf("%s: %d mails attempted, want %d", name, len(mail.tokens), len(want))
		}
		for _, tok := range mail.tokens {
			if tok == "" || strings.Contains(out, tok) {
				t.Errorf("%s: token in the log (or empty): %s", name, out)
			}
		}
	}
	do := func(path string, body any, headers map[string]string) func() (int, string) {
		return func() (int, string) {
			rec := e.doReq(t, admin, http.MethodPost, path, body, headers)
			return rec.Code, rec.Body.String()
		}
	}
	one := func(id uuid.UUID) func() []uuid.UUID { return func() []uuid.UUID { return []uuid.UUID{id} } }

	check("invite", metrics.OpInviteMail, "auth.invitation", http.StatusCreated,
		func() []uuid.UUID { return []uuid.UUID{userID(addr("a"))} },
		do("/api/v1/users", map[string]any{"email": addr("a"), "name": "A"}, nil))
	check("batchInvite", metrics.OpInviteMail, "auth.invitation", http.StatusCreated,
		func() []uuid.UUID { return []uuid.UUID{userID(addr("b")), userID(addr("c"))} },
		do("/api/v1/users:batchInvite", map[string]any{"items": []map[string]any{{"email": addr("b"), "name": "B"}, {"email": addr("c"), "name": "C"}}}, nil))
	if !strings.Contains(buf.String(), `"count":2,"total":2`) {
		t.Errorf("batchInvite: no summary line: %s", buf.String())
	}
	invited := userID(addr("a"))
	check("resendInvitation", metrics.OpInviteMail, "auth.invitation", http.StatusOK, one(invited),
		do("/api/v1/users/"+invited.String()+":resendInvitation", nil, e.ifm(t, "users", invited)))
	var version int64
	if err := e.pool.QueryRow(context.Background(), `SELECT version FROM core.users WHERE id=$1`, invited).Scan(&version); err != nil {
		t.Fatal(err)
	}
	check("batchResendInvitation", metrics.OpInviteMail, "auth.invitation", http.StatusOK, one(invited),
		do("/api/v1/users:batchResendInvitation", map[string]any{"items": []map[string]any{{"id": invited, "version": version}}}, nil))

	active := e.createUser(t, "CQ02Active", false)
	check("resetMfa", metrics.OpMFAResetMail, "auth.mfa_reset", http.StatusOK, one(active),
		do("/api/v1/users/"+active.String()+":resetMfa", map[string]any{"reason": "lost phone"}, e.ifm(t, "users", active)))
	check("sendPasswordReset", metrics.OpPasswordResetMail, "auth.password_reset", http.StatusAccepted, one(active),
		do("/api/v1/users/"+active.String()+":sendPasswordReset", nil, e.ifm(t, "users", active)))
}
