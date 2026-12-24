package rbac_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/migrations"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// ---- Test Doubles ----

type memScopeProvider struct {
	kind  string
	items map[uuid.UUID]module.ScopeInfo
	gets  atomic.Int64 // Get calls (a provider lookup is a database query in a real plugin)
}

func (p *memScopeProvider) Kind() string       { return p.kind }
func (p *memScopeProvider) Label() module.I18n { return module.I18n{"vi": p.kind, "en": p.kind} }
func (p *memScopeProvider) Get(_ context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	p.gets.Add(1)
	v, ok := p.items[id]
	if !ok {
		return nil, module.ErrNotFound
	}
	c := v
	return &c, nil
}
func (p *memScopeProvider) List(_ context.Context, _ string, _ int) ([]module.ScopeInfo, error) {
	out := make([]module.ScopeInfo, 0, len(p.items))
	for _, v := range p.items {
		out = append(out, v)
	}
	return out, nil
}
func (p *memScopeProvider) Condition(column string, ids []uuid.UUID, argStart int) (string, []any) {
	paths := make([]string, 0, len(ids))
	for _, id := range ids {
		if info, ok := p.items[id]; ok && info.Path != "" {
			paths = append(paths, info.Path)
		} else {
			paths = append(paths, id.String())
		}
	}
	return fmt.Sprintf("%s <@ ANY($%d::ltree[])", column, argStart), []any{paths}
}

type fakeModule struct {
	module.Base
	name  string
	perms []module.Permission
	scope module.ScopeProvider
}

func (m fakeModule) Name() string                     { return m.name }
func (m fakeModule) Permissions() []module.Permission { return m.perms }
func (m fakeModule) Extensions() module.Extensions {
	if m.scope == nil {
		return module.Extensions{}
	}
	return module.Extensions{Scope: []module.ScopeProvider{m.scope}}
}

type auditSpy struct {
	mu      sync.Mutex
	entries []module.AuditEntry
}

func (a *auditSpy) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.mu.Lock()
	a.entries = append(a.entries, e)
	a.mu.Unlock()
	return nil
}

func (a *auditSpy) has(action string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, e := range a.entries {
		if e.Action == action {
			return true
		}
	}
	return false
}

// ---- Unit Tests (no DB) ----

func TestRBAC06_ParseScopeQuery(t *testing.T) {
	id := uuid.New()
	tests := []struct {
		name     string
		in       string
		wantGlob bool
		wantRef  *module.ScopeRef
		wantErr  bool
	}{
		{"empty", "", false, nil, false},
		{"global", "global", true, nil, false},
		{"dot_colon", "inventory.customer:" + id.String(), false, &module.ScopeRef{Module: "inventory", Kind: "customer", ID: id}, false},
		{"two_colons", "inventory:customer:" + id.String(), false, &module.ScopeRef{Module: "inventory", Kind: "customer", ID: id}, false},
		{"bad_uuid", "inventory.customer:not-a-uuid", false, nil, true},
		{"bad_format", "inventory", false, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ref, g, err := rbac.ParseScopeQuery(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tc.wantErr)
			}
			if g != tc.wantGlob {
				t.Fatalf("global=%v want %v", g, tc.wantGlob)
			}
			if tc.wantRef == nil && ref != nil {
				t.Fatalf("ref=%+v want nil", ref)
			}
			if tc.wantRef != nil && (ref == nil || *ref != *tc.wantRef) {
				t.Fatalf("ref=%+v want %+v", ref, tc.wantRef)
			}
		})
	}
}

func TestRBAC07_ComponentWiring(t *testing.T) {
	comp := rbac.Component()
	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).UseCore(comp)
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	// Unauthenticated request to /api/v1/roles returns 401.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/roles", nil)
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d want 401", rec.Code)
	}
}

// ---- Integration Tests (PostgreSQL) ----

type testEnv struct {
	pool     *pgxpool.Pool
	app      *webkit.App
	comp     *rbac.Module
	svc      *rbac.Service
	audit    *auditSpy
	sp       *memScopeProvider
	elevated bool
	now      time.Time
	cleanup  func()
}

