package rbac

import (
	"context"
	"github.com/hieunyit/webkit/go/platform/etag"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/rbac/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/notifyutil"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

func requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := module.ActorFrom(r.Context()); !ok {
			httpx.Fail(w, r, apierr.Unauthenticated())
			return
		}
		h(w, r)
	}
}

// adminPermissions make a role an admin role (AUTH-13): gaining or losing one ends the user's sessions.
var adminPermissions = []string{"user:manage", "group:manage", "role:manage", "system:manage", "member:manage"}

func isAdminPermission(code string) bool { return slices.Contains(adminPermissions, code) }

// RevokeSessionsOnGroupChange applies AUTH-13 to a membership change: when one of the groups carries an active binding
// to an admin role, the users who joined or left it lose their sessions, like the subject of a role binding does. Every
// path that writes core.group_members (admin API, SSO group mapping, SCIM) calls it in the same transaction.
func RevokeSessionsOnGroupChange(ctx context.Context, tx pgx.Tx, now time.Time, userIDs []uuid.UUID, groupIDs ...uuid.UUID) error {
	if len(userIDs) == 0 || len(groupIDs) == 0 {
		return nil
	}
	_, err := store.New(tx).DeleteSessionsOnAdminGroupChange(ctx, store.DeleteSessionsOnAdminGroupChangeParams{
		UserIds: userIDs, GroupIds: groupIDs, Now: now, AdminPermissions: adminPermissions})
	return err
}

// ---- Permissions ----

type PermissionView struct {
	Code         string      `json:"code"`
	Description  module.I18n `json:"description"`
	Module       string      `json:"module"`
	IsGlobalOnly bool        `json:"is_global_only"`
	// Plugin / PluginDisabled (is_plugin_disabled) are set for permissions of a plugin (role editor marks those of a plugin that is not
	// enabled; the permission stays assignable and bound, PLATFORM-EXT-PLAN §1.3).
	Plugin         string `json:"plugin,omitempty"`
	PluginDisabled *bool  `json:"is_plugin_disabled,omitempty"`
}

func (s *Service) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	modFilter := strings.TrimSpace(q.Get("module"))
	search := strings.TrimSpace(q.Get("q"))
	fhash := filterHash("perms", modFilter, search)
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(permissionSort))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if search != "" && len([]rune(search)) < 2 {
		httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "q", Code: "too_short", Message: "At least 2 characters"}))
		return
	}
	pg, err := s.queryPermissions(r.Context(), modFilter, search, limit, after, includeTotal)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, keysetResponse(s.PageKey, fhash, pg, limit, includeTotal))
}

// ---- Roles ----

type RoleView struct {
	ID          uuid.UUID `json:"id"`
	Code        string    `json:"code,omitempty"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	Permissions []string  `json:"permissions"`
	IsSystem    bool      `json:"is_system"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (s *Service) loadRole(ctx context.Context, id uuid.UUID) (*RoleView, error) {
	row, err := store.New(s.DB).GetRole(ctx, id)
	if err != nil {
		return nil, db.NotFound(err)
	}
	r := RoleView{ID: row.ID, Code: row.Code, Name: row.Name, Description: row.Description, IsSystem: row.IsSystem,
		Version: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Permissions: row.Permissions}
	if r.Permissions == nil {
		r.Permissions = []string{}
	}
	return &r, nil
}

func (s *Service) handleListRoles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	search := strings.TrimSpace(q.Get("q"))
	sysFilter := strings.TrimSpace(q.Get("is_system"))
	fhash := filterHash("roles", search, sysFilter)
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(roleSort))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if search != "" && len([]rune(search)) < 2 {
		httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "q", Code: "too_short", Message: "At least 2 characters"}))
		return
	}
	var isSystem *bool
	if sysFilter != "" {
		if sysFilter != "true" && sysFilter != "false" {
			httpx.Fail(w, r, apierr.InvalidRequest("is_system must be true or false"))
			return
		}
		v := sysFilter == "true"
		isSystem = &v
	}
	pg, err := s.queryRoles(r.Context(), search, isSystem, limit, after, includeTotal)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, keysetResponse(s.PageKey, fhash, pg, limit, includeTotal))
}

