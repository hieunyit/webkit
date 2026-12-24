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

// POST /jobs:batchCancel {items: [{id, version}]} (J1, M3): all or nothing; every job through cancelJobIn like
// :cancel (creator or system:manage, a job the caller may not see is not_found), and the job's version compared
// where :cancel compares If-Match, after that visibility check (etag_mismatch when stale).
func (m *Module) handleBatchCancel(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: m.batchDeps, Lock: batch.LockRows("core.jobs"), Versioned: true, Reapplicable: true, // Permission "": cancelJobIn authorizes each job (route: Authenticated, like :cancel)
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, m.cancelJobIn(ctx, tx, id, func(j *JobRecord) error { return batch.CheckVersion(ctx, j.Version) })
		},
	})(w, r)
}

// POST /jobs:batchRetry {items: [{id, version}]} (J1, M3): per item (each failed job is independent);
// system:manage like :retry; a stale version fails only that job (etag_mismatch).
func (m *Module) handleBatchRetry(w http.ResponseWriter, r *http.Request) {
	batch.Handler(batch.Spec[batch.None]{
		Deps: m.batchDeps, Mode: batch.PerItem, Permission: "system:manage",
		Lock: batch.LockRows("core.jobs"), Versions: batch.RowVersions("core.jobs"),
		Reapplicable: true, // B7-L: state through tx only, deterministic under Lock
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
			return nil, m.retryJobIn(ctx, tx, id, nil)
		},
	})(w, r)
}
