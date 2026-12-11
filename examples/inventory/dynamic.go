package inventory

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hieunyit/webkit/go/module"
)

// Hand-written SQL lives here, not in queries/: the list endpoint takes user-chosen filters, sort order and a keyset
// cursor (platform/query builds WHERE/ORDER BY at request time), which sqlc cannot express as a static statement.

// scopePredicate restricts rows to what the actor may read (spec 10.3: permission filter inside SQL).
// Returns ("", nil) when the actor holds the permission system-wide.
func scopePredicate(set module.ScopeSet, col string, argIdx int) (string, []any) {
	if set.All {
		return "", nil
	}
	return fmt.Sprintf("%s = ANY($%d)", col, argIdx), []any{set.IDs}
}

const resourceCols = `r.id, r.name, r.kind, r.status, r.owner_user_id, r.scope_id, r.labels, r.version,
	r.archived_at, r.archive_reason, r.created_at, r.updated_at`

func (m *InventoryModule) queryResources(ctx context.Context, where string, args []any, orderBy string, limit int) ([]Resource, error) {
	sql := `SELECT ` + resourceCols + ` FROM inventory.resources r`
	if where != "" {
		sql += ` WHERE ` + where
	}
	sql += fmt.Sprintf(` ORDER BY %s LIMIT %d`, orderBy, limit)
	rows, err := m.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Resource{}
	for rows.Next() {
		var r Resource
		if err := rows.Scan(&r.ID, &r.Name, &r.Kind, &r.Status, &r.OwnerUserID, &r.ScopeID, &r.Labels, &r.Version,
			&r.ArchivedAt, &r.ArchiveReason, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		if r.Labels == nil {
			r.Labels = map[string]string{}
		}
		items = append(items, r)
	}
	return items, rows.Err()
}

func (m *InventoryModule) countResources(ctx context.Context, where string, args []any) (int64, error) {
	sql := `SELECT count(*) FROM inventory.resources r`
	if where != "" {
		sql += ` WHERE ` + strings.TrimSpace(where)
	}
	var n int64
	err := m.pool.QueryRow(ctx, sql, args...).Scan(&n)
	return n, err
}

// streamResources is hand-written (not sqlc) because a sqlc :many query materialises every row in a slice, which made
// the export hold the whole table in memory. Here pgx reads the result set incrementally and each row goes straight to
// emit, so memory stays constant for any row count (CSV-02: streaming export).
func (m *InventoryModule) streamResources(ctx context.Context, status string, set module.ScopeSet, emit func([]string) error) error {
	rows, err := m.pool.Query(ctx, `SELECT id, name, kind, status, owner_user_id, created_at FROM inventory.resources
		WHERE ($1::text = '' OR status = $1) AND ($2::bool OR scope_id = ANY($3::uuid[]))
		ORDER BY created_at DESC, id`, status, set.All, set.IDs)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, owner      uuid.UUID
			name, kind, st string
			created        time.Time
		)
		if err := rows.Scan(&id, &name, &kind, &st, &owner, &created); err != nil {
			return err
		}
		if err := emit([]string{id.String(), name, kind, st, owner.String(), created.UTC().Format("2006-01-02T15:04:05Z")}); err != nil {
			return err
		}
	}
	return rows.Err()
}
