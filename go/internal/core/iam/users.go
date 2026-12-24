package iam

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/platform/validate"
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

type inviteScopeInput struct {
	Module string    `json:"module"`
	Type   string    `json:"type"`
	Kind   string    `json:"kind"`
	ID     uuid.UUID `json:"id"`
}

func (si *inviteScopeInput) toRef() *module.ScopeRef {
	if si == nil {
		return nil
	}
	k := si.Type
	if k == "" {
		k = si.Kind
	}
	return &module.ScopeRef{Module: si.Module, Kind: k, ID: si.ID}
}

type inviteBindingInput struct {
	RoleID    uuid.UUID         `json:"role_id"`
	Scope     *inviteScopeInput `json:"scope"`
	ExpiresAt *time.Time        `json:"expires_at"`
}

type inviteUserInput struct {
	Email        string               `json:"email"`
	Name         string               `json:"name"`
	Locale       string               `json:"locale"`
	GroupIDs     []uuid.UUID          `json:"group_ids"`
	RoleBindings []inviteBindingInput `json:"role_bindings"`
}

// inviteLookup holds what validateInviteInput needs for a whole invitation (POST /users) or batch (:batchInvite),
// fetched in two queries instead of GroupExists/GetRoleInviteInfo per row (EXT4 #7a), plus per-request memos of the
// Authz checks and grant caps, which give the same answer for every row.
type inviteLookup struct {
	actor    module.Actor
	hasActor bool
	groups   map[uuid.UUID][]groupGrant // present key = group exists
	roles    map[uuid.UUID]store.GetRolesInviteInfoRow
	memo     map[string]error
	caps     map[string]*time.Time
}

func (s *Service) newInviteLookup(ctx context.Context, items []inviteUserInput) (*inviteLookup, error) {
	lk := &inviteLookup{groups: map[uuid.UUID][]groupGrant{}, roles: map[uuid.UUID]store.GetRolesInviteInfoRow{},
		memo: map[string]error{}, caps: map[string]*time.Time{}}
	lk.actor, lk.hasActor = module.ActorFrom(ctx)
	var gids, rids []uuid.UUID
	for _, in := range items {
		gids = append(gids, in.GroupIDs...)
		for _, rb := range in.RoleBindings {
			if rb.RoleID != uuid.Nil {
				rids = append(rids, rb.RoleID)
			}
		}
	}
	q := store.New(s.DB)
	if len(gids) > 0 {
		rows, err := q.GroupsInviteInfo(ctx, store.GroupsInviteInfoParams{GroupIds: gids, Now: s.now()})
		if err != nil {
			return nil, err
		}
		for _, g := range rows {
			if !g.HasBinding {
				lk.groups[g.GroupID] = nil // exists, no bindings
				continue
			}
			lk.groups[g.GroupID] = append(lk.groups[g.GroupID], newGroupGrant(g.ScopeModule, g.ScopeKind, g.ScopeID, g.RoleCode, g.Permissions))
		}
	}
	if len(rids) > 0 {
		rows, err := q.GetRolesInviteInfo(ctx, rids)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			lk.roles[r.ID] = r
		}
	}
	return lk, nil
}

