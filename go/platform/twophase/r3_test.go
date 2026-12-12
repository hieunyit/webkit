package twophase_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
	for _, q := range []string{`DROP SCHEMA IF EXISTS r3tp CASCADE`, `CREATE SCHEMA r3tp`, twophase.Schema("r3tp.ops"),
		`CREATE TABLE r3tp.items (id text PRIMARY KEY, status text NOT NULL)`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS r3tp CASCADE`) })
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
