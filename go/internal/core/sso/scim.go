package sso

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/core/sso/store"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	logx "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/validate"
)

// SCIM 2.0 (RFC 7644) for Users and Groups. Users are never hard-deleted: active=false and DELETE both disable the
// user, revoke sessions and API tokens (same effect as IAM-03). Groups map onto the IAM table
// core.groups (shared table, no import of go/internal/core/iam): SCIM creates/renames/deletes groups and manages members with source 'scim'.
const scimUser = "urn:ietf:params:scim:schemas:core:2.0:User"

func (m *Module) scimRoutes(r module.Router) {
	p := module.Public() // SCIM bearer token is verified in scimAuth
	g := r.Group("/scim/v2")
	h := func(f http.HandlerFunc) http.HandlerFunc { return m.scimAuth(f) }
	g.GET("/ServiceProviderConfig", h(m.scimSPC), p)
	g.GET("/ResourceTypes", h(m.scimResourceTypes), p)
	g.GET("/Schemas", h(m.scimSchemas), p)
	g.GET("/Users", h(m.scimListUsers), p)
	g.POST("/Users", h(m.scimCreateUser), p)
	g.GET("/Users/{id}", h(m.scimGetUser), p)
	g.PUT("/Users/{id}", h(m.scimReplaceUser), p)
	g.PATCH("/Users/{id}", h(m.scimPatchUser), p)
	g.DELETE("/Users/{id}", h(m.scimDeleteUser), p)
	g.GET("/Groups", h(m.scimListGroups), p)
	g.GET("/Groups/{id}", h(m.scimGetGroup), p)
	g.PUT("/Groups/{id}", h(m.scimReplaceGroup), p)
	g.PATCH("/Groups/{id}", h(m.scimPatchGroup), p)
	g.POST("/Groups", h(m.scimCreateGroup), p)
	g.DELETE("/Groups/{id}", h(m.scimDeleteGroup), p)
}

func scimErr(w http.ResponseWriter, status int, typ, detail string) {
	w.Header().Set("Content-Type", "application/scim+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:Error"}, "status": strconv.Itoa(status), "scimType": typ, "detail": detail})
}

func scimJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/scim+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type scimCtx struct{ tokenID uuid.UUID }
type scimKey struct{}

func (m *Module) scimAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !m.cfg.SCIM {
			scimErr(w, 404, "", "SCIM is not enabled")
			return
		}
		scheme, tok, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") {
			w.Header().Set("WWW-Authenticate", "Bearer")
			scimErr(w, 401, "", "unauthenticated")
			return
		}
		id, err := store.New(m.svc.DB).ScimTokenTouch(r.Context(), auth.HashToken(strings.TrimSpace(tok)))
		if err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			scimErr(w, 401, "", "unauthenticated")
			return
		}
		if ok, _, err := m.svc.Hit(r.Context(), "scim", id.String(), 300, time.Minute); err != nil || !ok {
			w.Header().Set("Retry-After", "60")
			scimErr(w, 429, "", "rate_limited")
			return
		}
		ctx := actorctx.With(r.Context(), module.Actor{SubjectType: "scim", ID: id, IP: m.svc.ClientIP(r)})
		middleware.SetLogActor(ctx, "scim", id) // OPS-02: SCIM bypasses auth.Middleware
		next(w, r.WithContext(context.WithValue(ctx, scimKey{}, scimCtx{id})))
	}
}

type scimUserIn struct {
	UserName    string `json:"userName"`
	ExternalID  string `json:"externalId"`
	DisplayName string `json:"displayName"`
	Active      *bool  `json:"active"`
	Name        struct {
		Formatted  string `json:"formatted"`
		GivenName  string `json:"givenName"`
		FamilyName string `json:"familyName"`
	} `json:"name"`
	Emails []struct {
		Value   string `json:"value"`
		Primary bool   `json:"primary"`
	} `json:"emails"`
}

func (u scimUserIn) email() string {
	e := u.UserName
	for _, x := range u.Emails {
		if x.Primary || e == "" {
			e = x.Value
		}
	}
	return strings.ToLower(strings.TrimSpace(e))
}

func (u scimUserIn) name() string {
	n := firstNon(u.DisplayName, u.Name.Formatted, strings.TrimSpace(u.Name.GivenName+" "+u.Name.FamilyName))
	return strings.TrimSpace(n)
}

