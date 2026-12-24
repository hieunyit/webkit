package rbac

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/rbac/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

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
