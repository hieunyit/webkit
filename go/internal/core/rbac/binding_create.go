package rbac

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/rbac/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/notifyutil"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
)

type scopeInput struct {
	Module string    `json:"module"`
	Type   string    `json:"type"`
	Kind   string    `json:"kind"`
	ID     uuid.UUID `json:"id"`
}

func (si *scopeInput) toRef() *module.ScopeRef {
	if si == nil {
		return nil
	}
	k := si.Type
	if k == "" {
		k = si.Kind
	}
	return &module.ScopeRef{Module: si.Module, Kind: k, ID: si.ID}
}

// createBindingInput is the body of POST /role-bindings.
type createBindingInput struct {
	SubjectType string      `json:"subject_type"`
	SubjectID   uuid.UUID   `json:"subject_id"`
	RoleID      uuid.UUID   `json:"role_id"`
	Scope       *scopeInput `json:"scope"`
	ExpiresAt   *time.Time  `json:"expires_at"`
}

// POST /role-bindings
func (s *Service) handleCreateBinding(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	in, scope, err := s.validateBindingRequest(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	role, err := s.authorizeBindingGrant(r.Context(), actor, in, scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	bindID, err := s.persistBinding(r.Context(), actor, in, role, scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	bv, _, _, err := s.loadBinding(r.Context(), bindID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, bv.Version)
	httpx.Created(w, "/api/v1/role-bindings/"+bv.ID.String(), bv)
}

// validateBindingRequest decodes the body, requires member:manage on the requested scope and only then validates the
// fields.
func (s *Service) validateBindingRequest(r *http.Request) (in createBindingInput, scope *module.ScopeRef, err error) {
	if err := decodeJSON(r, &in); err != nil {
		return in, nil, err
	}
	scope = in.Scope.toRef()
	if err := s.Check(r.Context(), "member:manage", scope); err != nil {
		return in, nil, apierr.PermissionDenied("member:manage")
	}

	var fe []apierr.FieldError
	switch in.SubjectType {
	case "user", "group", "service_account":
	default:
		fe = append(fe, apierr.Field("/subject_type", "not_in_enum", "subject_type must be user, group or service_account"))
	}
	if in.SubjectID == uuid.Nil {
		fe = append(fe, apierr.Field("/subject_id", "required", "subject_id is required"))
	}
	if in.RoleID == uuid.Nil {
		fe = append(fe, apierr.Field("/role_id", "required", "role_id is required"))
	}
	if scope != nil && (scope.Module == "" || scope.Kind == "" || scope.ID == uuid.Nil) {
		fe = append(fe, apierr.Field("/scope", "invalid_format", "scope must have module, type and id"))
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(s.now()) {
		fe = append(fe, apierr.Field("/expires_at", "out_of_range", "Expiry must be in the future"))
	}
	if len(fe) > 0 {
		return in, nil, apierr.Validation(fe...)
	}
	return in, scope, nil
}

// authorizeBindingGrant runs the guards of a new binding, in this order, and returns the role being bound.
func (s *Service) authorizeBindingGrant(ctx context.Context, actor module.Actor, in createBindingInput, scope *module.ScopeRef) (*RoleView, error) {
	// IAM-09: no self privilege escalation (EXT3 R2-S2: also via an own group or a controlled service account).
	if err := s.checkNotOwnSubject(ctx, actor, in.SubjectType, in.SubjectID); err != nil {
		return nil, err
	}

	// Validate subject exists.
	if err := s.verifySubjectExists(ctx, in.SubjectType, in.SubjectID); err != nil {
		return nil, err
	}

	// Load role and its permissions.
	role, err := s.loadRole(ctx, in.RoleID)
	if err != nil {
		if apierr.HasCode(err, apierr.CodeNotFound) {
			return nil, apierr.Validation(apierr.Field("/role_id", "not_found_reference", "Role not found"))
		}
		return nil, err
	}

	// IAM-09: Super admin binding rules.
	if role.Code == RoleSuperAdmin {
		if err := s.checkSuperAdminBinding(ctx, actor, in, scope); err != nil {
			return nil, err
		}
	}

	// Check GlobalOnly permissions when assigning on a scope.
	if scope != nil {
		if err := s.checkBindingScope(ctx, role.ID, scope); err != nil {
			return nil, err
		}
	}

	// RBAC-04 anti-escalation: assigner must hold every permission of the role at the target scope.
	for _, p := range role.Permissions {
		if err := s.Check(ctx, p, scope); err != nil {
			return nil, apierr.PermissionDenied(p)
		}
	}
	// EXT3 R2-S2: the new binding may not outlive the caller's own grant of these permissions.
	if err := s.checkGrantCap(ctx, actor, role.Permissions, scope, in.ExpiresAt); err != nil {
		return nil, err
	}
	return role, nil
}

// checkSuperAdminBinding applies the extra rules for binding the super_admin role.
func (s *Service) checkSuperAdminBinding(ctx context.Context, actor module.Actor, in createBindingInput, scope *module.ScopeRef) error {
	if in.SubjectType != "user" {
		return apierr.Validation(apierr.Field("/subject_type", "not_allowed_type", "Super admin can only be bound directly to a user"))
	}
	if scope != nil {
		return apierr.Validation(apierr.Field("/scope", "not_allowed_type", "Super admin can only be bound system-wide"))
	}
	if in.ExpiresAt != nil {
		return apierr.Validation(apierr.Field("/expires_at", "not_allowed_type", "Super admin bindings cannot expire"))
	}
	// Only a super admin makes another one (EXTERNAL-7 #9), as for taking it away: holding every permission of the
	// role through a custom role is not enough.
	if actor.SubjectType != "user" || !actor.Super {
		return apierr.RoleRequired("super_admin")
	}
	if err := s.requireElevated(ctx); err != nil {
		return err
	}
	return nil
}

// checkBindingScope refuses a role with global-only permissions on a scope, and a scope that does not exist.
func (s *Service) checkBindingScope(ctx context.Context, roleID uuid.UUID, scope *module.ScopeRef) error {
	hasGlobalOnly, err := store.New(s.DB).RoleHasGlobalOnlyPerm(ctx, roleID)
	if err != nil {
		return err
	}
	if hasGlobalOnly {
		return apierr.Validation(apierr.Field("/scope", "not_allowed_type", "Role contains global-only permissions"))
	}
	if entry, ok := s.lookupScope(scope.Module, scope.Kind); ok {
		if info, err := entry.Provider.Get(ctx, scope.ID); err != nil || info == nil {
			return apierr.Validation(apierr.Field("/scope", "not_found_reference", "Scope not found"))
		}
	}
	return nil
}

// persistBinding inserts the binding with its side effects (super admin flag, session revocation, audit,
// notification) in one transaction and returns its id.
func (s *Service) persistBinding(ctx context.Context, actor module.Actor, in createBindingInput, role *RoleView, scope *module.ScopeRef) (uuid.UUID, error) {
	var sm, sk *string
	var sid *uuid.UUID
	if scope != nil {
		sm, sk, sid = &scope.Module, &scope.Kind, &scope.ID
	}
	var createdBy *uuid.UUID
	if actor.SubjectType == "user" && actor.ID != uuid.Nil {
		id := actor.ID
		createdBy = &id
	}
	bindID := newID()
	isAdminRole := role.Code == RoleSuperAdmin || slices.ContainsFunc(role.Permissions, isAdminPermission)

	err := s.withTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		err := q.InsertBinding(ctx, store.InsertBindingParams{
			ID: bindID, SubjectType: in.SubjectType, SubjectID: in.SubjectID, RoleID: role.ID,
			ScopeModule: sm, ScopeKind: sk, ScopeID: sid, ExpiresAt: in.ExpiresAt, CreatedBy: createdBy,
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				// EXT W6: tx is aborted after 23505, so query the committed duplicate on the pool.
				cid, e := store.New(s.DB).FindDuplicateBinding(ctx, store.FindDuplicateBindingParams{
					SubjectType: in.SubjectType, SubjectID: in.SubjectID, RoleID: role.ID, ScopeModule: sm, ScopeKind: sk, ScopeID: sid,
				})
				if e == nil && cid != uuid.Nil {
					return apierr.AlreadyExists(cid.String())
				}
				return apierr.AlreadyExists("")
			}
			return err
		}
		if role.Code == RoleSuperAdmin && in.SubjectType == "user" {
			if err := q.SetSuperAdminFlag(ctx, store.SetSuperAdminFlagParams{ID: in.SubjectID, IsSuperAdmin: true}); err != nil {
				return err
			}
		}
		if isAdminRole {
			if err := s.revokeSubjectSessions(ctx, q, in.SubjectType, in.SubjectID); err != nil {
				return err
			}
		}
		if err := s.auditInTx(ctx, tx, module.AuditEntry{
			Action:     "role_binding.created",
			TargetType: "role_binding",
			TargetID:   bindID,
			Changes:    map[string]any{"subject_type": in.SubjectType, "subject_id": in.SubjectID, "role_id": role.ID, "role_code": role.Code, "scope": scope, "expires_at": in.ExpiresAt},
		}); err != nil {
			return err
		}
		s.notifyBinding(ctx, tx, in, role.Name)
		return nil
	})
	return bindID, err
}

// notifyBinding tells a user subject about the new role, best effort, inside the transaction.
func (s *Service) notifyBinding(ctx context.Context, tx pgx.Tx, in createBindingInput, roleName string) {
	if s.Notify != nil && in.SubjectType == "user" {
		notifyutil.SendBestEffort(ctx, s.Log, s.Notify, tx, module.Notification{
			UserID: in.SubjectID,
			Type:   "core.access_changed",
			Title:  module.I18n{"vi": "Quyền truy cập đã thay đổi", "en": "Access permissions updated"},
			Body:   module.I18n{"vi": "Bạn được gán vai trò " + roleName, "en": "You were assigned role " + roleName},
		})
	}
}