func (s *Service) validatePermissionsExist(ctx context.Context, perms []string) ([]string, error) {
	if len(perms) == 0 {
		return nil, apierr.Validation(apierr.Field("/permissions", "required", "At least one permission is required"))
	}
	uniq := []string{}
	seen := map[string]bool{}
	for _, p := range perms {
		p = strings.TrimSpace(p)
		if p == "" {
			return nil, apierr.Validation(apierr.Field("/permissions", "invalid_format", "Invalid permission code"))
		}
		if !seen[p] {
			seen[p] = true
			uniq = append(uniq, p)
		}
	}
	codes, err := store.New(s.DB).ExistingPermissionCodes(ctx, uniq)
	if err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, c := range codes {
		found[c] = true
	}
	var fields []apierr.FieldError
	for i, p := range uniq {
		if !found[p] {
			fields = append(fields, apierr.Field("/permissions/"+itoa(i), "not_found_reference", "Unknown permission: "+p))
		}
	}
	if len(fields) > 0 {
		return nil, apierr.Validation(fields...)
	}
	return uniq, nil
}

func (s *Service) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	if !s.customRolesEnabled() {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct {
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" || len([]rune(in.Name)) > 100 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/name", "invalid_format", "Role name must be 1-100 characters")))
		return
	}
	if len([]rune(in.Description)) > 500 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/description", "too_long", "Description must be at most 500 characters")))
		return
	}
	perms, err := s.validatePermissionsExist(r.Context(), in.Permissions)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// EXT2 R2-S3: composing a role is a privilege-management action; it needs a step-up session.
	if err := s.requireElevated(r.Context()); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// EXT C1 / RBAC-04: a role may only be composed of permissions the caller holds.
	if err := s.checkRolePermsGrantable(r.Context(), perms); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	id := newID()
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.InsertCustomRole(r.Context(), store.InsertCustomRoleParams{ID: id, Name: in.Name, Description: in.Description}); err != nil {
			if db.IsUniqueViolation(err) {
				// EXT W6: the tx is aborted after 23505; look the conflicting row up on the pool, not on tx.
				if cid, e := store.New(s.DB).RoleIDByName(r.Context(), in.Name); e == nil && cid != uuid.Nil {
					return apierr.AlreadyExists(cid.String())
				}
				return apierr.AlreadyExists("")
			}
			return err
		}
		for _, p := range perms {
			if err := q.InsertRolePermission(r.Context(), store.InsertRolePermissionParams{RoleID: id, PermissionCode: p}); err != nil {
				return err
			}
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "role.created",
			TargetType: "role",
			TargetID:   id,
			Changes:    map[string]any{"name": in.Name, "permissions": perms},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rv, err := s.loadRole(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, rv.Version)
	httpx.Created(w, "/api/v1/roles/"+rv.ID.String(), rv)
}

func (s *Service) handleGetRole(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "role_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	rv, err := s.loadRole(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, rv.Version)
	httpx.JSON(w, http.StatusOK, rv)
}

