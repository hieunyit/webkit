package iam

// Hand-written SQL kept out of the sqlc store on purpose: every list endpoint here (users, groups, group members,
// service accounts, a user's sessions) assembles its WHERE clause from optional filters at runtime and pages with a
// keyset seek whose ORDER BY and row comparison come from pagination.SortCol, which sqlc cannot express statically.

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/iam/store"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// listFilter accumulates AND-ed predicates and their bind arguments.
type listFilter struct {
	where []string
	args  []any
}

func newListFilter() *listFilter { return &listFilter{where: []string{"TRUE"}} }

func (f *listFilter) add(v any) string {
	f.args = append(f.args, v)
	return "$" + itoa(len(f.args))
}

func (f *listFilter) and(cond string) { f.where = append(f.where, cond) }

func (f *listFilter) cond() string { return strings.Join(f.where, " AND ") }

// keysetPage is one keyset-paged result: up to limit+1 items with their sort keys.
type keysetPage[T any] struct {
	Items []T
	Keys  [][]*string
	Total int
}

// keysetResponse builds the list envelope: the first limit items, next_page_token when more exist, total_size on request.
func keysetResponse[T any](key []byte, fhash string, pg *keysetPage[T], limit int, includeTotal bool) map[string]any {
	items := pg.Items
	if items == nil {
		items = []T{}
	}
	resp := map[string]any{"items": items}
	if len(items) > limit {
		resp["items"] = items[:limit]
		resp["next_page_token"] = pagination.KeysetNext(key, fhash, limit, pg.Keys)
	}
	if includeTotal {
		resp["total_size"] = pg.Total
	}
	return resp
}

// scanKeys appends one scan destination per sort column after dest and returns the key slots.
func scanKeys(dest []any, n int) ([]any, []*string) {
	kv := make([]*string, n)
	for i := range kv {
		dest = append(dest, &kv[i])
	}
	return dest, kv
}

var (
	groupSort  = []pagination.SortCol{{Expr: "lower(g.name)", Type: "text"}, {Expr: "g.id", Type: "uuid"}}
	memberSort = []pagination.SortCol{{Expr: "lower(u.name)", Type: "text"}, {Expr: "u.id", Type: "uuid"}}
)

// userFilter is the parsed filter of GET /users.
type userFilter struct {
	Statuses       []string
	GroupID        *uuid.UUID
	RoleID         *uuid.UUID
	Search         string
	InactiveCutoff *time.Time
}

