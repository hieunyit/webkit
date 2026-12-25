package twophase_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/twophase"
	"github.com/hieunyit/webkit/go/testkit"
)

// world is a fake external system plus the module's business table: "items" rows go pending -> committed while an
// object is written to the fake store.
type world struct {
	t       *testing.T
	pool    *pgxpool.Pool
	mu      sync.Mutex
	objects map[string]bool
	failExt int  // External fails this many more times
	failCom int  // Commit fails this many more times (crash between the external step and the commit)
	perm    bool // External fails permanently
	undone  []string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	pool := testkit.ConnectDB(t)
	ctx := context.Background()
	testdb.DropSchemas(t, pool, "r3tp")
	for _, q := range []string{`CREATE SCHEMA r3tp`, twophase.Schema("r3tp.ops"),
		`CREATE TABLE r3tp.items (id text PRIMARY KEY, status text NOT NULL)`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { testdb.DropSchemas(t, pool, "r3tp") })
	return &world{t: t, pool: pool, objects: map[string]bool{}}
}

type payload struct {
	Item string `json:"item"`
}

func (w *world) runner() *twophase.Runner {
	return &twophase.Runner{Tx: db.Tx{Pool: w.pool}, Table: "r3tp.ops", Handlers: map[string]twophase.Handler{
		"item.put": {
			External: func(_ context.Context, op twophase.Op) error {
				var p payload
				_ = op.Decode(&p)
				w.mu.Lock()
				defer w.mu.Unlock()
				if w.perm {
					return twophase.Permanent(errors.New("rejected by the remote system"))
				}
				if w.failExt > 0 {
					w.failExt--
					return errors.New("remote down")
				}
				w.objects[p.Item] = true // idempotent: same key
				return nil
			},
			Commit: func(ctx context.Context, tx pgx.Tx, op twophase.Op) error {
				var p payload
				_ = op.Decode(&p)
				w.mu.Lock()
				fail := w.failCom > 0
				if fail {
					w.failCom--
				}
				w.mu.Unlock()
				if fail {
					return errors.New("crash before commit")
				}
				_, err := tx.Exec(ctx, `UPDATE r3tp.items SET status = 'committed' WHERE id = $1`, p.Item)
				return err
			},
			Undo: func(_ context.Context, op twophase.Op) error {
				var p payload
				_ = op.Decode(&p)
				w.mu.Lock()
				defer w.mu.Unlock()
				delete(w.objects, p.Item)
				w.undone = append(w.undone, p.Item)
				return nil
			},
			Rollback: func(ctx context.Context, tx pgx.Tx, op twophase.Op) error {
				var p payload
				_ = op.Decode(&p)
				_, err := tx.Exec(ctx, `DELETE FROM r3tp.items WHERE id = $1`, p.Item)
				return err
			},
			MaxAttempts: 3,
		},
	}}
}

func (w *world) prepare(item string) func(context.Context, pgx.Tx, twophase.Op) error {
	return func(ctx context.Context, tx pgx.Tx, _ twophase.Op) error {
		_, err := tx.Exec(ctx, `INSERT INTO r3tp.items (id, status) VALUES ($1, 'pending')`, item)
		return err
	}
}

func (w *world) item(id string) string {
	var st string
	if err := w.pool.QueryRow(context.Background(), `SELECT status FROM r3tp.items WHERE id = $1`, id).Scan(&st); err != nil {
		return "absent"
	}
	return st
}

func (w *world) op(key string) (state string, attempts int) {
	_ = w.pool.QueryRow(context.Background(), `SELECT state, attempts FROM r3tp.ops WHERE idem_key = $1`, key).Scan(&state, &attempts)
	return
}

// age makes every pending operation look idle for an hour (the reconciler's grace period).
func (w *world) age() {
	_, _ = w.pool.Exec(context.Background(), `UPDATE r3tp.ops SET updated_at = now() - interval '1 hour'`)
}

