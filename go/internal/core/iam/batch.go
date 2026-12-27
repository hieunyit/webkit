package iam

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
)

// Bulk actions of the IAM component (J1, docs/en/guides/bulk-actions.md). Each object runs the same service function as
// the single-object endpoint (disableUserIn, enableUserIn, resendInvitationIn, checkAddGroupMember +
// addGroupMemberIn, removeGroupMemberIn), so the guards (self, super admin, anonymized, IdP-managed, anti-escalation)
// are the single endpoint's own. The routes keep the single endpoints' Require (system-wide user:manage /
// group:manage), and every object is checked on it again by the batch package.
//
// If-Match (spec 5.1, M3): the user actions change existing users, so they take items [{id, version}] (the user's
// version, its ETag) and compare it on the locked row (batch.RowVersions), like :disable/:enable/
// :resendInvitation compare If-Match. :batchRemove takes the group's If-Match header, like DELETE
// /groups/{id}/members/{user_id}. :batchAdd creates memberships (like POST /groups/{id}/members): ids only. There
// is no filter mode: a filter carries no versions, so "select all N" resolves the rows (with versions) through
// GET /users first and sends items (docs/DECISIONS.md, M3).

func (s *Service) batchDeps() module.Deps {
	return module.Deps{DB: s.DB, Tx: s.Tx, Authz: s.Authz, Audit: s.Audit, Events: s.Events}
}

type batchDisableParams struct {
	Reason string `json:"reason"`
}

// POST /users:batchDisable {items, reason} (IAM-03, IAM-09): all or nothing.
func (s *Service) handleBatchDisableUsers(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batchDisableParams]{
		Deps: s.batchDeps, Permission: "user:manage",
		Lock: batch.LockRows("core.users"), Versions: batch.RowVersions("core.users"),
		Reapplicable: true, // B7-L: state through tx only, deterministic under Lock
		Validate: func(p *batchDisableParams) []apierr.FieldError {
			if p.Reason = strings.TrimSpace(p.Reason); p.Reason == "" {
				return []apierr.FieldError{apierr.Field("/reason", apierr.FieldRequired, "A reason is required")}
			}
			if len([]rune(p.Reason)) > 500 {
				return []apierr.FieldError{apierr.Field("/reason", apierr.FieldTooLong, "Reason must be at most 500 characters")}
			}
			return nil
		},
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *batchDisableParams) (*module.Change, error) {
			return nil, s.disableUserIn(ctx, tx, id, p.Reason, nil, nil) // audits user.disabled (+ stripped access) itself
		},
	})(w, r)
}

// POST /users:batchEnable {items} (IAM-03): all or nothing.
func (s *Service) handleBatchEnableUsers(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: s.batchDeps, Permission: "user:manage",
		Lock: batch.LockRows("core.users"), Versions: batch.RowVersions("core.users"),
		Reapplicable: true, // B7-L: state through tx only, deterministic under Lock
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, s.enableUserIn(ctx, tx, id)
		},
	})(w, r)
}

// POST /users:batchResendInvitation {items}: per item (one user not in status invited does not block the others);
// the mails go out after the commit.
func (s *Service) handleBatchResendInvitation(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: s.batchDeps, Mode: batch.PerItem, Permission: "user:manage",
		Lock: batch.LockRows("core.users"), Versions: batch.RowVersions("core.users"),
		Reapplicable: true, // B7-L: state through tx only, deterministic under Lock
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			email, tok, err := s.resendInvitationIn(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			batch.AfterCommit(ctx, func() {
				s.mailLink(context.WithoutCancel(ctx), besteffort.OpInviteMail, id, email, "auth.invitation", "/invite", tok)
			})
			return nil, nil
		},
	})(w, r)
}

type batchAddMemberParams struct {
	ExpiresAt *time.Time `json:"expires_at"`
}