func firstNon(a ...string) string {
	for _, s := range a {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func userRes(id uuid.UUID, email, name, status string, created, updated time.Time) map[string]any {
	return map[string]any{"schemas": []string{scimUser}, "id": id, "userName": email, "displayName": name, "name": map[string]any{"formatted": name},
		"emails": []map[string]any{{"value": email, "primary": true}}, "active": status == "active",
		"meta": map[string]any{"resourceType": "User", "created": created, "lastModified": updated}}
}

func (m *Module) scimGetUserRes(ctx context.Context, id uuid.UUID) (map[string]any, error) {
	u, err := store.New(m.svc.DB).ScimUserGet(ctx, id)
	if err != nil {
		return nil, err
	}
	return userRes(id, u.Email, u.Name, u.Status, u.CreatedAt, u.UpdatedAt), nil
}

func (m *Module) scimListUsers(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	start, count := scimPage(q)
	var email *string
	if f := strings.TrimSpace(q.Get("filter")); f != "" { // supports: userName eq "x"
		parts := strings.SplitN(f, " ", 3)
		if len(parts) != 3 || !strings.EqualFold(parts[1], "eq") || (parts[0] != "userName" && parts[0] != "emails.value") {
			scimErr(w, 400, "invalidFilter", "Only userName eq is supported")
			return
		}
		v := strings.ToLower(strings.Trim(parts[2], `"`))
		email = &v
	}
	qs := store.New(db.CustomPlans(m.svc.DB)) // catch-all filter: custom plans (G6)
	total, err := qs.ScimUsersCount(r.Context(), email)
	if err != nil {
		scimErr(w, 500, "", "internal")
		return
	}
	rows, err := qs.ScimUsersList(r.Context(), store.ScimUsersListParams{Email: email, RowLimit: int32(count), RowOffset: int32(start - 1)})
	if err != nil {
		scimErr(w, 500, "", "internal")
		return
	}
	res := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		res = append(res, userRes(x.ID, x.Email, x.Name, x.Status, x.CreatedAt, x.UpdatedAt))
	}
	scimJSON(w, 200, map[string]any{"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"}, "totalResults": total, "startIndex": start, "itemsPerPage": len(res), "Resources": res})
}

func (m *Module) scimGetUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		scimErr(w, 404, "", "not found")
		return
	}
	res, err := m.scimGetUserRes(r.Context(), id)
	if err != nil {
		scimErr(w, 404, "", "not found")
		return
	}
	scimJSON(w, 200, res)
}

func readBody(r *http.Request, v any) bool {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v) == nil
}

