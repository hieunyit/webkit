package batch

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// subxacts reads the subtransaction cache of this backend (PostgreSQL 16+): ids kept by the open transaction and
// whether more than PGPROC_MAX_CACHED_SUBXIDS (64) overflowed it.
func subxacts(ctx context.Context, tx pgx.Tx) (n int, overflowed bool, err error) {
	if _, err = tx.Exec(ctx, `SELECT pg_stat_clear_snapshot()`); err != nil {
		return
	}
	err = tx.QueryRow(ctx, `SELECT s.subxact_count, s.subxact_overflowed
		FROM pg_stat_get_backend_idset() b(id), pg_stat_get_backend_subxact(b.id) s
		WHERE pg_stat_get_backend_pid(b.id) = pg_backend_pid()`).Scan(&n, &overflowed)
	return
}

// b7lRun is one batch of MaxItems objects over public.b7l_items: every object writes its row, then the objects at
// the sorted positions in failAt fail (after the write).
type b7lRun struct {
	mode         Mode
	reapplicable bool
	failAt       []int

	ids        []uuid.UUID // sorted, as the batch runs them
	fails      map[uuid.UUID]bool
	applies    map[uuid.UUID]int
	hooks      []uuid.UUID
	finished   bool
	count      int
	overflowed bool
	rec        *httptest.ResponseRecorder
}

func (b *b7lRun) run(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `TRUNCATE public.b7l_items`); err != nil {
		t.Fatal(err)
	}
	b.ids = make([]uuid.UUID, MaxItems)
	for i := range b.ids {
		b.ids[i] = uuid.New()
	}
	slices.SortFunc(b.ids, func(x, y uuid.UUID) int { return bytes.Compare(x[:], y[:]) })
	b.fails, b.applies = map[uuid.UUID]bool{}, map[uuid.UUID]int{}
	for _, i := range b.failAt {
		b.fails[b.ids[i]] = true
	}
	spec := Spec[None]{
		Deps:         func() module.Deps { return module.Deps{DB: pool, Authz: denyScopeB{}, Audit: &outcomeSpy{}} },
		Mode:         b.mode,
		Permission:   "resource:archive",
		Reapplicable: b.reapplicable,
		Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *None) (*module.Change, error) {
			b.applies[id]++
			if _, err := tx.Exec(ctx, `INSERT INTO public.b7l_items (id, n) VALUES ($1, 1)
				ON CONFLICT (id) DO UPDATE SET n = b7l_items.n + 1`, id); err != nil {
				return nil, err
			}
			if b.fails[id] { // after a write
				return nil, apierr.NotFound()
			}
			AfterCommit(ctx, func() { b.hooks = append(b.hooks, id) })
			return &module.Change{Audit: module.AuditEntry{Action: "resource.archived", TargetID: id}}, nil
		},
		Finish: func(ctx context.Context, tx pgx.Tx, _ []uuid.UUID, _ *None) error {
			b.finished = true
			var err error
			b.count, b.overflowed, err = subxacts(ctx, tx)
			return err
		},
	}
	rt := chi.NewRouter()
	rt.Post("/api/v1/resources:batchArchive", Handler(spec))
	body, _ := json.Marshal(map[string]any{"ids": b.ids})
	b.rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/resources:batchArchive", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rt.ServeHTTP(b.rec, req)
}

