// Package me implements /me: profile, preferences, permissions, sessions, password, MFA factors, API tokens, identities.
// Saved filters and notifications belong to A4.
package me

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/me/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// PermissionSource is optionally implemented by the Authz service (A3) to answer GET /me/permissions.
type PermissionSource interface {
	EffectivePermissions(ctx context.Context, scope *module.ScopeRef) (perms []string, sources []map[string]any, err error)
}

// ScopeDescriber is optionally implemented by the Authz service to name the scope echoed by GET /me/permissions.
type ScopeDescriber interface {
	DescribeScope(ctx context.Context, scope *module.ScopeRef) *rbac.ScopeRefView
}

type Module struct {
	module.Base
	auth  *auth.Module
	authz module.Authz
}

func Component(a *auth.Module) *Module { return &Module{auth: a} }

func (m *Module) Name() string { return "me" }
func (m *Module) IsCore()      {}

func (m *Module) Init(_ context.Context, d module.Deps) error { m.authz = d.Authz; return nil }

func (m *Module) s() *auth.Service { return m.auth.Service() }

func (m *Module) Routes(r module.Router) {
	p := module.Authenticated()
	g := r.Group("/me")
	g.GET("", auth.Authenticated(m.get), p)
	g.PATCH("", auth.Authenticated(m.patch), p, module.MergePatch())
	g.POST("/email-changes", auth.Authenticated(m.emailChange), p)
	g.GET("/preferences", auth.Authenticated(m.getPrefs), p)
	g.PATCH("/preferences", auth.Authenticated(m.patchPrefs), p, module.MergePatch())
	g.GET("/permissions", auth.Authenticated(m.permissions), p)
	g.GET("/sessions", auth.Authenticated(m.sessions), p)
	g.DELETE("/sessions/{session_id}", auth.Authenticated(m.revokeSession), p)
	g.POST("/sessions:revokeOthers", auth.Authenticated(m.revokeOthers), p)
	g.GET("/login-history", auth.Authenticated(m.loginHistory), p)
	g.PUT("/password", auth.Authenticated(m.password), p)
	g.GET("/mfa-factors", auth.Authenticated(m.factors), p)
	g.POST("/mfa-factors", auth.Authenticated(m.addFactor), p, module.NoReplayStore())
	g.POST("/mfa-factors/{factor_id}:confirm", auth.Authenticated(m.confirmFactor), p)
	g.DELETE("/mfa-factors/{factor_id}", auth.Authenticated(m.deleteFactor), p)
	g.POST("/recovery-codes:regenerate", auth.Authenticated(m.regenCodes), p, module.NoReplayStore())
	g.GET("/api-tokens", auth.Authenticated(m.tokens), p)
	g.POST("/api-tokens", auth.Authenticated(m.createToken), p, module.NoReplayStore())
	g.DELETE("/api-tokens/{token_id}", auth.Authenticated(m.deleteToken), p)
	g.GET("/identities", auth.Authenticated(m.identities), p)
}

func actor(r *http.Request) module.Actor { a, _ := module.ActorFrom(r.Context()); return a }

func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

// decode accepts application/json and application/merge-patch+json.
func decode(r *http.Request, v any) error { return httpx.DecodeMergePatch(r, v) }

type profile struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Locale      string     `json:"locale"`
	IsSuper     bool       `json:"is_super_admin"`
	Version     int64      `json:"version"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	// spec User fields
	IsMFAEnrolled bool       `json:"is_mfa_enrolled"`
	DisableAt     *time.Time `json:"disable_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

