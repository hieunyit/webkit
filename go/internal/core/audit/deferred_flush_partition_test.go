package audit_test

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/webkit"
)

// countingTracer counts the statements sent on the pool (a pgx batch is one TraceBatchStart).
type countingTracer struct{ queries, batches atomic.Int64 }

func (c *countingTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.queries.Add(1)
	return ctx
}
func (c *countingTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
func (c *countingTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	c.batches.Add(1)
	return ctx
}
func (c *countingTracer) TraceBatchQuery(context.Context, *pgx.Conn, pgx.TraceBatchQueryData) {}
func (c *countingTracer) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData)     {}

// TestQ1_DeferredFlushOneBatchValidChain: a deferred flush of N entries under hash_chain locks the chain head once and
// appends every entry in ONE pgx batch (the head lock no longer grows by two round trips per entry), and the chain
// stays valid and in buffer order, interleaved with single writes.
func TestQ1_DeferredFlushOneBatchValidChain(t *testing.T) {
	base := testPool(t)
	resetAuditTables(t, base)
	ctx := context.Background()
	tr := &countingTracer{}
	pool, err := db.ConnectWithOptions(ctx, base.Config().ConnString(), db.Options{MaxConns: 4, Tracer: tr})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	mod := audit.New()
	app := webkit.New(&config.Config{}).UseCore(mod).SetDeps(func(d *module.Deps) { d.DB, d.Tx = pool, db.Tx{Pool: pool} })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := mod.Service()
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.0.0.1"})
	write1 := func(n int) {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return svc.InTx(actx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uuid.New(), Changes: map[string]any{"n": fmt.Sprint(n)}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	write1(0)
	const n = 25
	var queries, batches int64
	var targets []uuid.UUID
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		d := &audit.Deferred{}
		dctx := audit.WithDeferred(actx, d)
		for i := 0; i < n; i++ {
			targets = append(targets, uuid.New())
			if err := svc.InTx(dctx, tx, module.AuditEntry{Action: "user.invited", TargetType: "user", TargetID: targets[i]}); err != nil {
				return err
			}
		}
		q0, b0 := tr.queries.Load(), tr.batches.Load()
		if err := d.Flush(tx); err != nil {
			return err
		}
		queries, batches = tr.queries.Load()-q0, tr.batches.Load()-b0
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if batches != 1 || queries != 1 { // LockChainHead + one batch of n appends
		t.Fatalf("flush of %d entries: %d statements + %d batches, want 1 + 1", n, queries, batches)
	}
	write1(1)
	vr, err := svc.VerifyChain(ctx)
	if err != nil || !vr.Valid || vr.Checked != n+2 {
		t.Fatalf("verify: %+v err=%v", vr, err)
	}
	var first, last int64
	if err := pool.QueryRow(ctx, `SELECT min(seq), max(seq) FROM core.audit_events WHERE action = 'user.invited'`).Scan(&first, &last); err != nil {
		t.Fatal(err)
	}
	var order []uuid.UUID
	rows, err := pool.Query(ctx, `SELECT target_id FROM core.audit_events WHERE action = 'user.invited' ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		_ = rows.Scan(&id)
		order = append(order, id)
	}
	rows.Close()
	if last-first != n-1 || len(order) != n || order[0] != targets[0] || order[n-1] != targets[n-1] {
		t.Fatalf("seq %d..%d, %d rows, buffer order kept: %v", first, last, len(order), len(order) == n && order[0] == targets[0])
	}
}

// TestQ1_AuditIncludeTotalExact: total_size stays exact whether it comes from the page itself (one page holds the
// whole result: no count query) or from count(*) (several pages, and on a later page).
func TestQ1_AuditIncludeTotalExact(t *testing.T) {
	pool := testPool(t)
	resetAuditTables(t, pool)
	ctx := context.Background()
	mod := audit.New()
	app := webkit.New(&config.Config{}).UseCore(mod).SetDeps(func(d *module.Deps) { d.DB, d.Tx = pool, db.Tx{Pool: pool} })
	if err := app.Build(ctx); err != nil {
		t.Fatal(err)
	}
	svc := mod.Service()
	actx := module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New(), IP: "10.0.0.1"})
	for i := 0; i < 3; i++ {
		if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return svc.InTx(actx, tx, module.AuditEntry{Action: "user.update", TargetType: "user", TargetID: uuid.New()})
		}); err != nil {
			t.Fatal(err)
		}
	}
	from, to := time.Now().Add(-time.Hour), time.Now().Add(time.Hour) // fixed window: the page_token binds the filter
	for _, size := range []int{50, 3, 2, 1} {
		res, err := svc.Query(ctx, audit.Filter{PageSize: size, IncludeTotal: true, OccurredAfter: from, OccurredBefore: to}, nil)
		if err != nil || res.TotalSize == nil || *res.TotalSize != 3 {
			t.Fatalf("page_size %d: %+v err=%v", size, res, err)
		}
		if size < 3 {
			next, err := svc.Query(ctx, audit.Filter{PageSize: size, IncludeTotal: true, OccurredAfter: from, OccurredBefore: to, PageToken: res.NextPageToken}, nil)
			if err != nil || next.TotalSize == nil || *next.TotalSize != 3 {
				t.Fatalf("page 2 of size %d: %+v err=%v", size, next, err)
			}
		}
	}
}

// TestQ1_PartitionDDLLockTimeout: partition DDL never queues behind a long reader of core.audit_events (its ACCESS
// EXCLUSIVE request would block every audit write queued behind it): it gives up after DDLLockTimeout with
// lock_not_available, and succeeds once the reader is gone.
func TestQ1_PartitionDDLLockTimeout(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	svc := newSvc(t, pool)
	month := time.Date(2099, 7, 1, 0, 0, 0, 0, time.UTC)
	// A partition of a table referenced by an FK (audit_pii) cannot be dropped while attached: detach first.
	drop := func() {
		_, _ = pool.Exec(ctx, `DO $$ BEGIN IF to_regclass('core.audit_events_2099_07') IS NOT NULL THEN
			ALTER TABLE core.audit_events DETACH PARTITION core.audit_events_2099_07; DROP TABLE core.audit_events_2099_07; END IF; END $$`)
	}
	drop()
	defer drop()
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('core.audit_events_2099_07') IS NOT NULL`).Scan(&exists); err != nil || exists {
		t.Fatalf("leftover test partition: %v %v", exists, err)
	}
	oldT, oldN := audit.DDLLockTimeout, audit.DDLAttempts
	audit.DDLLockTimeout, audit.DDLAttempts = 200*time.Millisecond, 1
	defer func() { audit.DDLLockTimeout, audit.DDLAttempts = oldT, oldN }()

	reader, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Exec(ctx, `LOCK TABLE core.audit_events IN ACCESS SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = svc.EnsurePartition(ctx, month)
	_ = reader.Rollback(ctx)
	if err == nil || !strings.Contains(err.Error(), "55P03") || time.Since(start) > 3*time.Second {
		t.Fatalf("DDL behind a reader: err=%v after %v, want lock_not_available within ~200ms", err, time.Since(start))
	}
	if err := svc.EnsurePartition(ctx, month); err != nil {
		t.Fatalf("DDL without contention: %v", err)
	}
	var opts []string
	if err := pool.QueryRow(ctx, `SELECT reloptions FROM pg_class WHERE relname = 'audit_events_2099_07'`).Scan(&opts); err != nil || len(opts) == 0 {
		t.Fatalf("new partition storage parameters: %v %v", opts, err)
	}
}
