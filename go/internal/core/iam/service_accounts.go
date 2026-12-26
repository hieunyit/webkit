package iam

import (
	"context"
	"github.com/hieunyit/webkit/go/platform/etag"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

type ServiceAccountView struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	OwnerUserID uuid.UUID `json:"owner_user_id"`
	OwnerName   string    `json:"owner_name,omitempty"`
	Status      string    `json:"status"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (s *Service) saEnabled(w http.ResponseWriter, r *http.Request) bool {
	if !s.serviceAccountsEnabled() {
		httpx.Fail(w, r, apierr.NotFound())
		return false
	}
	return true
}

func (s *Service) hasAnyMemberManage(ctx context.Context) (bool, error) {
	if s.Authz == nil {
		return false, nil
	}
	if s.Authz.Check(ctx, "member:manage", nil) == nil {
		return true, nil
	}
	if ep, ok := s.Authz.(EffectivePermProvider); ok {
		return ep.HasAnyScopePermission(ctx, "member:manage")
	}
	return false, nil
}

// canManageServiceAccount implements IAM-08 anti-escalation:
// caller must hold member:manage at EVERY scope where the service account has an active role binding
// (global binding requires global member:manage; no bindings requires member:manage somewhere).
func (s *Service) canManageServiceAccount(ctx context.Context, saID uuid.UUID) (bool, []*module.ScopeRef, error) {
	if s.Authz == nil {
		return false, nil, nil
	}
	scopes, err := s.subjectBindingScopes(ctx, "service_account", saID)
	if err != nil {
		return false, nil, err
	}
	if len(scopes) == 0 {
		ok, err := s.hasAnyMemberManage(ctx)
		return ok, scopes, err
	}
	for _, sc := range scopes {
		if s.Authz.Check(ctx, "member:manage", sc) != nil {
			return false, scopes, nil
		}
	}
	return true, scopes, nil
}

func (s *Service) loadServiceAccount(ctx context.Context, id uuid.UUID) (*ServiceAccountView, error) {
	r, err := store.New(s.DB).GetServiceAccount(ctx, id)
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &ServiceAccountView{ID: r.ID, Name: r.Name, Description: r.Description, OwnerUserID: r.OwnerUserID, OwnerName: r.OwnerName, Status: r.Status,
		Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}, nil
}

// GET /service-accounts (IAM-08: only returns service accounts the caller can manage)
func (s *Service) handleListServiceAccounts(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	okAny, err := s.hasAnyMemberManage(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !okAny {
		httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
		return
	}

	q := r.URL.Query()
	statusParam := strings.TrimSpace(q.Get("status"))
	ownerStr := strings.TrimSpace(q.Get("owner_user_id"))
	fhash := filterHash("service_accounts", statusParam, ownerStr)
	sortCols := []pagination.SortCol{
		{Expr: "lower(sa.name)", Type: "text"},
		{Expr: "sa.id", Type: "uuid"},
	}
	limit, after, includeTotal, err := pagination.KeysetParams(r, s.PageKey, fhash, len(sortCols))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}

	var sf saFilter
	if statusParam != "" {
		sf.Statuses = strings.Split(statusParam, ",")
		for i := range sf.Statuses {
			sf.Statuses[i] = strings.TrimSpace(sf.Statuses[i])
		}
	}
	if ownerStr != "" {
		oid, err := uuid.Parse(ownerStr)
		if err != nil {
			httpx.Fail(w, r, apierr.InvalidRequest("Invalid owner_user_id"))
			return
		}
		sf.Owner = &oid
	}
	pg, err := s.queryServiceAccounts(r.Context(), sf, sortCols, limit, after)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	resp := keysetResponse(s.PageKey, fhash, &pg.keysetPage, limit, includeTotal)
	resp["hidden_count"] = pg.Hidden
	httpx.JSON(w, http.StatusOK, resp)
}

// POST /service-accounts
func (s *Service) handleCreateServiceAccount(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	okAny, err := s.hasAnyMemberManage(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !okAny {
		httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
		return
	}
	var in struct {
		Name        string    `json:"name"`
		Description string    `json:"description"`
		OwnerUserID uuid.UUID `json:"owner_user_id"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	var fe []apierr.FieldError
	if in.Name == "" || len([]rune(in.Name)) > 100 {
		fe = append(fe, apierr.Field("/name", "invalid_format", "Service account name must be 1-100 characters"))
	}
	if len([]rune(in.Description)) > 500 {
		fe = append(fe, apierr.Field("/description", "too_long", "Description must be at most 500 characters"))
	}
	if in.OwnerUserID == uuid.Nil {
		fe = append(fe, apierr.Field("/owner_user_id", "required", "owner_user_id is required"))
	}
	if len(fe) > 0 {
		httpx.Fail(w, r, apierr.Validation(fe...))
		return
	}
	ownerStatus, err := store.New(s.DB).GetUserStatus(r.Context(), in.OwnerUserID)
	if err != nil {
		if db.IsNoRows(err) {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/owner_user_id", "not_found_reference", "Owner not found")))
			return
		}
		httpx.Fail(w, r, err)
		return
	}
	if ownerStatus != "active" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/owner_user_id", "invalid_format", "Owner must be active")))
		return
	}

	id := newID()
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.InsertServiceAccount(r.Context(), store.InsertServiceAccountParams{ID: id, Name: in.Name, Description: in.Description, OwnerUserID: in.OwnerUserID}); err != nil {
			if db.IsUniqueViolation(err) {
				// EXT W6: tx is aborted after 23505; look the conflicting row up on the pool.
				if cid, e := store.New(s.DB).ServiceAccountIDByName(r.Context(), in.Name); e == nil && cid != uuid.Nil {
					return apierr.AlreadyExists(cid.String())
				}
				return apierr.AlreadyExists("")
			}
			return err
		}
		if err := recordSAController(r.Context(), q, id, "creator"); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "service_account.created",
			TargetType: "service_account",
			TargetID:   id,
			Changes:    map[string]any{"name": in.Name, "owner_user_id": in.OwnerUserID},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	sa, err := s.loadServiceAccount(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, sa.Version)
	httpx.Created(w, "/api/v1/service-accounts/"+sa.ID.String(), sa)
}