func setupDB(t *testing.T) *testEnv {
	t.Helper()
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}

	// Ensure core migrations are applied.
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	if _, err := sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`); err != nil {
		pool.Close()
		t.Fatalf("schema: %v", err)
	}
	store, err := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	if err != nil {
		pool.Close()
		t.Fatalf("goose store: %v", err)
	}
	prov, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(store), goose.WithAllowOutofOrder(true))
	if err != nil {
		pool.Close()
		t.Fatalf("goose provider: %v", err)
	}
	if _, err := prov.Up(ctx); err != nil {
		pool.Close()
		t.Fatalf("migrate: %v", err)
	}

	parentID := uuid.New()
	childID := uuid.New()
	grandID := uuid.New()
	siblingID := uuid.New()
	pPath := strings.ReplaceAll(parentID.String(), "-", "_")
	cPath := pPath + "." + strings.ReplaceAll(childID.String(), "-", "_")
	gPath := cPath + "." + strings.ReplaceAll(grandID.String(), "-", "_")
	sPath := strings.ReplaceAll(siblingID.String(), "-", "_")

	sp := &memScopeProvider{
		kind: "customer",
		items: map[uuid.UUID]module.ScopeInfo{
			parentID:  {ID: parentID, Name: "Parent Corp", Path: pPath},
			childID:   {ID: childID, Name: "Child Div", ParentID: &parentID, Path: cPath},
			grandID:   {ID: grandID, Name: "Grand Unit", ParentID: &childID, Path: gPath},
			siblingID: {ID: siblingID, Name: "Sibling Corp", Path: sPath},
		},
	}

	invMod := fakeModule{
		name: "inventory",
		perms: []module.Permission{
			{Code: "resource:read", Description: module.I18n{"vi": "Xem", "en": "Read"}, DefaultRoles: []string{rbac.RoleOwner, rbac.RoleEditor, rbac.RoleViewer}},
			{Code: "resource:write", Description: module.I18n{"vi": "Sửa", "en": "Write"}, DefaultRoles: []string{rbac.RoleOwner, rbac.RoleEditor}},
		},
		scope: sp,
	}

	spy := &auditSpy{}
	comp := rbac.Component()
	env := &testEnv{
		pool:  pool,
		comp:  comp,
		audit: spy,
		sp:    sp,
		now:   time.Now().UTC(),
	}
	comp.SetElevationChecker(func(_ context.Context) error {
		if !env.elevated {
			return errReauth()
		}
		return nil
	})

	app := webkit.New(&config.Config{}).Middleware(contract.Middleware(t)).
		UseCore(comp).
		Use(invMod).
		SetDeps(func(d *module.Deps) {
			d.DB = pool
			d.Tx = db.Tx{Pool: pool}
			d.Audit = spy
			d.Clock = module.ClockFunc(func() time.Time { return env.now })
		})
	if err := app.Build(ctx); err != nil {
		pool.Close()
		t.Fatalf("Build: %v", err)
	}
	env.app = app
	env.svc = comp.Service()

	var createdUsers, createdGroups, createdSAs, createdRoles []uuid.UUID
	env.cleanup = func() {
		for _, id := range createdUsers {
			_, _ = pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM core.users WHERE id=$1`, id)
		}
		for _, id := range createdGroups {
			_, _ = pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM core.groups WHERE id=$1`, id)
		}
		for _, id := range createdSAs {
			_, _ = pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM core.service_accounts WHERE id=$1`, id)
		}
		for _, id := range createdRoles {
			_, _ = pool.Exec(ctx, `DELETE FROM core.role_bindings WHERE role_id=$1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM core.roles WHERE id=$1`, id)
		}
		pool.Close()
	}
	t.Cleanup(env.cleanup)

	// Store tracking closures via t.Cleanup directly in helpers below.
	_ = createdUsers
	_ = createdGroups
	_ = createdSAs
	_ = createdRoles
	return env
}

func errReauth() error {
	return apierr.New("reauthentication_required")
}

func (e *testEnv) createUser(t *testing.T, name string, super bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	email := fmt.Sprintf("rbac-%s-%s@test.local", name, id.String()[:8])
	_, err := e.pool.Exec(context.Background(), `INSERT INTO core.users(id, email, name, status, is_super_admin) VALUES($1,$2,$3,'active',$4)`, id, email, name, super)
	if err != nil {
		t.Fatalf("createUser: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.users WHERE id=$1`, id)
	})
	if super {
		e.bind(t, "user", id, e.roleID(t, rbac.RoleSuperAdmin), nil, nil)
	}
	return id
}