func (s *Service) queryUsers(ctx context.Context, uf userFilter, sortCols []pagination.SortCol, limit int, after []*string, includeTotal bool) (*keysetPage[UserDetail], error) {
	f := newListFilter()
	if uf.Statuses != nil {
		f.and("u.status = ANY(" + f.add(uf.Statuses) + ")")
	}
	if uf.GroupID != nil {
		f.and("EXISTS(SELECT 1 FROM core.group_members gm WHERE gm.user_id=u.id AND gm.group_id=" + f.add(*uf.GroupID) + " AND (gm.expires_at IS NULL OR gm.expires_at > " + f.add(s.now()) + "))")
	}
	if uf.RoleID != nil {
		nowArg := f.add(s.now())
		ridArg := f.add(*uf.RoleID)
		// One semi-join on UNION of the bound subjects instead of a per-user correlated EXISTS: the planner starts from
		// the few bindings, not from 50k users (PERF G6b, role_id filter 511 ms -> <1 ms).
		f.and(`u.id IN (
			SELECT rb.subject_id FROM core.role_bindings rb
			WHERE rb.role_id=` + ridArg + ` AND rb.subject_type='user' AND (rb.expires_at IS NULL OR rb.expires_at > ` + nowArg + `)
			UNION
			SELECT gm.user_id FROM core.group_members gm
			WHERE (gm.expires_at IS NULL OR gm.expires_at > ` + nowArg + `) AND gm.group_id IN (
				SELECT rb.subject_id FROM core.role_bindings rb
				WHERE rb.role_id=` + ridArg + ` AND rb.subject_type='group' AND (rb.expires_at IS NULL OR rb.expires_at > ` + nowArg + `)
			)
		)`)
	}
	if uf.Search != "" {
		pat := f.add(containsPattern(uf.Search))
		f.and("(u.name ILIKE " + pat + " OR u.email::text ILIKE " + pat + ")")
	}
	if uf.InactiveCutoff != nil {
		f.and("u.status = 'active' AND COALESCE(u.last_login_at, u.created_at) <= " + f.add(*uf.InactiveCutoff))
	}
	cond := f.cond()
	pg := &keysetPage[UserDetail]{}
	if includeTotal {
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.users u WHERE `+cond, f.args...).Scan(&pg.Total); err != nil {
			return nil, err
		}
	}
	seek := pagination.KeysetWhere(sortCols, after, f.add)
	rows, err := s.DB.Query(ctx, `
		SELECT u.id, u.email, u.name, u.locale, u.status,
		       EXISTS(SELECT 1 FROM core.mfa_factors f WHERE f.user_id = u.id AND f.confirmed_at IS NOT NULL),
		       u.disable_at, u.last_login_at, u.version, u.created_at, u.updated_at`+pagination.SelectKeys(sortCols)+`
		FROM core.users u
		WHERE (`+cond+`) AND `+seek+`
		ORDER BY `+pagination.OrderBy(sortCols)+`
		LIMIT `+f.add(limit+1), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var u UserDetail
		dest, kv := scanKeys([]any{&u.ID, &u.Email, &u.Name, &u.Locale, &u.Status, &u.IsMFAEnrolled, &u.DisableAt, &u.LastLoginAt, &u.Version, &u.CreatedAt, &u.UpdatedAt}, len(sortCols))
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		pg.Items = append(pg.Items, u)
		pg.Keys = append(pg.Keys, kv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// Groups and sign-in methods for the whole page in two batched queries (never one per user); the extra row of the
	// limit+1 lookahead is cheap and is dropped by keysetResponse.
	if err := s.attachUserExtras(ctx, pg.Items); err != nil {
		return nil, err
	}
	return pg, nil
}

func (s *Service) queryGroups(ctx context.Context, search string, memberUser *uuid.UUID, limit int, after []*string, includeTotal bool) (*keysetPage[GroupView], error) {
	f := newListFilter()
	// The now() placeholder is added on first use only: the count query passes every arg added so far, and an arg
	// its WHERE does not reference made `?include_total=true` fail with 500 (schemathesis, N5).
	nowArg := ""
	now := func() string {
		if nowArg == "" {
			nowArg = f.add(s.now())
		}
		return nowArg
	}
	if search != "" {
		f.and("g.name ILIKE " + f.add(containsPattern(search)))
	}
	if memberUser != nil {
		f.and("EXISTS(SELECT 1 FROM core.group_members gm WHERE gm.group_id=g.id AND gm.user_id=" + f.add(*memberUser) + " AND (gm.expires_at IS NULL OR gm.expires_at > " + now() + "))")
	}
	cond := f.cond()
	pg := &keysetPage[GroupView]{}
	if includeTotal {
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.groups g WHERE `+cond, f.args...).Scan(&pg.Total); err != nil {
			return nil, err
		}
	}
	seek := pagination.KeysetWhere(groupSort, after, f.add)
	nowSQL := now()
	rows, err := s.DB.Query(ctx, `
		SELECT g.id, g.name, g.description,
		       (SELECT count(*) FROM core.group_members gm WHERE gm.group_id = g.id AND (gm.expires_at IS NULL OR gm.expires_at > `+nowSQL+`)),
		       g.version, g.created_at, g.updated_at, g.source`+pagination.SelectKeys(groupSort)+`
		FROM core.groups g
		WHERE (`+cond+`) AND `+seek+`
		ORDER BY `+pagination.OrderBy(groupSort)+`
		LIMIT `+f.add(limit+1), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var g GroupView
		dest, kv := scanKeys([]any{&g.ID, &g.Name, &g.Description, &g.MemberCount, &g.Version, &g.CreatedAt, &g.UpdatedAt, &g.Source}, len(groupSort))
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		pg.Items = append(pg.Items, g)
		pg.Keys = append(pg.Keys, kv)
	}
	return pg, rows.Err()
}

