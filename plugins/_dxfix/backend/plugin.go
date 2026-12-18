// Package backend is the Go side of the dxfix plugin (module.Plugin): a CRUD sample of DX fixture.
//
// Rules (enforced by `webkit-plugin check`): only public webkit packages; no os.Getenv (use Deps.Secrets), no
// net.Dial / http.DefaultClient (use Deps.HTTP), no database/sql or own pgx pools (use Deps.DB), no exec/syscall/
// unsafe, no file writes outside the temp dir, goroutines via Deps.Go.
package backend

import (
	"context"
	"embed"
	"io/fs"

	"github.com/hieunyit/webkit/go/module"

	"github.com/hieunyit/webkit/plugins/_dxfix"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Module is the dxfix plugin.
type Module struct {
	module.Base
	deps module.Deps
}

// New is the constructor named in plugin.yaml (backend.constructor).
func New() module.Plugin { return &Module{} }

// Name is the plugin id (== plugin.yaml id).
func (*Module) Name() string { return "dxfix" }

// Manifest returns plugin.yaml (embedded by the plugin root package).
func (*Module) Manifest() []byte { return dxfix.Manifest }

// Permissions must be covered by capabilities.permissions.
func (*Module) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("dxfix:read", "Xem DX fixture", "Read DX fixture", module.RoleOwner, module.RoleEditor, module.RoleViewer),
		module.Perm("dxfix:write", "Quản lý DX fixture", "Manage DX fixture", module.RoleOwner, module.RoleEditor),
	}
}

// AuditActions must be covered by capabilities.audit_actions.
func (*Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action("dxfix.create", "Tạo DX fixture", "Create DX fixture").WithFields("name", "status", "attributes"),
		module.Action("dxfix.update", "Sửa DX fixture", "Update DX fixture").WithFields("name", "status", "attributes"),
		module.Action("dxfix.delete", "Xoá DX fixture", "Delete DX fixture").WithFields("name"),
	}
}

// Migrations touch only schema dxfix.
func (*Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationFS, "migrations") // cannot fail: the directory is embedded
	return sub
}

// Init keeps the plugin-scoped Deps (own DB pool, egress-limited HTTP client, declared secrets).
func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.deps = d
	return nil
}

// Routes must stay under capabilities.routes.
func (m *Module) Routes(r module.Router) {
	r.GET("/dxfix", m.handleList, module.Require("dxfix:read"), module.Summary("List DX fixture"))
	r.POST("/dxfix", m.handleCreate, module.Require("dxfix:write"), module.Summary("Create DX fixture"))
	r.GET("/dxfix/{item_id}", m.handleGet, module.Require("dxfix:read"), module.Summary("Get DX fixture"))
	r.PATCH("/dxfix/{item_id}", m.handlePatch, module.Require("dxfix:write"), module.MergePatch(), module.RequireIfMatch(),
		module.Summary("Update DX fixture"))
	r.DELETE("/dxfix/{item_id}", m.handleDelete, module.Require("dxfix:write"), module.RequireIfMatch(),
		module.Summary("Delete DX fixture"))
}
