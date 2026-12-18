package rbac_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// failingNotifier breaks the transaction (a real SQL error) and then reports it, the worst case for a best-effort send.
type failingNotifier struct{ calls int }

func (f *failingNotifier) Send(ctx context.Context, tx pgx.Tx, _ module.Notification) error {
	f.calls++
	_, err := tx.Exec(ctx, `SELECT * FROM core.no_such_table`)
	return err
}

// A2.2: a failed notification after the binding insert must not roll the binding back; it is logged with context.
func TestA2_2_BindingKeptWhenNotifyFails(t *testing.T) {
	e := setupDB(t)
	var logs bytes.Buffer
	e.svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	fn := &failingNotifier{}
	e.svc.Notify = fn

	uSuper := e.createUser(t, "a22-super", true)
	target := e.createUser(t, "a22-target", false)
	rec := e.doReq(t, &module.Actor{SubjectType: "user", ID: uSuper, Super: true}, http.MethodPost, "/api/v1/role-bindings", map[string]any{
		"subject_type": "user", "subject_id": target, "role_id": e.roleID(t, rbac.RoleViewer),
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST binding: %d %s", rec.Code, rec.Body.String())
	}
	if fn.calls != 1 {
		t.Fatalf("notifier calls=%d", fn.calls)
	}
	var n int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM core.role_bindings WHERE subject_id=$1`, target).Scan(&n); err != nil || n != 1 {
		t.Fatalf("binding rows=%d err=%v", n, err)
	}
	if !strings.Contains(logs.String(), "notification not delivered") || !strings.Contains(logs.String(), target.String()) {
		t.Fatalf("missing log context: %s", logs.String())
	}
}
