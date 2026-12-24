package ratelimit

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
)

func q2Pool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	return pool
}

// Q2 #1: Cleanup deletes every expired window in batches (more rows than one batch) and keeps the live ones,
// including a long window that started before the short expired ones.
func TestQ2_RateLimitCleanupBatches(t *testing.T) {
	pool := q2Pool(t)
	ctx := context.Background()
	scope := "q2_cleanup_" + uuid.NewString()[:8]
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM core.rate_limits WHERE scope = $1`, scope) }()
	now := time.Now().UTC().Truncate(time.Second)
	expired := CleanupBatch*2 + 37
	// expired: 1-minute windows that started 2..N minutes ago
	if _, err := pool.Exec(ctx, `INSERT INTO core.rate_limits (scope, key, count, window_start, window_seconds)
		SELECT $1, 'old' || g, 1, $2::timestamptz - make_interval(mins => 2 + g % 500), 60 FROM generate_series(1, $3) g`,
		scope, now, expired); err != nil {
		t.Fatal(err)
	}
	// live: a 1-hour window from 30 minutes ago (older than the expired rows above), a 1-minute window from now
	if _, err := pool.Exec(ctx, `INSERT INTO core.rate_limits (scope, key, count, window_start, window_seconds) VALUES
		($1, 'live-hour', 5, $2::timestamptz - interval '30 minutes', 3600), ($1, 'live-minute', 5, $2, 60),
		($1, 'edge', 5, $2::timestamptz - interval '60 seconds', 60)`, scope, now); err != nil {
		t.Fatal(err)
	}
	n, err := NewPGLimiter(pool).Cleanup(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if n < int64(expired+1) { // +1: "edge" ends exactly at now (end is exclusive)
		t.Fatalf("deleted %d, want >= %d", n, expired+1)
	}
	var left []string
	rows, _ := pool.Query(ctx, `SELECT key FROM core.rate_limits WHERE scope = $1 ORDER BY key`, scope)
	for rows.Next() {
		var k string
		_ = rows.Scan(&k)
		left = append(left, k)
	}
	if strings.Join(left, ",") != "live-hour,live-minute" {
		t.Fatalf("left %v, want the two live windows", left)
	}
	// the limiter still counts in the live window
	d, err := NewPGLimiter(pool, func() time.Time { return now }).Allow(ctx, scope, "live-hour", 10, time.Hour)
	if err != nil || d.Remaining != 4 {
		t.Fatalf("live window after cleanup: %+v %v", d, err)
	}
}

// Q2 #1: the cleanup candidate scan can walk rate_limits_window_start_idx in order (no Sort, stops at LIMIT) instead
// of the table. A tiny test table may get another plan by cost, so the alternatives are disabled to prove the index fits.
func TestQ2_RateLimitCleanupUsesIndex(t *testing.T) {
	pool := q2Pool(t)
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SET enable_seqscan = off; SET enable_bitmapscan = off`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(ctx, `RESET enable_seqscan; RESET enable_bitmapscan`) }()
	var plan strings.Builder
	rows, err := conn.Query(ctx, `EXPLAIN SELECT scope, key FROM core.rate_limits
		WHERE window_start < now() AND window_start + make_interval(secs => window_seconds) <= now()
		ORDER BY window_start LIMIT 1000 FOR UPDATE SKIP LOCKED`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var l string
		_ = rows.Scan(&l)
		plan.WriteString(l + "\n")
	}
	if !strings.Contains(plan.String(), "rate_limits_window_start_idx") || strings.Contains(plan.String(), "Sort") {
		t.Fatalf("cleanup scan does not use the window_start index:\n%s", plan.String())
	}
}