// check verifies the per-object semantics of one savepoint per object: failing objects leave nothing, every other
// object's write and after-commit hook is kept exactly once, in order.
func (b *b7lRun) check(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var rows, extra int
	if err := pool.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE n <> 1) FROM public.b7l_items`).
		Scan(&rows, &extra); err != nil {
		t.Fatal(err)
	}
	if b.mode == AllOrNothing && len(b.fails) > 0 {
		var body struct {
			Errors []ItemError `json:"errors"`
		}
		_ = json.Unmarshal(b.rec.Body.Bytes(), &body)
		if b.rec.Code != http.StatusUnprocessableEntity || rows != 0 || len(b.hooks) != 0 || len(body.Errors) != len(b.fails) || b.finished {
			t.Fatalf("all_or_nothing: status %d rows %d hooks %d errors %d", b.rec.Code, rows, len(b.hooks), len(body.Errors))
		}
		return
	}
	var resp Response
	if err := json.Unmarshal(b.rec.Body.Bytes(), &resp); err != nil || b.rec.Code != http.StatusOK || !b.finished {
		t.Fatalf("status %d: %s", b.rec.Code, b.rec.Body.String())
	}
	if resp.Failed != len(b.fails) || rows != MaxItems-len(b.fails) || extra != 0 {
		t.Fatalf("failed %d (want %d), rows %d, rows written twice %d", resp.Failed, len(b.fails), rows, extra)
	}
	want := make([]uuid.UUID, 0, MaxItems)
	for i, res := range resp.Results {
		if res.ID != b.ids[i] || (res.Status == "error") != b.fails[res.ID] {
			t.Fatalf("result %d: %+v", i, res)
		}
		if !b.fails[res.ID] {
			want = append(want, res.ID)
		}
	}
	if !slices.Equal(b.hooks, want) {
		t.Fatalf("hooks: %d, want %d in order", len(b.hooks), len(want))
	}
}

func (b *b7lRun) totalApplies() (n int) {
	for _, c := range b.applies {
		n += c
	}
	return n
}

func b7lPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.b7l_items (id uuid PRIMARY KEY, n int NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DROP TABLE IF EXISTS public.b7l_items`) })
	return pool
}

// spread are failing positions over the per-object part (< 48), the grouped part and the last object.
var spread = []int{7, 30, 53, 76, 99, 122, 145, 168, 191, MaxItems - 1}

// B7-L: a Reapplicable batch of MaxItems objects that all write keeps at most 64 subtransaction ids (no subxid cache
// overflow), with the results of one savepoint per object.
func TestB7L_ReapplicableBatchBoundsSubtransactions(t *testing.T) {
	pool := b7lPool(t)
	for name, b := range map[string]*b7lRun{
		"per_item_with_failures":        {mode: PerItem, reapplicable: true, failAt: spread},
		"all_or_nothing":                {mode: AllOrNothing, reapplicable: true},
		"all_or_nothing_with_failures":  {mode: AllOrNothing, reapplicable: true, failAt: spread},
		"per_item_without_reapplicable": {mode: PerItem, failAt: spread},
	} {
		t.Run(name, func(t *testing.T) {
			b.run(t, pool)
			t.Logf("subtransactions kept at Finish: %d, overflowed: %v, Apply calls: %d", b.count, b.overflowed, b.totalApplies())
			b.check(t, pool)
			switch {
			case !b.reapplicable: // the default: one savepoint per object, Apply once per object
				if b.totalApplies() != MaxItems {
					t.Fatalf("Apply ran %d times for %d objects", b.totalApplies(), MaxItems)
				}
			case b.mode == AllOrNothing && len(b.failAt) > 0: // rolls back anyway: nothing applied again
				if b.totalApplies() != MaxItems {
					t.Fatalf("Apply ran %d times for %d objects", b.totalApplies(), MaxItems)
				}
			case b.overflowed || b.count > 64:
				t.Fatalf("subtransaction cache: %d ids, overflowed %v", b.count, b.overflowed)
			}
		})
	}
}

// B7-L: several failures after successes in one group: the successful objects of the group run once more per
// failure that follows them, and the result is still that of one savepoint per object.
func TestB7L_GroupWithSeveralFailures(t *testing.T) {
	pool := b7lPool(t)
	// no failure before position 48: groups start there with ceil(152/12) = 13 objects; 52, 55 and 58 are in the first.
	b := &b7lRun{mode: PerItem, reapplicable: true, failAt: []int{52, 55, 58}}
	b.run(t, pool)
	b.check(t, pool)
	if b.overflowed || b.count > 64 {
		t.Fatalf("subtransaction cache: %d ids, overflowed %v", b.count, b.overflowed)
	}
	for pos, want := range map[int]int{47: 1, 48: 4, 51: 4, 52: 1, 53: 3, 55: 1, 57: 2, 58: 1, 59: 1, 199: 1} {
		if got := b.applies[b.ids[pos]]; got != want {
			t.Errorf("object %d: Apply ran %d times, want %d", pos, got, want)
		}
	}
}
