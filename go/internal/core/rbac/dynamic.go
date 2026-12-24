package rbac

// Hand-written SQL kept out of the sqlc store on purpose: the three list endpoints (permissions, roles, role bindings)
// build their WHERE clause from optional filters at runtime and page with a keyset seek whose ORDER BY and row
// comparison come from pagination.SortCol, none of which sqlc can express as a static query.

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// listFilter accumulates AND-ed predicates and their bind arguments.
type listFilter struct {
	where []string
	args  []any
}

func newListFilter(args ...any) *listFilter { return &listFilter{where: []string{"TRUE"}, args: args} }

func (f *listFilter) add(v any) string {
	f.args = append(f.args, v)
	return "$" + itoa(len(f.args))
}

func (f *listFilter) and(cond string) { f.where = append(f.where, cond) }

func (f *listFilter) cond() string { return strings.Join(f.where, " AND ") }

var (
	permissionSort = []pagination.SortCol{{Expr: "module", Type: "text"}, {Expr: "code", Type: "text"}}
	roleSort       = []pagination.SortCol{{Expr: "r.is_system", Type: "boolean", Desc: true}, {Expr: "lower(r.name)", Type: "text"}, {Expr: "r.id", Type: "uuid"}}
	bindingSort    = []pagination.SortCol{{Expr: "rb.created_at", Type: "timestamptz", Desc: true}, {Expr: "rb.id", Type: "uuid"}}
)

// keysetPage is the result of one keyset-paged list query: up to limit+1 items with their sort keys.
type keysetPage[T any] struct {
	Items []T
	Keys  [][]*string
	Total int
	// Hidden is hidden_count (M4): rows matching the filter outside the caller's scope; nil when not requested.
	Hidden *int64
}