func (s *Service) queryGroupMembers(ctx context.Context, groupID uuid.UUID, limit int, after []*string, includeTotal bool) (*keysetPage[GroupMemberView], error) {
	f := newListFilter()
	f.where = []string{"gm.group_id = " + f.add(groupID), "(gm.expires_at IS NULL OR gm.expires_at > " + f.add(s.now()) + ")"}
	cond := f.cond()
	pg := &keysetPage[GroupMemberView]{}
	if includeTotal {
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.group_members gm WHERE `+cond, f.args...).Scan(&pg.Total); err != nil {
			return nil, err
		}
	}
	seek := pagination.KeysetWhere(memberSort, after, f.add)
	rows, err := s.DB.Query(ctx, `
		SELECT u.id, u.name, u.email, gm.source, gm.expires_at, gm.added_by, gm.added_at`+pagination.SelectKeys(memberSort)+`
		FROM core.group_members gm
		JOIN core.users u ON u.id = gm.user_id
		WHERE (`+cond+`) AND `+seek+`
		ORDER BY `+pagination.OrderBy(memberSort)+`
		LIMIT `+f.add(limit+1), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m GroupMemberView
		dest, kv := scanKeys([]any{&m.User.ID, &m.User.Name, &m.User.Email, &m.Source, &m.ExpiresAt, &m.AddedBy, &m.AddedAt}, len(memberSort))
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		pg.Items = append(pg.Items, m)
		pg.Keys = append(pg.Keys, kv)
	}
	return pg, rows.Err()
}

// userSessionsPage is the keyset page of GET /users/{id}/sessions.
type userSessionsPage struct {
	Items []map[string]any
	Keys  [][]*string
	Total int64
}

func (s *Service) queryUserSessions(ctx context.Context, userID uuid.UUID, cols []pagination.SortCol, limit int, after []*string, includeTotal bool) (*userSessionsPage, error) {
	now := s.now()
	pg := &userSessionsPage{}
	if includeTotal {
		n, err := store.New(s.DB).CountUserSessionsTotal(ctx, store.CountUserSessionsTotalParams{UserID: userID, Now: now})
		if err != nil {
			return nil, err
		}
		pg.Total = n
	}
	args := []any{userID, now}
	add := func(v any) string { args = append(args, v); return "$" + itoa(len(args)) }
	seek := pagination.KeysetWhere(cols, after, add)
	rows, err := s.DB.Query(ctx, `
		SELECT id_hash, state, ip, user_agent, auth_method, created_at, last_seen_at, expires_at`+pagination.SelectKeys(cols)+`
		FROM core.sessions s
		WHERE user_id = $1 AND state = 'active' AND expires_at > $2 AND `+seek+`
		ORDER BY `+pagination.OrderBy(cols)+` LIMIT `+add(limit+1), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h []byte
		var st, ip, ua, method string
		var created, seen, exp time.Time
		dest, kv := scanKeys([]any{&h, &st, &ip, &ua, &method, &created, &seen, &exp}, len(cols))
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		pg.Items = append(pg.Items, map[string]any{
			"id":           auth.SessionPublicID(h),
			"status":       st,
			"ip":           ip,
			"user_agent":   ua,
			"auth_method":  method,
			"created_at":   created,
			"last_seen_at": seen,
			"expires_at":   exp,
		})
		pg.Keys = append(pg.Keys, kv)
	}
	return pg, rows.Err()
}

// saFilter is the parsed filter of GET /service-accounts.
type saFilter struct {
	Statuses []string
	Owner    *uuid.UUID
}

// saPage is a keyset page of service accounts plus the count of matches the caller may not manage.
type saPage struct {
	keysetPage[ServiceAccountView]
	Hidden int
}

func (s *Service) queryServiceAccounts(ctx context.Context, sf saFilter, sortCols []pagination.SortCol, limit int, after []*string) (*saPage, error) {
	f := newListFilter()
	if sf.Statuses != nil {
		f.and("sa.status = ANY(" + f.add(sf.Statuses) + ")")
	}
	if sf.Owner != nil {
		f.and("sa.owner_user_id = " + f.add(*sf.Owner))
	}
	cond := f.cond()
	// IAM-08 in SQL: a service account is visible when the caller holds member:manage at every scope of its active
	// bindings (none: hasAnyMemberManage, already required by the handler). The distinct binding scopes are few, so
	// they are checked once here and handed to SQL as the allowed set.
	allowed, err := s.manageableScopeFilter(ctx, f.add)
	if err != nil {
		return nil, err
	}
	pg := &saPage{}
	// hidden_count: service accounts matching the filter that the caller may not manage (spec 4.1: counted, never named).
	if err := s.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE `+allowed+`), count(*) FILTER (WHERE NOT (`+allowed+`)) FROM core.service_accounts sa WHERE `+cond, f.args...).Scan(&pg.Total, &pg.Hidden); err != nil {
		return nil, err
	}
	seek := pagination.KeysetWhere(sortCols, after, f.add)
	rows, err := s.DB.Query(ctx, `
		SELECT sa.id, sa.name, sa.description, sa.owner_user_id, (SELECT u.name FROM core.users u WHERE u.id = sa.owner_user_id), sa.status, sa.version, sa.created_at, sa.updated_at`+pagination.SelectKeys(sortCols)+`
		FROM core.service_accounts sa
		WHERE (`+cond+`) AND (`+allowed+`) AND `+seek+`
		ORDER BY `+pagination.OrderBy(sortCols)+`
		LIMIT `+f.add(limit+1), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sa ServiceAccountView
		dest, kv := scanKeys([]any{&sa.ID, &sa.Name, &sa.Description, &sa.OwnerUserID, &sa.OwnerName, &sa.Status, &sa.Version, &sa.CreatedAt, &sa.UpdatedAt}, len(sortCols))
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		pg.Items = append(pg.Items, sa)
		pg.Keys = append(pg.Keys, kv)
	}
	return pg, rows.Err()
}

