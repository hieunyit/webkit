package backend

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/crud"
	"github.com/hieunyit/webkit/go/platform/dataset"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/validate"
	"github.com/hieunyit/webkit/plugins/inventory/backend/store"
)

// Resources is the service "inventory.resources" (module.ProvideService) for other modules. It does no permission
// check: the calling module authorizes its own request first.
type Resources interface {
	// Get returns one resource; module.ErrNotFound when the id is unknown.
	Get(ctx context.Context, id uuid.UUID) (Resource, error)
	// CountOwned counts the active resources owned by userID.
	CountOwned(ctx context.Context, userID uuid.UUID) (int, error)
}

// resources implements Resources and the read-side extensions keyed by kind "resource": SearchProvider,
// OwnershipProvider and PersonalDataProvider.
type resources struct{ m *InventoryModule }

func (resources) Kind() string       { return "resource" }
func (resources) Label() module.I18n { return module.I18n{"vi": "Tài nguyên", "en": "Resource"} }

func (p resources) Get(ctx context.Context, id uuid.UUID) (Resource, error) {
	res, err := p.m.q.GetResource(ctx, id)
	if db.IsNoRows(err) {
		return Resource{}, module.ErrNotFound
	}
	return Resource{InventoryResource: res}, err
}

func (p resources) CountOwned(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := p.m.q.CountActiveOwned(ctx, userID)
	return int(n), err
}

// ExportPersonalData lists the resources the user owns (GET /me/personal-data, section modules.inventory.resource).
// The row version (concurrency metadata, the ETag source) is not personal data and stays out of the export.
func (p resources) ExportPersonalData(ctx context.Context, userID uuid.UUID) (any, error) {
	rows, err := p.m.q.ListOwnedResources(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]personalResource, len(rows))
	for i, r := range rows {
		out[i] = personalResource{InventoryResource: r}
	}
	return out, nil
}

// personalResource is a resource in the personal-data export: the shallower nil Version shadows (and, with
// omitempty, drops) the embedded row's "version".
type personalResource struct {
	store.InventoryResource
	Version *int64 `json:"version,omitempty"`
}

// Search is Ctrl+K (SRCH-01), restricted to the scopes the actor can read.
func (p resources) Search(ctx context.Context, q string, limit int) ([]module.SearchHit, error) {
	return p.SearchIn(ctx, module.SearchQuery{Q: q, Limit: limit})
}

// SearchIn implements module.ScopedSearchProvider. This module stores no scope tree (see listSchema.ScopeSQL), so a
// scope=inventory.customer:<id> request matches that customer exactly; any other scope has no resources here. The
// scope must also be one the actor may read (the permission filter is never widened by the request).
func (p resources) SearchIn(ctx context.Context, sq module.SearchQuery) ([]module.SearchHit, error) {
	set, err := p.m.deps.Authz.ScopeFilter(ctx, "resource:read", scopeKind)
	if err != nil || (!set.All && len(set.IDs) == 0) {
		return nil, err
	}
	if sq.Limit <= 0 || sq.Limit > 50 {
		sq.Limit = p.m.cfg.SearchLimit
	}
	if sq.Scope != nil {
		if sq.Scope.Module != scopeModule || sq.Scope.Kind != scopeKind || (!set.All && !slices.Contains(set.IDs, sq.Scope.ID)) {
			return nil, nil
		}
		set = module.ScopeSet{IDs: []uuid.UUID{sq.Scope.ID}}
	}
	rows, err := p.m.q.SearchResources(ctx, store.SearchResourcesParams{
		Pattern:   "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(sq.Q) + "%",
		AllScopes: set.All, ScopeIds: set.IDs, MaxRows: int32(sq.Limit),
	})
	hits := make([]module.SearchHit, 0, len(rows))
	for _, r := range rows {
		hits = append(hits, module.SearchHit{ID: r.ID, Title: r.Name, Subtitle: r.Kind, Link: "/resources/" + r.ID.String(), Score: 1.0})
	}
	return hits, err
}

