package backend

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
	"github.com/hieunyit/webkit/go/platform/crud"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/validate"
	"github.com/hieunyit/webkit/plugins/inventory/backend/store"
)

// Bulk actions (J1, docs/en/guides/bulk-actions.md): the reference shape for a module.
//
//   - routes: r.Batch with the Require of the single-object routes plus AnyScope(scopeKind), because the batch
//     package checks the permission on the scope of EVERY resource (Spec.Scope), like Scoped(scopeOf) does for one;
//   - each resource goes through the same edit as the single endpoints (crud.Apply of PATCH, archiveEdit of :archive)
//     on the row locked in the batch transaction, and returns its audit Change (one entry per resource, one batch_id);
//   - If-Match (spec 5.1, M3): both actions change existing resources, so the body is items [{id, version}] (the
//     resource's version, its ETag) compared on the locked row (batch.RowVersions) like PATCH and :archive compare
//     If-Match; a stale resource fails with etag_mismatch and the batch rolls back. There is no filter mode
//     (a filter carries no versions): "select all N" lists the resources (GET /resources, with version) and sends
//     items.

// batchScopes is Spec.Scope: the permission scope of each resource in one query (missing ids are not_found).
func (m *InventoryModule) batchScopes(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]*module.ScopeRef, error) {
	rows, err := m.q.WithTx(tx).GetResourceScopes(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]*module.ScopeRef, len(rows))
	for _, row := range rows {
		out[row.ID] = scopeRefOf(row.ScopeID)
	}
	return out, nil
}

// batchUpdateParams is the body of :batchUpdate besides ids/filter.
type batchUpdateParams struct {
	Labels map[string]*string `json:"labels" validate:"labels"`
	Status *string            `json:"status"`
	Reason string             `json:"reason" validate:"trim,runes=0..500" code:"too_long" msg:"Reason must be at most 500 characters"`
}

func (p *batchUpdateParams) archives() bool { return p.Status != nil && *p.Status == "archived" }

// POST /resources:batchUpdate {items, labels?, status?: archived, reason?}: all or nothing.
func (m *InventoryModule) handleBatchUpdate(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batchUpdateParams]{
		Deps:       func() module.Deps { return m.deps },
		Permission: "resource:write",
		MorePermissions: func(p *batchUpdateParams) []string { // archiving needs what :archive needs
			if p.archives() {
				return []string{"resource:archive"}
			}
			return nil
		},
		Scope:        m.batchScopes,
		Lock:         batch.LockRows("inventory.resources"),
		Versions:     batch.RowVersions("inventory.resources"),
		Reapplicable: true, // state through tx only, deterministic under Lock (large batches, B7-L)
		Validate: func(p *batchUpdateParams) []apierr.FieldError {
			fe := validate.Fields(p)
			switch {
			case p.Status != nil && *p.Status != "archived":
				fe = append(fe, apierr.Field("/status", apierr.FieldNotInEnum, "Only status archived is supported"))
			case p.archives() && p.Reason == "":
				fe = append(fe, apierr.Field("/reason", apierr.FieldRequired, "A reason is required"))
			case p.Status == nil && len(p.Labels) == 0:
				fe = append(fe, apierr.Field("/labels", apierr.FieldRequired, "labels or status is required"))
			}
			return fe
		},
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, p *batchUpdateParams) (*module.Change, error) {
			cur, err := m.rows().Lock(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			labels := struct {
				Labels map[string]*string `json:"labels"`
			}{p.Labels}
			archive := m.archiveEdit(p.Reason)
			res, diff, err := m.rows().Apply(ctx, tx, cur, func(next *Resource) error {
				if err := crud.Apply(next, &labels); err != nil { // the PATCH edit
					return err
				}
				if p.archives() {
					return archive(next) // the :archive edit
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
			if p.archives() {
				return change("archive", res, p.Reason, diff), nil
			}
			return change("update", res, "", diff), nil // labels already equal: nothing to audit
		},
	})(w, r)
}

// POST /resources:batchDelete {items}: deletes archived resources for good (all or nothing). There is no
// single-resource DELETE (resources keep their history, x-has-history), so deleteIn is used by this action only.
func (m *InventoryModule) handleBatchDelete(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps:         func() module.Deps { return m.deps },
		Permission:   "resource:archive",
		Scope:        m.batchScopes,
		Lock:         batch.LockRows("inventory.resources"),
		Versions:     batch.RowVersions("inventory.resources"),
		Reapplicable: true, // state through tx only, deterministic under Lock (large batches, B7-L)
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return m.deleteIn(ctx, tx, id)
		},
	})(w, r)
}

// deleteIn deletes one archived resource in tx and returns its audit change (resource.delete); an active one is
// invalid_state_transition (archive it first). The audit trail of the resource stays.
func (m *InventoryModule) deleteIn(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*module.Change, error) {
	cur, err := m.rows().Lock(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if cur.Status != "archived" {
		return nil, apierr.InvalidStateTransition("Only an archived resource can be deleted")
	}
	if _, err := store.New(tx).DeleteResource(ctx, id); err != nil {
		return nil, err
	}
	return change("delete", cur, "", map[string]any{"name": cur.Name, "kind": cur.Kind, "scope_id": cur.ScopeID}), nil
}