func (s *Service) validateInviteInput(ctx context.Context, lk *inviteLookup, prefix string, in *inviteUserInput) ([]apierr.FieldError, error) {
	var fe []apierr.FieldError
	var emailOK bool
	in.Email, emailOK = validate.NormalizeEmail(in.Email)
	in.Name = strings.TrimSpace(in.Name)
	if !emailOK {
		fe = append(fe, apierr.Field(prefix+"/email", "invalid_format", "Invalid email"))
	}
	if in.Name == "" || len([]rune(in.Name)) > 200 {
		fe = append(fe, apierr.Field(prefix+"/name", "invalid_format", "Name must be 1-200 characters"))
	}
	if in.Locale == "" {
		in.Locale = "vi"
	} else if in.Locale != "vi" && in.Locale != "en" {
		fe = append(fe, apierr.Field(prefix+"/locale", "not_in_enum", "Only vi and en are supported"))
	}
	if lk.hasActor { // H3: group_ids hand over the groups' roles
		if err := s.checkInviteGroups(ctx, lk, in.GroupIDs); err != nil {
			return nil, err
		}
	}
	for i, gid := range in.GroupIDs {
		grants, exists := lk.groups[gid]
		if !exists {
			fe = append(fe, apierr.Field(prefix+"/group_ids/"+itoa(i), "not_found_reference", "Group not found"))
			continue
		}
		// EXT4 #2: an invitation membership is permanent, so it may not outlive the caller's grant of the group's roles.
		for _, g := range grants {
			cf, err := s.termCapField(ctx, lk.caps, g.perms, g.scope, nil, prefix+"/group_ids/"+itoa(i))
			if err != nil {
				return nil, err
			}
			if cf != nil {
				fe = append(fe, *cf)
				break
			}
		}
	}
	c := authzChecker{authz: s.Authz, memo: lk.memo}
	for i, rb := range in.RoleBindings {
		sc := rb.Scope.toRef()
		if rb.RoleID == uuid.Nil {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/role_id", "required", "role_id is required"))
			continue
		}
		info, ok := lk.roles[rb.RoleID]
		if !ok {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/role_id", "not_found_reference", "Role not found"))
			continue
		}
		roleCode, perms, hasGlobalOnly := info.Code, info.Permissions, info.HasGlobalOnly
		if roleCode == rbac.RoleSuperAdmin {
			if sc != nil {
				fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/scope", "not_allowed_type", "Super admin can only be bound system-wide"))
			}
			if rb.ExpiresAt != nil {
				fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/expires_at", "not_allowed_type", "Super admin bindings cannot expire"))
			}
			if lk.actor.SubjectType != "user" || !lk.actor.Super { // as POST /role-bindings (EXTERNAL-7 #9)
				return nil, apierr.RoleRequired("super_admin")
			}
			if err := s.auth().RequireElevated(ctx); err != nil {
				return nil, err
			}
		}
		if sc != nil && hasGlobalOnly {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/scope", "not_allowed_type", "Role contains global-only permissions"))
		}
		if rb.ExpiresAt != nil && !rb.ExpiresAt.After(s.now()) {
			fe = append(fe, apierr.Field(prefix+"/role_bindings/"+itoa(i)+"/expires_at", "out_of_range", "Expiry must be in the future"))
		}
		if s.Authz != nil {
			if err := c.check(ctx, "member:manage", sc); err != nil {
				return nil, apierr.PermissionDenied("member:manage")
			}
			for _, p := range perms {
				if err := c.check(ctx, p, sc); err != nil {
					return nil, apierr.PermissionDenied(p)
				}
			}
			// EXT4 #2: the invited binding (permanent: the spec has no expires_at here) may not outlive the caller's own
			// grant, as POST /role-bindings.
			cf, err := s.termCapField(ctx, lk.caps, perms, sc, rb.ExpiresAt, prefix+"/role_bindings/"+itoa(i))
			if err != nil {
				return nil, err
			}
			if cf != nil {
				fe = append(fe, *cf)
			}
		}
	}
	return fe, nil
}