func (m *Module) scimCreateUser(w http.ResponseWriter, r *http.Request) {
	var in scimUserIn
	if !readBody(r, &in) {
		scimErr(w, 400, "invalidSyntax", "Invalid JSON")
		return
	}
	email, ok := validate.NormalizeEmail(in.email())
	if !ok {
		scimErr(w, 400, "invalidValue", "userName must be an email")
		return
	}
	if len(m.cfg.AllowedDomains) > 0 && !m.cfg.domainAllowed(email) {
		scimErr(w, 400, "invalidValue", "Email domain is not allowed")
		return
	}
	status := "active"
	if in.Active != nil && !*in.Active {
		status = "disabled"
	}
	name := firstNon(in.name(), email)
	var id uuid.UUID
	err := m.svc.Do(r.Context(), func(tx pgx.Tx) error {
		var e error
		if id, e = store.New(tx).ScimUserInsert(r.Context(), store.ScimUserInsertParams{Email: email, Name: name, Status: status}); e != nil {
			return e
		}
		return m.svc.Auditf(r.Context(), tx, "scim.user_created", "user", id, map[string]any{"email_domain": email[strings.Index(email, "@")+1:]})
	})
	if db.IsNoRows(err) {
		scimErr(w, 409, "uniqueness", "userName already exists")
		return
	}
	if err != nil {
		scimErr(w, 500, "", "internal")
		return
	}
	res, err := m.scimGetUserRes(r.Context(), id)
	if err != nil {
		m.scimUserErr(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/scim/v2/Users/"+id.String())
	scimJSON(w, 201, res)
}

// applyUser updates fields and handles (de)activation in one tx.
func (m *Module) applyUser(ctx context.Context, id uuid.UUID, name *string, email *string, active *bool) error {
	return m.svc.Do(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		cur, err := q.ScimUserStatusForUpdate(ctx, id)
		if err != nil {
			return err
		}
		st := cur.Status
		// EXT M4: anonymized accounts are gone for SCIM; local accounts (not provisioned by SCIM and not linked to
		// the IdP) are not the IdP's to lock or rename; name/email are SCIM-owned only on SCIM-provisioned users.
		if cur.Anonymized {
			return pgx.ErrNoRows
		}
		if !cur.ScimManaged && !cur.IdpLinked {
			return &scimFail{403, "mutability", "SCIM only manages accounts it provisioned or linked to the IdP"}
		}
		changesEmail := email != nil && *email != "" && !strings.EqualFold(*email, cur.Email)
		changesName := name != nil && strings.TrimSpace(*name) != "" && strings.TrimSpace(*name) != cur.Name
		if !cur.ScimManaged && (changesEmail || changesName) {
			return &scimFail{403, "mutability", "SCIM may change name and email only on accounts it provisioned"}
		}
		// Decision 2026-12-12: an account created locally and only later linked to the IdP stays owned by local
		// admins: SCIM may not disable/reactivate it (which would also strip its bindings and memberships).
		changesActive := active != nil && (*active == (st == "disabled"))
		if !cur.ScimManaged && changesActive {
			return &scimFail{403, "mutability", "SCIM cannot lock or unlock a locally created account"}
		}
		// SEC-REV H4: SCIM never touches super admins (this also protects the last one).
		if sup, e := q.ScimUserIsSuper(ctx, id); e != nil {
			return e
		} else if sup {
			return &scimFail{403, "mutability", "SCIM cannot modify a super admin account"}
		}
		if name != nil && strings.TrimSpace(*name) != "" {
			if err := q.ScimUserSetName(ctx, store.ScimUserSetNameParams{ID: id, Name: strings.TrimSpace(*name)}); err != nil {
				return err
			}
		}
		if email != nil && *email != "" {
			normEmail, ok := validate.NormalizeEmail(*email)
			if !ok {
				return &scimFail{400, "invalidValue", "userName must be an email"}
			}
			if len(m.cfg.AllowedDomains) > 0 && !m.cfg.domainAllowed(normEmail) {
				return &scimFail{400, "invalidValue", "Email domain is not allowed"}
			}
			if err := q.ScimUserSetEmail(ctx, store.ScimUserSetEmailParams{ID: id, Email: normEmail}); err != nil {
				return err
			}
		}
		if active != nil {
			switch {
			case !*active && st != "disabled":
				if err := q.ScimUserSetStatus(ctx, store.ScimUserSetStatusParams{ID: id, Status: "disabled"}); err != nil {
					return err
				}
				if _, err := m.svc.RevokeUserSessions(ctx, tx, id, nil); err != nil {
					return err
				}
				if err := m.svc.RevokeOwnerTokens(ctx, tx, auth.OwnerUser, id); err != nil {
					return err
				}
				if err := m.svc.VoidOneTimeTokens(ctx, tx, id); err != nil {
					return err
				}
				// IAM-03: disabling strips bindings and group memberships (audited one by one).
				if err := m.stripAccess(ctx, tx, id, "scim_deactivated"); err != nil {
					return err
				}
				return m.svc.Auditf(ctx, tx, "scim.user_deactivated", "user", id, nil)
			case *active && st == "disabled":
				// IAM-03: reactivation leaves no permissions (also cleans accounts disabled before this rule).
				if err := m.stripAccess(ctx, tx, id, "scim_reactivated"); err != nil {
					return err
				}
				if err := q.ScimUserSetStatus(ctx, store.ScimUserSetStatusParams{ID: id, Status: "active"}); err != nil {
					return err
				}
			}
		}
		return m.svc.Auditf(ctx, tx, "scim.user_updated", "user", id, nil)
	})
}

// stripAccess deletes a user's role bindings and group memberships, auditing each (IAM-03).
func (m *Module) stripAccess(ctx context.Context, tx pgx.Tx, id uuid.UUID, cause string) error {
	q := store.New(tx)
	// A failed check must not read as "no tables": that would skip removing the access.
	if ok, err := q.HasGroupTables(ctx); err != nil {
		return err
	} else if !ok { // iam/rbac tables not migrated (partial test schemas)
		return nil
	}
	bs, err := q.ScimUserBindingsDelete(ctx, id)
	if err != nil {
		return err
	}
	for _, b := range bs {
		if err := m.svc.Auditf(ctx, tx, "role_binding.deleted", "role_binding", b.ID, map[string]any{"user_id": id, "role_id": b.RoleID, "cause": cause}); err != nil {
			return err
		}
	}
	ms, err := q.ScimUserMembershipsDelete(ctx, id)
	if err != nil {
		return err
	}
	for _, g := range ms {
		if err := m.svc.Auditf(ctx, tx, "group.member_removed", "group", g.GroupID, map[string]any{"user_id": id, "source": g.Source, "cause": cause}); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) scimReplaceUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	var in scimUserIn
	if err != nil {
		scimErr(w, 404, "", "not found")
		return
	}
	if !readBody(r, &in) {
		scimErr(w, 400, "invalidSyntax", "Invalid JSON")
		return
	}
	n, e := in.name(), in.email()
	if err := m.applyUser(r.Context(), id, &n, &e, in.Active); err != nil {
		m.scimUserErr(w, err)
		return
	}
	res, err := m.scimGetUserRes(r.Context(), id)
	if err != nil {
		m.scimUserErr(w, err)
		return
	}
	scimJSON(w, 200, res)
}

func (m *Module) scimUserErr(w http.ResponseWriter, err error) {
	var sf *scimFail
	if errors.As(err, &sf) {
		scimErr(w, sf.status, sf.typ, sf.msg)
		return
	}
	if db.IsNoRows(err) {
		scimErr(w, 404, "", "not found")
		return
	}
	if db.IsUniqueViolation(err) {
		scimErr(w, 409, "uniqueness", "userName already exists")
		return
	}
	scimErr(w, 500, "", "internal")
}

type patchOp struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
}