func (s *Service) handlePatchRole(w http.ResponseWriter, r *http.Request) {
	if !s.customRolesEnabled() {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "role_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct {
		Name        *string  `json:"name"`
		Description *string  `json:"description"`
		Permissions []string `json:"permissions"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cur, err := s.loadRole(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if cur.IsSystem {
		httpx.Fail(w, r, apierr.New("immutable"))
		return
	}
	dryRun := strings.EqualFold(r.URL.Query().Get("dry_run"), "true")
	if !dryRun {
		if err := etag.CheckIfMatch(r, cur.Version); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}

	name, desc := cur.Name, cur.Description
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 100 {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/name", "invalid_format", "Role name must be 1-100 characters")))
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
	newPerms := cur.Permissions
	if in.Permissions != nil {
		newPerms, err = s.validatePermissionsExist(r.Context(), in.Permissions)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if err := s.checkRolePatchAllowed(r.Context(), id, cur.Permissions, newPerms); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		// EXT2 R2-S3: changing what a role grants needs a step-up session (dry_run only previews and is exempt).
		if added, removed := diffStrings(cur.Permissions, newPerms); len(added)+len(removed) > 0 && !dryRun {
			if err := s.requireElevated(r.Context()); err != nil {
				httpx.Fail(w, r, err)
				return
			}
		}
	}

	if dryRun {
		qs := store.New(s.DB)
		bindCnt, err := qs.CountActiveRoleBindings(r.Context(), store.CountActiveRoleBindingsParams{RoleID: id, Now: s.now()})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		userCnt, err := qs.CountRoleUsers(r.Context(), store.CountRoleUsersParams{RoleID: id, Now: s.now()})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		added, removed := diffStrings(cur.Permissions, newPerms)
		preview := *cur
		preview.Name, preview.Description, preview.Permissions = name, desc, newPerms
		httpx.JSON(w, http.StatusOK, map[string]any{
			"dry_run":                 true,
			"role":                    preview,
			"affected_bindings_count": bindCnt,
			"affected_users_count":    userCnt,
			"added_permissions":       added,
			"removed_permissions":     removed,
		})
		return
	}

	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.UpdateCustomRole(r.Context(), store.UpdateCustomRoleParams{ID: id, Name: name, Description: desc, Version: cur.Version})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apierr.AlreadyExists("")
			}
			return err
		}
		if n != 1 {
			return apierr.ETagMismatch()
		}
		if in.Permissions != nil {
			if err := q.ClearRolePermissions(r.Context(), id); err != nil {
				return err
			}
			for _, p := range newPerms {
				if err := q.InsertRolePermission(r.Context(), store.InsertRolePermissionParams{RoleID: id, PermissionCode: p}); err != nil {
					return err
				}
			}
			// AUTH-13 (EXT2 R2-S3): an admin role changed: holders lose their sessions now.
			if added, removed := diffStrings(cur.Permissions, newPerms); slices.ContainsFunc(added, isAdminPermission) || slices.ContainsFunc(removed, isAdminPermission) {
				if _, err := q.DeleteSessionsOfRoleHolders(r.Context(), store.DeleteSessionsOfRoleHoldersParams{RoleID: id, Now: s.now()}); err != nil {
					return err
				}
			}
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "role.updated",
			TargetType: "role",
			TargetID:   id,
			Changes:    map[string]any{"before": map[string]any{"name": cur.Name, "permissions": cur.Permissions}, "after": map[string]any{"name": name, "permissions": newPerms}},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rv, err := s.loadRole(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, rv.Version)
	httpx.JSON(w, http.StatusOK, rv)
}

func (s *Service) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "role_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.LockRole(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		name := row.Name
		if err := etag.CheckIfMatch(r, row.Version); err != nil {
			return err
		}
		if row.IsSystem {
			return apierr.New("immutable")
		}
		cnt, err := q.CountRoleBindings(r.Context(), id)
		if err != nil {
			return err
		}
		if cnt > 0 {
			return apierr.InUse(int(cnt))
		}
		if err := q.DeleteRole(r.Context(), id); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "role.deleted",
			TargetType: "role",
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

// ---- Role Bindings ----

type RoleBindingView struct {
	ID          uuid.UUID     `json:"id"`
	SubjectType string        `json:"subject_type"`
	SubjectID   uuid.UUID     `json:"subject_id"`
	SubjectName string        `json:"subject_name,omitempty"`
	RoleID      uuid.UUID     `json:"role_id"`
	Scope       *ScopeRefView `json:"scope,omitempty"`
	ExpiresAt   *time.Time    `json:"expires_at,omitempty"`
	Version     int64         `json:"version"`
	CreatedBy   *uuid.UUID    `json:"created_by,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
}

func (s *Service) loadBinding(ctx context.Context, id uuid.UUID) (*RoleBindingView, *module.ScopeRef, string, error) {
	row, err := store.New(s.DB).GetBinding(ctx, id)
	if err != nil {
		return nil, nil, "", db.NotFound(err)
	}
	b := RoleBindingView{ID: row.ID, SubjectType: row.SubjectType, SubjectID: row.SubjectID, RoleID: row.RoleID,
		ExpiresAt: row.ExpiresAt, Version: row.Version, CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt}
	sm, sk, sid, roleCode := row.ScopeModule, row.ScopeKind, row.ScopeID, row.RoleCode
	var sc *module.ScopeRef
	if sm != nil && sk != nil && sid != nil {
		sc = &module.ScopeRef{Module: *sm, Kind: *sk, ID: *sid}
		b.Scope = s.describeScope(ctx, *sm, *sk, *sid)
	}
	if err := s.nameSubjects(ctx, []*RoleBindingView{&b}); err != nil {
		return nil, nil, "", err
	}
	return &b, sc, roleCode, nil
}

func (s *Service) handleListBindings(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	q := r.URL.Query()
	scopeRaw := strings.TrimSpace(q.Get("scope"))
	includeInherited := strings.EqualFold(q.Get("include_inherited"), "true")
	subjType := strings.TrimSpace(q.Get("subject_type"))
	subjIDStr := strings.TrimSpace(q.Get("subject_id"))
	roleIDStr := strings.TrimSpace(q.Get("role_id"))
	expBeforeStr := strings.TrimSpace(q.Get("expires_before"))

	scopeRef, scopeGlobal, err := ParseScopeQuery(scopeRaw)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var subjID, roleID *uuid.UUID
	if subjIDStr != "" {
		u, err := uuid.Parse(subjIDStr)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid subject_id"))
			return
		}
		subjID = &u
	}
	if roleIDStr != "" {
		u, err := uuid.Parse(roleIDStr)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid role_id"))
			return
		}
		roleID = &u
	}
	var expBefore *time.Time
	if expBeforeStr != "" {
		t, err := time.Parse(time.RFC3339, expBeforeStr)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("expires_before must be an RFC 3339 timestamp"))
			return
		}
		expBefore = &t
	}

	isSelf := subjType == actor.SubjectType && subjID != nil && *subjID == actor.ID
	var restrictScopes []uuid.UUID
	restrictByScope := false
	if !isSelf {
		switch {
		case scopeRef != nil:
			if err := s.Check(r.Context(), "member:manage", scopeRef); err != nil {
				httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
				return
			}
		case scopeGlobal:
			if err := s.Check(r.Context(), "member:manage", nil); err != nil {
				httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
				return
			}
		default:
			if err := s.Check(r.Context(), "member:manage", nil); err != nil {
				// Not global member:manage; allow listing only within scopes where actor has member:manage.
				okAny, e := s.HasAnyScopePermission(r.Context(), "member:manage")
				if e != nil {
					httpx.Fail(w, r, e)
					return
				}
				if !okAny {
					httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
					return
				}
				restrictByScope = true
				if _, restrictScopes, e = s.memberManageScopes(r.Context()); e != nil {
					httpx.Fail(w, r, e)
					return
				}
			}
		}
	}

	fhash := filterHash("bindings", scopeRaw, q.Get("include_inherited"), subjType, subjIDStr, roleIDStr, expBeforeStr)
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(bindingSort))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	bf := bindingFilter{
		Global: scopeGlobal, Scope: scopeRef, Inherited: includeInherited, RestrictScopes: restrictScopes, RestrictByScope: restrictByScope,
		SubjectType: subjType, SubjectID: subjID, RoleID: roleID, ExpiresBefore: expBefore,
	}
	if scopeRef != nil && includeInherited && !scopeGlobal {
		bf.AncestorIDs = s.resolveScopeAncestors(r.Context(), scopeRef)
	}
	includeHidden := strings.EqualFold(q.Get("include_hidden_count"), "true") // M4: opt-in, one more count query
	pg, err := s.queryBindings(r.Context(), bf, limit, after, includeTotal, includeHidden)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, keysetResponse(s.PageKey, fhash, pg, limit, includeTotal))
}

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

