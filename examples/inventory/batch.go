package inventory

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/examples/inventory/store"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
	"github.com/hieunyit/webkit/go/platform/crud"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/pagination"
	"github.com/hieunyit/webkit/go/platform/validate"
)

// Bulk actions (J1, docs/guides/bulk-actions.md): the reference shape for a module.
//
//   - routes: r.Batch with the Require of the single-object routes plus AnyScope(scopeKind), because the batch
//     package checks the permission on the scope of EVERY resource (Spec.Scope), like Scoped(scopeOf) does for one;
//   - each resource goes through the same edit as the single endpoints (crud.Apply of PATCH, archiveEdit of :archive)
//     on the row locked in the batch transaction, and returns its audit Change (one entry per resource, one batch_id);
//   - filter mode ("select all N matching") resolves ids with the GET /resources query, narrowed to the scopes where
//     the caller holds the action's permission.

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

// batchFilter is Spec.Filter: the list query (same filters, q, labels, scope) for the scopes where perm is held.
func (m *InventoryModule) batchFilter(perm string) batch.FilterFunc {
	return func(ctx context.Context, q url.Values, limit int) ([]uuid.UUID, int64, error) {
		q = cloneValues(q)
		q.Set("page_size", strconv.Itoa(limit))
		q.Set("include_total", "true")
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "/api/v1/resources?"+q.Encode(), nil)
		if err != nil {
			return nil, 0, err
		}
		page, _, err := pagination.RunList(req, m.deps.Pages, listSchema, m.listSource(perm))
		if err != nil {
			return nil, 0, err
		}
		ids := make([]uuid.UUID, 0, len(page.Items))
		for _, it := range page.Items {
			ids = append(ids, it.ID)
		}
		total := int64(len(ids))
		if page.TotalSize != nil {
			total = *page.TotalSize
		}
		return ids, total, nil
	}
}

// resourceFilterKeys are the filters of GET /resources accepted in filter mode (anything else is 422).
var resourceFilterKeys = []string{"status", "kind", "owner_user_id", "label", "created_at_after", "created_at_before",
	"updated_at_after", "updated_at_before", "q", "scope"}

func cloneValues(q url.Values) url.Values {
	out := make(url.Values, len(q)+2)
	for k, v := range q {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// batchUpdateParams is the body of :batchUpdate besides ids/filter.
type batchUpdateParams struct {
	Labels map[string]*string `json:"labels" validate:"labels"`
	Status *string            `json:"status"`
	Reason string             `json:"reason" validate:"trim,runes=0..500" code:"too_long" msg:"Lý do tối đa 500 ký tự"`
}

func (p *batchUpdateParams) archives() bool { return p.Status != nil && *p.Status == "archived" }

// POST /resources:batchUpdate {ids|filter, labels?, status?: archived, reason?}: all or nothing.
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
		Scope:  m.batchScopes,
		Filter: m.batchFilter("resource:write"), FilterKeys: resourceFilterKeys,
		Lock: batch.LockRows("inventory.resources"),
		Validate: func(p *batchUpdateParams) []apierr.FieldError {
			fe := validate.Fields(p)
			switch {
			case p.Status != nil && *p.Status != "archived":
				fe = append(fe, apierr.Field("/status", apierr.FieldNotInEnum, "Chỉ hỗ trợ status archived"))
			case p.archives() && p.Reason == "":
				fe = append(fe, apierr.Field("/reason", apierr.FieldRequired, "Cần lý do lưu trữ"))
			case p.Status == nil && len(p.Labels) == 0:
				fe = append(fe, apierr.Field("/labels", apierr.FieldRequired, "Cần labels hoặc status"))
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

// POST /resources:batchDelete {ids|filter}: deletes archived resources for good (all or nothing). There is no
// single-resource DELETE (resources keep their history, x-has-history), so deleteIn is used by this action only.
func (m *InventoryModule) handleBatchDelete(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps:       func() module.Deps { return m.deps },
		Permission: "resource:archive",
		Scope:      m.batchScopes,
		Filter:     m.batchFilter("resource:archive"),
		FilterKeys: resourceFilterKeys,
		Lock:       batch.LockRows("inventory.resources"),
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
		return nil, apierr.InvalidStateTransition("Chỉ xoá được tài nguyên đã lưu trữ")
	}
	if _, err := store.New(tx).DeleteResource(ctx, id); err != nil {
		return nil, err
	}
	return change("delete", cur, "", map[string]any{"name": cur.Name, "kind": cur.Kind, "scope_id": cur.ScopeID}), nil
}