// manageableScopeFilter returns a SQL predicate over alias sa that holds when every active role binding of the
// service account sits at a scope where the caller holds member:manage (global bindings need global member:manage).
func (s *Service) manageableScopeFilter(ctx context.Context, add func(any) string) (string, error) {
	scopes, err := store.New(s.DB).ListServiceAccountBindingScopes(ctx, s.now())
	if err != nil {
		return "", err
	}
	globalOK := s.Authz != nil && s.Authz.Check(ctx, "member:manage", nil) == nil
	mods, kinds, ids := []string{}, []string{}, []uuid.UUID{}
	for _, sc := range scopes {
		if sc.ScopeModule == nil || sc.ScopeKind == nil || sc.ScopeID == nil {
			continue
		}
		if s.Authz != nil && s.Authz.Check(ctx, "member:manage", &module.ScopeRef{Module: *sc.ScopeModule, Kind: *sc.ScopeKind, ID: *sc.ScopeID}) == nil {
			mods, kinds, ids = append(mods, *sc.ScopeModule), append(kinds, *sc.ScopeKind), append(ids, *sc.ScopeID)
		}
	}
	nowArg := add(s.now())
	g := "FALSE"
	if globalOK {
		g = "TRUE"
	}
	return `NOT EXISTS (SELECT 1 FROM core.role_bindings rb
		WHERE rb.subject_type='service_account' AND rb.subject_id=sa.id AND (rb.expires_at IS NULL OR rb.expires_at > ` + nowArg + `)
		  AND NOT ((rb.scope_id IS NULL AND ` + g + `)
		       OR (rb.scope_id IS NOT NULL AND EXISTS (SELECT 1 FROM unnest(` + add(mods) + `::text[], ` + add(kinds) + `::text[], ` + add(ids) + `::uuid[]) AS ok(m,k,i)
		            WHERE ok.m=rb.scope_module AND ok.k=rb.scope_kind AND ok.i=rb.scope_id))))`, nil
}

// containsPattern builds an ILIKE "contains" pattern with %, _ and \ escaped (EXT M9): otherwise q=%%% passes the
// IAM-10 three-character minimum and matches every user, turning the directory into a full listing.
func containsPattern(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
}