// TestR_3_TwoPhaseHappyPathAndReplay: committed in one call; the same key replays without running anything again.
func TestR_3_TwoPhaseHappyPathAndReplay(t *testing.T) {
	w := newWorld(t)
	r := w.runner()
	ctx := context.Background()
	op, err := r.Run(ctx, "item.put", "k1", payload{"a"}, w.prepare("a"))
	if err != nil || op.State != twophase.StateCommitted || op.Replayed {
		t.Fatalf("run: %+v %v", op, err)
	}
	if w.item("a") != "committed" || !w.objects["a"] {
		t.Fatalf("item %s object %v", w.item("a"), w.objects["a"])
	}
	op, err = r.Run(ctx, "item.put", "k1", payload{"a"}, w.prepare("a")) // prepare would fail on the duplicate row
	if err != nil || !op.Replayed {
		t.Fatalf("replay: %+v %v", op, err)
	}
	if _, err := r.Run(ctx, "nope", "", nil, nil); !errors.Is(err, twophase.ErrUnknownKind) {
		t.Fatalf("unknown kind: %v", err)
	}
}

// TestR_3_TwoPhaseCrashBeforeExternal: the external step fails (process "crashes" before it completes): the item
// stays pending and invisible; the reconciler retries it and commits.
func TestR_3_TwoPhaseCrashBeforeExternal(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.failExt = 1
	if _, err := w.runner().Run(ctx, "item.put", "k2", payload{"b"}, w.prepare("b")); err == nil {
		t.Fatal("external failure must be returned")
	}
	if st, n := w.op("k2"); st != "pending" || n != 1 || w.item("b") != "pending" {
		t.Fatalf("after failure: op %s/%d item %s", st, n, w.item("b"))
	}
	// Not idle long enough: untouched.
	if res, _ := w.runner().Reconcile(ctx, 5*time.Minute, 10, 0); res != (twophase.Result{}) {
		t.Fatalf("fresh op reconciled: %+v", res)
	}
	w.age()
	res, err := w.runner().Reconcile(ctx, 5*time.Minute, 10, 0) // a new Runner: as after a restart
	if err != nil || res.Committed != 1 {
		t.Fatalf("reconcile: %+v %v", res, err)
	}
	if st, _ := w.op("k2"); st != "committed" || w.item("b") != "committed" || !w.objects["b"] {
		t.Fatalf("after reconcile: op %s item %s", st, w.item("b"))
	}
}

// TestR_3_TwoPhaseCrashBetweenExternalAndCommit: the object exists but the commit transaction never happened; the
// reconciler re-runs the idempotent external step and commits, without a duplicate object.
func TestR_3_TwoPhaseCrashBetweenExternalAndCommit(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.failCom = 1
	if _, err := w.runner().Run(ctx, "item.put", "k3", payload{"c"}, w.prepare("c")); err == nil {
		t.Fatal("commit failure must be returned")
	}
	if !w.objects["c"] || w.item("c") != "pending" {
		t.Fatalf("object %v item %s", w.objects["c"], w.item("c"))
	}
	// A client retry with the same key resumes the operation (prepare is not run again).
	op, err := w.runner().Run(ctx, "item.put", "k3", payload{"c"}, w.prepare("c"))
	if err != nil || op.State != twophase.StateCommitted || w.item("c") != "committed" {
		t.Fatalf("resume: %+v %v item %s", op, err, w.item("c"))
	}
}