// POST /groups/{group_id}/members:batchAdd {ids: user ids, expires_at?} (IAM-07): all or nothing.
func (s *Service) handleBatchAddGroupMembers(w http.ResponseWriter, r *http.Request) {
	groupID, err := uuid.Parse(chi.URLParam(r, "group_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	g, err := s.loadGroup(r.Context(), groupID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	batch.Handler(s.batchAddMembersSpec(groupID, g.Name))(w, r)
}

// batchAddMembersSpec is the batch spec of :batchAdd on groupID (B8). Lock takes, in this order, the group row (FOR
// KEY SHARE, the lock the membership's foreign key takes anyway; first, like :batchRemove), the users (FOR SHARE: a
// concurrent disable, which strips memberships, waits for the batch or runs before it) and their existing membership
// rows (FOR UPDATE), each in id order (lockGroupMembersAdd). The user rows stay held FOR SHARE until the batch
// commits: an UPDATE of one of those users (status, profile, last login) waits for the batch. A group deleted since
// the request started answers 404 before any object runs. Apply then reads the user and the group's bindings through the batch
// transaction, under those locks, and runs the single endpoint's checks (active user, anti-escalation, term cap)
// before the insert.
//
// Reapplicable (B7-L): Apply changes state only through tx (the summary notification is Finish's, the audit entry
// is deferred by the batch) and records no refusal of its own: a denial is returned and audited by the batch package,
// exactly as with one savepoint per object. :batchAdd is all or nothing, so after a failure no object is applied
// again; grouping only bounds the subtransactions of a large batch.
func (s *Service) batchAddMembersSpec(groupID uuid.UUID, groupName string) batch.Spec[batchAddMemberParams] {
	return batch.Spec[batchAddMemberParams]{
		Deps: s.batchDeps, Permission: "group:manage",
		Reapplicable: true,
		Validate: func(p *batchAddMemberParams) []apierr.FieldError {
			if p.ExpiresAt != nil && !p.ExpiresAt.After(s.now()) {
				return []apierr.FieldError{apierr.Field("/expires_at", apierr.FieldOutOfRange, "Membership expiry must be in the future")}
			}
			return nil
		},
		Lock: func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
			return lockGroupMembersAdd(ctx, tx, groupID, ids)
		},
		Apply: func(ctx context.Context, tx pgx.Tx, uid uuid.UUID, p *batchAddMemberParams) (*module.Change, error) {
			actor, _ := module.ActorFrom(ctx)
			if err := s.checkAddGroupMember(ctx, tx, actor, groupID, uid, p.ExpiresAt); err != nil {
				return nil, err
			}
			return nil, s.addGroupMemberIn(ctx, tx, actor, groupName, groupID, uid, p.ExpiresAt, false)
		},
		Finish: func(ctx context.Context, tx pgx.Tx, ok []uuid.UUID, _ *batchAddMemberParams) error {
			actor, _ := module.ActorFrom(ctx)
			return s.notifyGroupMembersAdded(ctx, tx, actor, groupName, groupID, len(ok)) // one notification per batch
		},
	}
}

// lockGroupMembersAdd takes the locks of adding userIDs to groupID (POST /groups/{id}/members and :batchAdd), in
// this order: the group row FOR KEY SHARE (404 when it is gone), the users FOR SHARE and their existing membership
// rows FOR UPDATE, in id order. The checks of checkAddGroupMember, read through tx afterwards, then hold until commit.
func lockGroupMembersAdd(ctx context.Context, tx pgx.Tx, groupID uuid.UUID, userIDs []uuid.UUID) error {
	tag, err := tx.Exec(ctx, `SELECT 1 FROM core.groups WHERE id = $1 FOR KEY SHARE`, groupID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 { // deleted since loadGroup
		return apierr.NotFound()
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM core.users WHERE id = ANY($1) ORDER BY id FOR SHARE`, userIDs); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `SELECT 1 FROM core.group_members WHERE group_id = $1 AND user_id = ANY($2) ORDER BY user_id FOR UPDATE`, groupID, userIDs)
	return err
}

// POST /groups/{group_id}/members:batchRemove {ids: user ids} + If-Match of the group (like DELETE
// /groups/{id}/members/{user_id}: 428 without it, 412 when stale, for the whole request): all or nothing.
func (s *Service) handleBatchRemoveGroupMembers(w http.ResponseWriter, r *http.Request) {
	groupID, err := uuid.Parse(chi.URLParam(r, "group_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if _, err := s.loadGroup(r.Context(), groupID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	batch.Handler(batch.Spec[batch.None]{
		Deps: s.batchDeps, Permission: "group:manage",
		Lock: func(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
			if err := s.ifMatchTx(r, tx, "groups", groupID); err != nil { // locks the group row, then compares
				return err
			}
			_, err := tx.Exec(ctx, `SELECT 1 FROM core.group_members WHERE group_id = $1 AND user_id = ANY($2) ORDER BY user_id FOR UPDATE`, groupID, ids)
			return err
		},
		Apply: func(ctx context.Context, tx pgx.Tx, uid uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, s.removeGroupMemberIn(ctx, tx, groupID, uid)
		},
	})(w, r)
}
