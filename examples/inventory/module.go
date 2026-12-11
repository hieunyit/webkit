// Package inventory is the reference ("copy me") module for webkit projects. It shows the standard shape:
// own Postgres schema + goose migrations, explicit pgx SQL, OpenAPI-first CRUD with keyset pagination, ETag/If-Match,
// Idempotency-Key (global middleware), problem+json errors, Audit.InTx in the same transaction as every write,
// scope-aware authorization, and extension hooks (search, export, ownership transfer, notification, saved filter).
package inventory

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/examples/inventory/store"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/keys"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Scope of a resource: an optional "customer" owned by this module's namespace (resources.scope_id).
const (
	scopeModule = "inventory"
	scopeKind   = "customer"
)

type InventoryModule struct {
	module.Base
	deps  module.Deps
	pool  *pgxpool.Pool
	q     *store.Queries
	tx    module.TxRunner
	codec *pagination.Codec
	log   *slog.Logger
}

func Module() module.Module { return &InventoryModule{} }

func (*InventoryModule) Name() string { return "inventory" }

func (*InventoryModule) Permissions() []module.Permission {
	return []module.Permission{
		{
			Code:         "resource:read",
			Description:  module.I18n{"vi": "Xem tài nguyên", "en": "Read resources"},
			DefaultRoles: []string{module.RoleOwner, module.RoleEditor, module.RoleViewer},
		},
		{
			Code:         "resource:write",
			Description:  module.I18n{"vi": "Tạo và sửa tài nguyên", "en": "Create and update resources"},
			DefaultRoles: []string{module.RoleOwner, module.RoleEditor},
		},
		{
			Code:         "resource:archive",
			Description:  module.I18n{"vi": "Lưu trữ tài nguyên", "en": "Archive resources"},
			DefaultRoles: []string{module.RoleOwner},
		},
	}
}

func (*InventoryModule) Migrations() fs.FS {
	sub, err := fs.Sub(migrationFS, "migrations")
	if err != nil {
		panic(err)
	}
	return sub
}

func (*InventoryModule) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		{Code: "resource.create", Label: module.I18n{"vi": "Tạo tài nguyên", "en": "Create resource"}},
		{Code: "resource.update", Label: module.I18n{"vi": "Cập nhật tài nguyên", "en": "Update resource"}},
		{Code: "resource.archive", Label: module.I18n{"vi": "Lưu trữ tài nguyên", "en": "Archive resource"}},
		{Code: "resource.transfer_owner", Label: module.I18n{"vi": "Chuyển người phụ trách tài nguyên", "en": "Transfer resource owner"}},
	}
}

func (*InventoryModule) Settings() []module.SettingDef {
	return []module.SettingDef{
		{
			Key:     "inventory.low_stock_threshold",
			Label:   module.I18n{"vi": "Ngưỡng cảnh báo tài nguyên", "en": "Low stock threshold"},
			Schema:  []byte(`{"type":"integer","minimum":0}`),
			Default: []byte(`10`),
		},
	}
}

func (m *InventoryModule) Extensions() module.Extensions {
	return module.Extensions{
		Search:      []module.SearchProvider{searchProvider{m}},
		Ownership:   []module.OwnershipProvider{ownershipProvider{m}},
		ExportKinds: []module.ExportKind{exportKind{m}},
		Notifications: []module.NotificationType{
			{
				Code:            "inventory.resource_expiring",
				Label:           module.I18n{"vi": "Tài nguyên sắp hết hạn", "en": "Resource expiring"},
				DefaultChannels: []string{"in_app", "email"},
			},
		},
		SavedFilters: []module.SavedFilterTarget{
			{
				Code:       "resources",
				Label:      module.I18n{"vi": "Tài nguyên", "en": "Resources"},
				Permission: "resource:read",
			},
		},
	}
}

func (m *InventoryModule) Init(_ context.Context, d module.Deps) error {
	m.deps, m.pool, m.tx, m.log = d, d.DB, d.Tx, d.Log
	m.q = store.New(d.DB)
	if m.tx == nil && d.DB != nil {
		m.tx = db.Tx{Pool: d.DB}
	}
	if m.log == nil {
		m.log = slog.Default()
	}
	// Page tokens are HMAC-signed with a keyring from env (shared by all replicas). Without it tokens only
	// survive this process, which is fine for dev/tests but logged as a warning.
	ring, err := keys.Parse(os.Getenv("WEBKIT_KEYS_PAGE_TOKEN"))
	if err != nil {
		if ring, err = keys.Generate(); err != nil {
			return err
		}
		m.log.Warn("WEBKIT_KEYS_PAGE_TOKEN not set: using an ephemeral page-token key")
	}
	m.codec = pagination.NewCodec(ring)
	apierr.RegisterI18n("inventory.already_archived", http.StatusConflict, "Tài nguyên đã được lưu trữ", "Resource is already archived")
	return nil
}

// Routes: every route uses Require, so the framework checks the permission before the handler runs. Routes on one
// object use Scoped(scopeOf) (scope read from the stored row); create uses Scoped(createScope) (scope from the body);
// list uses AnyScope (holders of a scoped role pass, and the handler narrows rows to their scopes).
func (m *InventoryModule) Routes(r module.Router) {
	byID := module.Scoped(m.scopeOf)
	r.GET("/resources", m.handleList, module.Require("resource:read"), module.AnyScope(scopeKind), module.Summary("List resources"))
	r.POST("/resources", m.handleCreate, module.Require("resource:write"), module.Scoped(createScope), module.Summary("Create resource"))
	r.GET("/resources/{resource_id}", m.handleGet, module.Require("resource:read"), byID, module.Summary("Get resource"))
	r.PATCH("/resources/{resource_id}", m.handlePatch, module.Require("resource:write"), byID, module.Summary("Update resource"))
	r.POST("/resources/{resource_id}:archive", m.handleArchive, module.Require("resource:archive"), byID, module.Summary("Archive resource"))
	// History: core GET /audit-events?target_type=resource&target_id=<id> (audit rows are written by every mutation).
}

func (m *InventoryModule) now() time.Time {
	if m.deps.Clock != nil {
		return m.deps.Clock.Now().UTC()
	}
	return time.Now().UTC()
}