func (m *Module) load(ctx context.Context, id uuid.UUID) (*profile, error) {
	u, err := store.New(m.s().DB).ProfileGet(ctx, id)
	if err != nil {
		return nil, db.NotFound(err)
	}
	return &profile{ID: u.ID, Email: u.Email, Name: u.Name, Status: u.Status, Locale: u.Locale, IsSuper: u.IsSuperAdmin, Version: u.Version, LastLoginAt: u.LastLoginAt,
		IsMFAEnrolled: u.IsMfaEnrolled, DisableAt: u.DisableAt, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}, nil
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	if a.SubjectType != "user" {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	p, err := m.load(r.Context(), a.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	noStore(w)
	etag.Set(w, p.Version)
	httpx.JSON(w, 200, p)
}

func (m *Module) patch(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	var in struct {
		Name   *string `json:"name"`
		Locale *string `json:"locale"`
	}
	if err := decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p, err := m.load(r.Context(), a.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := etag.CheckIfMatch(r, p.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var fe []apierr.FieldError
	name, locale := p.Name, p.Locale
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
		if name == "" || len([]rune(name)) > 200 {
			fe = append(fe, apierr.Field("/name", "invalid_format", "Invalid name"))
		}
	}
	if in.Locale != nil {
		locale = *in.Locale
		if locale != "vi" && locale != "en" {
			fe = append(fe, apierr.Field("/locale", "not_in_enum", "Only vi and en are supported"))
		}
	}
	if len(fe) > 0 {
		httpx.Fail(w, r, apierr.Validation(fe...))
		return
	}
	err = m.s().Do(r.Context(), func(tx pgx.Tx) error {
		n, e := store.New(tx).ProfileUpdate(r.Context(), store.ProfileUpdateParams{ID: a.ID, Name: name, Locale: locale, Version: p.Version})
		if e != nil {
			return e
		}
		if n != 1 {
			return apierr.ETagMismatch()
		}
		return m.s().Auditf(r.Context(), tx, "me.profile_updated", "user", a.ID, profileAuditChanges(p.Name, p.Locale, name, locale))
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	m.get(w, r)
}

func profileAuditChanges(beforeName, beforeLocale, afterName, afterLocale string) map[string]any {
	return map[string]any{
		"name":   map[string]any{"before": beforeName, "after": afterName},
		"locale": map[string]any{"before": beforeLocale, "after": afterLocale},
	}
}

func (m *Module) elevated(w http.ResponseWriter, r *http.Request) bool {
	if err := m.s().RequireElevated(r.Context()); err != nil {
		httpx.Fail(w, r, err)
		return false
	}
	return true
}

func (m *Module) emailChange(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	var in struct {
		NewEmail string `json:"new_email"`
	}
	if err := decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.s().RequestEmailChange(r.Context(), actor(r).ID, in.NewEmail); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// ---- preferences ----

// mergePatch applies RFC 7396.
func mergePatch(dst map[string]any, patch map[string]any) map[string]any {
	if dst == nil {
		dst = map[string]any{}
	}
	for k, v := range patch {
		if v == nil {
			delete(dst, k)
			continue
		}
		if pm, ok := v.(map[string]any); ok {
			cur, _ := dst[k].(map[string]any)
			dst[k] = mergePatch(cur, pm)
			continue
		}
		dst[k] = v
	}
	return dst
}

func (m *Module) prefs(ctx context.Context, id uuid.UUID) (map[string]any, int64, error) {
	r, err := store.New(m.s().DB).PreferencesGetOrCreate(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	d := map[string]any{"timezone": "Asia/Ho_Chi_Minh", "date_format": "dd/mm/yyyy", "theme": "system", "table_density": "comfortable",
		"landing_page": "/", "is_sidebar_collapsed": false, "table_layouts": map[string]any{}, "hidden_reports": []any{}, "notifications": map[string]any{}}
	stored := besteffort.Decode[map[string]any](ctx, "user_preferences.data", r.Data, "user_id", id.String())
	for k, v := range stored {
		d[k] = v
	}
	delete(d, "security_alerts") // legacy top-level flag; the spec keeps it in notifications
	n, _ := d["notifications"].(map[string]any)
	if n == nil {
		n = map[string]any{}
	}
	n["security_alerts"] = true // security alerts cannot be turned off
	d["notifications"] = n
	d["updated_at"] = r.UpdatedAt
	return d, r.Version, nil
}

func (m *Module) getPrefs(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	d, v, err := m.prefs(r.Context(), a.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	noStore(w)
	etag.Set(w, v)
	httpx.JSON(w, 200, d)
}

func (m *Module) patchPrefs(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	var patch map[string]any
	if err := decode(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(patch) > 100 {
		httpx.Fail(w, r, apierr.InvalidRequest("Too many keys"))
		return
	}
	cur, v, err := m.prefs(r.Context(), a.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := etag.CheckIfMatch(r, v); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	delete(patch, "security_alerts")
	next := mergePatch(cur, patch)
	delete(next, "updated_at")
	if n, ok := next["notifications"].(map[string]any); ok {
		n["security_alerts"] = true
	}
	if v, ok := patch["is_sidebar_collapsed"]; ok { // UI-01: per-user sidebar state, boolean only
		if _, isBool := v.(bool); !isBool {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/is_sidebar_collapsed", "invalid_format", "is_sidebar_collapsed must be a boolean")))
			return
		}
	}
	if err := validateTableLayouts(next["table_layouts"]); err != nil { // J1: size, key count, column schema
		httpx.Fail(w, r, err)
		return
	}
	if err := validateHiddenReports(next["hidden_reports"]); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	b, err := json.Marshal(next)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(b) > 64<<10 {
		httpx.Fail(w, r, apierr.New("payload_too_large"))
		return
	}
	err = m.s().Do(r.Context(), func(tx pgx.Tx) error {
		n, e := store.New(tx).PreferencesUpdate(r.Context(), store.PreferencesUpdateParams{UserID: a.ID, Data: b, Version: v})
		if e != nil {
			return e
		}
		if n != 1 {
			return apierr.ETagMismatch()
		}
		return m.s().Auditf(r.Context(), tx, "me.preferences_updated", "user", a.ID, nil)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	m.getPrefs(w, r)
}

// ---- permissions ----

func (m *Module) permissions(w http.ResponseWriter, r *http.Request) {
	// scope=<module>.<type>:<id> (spec 9, like every other scope query); "module:type:id" is still read for old
	// clients, "global" or absent means system-wide.
	scope, _, err := rbac.ParseScopeQuery(r.URL.Query().Get("scope"))
	if err != nil {
		httpx.Fail(w, r, apierr.Validation(apierr.Param("scope", apierr.FieldInvalidFormat, "scope must be <module>.<type>:<id> or global")))
		return
	}
	out := map[string]any{"permissions": []string{}, "sources": []any{}}
	if scope != nil {
		// ScopeRef {module, type, id, name}: name is required by the schema, "" when no ScopeProvider names it.
		ref := map[string]any{"module": scope.Module, "type": scope.Kind, "id": scope.ID, "name": ""}
		if sd, ok := m.authz.(ScopeDescriber); ok {
			if v := sd.DescribeScope(r.Context(), scope); v != nil {
				ref["name"] = v.Name
				if v.Path != "" {
					ref["path"] = v.Path
				}
			}
		}
		out["scope"] = ref
	}
	if ps, ok := m.authz.(PermissionSource); ok {
		perms, srcs, err := ps.EffectivePermissions(r.Context(), scope)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if perms == nil {
			perms = []string{}
		}
		if srcs == nil {
			srcs = []map[string]any{}
		}
		out["permissions"], out["sources"] = perms, srcs
	}
	noStore(w)
	httpx.JSON(w, 200, out)
}

// ---- sessions ----

func (m *Module) sessions(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	cur, _ := auth.SessionFrom(r.Context())
	cols := []pagination.SortCol{{Expr: "s.last_seen_at", Type: "timestamptz", Desc: true}, {Expr: "s.id_hash", Type: "bytea"}}
	fhash := pagination.FilterHash("me.sessions")
	key := pagination.KeyFor("me")
	limit, after, includeTotal, err := pagination.KeysetParams(r, key, fhash, len(cols))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var total *int64
	if includeTotal {
		n, err := store.New(m.s().DB).SessionCountActive(r.Context(), a.ID)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		total = &n
	}
	rows, err := m.sessionPage(r.Context(), a.ID, cols, after, limit+1)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out := []map[string]any{}
	keys := [][]*string{}
	for _, x := range rows {
		out = append(out, map[string]any{"id": auth.SessionPublicID(x.hash), "ip": x.ip, "user_agent": x.userAgent, "created_at": x.created, "last_seen_at": x.seen,
			"auth_method": x.method, "is_current": cur != nil && bytes.Equal(cur.IDHash, x.hash)})
		keys = append(keys, x.keys)
	}
	noStore(w)
	next := pagination.KeysetNext(key, fhash, limit, keys)
	if len(out) > limit {
		out = out[:limit]
	}
	httpx.JSON(w, http.StatusOK, pagination.NewPage(out, next, total))
}

func (m *Module) revokeSession(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	id, err := uuid.Parse(chi.URLParam(r, "session_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if cur, ok := auth.SessionFrom(r.Context()); ok && auth.SessionPublicID(cur.IDHash) == id {
		httpx.Fail(w, r, apierr.New("self_action_forbidden"))
		return
	}
	err = m.s().Do(r.Context(), func(tx pgx.Tx) error {
		n, e := store.New(tx).SessionRevokeByPublicID(r.Context(), store.SessionRevokeByPublicIDParams{UserID: a.ID, PublicID: id[:]})
		if e != nil {
			return e
		}
		if n == 0 {
			return apierr.NotFound()
		}
		return m.s().Auditf(r.Context(), tx, "auth.session_revoked", "user", a.ID, nil)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (m *Module) revokeOthers(w http.ResponseWriter, r *http.Request) {
	a := actor(r)
	cur, _ := auth.SessionFrom(r.Context())
	var n int64
	err := m.s().Do(r.Context(), func(tx pgx.Tx) error {
		var e error
		var keep []byte
		if cur != nil {
			keep = cur.IDHash
		}
		if n, e = m.s().RevokeUserSessions(r.Context(), tx, a.ID, keep); e != nil {
			return e
		}
		return m.s().Auditf(r.Context(), tx, "auth.session_revoked", "user", a.ID, map[string]any{"count": n})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"revoked_count": n})
}

func (m *Module) loginHistory(w http.ResponseWriter, r *http.Request) {
	uid := actor(r).ID
	cols := []pagination.SortCol{{Expr: "le.at", Type: "timestamptz", Desc: true}, {Expr: "le.id", Type: "bigint", Desc: true}}
	fhash := pagination.FilterHash("me.login_history")
	key := pagination.KeyFor("me")
	limit, after, includeTotal, err := pagination.KeysetParams(r, key, fhash, len(cols))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var total *int64
	if includeTotal {
		n, err := store.New(m.s().DB).LoginEventCount30d(r.Context(), uid)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		total = &n
	}
	rows, err := m.loginPage(r.Context(), uid, cols, after, limit+1)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out := []map[string]any{}
	keys := [][]*string{}
	for _, x := range rows {
		out = append(out, map[string]any{"occurred_at": x.at, "ip": x.ip, "user_agent": x.userAgent, "method": x.method})
		keys = append(keys, x.keys)
	}
	noStore(w)
	next := pagination.KeysetNext(key, fhash, limit, keys)
	if len(out) > limit {
		out = out[:limit]
	}
	httpx.JSON(w, http.StatusOK, pagination.NewPage(out, next, total))
}

func (m *Module) password(w http.ResponseWriter, r *http.Request) {
	sess, err := auth.Active(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := m.s().ChangePassword(r.Context(), sess, in.Current, in.New); err != nil {
		if e, ok := apierr.As(err); ok && e.Code == apierr.CodeInvalidCredentials {
			e.Status = http.StatusUnprocessableEntity
		}
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// ---- MFA factors ----

func (m *Module) factors(w http.ResponseWriter, r *http.Request) {
	fs, err := m.s().ListFactors(r.Context(), actor(r).ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	noStore(w)
	pagination.WriteSlice(w, r, "me", fs, "factors")
}

func (m *Module) addFactor(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	sess, err := auth.Active(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in struct{ Type, Label string }
	if err := decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a := actor(r)
	switch in.Type {
	case "totp":
		u, e := m.load(r.Context(), a.ID)
		if e != nil {
			httpx.Fail(w, r, e)
			return
		}
		id, uri, secret, e := m.s().CreateTOTPFactor(r.Context(), m.s().DB, a.ID, u.Email, in.Label)
		if e != nil {
			httpx.Fail(w, r, e)
			return
		}
		noStore(w)
		httpx.Created(w, "/api/v1/me/mfa-factors/"+id.String(), map[string]any{"id": id, "otpauth_uri": uri, "secret": secret})
	case "webauthn":
		id, opts, sd, e := m.s().BeginWebAuthnRegistration(r.Context(), a.ID, in.Label)
		if e != nil {
			httpx.Fail(w, r, e)
			return
		}
		if e = m.s().SetPending(r.Context(), sess, map[string]any{"webauthn_reg:" + id.String(): json.RawMessage(sd)}); e != nil {
			httpx.Fail(w, r, e)
			return
		}
		noStore(w)
		httpx.Created(w, "/api/v1/me/mfa-factors/"+id.String(), map[string]any{"id": id, "creation_options": opts})
	default:
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/type", "not_in_enum", "Must be totp or webauthn")))
	}
}

func (m *Module) confirmFactor(w http.ResponseWriter, r *http.Request) {
	sess, err := auth.Active(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	fid, err := uuid.Parse(chi.URLParam(r, "factor_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var in struct {
		Code        string          `json:"code"`
		Attestation json.RawMessage `json:"attestation"`
	}
	if err := decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a := actor(r)
	s := m.s()
	// Audit entry and security notice commit with the factor (CQ-03): no factor without its trace.
	recorded := func(tx pgx.Tx) error {
		if e := s.Auditf(r.Context(), tx, "auth.mfa_factor_added", "user", a.ID, map[string]any{"factor_id": fid}); e != nil {
			return e
		}
		return s.SecurityNotice(r.Context(), tx, a.ID, "security.mfa_changed")
	}
	if len(in.Attestation) > 0 {
		err = s.FinishWebAuthnRegistration(r.Context(), a.ID, fid, sess.Pending["webauthn_reg:"+fid.String()], in.Attestation, recorded)
	} else {
		var ok bool
		if ok, err = s.ConfirmTOTPFactor(r.Context(), a.ID, fid, in.Code, recorded); err == nil && !ok {
			err = apierr.New("invalid_credentials")
		}
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	fs, err := s.ListFactors(r.Context(), a.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	for _, f := range fs {
		if f.ID == fid {
			httpx.JSON(w, 200, f)
			return
		}
	}
	httpx.Fail(w, r, apierr.NotFound())
}

func (m *Module) deleteFactor(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	fid, err := uuid.Parse(chi.URLParam(r, "factor_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	a := actor(r)
	s := m.s()
	err = s.Do(r.Context(), func(tx pgx.Tx) error {
		if e := s.DeleteFactor(r.Context(), tx, a.ID, fid); e != nil {
			return e
		}
		if e := s.Auditf(r.Context(), tx, "auth.mfa_factor_removed", "user", a.ID, map[string]any{"factor_id": fid}); e != nil {
			return e
		}
		return s.SecurityNotice(r.Context(), tx, a.ID, "security.mfa_changed")
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (m *Module) regenCodes(w http.ResponseWriter, r *http.Request) {
	if !m.elevated(w, r) {
		return
	}
	a := actor(r)
	s := m.s()
	var codes []string
	err := s.Do(r.Context(), func(tx pgx.Tx) error {
		var e error
		if codes, e = s.GenerateRecoveryCodes(r.Context(), tx, a.ID); e != nil {
			return e
		}
		return s.Auditf(r.Context(), tx, "auth.recovery_codes_regenerated", "user", a.ID, nil)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	noStore(w)
	httpx.JSON(w, 200, map[string]any{"recovery_codes": codes})
}

// ---- API tokens ----

func (m *Module) tokensEnabled(w http.ResponseWriter, r *http.Request) bool {
	if !m.s().Cfg.APITokens {
		httpx.Fail(w, r, apierr.NotFound())
		return false
	}
	return true
}

func (m *Module) tokens(w http.ResponseWriter, r *http.Request) {
	if !m.tokensEnabled(w, r) {
		return
	}
	ts, err := m.s().ListTokens(r.Context(), auth.OwnerUser, actor(r).ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	noStore(w)
	pagination.WriteSlice(w, r, "me", ts, "tokens")
}

func (m *Module) createToken(w http.ResponseWriter, r *http.Request) {
	if !m.tokensEnabled(w, r) || !m.elevated(w, r) {
		return
	}
	var in struct {
		Name        string   `json:"name"`
		Permissions []string `json:"permissions"`
		Scope       *struct {
			Module string    `json:"module"`
			Kind   string    `json:"kind"`
			ID     uuid.UUID `json:"id"`
		} `json:"scope"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	a := actor(r)
	var sref *module.ScopeRef
	p := auth.IssueTokenParams{OwnerType: auth.OwnerUser, OwnerID: a.ID, Name: in.Name, Permissions: in.Permissions, ExpiresAt: in.ExpiresAt}
	if in.Scope != nil {
		sref = &module.ScopeRef{Module: in.Scope.Module, Kind: in.Scope.Kind, ID: in.Scope.ID}
		p.ScopeModule, p.ScopeID = in.Scope.Module, &in.Scope.ID
	}
	for _, perm := range in.Permissions { // a token cannot exceed its creator's current permissions
		if m.authz == nil {
			httpx.Fail(w, r, apierr.Internal(nil))
			return
		}
		if err := m.authz.Check(r.Context(), perm, sref); err != nil {
			httpx.Fail(w, r, apierr.PermissionDenied(perm))
			return
		}
	}
	s := m.s()
	var raw string
	var t *auth.APIToken
	err := s.Do(r.Context(), func(tx pgx.Tx) error {
		var e error
		if raw, t, e = s.IssueToken(r.Context(), tx, p); e != nil {
			return e
		}
		if e := s.Auditf(r.Context(), tx, "auth.api_token_created", "api_token", t.ID, map[string]any{"name": t.Name, "permissions": t.Permissions, "expires_at": t.ExpiresAt}); e != nil {
			return e
		}
		return s.SecurityNotice(r.Context(), tx, a.ID, "security.api_token_created")
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	noStore(w)
	httpx.Created(w, "/api/v1/me/api-tokens/"+t.ID.String(), struct {
		*auth.APIToken
		Token string `json:"token"`
	}{t, raw}) // spec ApiTokenCreated: the ApiToken plus the secret, shown once
}

func (m *Module) deleteToken(w http.ResponseWriter, r *http.Request) {
	if !m.tokensEnabled(w, r) {
		return
	}
	tid, err := uuid.Parse(chi.URLParam(r, "token_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	a := actor(r)
	s := m.s()
	err = s.Do(r.Context(), func(tx pgx.Tx) error {
		if e := s.RevokeToken(r.Context(), tx, auth.OwnerUser, a.ID, tid); e != nil {
			return e
		}
		if e := s.Auditf(r.Context(), tx, "auth.api_token_revoked", "api_token", tid, nil); e != nil {
			return e
		}
		return s.SecurityNotice(r.Context(), tx, a.ID, "security.api_token_revoked")
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (m *Module) identities(w http.ResponseWriter, r *http.Request) {
	rows, err := store.New(m.s().DB).IdentitiesByUser(r.Context(), actor(r).ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		out = append(out, map[string]any{"id": x.ID, "provider_id": x.ProviderID, "issuer": x.Issuer, "email": x.EmailAtLink, "linked_at": x.LinkedAt, "last_login_at": x.LastLoginAt})
	}
	noStore(w)
	pagination.WriteSlice(w, r, "me", out, "identities")
}
