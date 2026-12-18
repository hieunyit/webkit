package iam_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

type disableEvents struct {
	user  uuid.UUID
	order []string
	early bool
}

func (e *disableEvents) Publish(ctx context.Context, tx pgx.Tx, name string, data any) error {
	if name == "core.audit.recorded" {
		var status string
		if err := tx.QueryRow(ctx, "SELECT status FROM core.users WHERE id=$1", e.user).Scan(&status); err != nil {
			return err
		}
		e.early = e.early || status != "disabled"
		e.order = append(e.order, data.(map[string]any)["action"].(string))
		return nil
	}
	e.order = append(e.order, name)
	return errors.New("force rollback after audit flush")
}

func TestDisableFlushesAfterChangesAndBeforeEvent(t *testing.T) {
	e := setupIAM(t)
	admin := &module.Actor{SubjectType: "user", ID: e.createUser(t, "Admin", true), Super: true}
	id := e.createUser(t, "Target", false)
	e.bind(t, "user", id, e.roleID(t, rbac.RoleEditor), nil)
	events := &disableEvents{user: id}
	e.iamSvc.Events = events
	e.iamSvc.Audit = &audit.Service{DB: e.pool, HMACKey: make([]byte, 32), TamperEvidence: true, ForwardEvents: true, Events: events}
	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/users/"+id.String()+":disable", map[string]any{"reason": "test"}, e.ifm(t, "users", id))
	if rec.Code < 500 || events.early || !slices.Equal(events.order, []string{"role_binding.deleted", "user.disabled", "core.user.disabled"}) {
		t.Fatalf("status %d, early %v, order %v, body %s", rec.Code, events.early, events.order, rec.Body)
	}
	var rolledBack bool
	if err := e.pool.QueryRow(t.Context(), `SELECT status='active' AND EXISTS (SELECT 1 FROM core.role_bindings WHERE subject_id=$1)
	AND NOT EXISTS (SELECT 1 FROM core.audit_events WHERE action='user.disabled' AND target_id=$1)
	FROM core.users WHERE id=$1`, id).Scan(&rolledBack); err != nil || !rolledBack {
		t.Fatalf("disable or audit not rolled back: %v", err)
	}
}

type managerNotifier struct {
	audit           *auditSpy
	manager         uuid.UUID
	sentBeforeAudit bool
}

func (n *managerNotifier) Send(_ context.Context, _ pgx.Tx, msg module.Notification) error {
	if msg.UserID == n.manager && msg.Type == "core.group_member_added" {
		n.sentBeforeAudit = n.audit.count("group.member_added") == 0
	}
	return nil
}

func TestAddGroupMemberNotifiesBeforeAudit(t *testing.T) {
	e := setupIAM(t)
	admin := &module.Actor{SubjectType: "user", ID: e.createUser(t, "Admin", true), Super: true}
	member := e.createUser(t, "Member", false)
	n := &managerNotifier{audit: e.audit, manager: e.createUser(t, "Manager", true)}
	e.iamSvc.Notify = n
	gid := uuid.New()
	if _, err := e.pool.Exec(t.Context(), "INSERT INTO core.groups(id,name) VALUES ($1,$2)", gid, "group-"+gid.String()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), "DELETE FROM core.group_members WHERE group_id=$1", gid)
		_, _ = e.pool.Exec(context.Background(), "DELETE FROM core.groups WHERE id=$1", gid)
	})
	e.bind(t, "group", gid, e.roleID(t, rbac.RoleEditor), nil)
	rec := e.doReq(t, admin, http.MethodPost, "/api/v1/groups/"+gid.String()+"/members", map[string]any{"user_id": member}, nil)
	if rec.Code != http.StatusCreated || !n.sentBeforeAudit || e.audit.count("group.member_added") != 1 {
		t.Fatalf("status %d, notified before audit %v, body %s", rec.Code, n.sentBeforeAudit, rec.Body)
	}
}
