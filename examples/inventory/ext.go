package inventory

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/examples/inventory/store"
	"github.com/hieunyit/webkit/go/module"
)

// ---- SearchProvider: Ctrl+K (SRCH-01). Restricted to the scopes the actor can read. ----

type searchProvider struct{ m *InventoryModule }

func (searchProvider) Kind() string       { return "resource" }
func (searchProvider) Label() module.I18n { return module.I18n{"vi": "Tài nguyên", "en": "Resource"} }

func (p searchProvider) Search(ctx context.Context, q string, limit int) ([]module.SearchHit, error) {
	return p.SearchIn(ctx, module.SearchQuery{Q: q, Limit: limit})
}

// SearchIn implements module.ScopedSearchProvider. This module stores no scope tree (see listSchema.ScopeSQL), so a
// scope=inventory.customer:<id> request matches that customer exactly; any other scope has no resources here. The
// scope must also be one the actor may read (the permission filter is never widened by the request).
func (p searchProvider) SearchIn(ctx context.Context, sq module.SearchQuery) ([]module.SearchHit, error) {
	q, limit := sq.Q, sq.Limit
	set, err := p.m.deps.Authz.ScopeFilter(ctx, "resource:read", scopeKind)
	if err != nil || (!set.All && len(set.IDs) == 0) {
		return nil, err
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	if sq.Scope != nil {
		if sq.Scope.Module != scopeModule || sq.Scope.Kind != scopeKind || (!set.All && !slices.Contains(set.IDs, sq.Scope.ID)) {
			return nil, nil
		}
		set = module.ScopeSet{IDs: []uuid.UUID{sq.Scope.ID}}
	}
	rows, err := p.m.q.SearchResources(ctx, store.SearchResourcesParams{
		Pattern: "%" + escapeLike(q) + "%", AllScopes: set.All, ScopeIds: set.IDs, MaxRows: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	hits := make([]module.SearchHit, 0, len(rows))
	for _, r := range rows {
		hits = append(hits, module.SearchHit{
			ID: r.ID, Title: r.Name, Subtitle: r.Kind, Link: "/resources/" + r.ID.String(), Score: 1.0,
		})
	}
	return hits, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ---- ExportKind: /exports (CSV-02). Streams rows; honours the actor's scopes. ----

type exportKind struct{ m *InventoryModule }

func (exportKind) Code() string       { return "resources" }
func (exportKind) Permission() string { return "resource:read" }
func (exportKind) Columns() []module.ColumnDef {
	col := func(k, vi, en string) module.ColumnDef {
		return module.ColumnDef{Key: k, Label: module.I18n{"vi": vi, "en": en}}
	}
	return []module.ColumnDef{
		col("id", "ID", "ID"), col("name", "Tên", "Name"), col("kind", "Loại", "Kind"), col("status", "Trạng thái", "Status"),
		col("owner_user_id", "Người phụ trách", "Owner"), col("created_at", "Tạo lúc", "Created at"),
	}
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

// ---- OwnershipProvider: hand over owned resources before a user is disabled (IAM-04). ----

type ownershipProvider struct{ m *InventoryModule }

func (ownershipProvider) Kind() string { return "resource" }

func (p ownershipProvider) CountOwned(ctx context.Context, userID uuid.UUID) (int, error) {
	n, err := p.m.q.CountActiveOwned(ctx, userID)
	return int(n), err
}

// Transfer runs in the caller's transaction and audits every moved row (same tx).
func (p ownershipProvider) Transfer(ctx context.Context, tx pgx.Tx, from, to uuid.UUID) (int, error) {
	ids, err := p.m.q.WithTx(tx).TransferOwned(ctx, store.TransferOwnedParams{FromUser: from, ToUser: to, Now: p.m.now()})
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := p.m.deps.Audit.InTx(ctx, tx, module.AuditEntry{
			Action: "resource.transfer_owner", TargetType: "resource", TargetID: id,
			Changes: map[string]any{"before": map[string]any{"owner_user_id": from}, "after": map[string]any{"owner_user_id": to}},
		}); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}
