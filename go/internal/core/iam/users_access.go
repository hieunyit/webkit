package iam

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// GET /users/{user_id}/effective-permissions (IAM-06)
func (s *Service) handleEffectivePermissions(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if _, _, err := s.loadUser(r.Context(), id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var scopeRef *module.ScopeRef
	if raw := strings.TrimSpace(r.URL.Query().Get("scope")); raw != "" {
		ref, isGlobal, err := rbac.ParseScopeQuery(raw)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if !isGlobal {
			scopeRef = ref
		}
	}
	filter := []string{"effective-permissions", id.String(), r.URL.Query().Get("scope")} // bound into the page token
	ep, ok := s.Authz.(EffectivePermProvider)
	if !ok {
		httpx.JSON(w, http.StatusOK, pagination.NewPage([]any{}, "", nil))
		return
	}
	if vp, ok := s.Authz.(VisibleEffectivePermProvider); ok {
		// M4: grants outside the caller's member:manage scopes are filtered in SQL and only counted (always
		// returned: one subject's bindings, a cheap count).
		grants, hidden, err := vp.VisibleEffectivePermissions(r.Context(), "user", id, scopeRef)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		pg, err := pagination.Slice(r, "iam", grants, filter...)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		pg.HiddenCount = &hidden
		httpx.JSON(w, http.StatusOK, pg)
		return
	}
	grants, err := ep.EffectivePermissionsForSubject(r.Context(), "user", id, scopeRef)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pagination.WriteSlice(w, r, "iam", grants, filter...)
}

// GET /users/{user_id}/sessions
func (s *Service) handleUserSessions(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if _, _, err := s.loadUser(r.Context(), id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	cols := []pagination.SortCol{{Expr: "s.last_seen_at", Type: "timestamptz", Desc: true}, {Expr: "s.id_hash", Type: "bytea"}}
	fhash := filterHash("user_sessions", id.String())
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(cols))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pg, err := s.queryUserSessions(r.Context(), id, cols, limit, after, includeTotal)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := pg.Items
	if len(items) > limit {
		items = items[:limit]
	}
	var total *int64
	if includeTotal {
		total = &pg.Total
	}
	httpx.JSON(w, http.StatusOK, pagination.NewPage(items, pagination.KeysetNext(s.PageKey, fhash, limit, pg.Keys), total))
}

// POST /users/{user_id}/sessions:revokeAll
func (s *Service) handleRevokeAllUserSessions(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct{}
	if err := decodeOptionalJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if _, _, err := s.loadUser(r.Context(), id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var count int64
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.checkSuperAdminTargetOthers(r.Context(), tx, id); err != nil { // EXT3: user:manage vs super admin
			return err
		}
		var e error
		count, e = s.auth().RevokeUserSessions(r.Context(), tx, id)
		if e != nil {
			return e
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.sessions_revoked",
			TargetType: "user",
			TargetID:   id,
			Changes:    map[string]any{"revoked_count": count},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"revoked_count": count})
}

// GET /users/{user_id}/ownerships (IAM-04)
func (s *Service) handleUserOwnerships(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if _, _, err := s.loadUser(r.Context(), id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	type item struct {
		Kind   string `json:"kind"`
		Ref    any    `json:"ref"`
		Module string `json:"module"`
	}
	items := []item{}

	q := store.New(s.DB)
	// 1. Owned service accounts
	sas, err := q.ListOwnedServiceAccounts(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	for _, sa := range sas {
		items = append(items, item{Kind: "service_account", Module: "iam", Ref: map[string]any{"id": sa.ID, "name": sa.Name, "status": sa.Status}})
	}
	// 2. Active personal API tokens
	if toks, err := q.ListUserAPITokens(r.Context(), store.ListUserAPITokensParams{OwnerID: id, Now: s.now()}); err == nil {
		for _, t := range toks {
			items = append(items, item{Kind: "api_token", Module: "auth", Ref: map[string]any{"id": t.ID, "name": t.Name, "expires_at": t.ExpiresAt}})
		}
	}
	// 3. Module-provided ownerships via OwnershipProvider hooks (IAM-04)
	for _, oe := range s.getOwnershipProviders() {
		n, err := s.countOwned(r.Context(), oe, id)
		if err != nil {
			if _, isPlugin := s.pluginRunner(oe.Module); isPlugin { // P5: a broken plugin degrades, never a 500
				s.Log.Warn("ownership count of a plugin failed; left out", "plugin", oe.Module, "kind", oe.Provider.Kind(), "err", err)
				continue
			}
			httpx.Fail(w, r, err)
			return
		}
		if n > 0 {
			items = append(items, item{Kind: oe.Provider.Kind(), Module: oe.Module, Ref: map[string]any{"count": n}})
		}
	}

	pagination.WriteSlice(w, r, "iam", items, "ownerships", id.String())
}
