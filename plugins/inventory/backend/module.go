// Package backend is the Go side of the inventory plugin (plugins/inventory), the reference ("copy me") plugin for
// webkit projects. It shows the standard shape:
// own Postgres schema + goose migrations, sqlc for static SQL, OpenAPI-first CRUD with keyset pagination
// (pagination.RunList + Deps.Pages), ETag/If-Match, Idempotency-Key (global middleware), problem+json errors,
// Audit.InTx in the same transaction as every write, scope-aware authorization (Scoped, ScopeFromBody, AnyScope),
// extension hooks (search, export, import with upsert, ownership transfer, personal data, notification, saved
// filter), a service other modules can call, env-only config and its OpenAPI spec merged into /api/docs.
//
// As a plugin it runs on isolated Deps (docs/en/guides/plugin-isolation.md): its own login role webkit_plugin_inventory
// and pool, owner names through core_api.users_public (capabilities.core_read), audit/events through core_api. It
// never reads core.* directly.
package backend

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/plugins/inventory"
	"github.com/hieunyit/webkit/plugins/inventory/backend/store"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Scope of a resource: an optional "customer" owned by this module's namespace (resources.scope_id).
const (
	scopeModule = "inventory"
	scopeKind   = "customer"
)

// Config is modules.inventory.* of webkit.yaml; every key can also be set in env only, without a YAML placeholder
// (e.g. WEBKIT_MODULES_INVENTORY_SEARCH_LIMIT=20).
type Config struct {
	SearchLimit int `json:"search_limit"` // Ctrl+K hits when the caller asks for none (1-50, default 10)
}

type InventoryModule struct {
	module.Base
	deps module.Deps
	cfg  Config
	pool *pgxpool.Pool
	q    *store.Queries
	log  *slog.Logger
}

// Module returns the inventory module (plain module.Module: app.Use(Module()) in tests and single-binary apps).
func Module() module.Module { return &InventoryModule{} }

// New is the plugin constructor named in plugin.yaml (backend.constructor): cmd/server/plugins_gen.go registers it
// with app.UsePlugin(New()).
func New() module.Plugin { return &InventoryModule{} }

// Manifest implements module.Plugin: plugins/inventory/plugin.yaml, embedded by the plugin root package.
func (*InventoryModule) Manifest() []byte { return inventory.Manifest }

func (*InventoryModule) Name() string { return "inventory" }

// OpenAPI implements module.OpenAPIProvider: the spec is merged into /api/docs and /api/openapi.json.
func (*InventoryModule) OpenAPI() []byte { return inventory.OpenAPISpec }

func (*InventoryModule) Permissions() []module.Permission {
	return []module.Permission{
		module.Perm("resource:read", "Xem tài nguyên", "Read resources", module.RoleOwner, module.RoleEditor, module.RoleViewer),
		module.Perm("resource:write", "Tạo và sửa tài nguyên", "Create and update resources", module.RoleOwner, module.RoleEditor),
		module.Perm("resource:archive", "Lưu trữ tài nguyên", "Archive resources", module.RoleOwner),
	}
}

func (*InventoryModule) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationFS, "migrations") // cannot fail: the directory is embedded
	return sub
}

// resourceAuditFields are the resource fields an audit entry may carry (also inside its before/after diff).
var resourceAuditFields = []string{"name", "kind", "status", "owner_user_id", "labels", "scope_id", "archive_reason"}

func (*InventoryModule) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		// AUD-04: the Changes keys each action may record (allowlist); anything else is dropped by the audit core.
		module.Action("resource.create", "Tạo tài nguyên", "Create resource").WithFields(resourceAuditFields...),
		module.Action("resource.update", "Cập nhật tài nguyên", "Update resource").WithFields(resourceAuditFields...),
		module.Action("resource.archive", "Lưu trữ tài nguyên", "Archive resource").WithFields(resourceAuditFields...),
		module.Action("resource.delete", "Xoá tài nguyên đã lưu trữ", "Delete archived resource").WithFields(resourceAuditFields...),
		module.Action("resource.transfer_owner", "Chuyển người phụ trách tài nguyên", "Transfer resource owner").WithFields("owner_user_id"),
		module.Action(auditFileUploaded, "Tải lên tệp đính kèm", "Upload attachment").WithFields("attachment_id", "filename", "content_type", "size"),
		module.Action(auditFileDeleted, "Xoá tệp đính kèm", "Delete attachment").WithFields("attachment_id", "filename"),
	}
}

func (*InventoryModule) Settings() []module.SettingDef {
	return []module.SettingDef{{
		Key:     "inventory.low_stock_threshold",
		Label:   module.I18n{"vi": "Ngưỡng cảnh báo tài nguyên", "en": "Low stock threshold"},
		Schema:  []byte(`{"type":"integer","minimum":0}`),
		Default: []byte(`10`),
	}}
}