func (s *Service) handleCreateBinding(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	var in struct {
		SubjectType string      `json:"subject_type"`
		SubjectID   uuid.UUID   `json:"subject_id"`
		RoleID      uuid.UUID   `json:"role_id"`
		Scope       *scopeInput `json:"scope"`
		ExpiresAt   *time.Time  `json:"expires_at"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	scope := in.Scope.toRef()
	if err := s.Check(r.Context(), "member:manage", scope); err != nil {
		httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
		return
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
		httpx.Fail(w, r, apierr.Validation(fe...))
		return
	}

	// IAM-09: no self privilege escalation (EXT3 R2-S2: also via an own group or a controlled service account).
	if err := s.checkNotOwnSubject(r.Context(), actor, in.SubjectType, in.SubjectID); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	// Validate subject exists.
	if err := s.verifySubjectExists(r.Context(), in.SubjectType, in.SubjectID); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	// Load role and its permissions.
	role, err := s.loadRole(r.Context(), in.RoleID)
	if err != nil {
		if apierr.HasCode(err, apierr.CodeNotFound) {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/role_id", "not_found_reference", "Role not found")))
			return
		}
		httpx.Fail(w, r, err)
		return
	}

	// IAM-09: Super admin binding rules.
	if role.Code == RoleSuperAdmin {
		if in.SubjectType != "user" {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/subject_type", "not_allowed_type", "Super admin can only be bound directly to a user")))
			return
		}
		if scope != nil {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/scope", "not_allowed_type", "Super admin can only be bound system-wide")))
			return
		}
		if in.ExpiresAt != nil {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/expires_at", "not_allowed_type", "Super admin bindings cannot expire")))
			return
		}
		// Only a super admin makes another one (EXTERNAL-7 #9), as for taking it away: holding every permission of the
		// role through a custom role is not enough.
		if actor.SubjectType != "user" || !actor.Super {
			httpx.Fail(w, r, apierr.RoleRequired("super_admin"))
			return
		}
		if err := s.requireElevated(r.Context()); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}

	// Check GlobalOnly permissions when assigning on a scope.
	if scope != nil {
		hasGlobalOnly, err := store.New(s.DB).RoleHasGlobalOnlyPerm(r.Context(), role.ID)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if hasGlobalOnly {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/scope", "not_allowed_type", "Role contains global-only permissions")))
			return
		}
		if entry, ok := s.lookupScope(scope.Module, scope.Kind); ok {
			if info, err := entry.Provider.Get(r.Context(), scope.ID); err != nil || info == nil {
				httpx.Fail(w, r, apierr.Validation(apierr.Field("/scope", "not_found_reference", "Scope not found")))
				return
			}
		}
	}

	// RBAC-04 anti-escalation: assigner must hold every permission of the role at the target scope.
	for _, p := range role.Permissions {
		if err := s.Check(r.Context(), p, scope); err != nil {
			httpx.Fail(w, r, apierr.PermissionDenied(p))
			return
		}
	}
	// EXT3 R2-S2: the new binding may not outlive the caller's own grant of these permissions.
	if err := s.checkGrantCap(r.Context(), actor, role.Permissions, scope, in.ExpiresAt); err != nil {
		httpx.Fail(w, r, err)
		return
	}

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

	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		err := q.InsertBinding(r.Context(), store.InsertBindingParams{
			ID: bindID, SubjectType: in.SubjectType, SubjectID: in.SubjectID, RoleID: role.ID,
			ScopeModule: sm, ScopeKind: sk, ScopeID: sid, ExpiresAt: in.ExpiresAt, CreatedBy: createdBy,
		})
		if err != nil {
			if db.IsUniqueViolation(err) {
				// EXT W6: tx is aborted after 23505, so query the committed duplicate on the pool.
				cid, e := store.New(s.DB).FindDuplicateBinding(r.Context(), store.FindDuplicateBindingParams{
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
			if err := q.SetSuperAdminFlag(r.Context(), store.SetSuperAdminFlagParams{ID: in.SubjectID, IsSuperAdmin: true}); err != nil {
				return err
			}
		}
		if isAdminRole {
			if err := s.revokeSubjectSessions(r.Context(), q, in.SubjectType, in.SubjectID); err != nil {
				return err
			}
		}
		if err := s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "role_binding.created",
			TargetType: "role_binding",
			TargetID:   bindID,
			Changes:    map[string]any{"subject_type": in.SubjectType, "subject_id": in.SubjectID, "role_id": role.ID, "role_code": role.Code, "scope": scope, "expires_at": in.ExpiresAt},
		}); err != nil {
			return err
		}
		if s.Notify != nil && in.SubjectType == "user" {
			notifyutil.SendBestEffort(r.Context(), s.Log, s.Notify, tx, module.Notification{
				UserID: in.SubjectID,
				Type:   "core.access_changed",
				Title:  module.I18n{"vi": "Quyền truy cập đã thay đổi", "en": "Access permissions updated"},
				Body:   module.I18n{"vi": "Bạn được gán vai trò " + role.Name, "en": "You were assigned role " + role.Name},
			})
		}
		return nil
	})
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

func (s *Service) verifySubjectExists(ctx context.Context, subjType string, id uuid.UUID) error {
	q := store.New(s.DB)
	var exists func(context.Context, uuid.UUID) (bool, error)
	switch subjType {
	case "user":
		exists = q.UserSubjectExists
	case "group":
		exists = q.GroupSubjectExists
	case "service_account":
		exists = q.ServiceAccountSubjectExists
	default:
		return apierr.Validation(apierr.Field("/subject_type", "not_in_enum", "Invalid subject_type"))
	}
	ok, err := exists(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		return apierr.Validation(apierr.Field("/subject_id", "not_found_reference", "Subject not found"))
	}
	return nil
}

func diffStrings(before, after []string) (added, removed []string) {
	bset, aset := map[string]bool{}, map[string]bool{}
	for _, x := range before {
		bset[x] = true
	}
	for _, x := range after {
		aset[x] = true
		if !bset[x] {
			added = append(added, x)
		}
	}
	for _, x := range before {
		if !aset[x] {
			removed = append(removed, x)
		}
	}
	if added == nil {
		added = []string{}
	}
	if removed == nil {
		removed = []string{}
	}
	return added, removed
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