func (s *Service) loadManageableSA(w http.ResponseWriter, r *http.Request) (*ServiceAccountView, []*module.ScopeRef, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "service_account_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return nil, nil, false
	}
	sa, err := s.loadServiceAccount(r.Context(), id)
	if err != nil {
		// EXT4 #4c: no existence oracle; a missing account is 404 only for a global member:manage holder.
		if apierr.HasCode(err, apierr.CodeNotFound) && (s.Authz == nil || s.Authz.Check(r.Context(), "member:manage", nil) != nil) {
			err = apierr.PermissionDenied("member:manage")
		}
		httpx.Fail(w, r, err)
		return nil, nil, false
	}
	ok, scopes, err := s.canManageServiceAccount(r.Context(), sa.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return nil, nil, false
	}
	if !ok {
		httpx.Fail(w, r, apierr.PermissionDenied("member:manage"))
		return nil, nil, false
	}
	return sa, scopes, true
}

// GET /service-accounts/{service_account_id}
func (s *Service) handleGetServiceAccount(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	sa, _, ok := s.loadManageableSA(w, r)
	if !ok {
		return
	}
	etag.Set(w, sa.Version)
	httpx.JSON(w, http.StatusOK, sa)
}

// PATCH /service-accounts/{service_account_id}
func (s *Service) handlePatchServiceAccount(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	sa, _, ok := s.loadManageableSA(w, r)
	if !ok {
		return
	}
	var in struct {
		Name        *string    `json:"name"`
		Description *string    `json:"description"`
		OwnerUserID *uuid.UUID `json:"owner_user_id"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := etag.CheckIfMatch(r, sa.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	name, desc, owner := sa.Name, sa.Description, sa.OwnerUserID
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 100 {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/name", "invalid_format", "Name must be 1-100 characters")))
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
	if in.OwnerUserID != nil {
		st, err := store.New(s.DB).GetUserStatus(r.Context(), *in.OwnerUserID)
		if err != nil {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/owner_user_id", "not_found_reference", "Owner not found")))
			return
		}
		if st != "active" {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/owner_user_id", "invalid_format", "Owner must be active")))
			return
		}
		owner = *in.OwnerUserID
	}
	err := s.withTx(r.Context(), func(tx pgx.Tx) error {
		n, err := store.New(tx).UpdateServiceAccount(r.Context(), store.UpdateServiceAccountParams{ID: sa.ID, Name: name, Description: desc, OwnerUserID: owner, Version: sa.Version})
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
			Action:     "service_account.updated",
			TargetType: "service_account",
			TargetID:   sa.ID,
			Changes:    map[string]any{"name": name, "description": desc, "owner_user_id": owner},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	updated, err := s.loadServiceAccount(r.Context(), sa.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, updated.Version)
	httpx.JSON(w, http.StatusOK, updated)
}

// POST /service-accounts/{service_account_id}:disable
func (s *Service) handleDisableServiceAccount(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	sa, _, ok := s.loadManageableSA(w, r)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/reason", "required", "A reason is required")))
		return
	}
	err := s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "service_accounts", sa.ID); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockServiceAccountStatus(r.Context(), sa.ID)
		if err != nil {
			return err
		}
		if st == "disabled" {
			return apierr.New("invalid_state_transition")
		}
		if err := q.DisableServiceAccount(r.Context(), store.DisableServiceAccountParams{ID: sa.ID, Reason: &in.Reason}); err != nil {
			return err
		}
		if err := s.auth().RevokeOwnerTokens(r.Context(), tx, auth.OwnerServiceAccount, sa.ID); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "service_account.disabled",
			TargetType: "service_account",
			TargetID:   sa.ID,
			Reason:     in.Reason,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	updated, err := s.loadServiceAccount(r.Context(), sa.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, updated.Version)
	httpx.JSON(w, http.StatusOK, updated)
}

// POST /service-accounts/{service_account_id}:enable
func (s *Service) handleEnableServiceAccount(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	sa, _, ok := s.loadManageableSA(w, r)
	if !ok {
		return
	}
	var in struct{}
	if err := decodeOptionalJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	err := s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "service_accounts", sa.ID); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockServiceAccountStatus(r.Context(), sa.ID)
		if err != nil {
			return err
		}
		if st != "disabled" {
			return apierr.New("invalid_state_transition")
		}
		if err := q.EnableServiceAccount(r.Context(), sa.ID); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "service_account.enabled",
			TargetType: "service_account",
			TargetID:   sa.ID,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	updated, err := s.loadServiceAccount(r.Context(), sa.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, updated.Version)
	httpx.JSON(w, http.StatusOK, updated)
}

// GET /service-accounts/{service_account_id}/tokens
func (s *Service) handleListServiceAccountTokens(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	sa, _, ok := s.loadManageableSA(w, r)
	if !ok {
		return
	}
	toks, err := s.auth().ListServiceAccountTokens(r.Context(), sa.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "iam", toks, "service-account-tokens", sa.ID.String())
}

func (s *Service) serviceAccountEffectivePerms(ctx context.Context, saID uuid.UUID) ([]string, error) {
	perms, err := store.New(s.DB).ServiceAccountEffectivePerms(ctx, store.ServiceAccountEffectivePermsParams{SubjectID: saID, Now: s.now()})
	if err != nil {
		return nil, err
	}
	sort.Strings(perms)
	return perms, nil
}

// tokenTermCap is the earliest GrantCap of the caller for perms over the scopes of a service account (nil: no limit).
func (s *Service) tokenTermCap(ctx context.Context, perms []string, scopes []*module.ScopeRef) (*time.Time, error) {
	cp, ok := s.Authz.(GrantCapProvider)
	if !ok || len(perms) == 0 {
		return nil, nil
	}
	var limit *time.Time
	for _, sc := range scopes {
		c, err := cp.GrantCap(ctx, perms, sc)
		if err != nil {
			return nil, err
		}
		if c != nil && (limit == nil || c.Before(*limit)) {
			limit = c
		}
	}
	return limit, nil
}

// POST /service-accounts/{service_account_id}/tokens (IAM-08 anti-escalation + elevated session)
func (s *Service) handleCreateServiceAccountToken(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	sa, saScopes, ok := s.loadManageableSA(w, r)
	if !ok {
		return
	}
	if err := s.auth().RequireElevated(r.Context()); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if sa.Status != "active" {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	var in struct {
		Name        string    `json:"name"`
		Permissions []string  `json:"permissions"`
		ExpiresAt   time.Time `json:"expires_at"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}

	perms := in.Permissions
	if perms == nil {
		var err error
		perms, err = s.serviceAccountEffectivePerms(r.Context(), sa.ID)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}

	// IAM-08 anti-escalation: token permissions MUST NOT exceed creator's permissions at the SA's binding scopes.
	checkScopes := saScopes
	if len(checkScopes) == 0 {
		checkScopes = []*module.ScopeRef{nil}
	}
	for _, perm := range perms {
		for _, sc := range checkScopes {
			if err := s.Authz.Check(r.Context(), perm, sc); err != nil {
				httpx.Fail(w, r, apierr.PermissionDenied(perm))
				return
			}
		}
	}

	// EXT3 R2-S2 for tokens (EXTERNAL-7 #4): the token may not outlive the caller's own grant of its permissions, else an
	// hour of access is turned into a year by proxy. An explicit expiry beyond it is refused, a missing one is capped.
	limit, err := s.tokenTermCap(r.Context(), perms, checkScopes)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if limit != nil && in.ExpiresAt.After(*limit) {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/expires_at", "out_of_range",
			"Expiry may not exceed your own grant of these permissions ("+limit.UTC().Format(time.RFC3339)+")")))
		return
	}

	var raw string
	var tok *auth.APIToken
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		var e error
		raw, tok, e = s.auth().IssueServiceAccountToken(r.Context(), tx, auth.IssueTokenParams{
			OwnerType:   auth.OwnerServiceAccount,
			OwnerID:     sa.ID,
			Name:        in.Name,
			Permissions: perms,
			ExpiresAt:   in.ExpiresAt,
			NotAfter:    limit,
		})
		if e != nil {
			return e
		}
		if e := recordSAController(r.Context(), store.New(tx), sa.ID, "token_minter"); e != nil {
			return e
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "service_account.token_created",
			TargetType: "api_token",
			TargetID:   tok.ID,
			Changes:    map[string]any{"service_account_id": sa.ID, "name": tok.Name, "permissions": tok.Permissions, "expires_at": tok.ExpiresAt},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.Created(w, "/api/v1/service-accounts/"+sa.ID.String()+"/tokens/"+tok.ID.String(), map[string]any{
		"id":          tok.ID,
		"name":        tok.Name,
		"prefix":      tokenPrefixOf(raw),
		"permissions": tok.Permissions,
		"expires_at":  tok.ExpiresAt,
		"created_at":  tok.CreatedAt,
		"token":       raw,
	})
}