// Transfer hands over owned resources before a user is disabled (IAM-04). It runs in the caller's transaction and
// audits every moved row there.
func (p resources) Transfer(ctx context.Context, tx pgx.Tx, from, to uuid.UUID) (int, error) {
	ids, err := p.m.q.WithTx(tx).TransferOwned(ctx, store.TransferOwnedParams{FromUser: from, ToUser: to, Now: p.m.now()})
	for i := 0; err == nil && i < len(ids); i++ {
		err = p.m.deps.Audit.InTx(ctx, tx, module.AuditEntry{
			Action: "resource.transfer_owner", TargetType: "resource", TargetID: ids[i],
			Changes: map[string]any{"before": map[string]any{"owner_user_id": from}, "after": map[string]any{"owner_user_id": to}},
		})
	}
	return len(ids), err
}

// ---- ExportKind: /exports (CSV-02). Streams rows; honours the actor's scopes. ----

type exportKind struct{ m *InventoryModule }

func (exportKind) Code() string       { return "resources" }
func (exportKind) Permission() string { return "resource:read" }
func (exportKind) Columns() []module.ColumnDef {
	return []module.ColumnDef{module.Column("id", "ID", "ID"), module.Column("name", "Tên", "Name"),
		module.Column("kind", "Loại", "Kind"), module.Column("status", "Trạng thái", "Status"),
		module.Column("owner_user_id", "Người phụ trách", "Owner"), module.Column("created_at", "Tạo lúc", "Created at")}
}

// Write params: {"status": "active|archived"} (optional).
func (e exportKind) Write(ctx context.Context, params map[string]any, emit func([]string) error) error {
	set, err := e.m.deps.Authz.ScopeFilter(ctx, "resource:read", scopeKind)
	if err != nil || (!set.All && len(set.IDs) == 0) {
		return err
	}
	status, _ := params["status"].(string)
	return e.m.streamResources(ctx, status, set, emit)
}

// ---- Import: /imports (CSV-01), crud.ImportKind. Natural key = active name; upsert changes the owner. ----

func (m *InventoryModule) importKind() module.ImportKindV2 {
	return crud.ImportKind(crud.ImportSpec[Resource]{
		Code: "resources", Permission: "resource:write", KeyColumn: "name", ExistsMessage: "A resource with this name already exists",
		Columns: []module.ColumnDef{module.Column("name", "Tên", "Name"), module.Column("kind", "Loại", "Kind"),
			module.Column("owner_user_id", "Người phụ trách", "Owner")},
		Parse: m.parseRow,
		Find: func(ctx context.Context, tx pgx.Tx, next Resource) (Resource, bool, error) {
			q := m.q
			if tx != nil {
				q = q.WithTx(tx)
			}
			row, err := q.GetActiveResourceByName(ctx, next.Name)
			if db.IsNoRows(err) {
				return Resource{}, false, nil
			}
			return Resource{InventoryResource: row}, err == nil, err
		},
		// An import with a scope may only update resources of that customer; the kind never changes.
		Merge: func(cur, next Resource) (Resource, map[string]string) {
			if cur.Kind != next.Kind {
				return cur, map[string]string{"kind": "The kind of an existing resource cannot change"}
			} else if idOf(cur.ScopeID) != idOf(next.ScopeID) {
				return cur, map[string]string{"name": "A resource with this name belongs to another scope"}
			}
			cur.OwnerUserID = next.OwnerUserID
			return cur, nil
		},
		Insert: func(ctx context.Context, tx pgx.Tx, next Resource) error {
			_, c, err := m.insert(ctx, tx, next)
			if err != nil {
				return err
			}
			return m.deps.Record(ctx, tx, c)
		},
		Update: func(ctx context.Context, tx pgx.Tx, _, merged Resource, diff map[string]any) error {
			res, err := m.store(ctx, tx, merged)
			if err != nil {
				return err
			}
			return m.deps.Record(ctx, tx, change("update", res, "", diff))
		},
	})
}