func (m *InventoryModule) Extensions() module.Extensions {
	res := resources{m}
	return module.Extensions{
		Search:       []module.SearchProvider{res},
		Ownership:    []module.OwnershipProvider{res},
		PersonalData: []module.PersonalDataProvider{res},
		// No AnonymizeProvider: resources keep only owner_user_id, a reference to the (anonymized) user row.
		ExportKinds: []module.ExportKind{exportKind{m}},
		ImportKinds: []module.ImportKind{m.importKind()},
		Notifications: []module.NotificationType{{
			Code:            "inventory.resource_expiring",
			Label:           module.I18n{"vi": "Tài nguyên sắp hết hạn", "en": "Resource expiring"},
			DefaultChannels: []string{"in_app", "email"},
		}},
		// R3: objects under attachments/ that no attachment row references (resource deleted, lost event).
		OrphanCollectors: []module.OrphanCollector{{Name: "inventory.attachments", MinAge: time.Hour, Collect: m.collectOrphanAttachments}},
		SavedFilters: []module.SavedFilterTarget{{
			Code: "resources", Label: module.I18n{"vi": "Tài nguyên", "en": "Resources"}, Permission: "resource:read",
		}},
		// R2: reporting dataset over the plugin's own pool (capabilities.datasets)
		Datasets: []module.DatasetProvider{resourcesDataset{m}},
	}
}

// Provides implements module.ServiceExporter: other modules call module.MustService[inventory.Resources](
// deps.Services, "inventory.resources") after listing it in Requires.
func (m *InventoryModule) Provides() []module.ServiceDef {
	return []module.ServiceDef{module.ProvideService[Resources]("inventory.resources", func() Resources { return resources{m} })}
}

func (m *InventoryModule) Init(_ context.Context, d module.Deps) error {
	m.deps, m.pool, m.log, m.q = d, d.DB, d.Log, store.New(d.DB)
	if m.log == nil {
		m.log = slog.Default()
	}
	m.cfg = Config{SearchLimit: 10}
	if d.Config != nil {
		if err := d.Config.Decode(&m.cfg); err != nil {
			return err
		}
	}
	if m.cfg.SearchLimit < 1 || m.cfg.SearchLimit > 50 {
		return fmt.Errorf("modules.inventory.search_limit must be 1-50, got %d", m.cfg.SearchLimit)
	}
	apierr.RegisterI18n("inventory.already_archived", http.StatusConflict, "Tài nguyên đã được lưu trữ", "Resource is already archived")
	return nil
}

// Routes: every route uses Require, so the framework checks the permission before the handler runs. Routes on one
// object use Scoped(scopeOf) (scope of the stored row); create uses ScopeFromBody (scope_id of the JSON body); list
// uses AnyScope (holders of a scoped role pass, and the handler narrows rows to their scopes). MergePatch (415) and
// RequireIfMatch (428) are answered by the router, after authorization.
func (m *InventoryModule) Routes(r module.Router) {
	byID := module.Scoped(m.scopeOf)
	r.GET("/resources", m.handleList, module.Require("resource:read"), module.AnyScope(scopeKind), module.Summary("List resources"))
	r.POST("/resources", m.handleCreate, module.Require("resource:write"), module.ScopeFromBody("scope_id", scopeModule, scopeKind), module.Summary("Create resource"))
	r.GET("/resources/{resource_id}", m.handleGet, module.Require("resource:read"), byID, module.Summary("Get resource"))
	r.PATCH("/resources/{resource_id}", m.handlePatch, module.Require("resource:write"), byID,
		module.MergePatch(), module.RequireIfMatch(), module.Summary("Update resource"))
	r.POST("/resources/{resource_id}:archive", m.handleArchive, module.Require("resource:archive"), byID,
		module.RequireIfMatch(), module.Summary("Archive resource"))
	// Bulk actions (J1): per-resource permission on its scope inside the handler (batch.Spec.Scope), so the router
	// only needs the permission on some customer (AnyScope), like the list.
	r.Batch("/resources:batchUpdate", m.handleBatchUpdate, module.Require("resource:write"), module.AnyScope(scopeKind),
		module.Summary("Bulk update resources"))
	r.Batch("/resources:batchDelete", m.handleBatchDelete, module.Require("resource:archive"), module.AnyScope(scopeKind),
		module.Summary("Bulk delete archived resources"))
	// R3: attachments (Deps.Storage + go/platform/upload + go/platform/twophase), see attachments.go.
	r.GET("/resources/{resource_id}/attachments", m.handleListAttachments, module.Require("resource:read"), byID,
		module.Summary("List resource attachments"))
	r.POST("/resources/{resource_id}/attachments", m.handleUploadAttachment, module.Require("resource:write"), byID,
		module.WithTimeout(2*time.Minute), module.Summary("Upload a resource attachment"))
	r.DELETE("/resources/{resource_id}/attachments/{attachment_id}", m.handleDeleteAttachment, module.Require("resource:write"), byID,
		module.Summary("Delete a resource attachment"))
	// History: core GET /audit-events?target_type=resource&target_id=<id> (audit rows are written by every mutation).
}

func (m *InventoryModule) now() time.Time {
	if m.deps.Clock != nil {
		return m.deps.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

// Jobs: the twophase reconciler of attachment uploads (R3).
func (m *InventoryModule) Jobs() []module.JobHandler {
	return []module.JobHandler{{Name: jobAttachmentsRecon, Schedule: "*/5 * * * *", Handle: func(ctx context.Context, _ module.Job) error {
		if m.deps.Tx == nil {
			return nil
		}
		_, err := m.attachmentRunner().Reconcile(ctx, 5*time.Minute, 100, 7*24*time.Hour)
		return err
	}}}
}

// Events: step 2 of the attachment delete saga (R3).
func (m *InventoryModule) Events() []module.Subscription {
	return []module.Subscription{{Name: subAttachmentCleanup, Event: eventAttachmentGone, Handle: m.cleanupAttachment}}
}
