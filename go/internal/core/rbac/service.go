package rbac

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

const (
	RoleSuperAdmin = "super_admin"
	RoleOwner      = "owner"
	RoleEditor     = "editor"
	RoleAuditor    = "auditor"
	RoleViewer     = "viewer"
)

var defaultSystemRoles = []struct {
	ID   uuid.UUID
	Code string
	Name string
	Desc string
}{
	{uuid.MustParse("01900000-0000-7000-8000-000000000001"), RoleSuperAdmin, "Super admin", "Toàn quyền hệ thống"},
	{uuid.MustParse("01900000-0000-7000-8000-000000000002"), RoleOwner, "Owner", "Quản trị phạm vi và thành viên"},
	{uuid.MustParse("01900000-0000-7000-8000-000000000003"), RoleEditor, "Editor", "Chỉnh sửa dữ liệu nghiệp vụ"},
	{uuid.MustParse("01900000-0000-7000-8000-000000000004"), RoleAuditor, "Auditor", "Xem và xuất nhật ký kiểm toán"},
	{uuid.MustParse("01900000-0000-7000-8000-000000000005"), RoleViewer, "Viewer", "Chỉ xem dữ liệu"},
}

type regPerm struct {
	Module string
	Perm   module.Permission
}

type scopeEntry struct {
	Module   string
	Provider module.ScopeProvider
}

// ElevationChecker verifies elevated session for sensitive RBAC actions (assigning super_admin).
// Defaults to checking auth.SessionFrom(ctx).
type ElevationChecker func(ctx context.Context) error

// Service implements module.Authz, me.PermissionSource and RBAC CRUD/binding operations.
type Service struct {
	// Plugins marks the permissions of plugins that are not enabled (plugin_disabled) in GET /permissions (P1).
	Plugins plugingate.Gate

	DB       *pgxpool.Pool
	Tx       module.TxRunner
	Audit    module.Audit
	Notify   module.Notifier
	Log      *slog.Logger
	Clock    module.Clock
	PageKey  []byte
	Features func(string) bool
	Elevated ElevationChecker

	mu           sync.RWMutex
	regPerms     []regPerm
	scopesByFull map[string]scopeEntry   // "module.kind" -> entry
	scopesByKind map[string][]scopeEntry // "kind" -> entries
	scopesByMod  map[string][]scopeEntry // "module" -> entries
}

func NewService(db *pgxpool.Pool, tx module.TxRunner, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		DB:           db,
		Tx:           tx,
		Log:          log,
		Clock:        module.ClockFunc(time.Now),
		PageKey:      []byte("webkit-rbac-page-key"),
		scopesByFull: map[string]scopeEntry{},
		scopesByKind: map[string][]scopeEntry{},
		scopesByMod:  map[string][]scopeEntry{},
	}
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now()
	}
	return time.Now()
}

func (s *Service) customRolesEnabled() bool {
	if s.Features != nil {
		return s.Features("custom_roles")
	}
	return true
}

func (s *Service) requireElevated(ctx context.Context) error {
	if s.Elevated != nil {
		return s.Elevated(ctx)
	}
	sess, ok := auth.SessionFrom(ctx)
	if !ok || sess.State != auth.StateActive || !sess.Elevated(s.now()) {
		return apierr.New("reauthentication_required")
	}
	return nil
}

// RegisterScope registers a ScopeProvider (also populated automatically from Registry).
func (s *Service) RegisterScope(mod string, sp module.ScopeProvider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := scopeEntry{Module: mod, Provider: sp}
	full := mod + "." + sp.Kind()
	s.scopesByFull[full] = e
	s.scopesByKind[sp.Kind()] = append(s.scopesByKind[sp.Kind()], e)
	s.scopesByMod[mod] = append(s.scopesByMod[mod], e)
}

func (s *Service) setRegistry(r module.Registry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.regPerms = nil
	s.scopesByFull = map[string]scopeEntry{}
	s.scopesByKind = map[string][]scopeEntry{}
	s.scopesByMod = map[string][]scopeEntry{}
	for _, m := range r.Modules {
		for _, p := range m.Permissions() {
			s.regPerms = append(s.regPerms, regPerm{Module: m.Name(), Perm: p})
		}
	}
	for _, ne := range r.Extensions {
		for _, sp := range ne.Scope {
			e := scopeEntry{Module: ne.Module, Provider: sp}
			full := ne.Module + "." + sp.Kind()
			s.scopesByFull[full] = e
			s.scopesByKind[sp.Kind()] = append(s.scopesByKind[sp.Kind()], e)
			s.scopesByMod[ne.Module] = append(s.scopesByMod[ne.Module], e)
		}
	}
}

func (s *Service) lookupScope(mod, kind string) (scopeEntry, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if mod != "" {
		if e, ok := s.scopesByFull[mod+"."+kind]; ok {
			return e, true
		}
	}
	if list := s.scopesByKind[kind]; len(list) == 1 {
		return list[0], true
	}
	return scopeEntry{}, false
}

func (s *Service) moduleScopes(mod string) []scopeEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]scopeEntry, len(s.scopesByMod[mod]))
	copy(out, s.scopesByMod[mod])
	return out
}

