package rbac

import (
	"context"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/rbac/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/etag"
)

func (s *Service) handlePatchBinding(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "role_binding_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	// Merge-patch tri-state (O1 B5): absent keeps the current term, null makes the binding permanent, a time sets it.
	var in struct {
		ExpiresAt optionalTime `json:"expires_at"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	bv, scope, roleCode, err := s.loadBindingForManage(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := s.Check(r.Context(), "member:manage", scope); err != nil {
		httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
		return
	}
	// EXT2/EXT3 R2-S2 / IAM-09: a binding the caller enjoys directly, through a group it belongs to or through a
	// service account it controls is its own; moving its term (e.g. making a temporary grant permanent) is
	// self-escalation.
	if err := s.checkNotOwnSubject(r.Context(), actor, bv.SubjectType, bv.SubjectID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if roleCode == RoleSuperAdmin {
		httpx.Fail(w, r, apierr.New("immutable").WithDetail("A super admin binding cannot have an expiry"))
		return
	}
	// SECREV L2 / RBAC-04: changing the term of a binding is granting it again, so the same anti-escalation loop as
	// on create applies: the caller must hold every permission of the role at the binding's scope (this also covers a
	// group binding whose group the caller belongs to, which the direct-subject self check above does not see).
	role, err := s.loadRole(r.Context(), bv.RoleID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	for _, p := range role.Permissions {
		if err := s.Check(r.Context(), p, scope); err != nil {
			httpx.Fail(w, r, apierr.PermissionDenied(p))
			return
		}
	}
	if !in.ExpiresAt.Set { // nothing to change: answer the current binding (If-Match still compared)
		if err := etag.CheckIfMatch(r, bv.Version); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		etag.Set(w, bv.Version)
		httpx.JSON(w, http.StatusOK, bv)
		return
	}
	if err := s.checkGrantCap(r.Context(), actor, role.Permissions, scope, in.ExpiresAt.Value); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := etag.CheckIfMatch(r, bv.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if in.ExpiresAt.Value != nil && !in.ExpiresAt.Value.After(s.now()) {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/expires_at", "out_of_range", "Expiry must be in the future")))
		return
	}

	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		n, err := store.New(tx).UpdateBindingExpiry(r.Context(), store.UpdateBindingExpiryParams{ID: id, ExpiresAt: in.ExpiresAt.Value, Version: bv.Version})
		if err != nil {
			return err
		}
		if n != 1 {
			return apierr.ETagMismatch()
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "role_binding.updated",
			TargetType: "role_binding",
			TargetID:   id,
			Changes:    map[string]any{"before": bv.ExpiresAt, "after": in.ExpiresAt.Value},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	updated, _, _, err := s.loadBinding(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, updated.Version)
	httpx.JSON(w, http.StatusOK, updated)
}

// revokeSubjectSessions ends the sessions of everyone whose admin role changes (AUTH-13): the user, or every current
// member of the group (EXTERNAL-7 #9).
func (s *Service) revokeSubjectSessions(ctx context.Context, q *store.Queries, subjectType string, id uuid.UUID) error {
	switch subjectType {
	case "user":
		return q.DeleteUserSessions(ctx, id)
	case "group":
		return q.DeleteGroupMemberSessions(ctx, store.DeleteGroupMemberSessionsParams{GroupID: id, Now: s.now()})
	}
	return nil
}

// deleteBindingIn deletes one role binding (IAM-09 last-super-admin guard, session strip, audit) in a transaction
// the caller owns; authorization and If-Match are the caller's job (DELETE /role-bindings/{id} and :batchDelete).
func (s *Service) deleteBindingIn(ctx context.Context, tx pgx.Tx, id uuid.UUID, bv *RoleBindingView, scope *module.ScopeRef, roleCode string, isAdminRole bool) error {
	q := store.New(tx)
	if roleCode == RoleSuperAdmin && bv.SubjectType == "user" {
		// IAM-09: lock active super admin users in the same tx to guarantee >= 1 remains.
		actor, _ := module.ActorFrom(ctx)
		uids, err := q.LockActiveSuperAdmins(ctx)
		if err != nil {
			return err
		}
		others := 0
		callerIsSuper := false
		for _, uid := range uids {
			if uid != bv.SubjectID {
				others++
			}
			if uid == actor.ID {
				callerIsSuper = true
			}
		}
		if !callerIsSuper { // EXT M2: re-checked on the locked rows, not on the (possibly stale) actor flag
			return apierr.RoleRequired("super_admin")
		}
		if others == 0 {
			return apierr.New("last_super_admin")
		}
		if others < 2 {
			s.Log.Warn("active super admin count below 2", "remaining", others)
		}
	}

	n, err := q.DeleteBinding(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return apierr.NotFound()
	}
	if roleCode == RoleSuperAdmin && bv.SubjectType == "user" {
		if err := q.SetSuperAdminFlag(ctx, store.SetSuperAdminFlagParams{ID: bv.SubjectID, IsSuperAdmin: false}); err != nil {
			return err
		}
	}
	if isAdminRole {
		if err := s.revokeSubjectSessions(ctx, q, bv.SubjectType, bv.SubjectID); err != nil {
			return err
		}
	}
	return s.auditInTx(ctx, tx, module.AuditEntry{
		Action:     "role_binding.deleted",
		TargetType: "role_binding",
		TargetID:   id,
		Changes:    map[string]any{"subject_type": bv.SubjectType, "subject_id": bv.SubjectID, "role_id": bv.RoleID, "scope": scope},
	})
}

// loadBindingForManage is loadBinding for a caller about to be checked for member:manage at the binding's scope
// (PATCH, DELETE, :batchDelete). A missing binding is permission_denied unless the caller holds member:manage
// globally, so a scoped manager cannot probe which binding ids exist outside its reach (EXT4 #4c).
func (s *Service) loadBindingForManage(ctx context.Context, id uuid.UUID) (*RoleBindingView, *module.ScopeRef, string, error) {
	bv, scope, roleCode, err := s.loadBinding(ctx, id)
	if err != nil && apierr.HasCode(err, apierr.CodeNotFound) && s.Check(ctx, "member:manage", nil) != nil {
		return nil, nil, "", apierr.PermissionDenied("member:manage")
	}
	return bv, scope, roleCode, err
}

// bindingDeletion is a role binding authorized for deletion (prepareDeleteBinding).
type bindingDeletion struct {
	bv          *RoleBindingView
	scope       *module.ScopeRef
	roleCode    string
	isAdminRole bool
}

// prepareDeleteBinding loads binding id and authorizes its deletion, for DELETE /role-bindings/{id} and
// :batchDelete: member:manage on the binding's scope (RBAC-04), then pre (If-Match of the single endpoint), then
// for a super admin binding a super admin caller in a step-up session (EXT M2 / IAM-09).
func (s *Service) prepareDeleteBinding(ctx context.Context, id uuid.UUID, pre func(*RoleBindingView) error) (*bindingDeletion, error) {
	bv, scope, roleCode, err := s.loadBindingForManage(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := s.Check(ctx, "member:manage", scope); err != nil {
		return nil, apierr.PermissionDenied("member:manage")
	}
	if pre != nil {
		if err := pre(bv); err != nil {
			return nil, err
		}
	}
	// A2.1: a failed role read must not silently classify an admin role as a normal one (that would skip the
	// session revocation on delete); fail the request instead.
	role, err := s.loadRole(ctx, bv.RoleID)
	if err != nil {
		return nil, err
	}
	isAdminRole := roleCode == RoleSuperAdmin || slices.ContainsFunc(role.Permissions, isAdminPermission)
	if roleCode == RoleSuperAdmin {
		// EXT M2 / IAM-09: only a super admin in a step-up session may take super admin away (granting it needs
		// the same); member:manage alone must not demote the platform owners.
		if actor, _ := module.ActorFrom(ctx); actor.SubjectType != "user" || !actor.Super {
			return nil, apierr.RoleRequired("super_admin")
		}
		if err := s.requireElevated(ctx); err != nil {
			return nil, err
		}
	}
	return &bindingDeletion{bv: bv, scope: scope, roleCode: roleCode, isAdminRole: isAdminRole}, nil
}

func (s *Service) handleDeleteBinding(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "role_binding_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	d, err := s.prepareDeleteBinding(r.Context(), id, func(bv *RoleBindingView) error { return etag.CheckIfMatch(r, bv.Version) })
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		return s.deleteBindingIn(r.Context(), tx, id, d.bv, d.scope, d.roleCode, d.isAdminRole)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
