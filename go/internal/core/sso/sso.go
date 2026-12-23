package sso

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/core/sso/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	logx "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

const cookieName = "__Host-sso"

type Module struct {
	module.Base
	cfg      Config
	auth     *auth.Module
	rt       map[string]*runtime
	keys     *auth.Keyring
	svc      *auth.Service
	authz    module.Authz
	settings module.Settings
	log      interface {
		Error(string, ...any)
		Warn(string, ...any)
	}
}

// Component wires SSO; call before registering auth so the auth login can see the SSO mode (it reads via the hook).
func Component(cfg Config, a *auth.Module) *Module {
	m := &Module{cfg: cfg, auth: a, rt: map[string]*runtime{}}
	for _, p := range cfg.Providers {
		m.rt[p.ID] = &runtime{p: p}
	}
	a.SSOMode = func() string {
		if !cfg.Enabled() {
			return "off"
		}
		return cfg.Mode
	}
	return m
}

func (m *Module) Name() string { return "sso" }
func (m *Module) IsCore()      {}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc, m.authz, m.settings, m.log = m.auth.Service(), d.Authz, d.Settings, d.Log
	if m.cfg.Enabled() {
		k, err := auth.ParseKeyring(os.Getenv("WEBKIT_KEYS_SSO_COOKIE"))
		if err != nil {
			return errors.New("WEBKIT_KEYS_SSO_COOKIE: " + err.Error())
		}
		m.keys = k
		for _, p := range m.cfg.Providers {
			if p.Issuer == "" || p.ClientID == "" {
				return errors.New("sso provider " + p.ID + ": issuer and client_id are required")
			}
			switch p.ClientAuth {
			case "", "client_secret_post", "client_secret_basic":
				if p.ClientSecret == "" {
					return errors.New("sso provider " + p.ID + ": WEBKIT_SSO_" + strings.ToUpper(strings.NewReplacer("-", "_").Replace(p.ID)) + "_CLIENT_KEY is required for client secret authentication")
				}
			case "private_key_jwt":
				key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(p.ClientSecret))
				if err != nil {
					return errors.New("sso provider " + p.ID + ": WEBKIT_SSO_" + strings.ToUpper(strings.NewReplacer("-", "_").Replace(p.ID)) + "_CLIENT_KEY must contain an RSA PEM private key for private_key_jwt")
				}
				m.rt[p.ID].signingKey = key
			default:
				return errors.New("sso provider " + p.ID + ": client_auth must be client_secret_basic, client_secret_post or private_key_jwt")
			}
		}
	}
	return nil
}

func (m *Module) AuditActions() []module.AuditAction {
	a := func(code, vi, en string) module.AuditAction {
		return module.AuditAction{Code: code, Label: module.I18n{"vi": vi, "en": en}}
	}
	return []module.AuditAction{
		a("sso.login", "Đăng nhập bằng SSO", "Signed in with SSO"),
		a("sso.link", "Liên kết tài khoản SSO", "SSO identity linked"),
		a("sso.unlink", "Gỡ liên kết SSO", "SSO identity unlinked"),
		a("sso.provision", "Tạo tài khoản từ SSO", "Account provisioned from SSO"),
		a("sso.break_glass", "Đăng nhập khẩn cấp bỏ qua SSO", "Break-glass sign-in"),
		a("sso.id_token_invalid", "Từ chối ID token không hợp lệ", "Invalid ID token rejected"),
		a("sso.group_mapping_created", "Thêm ánh xạ nhóm IdP", "IdP group mapping created"),
		a("sso.group_mapping_deleted", "Xoá ánh xạ nhóm IdP", "IdP group mapping deleted"),
		a("scim.token_created", "Tạo token SCIM", "SCIM token created"),
		a("scim.token_revoked", "Thu hồi token SCIM", "SCIM token revoked"),
		a("scim.user_created", "SCIM tạo người dùng", "User created by SCIM"),
		a("scim.user_updated", "SCIM cập nhật người dùng", "User updated by SCIM"),
		a("scim.user_deactivated", "SCIM ngừng kích hoạt người dùng", "User deactivated by SCIM"),
		a("scim.group_updated", "SCIM cập nhật nhóm", "Group updated by SCIM"),
		a("scim.group_created", "SCIM tạo nhóm", "Group created by SCIM"),
		a("scim.group_deleted", "SCIM xoá nhóm", "Group deleted by SCIM"),
	}
}

