package iam

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// GrantCapProvider is optionally implemented by Deps.Authz (rbac.Service, EXT4 #2): the latest time until which the
// caller in ctx holds every permission in perms at scope (nil: no limit). A grant handed out indirectly (invitation
// role bindings and groups, group membership) may not outlive it, the rule POST /role-bindings applies (EXT3 R2-S2).
type GrantCapProvider interface {
	GrantCap(ctx context.Context, perms []string, scope *module.ScopeRef) (*time.Time, error)
}

// groupGrant is one active binding of a group (GroupBindingGrants / GroupsInviteInfo).
type groupGrant struct {
	scope    *module.ScopeRef
	roleCode string
	perms    []string
}

func newGroupGrant(sm, sk *string, sid *uuid.UUID, code *string, perms []string) groupGrant {
	g := groupGrant{perms: perms}
	if sm != nil && sk != nil && sid != nil {
		g.scope = &module.ScopeRef{Module: *sm, Kind: *sk, ID: *sid}
	}
	if code != nil {
		g.roleCode = *code
	}
	return g
}

func (s *Service) groupGrants(ctx context.Context, groupID uuid.UUID) ([]groupGrant, error) {
	return s.groupGrantsIn(ctx, s.DB, groupID)
}

// groupGrantsIn is groupGrants read through q (the batch transaction of :batchAdd, B8).
func (s *Service) groupGrantsIn(ctx context.Context, q store.DBTX, groupID uuid.UUID) ([]groupGrant, error) {
	rows, err := store.New(q).GroupBindingGrants(ctx, store.GroupBindingGrantsParams{GroupID: groupID, Now: s.now()})
	if err != nil {
		return nil, err
	}
	out := make([]groupGrant, len(rows))
	for i, g := range rows {
		out[i] = newGroupGrant(g.ScopeModule, g.ScopeKind, g.ScopeID, g.RoleCode, g.Permissions)
	}
	return out, nil
}

func scopeKey(sc *module.ScopeRef) string {
	if sc == nil {
		return ""
	}
	return "|" + sc.Module + "|" + sc.Kind + "|" + sc.ID.String()
}

// authzChecker is Authz.Check, memoized for one request when non-nil (a :batchInvite asks the same questions per row).
type authzChecker struct {
	authz module.Authz
	memo  map[string]error
}

func (c *authzChecker) check(ctx context.Context, perm string, sc *module.ScopeRef) error {
	if c.memo == nil {
		return c.authz.Check(ctx, perm, sc)
	}
	key := perm + scopeKey(sc)
	if err, ok := c.memo[key]; ok {
		return err
	}
	err := c.authz.Check(ctx, perm, sc)
	c.memo[key] = err
	return err
}

// checkGroupGrantable is the group side of RBAC-04 / IAM-09 anti-escalation (SECREV H3). Adding a member to a group
// hands that member every role the group is bound to, so the caller may only do it for roles it could bind directly:
// for each active binding of the group it must hold member:manage and every permission of the role, at the binding's
// scope. Adding oneself to a group that carries any binding is refused outright (self_action_forbidden), matching the
// direct-binding rule. Groups without bindings stay open to group:manage holders.
func (s *Service) checkGroupGrantable(ctx context.Context, actor module.Actor, groupID uuid.UUID, targets ...uuid.UUID) error {
	grants, err := s.groupGrants(ctx, groupID)
	if err != nil {
		return err
	}
	return s.checkGroupGrants(ctx, nil, actor, grants, targets...)
}

// checkGroupGrantableUntil is checkGroupGrantable plus the term cap (EXT4 #2): the membership (expiresAt, nil =
// permanent) may not outlive the caller's own grant of any of the group's roles at the binding's scope. The group's
// bindings are read through q (s.DB, or the caller's transaction).
func (s *Service) checkGroupGrantableUntil(ctx context.Context, q store.DBTX, actor module.Actor, groupID uuid.UUID, expiresAt *time.Time, targets ...uuid.UUID) error {
	grants, err := s.groupGrantsIn(ctx, q, groupID)
	if err != nil {
		return err
	}
	if err := s.checkGroupGrants(ctx, nil, actor, grants, targets...); err != nil {
		return err
	}
	return s.checkGroupTermCap(ctx, grants, expiresAt, "/expires_at")
}

func (s *Service) checkGroupGrants(ctx context.Context, memo map[string]error, actor module.Actor, grants []groupGrant, targets ...uuid.UUID) error {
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
	c := authzChecker{authz: s.Authz, memo: memo}
	for _, g := range grants {
		if g.roleCode == rbac.RoleSuperAdmin {
			return apierr.RoleRequired("super_admin")
		}
		if err := c.check(ctx, "member:manage", g.scope); err != nil {
			return apierr.PermissionDenied("member:manage")
		}
		for _, p := range g.perms {
			if err := c.check(ctx, p, g.scope); err != nil {
				return apierr.PermissionDenied(p)
			}
		}
	}
	return nil
}

// checkGroupTermCap rejects a membership term beyond the caller's own grant of a group binding's permissions.
func (s *Service) checkGroupTermCap(ctx context.Context, grants []groupGrant, expiresAt *time.Time, pointer string) error {
	for _, g := range grants {
		fe, err := s.termCapField(ctx, nil, g.perms, g.scope, expiresAt, pointer)
		if err != nil {
			return err
		}
		if fe != nil {
			return apierr.Validation(*fe)
		}
	}
	return nil
}

// termCapField compares expiresAt (nil = permanent) with GrantCap for perms at scope: a field error when beyond it.
// caps, when non-nil, memoizes GrantCap for one request.
func (s *Service) termCapField(ctx context.Context, caps map[string]*time.Time, perms []string, scope *module.ScopeRef, expiresAt *time.Time, pointer string) (*apierr.FieldError, error) {
	cp, ok := s.Authz.(GrantCapProvider)
	if !ok || len(perms) == 0 {
		return nil, nil
	}
	key := strings.Join(perms, ",") + scopeKey(scope)
	limit, hit := caps[key]
	if !hit {
		var err error
		if limit, err = cp.GrantCap(ctx, perms, scope); err != nil {
			return nil, err
		}
		if caps != nil {
			caps[key] = limit
		}
	}
	if limit == nil || (expiresAt != nil && !expiresAt.After(*limit)) {
		return nil, nil
	}
	fe := apierr.Field(pointer, "out_of_range",
		"Expiry may not exceed your own grant of these permissions ("+limit.UTC().Format(time.RFC3339)+")")
	return &fe, nil
}

// checkInviteGroups applies the same rule to the group_ids of an invitation (POST /users, :batchInvite). The new
// user is never the caller, so only the grant check applies; sending group_ids also needs group:manage.
func (s *Service) checkInviteGroups(ctx context.Context, lk *inviteLookup, groupIDs []uuid.UUID) error {
	if len(groupIDs) == 0 {
		return nil
	}
	if s.Authz == nil {
		return apierr.PermissionDenied("group:manage")
	}
	c := authzChecker{authz: s.Authz, memo: lk.memo}
	if err := c.check(ctx, "group:manage", nil); err != nil {
		return apierr.PermissionDenied("group:manage")
	}
	for _, gid := range groupIDs {
		if err := s.checkGroupGrants(ctx, lk.memo, lk.actor, lk.groups[gid]); err != nil {
			return err
		}
	}
	return nil
}