func (e *testEnv) createGroup(t *testing.T, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := e.pool.Exec(context.Background(), `INSERT INTO core.groups(id, name) VALUES($1,$2)`, id, name+"-"+id.String()[:8])
	if err != nil {
		t.Fatalf("createGroup: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.groups WHERE id=$1`, id)
	})
	return id
}

func (e *testEnv) addMember(t *testing.T, groupID, userID uuid.UUID, exp *time.Time) {
	t.Helper()
	_, err := e.pool.Exec(context.Background(), `INSERT INTO core.group_members(group_id, user_id, source, expires_at) VALUES($1,$2,'manual',$3)`, groupID, userID, exp)
	if err != nil {
		t.Fatalf("addMember: %v", err)
	}
}

func (e *testEnv) createSA(t *testing.T, ownerID uuid.UUID, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	_, err := e.pool.Exec(context.Background(), `INSERT INTO core.service_accounts(id, name, owner_user_id, status) VALUES($1,$2,$3,'active')`, id, name+"-"+id.String()[:8], ownerID)
	if err != nil {
		t.Fatalf("createSA: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE subject_id=$1`, id)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.service_accounts WHERE id=$1`, id)
	})
	return id
}

func (e *testEnv) roleID(t *testing.T, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := e.pool.QueryRow(context.Background(), `SELECT id FROM core.roles WHERE code=$1`, code).Scan(&id); err != nil {
		t.Fatalf("roleID(%s): %v", code, err)
	}
	return id
}

func (e *testEnv) bind(t *testing.T, subjType string, subjID, roleID uuid.UUID, sc *module.ScopeRef, exp *time.Time) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var sm, sk *string
	var sid *uuid.UUID
	if sc != nil {
		sm, sk, sid = &sc.Module, &sc.Kind, &sc.ID
	}
	_, err := e.pool.Exec(context.Background(), `
		INSERT INTO core.role_bindings(id, subject_type, subject_id, role_id, scope_module, scope_kind, scope_id, expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, subjType, subjID, roleID, sm, sk, sid, exp)
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE id=$1`, id)
	})
	return id
}

func (e *testEnv) scopeIDs() (parent, child, grand, sibling uuid.UUID) {
	for id, info := range e.sp.items {
		switch info.Name {
		case "Parent Corp":
			parent = id
		case "Child Div":
			child = id
		case "Grand Unit":
			grand = id
		case "Sibling Corp":
			sibling = id
		}
	}
	return
}

// ifm returns the current If-Match header of a versioned core row (spec 5.1).
func (e *testEnv) ifm(t *testing.T, table string, id uuid.UUID) map[string]string {
	t.Helper()
	var v int64
	if err := e.pool.QueryRow(context.Background(), `SELECT version FROM core.`+table+` WHERE id=$1`, id).Scan(&v); err != nil {
		t.Fatalf("version of %s %s: %v", table, id, err)
	}
	return map[string]string{"If-Match": fmt.Sprintf(`"v%d"`, v)}
}