func (m *Module) scimPatchUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		scimErr(w, 404, "", "not found")
		return
	}
	var body struct {
		Ops []patchOp `json:"Operations"`
	}
	if !readBody(r, &body) {
		scimErr(w, 400, "invalidSyntax", "Invalid JSON")
		return
	}
	var name, email *string
	var active *bool
	setBool := func(raw json.RawMessage) {
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			active = &b
			return
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			b = strings.EqualFold(s, "true")
			active = &b
		}
	}
	for _, op := range body.Ops {
		if !strings.EqualFold(op.Op, "replace") && !strings.EqualFold(op.Op, "add") {
			continue
		}
		switch op.Path {
		case "active":
			setBool(op.Value)
		case "displayName", "name.formatted":
			var s string
			if err := json.Unmarshal(op.Value, &s); err != nil {
				s = "" // a non-string is "", which applyUser treats as unchanged
			}
			name = &s
		case "userName":
			var s string
			if err := json.Unmarshal(op.Value, &s); err != nil {
				s = "" // a non-string is "", which applyUser treats as unchanged
			}
			s = strings.ToLower(strings.TrimSpace(s))
			email = &s
		case "":
			var in scimUserIn
			if json.Unmarshal(op.Value, &in) == nil {
				if in.Active != nil {
					active = in.Active
				}
				if n := in.name(); n != "" {
					name = &n
				}
				if e := in.email(); e != "" {
					email = &e
				}
			}
		}
	}
	if err := m.applyUser(r.Context(), id, name, email, active); err != nil {
		m.scimUserErr(w, err)
		return
	}
	res, err := m.scimGetUserRes(r.Context(), id)
	if err != nil {
		m.scimUserErr(w, err)
		return
	}
	scimJSON(w, 200, res)
}

