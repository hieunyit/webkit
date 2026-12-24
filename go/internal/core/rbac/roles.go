package rbac

import (
	"context"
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
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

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

// patchRoleInput is the merge-patch body of PATCH /roles/{role_id}; a nil field is left unchanged.
type patchRoleInput struct {
	Name        *string  `json:"name"`
	Description *string  `json:"description"`
	Permissions []string `json:"permissions"`
}

// PATCH /roles/{role_id}; dry_run=true only previews.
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
	var in patchRoleInput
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

	name, desc, newPerms, err := s.validateRolePatch(r.Context(), id, cur, in, dryRun)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	if dryRun {
		preview, err := s.previewRolePatch(r.Context(), id, cur, name, desc, newPerms)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, preview)
		return
	}

	err = s.persistRolePatch(r.Context(), id, cur, name, desc, newPerms, in.Permissions != nil)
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

// validateRolePatch applies in to cur: field validation, then, when permissions are given, that they exist, the
// anti-escalation guard and the step-up session.
func (s *Service) validateRolePatch(ctx context.Context, id uuid.UUID, cur *RoleView, in patchRoleInput, dryRun bool) (string, string, []string, error) {
	name, desc := cur.Name, cur.Description
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 100 {
			return "", "", nil, apierr.Validation(apierr.Field("/name", "invalid_format", "Role name must be 1-100 characters"))
		}
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
		if len([]rune(desc)) > 500 {
			return "", "", nil, apierr.Validation(apierr.Field("/description", "too_long", "Description must be at most 500 characters"))
		}
	}
	newPerms := cur.Permissions
	if in.Permissions != nil {
		var err error
		newPerms, err = s.validatePermissionsExist(ctx, in.Permissions)
		if err != nil {
			return "", "", nil, err
		}
		if err := s.checkRolePatchAllowed(ctx, id, cur.Permissions, newPerms); err != nil {
			return "", "", nil, err
		}
		// EXT2 R2-S3: changing what a role grants needs a step-up session (dry_run only previews and is exempt).
		if added, removed := diffStrings(cur.Permissions, newPerms); len(added)+len(removed) > 0 && !dryRun {
			if err := s.requireElevated(ctx); err != nil {
				return "", "", nil, err
			}
		}
	}
	return name, desc, newPerms, nil
}

// previewRolePatch is the dry_run answer: the role after the patch and who it would affect.
func (s *Service) previewRolePatch(ctx context.Context, id uuid.UUID, cur *RoleView, name, desc string, newPerms []string) (map[string]any, error) {
	qs := store.New(s.DB)
	bindCnt, err := qs.CountActiveRoleBindings(ctx, store.CountActiveRoleBindingsParams{RoleID: id, Now: s.now()})
	if err != nil {
		return nil, err
	}
	userCnt, err := qs.CountRoleUsers(ctx, store.CountRoleUsersParams{RoleID: id, Now: s.now()})
	if err != nil {
		return nil, err
	}
	added, removed := diffStrings(cur.Permissions, newPerms)
	preview := *cur
	preview.Name, preview.Description, preview.Permissions = name, desc, newPerms
	return map[string]any{
		"dry_run":                 true,
		"role":                    preview,
		"affected_bindings_count": bindCnt,
		"affected_users_count":    userCnt,
		"added_permissions":       added,
		"removed_permissions":     removed,
	}, nil
}

// persistRolePatch writes the patched role, ends the sessions of holders when admin permissions changed and audits,
// in one transaction.
func (s *Service) persistRolePatch(ctx context.Context, id uuid.UUID, cur *RoleView, name, desc string, newPerms []string, replacePerms bool) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		n, err := q.UpdateCustomRole(ctx, store.UpdateCustomRoleParams{ID: id, Name: name, Description: desc, Version: cur.Version})
		if err != nil {
			if db.IsUniqueViolation(err) {
				return apierr.AlreadyExists("")
			}
			return err
		}
		if n != 1 {
			return apierr.ETagMismatch()
		}
		if replacePerms {
			if err := q.ClearRolePermissions(ctx, id); err != nil {
				return err
			}
			for _, p := range newPerms {
				if err := q.InsertRolePermission(ctx, store.InsertRolePermissionParams{RoleID: id, PermissionCode: p}); err != nil {
					return err
				}
			}
			// AUTH-13 (EXT2 R2-S3): an admin role changed: holders lose their sessions now.
			if added, removed := diffStrings(cur.Permissions, newPerms); slices.ContainsFunc(added, isAdminPermission) || slices.ContainsFunc(removed, isAdminPermission) {
				if _, err := q.DeleteSessionsOfRoleHolders(ctx, store.DeleteSessionsOfRoleHoldersParams{RoleID: id, Now: s.now()}); err != nil {
					return err
				}
			}
		}
		return s.auditInTx(ctx, tx, module.AuditEntry{
			Action:     "role.updated",
			TargetType: "role",
			TargetID:   id,
			Changes:    map[string]any{"before": map[string]any{"name": cur.Name, "permissions": cur.Permissions}, "after": map[string]any{"name": name, "permissions": newPerms}},
		})
	})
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