// TestR_3_TwoPhaseRollback: after MaxAttempts failures, or at once on a permanent error, the reconciler undoes the
// external step and removes the pending row; Run with that key then reports ErrRolledBack.
func TestR_3_TwoPhaseRollback(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.failExt = 100
	_, _ = w.runner().Run(ctx, "item.put", "k4", payload{"d"}, w.prepare("d"))
	for i := 0; i < 3; i++ {
		w.age()
		if _, err := w.runner().Reconcile(ctx, 5*time.Minute, 10, 0); err != nil {
			t.Fatal(err)
		}
	}
	if st, n := w.op("k4"); st != "rolled_back" || w.item("d") != "absent" || len(w.undone) != 1 {
		t.Fatalf("op %s/%d item %s undone %v", st, n, w.item("d"), w.undone)
	}
	if _, err := w.runner().Run(ctx, "item.put", "k4", payload{"d"}, w.prepare("d")); !errors.Is(err, twophase.ErrRolledBack) {
		t.Fatalf("run after rollback: %v", err)
	}
	// Permanent: one reconcile pass rolls back.
	w.failExt, w.perm = 0, true
	_, _ = w.runner().Run(ctx, "item.put", "k5", payload{"e"}, w.prepare("e"))
	w.age()
	res, _ := w.runner().Reconcile(ctx, 5*time.Minute, 10, 0)
	if st, _ := w.op("k5"); res.RolledBack != 1 || st != "rolled_back" || w.item("e") != "absent" {
		t.Fatalf("permanent: %+v op %s item %s", res, st, w.item("e"))
	}
	// Abort from the request path (a rejected upload).
	w.perm = false
	w.failExt = 1
	op, _ := w.runner().Run(ctx, "item.put", "k6", payload{"f"}, w.prepare("f"))
	if err := w.runner().Abort(ctx, op); err != nil {
		t.Fatal(err)
	}
	if st, _ := w.op("k6"); st != "rolled_back" || w.item("f") != "absent" {
		t.Fatalf("abort: op %s item %s", st, w.item("f"))
	}
	// Finished operations are purged after keep.
	if _, err := w.runner().Reconcile(ctx, time.Hour, 10, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	var n int
	_ = w.pool.QueryRow(ctx, `SELECT count(*) FROM r3tp.ops WHERE state <> 'pending'`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d finished ops kept", n)
	}
}

// TestR_3_TwoPhaseConcurrentReconcilers: two pods reconciling at once lease disjoint operations (SKIP LOCKED); every
// operation is committed exactly once.
func TestR_3_TwoPhaseConcurrentReconcilers(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.failExt = 20
	for i := 0; i < 20; i++ {
		id := string(rune('A' + i))
		_, _ = w.runner().Run(ctx, "item.put", "c"+id, payload{id}, w.prepare(id))
	}
	w.age()
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := w.runner().Reconcile(ctx, 5*time.Minute, 20, 0)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += res.Committed
			mu.Unlock()
		}()
	}
	wg.Wait()
	var committed int
	_ = w.pool.QueryRow(ctx, `SELECT count(*) FROM r3tp.items WHERE status = 'committed'`).Scan(&committed)
	if total != 20 || committed != 20 {
		t.Fatalf("committed %d (reported %d)", committed, total)
	}
}

// TestR_3_TwoPhaseConcurrentRollback: two rollbacks of one pending op (a client Abort racing the reconciler) run
// Undo at most once (the review's finding: Undo ran before the state was checked under FOR UPDATE).
func TestR_3_TwoPhaseConcurrentRollback(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.failCom = 1 // the external step succeeded, the commit did not: there is an object to undo
	op, _ := w.runner().Run(ctx, "item.put", "cr", payload{"x"}, w.prepare("x"))
	if !w.objects["x"] {
		t.Fatal("the external step did not create the object")
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = w.runner().Abort(ctx, op)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("rollback %d: %v", i, err)
		}
	}
	if st, _ := w.op("cr"); st != "rolled_back" || w.item("x") != "absent" {
		t.Fatalf("op %s item %s", st, w.item("x"))
	}
	if n := len(w.undone); n != 1 {
		t.Fatalf("Undo ran %d times, want 1", n)
	}
}