// API-IFMATCH: DELETE role / role-binding without If-Match is 428 if_match_required, stale is 412 etag_mismatch.
func TestAPI_IfMatchOnRoleAndBindingDelete(t *testing.T) {
	e := setupDB(t)
	superID := e.createUser(t, "SuperIM", true)
	actor := &module.Actor{SubjectType: "user", ID: superID, Super: true}
	roleID := e.roleID(t, rbac.RoleEditor)
	for _, path := range []string{"/api/v1/roles/" + roleID.String()} {
		rec := e.doReq(t, actor, http.MethodDelete, path, nil, nil)
		if rec.Code != 428 || !strings.Contains(rec.Body.String(), `"if_match_required"`) {
			t.Fatalf("no If-Match: %d %s", rec.Code, rec.Body.String())
		}
		rec = e.doReq(t, actor, http.MethodDelete, path, nil, map[string]string{"If-Match": `"v999999"`})
		if rec.Code != 412 || !strings.Contains(rec.Body.String(), `"etag_mismatch"`) {
			t.Fatalf("stale If-Match: %d %s", rec.Code, rec.Body.String())
		}
	}
	bid := e.bind(t, "user", superID, roleID, nil, nil)
	path := "/api/v1/role-bindings/" + bid.String()
	rec := e.doReq(t, actor, http.MethodDelete, path, nil, nil)
	if rec.Code != 428 || !strings.Contains(rec.Body.String(), `"if_match_required"`) {
		t.Fatalf("binding no If-Match: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, actor, http.MethodDelete, path, nil, map[string]string{"If-Match": `"v999999"`})
	if rec.Code != 412 || !strings.Contains(rec.Body.String(), `"etag_mismatch"`) {
		t.Fatalf("binding stale: %d %s", rec.Code, rec.Body.String())
	}
}

func (e *testEnv) doReq(t *testing.T, actor *module.Actor, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", bodyContentType(method))
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if actor != nil {
		req = req.WithContext(module.WithActor(req.Context(), *actor))
	}
	rec := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(rec, req)
	return rec
}

func TestRBAC01_05_AuthzCheckTable(t *testing.T) {
	e := setupDB(t)
	parent, child, grand, sibling := e.scopeIDs()
	pRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}
	cRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: child}
	gRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: grand}
	sRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: sibling}

	uNone := e.createUser(t, "none", false)
	uSuper := e.createUser(t, "super", true)
	uGlobalEd := e.createUser(t, "global-ed", false)
	e.bind(t, "user", uGlobalEd, e.roleID(t, rbac.RoleEditor), nil, nil)

	uParentOwner := e.createUser(t, "parent-owner", false)
	e.bind(t, "user", uParentOwner, e.roleID(t, rbac.RoleOwner), pRef, nil)

	uGroupMem := e.createUser(t, "group-mem", false)
	grp := e.createGroup(t, "ops")
	e.addMember(t, grp, uGroupMem, nil)
	e.bind(t, "group", grp, e.roleID(t, rbac.RoleEditor), pRef, nil)

	past := e.now.Add(-time.Hour)
	uExpBind := e.createUser(t, "exp-bind", false)
	e.bind(t, "user", uExpBind, e.roleID(t, rbac.RoleOwner), pRef, &past)

	uExpMem := e.createUser(t, "exp-mem", false)
	grp2 := e.createGroup(t, "ops-exp")
	e.addMember(t, grp2, uExpMem, &past)
	e.bind(t, "group", grp2, e.roleID(t, rbac.RoleOwner), pRef, nil)

	sa := e.createSA(t, uSuper, "ci-bot")
	e.bind(t, "service_account", sa, e.roleID(t, rbac.RoleViewer), pRef, nil)

	ctxFor := func(typ string, id uuid.UUID) context.Context {
		return module.WithActor(context.Background(), module.Actor{SubjectType: typ, ID: id})
	}

	tests := []struct {
		name  string
		ctx   context.Context
		perm  string
		scope *module.ScopeRef
		allow bool
	}{
		{"unauthenticated", context.Background(), "resource:read", nil, false},
		{"no_bindings", ctxFor("user", uNone), "resource:read", pRef, false},
		{"super_global", ctxFor("user", uSuper), "user:manage", nil, true},
		{"super_scoped", ctxFor("user", uSuper), "resource:write", gRef, true},
		{"global_editor_read_global", ctxFor("user", uGlobalEd), "resource:read", nil, true},
		{"global_editor_write_child", ctxFor("user", uGlobalEd), "resource:write", cRef, true},
		{"global_editor_denied_admin", ctxFor("user", uGlobalEd), "user:manage", nil, false},
		{"parent_owner_on_parent", ctxFor("user", uParentOwner), "member:manage", pRef, true},
		{"parent_owner_inherits_child", ctxFor("user", uParentOwner), "resource:write", cRef, true},
		{"parent_owner_inherits_grand", ctxFor("user", uParentOwner), "audit:read", gRef, true},
		{"parent_owner_denied_sibling", ctxFor("user", uParentOwner), "resource:read", sRef, false},
		{"parent_owner_denied_global", ctxFor("user", uParentOwner), "member:manage", nil, false},
		{"parent_owner_denied_audit_export", ctxFor("user", uParentOwner), "audit:export", pRef, false},
		{"group_member_inherits_grand", ctxFor("user", uGroupMem), "resource:write", gRef, true},
		{"group_member_denied_sibling", ctxFor("user", uGroupMem), "resource:read", sRef, false},
		{"expired_binding_denied", ctxFor("user", uExpBind), "resource:read", pRef, false},
		{"expired_group_member_denied", ctxFor("user", uExpMem), "resource:read", pRef, false},
		{"sa_viewer_inherits_child", ctxFor("service_account", sa), "resource:read", cRef, true},
		{"sa_viewer_denied_write", ctxFor("service_account", sa), "resource:write", cRef, false},
		{"sa_viewer_denied_sibling", ctxFor("service_account", sa), "resource:read", sRef, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := e.svc.Check(tc.ctx, tc.perm, tc.scope)
			got := err == nil
			if got != tc.allow {
				t.Fatalf("Check(%s)=%v (err=%v), want allow=%v", tc.perm, got, err, tc.allow)
			}
			if !tc.allow && err != nil {
				var pe *module.PermissionError
				if !strings.Contains(err.Error(), tc.perm) {
					t.Fatalf("expected permission %s in error, got %v", tc.perm, err)
				}
				_ = pe
			}
		})
	}
}