// resolveScopeAncestors returns the scope ID itself plus all ancestor scope IDs declared via ScopeProvider. The result
// is memoized for the rest of the request (module.RequestMemo, reset by rbac writes): an authorization check used to
// ask the provider twice for the same scope (token scope, then the scope bindings), and a provider lookup is a
// database query on the plugin's pool. A lookup that failed is not memoized. Only rbac writes reset the memo: a scope
// the request itself creates, moves or deletes through a ScopeProvider's own tables keeps its earlier ancestors for
// the rest of that request (the next request resolves it again).
func (s *Service) resolveScopeAncestors(ctx context.Context, scope *module.ScopeRef) []uuid.UUID {
	if scope == nil {
		return nil
	}
	memo := module.RequestMemoFrom(ctx)
	k := ancestorsKey{who: memoWho(ctx), scope: *scope}
	if v, ok := memo.Get(k); ok {
		return slices.Clone(v.([]uuid.UUID))
	}
	ids, complete := s.scopeAncestors(ctx, scope)
	if complete {
		memo.Set(k, slices.Clone(ids))
	}
	return ids
}

// scopeAncestors resolves the ancestors; complete is false when the provider failed to return the scope itself.
func (s *Service) scopeAncestors(ctx context.Context, scope *module.ScopeRef) (_ []uuid.UUID, complete bool) {
	ids := []uuid.UUID{scope.ID}
	seen := map[uuid.UUID]bool{scope.ID: true}
	entry, ok := s.lookupScope(scope.Module, scope.Kind)
	if !ok {
		return ids, true
	}
	info, err := entry.Provider.Get(ctx, scope.ID)
	if err != nil || info == nil {
		return ids, errors.Is(err, module.ErrNotFound)
	}
	modEntries := s.moduleScopes(entry.Module)
	// Walk ParentID chain (supporting same-kind or cross-kind parent within the module).
	cur := info
	for depth := 0; depth < 32 && cur != nil && cur.ParentID != nil; depth++ {
		pid := *cur.ParentID
		if seen[pid] {
			break
		}
		seen[pid] = true
		ids = append(ids, pid)
		var next *module.ScopeInfo
		if ni, err := entry.Provider.Get(ctx, pid); err == nil && ni != nil {
			next = ni
		} else {
			for _, me := range modEntries {
				if me.Provider.Kind() == entry.Provider.Kind() {
					continue
				}
				if ni, err := me.Provider.Get(ctx, pid); err == nil && ni != nil {
					next = ni
					break
				}
			}
		}
		cur = next
	}
	// Also parse any UUID segments from ltree Path (e.g. "0190..._....0191...").
	if info.Path != "" {
		for _, seg := range strings.Split(info.Path, ".") {
			cand := strings.ReplaceAll(seg, "_", "-")
			if id, err := uuid.Parse(cand); err == nil && !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	return ids, true
}

// coreMatrix is the default-role matrix of the core permissions (spec 3.3, RBAC-03). Super admin always has everything;
// user/group/role/system:manage are global-only (Super admin only). Editor and Viewer get no core permission.
var coreMatrix = map[string][]string{
	"member:manage": {RoleOwner},
	"audit:read":    {RoleOwner, RoleAuditor},
	"audit:export":  {RoleAuditor},
}

// SyncPermissions upserts registered permissions, ensures the 5 system roles exist, and reconciles default role permissions.
// SyncGroupScopes writes core.machine_group_scopes: the (module, kind) of every registered ScopeProvider that
// implements module.GroupScope. Deleting a group revokes the machine credentials of those kinds on it, and machine
// authentication refuses a credential whose group is gone (migration 202612311000).
func (s *Service) SyncGroupScopes(ctx context.Context) error {
	if s.DB == nil {
		return nil
	}
	var mods, kinds []string
	s.mu.RLock()
	for _, e := range s.scopesByFull {
		if g, ok := e.Provider.(module.GroupScope); ok && g.GroupScope() {
			mods, kinds = append(mods, e.Module), append(kinds, e.Provider.Kind())
		}
	}
	s.mu.RUnlock()
	_, err := s.DB.Exec(ctx, `WITH want AS (SELECT * FROM unnest($1::text[], $2::text[]) AS w(plugin_id, scope_kind)),
 del AS (DELETE FROM core.machine_group_scopes gs WHERE NOT EXISTS
   (SELECT 1 FROM want w WHERE w.plugin_id = gs.plugin_id AND w.scope_kind = gs.scope_kind))
 INSERT INTO core.machine_group_scopes (plugin_id, scope_kind) SELECT plugin_id, scope_kind FROM want ON CONFLICT DO NOTHING`, mods, kinds)
	return err
}

func (s *Service) SyncPermissions(ctx context.Context) error {
	if s.DB == nil {
		return nil
	}
	// Fallback core permissions so isolated tests work even if audit/system/iam components aren't loaded.
	fallback := []regPerm{
		{Module: "iam", Perm: module.Permission{Code: "user:manage", Description: module.I18n{"vi": "Quản lý người dùng", "en": "Manage users"}, GlobalOnly: true}},
		{Module: "iam", Perm: module.Permission{Code: "group:manage", Description: module.I18n{"vi": "Quản lý nhóm", "en": "Manage groups"}, GlobalOnly: true}},
		{Module: "rbac", Perm: module.Permission{Code: "role:manage", Description: module.I18n{"vi": "Quản lý vai trò", "en": "Manage roles"}, GlobalOnly: true}},
		{Module: "rbac", Perm: module.Permission{Code: "member:manage", Description: module.I18n{"vi": "Quản lý phân quyền và thành viên", "en": "Manage role bindings and members"}, DefaultRoles: []string{RoleOwner}}},
		{Module: "audit", Perm: module.Permission{Code: "audit:read", Description: module.I18n{"vi": "Xem nhật ký kiểm toán", "en": "Read audit logs"}, DefaultRoles: []string{RoleOwner, RoleAuditor}}},
		{Module: "audit", Perm: module.Permission{Code: "audit:export", Description: module.I18n{"vi": "Xuất nhật ký kiểm toán", "en": "Export audit logs"}, DefaultRoles: []string{RoleAuditor}}},
		{Module: "system", Perm: module.Permission{Code: "system:manage", Description: module.I18n{"vi": "Quản trị hệ thống", "en": "Manage system settings"}, GlobalOnly: true}},
	}

	s.mu.RLock()
	perms := append([]regPerm(nil), s.regPerms...)
	s.mu.RUnlock()

	seen := map[string]bool{}
	for _, p := range perms {
		seen[p.Perm.Code] = true
	}
	for _, fb := range fallback {
		if !seen[fb.Perm.Code] {
			perms = append(perms, fb)
			seen[fb.Perm.Code] = true
		}
	}

	return s.withTx(ctx, func(tx pgx.Tx) error {
		// S4: one replica syncs at a time during a rolling deploy; the others wait, then find nothing to change.
		if _, err := tx.Exec(ctx, `INSERT INTO core.locks (name) VALUES ('rbac.sync_permissions') ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`); err != nil {
			return err
		}
		q := store.New(tx)
		roleIDs := map[string]uuid.UUID{}
		for _, r := range defaultSystemRoles {
			code := r.Code
			var id uuid.UUID
			// Only write when the system role is missing or not yet flagged is_system (no-op row rewrite avoided).
			err := tx.QueryRow(ctx, `SELECT id FROM core.roles WHERE code = $1 AND is_system`, code).Scan(&id)
			if db.IsNoRows(err) {
				id, err = q.UpsertSystemRole(ctx, store.UpsertSystemRoleParams{ID: r.ID, Code: &code, Name: r.Name, Description: r.Desc})
			}
			if err != nil {
				return err
			}
			roleIDs[r.Code] = id
		}

		for _, rp := range perms {
			desc, _ := json.Marshal(rp.Perm.Description)
			if len(desc) == 0 || string(desc) == "null" {
				desc = []byte("{}")
			}
			dr := rp.Perm.DefaultRoles
			if dr == nil {
				dr = []string{}
			}
			if err := q.UpsertPermission(ctx, store.UpsertPermissionParams{
				Code: rp.Perm.Code, Description: desc, Module: rp.Module, IsGlobalOnly: rp.Perm.GlobalOnly, DefaultRoles: dr,
			}); err != nil {
				return err
			}
		}

		// Reconcile system role permissions from all permissions currently in core.permissions.
		all, err := q.ListPermissionDefaults(ctx)
		if err != nil {
			return err
		}

		// Desired (role, permission) pairs, then apply only the difference (S4: no delete-and-reinsert on every pod start).
		type pair struct {
			role uuid.UUID
			code string
		}
		want := map[pair]bool{}
		for _, pr := range all {
			// Super admin always receives every permission (RBAC-03).
			want[pair{roleIDs[RoleSuperAdmin], pr.Code}] = true
			if pr.IsGlobalOnly {
				continue
			}
			defaults := pr.DefaultRoles
			if cd, ok := coreMatrix[pr.Code]; ok {
				defaults = cd // the core permission matrix is fixed by spec 3.3 (RBAC-03), modules cannot change it
			}
			for _, d := range defaults {
				rc := strings.ToLower(strings.TrimSpace(d))
				if rid, ok := roleIDs[rc]; ok && rc != RoleSuperAdmin {
					want[pair{rid, pr.Code}] = true
				}
			}
		}
		ids := make([]uuid.UUID, 0, len(roleIDs))
		for _, id := range roleIDs {
			ids = append(ids, id)
		}
		rows, err := tx.Query(ctx, `SELECT role_id, permission_code FROM core.role_permissions WHERE role_id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		have := map[pair]bool{}
		for rows.Next() {
			var p pair
			if err := rows.Scan(&p.role, &p.code); err != nil {
				rows.Close()
				return err
			}
			have[p] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for p := range have {
			if !want[p] {
				if _, err := tx.Exec(ctx, `DELETE FROM core.role_permissions WHERE role_id = $1 AND permission_code = $2`, p.role, p.code); err != nil {
					return err
				}
			}
		}
		for p := range want {
			if !have[p] {
				if err := q.GrantRolePermission(ctx, store.GrantRolePermissionParams{RoleID: p.role, PermissionCode: p.code}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (s *Service) withTx(ctx context.Context, fn func(pgx.Tx) error) error {
	defer module.RequestMemoFrom(ctx).Reset() // bindings/roles may change in fn: drop memoized authz of this request
	if s.Tx != nil {
		return s.Tx.WithTx(ctx, fn)
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) auditInTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
	if s.Audit == nil {
		return nil
	}
	return s.Audit.InTx(ctx, tx, e)
}

// Check implements module.Authz (RBAC-01, RBAC-05, RBAC-06, AUTH-15).
func (s *Service) Check(ctx context.Context, perm string, scope *module.ScopeRef) error {
	memo := module.RequestMemoFrom(ctx)
	if memo == nil {
		return s.check(ctx, perm, scope)
	}
	k := checkKey{who: memoWho(ctx), perm: perm}
	if scope != nil {
		k.scope, k.hasScope = *scope, true
	}
	if v, ok := memo.Get(k); ok {
		if v == nil {
			return nil
		}
		return v.(*module.PermissionError)
	}
	err := s.check(ctx, perm, scope)
	var pe *module.PermissionError
	switch {
	case err == nil:
		memo.Set(k, nil)
	case errors.As(err, &pe):
		memo.Set(k, pe)
	}
	return err // other (infrastructure) errors are never memoized
}

func (s *Service) check(ctx context.Context, perm string, scope *module.ScopeRef) error {
	actor, ok := module.ActorFrom(ctx)
	if !ok {
		return &module.PermissionError{Permission: perm}
	}
	// Intersect with API token restrictions when authenticated via Bearer token (AUTH-15).
	if tok, hasTok := auth.TokenFrom(ctx); hasTok && tok != nil {
		if !slices.Contains(tok.Permissions, perm) {
			return &module.PermissionError{Permission: perm}
		}
		// A machine request on its own credential scope: the authentication of this request already found the exact
		// binding of this service account with perm on this scope (auth.TokenInfo.MachineScope), a narrower match than
		// the lookup below; core_api.machine_require re-checks it in the plugin transaction.
		if m := tok.MachineScope; m != nil && scope != nil && *scope == *m && actor.SubjectType == tok.OwnerType && actor.ID == tok.OwnerID {
			return nil
		}
		if tok.ScopeID != nil {
			if scope == nil {
				return &module.PermissionError{Permission: perm}
			}
			if tok.ScopeModule != "" && scope.Module != "" && tok.ScopeModule != scope.Module {
				return &module.PermissionError{Permission: perm}
			}
			ancestors := s.resolveScopeAncestors(ctx, scope)
			if !slices.Contains(ancestors, *tok.ScopeID) {
				return &module.PermissionError{Permission: perm}
			}
		}
	}

	now := s.now()
	var ancIDs []uuid.UUID
	var scopeMod string
	if scope != nil {
		scopeMod = scope.Module
		if scopeMod == "" {
			if entry, ok := s.lookupScope("", scope.Kind); ok {
				scopeMod = entry.Module
			}
		}
		ancIDs = s.resolveScopeAncestors(ctx, scope)
	}

	allowed, err := s.checkSubject(ctx, actor.SubjectType, actor.ID, perm, scopeMod, ancIDs, now)
	if err != nil {
		return err
	}
	if !allowed {
		return &module.PermissionError{Permission: perm}
	}
	return nil
}

func (s *Service) checkSubject(ctx context.Context, subjectType string, subjectID uuid.UUID, perm, scopeMod string, ancIDs []uuid.UUID, now time.Time) (bool, error) {
	if s.DB == nil {
		return false, errors.New("rbac db not configured")
	}
	q := store.New(s.DB)
	if subjectType == "user" {
		if len(ancIDs) == 0 {
			return auth.CachedPerm(ctx, subjectID, "global|"+perm, func() (bool, error) {
				return q.UserHasGlobalPerm(ctx, store.UserHasGlobalPermParams{Perm: perm, Now: now, UserID: subjectID})
			})
		}
		return q.UserHasPermInScopes(ctx, store.UserHasPermInScopesParams{Perm: perm, Now: now, ScopeModule: scopeMod, ScopeIds: ancIDs, UserID: subjectID})
	}

	// service_account (no group memberships)
	if len(ancIDs) == 0 {
		return q.SubjectHasGlobalPerm(ctx, store.SubjectHasGlobalPermParams{Perm: perm, SubjectType: subjectType, SubjectID: subjectID, Now: now})
	}
	return q.SubjectHasPermInScopes(ctx, store.SubjectHasPermInScopesParams{
		Perm: perm, SubjectType: subjectType, SubjectID: subjectID, Now: now, ScopeModule: scopeMod, ScopeIds: ancIDs,
	})
}

// ScopeFilter implements module.Authz (RBAC-06).
// scopeKind may be "kind" or "module.kind".
func (s *Service) ScopeFilter(ctx context.Context, perm, scopeKind string) (module.ScopeSet, error) {
	memo := module.RequestMemoFrom(ctx)
	k := scopeKey{who: memoWho(ctx), perm: perm, kind: scopeKind}
	if v, ok := memo.Get(k); ok {
		set := v.(module.ScopeSet)
		set.IDs = slices.Clone(set.IDs)
		return set, nil
	}
	set, err := s.scopeFilter(ctx, perm, scopeKind)
	if err == nil && memo != nil {
		c := set
		c.IDs = slices.Clone(set.IDs)
		memo.Set(k, c)
	}
	return set, err
}

func (s *Service) scopeFilter(ctx context.Context, perm, scopeKind string) (module.ScopeSet, error) {
	actor, ok := module.ActorFrom(ctx)
	if !ok {
		return module.ScopeSet{}, nil
	}
	tok, hasTok := auth.TokenFrom(ctx)
	if hasTok && tok != nil {
		if !slices.Contains(tok.Permissions, perm) {
			return module.ScopeSet{}, nil
		}
	}

	var scopeMod, kind string
	if m, k, ok := strings.Cut(scopeKind, "."); ok {
		scopeMod, kind = m, k
	} else {
		kind = scopeKind
		if e, ok := s.lookupScope("", kind); ok {
			scopeMod = e.Module
		}
	}

	now := s.now()
	hasGlobal, err := s.checkSubject(ctx, actor.SubjectType, actor.ID, perm, "", nil, now)
	if err != nil {
		return module.ScopeSet{}, err
	}
	if hasGlobal {
		if hasTok && tok != nil && tok.ScopeID != nil {
			if tok.ScopeModule != "" && scopeMod != "" && tok.ScopeModule != scopeMod {
				return module.ScopeSet{}, nil
			}
			return module.ScopeSet{All: false, IDs: []uuid.UUID{*tok.ScopeID}}, nil
		}
		return module.ScopeSet{All: true}, nil
	}

	// Collect all scoped bindings for this subject granting perm within scopeMod (or matching scope_kind).
	var ids []uuid.UUID
	q := store.New(s.DB)
	if actor.SubjectType == "user" {
		ids, err = auth.CachedScopeIDs(ctx, actor.ID, perm+"|"+scopeMod+"|"+kind, func() ([]uuid.UUID, error) {
			return q.UserScopeIDs(ctx, store.UserScopeIDsParams{Perm: perm, Now: now, ScopeModule: scopeMod, ScopeKind: kind, UserID: actor.ID})
		})
	} else {
		ids, err = q.SubjectScopeIDs(ctx, store.SubjectScopeIDsParams{Perm: perm, SubjectType: actor.SubjectType, SubjectID: actor.ID, Now: now, ScopeModule: scopeMod, ScopeKind: kind})
	}
	if err != nil {
		return module.ScopeSet{}, err
	}

	if hasTok && tok != nil && tok.ScopeID != nil {
		if tok.ScopeModule != "" && scopeMod != "" && tok.ScopeModule != scopeMod {
			return module.ScopeSet{}, nil
		}
		// Keep scopes that are equal to or descendants of tok.ScopeID, or if tok.ScopeID is a descendant of a bound scope keep tok.ScopeID.
		var filtered []uuid.UUID
		tokAnc := s.resolveScopeAncestors(ctx, &module.ScopeRef{Module: scopeMod, Kind: kind, ID: *tok.ScopeID})
		tokCovered := false
		for _, bid := range ids {
			if slices.Contains(tokAnc, bid) {
				tokCovered = true
				break
			}
		}
		if tokCovered {
			filtered = []uuid.UUID{*tok.ScopeID}
		} else {
			for _, bid := range ids {
				bAnc := s.resolveScopeAncestors(ctx, &module.ScopeRef{Module: scopeMod, Kind: kind, ID: bid})
				if slices.Contains(bAnc, *tok.ScopeID) {
					filtered = append(filtered, bid)
				}
			}
		}
		ids = filtered
	}
	return module.ScopeSet{All: false, IDs: ids}, nil
}

// ScopeSQL combines ScopeFilter with the registered ScopeProvider.Condition for SQL list queries (RBAC-06).
func (s *Service) ScopeSQL(ctx context.Context, perm, scopeKind, column string, argStart int) (string, []any, error) {
	set, err := s.ScopeFilter(ctx, perm, scopeKind)
	if err != nil {
		return "", nil, err
	}
	if set.All {
		return "TRUE", nil, nil
	}
	if len(set.IDs) == 0 {
		return "FALSE", nil, nil
	}
	mod, kind := "", scopeKind
	if m, k, ok := strings.Cut(scopeKind, "."); ok {
		mod, kind = m, k
	}
	if entry, ok := s.lookupScope(mod, kind); ok {
		cond, args := entry.Provider.Condition(column, set.IDs, argStart)
		return cond, args, nil
	}
	return fmt.Sprintf("%s = ANY($%d)", column, argStart), []any{set.IDs}, nil
}

// TokenScope resolves the scope a scope-locked API token in ctx is bound to as a full ScopeRef (module, kind, id).
// The token stores only scope_module and scope_id, so the kind is found by asking the module's registered
// ScopeProviders (all providers when scope_module is empty) which one knows the id. Returns (nil, true) when ctx holds
// no token or an unscoped token, and (nil, false) when the scope cannot be resolved to exactly one kind (callers fail
// closed).
func (s *Service) TokenScope(ctx context.Context) (*module.ScopeRef, bool) {
	tok, ok := auth.TokenFrom(ctx)
	if !ok || tok == nil || tok.ScopeID == nil {
		return nil, true
	}
	var entries []scopeEntry
	if tok.ScopeModule != "" {
		entries = s.moduleScopes(tok.ScopeModule)
	} else {
		s.mu.RLock()
		for _, list := range s.scopesByMod {
			entries = append(entries, list...)
		}
		s.mu.RUnlock()
	}
	var found *module.ScopeRef
	for _, e := range entries {
		info, err := e.Provider.Get(ctx, *tok.ScopeID)
		if err != nil || info == nil {
			continue
		}
		if found != nil {
			if found.Module == e.Module && found.Kind == e.Provider.Kind() {
				continue // same provider registered twice
			}
			return nil, false // the id names objects of two kinds: ambiguous
		}
		found = &module.ScopeRef{Module: e.Module, Kind: e.Provider.Kind(), ID: *tok.ScopeID}
	}
	return found, found != nil
}

// HasAnyScopePermission returns true if the actor holds perm globally or on at least one scope.
func (s *Service) HasAnyScopePermission(ctx context.Context, perm string) (bool, error) {
	memo := module.RequestMemoFrom(ctx)
	k := anyKey{who: memoWho(ctx), perm: perm}
	if v, ok := memo.Get(k); ok {
		return v.(bool), nil
	}
	ok, err := s.hasAnyScopePermission(ctx, perm)
	if err == nil {
		memo.Set(k, ok)
	}
	return ok, err
}

func (s *Service) hasAnyScopePermission(ctx context.Context, perm string) (bool, error) {
	actor, ok := module.ActorFrom(ctx)
	if !ok {
		return false, nil
	}
	if tok, hasTok := auth.TokenFrom(ctx); hasTok && tok != nil {
		if !slices.Contains(tok.Permissions, perm) {
			return false, nil
		}
		if tok.ScopeID != nil {
			return s.tokenScopeReaches(ctx, actor, tok, perm)
		}
	}
	now := s.now()
	q := store.New(s.DB)
	if actor.SubjectType == "user" {
		return auth.CachedPerm(ctx, actor.ID, "any|"+perm, func() (bool, error) {
			return q.UserHasPermAnywhere(ctx, store.UserHasPermAnywhereParams{Perm: perm, Now: now, UserID: actor.ID})
		})
	}
	return q.SubjectHasPermAnywhere(ctx, store.SubjectHasPermAnywhereParams{Perm: perm, SubjectType: actor.SubjectType, SubjectID: actor.ID, Now: now})
}

// tokenScopeReaches is hasAnyScopePermission for a scope-locked token: "anywhere" ends at the token's scope, whatever its
// owner holds elsewhere (EXTERNAL-7 #3).
func (s *Service) tokenScopeReaches(ctx context.Context, actor module.Actor, tok *auth.TokenInfo, perm string) (bool, error) {
	ok, err := s.checkSubject(ctx, actor.SubjectType, actor.ID, perm, tok.ScopeModule, []uuid.UUID{*tok.ScopeID}, s.now())
	if err != nil || ok {
		return ok, err
	}
	for _, full := range s.scopeKinds() { // held above the token's scope, or on a scope below it
		set, err := s.ScopeFilter(ctx, perm, full)
		if err != nil {
			return false, err
		}
		if set.All || len(set.IDs) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// scopeKinds lists the registered scope kinds as "module.kind".
func (s *Service) scopeKinds() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	kinds := make([]string, 0, len(s.scopesByFull))
	for full := range s.scopesByFull {
		kinds = append(kinds, full)
	}
	return kinds
}

// IsAdminUser reports whether userID holds super_admin or any global-only admin permission (for auth SEC-05).
func (s *Service) IsAdminUser(ctx context.Context, userID uuid.UUID) (bool, error) {
	return store.New(s.DB).UserIsAdmin(ctx, store.UserIsAdminParams{Now: s.now(), UserID: userID})
}

// ScopeRefView is the API representation of a scope (spec section 9).
type ScopeRefView struct {
	Module string    `json:"module"`
	Type   string    `json:"type"`
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name,omitempty"`
	Path   string    `json:"path,omitempty"`
}

// DescribeScope is the ScopeRef view (module, type, id, name, path) of scope, naming it through the module's
// ScopeProvider when one is registered (GET /me/permissions echoes the requested scope with it).
func (s *Service) DescribeScope(ctx context.Context, scope *module.ScopeRef) *ScopeRefView {
	if scope == nil {
		return nil
	}
	return s.describeScope(ctx, scope.Module, scope.Kind, scope.ID)
}

func (s *Service) describeScope(ctx context.Context, mod, kind string, id uuid.UUID) *ScopeRefView {
	v := &ScopeRefView{Module: mod, Type: kind, ID: id}
	if entry, ok := s.lookupScope(mod, kind); ok {
		if info, err := entry.Provider.Get(ctx, id); err == nil && info != nil {
			v.Name = info.Name
			v.Path = info.Path
		}
	}
	return v
}

// nameScopes fills Name/Path of many scope views with one ScopeProvider call per (module, kind): BatchGet when the
// provider implements module.ScopeBatchGetter, else Get per distinct id (L1: no N+1 per listed binding).
func (s *Service) nameScopes(ctx context.Context, views []*ScopeRefView) {
	type mk struct{ mod, kind string }
	groups := map[mk][]*ScopeRefView{}
	for _, v := range views {
		if v != nil {
			groups[mk{v.Module, v.Type}] = append(groups[mk{v.Module, v.Type}], v)
		}
	}
	for k, vs := range groups {
		entry, ok := s.lookupScope(k.mod, k.kind)
		if !ok {
			continue
		}
		ids := make([]uuid.UUID, 0, len(vs))
		seen := map[uuid.UUID]bool{}
		for _, v := range vs {
			if !seen[v.ID] {
				seen[v.ID] = true
				ids = append(ids, v.ID)
			}
		}
		infos, err := module.GetScopes(ctx, entry.Provider, ids)
		if err != nil {
			continue // names are best effort, as in describeScope
		}
		for _, v := range vs {
			if info := infos[v.ID]; info != nil {
				v.Name, v.Path = info.Name, info.Path
			}
		}
	}
}

// nameSubjects fills SubjectName for a page of bindings with one query. A subject that no longer exists keeps an empty
// name (the field is then omitted).
func (s *Service) nameSubjects(ctx context.Context, views []*RoleBindingView) error {
	if len(views) == 0 {
		return nil
	}
	p := store.SubjectNamesParams{UserIds: []uuid.UUID{}, GroupIds: []uuid.UUID{}, ServiceAccountIds: []uuid.UUID{}}
	for _, v := range views {
		switch v.SubjectType {
		case "user":
			p.UserIds = append(p.UserIds, v.SubjectID)
		case "group":
			p.GroupIds = append(p.GroupIds, v.SubjectID)
		case "service_account":
			p.ServiceAccountIds = append(p.ServiceAccountIds, v.SubjectID)
		}
	}
	rows, err := store.New(s.DB).SubjectNames(ctx, p)
	if err != nil {
		return err
	}
	names := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	for _, v := range views {
		v.SubjectName = names[v.SubjectID]
	}
	return nil
}

// EffectiveGrant represents one source line for IAM-06 / RBAC-08.
type EffectiveGrant struct {
	Role        RoleSummary    `json:"role"`
	Permissions []string       `json:"permissions"`
	Scope       *ScopeRefView  `json:"scope,omitempty"`
	Via         map[string]any `json:"via"`
	ExpiresAt   *time.Time     `json:"expires_at,omitempty"`
}

type RoleSummary struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code,omitempty"`
	Name     string    `json:"name"`
	IsSystem bool      `json:"is_system"`
}

// EffectivePermissionsForSubject computes all active permission grants for a user or service account (IAM-06).
func (s *Service) EffectivePermissionsForSubject(ctx context.Context, subjectType string, subjectID uuid.UUID, scope *module.ScopeRef) ([]EffectiveGrant, error) {
	return s.effectivePermissions(ctx, subjectType, subjectID, scope, nil)
}

// VisibleEffectivePermissions is EffectivePermissionsForSubject as seen by the caller (M4, RBAC-06/SEC-09): a grant
// is listed only when the caller holds member:manage globally or at the grant's scope (the rule of GET
// /role-bindings), filtered in SQL. hidden is the number of other grants: counted, never named.
func (s *Service) VisibleEffectivePermissions(ctx context.Context, subjectType string, subjectID uuid.UUID, scope *module.ScopeRef) (grants []EffectiveGrant, hidden int64, err error) {
	all, visible, err := s.memberManageScopes(ctx)
	if err != nil {
		return nil, 0, err
	}
	if all {
		grants, err = s.effectivePermissions(ctx, subjectType, subjectID, scope, nil)
		return grants, 0, err
	}
	if visible == nil {
		visible = []uuid.UUID{}
	}
	grants, err = s.effectivePermissions(ctx, subjectType, subjectID, scope, visible)
	if err != nil {
		return nil, 0, err
	}
	scopeMod, ancIDs := s.effectiveScope(ctx, scope)
	hidden, err = store.New(s.DB).CountHiddenEffectiveGrants(ctx, store.CountHiddenEffectiveGrantsParams{
		Now: s.now(), SubjectType: subjectType, SubjectID: subjectID, Scoped: scope != nil, ScopeModule: scopeMod,
		ScopeIds: ancIDs, VisibleIds: visible})
	return grants, hidden, err
}

// memberManageScopes is the caller's member:manage reach: all for a global holder, else the scope ids where it is
// held (registered scope kinds via ScopeFilter, else the raw scoped bindings).
func (s *Service) memberManageScopes(ctx context.Context) (all bool, ids []uuid.UUID, err error) {
	if s.Check(ctx, "member:manage", nil) == nil {
		return true, nil, nil
	}
	for _, full := range s.scopeKinds() {
		set, err := s.ScopeFilter(ctx, "member:manage", full)
		if err != nil {
			return false, nil, err // fail closed: no partial scope set
		}
		ids = append(ids, set.IDs...)
	}
	if len(ids) == 0 {
		// No ScopeProvider registered: read the raw scoped bindings.
		if actor, ok := module.ActorFrom(ctx); ok {
			raw, err := store.New(s.DB).ScopeMembersWithPerm(ctx, store.ScopeMembersWithPermParams{Now: s.now(), UserID: actor.ID})
			if err != nil {
				return false, nil, err
			}
			tok, _ := auth.TokenFrom(ctx)
			for _, id := range raw {
				// The raw bindings are the owner's: a token adds its own limits (EXTERNAL-7 #3).
				if tok != nil && (!slices.Contains(tok.Permissions, "member:manage") || (tok.ScopeID != nil && id != *tok.ScopeID)) {
					continue
				}
				ids = append(ids, id)
			}
		}
	}
	return false, ids, nil
}

// effectiveScope resolves the ?scope= narrowing of an effective-permissions query: the scope module and the ids of
// the scope and its ancestors.
func (s *Service) effectiveScope(ctx context.Context, scope *module.ScopeRef) (scopeMod string, ancIDs []uuid.UUID) {
	if scope == nil {
		return "", nil
	}
	scopeMod = scope.Module
	if scopeMod == "" {
		if e, ok := s.lookupScope("", scope.Kind); ok {
			scopeMod = e.Module
		}
	}
	return scopeMod, s.resolveScopeAncestors(ctx, scope)
}

// effectivePermissions lists the active grants of a subject; visible non-nil keeps only grants at those scope ids.
func (s *Service) effectivePermissions(ctx context.Context, subjectType string, subjectID uuid.UUID, scope *module.ScopeRef, visible []uuid.UUID) ([]EffectiveGrant, error) {
	now := s.now()
	scopeMod, ancIDs := s.effectiveScope(ctx, scope)
	restricted := visible != nil

	q := store.New(s.DB)
	var grants []effRow
	if subjectType == "user" {
		rows, err := q.UserEffectiveGrants(ctx, store.UserEffectiveGrantsParams{UserID: subjectID, Now: now, Scoped: scope != nil, ScopeModule: scopeMod, ScopeIds: ancIDs,
			Restricted: restricted, VisibleIds: visible})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			grants = append(grants, effRow{r.BindingID, r.RoleID, r.RoleCode, r.RoleName, r.IsSystem, r.ScopeModule, r.ScopeKind, r.ScopeID,
				r.BindingExpiresAt, r.SubjectType, r.GroupID, r.GroupName, r.MemberExpiresAt, r.Permissions})
		}
	} else {
		rows, err := q.SubjectEffectiveGrants(ctx, store.SubjectEffectiveGrantsParams{SubjectType: subjectType, SubjectID: subjectID, Now: now, Scoped: scope != nil, ScopeModule: scopeMod, ScopeIds: ancIDs,
			Restricted: restricted, VisibleIds: visible})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			grants = append(grants, effRow{r.BindingID, r.RoleID, r.RoleCode, r.RoleName, r.IsSystem, r.ScopeModule, r.ScopeKind, r.ScopeID,
				r.BindingExpiresAt, r.SubjectType, nil, "", nil, r.Permissions})
		}
	}

	out := []EffectiveGrant{}
	var views []*ScopeRefView
	for _, g := range grants {
		bindID, roleID, roleCode, roleName, isSys := g.bindID, g.roleID, g.roleCode, g.roleName, g.isSys
		sm, sk, sid, gid, bExp, gmExp := g.sm, g.sk, g.sid, g.gid, g.bExp, g.gmExp
		subjType, groupName, perms := g.subjType, g.groupName, g.perms
		sort.Strings(perms)
		via := map[string]any{"type": "direct", "binding_id": bindID}
		if subjType == "group" && gid != nil {
			via = map[string]any{"type": "group", "binding_id": bindID, "group_id": *gid, "group_name": groupName}
		}
		var scView *ScopeRefView
		if sm != nil && sk != nil && sid != nil {
			scView = &ScopeRefView{Module: *sm, Type: *sk, ID: *sid} // named in one batch below
			views = append(views, scView)
			if scope != nil && *sid != scope.ID {
				via["inherited"] = true
			}
		} else if scope != nil {
			via["inherited"] = true
		}
		exp := earlierTime(bExp, gmExp)
		out = append(out, EffectiveGrant{
			Role:        RoleSummary{ID: roleID, Code: roleCode, Name: roleName, IsSystem: isSys},
			Permissions: perms,
			Scope:       scView,
			Via:         via,
			ExpiresAt:   exp,
		})
	}
	s.nameScopes(ctx, views)
	return out, nil
}

// effRow is one binding row of an effective-permission query, whichever subject kind produced it.
type effRow struct {
	bindID, roleID     uuid.UUID
	roleCode, roleName string
	isSys              bool
	sm, sk             *string
	sid                *uuid.UUID
	bExp               *time.Time
	subjType           string
	gid                *uuid.UUID
	groupName          string
	gmExp              *time.Time
	perms              []string
}

func earlierTime(a, b *time.Time) *time.Time {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.Before(*b) {
		return a
	}
	return b
}

// EffectivePermissions implements me.PermissionSource for GET /me/permissions (RBAC-08).
func (s *Service) EffectivePermissions(ctx context.Context, scope *module.ScopeRef) ([]string, []map[string]any, error) {
	actor, ok := module.ActorFrom(ctx)
	if !ok {
		return []string{}, []map[string]any{}, nil
	}
	tok, hasTok := auth.TokenFrom(ctx)
	if hasTok && tok != nil && tok.ScopeID != nil {
		if scope == nil {
			return []string{}, []map[string]any{}, nil
		}
		anc := s.resolveScopeAncestors(ctx, scope)
		if !slices.Contains(anc, *tok.ScopeID) {
			return []string{}, []map[string]any{}, nil
		}
	}

	grants, err := s.EffectivePermissionsForSubject(ctx, actor.SubjectType, actor.ID, scope)
	if err != nil {
		return nil, nil, err
	}
	permSet := map[string]bool{}
	sources := make([]map[string]any, 0, len(grants))
	for _, g := range grants {
		// When scope is nil, only global bindings grant system-wide permissions.
		if scope == nil && g.Scope != nil {
			continue
		}
		var eff []string
		for _, p := range g.Permissions {
			if hasTok && tok != nil && !slices.Contains(tok.Permissions, p) {
				continue
			}
			permSet[p] = true
			eff = append(eff, p)
		}
		if len(eff) == 0 && len(g.Permissions) > 0 && hasTok {
			continue
		}
		src := map[string]any{"role": g.Role, "permissions": eff, "via": g.Via}
		if g.Scope != nil {
			src["scope"] = g.Scope
		}
		if g.ExpiresAt != nil {
			src["expires_at"] = g.ExpiresAt
		}
		sources = append(sources, src)
	}
	perms := make([]string, 0, len(permSet))
	for p := range permSet {
		perms = append(perms, p)
	}
	sort.Strings(perms)
	return perms, sources, nil
}

// CleanScopeBindings removes all bindings attached to a deleted/archived scope (spec 7.2).
func (s *Service) CleanScopeBindings(ctx context.Context, tx pgx.Tx, scopeModule, scopeKind string, scopeID uuid.UUID) (int64, error) {
	n, err := store.New(tx).DeleteScopeBindings(ctx, store.DeleteScopeBindingsParams{ScopeModule: &scopeModule, ScopeKind: &scopeKind, ScopeID: &scopeID})
	if err != nil {
		return 0, err
	}
	if n > 0 {
		if err := s.auditInTx(ctx, tx, module.AuditEntry{
			Action:     "role_binding.scope_cleaned",
			TargetType: "scope",
			TargetID:   scopeID,
			Changes:    map[string]any{"module": scopeModule, "kind": scopeKind, "deleted_count": n},
		}); err != nil {
			return 0, err
		}
	}
	return n, nil
}