// Q2 #2: two replicas batching their bulk-read counts still share one total and raise exactly one alert; 3,000
// list reads cost a handful of UPSERT statements instead of 3,000.
func TestQ2_BulkReadBatcherSharedAndBatched(t *testing.T) {
	pool := q2Pool(t)
	ctx := context.Background()
	actor := uuid.New()
	key := "user:" + actor.String()
	others := make([]string, 50)
	for i := range others {
		others[i] = "user:" + uuid.NewString()
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.rate_limits WHERE scope = $1 AND key = ANY($2)`, BulkReadScope, append(others, key))
	}()
	var mu sync.Mutex
	var alerts []int
	alert := func(_ context.Context, a, path string, total int) {
		mu.Lock()
		defer mu.Unlock()
		if a != key || path != "/api/v1/users" {
			t.Errorf("alert %q %q", a, path)
		}
		alerts = append(alerts, total)
	}
	opts := BatcherOptions{FlushInterval: time.Hour, MaxKeys: 1000}
	podA := NewBulkReadBatcher(NewPGLimiter(pool), BulkReadLimit, alert, opts)
	podB := NewBulkReadBatcher(NewPGLimiter(pool), BulkReadLimit, alert, opts)
	reads := 0
	for round := 0; round < 3; round++ { // each pod: 500 reads of 10 rows by the actor + 500 by 50 others, per round
		for i := 0; i < 500; i++ {
			for _, p := range []*BulkReadBatcher{podA, podB} {
				p.Add(ctx, key, "/api/v1/users", 10)
				p.Add(ctx, others[i%len(others)], "/api/v1/groups", 1)
				reads += 2
			}
		}
		if err := podA.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		if err := podB.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// actor: 3 rounds × 2 pods × 5,000 = 30,000 rows; crossing 20,000 happens in round 2 on exactly one pod
	if len(alerts) != 1 || alerts[0] <= BulkReadLimit {
		t.Fatalf("alerts %v, want exactly one over %d", alerts, BulkReadLimit)
	}
	var stored int
	if err := pool.QueryRow(ctx, `SELECT count FROM core.rate_limits WHERE scope = $1 AND key = $2`, BulkReadScope, key).Scan(&stored); err != nil || stored != 30000 {
		t.Fatalf("stored %d %v", stored, err)
	}
	var otherSum int
	_ = pool.QueryRow(ctx, `SELECT sum(count) FROM core.rate_limits WHERE scope = $1 AND key = ANY($2)`, BulkReadScope, others).Scan(&otherSum)
	if otherSum != 3000 {
		t.Fatalf("others %d, want 3000", otherSum)
	}
	sa, sb := podA.Stats(), podB.Stats()
	if int(sa.Reads+sb.Reads) != reads || sa.Flushes+sb.Flushes > 6 {
		t.Fatalf("stats %+v %+v (reads %d)", sa, sb, reads)
	}
	t.Logf("Q2 write reduction: %d list reads -> %d UPSERT statements (%d rows written)", reads, sa.Flushes+sb.Flushes, sa.Keys+sb.Keys)
}

// Q2 #2: an actor crossing the limit on one replica is flushed (and alerted) at once, not after the interval; Close
// flushes the rest (graceful shutdown) and a later Add flushes synchronously.
func TestQ2_BulkReadBatcherEarlyFlushAndClose(t *testing.T) {
	store := NewMemoryLimiter()
	alerted := make(chan int, 4)
	b := NewBulkReadBatcher(store, 100, func(_ context.Context, _, _ string, total int) { alerted <- total }, BatcherOptions{FlushInterval: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	b.Add(ctx, "user:a", "/api/v1/users", 60)
	b.Add(ctx, "user:a", "/api/v1/users", 60) // 120 > 100 pending: kick
	select {
	case n := <-alerted:
		if n != 120 {
			t.Fatalf("alert total %d", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no early flush on crossing")
	}
	b.Add(ctx, "user:a", "/api/v1/users", 500) // known over the limit: no alert again, no forced flush
	b.Add(ctx, "user:b", "/api/v1/users", 7)
	cancel()
	<-done
	if err := b.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, _ := store.Add(context.Background(), BulkReadScope, "user:b", 0, time.Hour); n != 7 {
		t.Fatalf("user:b after Close: %d, want 7", n)
	}
	if n, _ := store.Add(context.Background(), BulkReadScope, "user:a", 0, time.Hour); n != 620 {
		t.Fatalf("user:a after Close: %d, want 620", n)
	}
	b.Add(context.Background(), "user:c", "/x", 3) // after Close: written at once
	if n, _ := store.Add(context.Background(), BulkReadScope, "user:c", 0, time.Hour); n != 3 {
		t.Fatalf("user:c after Close: %d", n)
	}
	if len(alerted) != 0 {
		t.Fatalf("extra alerts: %d", len(alerted))
	}
}

type failingBatch struct {
	fail  bool
	inner *MemoryLimiter
}

func (f *failingBatch) AddBatch(ctx context.Context, scope string, keys []string, ns []int, w time.Duration) ([]int, error) {
	if f.fail {
		return nil, errors.New("db down")
	}
	return f.inner.AddBatch(ctx, scope, keys, ns, w)
}

// Q2 #2: a failed flush keeps the sums for the next one (no rows lost on a DB blip).
func TestQ2_BulkReadBatcherRetriesAfterError(t *testing.T) {
	st := &failingBatch{fail: true, inner: NewMemoryLimiter()}
	b := NewBulkReadBatcher(st, 1000, nil, BatcherOptions{})
	ctx := context.Background()
	b.Add(ctx, "user:x", "/", 5)
	if err := b.Flush(ctx); err == nil {
		t.Fatal("want error")
	}
	b.Add(ctx, "user:x", "/", 6)
	st.fail = false
	if err := b.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := st.inner.Add(ctx, BulkReadScope, "user:x", 0, time.Hour); n != 11 {
		t.Fatalf("total %d, want 11", n)
	}
}
