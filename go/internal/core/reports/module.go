// Package reports implements saved dashboards and report execution in core. Dataset queries still run through the
// reporting registry, so each source is evaluated with the requesting user's permissions and scope.
package reports

import (
	"context"
	"log/slog"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// Module is the core-owned report and dashboard API.
type Module struct {
	module.Base
	deps module.Deps
	log  *slog.Logger
}

func New() *Module             { return &Module{} }
func Component() module.Module { return New() }
func (*Module) Name() string   { return "reports" }
func (*Module) IsCore()        {}

func (*Module) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("reports:read", "Xem và chạy dashboard", "View and run dashboards", module.RoleOwner, module.RoleEditor, module.RoleViewer, module.RoleAuditor),
		module.Perm("reports:write", "Tạo và sửa dashboard của mình", "Create and edit own dashboards", module.RoleOwner, module.RoleEditor),
		module.Perm("reports:manage", "Quản lý dashboard dùng chung có sẵn", "Manage shared built-in dashboards", module.RoleOwner),
	}
}

var reportAuditFields = []string{"name", "description", "is_shared", "chart"}

func (*Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action("reports.create", "Tạo dashboard", "Create dashboard").WithFields(reportAuditFields...),
		module.Action("reports.update", "Cập nhật dashboard", "Update dashboard").WithFields(reportAuditFields...),
		module.Action("reports.delete", "Xoá dashboard", "Delete dashboard").WithFields(reportAuditFields...),
	}
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.deps = d
	m.log = d.Log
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

func (m *Module) Routes(r module.Router) {
	read, write := module.Require("reports:read"), module.Require("reports:write")
	r.GET("/reports", m.handleList, read, module.Summary("List dashboards"))
	r.POST("/reports", m.handleCreate, write, module.Summary("Create dashboard"))
	r.GET("/reports/datasets", m.handleDatasets, read, module.Summary("List datasets available for dashboards"))
	r.POST("/reports:preview", m.handlePreview, read, module.Summary("Preview dashboard query"))
	r.GET("/reports/{report_id}", m.handleGet, read, module.Summary("Get dashboard"))
	r.PATCH("/reports/{report_id}", m.handlePatch, write, module.MergePatch(), module.RequireIfMatch(), module.Summary("Update dashboard"))
	r.DELETE("/reports/{report_id}", m.handleDelete, write, module.RequireIfMatch(), module.Summary("Delete dashboard"))
	r.GET("/reports/{report_id}/results", m.handleRun, read, module.Summary("Run dashboard"))
}
