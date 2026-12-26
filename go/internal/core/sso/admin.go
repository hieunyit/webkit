package sso

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/sso/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

func (m *Module) adminRoutes(r module.Router) {
	r.GET("/sso-providers", m.listProviders, module.Require("system:manage"))
	r.POST("/sso-providers/{provider_id}:test", m.testProvider, module.Require("system:manage"))
	r.GET("/sso-group-mappings", m.listMappings, module.Require("group:manage"))
	r.POST("/sso-group-mappings", m.createMapping, module.Require("group:manage"))
	r.DELETE("/sso-group-mappings/{mapping_id}", m.deleteMapping, module.Require("group:manage"))
	r.GET("/users/{user_id}/identities", m.userIdentities, module.Require("user:manage"))
	r.DELETE("/users/{user_id}/identities/{identity_id}", m.unlink, module.Require("user:manage"))
	r.GET("/scim-tokens", m.listScimTokens, module.Require("system:manage"))
	r.POST("/scim-tokens", m.createScimToken, module.Require("system:manage"), module.NoReplayStore())
	r.DELETE("/scim-tokens/{token_id}", m.deleteScimToken, module.Require("system:manage"))
}

func (m *Module) elevated(w http.ResponseWriter, r *http.Request) bool {
	if err := m.svc.RequireElevated(r.Context()); err != nil {
		httpx.Fail(w, r, err)
		return false
	}
	return true
}

func (m *Module) listProviders(w http.ResponseWriter, r *http.Request) {
	out := []map[string]any{}
	for _, p := range m.cfg.Providers {
		last, err := store.New(m.svc.DB).IdentityLastLogin(r.Context(), p.ID)
		if err != nil && !db.IsNoRows(err) {
			httpx.Fail(w, r, err)
			return
		}
		status := "ok"
		if _, err := m.rt[p.ID].connect(r.Context()); err != nil {
			status = "discovery_failed"
		}
		out = append(out, map[string]any{"id": p.ID, "name": p.Name, "issuer": p.Issuer, "client_id": p.ClientID, "status": status, "last_login_at": last})
	}
	pagination.WriteSlice(w, r, "sso", out, "providers")
}

func (m *Module) testProvider(w http.ResponseWriter, r *http.Request) {
	rt := m.rt[chi.URLParam(r, "provider_id")]
	if rt == nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	checks := []map[string]any{}
	add := func(name string, err error) {
		// Spec shape (O1 B3): {name, status: ok|failed, detail?}; the cause is logged, never returned (SEC-10).
		c := map[string]any{"name": name, "status": "ok"}
		if err != nil {
			c["status"] = "failed"
			c["detail"] = "Check failed; see the server log"
			m.svc.Log.Warn("sso test failed", "check", name, "err", err)
		}
		checks = append(checks, c)
	}
	p, err := rt.connect(r.Context())
	add("discovery", err)
	if err == nil {
		var d struct {
			JWKS        string   `json:"jwks_uri"`
			SigningAlgs []string `json:"id_token_signing_alg_values_supported"`
		}
		metadataErr := p.Claims(&d)
		jwksErr := metadataErr
		if jwksErr == nil {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			jwksErr = fetchProviderJWKS(ctx, d.JWKS)
			cancel()
		}
		add("jwks", jwksErr)
		algErr := metadataErr
		if algErr == nil {
			algErr = validateIDTokenSigningAlgs(d.SigningAlgs)
		}
		add("id_token_signing_alg", algErr)
		add("client_auth_configured", func() error {
			if rt.p.ClientSecret == "" {
				return apierr.InvalidRequest("client authentication credential is not configured")
			}
			if rt.clientAuth() == "private_key_jwt" {
				if _, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(rt.p.ClientSecret)); err != nil {
					return apierr.InvalidRequest("private_key_jwt credential is not a valid RSA PEM key")
				}
			}
			return nil
		}())
	}
	httpx.JSON(w, 200, map[string]any{"checks": checks})
}

