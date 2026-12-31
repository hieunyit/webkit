package iam

import (
	"context"
	"fmt"
	"github.com/hieunyit/webkit/go/platform/etag"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/notifyutil"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

type GroupView struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	MemberCount int       `json:"member_count"`
	Source      string    `json:"source"` // manual | idp | scim (N6, read-only)
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type GroupMemberView struct {
	User      UserRef    `json:"user"`
	Source    string     `json:"source"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	AddedBy   *uuid.UUID `json:"added_by,omitempty"`
	AddedAt   time.Time  `json:"added_at"`
}

func (s *Service) loadGroup(ctx context.Context, id uuid.UUID) (*GroupView, error) {
	r, err := store.New(s.DB).GetGroup(ctx, store.GetGroupParams{ID: id, Now: s.now()})
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &GroupView{ID: r.ID, Name: r.Name, Description: r.Description, MemberCount: int(r.MemberCount), Source: r.Source, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, nil
}

// GET /groups
func (s *Service) handleListGroups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	search := strings.TrimSpace(q.Get("q"))
	memberUserStr := strings.TrimSpace(q.Get("member_user_id"))
	fhash := filterHash("groups", search, memberUserStr)
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(groupSort))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if search != "" && len([]rune(search)) < 2 {
		httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "q", Code: "too_short", Message: "At least 2 characters"}))
		return
	}
	var memberUser *uuid.UUID
	if memberUserStr != "" {
		uid, err := uuid.Parse(memberUserStr)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid member_user_id"))
			return
		}
		memberUser = &uid
	}
	pg, err := s.queryGroups(r.Context(), search, memberUser, limit, after, includeTotal)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, keysetResponse(s.PageKey, fhash, pg, limit, includeTotal))
}

// POST /groups
func (s *Service) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || len([]rune(in.Name)) > 100 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/name", "invalid_format", "Group name must be 1-100 characters")))
		return
	}
	if len([]rune(in.Description)) > 500 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/description", "too_long", "Description must be at most 500 characters")))
		return
	}
	id := newID()
	err := s.withTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.InsertGroup(r.Context(), store.InsertGroupParams{ID: id, Name: in.Name, Description: in.Description}); err != nil {
			if db.IsUniqueViolation(err) {
				// EXT W6: tx is aborted after 23505; look the conflicting row up on the pool.
				if cid, e := store.New(s.DB).GroupIDByName(r.Context(), in.Name); e == nil && cid != uuid.Nil {
					return apierr.AlreadyExists(cid.String())
				}
				return apierr.AlreadyExists("")
			}
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "group.created",
			TargetType: "group",
			TargetID:   id,
			Changes:    map[string]any{"name": in.Name},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	g, err := s.loadGroup(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, g.Version)
	httpx.Created(w, "/api/v1/groups/"+g.ID.String(), g)
}

// GET /groups/{group_id}
func (s *Service) handleGetGroup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "group_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	g, err := s.loadGroup(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, g.Version)
	httpx.JSON(w, http.StatusOK, g)
}

// PATCH /groups/{group_id}
func (s *Service) handlePatchGroup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "group_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cur, err := s.loadGroup(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := etag.CheckIfMatch(r, cur.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	name, desc := cur.Name, cur.Description
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 100 {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/name", "invalid_format", "Group name must be 1-100 characters")))
			return
		}
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
		if len([]rune(desc)) > 500 {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/description", "too_long", "Description must be at most 500 characters")))
			return
		}
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		n, err := store.New(tx).UpdateGroup(r.Context(), store.UpdateGroupParams{ID: id, Name: name, Description: desc, Version: cur.Version})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apierr.AlreadyExists("")
			}
			return err
		}
		if n != 1 {
			return apierr.ETagMismatch()
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "group.updated",
			TargetType: "group",
			TargetID:   id,
			Changes:    map[string]any{"name": name, "description": desc},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	g, err := s.loadGroup(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, g.Version)
	httpx.JSON(w, http.StatusOK, g)
}

// DELETE /groups/{group_id}
func (s *Service) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "group_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "groups", id); err != nil {
			return err
		}
		q := store.New(tx)
		name, err := q.LockGroupName(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		cnt, err := q.CountGroupBindings(r.Context(), id)
		if err != nil {
			return err
		}
		if cnt > 0 {
			return apierr.InUse(int(cnt))
		}
		// Bindings on a plugin scope backed by this group (module.GroupScope) go in the same transaction: authz matches
		// a binding by scope id alone, so they would keep granting access to the plugin's data for the deleted group.
		scoped, err := q.DeleteGroupScopedBindings(r.Context(), id)
		if err != nil {
			return err
		}
		for _, b := range scoped {
			if err := s.auditInTx(r.Context(), tx, module.AuditEntry{
				Action:     "role_binding.deleted",
				TargetType: "role_binding",
				TargetID:   b.ID,
				Changes: map[string]any{"subject_type": b.SubjectType, "subject_id": b.SubjectID, "role_id": b.RoleID,
					"scope_module": b.ScopeModule, "scope_kind": b.ScopeKind, "scope_id": id, "cause": "group_deleted"},
			}); err != nil {
				return err
			}
		}
		if err := q.DeleteGroup(r.Context(), id); err != nil {
			return err
		}
		// Plugins whose scope is the group (module.GroupScope) clean their own data on this event; the core has already
		// revoked their machine credentials on it (trigger revoke_machine_group).
		if s.Events != nil {
			if err := s.Events.Publish(r.Context(), tx, "scope.deleted", map[string]any{"module": "iam", "kind": "group", "id": id}); err != nil {
				return err
			}
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "group.deleted",
			TargetType: "group",
			TargetID:   id,
			Changes:    map[string]any{"name": name},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (s *Service) subjectBindingScopes(ctx context.Context, subjectType string, subjectID uuid.UUID) ([]*module.ScopeRef, error) {
	rows, err := store.New(s.DB).SubjectBindingScopes(ctx, store.SubjectBindingScopesParams{SubjectType: subjectType, SubjectID: subjectID, Now: s.now()})
	if err != nil {
		return nil, err
	}
	var scopes []*module.ScopeRef
	for _, r := range rows {
		if r.ScopeModule == nil || r.ScopeKind == nil || r.ScopeID == nil {
			scopes = append(scopes, nil)
		} else {
			scopes = append(scopes, &module.ScopeRef{Module: *r.ScopeModule, Kind: *r.ScopeKind, ID: *r.ScopeID})
		}
	}
	return scopes, nil
}

// GET /groups/{group_id}/members: requires group:manage OR member:manage at every scope where group has bindings.
func (s *Service) handleListGroupMembers(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "group_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if _, err := s.loadGroup(r.Context(), id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if s.Authz == nil {
		httpx.Fail(w, r, apierr.PermissionDenied("group:manage"))
		return
	}
	if s.Authz.Check(r.Context(), "group:manage", nil) != nil {
		scopes, err := s.subjectBindingScopes(r.Context(), "group", id)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if len(scopes) == 0 {
			if s.Authz.Check(r.Context(), "member:manage", nil) != nil {
				httpx.Fail(w, r, apierr.PermissionDenied("group:manage"))
				return
			}
		} else {
			for _, sc := range scopes {
				if s.Authz.Check(r.Context(), "member:manage", sc) != nil {
					httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
					return
				}
			}
		}
	}

	fhash := filterHash("group_members", id.String())
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(memberSort))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pg, err := s.queryGroupMembers(r.Context(), id, limit, after, includeTotal)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, keysetResponse(s.PageKey, fhash, pg, limit, includeTotal))
}

func (s *Service) loadGroupMember(ctx context.Context, groupID, userID uuid.UUID) (*GroupMemberView, error) {
	r, err := store.New(s.DB).GetGroupMember(ctx, store.GetGroupMemberParams{GroupID: groupID, UserID: userID})
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &GroupMemberView{User: UserRef{ID: r.ID, Name: r.Name, Email: r.Email}, Source: r.Source, ExpiresAt: r.ExpiresAt, AddedBy: r.AddedBy, AddedAt: r.AddedAt}, nil
}

// checkAddGroupMember is the pre-check of adding userID to groupID (POST /groups/{id}/members and :batchAdd): the
// user must be active, and the actor may not grant the group's roles beyond its own (SECREV H3), nor for longer than
// its own grant (EXT4 #2). The user and the group's bindings are read through q: s.DB for the single endpoint, the
// batch transaction (after its Lock) for :batchAdd.
func (s *Service) checkAddGroupMember(ctx context.Context, q store.DBTX, actor module.Actor, groupID, userID uuid.UUID, expiresAt *time.Time) error {
	userExists, err := store.New(q).ActiveUserExists(ctx, userID)
	if err != nil {
		return err
	}
	if !userExists {
		return apierr.Validation(apierr.Field("/user_id", "not_found_reference", "User not found or disabled"))
	}
	return s.checkGroupGrantableUntil(ctx, q, actor, groupID, expiresAt, userID) // H3 + EXT4 #2 term cap
}

// addGroupMemberIn inserts a manual member, audits it and notifies the member managers of a privileged group, in a
// transaction the caller owns (POST /groups/{id}/members and :batchAdd). Authorization is the caller's job.
func (s *Service) addGroupMemberIn(ctx context.Context, tx pgx.Tx, actor module.Actor, groupName string, groupID, userID uuid.UUID, expiresAt *time.Time, notify bool) error {
	var addedBy *uuid.UUID
	if actor.SubjectType == "user" && actor.ID != uuid.Nil {
		aid := actor.ID
		addedBy = &aid
	}
	q := store.New(tx)
	if err := q.DeleteExpiredGroupMember(ctx, store.DeleteExpiredGroupMemberParams{GroupID: groupID, UserID: userID, Now: s.now()}); err != nil {
		return err
	}
	if err := q.InsertGroupMember(ctx, store.InsertGroupMemberParams{GroupID: groupID, UserID: userID, ExpiresAt: expiresAt, AddedBy: addedBy}); err != nil {
		if db.IsUniqueViolation(err) {
			return apierr.AlreadyExists(userID.String())
		}
		return err
	}
	if err := rbac.RevokeSessionsOnGroupChange(ctx, tx, s.now(), []uuid.UUID{userID}, groupID); err != nil {
		return err
	}
	changes := map[string]any{"user_id": userID, "expires_at": expiresAt}
	if err := s.markSuperAdminGrant(ctx, tx, changes, groupID); err != nil {
		return err
	}
	// Finish manager lookups and notifications before taking the audit chain lock.
	if notify {
		if err := s.notifyGroupMembersAdded(ctx, tx, actor, groupName, groupID, 1); err != nil {
			return err
		}
	}
	return s.auditInTx(ctx, tx, module.AuditEntry{
		Action:     "group.member_added",
		TargetType: "group",
		TargetID:   groupID,
		Changes:    changes,
	})
}

// markSuperAdminGrant sets changes["grants_super_admin"] = true when one of groupIDs holds an active super_admin
// binding: a member added to it becomes super admin indirectly, and the audit core counts the entry as
// webkit_security_events_total{action="rbac.super_admin_granted"} like a direct super_admin binding (SEC-27,
// COMPLIANCE v5 gap #2).
func (s *Service) markSuperAdminGrant(ctx context.Context, tx pgx.Tx, changes map[string]any, groupIDs ...uuid.UUID) error {
	if len(groupIDs) == 0 {
		return nil
	}
	sup, err := store.New(tx).GroupsGrantSuperAdmin(ctx, store.GroupsGrantSuperAdminParams{GroupIds: groupIDs, Now: s.now()})
	if err != nil {
		return err
	}
	if sup {
		changes["grants_super_admin"] = true
	}
	return nil
}

// notifyGroupMembersAdded tells the users holding member:manage that a group holding role bindings gained n members
// (IAM-07): once per POST /groups/{id}/members, once per :batchAdd (J1).
func (s *Service) notifyGroupMembersAdded(ctx context.Context, tx pgx.Tx, actor module.Actor, groupName string, groupID uuid.UUID, n int) error {
	if s.Notify == nil || n == 0 {
		return nil
	}
	q := store.New(tx)
	hasBindings, err := q.GroupHasActiveBindings(ctx, store.GroupHasActiveBindingsParams{GroupID: groupID, Now: s.now()})
	if err != nil {
		return err // a failed query has aborted tx
	}
	if !hasBindings {
		return nil
	}
	managers, err := q.ListMemberManagers(ctx, store.ListMemberManagersParams{Now: s.now(), ExceptUserID: actor.ID})
	if err != nil {
		return nil //nolint:nilerr // best effort, like before: a notification never fails the membership change
	}
	bodyVI, bodyEN := "Nhóm "+groupName+" vừa có thêm thành viên mới.", "A new member was added to group "+groupName+"."
	if n > 1 {
		bodyVI = fmt.Sprintf("Nhóm %s vừa có thêm %d thành viên mới.", groupName, n)
		bodyEN = fmt.Sprintf("%d new members were added to group %s.", n, groupName)
	}
	ns := make([]module.Notification, 0, len(managers))
	for _, mid := range managers {
		ns = append(ns, module.Notification{
			UserID: mid,
			Type:   "core.group_member_added",
			Title:  module.I18n{"vi": "Nhóm có quyền vừa thêm thành viên", "en": "Member added to privileged group"},
			Body:   module.I18n{"vi": bodyVI, "en": bodyEN},
		})
	}
	notifyutil.SendAllBestEffort(ctx, s.Log, s.Notify, tx, ns) // one savepoint for all managers (B7-L)
	return nil
}

// POST /groups/{group_id}/members (IAM-07)
func (s *Service) handleAddGroupMember(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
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
	var in struct {
		UserID    uuid.UUID  `json:"user_id"`
		ExpiresAt *time.Time `json:"expires_at"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var fe []apierr.FieldError
	if in.UserID == uuid.Nil {
		fe = append(fe, apierr.Field("/user_id", "required", "user_id is required"))
	}
	if in.ExpiresAt != nil && !in.ExpiresAt.After(s.now()) {
		fe = append(fe, apierr.Field("/expires_at", "out_of_range", "Membership expiry must be in the future"))
	}
	if len(fe) > 0 {
		httpx.Fail(w, r, apierr.Validation(fe...))
		return
	}
	// The checks run in the insert transaction, after locking the group and the user (lockGroupMembersAdd): a
	// concurrent disable either commits first (the user is refused) or waits for this commit.
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := lockGroupMembersAdd(r.Context(), tx, groupID, []uuid.UUID{in.UserID}); err != nil {
			return err
		}
		if err := s.checkAddGroupMember(r.Context(), tx, actor, groupID, in.UserID, in.ExpiresAt); err != nil {
			return err
		}
		return s.addGroupMemberIn(r.Context(), tx, actor, g.Name, groupID, in.UserID, in.ExpiresAt, true)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	mem, err := s.loadGroupMember(r.Context(), groupID, in.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.Created(w, "/api/v1/groups/"+groupID.String()+"/members/"+in.UserID.String(), mem)
}

// PATCH /groups/{group_id}/members/{user_id}
func (s *Service) handlePatchGroupMember(w http.ResponseWriter, r *http.Request) {
	groupID, err1 := uuid.Parse(chi.URLParam(r, "group_id"))
	userID, err2 := uuid.Parse(chi.URLParam(r, "user_id"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct {
		ExpiresAt optionalTime `json:"expires_at"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if in.ExpiresAt.Set && in.ExpiresAt.Value != nil && !in.ExpiresAt.Value.After(s.now()) {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/expires_at", "out_of_range", "Membership expiry must be in the future")))
		return
	}
	// EXT H3 / RBAC-04: changing a member's term (e.g. making a temporary member permanent) is granting the group's
	// roles again, so the same anti-escalation check as adding a member applies (incl. no self-extension).
	actor, _ := module.ActorFrom(r.Context())
	var check error
	if in.ExpiresAt.Set { // EXT4 #2: the new term may not outlive the caller's own grant either
		check = s.checkGroupGrantableUntil(r.Context(), s.DB, actor, groupID, in.ExpiresAt.Value, userID)
	} else {
		check = s.checkGroupGrantable(r.Context(), actor, groupID, userID)
	}
	if err := check; err != nil {
		httpx.Fail(w, r, err)
		return
	}
	err := s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "groups", groupID); err != nil {
			return err
		}
		q := store.New(tx)
		mem, err := q.LockGroupMemberSource(r.Context(), store.LockGroupMemberSourceParams{GroupID: groupID, UserID: userID})
		if err != nil {
			return db.NotFound(err)
		}
		// EXT H3 / RBAC-05: an expired membership is gone; it cannot be revived by moving its term (re-add via POST).
		if mem.ExpiresAt != nil && !mem.ExpiresAt.After(s.now()) {
			return apierr.NotFound()
		}
		if mem.Source != "manual" {
			return apierr.New("idp_managed")
		}
		if in.ExpiresAt.Set {
			if err := q.UpdateGroupMemberExpiry(r.Context(), store.UpdateGroupMemberExpiryParams{GroupID: groupID, UserID: userID, ExpiresAt: in.ExpiresAt.Value}); err != nil {
				return err
			}
		}
		changes := map[string]any{"user_id": userID}
		if in.ExpiresAt.Set {
			changes["expires_at"] = in.ExpiresAt.Value
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "group.member_updated",
			TargetType: "group",
			TargetID:   groupID,
			Changes:    changes,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	mem, err := s.loadGroupMember(r.Context(), groupID, userID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, mem)
}

// DELETE /groups/{group_id}/members/{user_id}
func (s *Service) handleRemoveGroupMember(w http.ResponseWriter, r *http.Request) {
	groupID, err1 := uuid.Parse(chi.URLParam(r, "group_id"))
	userID, err2 := uuid.Parse(chi.URLParam(r, "user_id"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err := s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "groups", groupID); err != nil {
			return err
		}
		return s.removeGroupMemberIn(r.Context(), tx, groupID, userID)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// removeGroupMemberIn removes a manual membership (IdP/SCIM ones are idp_managed) and audits it, in a transaction
// the caller owns (DELETE /groups/{id}/members/{user_id} and :batchRemove).
func (s *Service) removeGroupMemberIn(ctx context.Context, tx pgx.Tx, groupID, userID uuid.UUID) error {
	q := store.New(tx)
	src, err := q.LockGroupMemberSource(ctx, store.LockGroupMemberSourceParams{GroupID: groupID, UserID: userID})
	if err != nil {
		return db.NotFound(err)
	}
	if src.Source != "manual" {
		return apierr.New("idp_managed")
	}
	// EXT4 #1: leaving a super_admin group demotes a super admin; same guard as disabling one.
	sup, err := q.GroupsGrantSuperAdmin(ctx, store.GroupsGrantSuperAdminParams{GroupIds: []uuid.UUID{groupID}, Now: s.now()})
	if err != nil {
		return err
	}
	if sup {
		if err := s.checkSuperAdminTarget(ctx, tx, userID); err != nil {
			return err
		}
	}
	if err := q.DeleteGroupMember(ctx, store.DeleteGroupMemberParams{GroupID: groupID, UserID: userID}); err != nil {
		return err
	}
	if err := rbac.RevokeSessionsOnGroupChange(ctx, tx, s.now(), []uuid.UUID{userID}, groupID); err != nil {
		return err
	}
	return s.auditInTx(ctx, tx, module.AuditEntry{
		Action:     "group.member_removed",
		TargetType: "group",
		TargetID:   groupID,
		Changes:    map[string]any{"user_id": userID},
	})
}