func (m *Module) scimDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		scimErr(w, 404, "", "not found")
		return
	}
	f := false
	if err := m.applyUser(r.Context(), id, nil, nil, &f); err != nil {
		m.scimUserErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- Groups (SSO-10): full CRUD on core.groups; SCIM manages only members with source 'scim' ----

const scimGroup = "urn:ietf:params:scim:schemas:core:2.0:Group"

// scimFail carries a SCIM error out of a transaction.
type scimFail struct {
	status   int
	typ, msg string
}

func (e *scimFail) Error() string { return e.msg }

func (m *Module) groupsAvailable(ctx context.Context) bool {
	ok, err := store.New(m.svc.DB).HasGroupTables(ctx)
	if err != nil {
		logx.FromContext(ctx).Error("scim: cannot check the group tables", "err", err)
		return false
	}
	return ok
}

func (m *Module) groupErr(w http.ResponseWriter, err error) {
	var sf *scimFail
	switch {
	case errors.As(err, &sf):
		scimErr(w, sf.status, sf.typ, sf.msg)
	case db.IsNoRows(err):
		scimErr(w, 404, "", "not found")
	default:
		scimErr(w, 500, "", "internal")
	}
}

func groupRes(ctx context.Context, db store.DBTX, id uuid.UUID) (map[string]any, error) {
	q := store.New(db)
	g, err := q.ScimGroupGet(ctx, id)
	if err != nil {
		return nil, err
	}
	ids, err := q.ScimGroupMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	members := make([]map[string]any, 0, len(ids))
	for _, u := range ids {
		members = append(members, map[string]any{"value": u, "$ref": "/api/v1/scim/v2/Users/" + u.String(), "type": "User"})
	}
	return map[string]any{"schemas": []string{scimGroup}, "id": id, "displayName": g.Name, "members": members,
		"meta": map[string]any{"resourceType": "Group", "created": g.CreatedAt, "lastModified": g.UpdatedAt, "location": "/api/v1/scim/v2/Groups/" + id.String()}}, nil
}

type scimMember struct {
	Value uuid.UUID `json:"value"`
}

type scimGroupIn struct {
	DisplayName string       `json:"displayName"`
	Members     []scimMember `json:"members"`
}

func validGroupName(n string) bool { n = strings.TrimSpace(n); return n != "" && len(n) <= 200 }

func (m *Module) scimListGroups(w http.ResponseWriter, r *http.Request) {
	if !m.groupsAvailable(r.Context()) {
		scimErr(w, 501, "", "Groups are not available")
		return
	}
	q := r.URL.Query()
	start, count := scimPage(q)
	var name *string
	if f := strings.TrimSpace(q.Get("filter")); f != "" { // supports: displayName eq "x"
		parts := strings.SplitN(f, " ", 3)
		if len(parts) != 3 || !strings.EqualFold(parts[1], "eq") || parts[0] != "displayName" {
			scimErr(w, 400, "invalidFilter", "Only displayName eq is supported")
			return
		}
		v := strings.Trim(parts[2], `"`)
		name = &v
	}
	ctx := r.Context()
	qs := store.New(db.CustomPlans(m.svc.DB)) // catch-all filter: custom plans (G6)
	total, err := qs.ScimGroupsCount(ctx, name)
	if err != nil {
		scimErr(w, 500, "", "internal")
		return
	}
	ids, err := qs.ScimGroupIDs(ctx, store.ScimGroupIDsParams{Name: name, RowLimit: int32(count), RowOffset: int32(start - 1)})
	if err != nil {
		scimErr(w, 500, "", "internal")
		return
	}
	res := []map[string]any{}
	for _, id := range ids {
		if g, err := groupRes(ctx, m.svc.DB, id); err == nil {
			res = append(res, g)
		}
	}
	scimJSON(w, 200, map[string]any{"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:ListResponse"}, "totalResults": total, "startIndex": start, "itemsPerPage": len(res), "Resources": res})
}

func (m *Module) scimGetGroup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !m.groupsAvailable(r.Context()) {
		scimErr(w, 404, "", "not found")
		return
	}
	g, err := groupRes(r.Context(), m.svc.DB, id)
	if err != nil {
		scimErr(w, 404, "", "not found")
		return
	}
	scimJSON(w, 200, g)
}

// addMembers adds SCIM members to a group. EXT2 R2-S4: the same rule as iam checkGroupGrantable, with the SCIM token
// as the caller holding exactly sso.scim_grantable_permissions system-wide: every active binding of the group must
// stay within that set (super_admin never), and each member must be an account SCIM may manage.
func (m *Module) addMembers(ctx context.Context, tx pgx.Tx, gid uuid.UUID, mem []scimMember) error {
	q := store.New(tx)
	if len(mem) > 0 {
		if has, err := q.HasRoleTables(ctx); err != nil {
			return err
		} else if has {
			grants, err := q.MappingGroupBindingGrants(ctx, store.MappingGroupBindingGrantsParams{GroupID: gid, Now: time.Now()})
			if err != nil {
				return err
			}
			for _, g := range grants {
				if g.RoleCode != nil && *g.RoleCode == "super_admin" {
					return &scimFail{403, "mutability", "Group holds a privileged role; SCIM cannot add members"}
				}
				for _, p := range g.Permissions {
					if !slices.Contains(m.cfg.SCIMGrantable, p) {
						return &scimFail{403, "mutability", "Group holds a permission outside sso.scim_grantable_permissions (" + p + "); SCIM cannot add members"}
					}
				}
			}
		}
	}
	for _, x := range mem {
		el, err := q.ScimMemberEligibility(ctx, x.Value)
		if db.IsNoRows(err) || (err == nil && el.Anonymized) {
			return &scimFail{400, "invalidValue", "Member not found: " + x.Value.String()}
		}
		if err != nil {
			return err
		}
		if el.IsSuperAdmin {
			return &scimFail{403, "mutability", "SCIM cannot modify a super admin account"}
		}
		if !el.ScimManaged && !el.IdpLinked {
			return &scimFail{403, "mutability", "SCIM only adds accounts it provisioned or linked to the IdP"}
		}
		if _, err := q.ScimGroupMemberAdd(ctx, store.ScimGroupMemberAddParams{GroupID: gid, UserID: x.Value}); err != nil {
			return err
		}
	}
	return nil
}

