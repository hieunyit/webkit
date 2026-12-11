package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/etag"

	"github.com/hieunyit/webkit/examples/inventory/store"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Resource is the API representation of inventory.resources.
type Resource struct {
	ID            uuid.UUID         `json:"id"`
	Name          string            `json:"name"`
	Kind          string            `json:"kind"`
	Status        string            `json:"status"`
	OwnerUserID   uuid.UUID         `json:"owner_user_id"`
	OwnerRef      *userRef          `json:"owner_user,omitempty"`
	ScopeID       *uuid.UUID        `json:"scope_id"`
	Labels        map[string]string `json:"labels"`
	ArchivedAt    *time.Time        `json:"archived_at,omitempty"`
	ArchiveReason *string           `json:"archive_reason,omitempty"`
	Version       int64             `json:"-"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

type userRef struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

func (r Resource) ETag() string { return etag.Format(r.Version) }

func scopeRefOf(id *uuid.UUID) *module.ScopeRef {
	if id == nil {
		return nil
	}
	return &module.ScopeRef{Module: scopeModule, Kind: scopeKind, ID: *id}
}

// toResource converts a generated row to the API representation.
func toResource(row store.InventoryResource) Resource {
	r := Resource{
		ID: row.ID, Name: row.Name, Kind: row.Kind, Status: row.Status, OwnerUserID: row.OwnerUserID,
		ScopeID: row.ScopeID, Labels: row.Labels, ArchivedAt: row.ArchivedAt, ArchiveReason: row.ArchiveReason,
		Version: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if r.Labels == nil {
		r.Labels = map[string]string{}
	}
	return r
}

// getResource loads one resource; forUpdate locks the row (use inside a transaction before changing it).
func getResource(ctx context.Context, q *store.Queries, id uuid.UUID, forUpdate bool) (Resource, error) {
	get := q.GetResource
	if forUpdate {
		get = q.GetResourceForUpdate
	}
	row, err := get(ctx, id)
	if err != nil {
		return Resource{}, db.NotFound(err)
	}
	return toResource(row), nil
}

func insertResource(ctx context.Context, q, pool *store.Queries, r Resource) (Resource, error) {
	row, err := q.InsertResource(ctx, store.InsertResourceParams{
		ID: r.ID, Name: r.Name, Kind: r.Kind, OwnerUserID: r.OwnerUserID, ScopeID: r.ScopeID, Labels: r.Labels, CreatedAt: r.CreatedAt,
	})
	return toResource(row), mapWriteErr(ctx, pool, r.Name, err)
}

// updateResource writes the mutable fields and bumps version; the caller holds the row lock (FOR UPDATE).
func updateResource(ctx context.Context, q, pool *store.Queries, r Resource, now time.Time) (Resource, error) {
	row, err := q.UpdateResource(ctx, store.UpdateResourceParams{
		ID: r.ID, Name: r.Name, OwnerUserID: r.OwnerUserID, Labels: r.Labels, Status: r.Status,
		ArchivedAt: r.ArchivedAt, ArchiveReason: r.ArchiveReason, UpdatedAt: now, Version: r.Version,
	})
	if db.IsNoRows(err) {
		return Resource{}, apierr.ETagMismatch()
	}
	return toResource(row), mapWriteErr(ctx, pool, r.Name, err)
}

// mapWriteErr turns constraint violations into standard API errors (unique index, FK, check). pool must NOT be the
// failing transaction: after 23505 the tx is aborted and any further query on it fails (EXT W6), so the conflicting
// id is looked up on the pool, where the committed row is visible.
func mapWriteErr(ctx context.Context, pool *store.Queries, name string, err error) error {
	if db.IsUniqueViolation(err) { // resources_name_active_uq
		id, qerr := pool.GetActiveResourceIDByName(ctx, name)
		if qerr != nil {
			return apierr.AlreadyExists("")
		}
		return apierr.AlreadyExists(id.String())
	}
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch pg.Code {
	case "23503": // resources_owner_fk
		return apierr.Validation(apierr.Field("/owner_user_id", "not_found_reference", "Người phụ trách không tồn tại"))
	case "23514":
		return apierr.Validation(apierr.Field("/", "invalid_format", fmt.Sprintf("Dữ liệu vi phạm ràng buộc %s", pg.ConstraintName)))
	}
	return err
}