func TestRBAC06_ScopeFilterAndSQL(t *testing.T) {
	e := setupDB(t)
	parent, _, _, _ := e.scopeIDs()
	pRef := &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}

	uNone := e.createUser(t, "sf-none", false)
	uGlobal := e.createUser(t, "sf-global", false)
	e.bind(t, "user", uGlobal, e.roleID(t, rbac.RoleViewer), nil, nil)

	uScoped := e.createUser(t, "sf-scoped", false)
	e.bind(t, "user", uScoped, e.roleID(t, rbac.RoleOwner), pRef, nil)

	// No access
	sqlStr, args, err := e.svc.ScopeSQL(module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uNone}), "resource:read", "customer", "scope_path", 1)
	if err != nil || sqlStr != "FALSE" || len(args) != 0 {
		t.Fatalf("none: sql=%q args=%v err=%v", sqlStr, args, err)
	}

	// Global access
	sqlStr, args, err = e.svc.ScopeSQL(module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uGlobal}), "resource:read", "customer", "scope_path", 1)
	if err != nil || sqlStr != "TRUE" || len(args) != 0 {
		t.Fatalf("global: sql=%q args=%v err=%v", sqlStr, args, err)
	}

	// Scoped access -> invokes ScopeProvider.Condition
	set, err := e.svc.ScopeFilter(module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uScoped}), "resource:read", "inventory.customer")
	if err != nil || set.All || len(set.IDs) != 1 || set.IDs[0] != parent {
		t.Fatalf("scoped filter: set=%+v err=%v", set, err)
	}
	sqlStr, args, err = e.svc.ScopeSQL(module.WithActor(context.Background(), module.Actor{SubjectType: "user", ID: uScoped}), "resource:read", "inventory.customer", "scope_path", 2)
	if err != nil || !strings.Contains(sqlStr, "scope_path <@ ANY($2::ltree[])") || len(args) != 1 {
		t.Fatalf("scoped sql: sql=%q args=%v err=%v", sqlStr, args, err)
	}
}

