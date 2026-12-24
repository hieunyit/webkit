package iam

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/validate"
)

type inviteScopeInput struct {
	Module string    `json:"module"`
	Type   string    `json:"type"`
	Kind   string    `json:"kind"`
	ID     uuid.UUID `json:"id"`
}

func (si *inviteScopeInput) toRef() *module.ScopeRef {
	if si == nil {
		return nil
	}
	k := si.Type
	if k == "" {
		k = si.Kind
	}
	return &module.ScopeRef{Module: si.Module, Kind: k, ID: si.ID}
}

type inviteBindingInput struct {
	RoleID    uuid.UUID         `json:"role_id"`
	Scope     *inviteScopeInput `json:"scope"`
	ExpiresAt *time.Time        `json:"expires_at"`
}

type inviteUserInput struct {
	Email        string               `json:"email"`
	Name         string               `json:"name"`
	Locale       string               `json:"locale"`
	GroupIDs     []uuid.UUID          `json:"group_ids"`
	RoleBindings []inviteBindingInput `json:"role_bindings"`
}

// inviteLookup holds what validateInviteInput needs for a whole invitation (POST /users) or batch (:batchInvite),
// fetched in two queries instead of GroupExists/GetRoleInviteInfo per row (EXT4 #7a), plus per-request memos of the
// Authz checks and grant caps, which give the same answer for every row.
type inviteLookup struct {
	actor    module.Actor
	hasActor bool
	groups   map[uuid.UUID][]groupGrant // present key = group exists
	roles    map[uuid.UUID]store.GetRolesInviteInfoRow
	memo     map[string]error
	caps     map[string]*time.Time
}

func (s *Service) newInviteLookup(ctx context.Context, items []inviteUserInput) (*inviteLookup, error) {
	lk := &inviteLookup{groups: map[uuid.UUID][]groupGrant{}, roles: map[uuid.UUID]store.GetRolesInviteInfoRow{},
		memo: map[string]error{}, caps: map[string]*time.Time{}}
	lk.actor, lk.hasActor = module.ActorFrom(ctx)
	var gids, rids []uuid.UUID
	for _, in := range items {
		gids = append(gids, in.GroupIDs...)
		for _, rb := range in.RoleBindings {
			if rb.RoleID != uuid.Nil {
				rids = append(rids, rb.RoleID)
			}
		}
	}
	q := store.New(s.DB)
	if len(gids) > 0 {
		rows, err := q.GroupsInviteInfo(ctx, store.GroupsInviteInfoParams{GroupIds: gids, Now: s.now()})
		if err != nil {
			return nil, err
		}
		for _, g := range rows {
			if !g.HasBinding {
				lk.groups[g.GroupID] = nil // exists, no bindings
				continue
			}
			lk.groups[g.GroupID] = append(lk.groups[g.GroupID], newGroupGrant(g.ScopeModule, g.ScopeKind, g.ScopeID, g.RoleCode, g.Permissions))
		}
	}
	if len(rids) > 0 {
		rows, err := q.GetRolesInviteInfo(ctx, rids)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			lk.roles[r.ID] = r
		}
	}
	return lk, nil
}

