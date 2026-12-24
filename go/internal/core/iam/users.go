package iam

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

type UserRef struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

type UserView struct {
	ID            uuid.UUID  `json:"id"`
	Email         string     `json:"email"`
	Name          string     `json:"name"`
	Locale        string     `json:"locale"`
	Status        string     `json:"status"`
	IsMFAEnrolled bool       `json:"is_mfa_enrolled"`
	DisableAt     *time.Time `json:"disable_at,omitempty"`
	LastLoginAt   *time.Time `json:"last_login_at,omitempty"`
	Version       int64      `json:"version"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (s *Service) loadUser(ctx context.Context, id uuid.UUID) (*UserView, bool, error) {
	r, err := store.New(s.DB).GetUserView(ctx, id)
	if err != nil {
		return nil, false, db.NotFound(err)
	}
	return &UserView{ID: r.ID, Email: r.Email, Name: r.Name, Locale: r.Locale, Status: r.Status, IsMFAEnrolled: r.IsMfaEnrolled,
		DisableAt: r.DisableAt, LastLoginAt: r.LastLoginAt, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, r.ScimManaged, nil
}

// GET /users: full list for user:manage; directory search (IAM-10: q >= 3 chars, max 20 UserRef) otherwise.
func (s *Service) handleListUsers(w http.ResponseWriter, r *http.Request) {
	canManage := s.Authz != nil && s.Authz.Check(r.Context(), "user:manage", nil) == nil
	q := r.URL.Query()
	search := strings.TrimSpace(q.Get("q"))

	if !canManage {
		if len([]rune(search)) < 3 {
			httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "q", Code: "too_short", Message: "At least 3 characters are required to search the directory"}))
			return
		}
		limit := 20
		if ps := q.Get("page_size"); ps != "" {
			if n, err := strconv.Atoi(ps); err == nil && n > 0 && n < limit {
				limit = n
			}
		}
		rows, err := store.New(s.DB).SearchUserDirectory(r.Context(), store.SearchUserDirectoryParams{Pattern: containsPattern(search), RowLimit: int32(limit)})
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		items := make([]UserRef, 0, len(rows))
		for _, u := range rows {
			items = append(items, UserRef{ID: u.ID, Name: u.Name, Email: u.Email})
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}

	if err := pagination.ProjectItems(r, nil, userFields); err != nil { // A50: unknown ?fields= is 400 before querying
		httpx.Fail(w, r, err)
		return
	}
	statusParam := strings.TrimSpace(q.Get("status"))
	groupIDStr := strings.TrimSpace(q.Get("group_id"))
	roleIDStr := strings.TrimSpace(q.Get("role_id"))
	inactiveStr := strings.TrimSpace(q.Get("inactive_days"))
	orderBy := strings.TrimSpace(q.Get("order_by"))

	fhash := filterHash("users", statusParam, groupIDStr, roleIDStr, search, inactiveStr, orderBy)
	sortCols, err := parseUserOrderBy(orderBy)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(sortCols))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	uf, err := s.parseUserFilter(q)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	pg, err := s.queryUsers(r.Context(), uf, sortCols, limit, after, includeTotal)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	resp := keysetResponse(s.PageKey, fhash, pg, limit, includeTotal)
	if err := pagination.ProjectItems(r, resp, userFields); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// userFields is the ?fields= allowlist of GET /users (A50): the members of User.
var userFields = []string{"id", "version", "email", "name", "locale", "status", "is_mfa_enrolled", "disable_at",

	"last_login_at", "anonymized_at", "groups", "auth_methods", "created_at", "updated_at"}

// parseUserFilter reads the filters of GET /users (status, group_id, role_id, q, inactive_days); shared with the
// filter mode of the user bulk actions (J1).
func (s *Service) parseUserFilter(q url.Values) (userFilter, error) {
	var uf userFilter
	statusParam := strings.TrimSpace(q.Get("status"))
	groupIDStr := strings.TrimSpace(q.Get("group_id"))
	roleIDStr := strings.TrimSpace(q.Get("role_id"))
	inactiveStr := strings.TrimSpace(q.Get("inactive_days"))
	search := strings.TrimSpace(q.Get("q"))
	if statusParam != "" {
		uf.Statuses = strings.Split(statusParam, ",")
		for i := range uf.Statuses {
			uf.Statuses[i] = strings.TrimSpace(uf.Statuses[i])
		}
	}
	if groupIDStr != "" {
		gid, err := uuid.Parse(groupIDStr)
		if err != nil {
			return uf, apierr.InvalidRequest("Invalid group_id")
		}
		uf.GroupID = &gid
	}
	if roleIDStr != "" {
		rid, err := uuid.Parse(roleIDStr)
		if err != nil {
			return uf, apierr.InvalidRequest("Invalid role_id")
		}
		uf.RoleID = &rid
	}
	if search != "" {
		if len([]rune(search)) < 2 {
			return uf, apierr.Validation(apierr.FieldError{Parameter: "q", Code: "too_short", Message: "At least 2 characters"})
		}
		uf.Search = search
	}
	if inactiveStr != "" {
		days, err := strconv.Atoi(inactiveStr)
		if err != nil || days <= 0 {
			return uf, apierr.InvalidRequest("inactive_days must be a positive integer")
		}
		cutoff := s.now().AddDate(0, 0, -days)
		uf.InactiveCutoff = &cutoff
	}

	return uf, nil
}

func parseUserOrderBy(raw string) ([]pagination.SortCol, error) {
	if raw == "" {
		return []pagination.SortCol{
			{Expr: "u.created_at", Type: "timestamptz", Desc: true},
			{Expr: "u.id", Type: "uuid"},
		}, nil
	}
	allowed := map[string]pagination.SortCol{
		"name":          {Expr: "lower(u.name)", Type: "text"},
		"email":         {Expr: "lower(u.email::text)", Type: "text"},
		"last_login_at": {Expr: "u.last_login_at", Type: "timestamptz", Nullable: true},
		"created_at":    {Expr: "u.created_at", Type: "timestamptz"},
		"updated_at":    {Expr: "u.updated_at", Type: "timestamptz"},
	}
	parts := strings.Split(raw, ",")
	cols := make([]pagination.SortCol, 0, len(parts)+1)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		desc := strings.HasPrefix(p, "-")
		if desc {
			p = p[1:]
		}
		c, ok := allowed[p]
		if !ok {
			return nil, apierr.InvalidRequest("Unsupported sort field: " + p)
		}
		c.Desc = desc
		cols = append(cols, c)
	}
	cols = append(cols, pagination.SortCol{Expr: "u.id", Type: "uuid"})
	return cols, nil
}

// GET /users/{user_id}
func (s *Service) handleGetUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	// user:manage, or the caller reading their own record (spec 8.3).
	if actor, _ := module.ActorFrom(r.Context()); actor.SubjectType != "user" || actor.ID != id {
		if err := s.Authz.Check(r.Context(), "user:manage", nil); err != nil {
			httpx.Fail(w, r, apierr.PermissionDenied("user:manage"))
			return
		}
	}
	u, err := s.loadUserDetail(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// PATCH /users/{user_id}
func (s *Service) handlePatchUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct {
		Name      *string      `json:"name"`
		Locale    *string      `json:"locale"`
		DisableAt optionalTime `json:"disable_at"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, scimManaged, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := etag.CheckIfMatch(r, u.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if scimManaged && in.Name != nil {
		httpx.Fail(w, r, apierr.New("idp_managed"))
		return
	}
	var fe []apierr.FieldError
	name, locale, disableAt := u.Name, u.Locale, u.DisableAt
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 200 {
			fe = append(fe, apierr.Field("/name", "invalid_format", "Name must be 1-200 characters"))
		}
	}
	if in.Locale != nil {
		locale = *in.Locale
		if locale != "vi" && locale != "en" {
			fe = append(fe, apierr.Field("/locale", "not_in_enum", "Only vi and en are supported"))
		}
	}
	if in.DisableAt.Set {
		disableAt = in.DisableAt.Value
		if disableAt != nil && !disableAt.After(s.now()) {
			fe = append(fe, apierr.Field("/disable_at", "out_of_range", "disable_at must be in the future"))
		}
	}
	if len(fe) > 0 {
		httpx.Fail(w, r, apierr.Validation(fe...))
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		// EXT2 R2-S1: scheduling the disable of a super admin is disabling it; same guard as :disable.
		if in.DisableAt.Set && in.DisableAt.Value != nil {
			if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil {
				return err
			}
		}
		n, err := store.New(tx).UpdateUserProfile(r.Context(), store.UpdateUserProfileParams{ID: id, Name: name, Locale: locale, DisableAt: disableAt, Version: u.Version})
		if err != nil {
			return err
		}
		if n != 1 {
			return apierr.ETagMismatch()
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.updated",
			TargetType: "user",
			TargetID:   id,
			Changes:    map[string]any{"name": name, "locale": locale, "disable_at": disableAt},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	updated, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, updated.Version)
	httpx.JSON(w, http.StatusOK, updated)
}