func TestRBAC03_04_RolesAndBindingsHandlers(t *testing.T) {
	e := setupDB(t)
	parent, child, _, _ := e.scopeIDs()
	uSuper1 := e.createUser(t, "h-super1", true)
	uSuper2 := e.createUser(t, "h-super2", true)
	uTarget := e.createUser(t, "h-target", false)
	uOwner := e.createUser(t, "h-owner", false)
	e.bind(t, "user", uOwner, e.roleID(t, rbac.RoleOwner), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: parent}, nil)

	superActor := &module.Actor{SubjectType: "user", ID: uSuper1, Super: true}
	ownerActor := &module.Actor{SubjectType: "user", ID: uOwner}
	e.elevated = true // EXT2 R2-S3: POST/PATCH /roles need a step-up session

	// 1. GET /permissions & GET /roles
	rec := e.doReq(t, ownerActor, http.MethodGet, "/api/v1/permissions?include_total=true", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET /permissions: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, ownerActor, http.MethodGet, "/api/v1/roles", nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "Super admin") {
		t.Fatalf("GET /roles: %d %s", rec.Code, rec.Body.String())
	}

	// 2. System role immutable (RBAC-03)
	ownerRoleID := e.roleID(t, rbac.RoleOwner)
	rec = e.doReq(t, superActor, http.MethodDelete, "/api/v1/roles/"+ownerRoleID.String(), nil, e.ifm(t, "roles", ownerRoleID))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"immutable"`) {
		t.Fatalf("DELETE system role: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Create custom role (RBAC-04): invalid perm -> 422, valid -> 201
	rec = e.doReq(t, superActor, http.MethodPost, "/api/v1/roles", map[string]any{
		"name": "BadRole", "permissions": []string{"nonexistent:perm"},
	}, nil)
	if rec.Code != 422 {
		t.Fatalf("POST invalid perm: %d %s", rec.Code, rec.Body.String())
	}

	rName := "CustomOp-" + uuid.NewString()[:6]
	rec = e.doReq(t, superActor, http.MethodPost, "/api/v1/roles", map[string]any{
		"name": rName, "description": "ops", "permissions": []string{"resource:read"},
	}, nil)
	if rec.Code != 201 {
		t.Fatalf("POST custom role: %d %s", rec.Code, rec.Body.String())
	}
	etag1 := rec.Header().Get("ETag")
	var createdRole struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &createdRole)
	t.Cleanup(func() {
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.role_bindings WHERE role_id=$1`, createdRole.ID)
		_, _ = e.pool.Exec(context.Background(), `DELETE FROM core.roles WHERE id=$1`, createdRole.ID)
	})
	if !e.audit.has("role.created") {
		t.Fatal("expected rbac.role.created audit")
	}

	// 4. PATCH dry_run + ETag enforcement
	rec = e.doReq(t, superActor, http.MethodPatch, "/api/v1/roles/"+createdRole.ID.String()+"?dry_run=true", map[string]any{
		"permissions": []string{"resource:read", "resource:write"},
	}, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"dry_run":true`) {
		t.Fatalf("PATCH dry_run: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, superActor, http.MethodPatch, "/api/v1/roles/"+createdRole.ID.String(), map[string]any{
		"permissions": []string{"resource:read", "resource:write"},
	}, nil)
	if rec.Code != 428 {
		t.Fatalf("PATCH missing If-Match: %d want 428", rec.Code)
	}
	rec = e.doReq(t, superActor, http.MethodPatch, "/api/v1/roles/"+createdRole.ID.String(), map[string]any{
		"permissions": []string{"resource:read", "resource:write"},
	}, map[string]string{"If-Match": `"v999"`})
	if rec.Code != 412 {
		t.Fatalf("PATCH wrong If-Match: %d want 412", rec.Code)
	}
	rec = e.doReq(t, superActor, http.MethodPatch, "/api/v1/roles/"+createdRole.ID.String(), map[string]any{
		"permissions": []string{"resource:read", "resource:write"},
	}, map[string]string{"If-Match": etag1})
	if rec.Code != 200 {
		t.Fatalf("PATCH valid If-Match: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Bindings: Owner on parent assigns custom role on child (inherited member:manage)
	rec = e.doReq(t, ownerActor, http.MethodPost, "/api/v1/role-bindings", map[string]any{
		"subject_type": "user",
		"subject_id":   uTarget,
		"role_id":      createdRole.ID,
		"scope":        map[string]any{"module": "inventory", "type": "customer", "id": child},
	}, nil)
	if rec.Code != 201 {
		t.Fatalf("POST scoped binding by parent owner: %d %s", rec.Code, rec.Body.String())
	}
	var bindResp struct {
		ID uuid.UUID `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &bindResp)

	// Owner cannot escalate to Auditor (which has audit:export that Owner lacks)
	rec = e.doReq(t, ownerActor, http.MethodPost, "/api/v1/role-bindings", map[string]any{
		"subject_type": "user",
		"subject_id":   uTarget,
		"role_id":      e.roleID(t, rbac.RoleAuditor),
		"scope":        map[string]any{"module": "inventory", "type": "customer", "id": parent},
	}, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"audit:export"`) {
		t.Fatalf("escalation should be 403 with required_permission=audit:export: %d %s", rec.Code, rec.Body.String())
	}

	// Self-binding forbidden (IAM-09)
	rec = e.doReq(t, superActor, http.MethodPost, "/api/v1/role-bindings", map[string]any{
		"subject_type": "user", "subject_id": uSuper1, "role_id": createdRole.ID,
	}, nil)
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"self_action_forbidden"`) {
		t.Fatalf("self binding: %d %s", rec.Code, rec.Body.String())
	}

	// Cannot delete custom role while bound -> 409 in_use
	rec = e.doReq(t, superActor, http.MethodDelete, "/api/v1/roles/"+createdRole.ID.String(), nil, e.ifm(t, "roles", createdRole.ID))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"in_use"`) {
		t.Fatalf("delete in_use role: %d %s", rec.Code, rec.Body.String())
	}

	// Delete binding then delete role -> 204
	rec = e.doReq(t, ownerActor, http.MethodDelete, "/api/v1/role-bindings/"+bindResp.ID.String(), nil, e.ifm(t, "role_bindings", bindResp.ID))
	if rec.Code != 204 {
		t.Fatalf("delete binding: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, superActor, http.MethodDelete, "/api/v1/roles/"+createdRole.ID.String(), nil, e.ifm(t, "roles", createdRole.ID))
	if rec.Code != 204 {
		t.Fatalf("delete unused role: %d %s", rec.Code, rec.Body.String())
	}

	// EffectivePermissions (RBAC-08)
	perms, sources, err := e.svc.EffectivePermissions(module.WithActor(context.Background(), *ownerActor), &module.ScopeRef{Module: "inventory", Kind: "customer", ID: child})
	if err != nil || len(perms) == 0 || len(sources) == 0 {
		t.Fatalf("EffectivePermissions: perms=%v sources=%v err=%v", perms, sources, err)
	}

	// Deleting super admin when another exists succeeds
	var sa2BindID uuid.UUID
	_ = e.pool.QueryRow(context.Background(), `SELECT id FROM core.role_bindings WHERE subject_id=$1 AND role_id=$2`, uSuper2, e.roleID(t, rbac.RoleSuperAdmin)).Scan(&sa2BindID)
	e.elevated = true // EXT M2: removing super admin needs a super admin in a step-up session
	rec = e.doReq(t, superActor, http.MethodDelete, "/api/v1/role-bindings/"+sa2BindID.String(), nil, e.ifm(t, "role_bindings", sa2BindID))
	if rec.Code != 204 {
		t.Fatalf("delete second super admin binding: %d %s", rec.Code, rec.Body.String())
	}

	// Assigning super_admin requires elevated session and forbids group/scope/expiry (IAM-09)
	e.elevated = false
	rec = e.doReq(t, superActor, http.MethodPost, "/api/v1/role-bindings", map[string]any{
		"subject_type": "user", "subject_id": uTarget, "role_id": e.roleID(t, rbac.RoleSuperAdmin),
	}, nil)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"reauthentication_required"`) {
		t.Fatalf("super_admin non-elevated: %d %s", rec.Code, rec.Body.String())
	}
	e.elevated = true
	rec = e.doReq(t, superActor, http.MethodPost, "/api/v1/role-bindings", map[string]any{
		"subject_type": "user", "subject_id": uTarget, "role_id": e.roleID(t, rbac.RoleSuperAdmin),
		"scope": map[string]any{"module": "inventory", "type": "customer", "id": parent},
	}, nil)
	if rec.Code != 422 {
		t.Fatalf("super_admin scoped: %d %s", rec.Code, rec.Body.String())
	}
	rec = e.doReq(t, superActor, http.MethodPost, "/api/v1/role-bindings", map[string]any{
		"subject_type": "user", "subject_id": uTarget, "role_id": e.roleID(t, rbac.RoleSuperAdmin),
	}, nil)
	if rec.Code != 201 {
		t.Fatalf("super_admin elevated: %d %s", rec.Code, rec.Body.String())
	}

	// Pagination token: page_size=2 produces next_page_token; tampered or changed filter -> 400 (PLT-02)
	rec = e.doReq(t, ownerActor, http.MethodGet, "/api/v1/roles?page_size=2", nil, nil)
	if rec.Code != 200 {
		t.Fatalf("GET /roles page 1: %d", rec.Code)
	}
	var pg struct {
		Items []any  `json:"items"`
		Next  string `json:"next_page_token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &pg)
	if len(pg.Items) != 2 || pg.Next == "" {
		t.Fatalf("expected 2 items + next_page_token, got %d %q", len(pg.Items), pg.Next)
	}
	rec = e.doReq(t, ownerActor, http.MethodGet, "/api/v1/roles?page_size=2&page_token="+pg.Next+"tamper", nil, nil)
	if rec.Code != 400 {
		t.Fatalf("tampered page_token: %d want 400", rec.Code)
	}
	rec = e.doReq(t, ownerActor, http.MethodGet, "/api/v1/roles?page_size=2&is_system=true&page_token="+pg.Next, nil, nil)
	if rec.Code != 400 {
		t.Fatalf("filter mismatch page_token: %d want 400", rec.Code)
	}

	// Unused import guard
	_ = auth.OwnerUser
}

// bodyContentType is the media type the spec requires for a request body: merge-patch for PATCH, JSON otherwise.
func bodyContentType(method string) string {
	if method == "PATCH" {
		return "application/merge-patch+json"
	}
	return "application/json"
}