func (m *Module) Permissions() []module.Permission { return nil }

func (m *Module) Routes(r module.Router) {
	p := module.Public()
	a := r.Group("/auth/sso")
	a.GET("/providers", m.providers, p)
	a.GET("/{provider_id}/authorize", m.authorize, p)
	a.GET("/{provider_id}/callback", m.callback, p)
	a.GET("/{provider_id}/logout", m.logout, p)
	a.POST("/{provider_id}/backchannel-logout", m.backchannel, p)
	// Public by design: runs on a pending_link partial session, which has no Actor (see auth.Module.Routes); the
	// handler requires that exact state.
	r.POST("/auth/sessions/current:confirmLink", m.confirmLink, p)
	m.adminRoutes(r)
	m.scimRoutes(r)
}

func (m *Module) providers(w http.ResponseWriter, r *http.Request) {
	list := []map[string]string{}
	if m.cfg.Enabled() {
		for _, p := range m.cfg.Providers {
			list = append(list, map[string]string{"id": p.ID, "name": p.Name})
		}
	}
	mode := m.cfg.Mode
	if !m.cfg.Enabled() {
		mode = "off"
	}
	out := map[string]any{"mode": mode, "providers": list}
	if m.cfg.DeployEnv != "" {
		out["deploy_env"] = m.cfg.DeployEnv
	}
	if brand := m.publicBrand(r.Context()); len(brand) > 0 {
		out["brand"] = brand
	}
	httpx.JSON(w, 200, out)
}

func (m *Module) publicBrand(ctx context.Context) map[string]string {
	var sb struct {
		Name    string `json:"name"`
		Logo    string `json:"logo"`
		Primary string `json:"primary"`
	}
	if m.settings != nil && m.settings.GetInto(ctx, "core.brand", &sb) == nil {
		return map[string]string{
			"name":    strings.TrimSpace(sb.Name),
			"logo":    strings.TrimSpace(sb.Logo),
			"primary": strings.TrimSpace(sb.Primary),
		}
	}
	brand := map[string]string{}
	if name := strings.TrimSpace(m.cfg.AppName); name != "" {
		brand["name"] = name
	}
	if logo := strings.TrimSpace(m.cfg.BrandLogo); logo != "" {
		brand["logo"] = logo
	}
	if primary := strings.TrimSpace(m.cfg.BrandPrimary); primary != "" {
		brand["primary"] = primary
	}
	return brand
}

type stateCookie struct {
	State    string `json:"s"`
	Nonce    string `json:"n"`
	Verifier string `json:"v"`
	Provider string `json:"p"`
	ReturnTo string `json:"r"`
	Exp      int64  `json:"e"`
}

func (m *Module) redirectURL(id string) string {
	return m.cfg.BaseURL + "/api/v1/auth/sso/" + id + "/callback"
}

