package rbac

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
)

// POST /role-bindings:batchDelete {items: [{id, version}]} (J1, M3): all or nothing. Every binding goes through prepareDeleteBinding and
// deleteBindingIn, exactly like DELETE /role-bindings/{id}: member:manage on the binding's scope, super admin in a
// step-up session for a super admin binding, the last-super-admin guard (on rows locked in the batch transaction,
// so deleting several super admin bindings at once still leaves one), session strip and audit. If-Match (spec 5.1):
// the binding's version is compared where DELETE compares If-Match, after member:manage on its scope, so a stale
// version never reveals a binding the caller may not manage (etag_mismatch for that binding).
func (s *Service) handleBatchDeleteBindings(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: func() module.Deps { return module.Deps{DB: s.DB, Tx: s.Tx, Authz: s, Audit: s.Audit} },
		Lock: batch.LockRows("core.role_bindings"), Versioned: true,
		Reapplicable: true, // B7-L: state through tx only, deterministic under Lock
		// Permission "" : prepareDeleteBinding is the authorization of every object (scope-aware).
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			d, err := s.prepareDeleteBinding(ctx, id, func(bv *RoleBindingView) error { return batch.CheckVersion(ctx, bv.Version) })
			if err != nil {
				return nil, err
			}
			return nil, s.deleteBindingIn(ctx, tx, id, d.bv, d.scope, d.roleCode, d.isAdminRole) // audits itself
		},
	})(w, r)
}