// trackMembers runs fn and ends the sessions of the members it added to or removed from an admin group (AUTH-13). It
// compares the membership before and after: an IdP that re-sends the same list must not sign everybody out.
func (m *Module) trackMembers(ctx context.Context, tx pgx.Tx, id uuid.UUID, fn func() error) error {
	q := store.New(tx)
	now := time.Now()
	before, err := q.ScimGroupMemberIDs(ctx, store.ScimGroupMemberIDsParams{GroupID: id, Now: now})
	if err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	if has, err := q.HasRoleTables(ctx); err != nil || !has {
		return err
	}
	after, err := q.ScimGroupMemberIDs(ctx, store.ScimGroupMemberIDsParams{GroupID: id, Now: now})
	if err != nil {
		return err
	}
	was := make(map[uuid.UUID]bool, len(before))
	for _, u := range before {
		was[u] = true
	}
	var changed []uuid.UUID
	for _, u := range after {
		if !was[u] {
			changed = append(changed, u)
		}
		delete(was, u)
	}
	for u := range was {
		changed = append(changed, u)
	}
	return rbac.RevokeSessionsOnGroupChange(ctx, tx, now, changed, id)
}

func touchGroup(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return store.New(tx).ScimGroupTouch(ctx, id)
}

func (m *Module) scimCreateGroup(w http.ResponseWriter, r *http.Request) {
	if !m.groupsAvailable(r.Context()) {
		scimErr(w, 501, "", "Groups are not available")
		return
	}
	var in scimGroupIn
	if !readBody(r, &in) {
		scimErr(w, 400, "invalidSyntax", "Invalid JSON")
		return
	}
	if !validGroupName(in.DisplayName) {
		scimErr(w, 400, "invalidValue", "displayName is required (at most 200 characters)")
		return
	}
	ctx := r.Context()
	id := newID()
	err := m.svc.Do(ctx, func(tx pgx.Tx) error {
		if e := store.New(tx).ScimGroupInsert(ctx, store.ScimGroupInsertParams{ID: id, Name: strings.TrimSpace(in.DisplayName)}); e != nil {
			if db.IsUniqueViolation(e) {
				return &scimFail{409, "uniqueness", "displayName already exists"}
			}
			return e
		}
		if e := m.addMembers(ctx, tx, id, in.Members); e != nil {
			return e
		}
		return m.svc.Auditf(ctx, tx, "scim.group_created", "group", id, map[string]any{"name": strings.TrimSpace(in.DisplayName), "members": len(in.Members)})
	})
	if err != nil {
		m.groupErr(w, err)
		return
	}
	g, err := groupRes(ctx, m.svc.DB, id)
	if err != nil {
		m.groupErr(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/scim/v2/Groups/"+id.String())
	scimJSON(w, 201, g)
}

func (m *Module) scimReplaceGroup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !m.groupsAvailable(r.Context()) {
		scimErr(w, 404, "", "not found")
		return
	}
	var in scimGroupIn
	if !readBody(r, &in) {
		scimErr(w, 400, "invalidSyntax", "Invalid JSON")
		return
	}
	if !validGroupName(in.DisplayName) {
		scimErr(w, 400, "invalidValue", "displayName is required (at most 200 characters)")
		return
	}
	ctx := r.Context()
	err = m.svc.Do(ctx, func(tx pgx.Tx) error {
		if e := lockGroup(ctx, tx, id); e != nil {
			return e
		}
		if e := renameGroup(ctx, tx, id, in.DisplayName); e != nil {
			return e
		}
		if e := m.trackMembers(ctx, tx, id, func() error {
			if e := store.New(tx).ScimGroupMembersClear(ctx, id); e != nil {
				return e
			}
			return m.addMembers(ctx, tx, id, in.Members)
		}); e != nil {
			return e
		}
		if e := touchGroup(ctx, tx, id); e != nil {
			return e
		}
		return m.svc.Auditf(ctx, tx, "scim.group_updated", "group", id, map[string]any{"op": "replace"})
	})
	if err != nil {
		m.groupErr(w, err)
		return
	}
	g, err := groupRes(ctx, m.svc.DB, id)
	if err != nil {
		m.groupErr(w, err)
		return
	}
	scimJSON(w, 200, g)
}

func lockGroup(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := store.New(tx).ScimGroupLock(ctx, id)
	return err
}

// renameGroup renames a group SCIM created. A group made by a local admin keeps its name (EXTERNAL-7 #9): admins bind
// roles by that name. Sending the current name is fine, IdPs do on every PUT.
func renameGroup(ctx context.Context, tx pgx.Tx, id uuid.UUID, name string) error {
	if !validGroupName(name) {
		return &scimFail{400, "invalidValue", "Invalid displayName"}
	}
	g, e := store.New(tx).ScimGroupLock(ctx, id)
	if e != nil {
		return e
	}
	if strings.TrimSpace(name) == g.Name {
		return nil
	}
	if g.Source != "scim" {
		return &scimFail{403, "mutability", "SCIM may rename only groups it created"}
	}
	if e := store.New(tx).ScimGroupRename(ctx, store.ScimGroupRenameParams{ID: id, Name: strings.TrimSpace(name)}); e != nil {
		if db.IsUniqueViolation(e) {
			return &scimFail{409, "uniqueness", "displayName already exists"}
		}
		return e
	}
	return nil
}

func (m *Module) scimDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !m.groupsAvailable(r.Context()) {
		scimErr(w, 404, "", "not found")
		return
	}
	ctx := r.Context()
	err = m.svc.Do(ctx, func(tx pgx.Tx) error {
		q := store.New(tx)
		g, e := q.ScimGroupLock(ctx, id)
		if e != nil {
			return e
		}
		if g.Source != "scim" {
			return &scimFail{403, "mutability", "SCIM may delete only groups it created"}
		}
		n, e := q.ScimGroupBindingCount(ctx, id)
		if e != nil {
			return e
		}
		if n > 0 { // same rule as DELETE /groups/{id} (in_use)
			return &scimFail{409, "mutability", "Group has role bindings; remove them before deleting"}
		}
		if e := q.ScimGroupDelete(ctx, id); e != nil {
			return e
		}
		return m.svc.Auditf(ctx, tx, "scim.group_deleted", "group", id, map[string]any{"name": g.Name})
	})
	if err != nil {
		m.groupErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *Module) scimPatchGroup(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || !m.groupsAvailable(r.Context()) {
		scimErr(w, 404, "", "not found")
		return
	}
	var body struct {
		Ops []patchOp `json:"Operations"`
	}
	if !readBody(r, &body) || len(body.Ops) == 0 {
		scimErr(w, 400, "invalidSyntax", "Invalid JSON")
		return
	}
	ctx := r.Context()
	err = m.svc.Do(ctx, func(tx pgx.Tx) error {
		if e := lockGroup(ctx, tx, id); e != nil {
			return e
		}
		if e := m.trackMembers(ctx, tx, id, func() error {
			for _, op := range body.Ops {
				kind := strings.ToLower(op.Op)
				if kind != "add" && kind != "replace" && kind != "remove" {
					return &scimFail{400, "invalidValue", "Invalid op: " + op.Op}
				}
				path := strings.TrimSpace(op.Path)
				switch {
				case strings.EqualFold(path, "displayName"):
					if kind == "remove" {
						return &scimFail{400, "mutability", "displayName cannot be removed"}
					}
					var s string
					if json.Unmarshal(op.Value, &s) != nil {
						return &scimFail{400, "invalidValue", "displayName must be a string"}
					}
					if e := renameGroup(ctx, tx, id, s); e != nil {
						return e
					}
				case path == "" && kind != "remove": // value is an object {displayName, members}
					var in scimGroupIn
					if json.Unmarshal(op.Value, &in) != nil {
						return &scimFail{400, "invalidValue", "Invalid value"}
					}
					if in.DisplayName != "" {
						if e := renameGroup(ctx, tx, id, in.DisplayName); e != nil {
							return e
						}
					}
					if in.Members != nil {
						if kind == "replace" {
							if e := store.New(tx).ScimGroupMembersClear(ctx, id); e != nil {
								return e
							}
						}
						if e := m.addMembers(ctx, tx, id, in.Members); e != nil {
							return e
						}
					}
				case strings.HasPrefix(strings.ToLower(path), "members"):
					if e := m.patchMembers(ctx, tx, id, kind, path, op.Value); e != nil {
						return e
					}
				default:
					return &scimFail{400, "invalidPath", "Unsupported path: " + op.Path}
				}
			}
			return nil
		}); e != nil {
			return e
		}
		if e := touchGroup(ctx, tx, id); e != nil {
			return e
		}
		return m.svc.Auditf(ctx, tx, "scim.group_updated", "group", id, map[string]any{"ops": len(body.Ops)})
	})
	if err != nil {
		m.groupErr(w, err)
		return
	}
	g, err := groupRes(ctx, m.svc.DB, id)
	if err != nil {
		scimErr(w, 404, "", "not found")
		return
	}
	scimJSON(w, 200, g)
}

func (m *Module) patchMembers(ctx context.Context, tx pgx.Tx, id uuid.UUID, kind, path string, val json.RawMessage) error {
	var mem []scimMember
	switch kind {
	case "add", "replace":
		if err := json.Unmarshal(val, &mem); err != nil {
			var one scimMember
			if json.Unmarshal(val, &one) != nil {
				return &scimFail{400, "invalidValue", "Invalid members"}
			}
			mem = []scimMember{one}
		}
		if kind == "replace" {
			if e := store.New(tx).ScimGroupMembersClear(ctx, id); e != nil {
				return e
			}
		}
		return m.addMembers(ctx, tx, id, mem)
	default: // remove
		if i := strings.Index(path, `"`); i >= 0 { // members[value eq "<id>"]
			u, e := uuid.Parse(strings.Trim(path[i:], `"]`))
			if e != nil {
				return &scimFail{400, "invalidFilter", "Invalid members filter"}
			}
			mem = []scimMember{{u}}
		} else if len(val) == 0 { // remove all scim members
			return store.New(tx).ScimGroupMembersClear(ctx, id)
		} else if json.Unmarshal(val, &mem) != nil {
			return &scimFail{400, "invalidValue", "Invalid members"}
		}
		for _, x := range mem {
			if e := store.New(tx).ScimGroupMemberRemove(ctx, store.ScimGroupMemberRemoveParams{GroupID: id, UserID: x.Value}); e != nil {
				return e
			}
		}
		return nil
	}
}

func (m *Module) scimSPC(w http.ResponseWriter, r *http.Request) {
	scimJSON(w, 200, map[string]any{"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"},
		"patch": map[string]any{"supported": true}, "bulk": map[string]any{"supported": false}, "filter": map[string]any{"supported": true, "maxResults": 200},
		"changePassword": map[string]any{"supported": false}, "sort": map[string]any{"supported": false}, "etag": map[string]any{"supported": false},
		"authenticationSchemes": []map[string]any{{"type": "oauthbearertoken", "name": "Bearer token", "description": "SCIM token"}}})
}