func (s *Service) queryPermissions(ctx context.Context, modFilter, search string, limit int, after []*string, includeTotal bool) (*keysetPage[PermissionView], error) {
	f := newListFilter()
	if modFilter != "" {
		f.and("module = " + f.add(modFilter))
	}
	if search != "" {
		f.and("code ILIKE " + f.add(containsPattern(search)))
	}
	cond := f.cond()
	pg := &keysetPage[PermissionView]{}
	if includeTotal {
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.permissions WHERE `+cond, f.args...).Scan(&pg.Total); err != nil {
			return nil, err
		}
	}
	seek := pagination.KeysetWhere(permissionSort, after, f.add)
	rows, err := s.DB.Query(ctx, `
		SELECT code, description, module, is_global_only`+pagination.SelectKeys(permissionSort)+`
		FROM core.permissions
		WHERE (`+cond+`) AND `+seek+`
		ORDER BY `+pagination.OrderBy(permissionSort)+`
		LIMIT `+f.add(limit+1), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PermissionView
		var desc []byte
		kv := make([]*string, len(permissionSort))
		dest := []any{&p.Code, &desc, &p.Module, &p.IsGlobalOnly}
		for i := range kv {
			dest = append(dest, &kv[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		p.Description = besteffort.Decode[module.I18n](ctx, "permission.description", desc, "permission", p.Code)
		if p.Description == nil {
			p.Description = module.I18n{}
		}
		if g := s.Plugins; g != nil && g.IsPlugin(p.Module) {
			off := !g.Active(p.Module)
			p.Plugin, p.PluginDisabled = p.Module, &off
		}
		pg.Items = append(pg.Items, p)
		pg.Keys = append(pg.Keys, kv)
	}
	return pg, rows.Err()
}

func (s *Service) queryRoles(ctx context.Context, search string, isSystem *bool, limit int, after []*string, includeTotal bool) (*keysetPage[RoleView], error) {
	f := newListFilter()
	if search != "" {
		f.and("r.name ILIKE " + f.add(containsPattern(search)))
	}
	if isSystem != nil {
		f.and("r.is_system = " + f.add(*isSystem))
	}
	cond := f.cond()
	pg := &keysetPage[RoleView]{}
	if includeTotal {
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.roles r WHERE `+cond, f.args...).Scan(&pg.Total); err != nil {
			return nil, err
		}
	}
	seek := pagination.KeysetWhere(roleSort, after, f.add)
	rows, err := s.DB.Query(ctx, `
		SELECT r.id, COALESCE(r.code,''), r.name, r.description, r.is_system, r.version, r.created_at, r.updated_at,
		       COALESCE(array_agg(rp.permission_code ORDER BY rp.permission_code) FILTER (WHERE rp.permission_code IS NOT NULL), '{}')`+pagination.SelectKeys(roleSort)+`
		FROM core.roles r
		LEFT JOIN core.role_permissions rp ON rp.role_id = r.id
		WHERE (`+cond+`) AND `+seek+`
		GROUP BY r.id
		ORDER BY `+pagination.OrderBy(roleSort)+`
		LIMIT `+f.add(limit+1), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rv RoleView
		kv := make([]*string, len(roleSort))
		dest := []any{&rv.ID, &rv.Code, &rv.Name, &rv.Description, &rv.IsSystem, &rv.Version, &rv.CreatedAt, &rv.UpdatedAt, &rv.Permissions}
		for i := range kv {
			dest = append(dest, &kv[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if rv.Permissions == nil {
			rv.Permissions = []string{}
		}
		pg.Items = append(pg.Items, rv)
		pg.Keys = append(pg.Keys, kv)
	}
	return pg, rows.Err()
}

// bindingFilter is the parsed filter of GET /role-bindings.
type bindingFilter struct {
	Global          bool
	Scope           *module.ScopeRef
	Inherited       bool
	AncestorIDs     []uuid.UUID
	RestrictScopes  []uuid.UUID
	RestrictByScope bool
	SubjectType     string
	SubjectID       *uuid.UUID
	RoleID          *uuid.UUID
	ExpiresBefore   *time.Time
}

func (s *Service) queryBindings(ctx context.Context, bf bindingFilter, limit int, after []*string, includeTotal, includeHidden bool) (*keysetPage[RoleBindingView], error) {
	f := newListFilter()
	f.where = []string{"(rb.expires_at IS NULL OR rb.expires_at > " + f.add(s.now()) + ")"}
	switch {
	case bf.Global:
		f.and("rb.scope_id IS NULL")
	case bf.Scope != nil && bf.Inherited:
		f.and("(rb.scope_id IS NULL OR (rb.scope_module = " + f.add(bf.Scope.Module) + " AND rb.scope_id = ANY(" + f.add(bf.AncestorIDs) + ")))")
	case bf.Scope != nil:
		f.and("rb.scope_module = " + f.add(bf.Scope.Module) + " AND rb.scope_kind = " + f.add(bf.Scope.Kind) + " AND rb.scope_id = " + f.add(bf.Scope.ID))
	}
	// scopeCond is the caller's permission scope (member:manage), kept apart from the filters so hidden_count can
	// count the bindings it removes (RBAC-06/SEC-09: counted, never named).
	scopeCond := ""
	if bf.RestrictByScope && !bf.Global && bf.Scope == nil {
		scopeCond = "rb.scope_id = ANY(" + f.add(bf.RestrictScopes) + ")"
	}
	if bf.SubjectType != "" {
		f.and("rb.subject_type = " + f.add(bf.SubjectType))
	}
	if bf.SubjectID != nil {
		f.and("rb.subject_id = " + f.add(*bf.SubjectID))
	}
	if bf.RoleID != nil {
		f.and("rb.role_id = " + f.add(*bf.RoleID))
	}
	if bf.ExpiresBefore != nil {
		f.and("rb.expires_at IS NOT NULL AND rb.expires_at <= " + f.add(*bf.ExpiresBefore))
	}
	pg := &keysetPage[RoleBindingView]{}
	if includeHidden {
		var n int64
		if scopeCond != "" {
			if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.role_bindings rb WHERE `+f.cond()+` AND NOT COALESCE(`+scopeCond+`, FALSE)`, f.args...).Scan(&n); err != nil {
				return nil, err
			}
		}
		pg.Hidden = &n
	}
	if scopeCond != "" {
		f.and(scopeCond)
	}
	cond := f.cond()
	if includeTotal {
		if err := s.DB.QueryRow(ctx, `SELECT count(*) FROM core.role_bindings rb WHERE `+cond, f.args...).Scan(&pg.Total); err != nil {
			return nil, err
		}
	}
	seek := pagination.KeysetWhere(bindingSort, after, f.add)
	rows, err := s.DB.Query(ctx, `
		SELECT rb.id, rb.subject_type, rb.subject_id, rb.role_id, rb.scope_module, rb.scope_kind, rb.scope_id,
		       rb.expires_at, rb.version, rb.created_by, rb.created_at`+pagination.SelectKeys(bindingSort)+`
		FROM core.role_bindings rb
		WHERE (`+cond+`) AND `+seek+`
		ORDER BY `+pagination.OrderBy(bindingSort)+`
		LIMIT `+f.add(limit+1), f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var b RoleBindingView
		var sm, sk *string
		var sid *uuid.UUID
		kv := make([]*string, len(bindingSort))
		dest := []any{&b.ID, &b.SubjectType, &b.SubjectID, &b.RoleID, &sm, &sk, &sid, &b.ExpiresAt, &b.Version, &b.CreatedBy, &b.CreatedAt}
		for i := range kv {
			dest = append(dest, &kv[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if sm != nil && sk != nil && sid != nil {
			b.Scope = &ScopeRefView{Module: *sm, Type: *sk, ID: *sid} // named in one batch below (L1)
		}
		pg.Items = append(pg.Items, b)
		pg.Keys = append(pg.Keys, kv)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	views := make([]*ScopeRefView, 0, len(pg.Items))
	bindings := make([]*RoleBindingView, 0, len(pg.Items))
	for i := range pg.Items {
		views = append(views, pg.Items[i].Scope)
		bindings = append(bindings, &pg.Items[i])
	}
	s.nameScopes(ctx, views)
	if err := s.nameSubjects(ctx, bindings); err != nil {
		return nil, err
	}
	return pg, nil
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
	if pg.Hidden != nil {
		resp["hidden_count"] = *pg.Hidden
	}
	return resp
}

// containsPattern builds an ILIKE "contains" pattern with %, _ and \ escaped (EXT M9 / EXT2 R2-S7), so user input
// is matched literally.
func containsPattern(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
}