// fetchProviderJWKS makes the connection check exercise the endpoint, instead of only decoding jwks_uri from discovery.
func fetchProviderJWKS(ctx context.Context, endpoint string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return errors.New("JWKS endpoint returned a non-200 status")
	}
	var set struct {
		Keys []struct {
			KTY string `json:"kty"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&set); err != nil {
		return errors.New("JWKS endpoint returned invalid JSON")
	}
	if len(set.Keys) == 0 {
		return errors.New("JWKS endpoint returned no keys")
	}
	for _, key := range set.Keys {
		if key.KTY == "" {
			return errors.New("JWKS contains a key without kty")
		}
	}
	return nil
}

func (m *Module) listMappings(w http.ResponseWriter, r *http.Request) {
	rows, err := store.New(m.svc.DB).MappingList(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, map[string]any{"id": x.ID, "provider_id": x.ProviderID, "idp_group": x.IdpGroup, "group_id": x.GroupID, "version": x.Version})
	}
	pagination.WriteSlice(w, r, "sso", out, "mappings")
}

func (m *Module) hasSuperBinding(r *http.Request, group uuid.UUID) (bool, error) {
	q := store.New(m.svc.DB)
	if has, err := q.HasRoleTables(r.Context()); err != nil || !has {
		return false, err
	}
	return q.GroupHasSuperAdminBinding(r.Context(), group)
}

// checkMappingGrantable applies the group anti-escalation rule (RBAC-04 / IAM-09, same as iam checkGroupGrantable
// for POST /groups/{id}/members) to an IdP group mapping (EXT H1): a mapping hands every member of the IdP group the
// roles bound to the target group, so for each active binding of that group the caller must hold member:manage and
// every permission of the role at the binding's scope. A caller with an identity linked at that provider may be in
// the IdP group itself, which the app cannot see, so mapping into a group that carries bindings is self-granting and
// refused (self_action_forbidden), like adding oneself to such a group.
func (m *Module) checkMappingGrantable(r *http.Request, providerID string, groupID uuid.UUID) error {
	ctx := r.Context()
	q := store.New(m.svc.DB)
	if has, err := q.HasRoleTables(ctx); err != nil || !has {
		return err
	}
	grants, err := q.MappingGroupBindingGrants(ctx, store.MappingGroupBindingGrantsParams{GroupID: groupID, Now: time.Now()})
	if err != nil {
		return err
	}
	if len(grants) == 0 {
		return nil
	}
	if actor, ok := module.ActorFrom(ctx); ok && actor.SubjectType == "user" {
		linked, err := q.UserLinkedAtProvider(ctx, store.UserLinkedAtProviderParams{UserID: actor.ID, ProviderID: providerID})
		if err != nil {
			return err
		}
		if linked {
			return apierr.New("self_action_forbidden")
		}
	}
	if m.authz == nil {
		return apierr.PermissionDenied("member:manage")
	}
	for _, g := range grants {
		if g.RoleCode != nil && *g.RoleCode == "super_admin" {
			return apierr.RoleRequired("super_admin")
		}
		var sc *module.ScopeRef
		if g.ScopeModule != nil && g.ScopeKind != nil && g.ScopeID != nil {
			sc = &module.ScopeRef{Module: *g.ScopeModule, Kind: *g.ScopeKind, ID: *g.ScopeID}
		}
		if err := m.authz.Check(ctx, "member:manage", sc); err != nil {
			return apierr.PermissionDenied("member:manage")
		}
		for _, p := range g.Permissions {
			if err := m.authz.Check(ctx, p, sc); err != nil {
				return apierr.PermissionDenied(p)
			}
		}
	}
	return nil
}

func (m *Module) createMapping(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	var in struct {
		ProviderID string    `json:"provider_id"`
		IdpGroup   string    `json:"idp_group"`
		GroupID    uuid.UUID `json:"group_id"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if m.cfg.provider(in.ProviderID) == nil || in.IdpGroup == "" || len(in.IdpGroup) > 255 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/provider_id", "not_found_reference", "Unknown IdP or group")))
		return
	}
	if sup, err := m.hasSuperBinding(r, in.GroupID); err != nil {
		httpx.Fail(w, r, err)
		return
	} else if sup {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/group_id", "invalid_format", "Cannot map a group that holds super admin")))
		return
	}
	if err := m.checkMappingGrantable(r, in.ProviderID, in.GroupID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var id uuid.UUID
	err := m.svc.Do(r.Context(), func(tx pgx.Tx) error {
		var e error
		if id, e = store.New(tx).MappingInsert(r.Context(), store.MappingInsertParams{ProviderID: in.ProviderID, IdpGroup: in.IdpGroup, GroupID: in.GroupID}); e != nil {
			return apierr.AlreadyExists("")
		}
		return m.svc.Auditf(r.Context(), tx, "sso.group_mapping_created", "idp_group_mapping", id, map[string]any{"idp_group": in.IdpGroup, "group_id": in.GroupID})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, 1)
	httpx.Created(w, "/api/v1/sso-group-mappings/"+id.String(), map[string]any{"id": id, "provider_id": in.ProviderID, "idp_group": in.IdpGroup, "group_id": in.GroupID, "version": 1})
}

func (m *Module) deleteMapping(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "mapping_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err = m.svc.Do(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		ver, e := q.MappingVersionForUpdate(r.Context(), id)
		if e != nil {
			return db.NotFound(e)
		}
		if e := etag.CheckIfMatch(r, ver); e != nil {
			return e
		}
		if e := q.MappingDelete(r.Context(), id); e != nil {
			return e
		}
		return m.svc.Auditf(r.Context(), tx, "sso.group_mapping_deleted", "idp_group_mapping", id, nil)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (m *Module) userIdentities(w http.ResponseWriter, r *http.Request) {
	uid, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	rows, err := store.New(m.svc.DB).IdentitiesByUser(r.Context(), uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, map[string]any{"id": x.ID, "provider_id": x.ProviderID, "issuer": x.Issuer, "email": x.EmailAtLink, "linked_at": x.LinkedAt, "last_login_at": x.LastLoginAt, "version": x.Version})
	}
	pagination.WriteSlice(w, r, "sso", out, "identities", uid.String())
}

// checkUnlinkTarget lets only another active super admin (or the super admin itself) unlink a super admin, the same rule as
// iam checkSuperAdminTarget for reset MFA, lock and disable (EXTERNAL-7 #7): user:manage alone must not cut one off.
func (m *Module) checkUnlinkTarget(ctx context.Context, tx pgx.Tx, target uuid.UUID) error {
	q := store.New(tx)
	roles, err := q.HasRoleTables(ctx)
	if err != nil {
		return err
	}
	super := func(id uuid.UUID) (bool, error) {
		ok, err := q.ScimUserIsSuper(ctx, id)
		if db.IsNoRows(err) {
			return false, nil
		}
		if err != nil || ok || !roles {
			return ok, err
		}
		return q.UserHoldsSuperAdmin(ctx, store.UserHoldsSuperAdminParams{UserID: id, Now: time.Now()})
	}
	if ok, err := super(target); err != nil || !ok {
		return err
	}
	if a, ok := module.ActorFrom(ctx); ok && a.SubjectType == "user" {
		caller, err := super(a.ID)
		if err != nil {
			return err
		}
		active, err := m.svc.UserIsActive(ctx, a.ID)
		if err != nil {
			return err
		}
		if caller && active {
			return nil
		}
	}
	return apierr.RoleRequired("super_admin")
}

func (m *Module) unlink(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	uid, e1 := uuid.Parse(chi.URLParam(r, "user_id"))
	iid, e2 := uuid.Parse(chi.URLParam(r, "identity_id"))
	if e1 != nil || e2 != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err := m.svc.Do(r.Context(), func(tx pgx.Tx) error {
		q := store.New(tx)
		ver, e := q.IdentityVersionForUpdate(r.Context(), store.IdentityVersionForUpdateParams{ID: iid, UserID: uid})
		if e != nil {
			return db.NotFound(e)
		}
		if e := etag.CheckIfMatch(r, ver); e != nil {
			return e
		}
		if e := m.checkUnlinkTarget(r.Context(), tx, uid); e != nil {
			return e
		}
		if e := q.IdentityDelete(r.Context(), store.IdentityDeleteParams{ID: iid, UserID: uid}); e != nil {
			return e
		}
		if _, e := m.svc.RevokeUserSessions(r.Context(), tx, uid, nil); e != nil {
			return e
		}
		return m.svc.Auditf(r.Context(), tx, "sso.unlink", "user", uid, map[string]any{"identity_id": iid})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// ---- SCIM tokens ----

func (m *Module) listScimTokens(w http.ResponseWriter, r *http.Request) {
	rows, err := store.New(m.svc.DB).ScimTokenList(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, map[string]any{"id": x.ID, "name": x.Name, "expires_at": x.ExpiresAt, "last_used_at": x.LastUsedAt, "created_at": x.CreatedAt})
	}
	pagination.WriteSlice(w, r, "sso", out, "scim-tokens")
}

func (m *Module) createScimToken(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	var in struct {
		Name      string    `json:"name"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	now := time.Now()
	if in.Name == "" || len(in.Name) > 100 {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/name", "invalid_format", "Invalid name")))
		return
	}
	if in.ExpiresAt.IsZero() {
		in.ExpiresAt = now.AddDate(0, 0, 365)
	}
	if !in.ExpiresAt.After(now) || in.ExpiresAt.After(now.AddDate(0, 0, 365).Add(time.Minute)) {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/expires_at", "out_of_range", "At most 365 days")))
		return
	}
	raw := "scim_" + auth.RandomToken(32)
	a, _ := module.ActorFrom(r.Context())
	var id uuid.UUID
	err := m.svc.Do(r.Context(), func(tx pgx.Tx) error {
		var e error
		if id, e = store.New(tx).ScimTokenInsert(r.Context(), store.ScimTokenInsertParams{Name: in.Name, TokenHash: auth.HashToken(raw), ExpiresAt: in.ExpiresAt, CreatedBy: &a.ID}); e != nil {
			return e
		}
		return m.svc.Auditf(r.Context(), tx, "scim.token_created", "scim_token", id, map[string]any{"name": in.Name})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.Created(w, "/api/v1/scim-tokens/"+id.String(), map[string]any{"id": id, "name": in.Name, "expires_at": in.ExpiresAt, "token": raw})
}

func (m *Module) deleteScimToken(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "token_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err = m.svc.Do(r.Context(), func(tx pgx.Tx) error {
		n, e := store.New(tx).ScimTokenRevoke(r.Context(), id)
		if e != nil {
			return e
		}
		if n == 0 {
			return apierr.NotFound()
		}
		return m.svc.Auditf(r.Context(), tx, "scim.token_revoked", "scim_token", id, nil)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