func (m *Module) scimResourceTypes(w http.ResponseWriter, r *http.Request) {
	scimJSON(w, 200, []map[string]any{
		{"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ResourceType"}, "id": "User", "name": "User", "endpoint": "/Users", "schema": scimUser},
		{"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:ResourceType"}, "id": "Group", "name": "Group", "endpoint": "/Groups", "schema": "urn:ietf:params:scim:schemas:core:2.0:Group"}})
}

func (m *Module) scimSchemas(w http.ResponseWriter, r *http.Request) {
	scimJSON(w, 200, []map[string]any{{"id": scimUser, "name": "User"}, {"id": "urn:ietf:params:scim:schemas:core:2.0:Group", "name": "Group"}})
}

func newID() uuid.UUID {
	if id, err := uuid.NewV7(); err == nil {
		return id
	}
	return uuid.New()
}

// scimPage reads startIndex (1-based, clamped to int32 for the OFFSET) and count (default 100, max 200).
func scimPage(q url.Values) (start, count int) {
	start, err := strconv.Atoi(q.Get("startIndex"))
	if err != nil {
		start = 1
	}
	start = min(max(start, 1), math.MaxInt32)
	count, err = strconv.Atoi(q.Get("count"))
	if err != nil || count < 0 || count > 200 {
		count = 100
	}
	return start, count
}