// TestR_3_TwoPhaseRollbackVsCommit: a rollback that holds a stale pending Op never undoes a committed operation's
// object, and a rollback racing a committing Run ends either committed with the object or rolled back without it.
func TestR_3_TwoPhaseRollbackVsCommit(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	pending := func(key string) twophase.Op {
		t.Helper()
		w.failCom = 1 // the external step succeeded, the commit did not
		op, err := w.runner().Run(ctx, "item.put", key, payload{key}, w.prepare(key))
		if err == nil || op.State != twophase.StatePending {
			t.Fatalf("expected a pending op, got %q %v", op.State, err)
		}
		return op
	}
	// Deterministic order: commit, then Abort with the Op read before it.
	stale := pending("stale")
	if _, err := w.runner().Run(ctx, "item.put", "stale", payload{"stale"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := w.runner().Abort(ctx, stale); err == nil {
		t.Fatal("aborting a committed operation must fail")
	}
	if !w.objects["stale"] || len(w.undone) != 0 || w.item("stale") != "committed" {
		t.Fatalf("committed object undone: objects %v undone %v item %s", w.objects, w.undone, w.item("stale"))
	}
	for i := range 20 {
		key := fmt.Sprintf("race-%d", i)
		op := pending(key)
		var wg sync.WaitGroup
		var abortErr, runErr error
		wg.Add(2)
		go func() { defer wg.Done(); abortErr = w.runner().Abort(ctx, op) }()
		go func() {
			defer wg.Done()
			_, runErr = w.runner().Run(ctx, "item.put", key, payload{key}, nil)
		}()
		wg.Wait()
		st, _ := w.op(key)
		switch {
		case runErr == nil: // the commit won: the rollback is refused and nothing is undone
			if abortErr == nil || st != "committed" || w.item(key) != "committed" || !w.objects[key] {
				t.Fatalf("%s: commit won: op %s item %s object %v abort %v", key, st, w.item(key), w.objects[key], abortErr)
			}
		case errors.Is(runErr, twophase.ErrRolledBack):
			if abortErr != nil || st != "rolled_back" || w.item(key) != "absent" || w.objects[key] {
				t.Fatalf("%s: rollback won: op %s item %s object %v abort %v", key, st, w.item(key), w.objects[key], abortErr)
			}
		default:
			t.Fatalf("%s: run: %v", key, runErr)
		}
	}
}

// custom is a one-handler runner on the world's tables.
func (w *world) custom(h twophase.Handler) *twophase.Runner {
	r := w.runner()
	base := r.Handlers["item.put"]
	if h.External == nil {
		h.External = base.External
	}
	if h.Undo == nil {
		h.Undo = base.Undo
	}
	h.Commit, h.Rollback, h.MaxAttempts = base.Commit, base.Rollback, 3
	r.Handlers = map[string]twophase.Handler{"item.put": h}
	return r
}

// TestR_3_TwoPhaseUndoOutsideTransaction (external review #7): Undo is a network call. It runs with no transaction and
// no row lock held, after the rollback was made durable, and ignores the cancellation of the request that aborts.
func TestR_3_TwoPhaseUndoOutsideTransaction(t *testing.T) {
	w := newWorld(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	base := w.runner().Handlers["item.put"].Undo
	ran := false
	r := w.custom(twophase.Handler{Undo: func(uctx context.Context, op twophase.Op) error {
		cancel() // the client goes away while the compensation runs
		ran = true
		if err := uctx.Err(); err != nil {
			return err
		}
		if _, ok := uctx.Deadline(); !ok {
			return errors.New("undo without a deadline")
		}
		var st string
		if err := w.pool.QueryRow(uctx, `SELECT state FROM r3tp.ops WHERE id = $1 FOR UPDATE NOWAIT`, op.ID).Scan(&st); err != nil {
			return fmt.Errorf("row locked while undoing: %w", err)
		}
		if st != twophase.StateRollingBack {
			return fmt.Errorf("state %q while undoing", st)
		}
		return base(uctx, op)
	}})
	w.failCom = 1
	op, err := r.Run(ctx, "item.put", "u1", payload{"u1"}, w.prepare("u1"))
	if err == nil {
		t.Fatal("expected the commit failure")
	}
	if err := r.Abort(ctx, op); err != nil || !ran {
		t.Fatalf("abort: %v (undo ran %v)", err, ran)
	}
	if st, _ := w.op("u1"); st != "rolled_back" || w.item("u1") != "absent" || w.objects["u1"] {
		t.Fatalf("op %s item %s object %v", st, w.item("u1"), w.objects["u1"])
	}
}

// TestR_3_TwoPhaseUndoFailureResumes: a failed Undo (or a crash after the claim) leaves the operation rolling_back: it
// can no longer commit, and the reconciler finishes the rollback.
func TestR_3_TwoPhaseUndoFailureResumes(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	base := w.runner().Handlers["item.put"].Undo
	down := true
	r := w.custom(twophase.Handler{Undo: func(ctx context.Context, op twophase.Op) error {
		if down {
			return errors.New("storage down")
		}
		return base(ctx, op)
	}})
	w.failCom = 1
	op, _ := r.Run(ctx, "item.put", "uf", payload{"uf"}, w.prepare("uf"))
	if err := r.Abort(ctx, op); err == nil {
		t.Fatal("the Undo error must be returned")
	}
	if st, _ := w.op("uf"); st != "rolling_back" || w.item("uf") != "pending" {
		t.Fatalf("after a failed undo: op %s item %s", st, w.item("uf"))
	}
	if _, err := r.Run(ctx, "item.put", "uf", payload{"uf"}, nil); !errors.Is(err, twophase.ErrRolledBack) {
		t.Fatalf("a rolling_back operation must not resume: %v", err)
	}
	down = false
	w.age()
	res, err := r.Reconcile(ctx, 5*time.Minute, 10, time.Hour*24)
	if err != nil || res.RolledBack != 1 {
		t.Fatalf("reconcile: %+v %v", res, err)
	}
	if st, _ := w.op("uf"); st != "rolled_back" || w.item("uf") != "absent" || w.objects["uf"] {
		t.Fatalf("op %s item %s object %v", st, w.item("uf"), w.objects["uf"])
	}
}

// TestR_3_TwoPhaseLateExternalIsCompensated: the operation is rolled back while its External is still running. The
// effect that appears afterwards is undone, even when the caller's context is cancelled; when that Undo fails, the
// rollback is reopened for the reconciler.
func TestR_3_TwoPhaseLateExternalIsCompensated(t *testing.T) {
	for _, undoFails := range []bool{false, true} {
		w := newWorld(t)
		ctx, cancel := context.WithCancel(context.Background())
		base := w.runner().Handlers["item.put"]
		undos := 0
		var r *twophase.Runner
		r = w.custom(twophase.Handler{
			External: func(ectx context.Context, op twophase.Op) error {
				if err := r.Abort(ectx, op); err != nil { // a rollback lands before the put finishes
					return err
				}
				return base.External(ectx, op)
			},
			Undo: func(uctx context.Context, op twophase.Op) error {
				undos++
				if undos == 2 {
					cancel()
					if uctx.Err() != nil {
						return uctx.Err()
					}
					if undoFails {
						return errors.New("storage down")
					}
				}
				return base.Undo(uctx, op)
			},
		})
		if _, err := r.Run(ctx, "item.put", "late", payload{"late"}, w.prepare("late")); !errors.Is(err, twophase.ErrRolledBack) {
			t.Fatalf("run: %v", err)
		}
		st, _ := w.op("late")
		if !undoFails && (st != "rolled_back" || w.objects["late"]) {
			t.Fatalf("late object kept: op %s object %v", st, w.objects["late"])
		}
		if undoFails {
			if st != "rolling_back" || !w.objects["late"] {
				t.Fatalf("failed compensation not reopened: op %s object %v", st, w.objects["late"])
			}
			w.age()
			if _, err := r.Reconcile(context.Background(), 5*time.Minute, 10, 0); err != nil {
				t.Fatal(err)
			}
			if st, _ := w.op("late"); st != "rolled_back" || w.objects["late"] {
				t.Fatalf("after reconcile: op %s object %v", st, w.objects["late"])
			}
		}
	}
}

// TestR_3_TwoPhaseReconcileRechecksLease: the second operation of a batch is committed by a client retry while the
// reconciler is busy with the first one. Its External must not run again (it could resurrect a file the user has
// deleted since).
func TestR_3_TwoPhaseReconcileRechecksLease(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	base := w.runner().Handlers["item.put"]
	calls := map[string]int{}
	inBatch := false
	var r *twophase.Runner
	r = w.custom(twophase.Handler{External: func(ectx context.Context, op twophase.Op) error {
		calls[op.Key]++
		if inBatch {
			inBatch = false
			other := map[string]string{"l1": "l2", "l2": "l1"}[op.Key]
			if _, err := r.Run(ectx, "item.put", other, payload{other}, nil); err != nil {
				return err
			}
			w.mu.Lock()
			delete(w.objects, other) // the user deletes it right away
			w.mu.Unlock()
		}
		return base.External(ectx, op)
	}})
	w.failExt = 2
	for _, k := range []string{"l1", "l2"} {
		_, _ = r.Run(ctx, "item.put", k, payload{k}, w.prepare(k))
	}
	w.age()
	inBatch = true
	res, err := r.Reconcile(ctx, 5*time.Minute, 10, 0)
	if err != nil || res != (twophase.Result{Committed: 1}) {
		t.Fatalf("reconcile: %+v %v", res, err)
	}
	if calls["l1"] != 2 || calls["l2"] != 2 || len(w.objects) != 1 {
		t.Fatalf("external calls %v objects %v", calls, w.objects)
	}
}
