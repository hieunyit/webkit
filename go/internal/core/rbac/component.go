// Package rbac implements role-based access control: permissions, system/custom roles,
// scoped role bindings with inheritance, SQL scope filtering, and REST handlers (RBAC-01..08).
package rbac

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/keys"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Module is the core RBAC component. Register with App.UseCore(rbac.Component()).
type Module struct {
	module.Base
	svc      *Service
	features func(string) bool
	elevated ElevationChecker
}

func Component() *Module { return &Module{svc: NewService(nil, nil, nil)} }

func (m *Module) Name() string { return "rbac" }
func (m *Module) IsCore()      {}

// Service returns the underlying RBAC service (valid immediately, initialized after Init).
func (m *Module) Service() *Service { return m.svc }

// SetFeatureChecker optionally wires config.Config.Feature for feature flags (e.g. custom_roles).
func (m *Module) SetFeatureChecker(fn func(string) bool) *Module {
	m.features = fn
	if m.svc != nil {
		m.svc.Features = fn
	}
	return m
}

// SetElevationChecker optionally overrides elevated-session verification (useful in tests or custom wiring).
func (m *Module) SetElevationChecker(fn ElevationChecker) *Module {
	m.elevated = fn
	if m.svc != nil {
		m.svc.Elevated = fn
	}
	return m
}

func (m *Module) Permissions() []module.Permission {
	return []module.Permission{
		{
			Code:        "role:manage",
			Description: module.I18n{"vi": "Quản lý vai trò", "en": "Manage roles"},
			GlobalOnly:  true,
		},
		{
			Code:         "member:manage",
			Description:  module.I18n{"vi": "Quản lý phân quyền và thành viên", "en": "Manage role bindings and members"},
			DefaultRoles: []string{RoleOwner},
		},
	}
}

func (m *Module) AuditActions() []module.AuditAction {
	actions := []struct{ code, vi, en string }{
		{"role.created", "Tạo vai trò", "Role created"},
		{"role.updated", "Cập nhật vai trò", "Role updated"},
		{"role.deleted", "Xoá vai trò", "Role deleted"},
		{"role_binding.created", "Gán vai trò", "Role binding created"},
		{"role_binding.updated", "Cập nhật gán vai trò", "Role binding updated"},
		{"role_binding.deleted", "Gỡ vai trò", "Role binding deleted"},
		{"role_binding.scope_cleaned", "Dọn phân quyền phạm vi đã xoá", "Scope role bindings cleaned"},
	}
	out := make([]module.AuditAction, 0, len(actions))
	for _, a := range actions {
		out = append(out, module.AuditAction{Code: a.code, Label: module.I18n{"vi": a.vi, "en": a.en}})
	}
	return out
}

func (m *Module) Events() []module.Subscription {
	clean := func(ctx context.Context, e module.Event) error {
		var p struct {
			Module string    `json:"module"`
			Kind   string    `json:"kind"`
			Type   string    `json:"type"`
			ID     uuid.UUID `json:"id"`
		}
		if err := json.Unmarshal(e.Data, &p); err != nil || p.ID == uuid.Nil {
			return nil
		}
		kind := p.Kind
		if kind == "" {
			kind = p.Type
		}
		if p.Module == "" || kind == "" {
			return nil
		}
		return m.svc.withTx(ctx, func(tx pgx.Tx) error {
			_, err := m.svc.CleanScopeBindings(ctx, tx, p.Module, kind, p.ID)
			return err
		})
	}
	return []module.Subscription{
		{Name: "rbac.clean_deleted_scope", Event: "scope.deleted", Handle: clean},
		{Name: "rbac.clean_archived_scope", Event: "scope.archived", Handle: clean},
	}
}

func (m *Module) Provide(d *module.Deps) error {
	if m.svc == nil {
		m.svc = NewService(d.DB, d.Tx, d.Log)
	} else {
		m.svc.DB, m.svc.Tx = d.DB, d.Tx
	}
	d.Authz = m.svc
	return nil
}

// SetPluginGate implements plugingate.Aware.
func (m *Module) SetPluginGate(g plugingate.Gate) { m.svc.Plugins = g }

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.setRegistry(r)
	return nil
}

func (m *Module) Init(ctx context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Tx = d.Tx
	m.svc.Audit = d.Audit
	m.svc.Notify = d.Notify
	if d.Log != nil {
		m.svc.Log = d.Log
	}
	if d.Clock != nil {
		m.svc.Clock = d.Clock
	}
	if m.features != nil {
		m.svc.Features = m.features
	} else if root := config.RootOf(d.Config); root.Loaded() { // features.* straight from webkit.yaml when no checker was injected
		m.svc.Features = root.Feature
	}
	if m.elevated != nil {
		m.svc.Elevated = m.elevated
	}
	if k := keys.PageToken(); k != "" { // keys.page_token (B7-P)
		m.svc.PageKey = []byte("rbac:" + k)
	}
	if err := m.svc.SyncPermissions(ctx); err != nil {
		return err
	}
	return m.svc.SyncGroupScopes(ctx)
}

func (m *Module) Routes(r module.Router) {
	pub := module.Authenticated()
	r.GET("/permissions", requireAuth(m.svc.handleListPermissions), pub)

	r.GET("/roles", requireAuth(m.svc.handleListRoles), pub)
	r.POST("/roles", m.svc.handleCreateRole, module.Require("role:manage"))
	r.GET("/roles/{role_id}", requireAuth(m.svc.handleGetRole), pub)
	r.PATCH("/roles/{role_id}", m.svc.handlePatchRole, module.Require("role:manage"), module.MergePatch())
	r.DELETE("/roles/{role_id}", m.svc.handleDeleteRole, module.Require("role:manage"))

	// Router: member:manage at any scope (or system-wide); the handlers check the exact scope (RBAC-04, IAM-09).
	anyMember := []module.RouteOption{module.Require("member:manage"), module.AnyScope(module.AnyScopeAll)}
	// Listing: member:manage, or the caller's own bindings (handleListBindings checks).
	r.GET("/role-bindings", requireAuth(m.svc.handleListBindings), module.Authenticated())
	r.POST("/role-bindings", requireAuth(m.svc.handleCreateBinding), anyMember...)
	r.PATCH("/role-bindings/{role_binding_id}", requireAuth(m.svc.handlePatchBinding), append(anyMember, module.MergePatch())...)
	r.Batch("/role-bindings:batchDelete", requireAuth(m.svc.handleBatchDeleteBindings), anyMember...)
	r.DELETE("/role-bindings/{role_binding_id}", requireAuth(m.svc.handleDeleteBinding), anyMember...)
	// The scope picker of the assignment form: kinds, then objects by name (scope_search.go).
	r.GET("/scope-kinds", requireAuth(m.svc.handleListScopeKinds), module.Authenticated())
	r.GET("/scopes:search", requireAuth(m.svc.handleSearchScopes), module.Authenticated()) // gated in the handler: member:manage, or the given permissions
}