func tokenPrefixOf(raw string) string {
	if len(raw) <= 8 {
		return raw
	}
	return raw[:8]
}

// DELETE /service-accounts/{service_account_id}/tokens/{token_id}
func (s *Service) handleRevokeServiceAccountToken(w http.ResponseWriter, r *http.Request) {
	if !s.saEnabled(w, r) {
		return
	}
	sa, _, ok := s.loadManageableSA(w, r)
	if !ok {
		return
	}
	tid, err := uuid.Parse(chi.URLParam(r, "token_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.auth().RevokeServiceAccountToken(r.Context(), tx, sa.ID, tid); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "service_account.token_revoked",
			TargetType: "api_token",
			TargetID:   tid,
			Changes:    map[string]any{"service_account_id": sa.ID},
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// recordSAController stores that the calling user created service account saID or minted one of its tokens (review2
// B3): the EXT3 R2-S2 control relation that rbac's self-grant check reads. It used to be derived from the audit rows
// written next to it, which retention removes. The actor test is the one audit used for actor_type 'user' with an
// actor_id, so the stored relation is exactly the one the audit-based check saw: other actors (service accounts,
// system) never gain control.
func recordSAController(ctx context.Context, q *store.Queries, saID uuid.UUID, relation string) error {
	a, ok := module.ActorFrom(ctx)
	if !ok || a.ID == uuid.Nil || (a.SubjectType != "" && a.SubjectType != "user") {
		return nil
	}
	return q.InsertServiceAccountController(ctx, store.InsertServiceAccountControllerParams{ServiceAccountID: saID, UserID: a.ID, Relation: relation})
}
