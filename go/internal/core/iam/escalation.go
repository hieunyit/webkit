package iam

import (
	"context"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// checkGroupGrantable is the group side of RBAC-04 / IAM-09 anti-escalation (SECREV H3). Adding a member to a group
// hands that member every role the group is bound to, so the caller may only do it for roles it could bind directly:
// for each active binding of the group it must hold member:manage and every permission of the role, at the binding's
// scope. Adding oneself to a group that carries any binding is refused outright (self_action_forbidden), matching the
// direct-binding rule. Groups without bindings stay open to group:manage holders.
func (s *Service) checkGroupGrantable(ctx context.Context, actor module.Actor, groupID uuid.UUID, targets ...uuid.UUID) error {
	grants, err := store.New(s.DB).GroupBindingGrants(ctx, store.GroupBindingGrantsParams{GroupID: groupID, Now: s.now()})
	if err != nil {
		return err
	}
	if len(grants) == 0 {
		return nil
	}
	if actor.SubjectType == "user" {
		for _, t := range targets {
			if t == actor.ID {
				return apierr.New("self_action_forbidden")
			}
		}
	}
	if s.Authz == nil {
		return apierr.PermissionDenied("member:manage")
	}
	for _, g := range grants {
		var sc *module.ScopeRef
		if g.ScopeModule != nil && g.ScopeKind != nil && g.ScopeID != nil {
			sc = &module.ScopeRef{Module: *g.ScopeModule, Kind: *g.ScopeKind, ID: *g.ScopeID}
		}
		if g.RoleCode != nil && *g.RoleCode == rbac.RoleSuperAdmin {
			return apierr.PermissionDenied("super_admin")
		}
		if err := s.Authz.Check(ctx, "member:manage", sc); err != nil {
			return apierr.PermissionDenied("member:manage")
		}
		for _, p := range g.Permissions {
			if err := s.Authz.Check(ctx, p, sc); err != nil {
				return apierr.PermissionDenied(p)
			}
		}
	}
	return nil
}

// checkInviteGroups applies the same rule to the group_ids of an invitation (POST /users, :batchInvite). The new
// user is never the caller, so only the grant check applies; sending group_ids also needs group:manage.
func (s *Service) checkInviteGroups(ctx context.Context, actor module.Actor, groupIDs []uuid.UUID) error {
	if len(groupIDs) == 0 {
		return nil
	}
	if s.Authz == nil {
		return apierr.PermissionDenied("group:manage")
	}
	if err := s.Authz.Check(ctx, "group:manage", nil); err != nil {
		return apierr.PermissionDenied("group:manage")
	}
	for _, gid := range groupIDs {
		if err := s.checkGroupGrantable(ctx, actor, gid); err != nil {
			return err
		}
	}
	return nil
}