func (s *Service) insertInvitedUserTx(ctx context.Context, tx pgx.Tx, actor module.Actor, in inviteUserInput) (uuid.UUID, string, error) {
	uid := newID()
	q := store.New(tx)
	isSuper := false
	for _, rb := range in.RoleBindings {
		code, err := q.GetRoleCode(ctx, rb.RoleID)
		if err != nil && !db.IsNoRows(err) { // an unknown role is refused by the binding's foreign key
			return uuid.Nil, "", err
		}
		if code == rbac.RoleSuperAdmin {
			isSuper = true
		}
	}
	if err := q.InsertInvitedUser(ctx, store.InsertInvitedUserParams{ID: uid, Email: in.Email, Name: in.Name, Locale: in.Locale, IsSuperAdmin: isSuper}); err != nil {
		if db.IsUniqueViolation(err) {
			// EXT W6: tx is aborted after 23505; look the conflicting row up on the pool.
			if cid, e := store.New(s.DB).UserIDByEmail(ctx, in.Email); e == nil && cid != uuid.Nil {
				return uuid.Nil, "", apierr.AlreadyExists(cid.String())
			}
			return uuid.Nil, "", apierr.AlreadyExists("")
		}
		return uuid.Nil, "", err
	}
	var addedBy *uuid.UUID
	if actor.SubjectType == "user" && actor.ID != uuid.Nil {
		id := actor.ID
		addedBy = &id
	}
	for _, gid := range in.GroupIDs {
		if err := q.AddManualGroupMember(ctx, store.AddManualGroupMemberParams{GroupID: gid, UserID: uid, AddedBy: addedBy}); err != nil {
			return uuid.Nil, "", err
		}
	}
	for _, rb := range in.RoleBindings {
		sc := rb.Scope.toRef()
		var sm, sk *string
		var sid *uuid.UUID
		if sc != nil {
			sm, sk, sid = &sc.Module, &sc.Kind, &sc.ID
		}
		if err := q.InsertInvitedBinding(ctx, store.InsertInvitedBindingParams{
			ID: newID(), SubjectID: uid, RoleID: rb.RoleID, ScopeModule: sm, ScopeKind: sk, ScopeID: sid, ExpiresAt: rb.ExpiresAt, CreatedBy: addedBy,
		}); err != nil {
			return uuid.Nil, "", err
		}
	}
	tok, err := s.auth().IssueInvitation(ctx, tx, uid)
	if err != nil {
		return uuid.Nil, "", err
	}
	changes := map[string]any{"locale": in.Locale, "group_ids": in.GroupIDs, "role_bindings_count": len(in.RoleBindings)}
	if isSuper {
		changes["grants_super_admin"] = true // SEC-27: the invitation itself binds super_admin
	} else if err := s.markSuperAdminGrant(ctx, tx, changes, in.GroupIDs...); err != nil {
		return uuid.Nil, "", err
	}
	if err := s.auditInTx(ctx, tx, module.AuditEntry{
		Action:     "user.invited",
		TargetType: "user",
		TargetID:   uid,
		Changes:    changes,
	}); err != nil {
		return uuid.Nil, "", err
	}
	return uid, tok, nil
}

// POST /users (IAM-02)
func (s *Service) handleInviteUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	var in inviteUserInput
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	lk, err := s.newInviteLookup(r.Context(), []inviteUserInput{in})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	fe, err := s.validateInviteInput(r.Context(), lk, "", &in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(fe) > 0 {
		httpx.Fail(w, r, apierr.Validation(fe...))
		return
	}

	var uid uuid.UUID
	var tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		var e error
		uid, tok, e = s.insertInvitedUserTx(r.Context(), tx, actor, in)
		return e
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpInviteMail, uid, in.Email, "auth.invitation", "/invite", tok)
	u, _, err := s.loadUser(r.Context(), uid)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.Created(w, "/api/v1/users/"+u.ID.String(), u)
}

