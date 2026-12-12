package backend

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/crud"
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/plugins/inventory/backend/store"
)

// Resource is the API representation of inventory.resources: the sqlc row (json tags and the hidden version come
// from sqlc.yaml) plus the optional expand=owner_user.
type Resource struct {
	store.InventoryResource
	OwnerRef *userRef `json:"owner_user,omitempty"`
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

// rows is the locked read-modify-write of a resource (crud.Rows): FOR UPDATE, If-Match, then store.
func (m *InventoryModule) rows() crud.Rows[Resource] {
	return crud.Rows[Resource]{Store: m.store, Version: func(r Resource) int64 { return r.Version },
		Lock: func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Resource, error) {
			row, err := m.q.WithTx(tx).GetResourceForUpdate(ctx, id)
			return Resource{InventoryResource: row}, db.NotFound(err)
		}}
}

// store writes the mutable fields and bumps version; a version that moved on is 412.
func (m *InventoryModule) store(ctx context.Context, tx pgx.Tx, r Resource) (Resource, error) {
	row, err := m.q.WithTx(tx).UpdateResource(ctx, store.UpdateResourceParams{
		ID: r.ID, Name: r.Name, OwnerUserID: r.OwnerUserID, Labels: r.Labels, Status: r.Status,
		ArchivedAt: r.ArchivedAt, ArchiveReason: r.ArchiveReason, UpdatedAt: m.now(), Version: r.Version,
	})
	if db.IsNoRows(err) {
		return Resource{}, apierr.ETagMismatch()
	}
	return Resource{InventoryResource: row}, m.mapWriteErr(ctx, r.Name, err)
}

// insert creates a resource; its change audits the new fields (resource.create).
func (m *InventoryModule) insert(ctx context.Context, tx pgx.Tx, r Resource) (Resource, *module.Change, error) {
	row, err := m.q.WithTx(tx).InsertResource(ctx, store.InsertResourceParams{ID: r.ID, Name: r.Name, Kind: r.Kind,
		OwnerUserID: r.OwnerUserID, ScopeID: r.ScopeID, Labels: r.Labels, CreatedAt: r.CreatedAt})
	res := Resource{InventoryResource: row}
	return res, change("create", res, "", map[string]any{
		"name": row.Name, "kind": row.Kind, "owner_user_id": row.OwnerUserID, "scope_id": row.ScopeID, "labels": row.Labels,
	}), m.mapWriteErr(ctx, r.Name, err)
}

// checkOwner: owner_user_id must name a user. The plugin never references the core schema (no FK to core.users, its
// role has no privilege there): the user is looked up through Deps.Users (core_api.users_public). The same 422 as the
// former foreign key.
func (m *InventoryModule) checkOwner(ctx context.Context, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	var err error
	if m.deps.Users != nil {
		_, err = m.deps.Users.Get(ctx, *id)
	} else { // apps wired without a user reader (tests): the same core_api view, on the module pool
		var ok bool
		if err = m.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core_api.users_public WHERE id = $1)`, *id).Scan(&ok); err == nil && !ok {
			err = module.ErrNotFound
		}
	}
	if errors.Is(err, module.ErrNotFound) {
		return apierr.Validation(apierr.Field("/owner_user_id", "not_found_reference", "Owner not found"))
	}
	return err
}

// mapWriteErr turns constraint violations into standard API errors (unique index, check). The conflicting id is
// looked up on the pool, NOT the failing transaction: after 23505 the tx is aborted (EXT W6).
func (m *InventoryModule) mapWriteErr(ctx context.Context, name string, err error) error {
	if db.IsUniqueViolation(err) { // resources_name_active_uq
		id, qerr := m.q.GetActiveResourceIDByName(ctx, name)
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
	case "23514":
		return apierr.Validation(apierr.Field("/", "invalid_format", "The data violates a database constraint"))
	}
	return err
}

// change is the audit entry resource.<action> and the event inventory.resource.<action>d (create -> created,
// update -> updated, archive -> archived) of a write; no diff, no change (nothing to audit).
func change(action string, res Resource, reason string, diff map[string]any) *module.Change {
	if diff == nil {
		return nil
	}
	return &module.Change{
		Audit: module.AuditEntry{Action: "resource." + action, TargetType: "resource", TargetID: res.ID, Changes: diff, Reason: reason},
		Event: "inventory.resource." + action + "d", Data: map[string]any{"id": res.ID, "name": res.Name, "status": res.Status},
	}
}

// Hand-written SQL (not in queries/): the list takes user-chosen filters, sort and a keyset cursor built at request
// time by pagination.ParseList, which sqlc cannot express as a static statement.

func (m *InventoryModule) queryResources(ctx context.Context, where string, args []any, orderBy string, limit int) ([]Resource, error) {
	rows, _ := m.pool.Query(ctx, fmt.Sprintf(`SELECT r.* FROM inventory.resources r WHERE %s ORDER BY %s LIMIT %d`, where, orderBy, limit), args...)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Resource, error) {
		r, err := pgx.RowToStructByName[store.InventoryResource](row)
		return Resource{InventoryResource: r}, err
	})
}

func (m *InventoryModule) countResources(ctx context.Context, where string, args []any) (n int64, err error) {
	err = m.pool.QueryRow(ctx, `SELECT count(*) FROM inventory.resources r WHERE `+where, args...).Scan(&n)
	return n, err
}

// streamResources is hand-written (not sqlc) because a sqlc :many query materialises every row in a slice; here pgx
// reads the result incrementally and each row goes straight to emit, so memory stays constant (CSV-02). A query error
// is reported by ForEachRow / CollectRows (pgx returns Rows carrying it).
func (m *InventoryModule) streamResources(ctx context.Context, status string, set module.ScopeSet, emit func([]string) error) error {
	rows, _ := m.pool.Query(ctx, `SELECT id, name, kind, status, owner_user_id, created_at FROM inventory.resources
		WHERE ($1::text = '' OR status = $1) AND ($2::bool OR scope_id = ANY($3::uuid[]))
		ORDER BY created_at DESC, id`, status, set.All, set.IDs)
	var (
		id, owner      uuid.UUID
		name, kind, st string
		created        time.Time
	)
	_, err := pgx.ForEachRow(rows, []any{&id, &name, &kind, &st, &owner, &created}, func() error {
		return emit([]string{id.String(), name, kind, st, owner.String(), created.UTC().Format("2006-01-02T15:04:05Z")})
	})
	return err
}
