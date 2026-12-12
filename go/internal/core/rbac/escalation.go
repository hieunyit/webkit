package rbac

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// checkRolePermsGrantable is the role-definition side of RBAC-04 anti-escalation (EXT C1). A custom role is a global
// object that can later be bound at any scope, so every permission put into it must be held by the caller at the
// system-wide level. Without this a role:manage holder could add system:manage (or any permission) to a role it is
// already bound to and grant itself everything.
func (s *Service) checkRolePermsGrantable(ctx context.Context, perms []string) error {
	for _, p := range perms {
		if err := s.Check(ctx, p, nil); err != nil {
			return apierr.PermissionDenied(p)
		}
	}
	return nil
}

// checkRolePatchAllowed guards PATCH /roles/{id} when the permission set changes (EXT C1, RBAC-04, IAM-09):
//   - every added permission must be held by the caller system-wide;
//   - the caller may not change a role that is currently granted to itself (directly or via a group): that would be
//     changing its own privileges (self_action_forbidden), mirroring the direct-binding rule;
//   - a permission marked is_global_only may not be added to a role that has a scoped binding, the same rule as
//     POST /role-bindings enforces for scoped bindings.
func (s *Service) checkRolePatchAllowed(ctx context.Context, roleID uuid.UUID, before, after []string) error {
	added, removed := diffStrings(before, after)
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}
	if actor, ok := module.ActorFrom(ctx); ok && actor.ID != uuid.Nil {
		bound, err := store.New(s.DB).RoleBoundToSubject(ctx, store.RoleBoundToSubjectParams{
			RoleID: roleID, Now: s.now(), SubjectType: actor.SubjectType, SubjectID: actor.ID,
		})
		if err != nil {
			return err
		}
		if bound {
			return apierr.New("self_action_forbidden").WithDetail("Cannot change the permissions of a role bound to yourself")
		}
	}
	if len(added) == 0 {
		return nil
	}
	if err := s.checkRolePermsGrantable(ctx, added); err != nil {
		return err
	}
	q := store.New(s.DB)
	globalOnly, err := q.PermissionsGlobalOnly(ctx, added)
	if err != nil {
		return err
	}
	if len(globalOnly) > 0 {
		scoped, err := q.RoleHasScopedBinding(ctx, roleID)
		if err != nil {
			return err
		}
		if scoped {
			return apierr.Validation(apierr.Field("/permissions", "not_allowed_type",
				"Role has scoped bindings; cannot add a global-only permission: "+globalOnly[0]))
		}
	}
	return nil
}

// checkNotOwnSubject is the IAM-09 self-grant rule for POST/PATCH /role-bindings (EXT3 R2-S2). Besides the caller
// itself, a group the caller is an active member of and a service account the caller controls (owner, creator or
// token minter) are the caller's own subjects: granting them a role is granting it to oneself. Only a super admin in
// an elevated session may do that for groups and service accounts; a direct self-grant is always refused.
func (s *Service) checkNotOwnSubject(ctx context.Context, actor module.Actor, subjType string, subjID uuid.UUID) error {
	if subjType == actor.SubjectType && subjID == actor.ID {
		return apierr.New("self_action_forbidden")
	}
	if actor.SubjectType != "user" || actor.ID == uuid.Nil {
		return nil
	}
	q := store.New(s.DB)
	var own bool
	var err error
	switch subjType {
	case "group":
		own, err = q.UserInGroup(ctx, store.UserInGroupParams{GroupID: subjID, UserID: actor.ID, Now: s.now()})
	case "service_account":
		own, err = q.ServiceAccountControlledBy(ctx, store.ServiceAccountControlledByParams{SaID: subjID, UserID: actor.ID})
	}
	if err != nil || !own {
		return err
	}
	if actor.Super && s.requireElevated(ctx) == nil {
		return nil
	}
	return apierr.New("self_action_forbidden").WithDetail("Cannot bind a role to a group you belong to or a service account you control")
}

// grantCap returns the latest time until which the caller holds every permission in perms at scope (nil: no
// limit). A binding created or re-termed by a non-super-admin must not outlive the caller's own grant of the
// permissions it hands out (EXT3 R2-S2): a temporary holder cannot turn its grant into a permanent one by proxy.
func (s *Service) grantCap(ctx context.Context, actor module.Actor, perms []string, scope *module.ScopeRef) (*time.Time, error) {
	if actor.Super || len(perms) == 0 || actor.ID == uuid.Nil {
		return nil, nil
	}
	grants, err := s.EffectivePermissionsForSubject(ctx, actor.SubjectType, actor.ID, scope)
	if err != nil {
		return nil, err
	}
	var limit *time.Time
	for _, p := range perms {
		held, best := false, (*time.Time)(nil)
		for _, g := range grants {
			// EXT4 #2: a global target only counts the caller's global grants (with scope == nil the query returns
			// scoped bindings too); a scoped target already gets global + that scope and its ancestors.
			if scope == nil && g.Scope != nil {
				continue
			}
			if !slices.Contains(g.Permissions, p) {
				continue
			}
			if g.ExpiresAt == nil {
				held, best = true, nil
				break
			}
			if !held || best.Before(*g.ExpiresAt) {
				held, best = true, g.ExpiresAt
			}
		}
		if held && best != nil && (limit == nil || best.Before(*limit)) {
			limit = best
		}
	}
	return limit, nil
}

// GrantCap is grantCap for the actor in ctx, for grants handed out outside /role-bindings (iam: invitations with
// role bindings or groups, group membership): nil means no limit (EXT4 #2).
func (s *Service) GrantCap(ctx context.Context, perms []string, scope *module.ScopeRef) (*time.Time, error) {
	actor, _ := module.ActorFrom(ctx)
	return s.grantCap(ctx, actor, perms, scope)
}

// checkGrantCap rejects an expiry (nil = permanent) beyond the caller's own grant.
func (s *Service) checkGrantCap(ctx context.Context, actor module.Actor, perms []string, scope *module.ScopeRef, expiresAt *time.Time) error {
	limit, err := s.grantCap(ctx, actor, perms, scope)
	if err != nil || limit == nil {
		return err
	}
	if expiresAt == nil || expiresAt.After(*limit) {
		return apierr.Validation(apierr.Field("/expires_at", "out_of_range",
			"Expiry cannot exceed your own grant expiry ("+limit.UTC().Format(time.RFC3339)+")"))
	}
	return nil
}