// POST /users:batchInvite (IAM-02, spec 5.3: max 200, all-or-nothing)
func (s *Service) handleBatchInviteUsers(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	var in struct {
		Items []inviteUserInput `json:"items"`
	}
	if err := decodeJSON(r, &in); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(in.Items) == 0 || len(in.Items) > maxBatchInvite {
		httpx.Fail(w, r, apierr.Validation(apierr.Field("/items", "out_of_range", "Invite between 1 and 200 users")))
		return
	}
	// Per-item validation (incl. the H3 escalation check checkInviteGroups) is unchanged; the existence check is one
	// query for the whole batch (P3b, was one UserEmailExists per item). Errors keep their per-item order.
	lk, err := s.newInviteLookup(r.Context(), in.Items)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	perItem := make([][]apierr.FieldError, len(in.Items))
	seenEmails := map[string]bool{}
	emails := make([]string, 0, len(in.Items))
	for i := range in.Items {
		fe, err := s.validateInviteInput(r.Context(), lk, "/items/"+itoa(i), &in.Items[i])
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if e := in.Items[i].Email; e != "" {
			if seenEmails[e] {
				fe = append(fe, apierr.Field("/items/"+itoa(i)+"/email", "duplicate", "Duplicate email in the batch"))
			}
			seenEmails[e] = true
			emails = append(emails, e)
		}
		perItem[i] = fe
	}
	existing, err := s.existingEmails(r.Context(), emails)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var allFE []apierr.FieldError
	for i, fe := range perItem {
		if e := in.Items[i].Email; e != "" && existing[e] != uuid.Nil {
			fe = append(fe, apierr.Field("/items/"+itoa(i)+"/email", "duplicate", "Email already exists"))
		}
		allFE = append(allFE, fe...)
	}
	if len(allFE) > 0 {
		httpx.Fail(w, r, apierr.Validation(allFE...))
		return
	}

	var ids []uuid.UUID
	var toks []string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error { // all-or-nothing (spec 5.3)
		var e error
		ids, toks, e = s.insertInvitedUsersTx(r.Context(), tx, actor, in.Items)
		return e
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	failed := 0
	for i := range ids {
		if s.mailLink(r.Context(), besteffort.OpInviteMail, ids[i], in.Items[i].Email, "auth.invitation", "/invite", toks[i]) {
			failed++
		}
	}
	if failed > 0 && s.Log != nil {
		s.Log.Warn("invitation mail not queued for part of the batch", "count", failed, "total", len(ids))
	}
	users := make([]UserView, 0, len(ids))
	if rows, err := store.New(s.DB).ListUserViewsByIDs(r.Context(), ids); err == nil {
		byID := make(map[uuid.UUID]UserView, len(rows))
		for _, r := range rows {
			byID[r.ID] = UserView{ID: r.ID, Email: r.Email, Name: r.Name, Locale: r.Locale, Status: r.Status, IsMFAEnrolled: r.IsMfaEnrolled,
				DisableAt: r.DisableAt, LastLoginAt: r.LastLoginAt, Version: r.Version, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
		}
		for _, id := range ids { // request order
			if u, ok := byID[id]; ok {
				users = append(users, u)
			}
		}
	}
	httpx.Created(w, "/api/v1/users", map[string]any{"items": users})
}

// existingEmails maps each of emails that already belongs to a user to that user's id (one query, P3b).
func (s *Service) existingEmails(ctx context.Context, emails []string) (map[string]uuid.UUID, error) {
	out := map[string]uuid.UUID{}
	if len(emails) == 0 {
		return out, nil
	}
	rows, err := store.New(s.DB).UsersByEmails(ctx, emails)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[strings.ToLower(r.Email)] = r.ID
	}
	return out, nil
}

// insertInvitedUsersTx is insertInvitedUserTx for a validated batch (P3b): one multi-row INSERT for the users, one for
// the group memberships, one pgx batch for the role bindings and one INSERT for the invitations; the audit event stays
// one per user (each is a link of the audit hash chain). Returns ids and invitation tokens in item order.
func (s *Service) insertInvitedUsersTx(ctx context.Context, tx pgx.Tx, actor module.Actor, items []inviteUserInput) ([]uuid.UUID, []string, error) {
	q := store.New(tx)
	n := len(items)
	users := store.InsertInvitedUsersParams{Ids: make([]uuid.UUID, n), Emails: make([]string, n), Names: make([]string, n),
		Locales: make([]string, n), Supers: make([]bool, n)}
	roleCodes := map[uuid.UUID]string{}
	for i, in := range items {
		users.Ids[i], users.Emails[i], users.Names[i], users.Locales[i] = newID(), in.Email, in.Name, in.Locale
		for _, rb := range in.RoleBindings {
			code, ok := roleCodes[rb.RoleID]
			if !ok {
				var err error
				code, err = q.GetRoleCode(ctx, rb.RoleID)
				if err != nil && !db.IsNoRows(err) {
					return nil, nil, err
				}
				roleCodes[rb.RoleID] = code
			}
			if code == rbac.RoleSuperAdmin {
				users.Supers[i] = true
			}
		}
	}
	if err := q.InsertInvitedUsers(ctx, users); err != nil {
		if db.IsUniqueViolation(err) {
			// EXT W6: tx is aborted after 23505 (a concurrent invite won the race); look the conflict up on the pool.
			if ex, e := s.existingEmails(ctx, users.Emails); e == nil {
				for _, em := range users.Emails {
					if cid := ex[em]; cid != uuid.Nil {
						return nil, nil, apierr.AlreadyExists(cid.String())
					}
				}
			}
			return nil, nil, apierr.AlreadyExists("")
		}
		return nil, nil, err
	}
	var addedBy *uuid.UUID
	if actor.SubjectType == "user" && actor.ID != uuid.Nil {
		id := actor.ID
		addedBy = &id
	}
	var gm store.AddManualGroupMembersParams
	var binds []store.InsertInvitedBindingsParams
	for i, in := range items {
		for _, gid := range in.GroupIDs {
			gm.GroupIds, gm.UserIds = append(gm.GroupIds, gid), append(gm.UserIds, users.Ids[i])
		}
		for _, rb := range in.RoleBindings {
			sc := rb.Scope.toRef()
			var sm, sk *string
			var sid *uuid.UUID
			if sc != nil {
				sm, sk, sid = &sc.Module, &sc.Kind, &sc.ID
			}
			binds = append(binds, store.InsertInvitedBindingsParams{ID: newID(), SubjectID: users.Ids[i], RoleID: rb.RoleID,
				ScopeModule: sm, ScopeKind: sk, ScopeID: sid, ExpiresAt: rb.ExpiresAt, CreatedBy: addedBy})
		}
	}
	if len(gm.GroupIds) > 0 {
		gm.AddedBy = addedBy
		if err := q.AddManualGroupMembers(ctx, gm); err != nil {
			return nil, nil, err
		}
	}
	if len(binds) > 0 {
		var berr error
		q.InsertInvitedBindings(ctx, binds).Exec(func(_ int, err error) {
			if err != nil && berr == nil {
				berr = err
			}
		})
		if berr != nil {
			return nil, nil, berr
		}
	}
	toks, err := issueInvitations(ctx, s.auth(), tx, users.Ids)
	if err != nil {
		return nil, nil, err
	}
	// SEC-27: which groups grant super admin, one query for the batch (EXT4 #7a; was one per item).
	var allGroups []uuid.UUID
	for _, in := range items {
		allGroups = append(allGroups, in.GroupIDs...)
	}
	superGroups := map[uuid.UUID]bool{}
	if len(allGroups) > 0 {
		ids, err := q.SuperAdminGroupIDs(ctx, store.SuperAdminGroupIDsParams{GroupIds: allGroups, Now: s.now()})
		if err != nil {
			return nil, nil, err
		}
		for _, id := range ids {
			superGroups[id] = true
		}
	}
	// Q1: one audit event per user (a chain link each), buffered and appended together: with hash_chain the head is
	// locked once for one batched append (2 round trips) instead of 2 round trips per invited user.
	audits := &audit.Deferred{}
	actx := audit.WithDeferred(ctx, audits)
	for i, in := range items {
		changes := map[string]any{"locale": in.Locale, "group_ids": in.GroupIDs, "role_bindings_count": len(in.RoleBindings)}
		if users.Supers[i] || slices.ContainsFunc(in.GroupIDs, func(g uuid.UUID) bool { return superGroups[g] }) {
			changes["grants_super_admin"] = true // SEC-27: the invitation binds super_admin directly or via a group
		}
		if err := s.auditInTx(actx, tx, module.AuditEntry{
			Action:     "user.invited",
			TargetType: "user",
			TargetID:   users.Ids[i],
			Changes:    changes,
		}); err != nil {
			return nil, nil, err
		}
	}
	if err := audits.Flush(tx); err != nil {
		return nil, nil, err
	}
	return users.Ids, toks, nil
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

// resendInvitationIn is the body of :resendInvitation inside a transaction the caller owns; the caller sends the mail.
func (s *Service) resendInvitationIn(ctx context.Context, tx pgx.Tx, id uuid.UUID) (email, tok string, err error) {
	row, err := store.New(tx).LockUserEmailStatus(ctx, id)
	if err != nil {
		return "", "", db.NotFound(err)
	}
	if row.Status != "invited" {
		return "", "", apierr.New("invalid_state_transition")
	}
	if err := s.checkSuperAdminTarget(ctx, tx, id); err != nil { // EXT4 #1: invited super admin
		return "", "", err
	}
	if tok, err = s.auth().IssueInvitation(ctx, tx, id); err != nil {
		return "", "", err
	}
	return row.Email, tok, s.auditInTx(ctx, tx, module.AuditEntry{Action: "user.invitation_resent", TargetType: "user", TargetID: id})
}

// POST /users/{user_id}:resendInvitation
func (s *Service) handleResendInvitation(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	var email, tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		var e error
		email, tok, e = s.resendInvitationIn(r.Context(), tx, id)
		return e
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpInviteMail, id, email, "auth.invitation", "/invite", tok)
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:revokeInvitation
func (s *Service) handleRevokeInvitation(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockUserStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		if st != "invited" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT4 #1: invited super admin
			return err
		}
		if err := q.RevokeInvitations(r.Context(), id); err != nil {
			return err
		}
		if err := s.stripUserAccessTx(r.Context(), tx, id); err != nil {
			return err
		}
		if err := q.MarkInvitationRevokedUser(r.Context(), id); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.invitation_revoked",
			TargetType: "user",
			TargetID:   id,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:lock (IAM-03, IAM-09, AUTH-13)
func (s *Service) handleLockUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if actor.SubjectType == "user" && actor.ID == id {
		httpx.Fail(w, r, apierr.New("self_action_forbidden"))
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

	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockUserStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		if st != "active" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT2 R2-S1
			return err
		}
		if err := q.LockUser(r.Context(), store.LockUserParams{ID: id, Reason: &in.Reason}); err != nil {
			return err
		}
		if err := s.auth().VoidOneTimeTokens(r.Context(), tx, id); err != nil {
			return err
		}
		if _, err := s.auth().RevokeUserSessions(r.Context(), tx, id); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.locked",
			TargetType: "user",
			TargetID:   id,
			Reason:     in.Reason,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:unlock (IAM-03)
func (s *Service) handleUnlockUser(w http.ResponseWriter, r *http.Request) {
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
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		q := store.New(tx)
		st, err := q.LockUserStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		if st != "locked" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT4 #1: locked super admin
			return err
		}
		if err := q.UnlockUser(r.Context(), id); err != nil {
			return err
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.unlocked",
			TargetType: "user",
			TargetID:   id,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// stripUserAccessTx removes every role binding and group membership of userID, auditing each item (IAM-03).
func (s *Service) stripUserAccessTx(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	q := store.New(tx)
	dbs, err := q.DeleteUserBindings(ctx, userID)
	if err != nil {
		return err
	}
	for _, d := range dbs {
		if err := s.auditInTx(ctx, tx, module.AuditEntry{
			Action:     "role_binding.deleted",
			TargetType: "role_binding",
			TargetID:   d.ID,
			Changes:    map[string]any{"user_id": userID, "role_id": d.RoleID, "scope_module": d.ScopeModule, "scope_kind": d.ScopeKind, "scope_id": d.ScopeID, "cause": "user_disabled"},
		}); err != nil {
			return err
		}
	}

	dms, err := q.DeleteUserGroupMemberships(ctx, userID)
	if err != nil {
		return err
	}
	for _, d := range dms {
		if err := s.auditInTx(ctx, tx, module.AuditEntry{
			Action:     "group.member_removed",
			TargetType: "group",
			TargetID:   d.GroupID,
			Changes:    map[string]any{"user_id": userID, "source": d.Source, "cause": "user_disabled"},
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) disableUserTx(ctx context.Context, id uuid.UUID, reason string, transferTo *uuid.UUID, pre func(pgx.Tx) error) error {
	return s.withTx(ctx, func(tx pgx.Tx) error {
		if pre != nil {
			if err := pre(tx); err != nil {
				return err
			}
		}
		return s.disableUserIn(ctx, tx, id, reason, transferTo, &audit.Deferred{})
	})
}

// disableUserIn is the body of :disable inside a transaction the caller owns (also used by :batchDisable).
// A user never disables itself (self_action_forbidden); a super admin target needs a super admin (EXT2 R2-S1).
// A single disable owns a buffer. Batch disables pass nil because the batch already buffers across objects.
func (s *Service) disableUserIn(ctx context.Context, tx pgx.Tx, id uuid.UUID, reason string, transferTo *uuid.UUID, audits *audit.Deferred) error {
	eventCtx := ctx // publishing after Flush must not inherit the local audit buffer
	if audits != nil {
		ctx = audit.WithDeferred(ctx, audits)
	}
	if actor, _ := module.ActorFrom(ctx); actor.SubjectType == "user" && actor.ID == id {
		return apierr.New("self_action_forbidden")
	}
	q := store.New(tx)
	st, err := q.LockUserStatus(ctx, id)
	if err != nil {
		return db.NotFound(err)
	}
	if st == "disabled" {
		return apierr.New("invalid_state_transition")
	}
	if err := s.checkSuperAdminTarget(ctx, tx, id); err != nil { // EXT2 R2-S1
		return err
	}
	if transferTo != nil {
		if *transferTo == id {
			return apierr.Validation(apierr.Field("/transfer_to_user_id", "invalid_format", "Cannot transfer ownership to the user being disabled"))
		}
		targetStatus, err := q.GetUserStatus(ctx, *transferTo)
		if err != nil {
			if db.IsNoRows(err) {
				return apierr.Validation(apierr.Field("/transfer_to_user_id", "not_found_reference", "Transfer target user not found"))
			}
			return err
		}
		if targetStatus != "active" {
			return apierr.Validation(apierr.Field("/transfer_to_user_id", "invalid_format", "Transfer target user must be active"))
		}
		// Transfer owned service accounts.
		moved, err := q.TransferServiceAccounts(ctx, store.TransferServiceAccountsParams{FromUserID: id, ToUserID: *transferTo})
		if err != nil {
			return err
		}
		if moved > 0 {
			if err := s.auditInTx(ctx, tx, module.AuditEntry{
				Action:     "user.ownership_transferred",
				TargetType: "user",
				TargetID:   id,
				Changes:    map[string]any{"kind": "service_account", "module": "iam", "to_user_id": *transferTo, "count": moved},
			}); err != nil {
				return err
			}
		}
		// Transfer module-owned objects via OwnershipProvider (IAM-04).
		for _, oe := range s.getOwnershipProviders() {
			var n int
			var err error
			if _, isPlugin := s.pluginRunner(oe.Module); isPlugin {
				// P5: a plugin's rows belong to its own login role; the transfer runs on its pool, via the outbox.
				if s.Jobs == nil {
					return errors.New("iam: plugin ownership transfer needs the job queue")
				}
				// The count is informative (audit); a plugin that cannot count right now (failed, pool down) still gets
				// the job, which retries until the plugin can move its rows.
				if n, err = s.countOwned(ctx, oe, id); err != nil {
					s.Log.Warn("ownership count of a plugin failed; transfer queued anyway", "plugin", oe.Module, "err", err)
					n = 0
				}
				err = s.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{Name: JobTransferPlugin, Payload: map[string]any{
					"module": oe.Module, "kind": oe.Provider.Kind(), "from_user_id": id, "to_user_id": *transferTo}})
			} else {
				n, err = oe.Provider.Transfer(ctx, tx, id, *transferTo)
			}
			if err != nil {
				return err
			}
			if n > 0 {
				if err := s.auditInTx(ctx, tx, module.AuditEntry{
					Action:     "user.ownership_transferred",
					TargetType: "user",
					TargetID:   id,
					Changes:    map[string]any{"kind": oe.Provider.Kind(), "module": oe.Module, "to_user_id": *transferTo, "count": n},
				}); err != nil {
					return err
				}
			}
		}
	}

	// Revoke sessions, tokens, invitations.
	if _, err := s.auth().RevokeUserSessions(ctx, tx, id); err != nil {
		return err
	}
	if err := s.auth().RevokeOwnerTokens(ctx, tx, auth.OwnerUser, id); err != nil {
		return err
	}
	if err := s.auth().VoidOneTimeTokens(ctx, tx, id); err != nil {
		return err
	}

	// Strip bindings & group memberships (auditing each).
	if err := s.stripUserAccessTx(ctx, tx, id); err != nil {
		return err
	}

	if err := q.DisableUser(ctx, store.DisableUserParams{ID: id, Reason: &reason}); err != nil {
		return err
	}
	if err := s.auditInTx(ctx, tx, module.AuditEntry{
		Action:     "user.disabled",
		TargetType: "user",
		TargetID:   id,
		Reason:     reason,
		Changes:    map[string]any{"transfer_to_user_id": transferTo},
	}); err != nil {
		return err
	}
	// Prepare transfers and access removals before locking the chain head. Keep audit.recorded
	// ahead of user.disabled in the outbox, in the same transaction.
	if audits != nil {
		if err := audits.Flush(tx); err != nil {
			return err
		}
	}
	if s.Events != nil {
		if err := s.Events.Publish(eventCtx, tx, "core.user.disabled", map[string]any{"user_id": id, "transfer_to_user_id": transferTo}); err != nil {
			return err
		}
	}
	return nil
}

// POST /users/{user_id}:disable (IAM-03, IAM-04, IAM-09)
func (s *Service) handleDisableUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := module.ActorFrom(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	if actor.SubjectType == "user" && actor.ID == id {
		httpx.Fail(w, r, apierr.New("self_action_forbidden"))
		return
	}
	var in struct {
		Reason           string     `json:"reason"`
		TransferToUserID *uuid.UUID `json:"transfer_to_user_id"`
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
	if err := s.disableUserTx(r.Context(), id, in.Reason, in.TransferToUserID, func(tx pgx.Tx) error { return s.ifMatchTx(r, tx, "users", id) }); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// enableUserIn is the body of :enable inside a transaction the caller owns (also :batchEnable).
func (s *Service) enableUserIn(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	q := store.New(tx)
	st, err := q.LockUserStatus(ctx, id)
	if err != nil {
		return db.NotFound(err)
	}
	if st != "disabled" {
		return apierr.New("invalid_state_transition")
	}
	// EXT M7 / PRIV-04: anonymization is irreversible; an anonymized account is never re-enabled.
	if anon, err := q.UserIsAnonymized(ctx, id); err != nil {
		return err
	} else if anon {
		return apierr.New("invalid_state_transition").WithDetail("An anonymized user cannot be re-enabled")
	}
	if err := q.EnableUser(ctx, id); err != nil {
		return err
	}
	return s.auditInTx(ctx, tx, module.AuditEntry{Action: "user.enabled", TargetType: "user", TargetID: id})
}

// POST /users/{user_id}:enable (IAM-03)
func (s *Service) handleEnableUser(w http.ResponseWriter, r *http.Request) {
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
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		return s.enableUserIn(r.Context(), tx, id)
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:resetMfa (AUTH-11, requires elevated session)
func (s *Service) handleResetMFA(w http.ResponseWriter, r *http.Request) {
	if err := s.auth().RequireElevated(r.Context()); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "user_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound())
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
	var email, tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		var err error
		if email, err = store.New(tx).LockUserEmail(r.Context(), id); err != nil {
			return db.NotFound(err)
		}
		if err := s.checkSuperAdminTarget(r.Context(), tx, id); err != nil { // EXT M3
			return err
		}
		var e error
		tok, e = s.auth().ResetMFA(r.Context(), tx, id)
		if e != nil {
			return e
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.mfa_reset",
			TargetType: "user",
			TargetID:   id,
			Reason:     in.Reason,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpMFAResetMail, id, email, "auth.mfa_reset", "/reactivate", tok)
	u, _, err := s.loadUser(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	etag.Set(w, u.Version)
	httpx.JSON(w, http.StatusOK, u)
}

// POST /users/{user_id}:sendPasswordReset
func (s *Service) handleSendPasswordReset(w http.ResponseWriter, r *http.Request) {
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
	var email, tok string
	err = s.withTx(r.Context(), func(tx pgx.Tx) error {
		// O1 C: the spec declares If-Match (412/428) for every custom method on a user; compared on the locked row.
		if err := s.ifMatchTx(r, tx, "users", id); err != nil {
			return err
		}
		row, err := store.New(tx).GetUserEmailStatus(r.Context(), id)
		if err != nil {
			return db.NotFound(err)
		}
		email = row.Email
		if row.Status != "active" {
			return apierr.New("invalid_state_transition")
		}
		if err := s.checkSuperAdminTargetOthers(r.Context(), tx, id); err != nil { // EXT3: user:manage vs super admin
			return err
		}
		var e error
		tok, e = s.auth().IssuePasswordReset(r.Context(), tx, id)
		if e != nil {
			return e
		}
		return s.auditInTx(r.Context(), tx, module.AuditEntry{
			Action:     "user.password_reset_sent",
			TargetType: "user",
			TargetID:   id,
		})
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	s.mailLink(r.Context(), besteffort.OpPasswordResetMail, id, email, "auth.password_reset", "/reset", tok)
	w.WriteHeader(http.StatusAccepted)
}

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
		pg, err := pagination.Slice(r, "iam", grants)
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
	pagination.WriteSlice(w, r, "iam", grants)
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

	pagination.WriteSlice(w, r, "iam", items)
}
