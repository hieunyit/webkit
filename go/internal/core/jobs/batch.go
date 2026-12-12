package jobs

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/batch"
)

func (m *Module) batchDeps() module.Deps {
	return module.Deps{DB: m.svc.DB, Tx: m.svc.Tx, Authz: m.svc.Authz, Audit: m.svc.Audit}
}

// POST /jobs:batchCancel {ids} (J1): all or nothing; every job through cancelJobIn like :cancel (creator or
// system:manage, a job the caller may not see is not_found).
func (m *Module) handleBatchCancel(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: m.batchDeps, Lock: batch.LockRows("core.jobs"), // Permission "": cancelJobIn authorizes each job (route: Authenticated, like :cancel)
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, m.cancelJobIn(ctx, tx, id, nil)
		},
	})(w, r)
}

// POST /jobs:batchRetry {ids} (J1): per item (each failed job is independent); system:manage like :retry.
func (m *Module) handleBatchRetry(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: m.batchDeps, Mode: batch.PerItem, Permission: "system:manage", Lock: batch.LockRows("core.jobs"),
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, m.retryJobIn(ctx, tx, id, nil)
		},
	})(w, r)
}