func (m *Module) fail(w http.ResponseWriter, r *http.Request, code string, err error) {
	if err != nil {
		m.svc.Log.Warn("sso failure", "code", code, "err", err.Error(), "request_id", apierr.RequestID(r.Context()))
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	q := url.Values{"error": {code}}
	if rid := apierr.RequestID(r.Context()); rid != "" {
		q.Set("request_id", rid)
	}
	http.Redirect(w, r, "/login?"+q.Encode(), http.StatusFound)
}

func (m *Module) rate(w http.ResponseWriter, r *http.Request) bool {
	ok, retry, err := m.svc.Hit(r.Context(), "sso_ip", m.svc.ClientIP(r), 30, time.Minute)
	if err != nil {
		httpx.Fail(w, r, err)
		return false
	}
	if !ok {
		httpx.Fail(w, r, apierr.RateLimited(int(retry.Seconds())+1))
		return false
	}
	return true
}

func (m *Module) authorize(w http.ResponseWriter, r *http.Request) {
	rt := m.rt[chi.URLParam(r, "provider_id")]
	if rt == nil || !m.cfg.Enabled() {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if !m.rate(w, r) {
		return
	}
	p, err := rt.connect(r.Context())
	if err != nil {
		m.fail(w, r, "sso_idp_error", err)
		return
	}
	sc := stateCookie{State: oauth2.GenerateVerifier(), Nonce: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier(), Provider: rt.p.ID,
		ReturnTo: SafeReturnTo(r.URL.Query().Get("return_to")), Exp: time.Now().Add(10 * time.Minute).Unix()}
	if err := m.setCookie(w, sc); err != nil {
		httpx.Fail(w, r, apierr.Internal(err))
		return
	}
	u := rt.oauth(p, m.redirectURL(rt.p.ID)).AuthCodeURL(sc.State, oauth2.S256ChallengeOption(sc.Verifier), oidc.Nonce(sc.Nonce))
	http.Redirect(w, r, u, http.StatusFound)
}

func (m *Module) setCookie(w http.ResponseWriter, sc stateCookie) error {
	b, err := json.Marshal(sc)
	if err != nil {
		return err
	}
	ct, ver, err := m.keys.Seal(b, []byte(cookieName))
	if err != nil {
		return err
	}
	v := strconv.Itoa(ver) + "." + base64URL(ct)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: v, Path: "/", MaxAge: 600, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	return nil
}

func (m *Module) openCookie(r *http.Request) (*stateCookie, error) {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return nil, errors.New("no sso cookie")
	}
	vs, enc, ok := strings.Cut(c.Value, ".")
	ver, verr := strconv.Atoi(vs)
	ct, err := unbase64URL(enc)
	if !ok || verr != nil || err != nil {
		return nil, errors.New("malformed sso cookie")
	}
	{
		if b, err := m.keys.Open(ct, ver, []byte(cookieName)); err == nil {
			var sc stateCookie
			if json.Unmarshal(b, &sc) != nil || time.Now().Unix() > sc.Exp {
				return nil, errors.New("sso cookie expired")
			}
			return &sc, nil
		}
	}
	return nil, errors.New("sso cookie invalid")
}

func (m *Module) callback(w http.ResponseWriter, r *http.Request) {
	rt := m.rt[chi.URLParam(r, "provider_id")]
	if rt == nil || !m.cfg.Enabled() {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if !m.rate(w, r) {
		return
	}
	q := r.URL.Query()
	sc, err := m.openCookie(r)
	if err != nil || sc.Provider != rt.p.ID || sc.State == "" || !ctEq(sc.State, q.Get("state")) {
		m.fail(w, r, "sso_state_mismatch", err)
		return
	}
	if q.Get("error") != "" {
		m.fail(w, r, "sso_idp_error", errors.New(q.Get("error")))
		return
	}
	p, err := rt.connect(r.Context())
	if err != nil {
		m.fail(w, r, "sso_idp_error", err)
		return
	}
	if iss := q.Get("iss"); iss != "" && iss != rt.p.Issuer { // RFC 9207
		m.fail(w, r, "sso_state_mismatch", errors.New("iss parameter mismatch"))
		return
	} else if iss == "" && rt.issParam {
		m.fail(w, r, "sso_state_mismatch", errors.New("iss parameter missing"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tok, err := rt.exchange(ctx, p, m.redirectURL(rt.p.ID), q.Get("code"), sc.Verifier)
	if err != nil {
		m.fail(w, r, "sso_idp_error", err)
		return
	}
	rawID, _ := tok.Extra("id_token").(string)
	idt, err := rt.verifier(p, m.svc.Clock.Now).Verify(ctx, rawID)
	if err != nil {
		m.auditIDTokenInvalid(r, rt.p.ID, "callback", err) // SEC-27
		m.fail(w, r, "sso_invalid_token", err)
		return
	}
	var cl Claims
	if err := idt.Claims(&cl); err != nil {
		m.fail(w, r, "sso_invalid_token", err)
		return
	}
	var raw json.RawMessage
	if err := idt.Claims(&raw); err != nil {
		m.fail(w, r, "sso_invalid_token", err)
		return
	}
	cl.Raw = raw
	if err := CheckClaims(cl, idt.Audience, rt.p.ClientID, sc.Nonce, m.svc.Clock.Now()); err != nil {
		m.fail(w, r, "sso_invalid_token", err)
		return
	}
	cl.Issuer = idt.Issuer
	// the IdP access/refresh tokens are discarded here (SSO-12): nothing is stored
	dest, code, err := m.login(w, r, rt, cl, sc.ReturnTo)
	if err != nil || code != "" {
		m.fail(w, r, code, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, dest, http.StatusFound)
}

type ssoUser struct {
	id     uuid.UUID
	email  string
	status string
	hasPw  bool
}

// mayLinkByEmail reports whether an IdP login may claim this account by its email alone, without the local password
// (EXTERNAL-7 #6): an invited user, for whom the link replaces the invitation, or an account SCIM provisioned that never
// signed in. "No password" is not enough: a reset MFA deletes the password, and the account was then open to whoever
// holds that address at the IdP. Such a user sets a new password first and confirms the link with it. SignedIn is what
// tells a reset SCIM account from one that was never used; super_admin counts through a group too.
func mayLinkByEmail(ctx context.Context, q *store.Queries, u store.UserForSSOLockRow) (bool, error) {
	if u.HasPassword || u.IdpLinked {
		return false, nil
	}
	if u.Status == "invited" {
		return true, nil
	}
	if u.Status != "active" || !u.ScimManaged || u.IsSuperAdmin || u.SignedIn {
		return false, nil
	}
	super, err := q.UserHoldsSuperAdmin(ctx, store.UserHoldsSuperAdminParams{UserID: u.ID, Now: time.Now()})
	return err == nil && !super, err
}

// errNotProvisioned aborts the login transaction with the public code sso_not_provisioned.
var errNotProvisioned = errors.New("account is not available for this identity")

// login maps validated claims to a user and a session; it returns the redirect target or an error code.
func (m *Module) login(w http.ResponseWriter, r *http.Request, rt *runtime, cl Claims, returnTo string) (string, string, error) {
	ctx := r.Context()
	s := m.svc
	meta := s.Meta(r)
	if m.cfg.MFASource == "idp" && !m.cfg.mfaSatisfied(rt.p, cl) {
		return "", "sso_mfa_not_satisfied", errors.New("idp amr/acr not accepted")
	}
	email := strings.ToLower(strings.TrimSpace(cl.Email))
	var u ssoUser
	qs := store.New(s.DB)
	idr, err := qs.IdentityLogin(ctx, store.IdentityLoginParams{Issuer: cl.Issuer, Subject: cl.Subject})
	found := err == nil
	if err != nil && !db.IsNoRows(err) {
		return "", "sso_idp_error", err
	}
	if found {
		u = ssoUser{id: idr.UserID, email: idr.Email, status: idr.Status, hasPw: idr.HasPassword}
	}
	pendingLink, isNew := false, false
	var newName string
	if !found {
		if email == "" {
			return "", "sso_email_not_verified", errors.New("no email claim")
		}
		er, err := qs.UserForSSOByEmail(ctx, email)
		switch {
		case err == nil: // SSO-05: link an existing local user only for a verified email in an allowed domain
			u = ssoUser{id: er.ID, email: er.Email, status: er.Status, hasPw: er.HasPassword}
			if !cl.EmailVerified {
				return "", "sso_email_not_verified", nil
			}
			if !m.cfg.domainAllowed(email) {
				return "", "sso_domain_not_allowed", nil
			}
			if u.status == "disabled" || u.status == "anonymized" {
				return "", "sso_not_provisioned", nil
			}
			pendingLink = u.hasPw
			if !pendingLink {
				ok, err := mayLinkByEmail(ctx, qs, store.UserForSSOLockRow(er))
				if err != nil {
					return "", "sso_idp_error", err
				}
				if !ok {
					return "", "sso_not_provisioned", errors.New("existing account without a password: link refused, send a password reset and confirm the link")
				}
			}
		case db.IsNoRows(err):
			if m.cfg.Provisioning != "jit" {
				return "", "sso_not_provisioned", nil
			}
			if !cl.EmailVerified {
				return "", "sso_email_not_verified", nil
			}
			if !m.cfg.domainAllowed(email) {
				return "", "sso_domain_not_allowed", nil
			}
			// The account itself is created below, in the transaction of its identity and session.
			isNew, newName = true, cl.Name
			if newName == "" {
				newName = email
			}
			u = ssoUser{email: email, status: "active"}
		default:
			return "", "sso_idp_error", err
		}
	}
	switch u.status {
	case "disabled", "anonymized", "locked":
		return "", "sso_not_provisioned", nil
	}
	state := auth.StateActive
	pending := map[string]any{"return_to": returnTo}
	if !isNew {
		ctx = auth.AsUser(ctx, u.id, meta)
	}
	if m.cfg.MFASource != "idp" {
		hasMFA, need := false, false
		if isNew {
			need = s.MFARequiredForNew(ctx)
		} else if hasMFA, err = s.HasConfirmedFactor(ctx, u.id); err != nil {
			return "", "sso_idp_error", err
		} else {
			need = s.MFARequiredFor(ctx, u.id)
		}
		if hasMFA {
			state = auth.StatePendingMFA
		} else if need {
			state = auth.StateEnrollment
		}
	}
	// COR-03: during maintenance the callback (a GET, so the Maintenance middleware lets it through) signs in super
	// admins only: no session, JIT account, identity link or group sync for anyone else. The IdP already proved the
	// identity here, so the answer reveals nothing a failed password would hide.
	gateID := u.id
	if isNew {
		gateID = uuid.Nil
	}
	if err := s.MaintenanceDeniedFor(ctx, gateID); err != nil {
		if isCode(err, apierr.CodeUnavailable) {
			return "", apierr.CodeUnavailable, nil
		}
		return "", "sso_idp_error", err
	}
	idp := map[string]any{"provider_id": rt.p.ID, "issuer": cl.Issuer, "subject": cl.Subject, "email": email}
	if pendingLink {
		state = auth.StatePendingLink
		pending["link"] = idp
	}
	var rawSess string
	err = s.Do(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		switch {
		case isNew:
			id, e := q.UserInsertJIT(ctx, store.UserInsertJITParams{Email: email, Name: newName})
			if db.IsUniqueViolation(e) { // created meanwhile (double click, invitation): the next try links it
				return errNotProvisioned
			}
			if e != nil {
				return e
			}
			u.id = id
			ctx = auth.AsUser(ctx, id, meta)
			if e := s.Auditf(ctx, tx, "sso.provision", "user", id, map[string]any{"provider_id": rt.p.ID, "issuer": cl.Issuer}); e != nil {
				return e
			}
		case !found && !pendingLink:
			cur, e := q.UserForSSOLock(ctx, u.id)
			if e != nil {
				return e
			}
			if ok, e := mayLinkByEmail(ctx, q, cur); e != nil {
				return e
			} else if !ok {
				return errNotProvisioned
			}
		}
		if !found && !pendingLink {
			if e := store.New(tx).IdentityInsert(ctx, store.IdentityInsertParams{UserID: u.id, ProviderID: rt.p.ID, Issuer: cl.Issuer, Subject: cl.Subject, EmailAtLink: email}); e != nil {
				return e
			}
			if e := s.Auditf(ctx, tx, "sso.link", "user", u.id, map[string]any{"issuer": cl.Issuer}); e != nil {
				return e
			}
		}
		if !pendingLink {
			n, e := q.UserActivateInvited(ctx, u.id)
			if e != nil {
				return e
			}
			if n == 1 { // the mailed invitation would set a local password on an account the IdP now signs in
				if e := s.VoidOneTimeTokens(ctx, tx, u.id); e != nil {
					return e
				}
			}
		}
		if found {
			if e := store.New(tx).IdentityTouchLogin(ctx, store.IdentityTouchLoginParams{Issuer: cl.Issuer, Subject: cl.Subject}); e != nil {
				return e
			}
		}
		if !pendingLink && m.cfg.GroupMapping {
			if e := m.syncGroups(ctx, tx, rt.p.ID, u.id, cl.groups(ctx, rt.p.GroupsClaim)); e != nil {
				return e
			}
		}
		var e error
		rawSess, _, e = s.CreateSession(ctx, tx, auth.NewSession{UserID: u.id, State: state, AuthMethod: "sso", AMR: cl.Amr, SSOIssuer: cl.Issuer, SSOSid: cl.Sid, Pending: pending}, meta)
		if e == nil && s.IsBreakGlass(u.email) && m.cfg.Mode == "enforced" {
			e = s.Auditf(ctx, tx, "sso.break_glass", "user", u.id, nil)
		}
		return e
	})
	if errors.Is(err, errNotProvisioned) || isCode(err, "account_locked") {
		return "", "sso_not_provisioned", err
	}
	if err != nil {
		return "", "sso_idp_error", err
	}
	s.SetCookie(w, rawSess)
	switch state {
	case auth.StateActive:
		if err := s.FinishLogin(ctx, u.id, "sso", meta); err != nil {
			return "", "sso_idp_error", err
		}
		return returnTo, "", nil
	case auth.StatePendingLink:
		return "/login/link", "", nil
	default:
		return "/login/mfa", "", nil
	}
}

// syncGroups mirrors idp groups into core.group_members (source 'idp'); the table belongs to iam, so this is a no-op until it exists.
func (m *Module) syncGroups(ctx context.Context, tx pgx.Tx, provider string, userID uuid.UUID, groups []string) error {
	q := store.New(tx)
	if has, err := q.HasGroupMembersTable(ctx); err != nil || !has {
		return err
	}
	if groups == nil {
		groups = []string{}
	}
	want, err := q.IdpMappedGroups(ctx, store.IdpMappedGroupsParams{ProviderID: provider, Groups: groups})
	if err != nil {
		return err
	}
	changed, err := q.GroupMembersDeleteIdpExcept(ctx, store.GroupMembersDeleteIdpExceptParams{UserID: userID, Keep: want})
	if err != nil {
		return err
	}
	var super []uuid.UUID
	if len(want) > 0 {
		// SEC-27 (COMPLIANCE v5 gap #2): a mapped group may have been bound to super_admin after the mapping was
		// created (createMapping refuses such groups, RBAC does not refuse the later binding).
		if has, err := q.HasRoleTables(ctx); err != nil {
			return err
		} else if has {
			if super, err = q.SuperAdminGroups(ctx, store.SuperAdminGroupsParams{GroupIds: want, Now: time.Now()}); err != nil {
				return err
			}
		}
	}
	for _, g := range want {
		n, err := q.GroupMemberInsertIdp(ctx, store.GroupMemberInsertIdpParams{GroupID: g, UserID: userID})
		if err != nil {
			return err
		}
		if n == 0 {
			continue // already a member: nothing changed
		}
		changed = append(changed, g)
		// A new IdP membership is audited like a manual one (group.member_added, source idp); when the group holds
		// super_admin the entry carries grants_super_admin and counts as rbac.super_admin_granted.
		changes := map[string]any{"user_id": userID, "source": "idp"}
		if slices.Contains(super, g) {
			changes["grants_super_admin"] = true
		}
		if err := m.svc.Auditf(ctx, tx, "group.member_added", "group", g, changes); err != nil {
			return err
		}
	}
	if has, err := q.HasRoleTables(ctx); err != nil || !has {
		return err
	}
	// AUTH-13: the sessions opened before this sign-in end; the caller creates the new one after this.
	return rbac.RevokeSessionsOnGroupChange(ctx, tx, time.Now(), []uuid.UUID{userID}, changed...)
}

// confirmLink (SSO-05): password + local MFA code; five failures destroy the pending session.
func (m *Module) confirmLink(w http.ResponseWriter, r *http.Request) {
	sess, err := auth.CurrentSession(r, auth.StatePendingLink)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var in struct{ Password, Code string }
	if err := httpx.Decode(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s := m.svc
	ctx := r.Context()
	// EXT M5: the account must still be active (it may have been locked/disabled after the IdP callback).
	if active, e := s.UserIsActive(ctx, sess.UserID); e != nil {
		httpx.Fail(w, r, e)
		return
	} else if !active {
		besteffort.Do(ctx, besteffort.OpHousekeeping, s.DeleteSession(ctx, sess.IDHash), "kind", "session_delete")
		s.ClearCookie(w)
		httpx.Fail(w, r, apierr.New("account_locked"))
		return
	}
	// EXT M5: the per-user MFA throttle (SECREV M2) and five attempts per session (SSO-05) apply here too, otherwise
	// confirmLink is an unthrottled TOTP oracle. The attempt is reserved before anything is checked (EXTERNAL-7 #9).
	if err := s.TakeMFAAttempt(ctx, sess); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pwdOK, err := s.CheckLinkPassword(ctx, sess.UserID, in.Password, s.Meta(r))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ok := pwdOK
	hasFactor, e := s.HasConfirmedFactor(ctx, sess.UserID)
	if e != nil {
		httpx.Fail(w, r, e)
		return
	} else if hasFactor {
		okc, e := s.VerifyTOTP(ctx, sess.UserID, in.Code)
		if e != nil {
			httpx.Fail(w, r, e)
			return
		}
		ok = ok && okc
	}
	if !ok {
		err := s.FailMFAAttempt(ctx, sess)
		if isCode(err, "session_expired") {
			s.ClearCookie(w)
		}
		httpx.Fail(w, r, err)
		return
	}
	// EXT4 #4a: a successful confirmation clears the per-user failure throttle whether or not the user has a factor
	// (its password-only attempts were counted too), as activate does after a login.
	s.MFAClear(ctx, sess.UserID)
	var link struct{ ProviderID, Issuer, Subject, Email string }
	var lm map[string]string
	if raw := sess.Pending["link"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &lm); err != nil {
			logx.FromContext(r.Context()).Warn("pending link is unreadable", "user_id", sess.UserID, "err", err)
			lm = nil // nothing is linked from a partly read record
		}
	}
	link.ProviderID, link.Issuer, link.Subject, link.Email = lm["provider_id"], lm["issuer"], lm["subject"], lm["email"]
	if link.Issuer == "" || link.Subject == "" {
		httpx.Fail(w, r, apierr.New("invalid_state_transition"))
		return
	}
	meta := s.Meta(r)
	ctx = auth.AsUser(ctx, sess.UserID, meta)
	if err := s.Do(ctx, func(tx pgx.Tx) error {
		if e := store.New(tx).IdentityInsert(ctx, store.IdentityInsertParams{UserID: sess.UserID, ProviderID: link.ProviderID, Issuer: link.Issuer, Subject: link.Subject, EmailAtLink: link.Email}); e != nil {
			return apierr.AlreadyExists("")
		}
		return s.Auditf(ctx, tx, "sso.link", "user", sess.UserID, map[string]any{"issuer": link.Issuer, "confirmed": true})
	}); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	// SEC-REV M3: a user without a factor must enrol when MFA is mandatory (unless the IdP vouched for MFA).
	hasF, err := s.HasConfirmedFactor(ctx, sess.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !hasF && m.cfg.MFASource != "idp" && s.MFARequiredFor(ctx, sess.UserID) {
		raw, ns, err := s.RotateSession(ctx, sess, auth.StateEnrollment, append(append([]string{}, sess.AMR...), "pwd"), meta)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		s.SetCookie(w, raw)
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, 200, s.View(r, ns))
		return
	}
	raw, ns, err := s.RotateSession(ctx, sess, auth.StateActive, append(append([]string{}, sess.AMR...), "pwd", "mfa"), meta)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := s.FinishLogin(ctx, sess.UserID, "sso", meta); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.SetCookie(w, raw)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, s.View(r, ns))
}

// logout redirects to the IdP end_session_endpoint when sso.rp_logout is on (SSO-09). Call after DELETE /auth/sessions/current.
func (m *Module) logout(w http.ResponseWriter, r *http.Request) {
	rt := m.rt[chi.URLParam(r, "provider_id")]
	if rt == nil || !m.cfg.Enabled() || !m.cfg.RPLogout {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	if _, err := rt.connect(r.Context()); err != nil || rt.endSess == "" {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	u, err := url.Parse(rt.endSess)
	if err != nil {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	q := u.Query()
	q.Set("client_id", rt.p.ClientID)
	q.Set("post_logout_redirect_uri", m.cfg.BaseURL+"/login")
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

const bclEvent = "http://schemas.openid.net/event/backchannel-logout"

// backchannel implements OIDC Back-Channel Logout (SSO-09): verify signature, iss, aud, events, no nonce; revoke by sid or sub.
func (m *Module) backchannel(w http.ResponseWriter, r *http.Request) {
	rt := m.rt[chi.URLParam(r, "provider_id")]
	if rt == nil || !m.cfg.Enabled() || !m.cfg.RPLogout {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if !ipAllowed(rt.p.IPRanges, m.svc.ClientIP(r)) {
		httpx.Fail(w, r, apierr.PermissionDenied(""))
		return
	}
	if ok, _, err := m.svc.Hit(r.Context(), "sso_bcl", m.svc.ClientIP(r), 60, time.Minute); err != nil || !ok {
		httpx.Fail(w, r, apierr.RateLimited(60))
		return
	}
	bad := func(e error) {
		m.svc.Log.Warn("backchannel logout rejected", "err", e)
		httpx.Fail(w, r, apierr.InvalidRequest("Invalid logout_token"))
	}
	if err := r.ParseForm(); err != nil {
		bad(err)
		return
	}
	p, err := rt.connect(r.Context())
	if err != nil {
		bad(err)
		return
	}
	idt, err := rt.verifier(p, m.svc.Clock.Now).Verify(r.Context(), r.PostForm.Get("logout_token"))
	if err != nil {
		m.auditIDTokenInvalid(r, rt.p.ID, "backchannel_logout", err) // SEC-27
		bad(err)
		return
	}
	var c struct {
		Events map[string]json.RawMessage `json:"events"`
		Nonce  *string                    `json:"nonce"`
		Sid    string                     `json:"sid"`
		Sub    string                     `json:"sub"`
		Jti    string                     `json:"jti"`
	}
	if err := idt.Claims(&c); err != nil {
		bad(err)
		return
	}
	if _, ok := c.Events[bclEvent]; !ok || c.Nonce != nil || (c.Sid == "" && c.Sub == "") {
		bad(errors.New("not a logout token"))
		return
	}
	ctx := r.Context()
	// SEC-REV L8: logout tokens are single-use (OIDC BCL requires jti); a replayed jti is rejected.
	if c.Jti == "" {
		bad(errors.New("logout token without jti"))
		return
	}
	if first, _, e := m.svc.Hit(ctx, "sso_bcl_jti", idt.Issuer+"|"+c.Jti, 1, 24*time.Hour); e != nil {
		httpx.Fail(w, r, e)
		return
	} else if !first {
		bad(errors.New("logout token replayed"))
		return
	}
	if c.Sid != "" {
		err = store.New(m.svc.DB).SessionsDeleteBySSOSid(ctx, store.SessionsDeleteBySSOSidParams{Issuer: &idt.Issuer, Sid: &c.Sid})
	} else {
		err = store.New(m.svc.DB).SessionsDeleteByIdentity(ctx, store.SessionsDeleteByIdentityParams{Issuer: idt.Issuer, Subject: c.Sub})
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, nil)
}

// isCode reports whether err is the API error with this code.
func isCode(err error, code string) bool {
	var ae *apierr.Error
	return errors.As(err, &ae) && ae.Code == code
}