// parseRow validates an import row like POST /resources; an import with a scope creates resources in it.
func (m *InventoryModule) parseRow(ctx context.Context, req module.ImportRequest, row map[string]string) (Resource, map[string]string) {
	in := resourceInput{Name: row["name"], Kind: row["kind"]}
	errs := validate.Columns(validate.Fields(&in))
	actor, _ := module.ActorFrom(ctx)
	next := Resource{InventoryResource: store.InventoryResource{ID: db.NewID(), Name: in.Name, Kind: in.Kind,
		OwnerUserID: actor.ID, Labels: map[string]string{}, CreatedAt: m.now()}}
	if s := strings.TrimSpace(row["owner_user_id"]); s != "" {
		var err error
		if next.OwnerUserID, err = uuid.Parse(s); err != nil {
			errs["owner_user_id"] = "Not a UUID"
		} else if m.deps.Users != nil {
			if _, err := m.deps.Users.Get(ctx, next.OwnerUserID); err != nil {
				errs["owner_user_id"] = "Owner not found"
			}
		}
	}
	if req.Scope != nil && req.Scope.Module == scopeModule && req.Scope.Kind == scopeKind {
		next.ScopeID = &req.Scope.ID
	}
	return next, errs
}

func idOf(p *uuid.UUID) uuid.UUID {
	if p == nil {
		return uuid.Nil
	}
	return *p
}

// resourcesDataset is the reporting dataset "inventory.resources" (R2, docs/en/guides/reporting.md): resource counts by
// kind, status and env label, narrowed to the customers where the actor holds resource:read (scope-aware, like the
// list). It has the shape of the exported view inventory_api.resources_summary but reads the table on the plugin's
// own pool (Deps.DB), so the time it takes counts against the plugin's limits, not the core's.
type resourcesDataset struct{ m *InventoryModule }

var (
	resourceKinds    = []string{"server", "database", "cluster"}
	resourceStatuses = []string{"active", "archived"}
)

func (resourcesDataset) Dataset() module.DatasetSpec {
	l := func(vi, en string) module.I18n { return module.I18n{"vi": vi, "en": en} }
	return module.DatasetSpec{
		ID: "inventory.resources", Title: l("Tài nguyên theo loại, trạng thái, môi trường", "Resources by kind, status and env"),
		Description: l("Số tài nguyên trong các khách hàng bạn được xem.", "Number of resources in the customers you may read."),
		Metrics:     []module.DatasetMetric{{Name: "count", Label: l("Số lượng", "Count"), Type: module.DatasetInteger, Aggregation: module.AggCount}},
		Dimensions: []module.DatasetDimension{
			{Name: "kind", Label: l("Loại", "Kind"), Type: module.DatasetString, Values: resourceKinds, ValueLabels: map[string]module.I18n{
				"server": l("Máy chủ", "Server"), "database": l("Cơ sở dữ liệu", "Database"), "cluster": l("Cụm", "Cluster")}},
			{Name: "status", Label: l("Trạng thái", "Status"), Type: module.DatasetString, Values: resourceStatuses, ValueLabels: map[string]module.I18n{
				"active": l("Đang dùng", "Active"), "archived": l("Đã lưu trữ", "Archived")}},
			{Name: "env", Label: l("Môi trường", "Environment"), Type: module.DatasetString},
		},
		Filters: []module.DatasetFilter{
			{Name: "kind", Label: l("Loại", "Kind"), Type: module.DatasetString, Values: resourceKinds},
			{Name: "status", Label: l("Trạng thái", "Status"), Type: module.DatasetString, Values: resourceStatuses},
			{Name: "env", Label: l("Môi trường", "Environment"), Type: module.DatasetString},
		},
		Permissions: []string{"resource:read"}, Scoped: true, MaxRows: 500,
	}
}

func (d resourcesDataset) Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error) {
	set, err := d.m.deps.Authz.ScopeFilter(ctx, "resource:read", scopeKind)
	if err != nil {
		return nil, err
	}
	src := dataset.Source{
		From:    "inventory.resources r",
		Columns: map[string]string{"kind": "r.kind", "status": "r.status", "env": "COALESCE(r.labels->>'env', '')"},
		Metrics: map[string]string{"count": "count(*)"},
	}
	if !set.All { // resources without a customer are visible to system-wide readers only, like GET /resources
		src.Where, src.Args = []string{"r.scope_id = ANY($1)"}, []any{append([]uuid.UUID{}, set.IDs...)}
	}
	return dataset.Run(ctx, d.m.pool, d.Dataset(), q, src)
}