func (s *Service) validateInviteInput(ctx context.Context, lk *inviteLookup, prefix string, in *inviteUserInput) ([]apierr.FieldError, error) {
	var fe []apierr.FieldError
	var emailOK bool
	in.Email, emailOK = validate.NormalizeEmail(in.Email)
	in.Name = strings.TrimSpace(in.Name)
	if !emailOK {
		fe = append(fe, apierr.Field(prefix+"/email", "invalid_format", "Invalid email"))
	}
	if in.Name == "" || len([]rune(in.Name)) > 200 {
		fe = append(fe, apierr.Field(prefix+"/name", "invalid_format", "Name must be 1-200 characters"))
	}
	if in.Locale == "" {
		in.Locale = "vi"
	} else if in.Locale != "vi" && in.Locale != "en" {
		fe = append(fe, apierr.Field(prefix+"/locale", "not_in_enum", "Only vi and en are supported"))
	}
	if lk.hasActor { // H3: group_ids hand over the groups' roles
		if err := s.checkInviteGroups(ctx, lk, in.GroupIDs); err != nil {
			return nil, err
		}
	}
	for i, gid := range in.GroupIDs {
		grants, exists := lk.groups[gid]
		if !exists {
			fe = append(fe, apierr.Field(prefix+"/group_ids/"+itoa(i), "not_found_reference", "Group not found"))
			continue
		}
		// EXT4 #2: an invitation membership is permanent, so it may not outlive the caller's grant of the group's roles.
		for _, g := range grants {
			cf, err := s.termCapField(ctx, lk.caps, g.perms, g.scope, nil, prefix+"/group_ids/"+itoa(i))
			if err != nil {
				return nil, err
			}
			if cf != nil {
				fe = append(fe, *cf)
				break
			}
		}
	}
	c := authzChecker{authz: s.Authz, memo: lk.memo}
	for i, rb := range in.RoleBindings {
		sc := rb.Scope.toRef()
		if rb.RoleID == uuid.Nil {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/role_id", "required", "role_id is required"))
			continue
		}
		info, ok := lk.roles[rb.RoleID]
		if !ok {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/role_id", "not_found_reference", "Role not found"))
			continue
		}
		roleCode, perms, hasGlobalOnly := info.Code, info.Permissions, info.HasGlobalOnly
		if roleCode == rbac.RoleSuperAdmin {
			if sc != nil {
				fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/scope", "not_allowed_type", "Super admin can only be bound system-wide"))
			}
			if rb.ExpiresAt != nil {
				fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/expires_at", "not_allowed_type", "Super admin bindings cannot expire"))
			}
			if lk.actor.SubjectType != "user" || !lk.actor.Super { // as POST /role-bindings (EXTERNAL-7 #9)
				return nil, apierr.RoleRequired("super_admin")
			}
			if err := s.auth().RequireElevated(ctx); err != nil {
				return nil, err
			}
		}
		if sc != nil && hasGlobalOnly {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/scope", "not_allowed_type", "Role contains global-only permissions"))
		}
		if rb.ExpiresAt != nil && !rb.ExpiresAt.After(s.now()) {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/expires_at", "out_of_range", "Expiry must be in the future"))
		}
		if s.Authz != nil {
			if err := c.check(ctx, "member:manage", sc); err != nil {
				return nil, apierr.PermissionDenied("member:manage")
			}
			for _, p := range perms {
				if err := c.check(ctx, p, sc); err != nil {
					return nil, apierr.PermissionDenied(p)
				}
			}
			// EXT4 #2: the invited binding (permanent: the spec has no expires_at here) may not outlive the caller's own
			// grant, as POST /role-bindings.
			cf, err := s.termCapField(ctx, lk.caps, perms, sc, rb.ExpiresAt, prefix+"/role_bindings/"+itoa(i))
			if err != nil {
				return nil, err
			}
			if cf != nil {
				fe = append(fe, *cf)
			}
		}
	}
	return fe, nil
}

