// Package backend is the Go side of the reports plugin (plugins/reports, R2): saved report definitions in schema
// reports, executed only through the dataset registry (module.Deps.Datasets) as the current user.
//
// A report is one chart (table, bar or line) over 1-4 sources; each source is a dataset id plus a
// module.DatasetQuery. Running a report queries every source through Deps.Datasets with the viewer in ctx: the
// registry checks the dataset's permissions for that viewer, the provider narrows the rows to the viewer's scopes, and
// a source the viewer may not see answers its own error (permission_denied, not_found) while the others still render.
// The plugin stores no result, so it never holds data its viewers could not compute themselves.
package backend

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"time"

	"github.com/hieunyit/webkit/go/module"

	"github.com/hieunyit/webkit/plugins/reports"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Module is the reports plugin.
type Module struct {
	module.Base
	deps module.Deps
	log  *slog.Logger
}

// New is the constructor named in plugin.yaml (backend.constructor).
func New() module.Plugin { return &Module{} }

// Plain returns the plugin as a plain module.Module (app.Use in tests and single-binary apps).
func Plain() module.Module { return &Module{} }

// Name is the plugin id (== plugin.yaml id).
func (*Module) Name() string { return "reports" }

// Manifest returns plugin.yaml (embedded by the plugin root package).
func (*Module) Manifest() []byte { return reports.Manifest }

// OpenAPI implements module.OpenAPIProvider: the spec is merged into /api/docs.
func (*Module) OpenAPI() []byte { return reports.OpenAPISpec }

// Permissions: reports:read views and runs reports; reports:write saves the caller's own; reports:manage can delete
// built-in reports shared by everyone. None grants dataset data: each dataset still needs its own permission.
func (*Module) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("reports:read", "Xem và chạy báo cáo", "View and run reports", module.RoleOwner, module.RoleEditor, module.RoleViewer, module.RoleAuditor),
		module.Perm("reports:write", "Tạo và sửa báo cáo của mình", "Create and edit own reports", module.RoleOwner, module.RoleEditor),
		module.Perm("reports:manage", "Quản lý báo cáo dùng chung có sẵn", "Manage shared built-in reports", module.RoleOwner),
	}
}

// reportAuditFields are the report fields an audit entry may carry (the definition is a nested object: not audited).
var reportAuditFields = []string{"name", "description", "is_shared", "chart"}

// AuditActions must be covered by capabilities.audit_actions.
func (*Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action("reports.create", "Tạo báo cáo", "Create report").WithFields(reportAuditFields...),
		module.Action("reports.update", "Cập nhật báo cáo", "Update report").WithFields(reportAuditFields...),
		module.Action("reports.delete", "Xoá báo cáo", "Delete report").WithFields(reportAuditFields...),
	}
}

// Migrations touch only schema reports.
func (*Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationFS, "migrations") // cannot fail: the directory is embedded
	return sub
}

// Init keeps the plugin-scoped Deps (own DB pool, sealed dataset registry).
func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.deps, m.log = d, d.Log
	if m.log == nil {
		m.log = slog.Default()
	}
	return nil
}

func (m *Module) now() time.Time {
	if m.deps.Clock != nil {
		return m.deps.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

// Routes must stay under capabilities.routes. Reports are filtered by owner/shared in the handlers.
func (m *Module) Routes(r module.Router) {
	read, write := module.Require("reports:read"), module.Require("reports:write")
	r.GET("/reports", m.handleList, read, module.Summary("List reports"))
	r.POST("/reports", m.handleCreate, write, module.Summary("Create report"))
	r.GET("/reports/datasets", m.handleDatasets, read, module.Summary("List datasets usable in reports"))
	r.POST("/reports:preview", m.handlePreview, read, module.Summary("Run an unsaved report definition"))
	r.GET("/reports/{report_id}", m.handleGet, read, module.Summary("Get report"))
	r.PATCH("/reports/{report_id}", m.handlePatch, write, module.MergePatch(), module.RequireIfMatch(), module.Summary("Update report"))
	r.DELETE("/reports/{report_id}", m.handleDelete, write, module.RequireIfMatch(), module.Summary("Delete report"))
	r.GET("/reports/{report_id}/results", m.handleRun, read, module.Summary("Run report"))
}
