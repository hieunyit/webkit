package storage_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/storage"
	"github.com/hieunyit/webkit/go/module"
)

// Regression tests of the R3 security review (PLUGIN-SECURITY-REVIEW.md, "R3").

// TestR_3_ListPagesEveryKey: the page cursor compares in the same collation as the sort ("-" and "/" order
// differently in C and in a linguistic collation), so no key is skipped.
func TestR_3_ListPagesEveryKey(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("l", big)
	want := []string{"A/z", "a-c", "a/b", "a/d", "a_e", "b"}
	for _, k := range want {
		if _, err := st.Put(ctx, k, strings.NewReader("x"), module.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for tok := ""; ; {
		p, err := st.List(ctx, "", tok, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range p.Items {
			got = append(got, it.Key)
		}
		if tok = p.NextPageToken; tok == "" {
			break
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("paged keys = %v, want %v", got, want)
	}
}

// gatedReader yields n bytes, reports them on sent, then blocks until gate closes before EOF.
type gatedReader struct {
	n    int
	sent chan struct{}
	gate chan struct{}
}

func (g *gatedReader) Read(p []byte) (int, error) {
	if g.n == 0 {
		select {
		case g.sent <- struct{}{}:
		default:
		}
		<-g.gate
		return 0, io.EOF
	}
	k := min(len(p), g.n)
	for i := range p[:k] {
		p[i] = 'A'
	}
	g.n -= k
	return k, nil
}

func (f *fixture) reserved(ns string) (bytes, objects int64) {
	f.t.Helper()
	if err := f.pool.QueryRow(context.Background(), `SELECT reserved_bytes, reserved_objects FROM core.storage_namespaces WHERE namespace = $1`,
		f.ns+ns).Scan(&bytes, &objects); err != nil {
		f.t.Fatal(err)
	}
	return bytes, objects
}

func (f *fixture) held(ns string) (n int64) {
	f.t.Helper()
	if err := f.pool.QueryRow(context.Background(), `SELECT coalesce(sum(length(c.data)), 0) FROM core.storage_chunks c
		JOIN core.storage_objects o ON o.id = c.object_id WHERE o.namespace = $1`, f.ns+ns).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// TestR_3_PendingBytesCountTowardQuota: 8 slow uploads of 1 MB each against a 1 MB quota. Only what the quota can
// hold reaches the blob store (6.29 MB before the fix) and every reservation is given back at the end.
func TestR_3_PendingBytesCountTowardQuota(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	l := storage.Limits{QuotaBytes: 1 << 20, MaxObjectBytes: 1 << 20, MaxObjects: 100}
	st := f.store("q", l)
	gate, sent, errs := make(chan struct{}), make(chan struct{}, 8), make(chan error, 8)
	for i := range 8 {
		go func() {
			_, err := st.Put(ctx, "k"+string(rune('0'+i)), &gatedReader{n: 1 << 20, sent: sent, gate: gate}, module.PutOptions{})
			errs <- err
		}()
	}
	// At least 7 are refused while nothing has committed; meanwhile the store never holds more than the quota.
	timeout := time.After(30 * time.Second)
	for refused := 0; refused < 7; {
		select {
		case err := <-errs:
			if !errors.Is(err, module.ErrStorageQuota) {
				t.Fatalf("concurrent upload over the quota: %v", err)
			}
			refused++
		case <-time.After(5 * time.Millisecond):
		case <-timeout:
			t.Fatal("uploads over the quota were not refused while others are in flight")
		}
		if h := f.held("q"); h > l.QuotaBytes {
			t.Fatalf("pending uploads hold %d bytes, quota %d", h, l.QuotaBytes)
		}
	}
	close(gate)
	var want int64
	if err := <-errs; err == nil {
		want = 1 << 20
	} else if !errors.Is(err, module.ErrStorageQuota) {
		t.Fatal(err)
	}
	if b, o := f.reserved("q"); b != 0 || o != 0 {
		t.Fatalf("reservation not released: %d bytes %d objects", b, o)
	}
	if u, _ := st.Usage(ctx); u.Bytes != want || f.held("q") != want {
		t.Fatalf("usage %+v, held %d, want %d", u, f.held("q"), want)
	}
}

// TestR_3_SlowUploadDoesNotHoldTheQuota (external review #7): an upload of unknown size reserves what it sends, not
// the largest object it could become, so a connection that trickles in does not block the other uploads.
func TestR_3_SlowUploadDoesNotHoldTheQuota(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("h", storage.Limits{QuotaBytes: 4 << 20, MaxObjectBytes: 4 << 20, MaxObjects: 100})
	gate, sent, errs := make(chan struct{}), make(chan struct{}, 1), make(chan error, 1)
	go func() {
		_, err := st.Put(ctx, "slow", &gatedReader{n: 10, sent: sent, gate: gate}, module.PutOptions{})
		errs <- err
	}()
	<-sent
	if b, _ := f.reserved("h"); b > 256<<10 {
		t.Fatalf("10 bytes received, %d reserved", b)
	}
	if _, err := st.Put(ctx, "other", strings.NewReader(strings.Repeat("x", 3<<20)), module.PutOptions{}); err != nil {
		t.Fatalf("a 3 MB upload next to a 10-byte one, quota 4 MB: %v", err)
	}
	close(gate)
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if b, o := f.reserved("h"); b != 0 || o != 0 {
		t.Fatalf("reservation not released: %d bytes %d objects", b, o)
	}
}

// TestR_3_ReplacementCountsOldSizeOnce (external review #7): while a key is replaced, the old version and the new
// bytes are not both charged, so another key that fits next to the result is accepted.
func TestR_3_ReplacementCountsOldSizeOnce(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("r", storage.Limits{QuotaBytes: 100, MaxObjectBytes: 100, MaxObjects: 10})
	if _, err := st.Put(ctx, "a", strings.NewReader(strings.Repeat("x", 80)), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	gate, sent, errs := make(chan struct{}), make(chan struct{}, 1), make(chan error, 1)
	go func() {
		_, err := st.Put(ctx, "a", &gatedReader{n: 80, sent: sent, gate: gate}, module.PutOptions{MaxSize: 80})
		errs <- err
	}()
	<-sent
	if _, err := st.Put(ctx, "b", strings.NewReader(strings.Repeat("y", 20)), module.PutOptions{}); err != nil {
		t.Fatalf("20 bytes next to a same-size replacement of 80, quota 100: %v", err)
	}
	close(gate)
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if u, _ := st.Usage(ctx); u.Bytes != 100 || u.Objects != 2 {
		t.Fatalf("usage %+v", u)
	}
	if b, o := f.reserved("r"); b != 0 || o != 0 {
		t.Fatalf("reservation not released: %d bytes %d objects", b, o)
	}
	// Growing a full namespace is still refused, and the old version stays.
	if _, err := st.Put(ctx, "a", strings.NewReader(strings.Repeat("z", 81)), module.PutOptions{}); !errors.Is(err, module.ErrStorageQuota) {
		t.Fatalf("81 bytes over an 80-byte object in a full namespace: %v", err)
	}
	if got := read(t, st, "a"); len(got) != 80 {
		t.Fatalf("old version has %d bytes", len(got))
	}
}

// TestT_CreditFollowsTheReplacedVersion (pre-merge review T-5): deleting or shrinking the version an in-flight
// replacement writes against does not free its bytes for others while the replacement still holds them.
func TestT_CreditFollowsTheReplacedVersion(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("c", storage.Limits{QuotaBytes: 100, MaxObjectBytes: 100, MaxObjects: 10})
	put := func(key string, n int) error {
		_, err := st.Put(ctx, key, strings.NewReader(strings.Repeat("x", n)), module.PutOptions{})
		return err
	}
	replace := func(key string, n int) (finish func() error) {
		gate, sent, errs := make(chan struct{}), make(chan struct{}, 1), make(chan error, 1)
		go func() {
			_, err := st.Put(ctx, key, &gatedReader{n: n, sent: sent, gate: gate}, module.PutOptions{MaxSize: int64(n)})
			errs <- err
		}()
		<-sent
		return func() error { close(gate); return <-errs }
	}
	if err := put("a", 80); err != nil {
		t.Fatal(err)
	}
	finish := replace("a", 80)
	if err := st.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if b, o := f.reserved("c"); b != 80 || o != 1 {
		t.Fatalf("after the delete: %d bytes, %d objects reserved, want 80 and 1", b, o)
	}
	if err := put("b", 21); !errors.Is(err, module.ErrStorageQuota) {
		t.Fatalf("21 bytes next to 80 in flight, quota 100: %v", err)
	}
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	if u, _ := st.Usage(ctx); u.Bytes != 80 || u.Objects != 1 {
		t.Fatalf("usage %+v", u)
	}
	// A second, smaller replacement commits first: only the 70 bytes it freed become a reservation.
	finish = replace("a", 80)
	if err := put("a", 10); err != nil {
		t.Fatal(err)
	}
	if b, o := f.reserved("c"); b != 70 || o != 0 {
		t.Fatalf("after the smaller replacement: %d bytes, %d objects reserved, want 70 and 0", b, o)
	}
	if err := finish(); err != nil {
		t.Fatal(err)
	}
	if b, o := f.reserved("c"); b != 0 || o != 0 {
		t.Fatalf("not released: %d bytes, %d objects", b, o)
	}
	if u, _ := st.Usage(ctx); u.Bytes != 80 || u.Objects != 1 {
		t.Fatalf("usage %+v", u)
	}
}

type scanFunc func(ctx context.Context, r io.Reader) (bool, string, error)

func (f scanFunc) Scan(ctx context.Context, r io.Reader) (bool, string, error) { return f(ctx, r) }

type panicReader struct{ sent bool }

func (p *panicReader) Read(b []byte) (int, error) {
	if p.sent {
		panic("reader")
	}
	p.sent = true
	return copy(b, "some bytes"), nil
}

// TestR_3_PanicsDuringPut (external review #7): a panicking scanner refuses the upload (fail-closed) instead of
// ending the process; a panicking reader ends the scan goroutine and leaves no row, chunk, reservation or spool file.
func TestR_3_PanicsDuringPut(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("p", big)
	f.mod.Service().Scanner = scanFunc(func(_ context.Context, r io.Reader) (bool, string, error) {
		_, _ = r.Read(make([]byte, 4))
		panic("scanner")
	})
	if _, err := st.Put(ctx, "a", strings.NewReader(strings.Repeat("x", 1<<20)), module.PutOptions{Scan: true}); !errors.Is(err, module.ErrScanUnavailable) {
		t.Fatalf("scanner panic: %v", err)
	}
	scanned := make(chan error, 1)
	f.mod.Service().Scanner = scanFunc(func(_ context.Context, r io.Reader) (bool, string, error) {
		_, err := io.Copy(io.Discard, r)
		scanned <- err
		return false, "", err
	})
	blobs := &abortCounter{BlobStore: f.mod.Service().Blobs}
	f.mod.Service().Blobs = blobs
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the reader panic was swallowed")
			}
		}()
		_, _ = st.Put(ctx, "b", &panicReader{}, module.PutOptions{Scan: true})
	}()
	select {
	case err := <-scanned:
		if err == nil {
			t.Error("the scanner saw a clean end of a broken upload")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the scan goroutine is stuck on the pipe")
	}
	if blobs.aborted != 1 {
		t.Errorf("blob writer aborted %d times, want 1", blobs.aborted)
	}
	var rows int
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM core.storage_objects WHERE namespace = $1`, f.ns+"p").Scan(&rows)
	if b, o := f.reserved("p"); rows != 0 || b != 0 || o != 0 || f.held("p") != 0 {
		t.Fatalf("left behind: %d rows, %d bytes and %d objects reserved, %d held", rows, b, o, f.held("p"))
	}
}

// abortCounter counts Abort calls of the blob writers.
type abortCounter struct {
	storage.BlobStore
	aborted int
}

func (a *abortCounter) Create(ctx context.Context, id uuid.UUID) (io.WriteCloser, error) {
	w, err := a.BlobStore.Create(ctx, id)
	return &countedWriter{w, a}, err
}

type countedWriter struct {
	io.WriteCloser
	a *abortCounter
}

func (c *countedWriter) Abort() error {
	c.a.aborted++
	return c.WriteCloser.(interface{ Abort() error }).Abort()
}

// TestR_3_ReconcileNeverTouchesCommitted: the reconciler picked a pending version that commits before it can be
// reclaimed. The test holds the namespace lock, so the commit always lands between the reconciler's SELECT and its
// conditional UPDATE; the bytes must survive (they were deleted first before the fix).
func TestR_3_ReconcileNeverTouchesCommitted(t *testing.T) {
	f := newFixture(t, storage.Config{PendingTTL: time.Hour})
	ctx := context.Background()
	st := f.store("c", big)
	if _, err := st.Put(ctx, "k", strings.NewReader("alive"), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := f.pool.QueryRow(ctx, `UPDATE core.storage_objects SET state = 'pending', updated_at = now() - interval '2 hours'
		WHERE namespace = $1 AND key = 'k' RETURNING id`, f.ns+"c").Scan(&id); err != nil {
		t.Fatal(err)
	}
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var pid int
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() FROM core.storage_namespaces WHERE namespace = $1 FOR UPDATE`, f.ns+"c").Scan(&pid); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := f.mod.Service().Reconcile(ctx, 1000); done <- err }()
	for deadline := time.Now().Add(20 * time.Second); ; { // until the reconciler waits for our lock
		var waiting bool
		if err := f.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the reconciler never waited for the namespace lock")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := tx.Exec(ctx, `UPDATE core.storage_objects SET state = 'committed', updated_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := read(t, st, "k"); got != "alive" {
		t.Fatalf("committed object lost its bytes: %q", got)
	}
}

// TestR_3_SlowPutReclaimed: an upload slower than storage.pending_ttl is reclaimed while it still streams. The Put
// fails, nothing is visible, and the chunks it wrote after the reclaim do not stay behind without a row.
func TestR_3_SlowPutReclaimed(t *testing.T) {
	f := newFixture(t, storage.Config{PendingTTL: time.Hour})
	ctx := context.Background()
	st := f.store("s", big)
	gate, sent, errs := make(chan struct{}), make(chan struct{}, 1), make(chan error, 1)
	go func() {
		_, err := st.Put(ctx, "slow", &gatedReader{n: 3 << 20, sent: sent, gate: gate}, module.PutOptions{})
		errs <- err
	}()
	<-sent
	var id uuid.UUID
	if err := f.pool.QueryRow(ctx, `UPDATE core.storage_objects SET updated_at = now() - interval '2 hours' WHERE namespace = $1 RETURNING id`,
		f.ns+"s").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := f.mod.Service().Reconcile(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	if b, o := f.reserved("s"); b != 0 || o != 0 {
		t.Fatalf("reclaim kept the reservation: %d bytes %d objects", b, o)
	}
	close(gate) // the writer flushes its buffered tail now
	if err := <-errs; err == nil {
		t.Fatal("a reclaimed upload must fail")
	}
	var left int
	if err := f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM core.storage_objects WHERE id = $1) + (SELECT count(*) FROM core.storage_chunks WHERE object_id = $1)`,
		id).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Fatalf("%d rows or chunks left behind", left)
	}
	if b, o := f.reserved("s"); b != 0 || o != 0 {
		t.Fatalf("reservation released twice: %d bytes %d objects", b, o)
	}
}

// TestR_3_SealFencesInFlightAndFuturePuts: a sealed key cannot become visible
// when a writer that reserved it before the seal reaches its commit step.
func TestR_3_SealFencesInFlightAndFuturePuts(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("seal", big)

	gate, sent, errs := make(chan struct{}), make(chan struct{}, 1), make(chan error, 1)
	go func() {
		_, err := st.Put(ctx, "attempt/one.log.gz", &gatedReader{n: 3 << 20, sent: sent, gate: gate}, module.PutOptions{})
		errs <- err
	}()
	<-sent // reserve and stream bytes before sealing the key
	if err := module.SealAndDelete(ctx, st, "attempt/one.log.gz"); err != nil {
		t.Fatal(err)
	}
	close(gate)
	if err := <-errs; !errors.Is(err, module.ErrStorageKeySealed) {
		t.Fatalf("in-flight Put error = %v, want ErrStorageKeySealed", err)
	}
	if _, _, err := st.Get(ctx, "attempt/one.log.gz"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("sealed key became visible: %v", err)
	}
	if _, err := st.Put(ctx, "attempt/one.log.gz", strings.NewReader("late"), module.PutOptions{}); !errors.Is(err, module.ErrStorageKeySealed) {
		t.Fatalf("future Put error = %v, want ErrStorageKeySealed", err)
	}
	if err := module.SealAndDelete(ctx, st, "attempt/one.log.gz"); err != nil {
		t.Fatalf("repeated seal = %v", err)
	}
	if b, o := f.reserved("seal"); b != 0 || o != 0 {
		t.Fatalf("sealed upload kept reservation: %d bytes %d objects", b, o)
	}
}

// TestR_3_MissingChunksDetected: missing, gapped or truncated bytes are an error, never a short file that looks
// complete; an empty object still reads as empty.
func TestR_3_MissingChunksDetected(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("m", big)
	put := func(key string, size int) uuid.UUID {
		t.Helper()
		if _, err := st.Put(ctx, key, strings.NewReader(strings.Repeat("x", size)), module.PutOptions{}); err != nil {
			t.Fatal(err)
		}
		var id uuid.UUID
		if err := f.pool.QueryRow(ctx, `SELECT id FROM core.storage_objects WHERE namespace = $1 AND key = $2`, f.ns+"m", key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	for name, where := range map[string]string{
		"all":    `true`,
		"first":  `seq = 0`,
		"middle": `seq = 1`,
		"last":   `seq = (SELECT max(seq) FROM core.storage_chunks WHERE object_id = $1)`,
	} {
		id := put(name, 5<<20)
		tag, err := f.pool.Exec(ctx, `DELETE FROM core.storage_chunks WHERE object_id = $1 AND `+where, id)
		if err != nil || tag.RowsAffected() == 0 {
			t.Fatalf("%s: deleted %d chunks: %v", name, tag.RowsAffected(), err)
		}
		rc, _, err := st.Get(ctx, name)
		if err == nil {
			_, err = io.Copy(io.Discard, rc)
			_ = rc.Close()
		}
		want := io.ErrUnexpectedEOF
		if name == "all" {
			want = module.ErrNotFound
		}
		if !errors.Is(err, want) {
			t.Errorf("%s chunk(s) missing: err = %v, want %v", name, err, want)
		}
	}
	put("empty", 0)
	if got := read(t, st, "empty"); got != "" {
		t.Fatalf("empty object = %q", got)
	}
}

// TestR_3_DownloadChecksGate: a presigned link stops working while the owning plugin is not active.
func TestR_3_DownloadChecksGate(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("g", big)
	if _, err := st.Put(ctx, "a.txt", strings.NewReader("hello"), module.PutOptions{ContentType: "text/plain"}); err != nil {
		t.Fatal(err)
	}
	u, err := st.PresignGet(ctx, "a.txt", module.PresignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	active := true
	f.mod.Active = func(mod string) bool { return active || mod != f.ns+"g" }
	for _, c := range []struct {
		active bool
		want   int
	}{{true, 200}, {false, 404}, {true, 200}} {
		active = c.active
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(u, "/api/v1"), nil))
		if w.Code != c.want {
			t.Fatalf("active=%v: %d, want %d", c.active, w.Code, c.want)
		}
	}
}

// TestR_3_SealsAreBoundedAndAudited (review of 6043815): seal rows are permanent, so a namespace holds at most
// MaxObjects of them (ErrStorageQuota beyond, nothing written); a new seal is audited, also for a key that never
// existed; repeating a seal neither counts nor audits again.
func TestR_3_SealsAreBoundedAndAudited(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("cap", storage.Limits{QuotaBytes: 1 << 20, MaxObjectBytes: 1 << 10, MaxObjects: 2})
	auditCount := func() (n int, last module.AuditEntry) {
		f.audit.mu.Lock()
		defer f.audit.mu.Unlock()
		for _, e := range f.audit.entries {
			if e.Action == storage.AuditSeal {
				n, last = n+1, e
			}
		}
		return n, last
	}
	for _, k := range []string{"k1", "k2"} {
		if err := module.SealAndDelete(ctx, st, k); err != nil {
			t.Fatalf("seal %s: %v", k, err)
		}
	}
	if n, last := auditCount(); n != 2 || last.Changes["namespace"] != f.ns+"cap" || last.Changes["key"] != "k2" {
		t.Fatalf("seal audit = %d %+v", n, last)
	}
	if err := module.SealAndDelete(ctx, st, "k1"); err != nil {
		t.Fatalf("repeated seal: %v", err)
	}
	if err := module.SealAndDelete(ctx, st, "k3"); !errors.Is(err, module.ErrStorageQuota) {
		t.Fatalf("third seal = %v, want ErrStorageQuota", err)
	}
	if n, _ := auditCount(); n != 2 {
		t.Fatalf("seal audits = %d, want 2", n)
	}
	var rows int
	if err := f.pool.QueryRow(ctx, `SELECT count(*)::int FROM core.storage_objects WHERE namespace = $1 AND state = 'sealed'`, f.ns+"cap").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("%d seal rows, want 2", rows)
	}
	if _, err := st.Put(ctx, "k3", strings.NewReader("x"), module.PutOptions{}); err != nil {
		t.Fatalf("a refused seal left k3 fenced: %v", err)
	}
}
