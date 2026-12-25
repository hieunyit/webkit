package iam

import (
	"net/http"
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

// UserAPIToken is the metadata of a personal API token as an admin sees it. The secret and its hash are never part of
// it (the secret is shown once, when the owner creates the token). version is the If-Match precondition of the DELETE.
type UserAPIToken struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Prefix      string     `json:"prefix"`
	Permissions []string   `json:"permissions"`
	ScopeModule string     `json:"scope_module,omitempty"`
	ScopeID     *uuid.UUID `json:"scope_id,omitempty"`
	ExpiresAt   time.Time  `json:"expires_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	Version     int64      `json:"version"`
}

// GET /users/{user_id}/api-tokens (user:manage): the user's live personal tokens, metadata only.
func (s *Service) handleListUserAPITokens(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if _, _, err := s.loadUser(r.Context(), id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	now := s.now()
	rows, err := store.New(s.DB).ListUserAPITokenMeta(r.Context(), store.ListUserAPITokenMetaParams{UserID: id, Now: now})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := make([]UserAPIToken, 0, len(rows))
	for _, t := range rows {
		items = append(items, UserAPIToken{ID: t.ID, Name: t.Name, Prefix: t.Prefix, Permissions: t.Permissions, ScopeModule: t.ScopeModule,
			ScopeID: t.ScopeID, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt, CreatedAt: t.CreatedAt, Version: t.Version})
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "iam", items, "user-tokens", id.String())
}

// DELETE /users/{user_id}/api-tokens/{token_id} (user:manage, If-Match): revokes the token and audits it in the same tx.
func (s *Service) handleRevokeUserAPIToken(w http.ResponseWriter, r *http.Request) {
	uid, err1 := uuid.Parse(chi.URLParam(r, "user_id"))
	tid, err2 := uuid.Parse(chi.URLParam(r, "token_id"))
	if err1 != nil || err2 != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err := s.withTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.LockUserAPIToken(r.Context(), store.LockUserAPITokenParams{ID: tid, UserID: uid})
		if err != nil {
			return db.NotFound(err)
		}
		if err := s.checkSuperAdminTargetOthers(r.Context(), tx, uid); err != nil { // EXT3: user:manage vs super admin
			return err
		}
		if err := etag.CheckIfMatch(r, cur.Version); err != nil {
			return err
		}
		now := s.now()
		if _, err := q.RevokeUserAPIToken(r.Context(), store.RevokeUserAPITokenParams{ID: tid, UserID: uid, Now: &now}); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action: "user.api_token_revoked", TargetType: "api_token", TargetID: tid,
			Changes: map[string]any{"user_id": uid, "name": cur.Name},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
