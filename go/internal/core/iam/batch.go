package iam

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
)

// Bulk actions of the IAM component (J1, docs/guides/bulk-actions.md). Each object runs the same service function as
// the single-object endpoint (disableUserIn, enableUserIn, resendInvitationIn, checkAddGroupMember +
// addGroupMemberIn, removeGroupMemberIn), so the guards (self, super admin, anonymized, IdP-managed, anti-escalation)
// are the single endpoint's own. The routes keep the single endpoints' Require (system-wide user:manage /
// group:manage), and every object is checked on it again by the batch package.

func (s *Service) batchDeps() module.Deps {
	return module.Deps{DB: s.DB, Tx: s.Tx, Authz: s.Authz, Audit: s.Audit, Events: s.Events}
}

// userFilterIDs is the filter mode of the user bulk actions: the GET /users query (parseUserFilter, same filters)
// for user:manage holders, which the route requires.
func (s *Service) userFilterIDs(ctx context.Context, q url.Values, limit int) ([]uuid.UUID, int64, error) {
	for _, st := range strings.Split(q.Get("status"), ",") { // GET /users ignores unknown statuses; a batch must not
		if st = strings.TrimSpace(st); st != "" && !slices.Contains(userStatuses, st) {
			return nil, 0, apierr.Validation(apierr.Field("/filter/status", apierr.FieldNotInEnum, "Trạng thái không hợp lệ"))
		}
	}
	uf, err := s.parseUserFilter(q)
	if err != nil {
		return nil, 0, err
	}
	sortCols, _ := parseUserOrderBy("")
	pg, err := s.queryUsers(ctx, uf, sortCols, limit, nil, true)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]uuid.UUID, 0, min(limit, len(pg.Items)))
	for i, u := range pg.Items {
		if i == limit {
			break
		}
		ids = append(ids, u.ID)
	}
	return ids, int64(pg.Total), nil
}

// userFilterKeys are the filters of GET /users accepted by the user bulk actions (anything else is 422).
var userFilterKeys = []string{"status", "group_id", "role_id", "q", "inactive_days"}

var userStatuses = []string{"invited", "active", "locked", "disabled"}

type batchDisableParams struct {
	Reason string `json:"reason"`
}

// POST /users:batchDisable {ids|filter, reason} (IAM-03, IAM-09): all or nothing.
func (s *Service) handleBatchDisableUsers(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batchDisableParams]{
		Deps: s.batchDeps, Permission: "user:manage", Filter: s.userFilterIDs, FilterKeys: userFilterKeys,
		Lock: batch.LockRows("core.users"),
		Validate: func(p *batchDisableParams) []apierr.FieldError {
			if p.Reason = strings.TrimSpace(p.Reason); p.Reason == "" {
				return []apierr.FieldError{apierr.Field("/reason", apierr.FieldRequired, "Cần lý do vô hiệu hoá")}
			}
			if len([]rune(p.Reason)) > 500 {
				return []apierr.FieldError{apierr.Field("/reason", apierr.FieldTooLong, "Lý do tối đa 500 ký tự")}
			}
			return nil
		},
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *batchDisableParams) (*module.Change, error) {
			return nil, s.disableUserIn(ctx, tx, id, p.Reason, nil) // audits user.disabled (+ stripped access) itself
		},
	})(w, r)
}

// POST /users:batchEnable {ids|filter} (IAM-03): all or nothing.
func (s *Service) handleBatchEnableUsers(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: s.batchDeps, Permission: "user:manage", Filter: s.userFilterIDs, FilterKeys: userFilterKeys,
		Lock: batch.LockRows("core.users"),
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, s.enableUserIn(ctx, tx, id)
		},
	})(w, r)
}

// POST /users:batchResendInvitation {ids}: per item (one user not in status invited does not block the others);
// the mails go out after the commit.
func (s *Service) handleBatchResendInvitation(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: s.batchDeps, Mode: batch.PerItem, Permission: "user:manage", Lock: batch.LockRows("core.users"),
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			email, tok, err := s.resendInvitationIn(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			batch.AfterCommit(ctx, func() {
				_ = s.auth().SendLink(context.WithoutCancel(ctx), email, "auth.invitation", "/invite", tok)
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
	batch.Handler(batch.Spec[batchAddMemberParams]{
		Deps: s.batchDeps, Permission: "group:manage",
		Validate: func(p *batchAddMemberParams) []apierr.FieldError {
			if p.ExpiresAt != nil && !p.ExpiresAt.After(s.now()) {
				return []apierr.FieldError{apierr.Field("/expires_at", apierr.FieldOutOfRange, "Hạn thành viên phải ở tương lai")}
			}
			return nil
		},
		Apply: func(ctx context.Context, tx pgx.Tx, uid uuid.UUID, p *batchAddMemberParams) (*module.Change, error) {
			actor, _ := module.ActorFrom(ctx)
			if err := s.checkAddGroupMember(ctx, actor, groupID, uid); err != nil {
				return nil, err
			}
			return nil, s.addGroupMemberIn(ctx, tx, actor, g.Name, groupID, uid, p.ExpiresAt, false)
		},
		Finish: func(ctx context.Context, tx pgx.Tx, ok []uuid.UUID, _ *batchAddMemberParams) error {
			actor, _ := module.ActorFrom(ctx)
			return s.notifyGroupMembersAdded(ctx, tx, actor, g.Name, groupID, len(ok)) // one notification per batch
		},
	})(w, r)
}

// POST /groups/{group_id}/members:batchRemove {ids: user ids}: all or nothing.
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
			_, err := tx.Exec(ctx, `SELECT 1 FROM core.group_members WHERE group_id = $1 AND user_id = ANY($2) ORDER BY user_id FOR UPDATE`, groupID, ids)
			return err
		},
		Apply: func(ctx context.Context, tx pgx.Tx, uid uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, s.removeGroupMemberIn(ctx, tx, groupID, uid)
		},
	})(w, r)
}