func (s *Service) insertInvitedUserTx(ctx context.Context, tx pgx.Tx, actor module.Actor, in inviteUserInput) (uuid.UUID, string, error) {
	uid := newID()
	q := store.New(tx)
	isSuper := false
	for _, rb := range in.RoleBindings {
		code, err := q.GetRoleCode(ctx, rb.RoleID)
		if err != nil && !db.IsNoRows(err) { // an unknown role is refused by the binding's foreign key
			return uuid.Nil, "", err
		}
		if code == rbac.RoleSuperAdmin {
			isSuper = true
		}
	}
	if err := q.InsertInvitedUser(ctx, store.InsertInvitedUserParams{ID: uid, Email: in.Email, Name: in.Name, Locale: in.Locale, IsSuperAdmin: isSuper}); err != nil {
		if db.IsUniqueViolation(err) {
			// EXT W6: tx is aborted after 23505; look the conflicting row up on the pool.
			if cid, e := store.New(s.DB).UserIDByEmail(ctx, in.Email); e == nil && cid != uuid.Nil {
				return uuid.Nil, "", apierr.AlreadyExists(cid.String())
			}
			return uuid.Nil, "", apierr.AlreadyExists("")
		}
		return uuid.Nil, "", err
	}
	var addedBy *uuid.UUID
	if actor.SubjectType == "user" && actor.ID != uuid.Nil {
		id := actor.ID
		addedBy = &id
	}
	for _, gid := range in.GroupIDs {
		if err := q.AddManualGroupMember(ctx, store.AddManualGroupMemberParams{GroupID: gid, UserID: uid, AddedBy: addedBy}); err != nil {
			return uuid.Nil, "", err
		}
	}
	for _, rb := range in.RoleBindings {
		sc := rb.Scope.toRef()
		var sm, sk *string
		var sid *uuid.UUID
		if sc != nil {
			sm, sk, sid = &sc.Module, &sc.Kind, &sc.ID
		}
		if err := q.InsertInvitedBinding(ctx, store.InsertInvitedBindingParams{
			ID: newID(), SubjectID: uid, RoleID: rb.RoleID, ScopeModule: sm, ScopeKind: sk, ScopeID: sid, ExpiresAt: rb.ExpiresAt, CreatedBy: addedBy,
		}); err != nil {
			return uuid.Nil, "", err
		}
	}
	tok, err := s.auth().IssueInvitation(ctx, tx, uid)
	if err != nil {
		return uuid.Nil, "", err
	}
	changes := map[string]any{"locale": in.Locale, "group_ids": in.GroupIDs, "role_bindings_count": len(in.RoleBindings)}
	if isSuper {
		changes["grants_super_admin"] = true // SEC-27: the invitation itself binds super_admin
	} else if err := s.markSuperAdminGrant(ctx, tx, changes, in.GroupIDs...); err != nil {
		return uuid.Nil, "", err
	}
	if err := s.auditInTx(ctx, tx, module.AuditEntry{
		Action:     "user.invited",
		TargetType: "user",
		TargetID:   uid,
		Changes:    changes,
	}); err != nil {
		return uuid.Nil, "", err
	}
	return uid, tok, nil
}

// POST /users (IAM-02)
func (s *Service) handleInviteUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	var in inviteUserInput
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	lk, err := s.newInviteLookup(r.Context(), []inviteUserInput{in})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	fe, err := s.validateInviteInput(r.Context(), lk, "", &in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(fe) > 0 {
		httpx.Fail(w, r, apierr.Validation(fe...))
		return
	}

	var uid uuid.UUID
	var tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		var e error
		uid, tok, e = s.insertInvitedUserTx(r.Context(), tx, actor, in)
		return e
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpInviteMail, uid, in.Email, "auth.invitation", "/invite", tok)
	u, _, err := s.loadUser(r.Context(), uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.Created(w, "/api/v1/users/"+u.ID.String(), u)
}

// resendInvitationIn is the body of :resendInvitation inside a transaction the caller owns; the caller sends the mail.
func (s *Service) resendInvitationIn(ctx context.Context, tx pgx.Tx, id uuid.UUID) (email, tok string, err error) {
	row, err := store.New(tx).LockUserEmailStatus(ctx, id)
	if err != nil {
		return "", "", db.NotFound(err)
	}
	if row.Status != "invited" {
		return "", "", apierr.New("invalid_state_transition")
	}
	if err := s.checkSuperAdminTarget(ctx, tx, id); err != nil { // EXT4 #1: invited super admin
		return "", "", err
	}
	if tok, err = s.auth().IssueInvitation(ctx, tx, id); err != nil {
		return "", "", err
	}
	return row.Email, tok, s.auditInTx(ctx, tx, module.AuditEntry{Action: "user.invitation_resent", TargetType: "user", TargetID: id})
}

// POST /users/{user_id}:resendInvitation
func (s *Service) handleResendInvitation(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var email, tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		var e error
		email, tok, e = s.resendInvitationIn(r.Context(), tx, id)
		return e
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpInviteMail, id, email, "auth.invitation", "/invite", tok)
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:revokeInvitation
func (s *Service) handleRevokeInvitation(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockUserStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		if st != "invited" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT4 #1: invited super admin
			return err
		}
		if err := q.RevokeInvitations(r.Context(), id); err != nil {
			return err
		}
		if err := s.stripUserAccessTx(r.Context(), tx, id); err != nil {
			return err
		}
		if err := q.MarkInvitationRevokedUser(r.Context(), id); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.invitation_revoked",
			TargetType: "user",
			TargetID:   id,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}
