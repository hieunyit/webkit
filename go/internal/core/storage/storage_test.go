package storage_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/storage"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/testkit"
)

// auditRec records audit entries (Delete writes storage.object.delete in its transaction).
type auditRec struct {
	mu      sync.Mutex
	entries []module.AuditEntry
}

func (a *auditRec) InTx(_ context.Context, _ pgx.Tx, e module.AuditEntry) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries = append(a.entries, e)
	return nil
}

// chiRouter mounts the GET routes of a module on a chi router (the download handler reads chi URL params).
type chiRouter struct{ r chi.Router }

func (c chiRouter) Handle(method, path string, h http.Handler, _ ...module.RouteOption) {
	c.r.Method(method, path, h)
}
func (c chiRouter) GET(path string, h http.HandlerFunc, _ ...module.RouteOption) { c.r.Get(path, h) }
func (c chiRouter) POST(string, http.HandlerFunc, ...module.RouteOption)         {}
func (c chiRouter) PUT(string, http.HandlerFunc, ...module.RouteOption)          {}
func (c chiRouter) PATCH(string, http.HandlerFunc, ...module.RouteOption)        {}
func (c chiRouter) DELETE(string, http.HandlerFunc, ...module.RouteOption)       {}
func (c chiRouter) Batch(string, http.HandlerFunc, ...module.RouteOption)        {}
func (c chiRouter) Group(string) module.Router                                   { return c }

// fixture is a storage component on the test database with a fresh namespace prefix per test.
type fixture struct {
	t     *testing.T
	pool  *pgxpool.Pool
	mod   *storage.Module
	audit *auditRec
	ns    string
	h     http.Handler
}

func newFixture(t *testing.T, cfg storage.Config) *fixture {
	t.Helper()
	pool := testkit.ConnectDB(t)
	if cfg.DownloadKey == nil {
		cfg.DownloadKey = []byte("r3-test-download-key")
	}
	m := storage.New(cfg)
	au := &auditRec{}
	if err := m.Provide(&module.Deps{DB: pool, Audit: au}); err != nil {
		t.Fatal(err)
	}
	if err := m.Init(context.Background(), module.Deps{DB: pool}); err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, pool: pool, mod: m, audit: au, ns: "r3t" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")}
	r := chi.NewRouter()
	m.Routes(chiRouter{r})
	f.h = r
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM core.storage_chunks WHERE object_id IN (SELECT id FROM core.storage_objects WHERE namespace LIKE $1)`, f.ns+"%")
		_, _ = pool.Exec(ctx, `DELETE FROM core.storage_objects WHERE namespace LIKE $1`, f.ns+"%")
		_, _ = pool.Exec(ctx, `DELETE FROM core.storage_namespaces WHERE namespace LIKE $1`, f.ns+"%")
	})
	return f
}

func (f *fixture) store(suffix string, l storage.Limits) module.Storage {
	return f.mod.Service().For(f.ns+suffix, func() (storage.Limits, bool) { return l, true })
}

var big = storage.Limits{QuotaBytes: 1 << 30, MaxObjectBytes: 64 << 20, MaxObjects: 1000}

func read(t *testing.T, st module.Storage, key string) string {
	t.Helper()
	rc, _, err := st.Get(context.Background(), key)
	if err != nil {
		t.Fatalf("get %s: %v", key, err)
	}
	defer rc.Close()
	b, _ := io.ReadAll(rc)
	return string(b)
}

// TestR_3_StoragePutGetListDelete: round trip, replace, multi-chunk object, namespace isolation, pagination, delete
// with audit, usage counters.
func TestR_3_StoragePutGetListDelete(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	a, b := f.store("a", big), f.store("b", big)

	info, err := a.Put(ctx, "docs/one.txt", strings.NewReader("hello"), module.PutOptions{ContentType: "text/plain", Filename: "../One.txt"})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("hello"))
	if info.Size != 5 || info.SHA256 != hex.EncodeToString(sum[:]) || info.Filename != "One.txt" {
		t.Fatalf("info = %+v", info)
	}
	if got := read(t, a, "docs/one.txt"); got != "hello" {
		t.Fatalf("got %q", got)
	}
	// Another namespace does not see the key.
	if _, err := b.Stat(ctx, "docs/one.txt"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("namespace b sees a's object: %v", err)
	}
	// Replace: readers see the new bytes, usage counts one object.
	if _, err := a.Put(ctx, "docs/one.txt", strings.NewReader("hello world"), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a, "docs/one.txt"); got != "hello world" {
		t.Fatalf("after replace got %q", got)
	}
	// A 600 KB object spans several 256 KB chunks.
	blob := bytes.Repeat([]byte("0123456789abcdef"), 600<<10/16)
	if _, err := a.Put(ctx, "docs/big.bin", bytes.NewReader(blob), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, a, "docs/big.bin"); got != string(blob) {
		t.Fatalf("big object corrupted (%d bytes)", len(got))
	}
	u, err := a.Usage(ctx)
	if err != nil || u.Objects != 2 || u.Bytes != int64(11+len(blob)) {
		t.Fatalf("usage = %+v, %v", u, err)
	}
	for _, k := range []string{"docs/c", "docs/d", "other/e"} {
		if _, err := a.Put(ctx, k, strings.NewReader(k), module.PutOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	var keys []string
	tok := ""
	for {
		p, err := a.List(ctx, "docs/", tok, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range p.Items {
			keys = append(keys, it.Key)
		}
		if p.NextPageToken == "" {
			break
		}
		tok = p.NextPageToken
	}
	if strings.Join(keys, ",") != "docs/big.bin,docs/c,docs/d,docs/one.txt" {
		t.Fatalf("list = %v", keys)
	}
	if _, err := a.List(ctx, "other/", tok, 2); err == nil {
		t.Fatal("a page token of another prefix must be refused")
	}
	if err := a.Delete(ctx, "docs/c"); err != nil {
		t.Fatal(err)
	}
	if err := a.Delete(ctx, "docs/c"); err != nil { // missing = no error
		t.Fatal(err)
	}
	if _, err := a.Stat(ctx, "docs/c"); !errors.Is(err, module.ErrNotFound) {
		t.Fatalf("deleted object still visible: %v", err)
	}
	f.audit.mu.Lock()
	n := len(f.audit.entries)
	last := module.AuditEntry{}
	if n > 0 {
		last = f.audit.entries[n-1]
	}
	f.audit.mu.Unlock()
	if n != 1 || last.Action != storage.AuditDelete || last.Changes["namespace"] != f.ns+"a" || last.Changes["key"] != "docs/c" {
		t.Fatalf("audit = %d %+v", n, last)
	}
	// No leftover rows: the replaced and deleted versions lost their bytes and rows.
	var left int
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM core.storage_objects WHERE namespace = $1 AND state <> 'committed'`, f.ns+"a").Scan(&left)
	if left != 0 {
		t.Fatalf("%d non-committed rows left", left)
	}
	for _, bad := range []string{"", "/abs", "a/../b", "a//b", "a/./b", "sp ace", strings.Repeat("x", 513)} {
		if _, err := a.Put(ctx, bad, strings.NewReader("x"), module.PutOptions{}); !errors.Is(err, module.ErrInvalidObjectKey) {
			t.Errorf("key %q: %v", bad, err)
		}
	}
}

// TestR_3_StorageQuota: max object size, byte quota (replacement counted once), object count, nothing left behind.
func TestR_3_StorageQuota(t *testing.T) {
	f := newFixture(t, storage.Config{})
	ctx := context.Background()
	st := f.store("q", storage.Limits{QuotaBytes: 100, MaxObjectBytes: 60, MaxObjects: 2})
	if _, err := st.Put(ctx, "big", strings.NewReader(strings.Repeat("x", 61)), module.PutOptions{}); !errors.Is(err, module.ErrObjectTooLarge) {
		t.Fatalf("61 > max object 60: %v", err)
	}
	if _, err := st.Put(ctx, "small", strings.NewReader(strings.Repeat("x", 10)), module.PutOptions{MaxSize: 5}); !errors.Is(err, module.ErrObjectTooLarge) {
		t.Fatalf("PutOptions.MaxSize: %v", err)
	}
	if _, err := st.Put(ctx, "a", strings.NewReader(strings.Repeat("x", 60)), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Put(ctx, "b", strings.NewReader(strings.Repeat("x", 50)), module.PutOptions{}); !errors.Is(err, module.ErrStorageQuota) {
		t.Fatalf("60+50 > 100: %v", err)
	}
	if _, err := st.Put(ctx, "a", strings.NewReader(strings.Repeat("x", 55)), module.PutOptions{}); err != nil {
		t.Fatalf("replacing a 60-byte object with 55 bytes fits: %v", err)
	}
	if _, err := st.Put(ctx, "b", strings.NewReader("y"), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Put(ctx, "c", strings.NewReader("z"), module.PutOptions{}); !errors.Is(err, module.ErrStorageQuota) {
		t.Fatalf("third object over max_objects 2: %v", err)
	}
	u, _ := st.Usage(ctx)
	if u.Bytes != 56 || u.Objects != 2 {
		t.Fatalf("usage = %+v", u)
	}
	var rows, chunks int
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM core.storage_objects WHERE namespace = $1`, f.ns+"q").Scan(&rows)
	_ = f.pool.QueryRow(ctx, `SELECT count(*) FROM core.storage_chunks c JOIN core.storage_objects o ON o.id = c.object_id WHERE o.namespace = $1`, f.ns+"q").Scan(&chunks)
	if rows != 2 || chunks != 2 {
		t.Fatalf("rows=%d chunks=%d after refused puts", rows, chunks)
	}
	// A plugin without capabilities.storage.
	none := f.mod.Service().For(f.ns+"none", func() (storage.Limits, bool) { return storage.Limits{}, false })
	if _, err := none.Put(ctx, "x", strings.NewReader("x"), module.PutOptions{}); !errors.Is(err, module.ErrStorageNotDeclared) {
		t.Fatalf("undeclared: %v", err)
	}
	// Clamp: the core ceilings win over the manifest.
	m := storage.New(storage.Config{Ceilings: storage.Limits{QuotaBytes: 10 << 20, MaxObjectBytes: 2 << 20, MaxObjects: 5}, DownloadKey: []byte("k")})
	got := m.Service().Clamp(module.StorageCapability{QuotaMB: 100, MaxObjectMB: 50})
	if got != (storage.Limits{QuotaBytes: 10 << 20, MaxObjectBytes: 2 << 20, MaxObjects: 5}) {
		t.Fatalf("clamp = %+v", got)
	}
}

// TestR_3_PresignedDownload: the core streams the object for a valid token; tampered, expired or replaced-version
// tokens are 404; headers keep the browser from sniffing or running it.
func TestR_3_PresignedDownload(t *testing.T) {
	now := time.Now()
	f := newFixture(t, storage.Config{})
	f.mod.Service().Now = func() time.Time { return now }
	ctx := context.Background()
	st := f.store("d", big)
	if _, err := st.Put(ctx, "r/report.pdf", strings.NewReader("%PDF-1.4 test"), module.PutOptions{ContentType: "application/pdf", Filename: "Báo cáo.pdf"}); err != nil {
		t.Fatal(err)
	}
	u, err := st.PresignGet(ctx, "r/report.pdf", module.PresignOptions{TTL: time.Minute})
	if err != nil || !strings.HasPrefix(u, "/api/v1/files/") {
		t.Fatalf("url %q %v", u, err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, strings.TrimPrefix(path, "/api/v1"), nil))
		return w
	}
	w := get(u)
	if w.Code != 200 || w.Body.String() != "%PDF-1.4 test" {
		t.Fatalf("download %d %q", w.Code, w.Body.String())
	}
	h := w.Header()
	if h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") ||
		!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || h.Get("Content-Type") != "application/pdf" {
		t.Fatalf("headers %v", h)
	}
	if !strings.Contains(h.Get("Content-Disposition"), "filename*=utf-8''B%C3%A1o%20c%C3%A1o.pdf") {
		t.Fatalf("disposition %q", h.Get("Content-Disposition"))
	}
	inl, _ := st.PresignGet(ctx, "r/report.pdf", module.PresignOptions{Inline: true})
	if d := get(inl).Header().Get("Content-Disposition"); !strings.HasPrefix(d, "inline") {
		t.Fatalf("inline pdf: %q", d)
	}
	if h.Get("Referrer-Policy") != "no-referrer" { // COR-13
		t.Fatalf("Referrer-Policy %q", h.Get("Referrer-Policy"))
	}
	if w := get(u[:len(u)-2] + "xx"); w.Code != 404 || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("tampered token: %d %v", w.Code, w.Header())
	}
	now = now.Add(2 * time.Minute)
	if w := get(u); w.Code != 404 {
		t.Fatalf("expired token: %d", w.Code)
	}
	now = now.Add(-2 * time.Minute)
	if _, err := st.Put(ctx, "r/report.pdf", strings.NewReader("v2"), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	if w := get(u); w.Code != 404 {
		t.Fatalf("token of a replaced version: %d", w.Code)
	}
	// An HTML file is never served inline, even when asked.
	if _, err := st.Put(ctx, "x.html", strings.NewReader("<script>alert(1)</script>"), module.PutOptions{ContentType: "text/html"}); err != nil {
		t.Fatal(err)
	}
	hu, _ := st.PresignGet(ctx, "x.html", module.PresignOptions{Inline: true})
	if d := get(hu).Header().Get("Content-Disposition"); !strings.HasPrefix(d, "attachment") {
		t.Fatalf("html inline: %q", d)
	}
}

// fakeClamd answers INSTREAM: FOUND when the stream contains "EICAR", OK otherwise.
func fakeClamd(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				cmd := make([]byte, len("zINSTREAM\x00"))
				if _, err := io.ReadFull(c, cmd); err != nil {
					return
				}
				var data []byte
				for {
					var sz [4]byte
					if _, err := io.ReadFull(c, sz[:]); err != nil {
						return
					}
					n := int(sz[0])<<24 | int(sz[1])<<16 | int(sz[2])<<8 | int(sz[3])
					if n == 0 {
						break
					}
					chunk := make([]byte, n)
					if _, err := io.ReadFull(c, chunk); err != nil {
						return
					}
					data = append(data, chunk...)
				}
				if bytes.Contains(data, []byte("EICAR")) {
					_, _ = c.Write([]byte("stream: Eicar-Test-Signature FOUND\x00"))
				} else {
					_, _ = c.Write([]byte("stream: OK\x00"))
				}
			}(c)
		}
	}()
	return ln.Addr().String()
}

// TestR_3_AntivirusFailClosed: clean files pass, infected ones are refused, an unreachable scanner refuses every
// scanned upload; nothing of a refused upload stays visible.
func TestR_3_AntivirusFailClosed(t *testing.T) {
	addr := fakeClamd(t)
	f := newFixture(t, storage.Config{ClamAVAddr: addr, ScanTimeout: 5 * time.Second})
	ctx := context.Background()
	st := f.store("v", big)
	if _, err := st.Put(ctx, "clean", strings.NewReader(strings.Repeat("ok ", 50000)), module.PutOptions{Scan: true}); err != nil {
		t.Fatalf("clean: %v", err)
	}
	if _, err := st.Put(ctx, "bad", strings.NewReader("X5O!P%@AP EICAR test"), module.PutOptions{Scan: true}); !errors.Is(err, module.ErrInfected) {
		t.Fatalf("infected: %v", err)
	}
	if _, err := st.Stat(ctx, "bad"); !errors.Is(err, module.ErrNotFound) {
		t.Fatal("infected file visible")
	}
	down := newFixture(t, storage.Config{ClamAVAddr: "127.0.0.1:1", ScanTimeout: time.Second})
	ds := down.store("v", big)
	if _, err := ds.Put(ctx, "x", strings.NewReader("data"), module.PutOptions{Scan: true}); !errors.Is(err, module.ErrScanUnavailable) {
		t.Fatalf("scanner down must fail closed: %v", err)
	}
	if _, err := ds.Put(ctx, "y", strings.NewReader("data"), module.PutOptions{}); err != nil {
		t.Fatalf("Scan=false does not need the scanner: %v", err)
	}
}

// TestR_3_StorageReconcileAfterCrash: a crash in the middle of a Put (pending row and some chunks) or after a
// replace (deleting row) leaves rows that storage.reconcile removes with their bytes; committed objects stay.
func TestR_3_StorageReconcileAfterCrash(t *testing.T) {
	f := newFixture(t, storage.Config{PendingTTL: time.Hour})
	ctx := context.Background()
	st := f.store("c", big)
	if _, err := st.Put(ctx, "keep", strings.NewReader("keep"), module.PutOptions{}); err != nil {
		t.Fatal(err)
	}
	crash := func(state string, age time.Duration) uuid.UUID {
		id := uuid.New()
		if _, err := f.pool.Exec(ctx, `INSERT INTO core.storage_objects (id, namespace, key, state, updated_at) VALUES ($1, $2, $3, $4, now() - $5::interval)`,
			id, f.ns+"c", "k-"+id.String(), state, age.String()); err != nil {
			t.Fatal(err)
		}
		if _, err := f.pool.Exec(ctx, `INSERT INTO core.storage_chunks (object_id, seq, data) VALUES ($1, 0, 'partial')`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	stale := crash("pending", 2*time.Hour)
	fresh := crash("pending", time.Minute) // an upload still in flight: untouched
	gone := crash("deleting", 5*time.Minute)
	if _, err := f.mod.Service().Reconcile(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	exists := func(id uuid.UUID) bool {
		var n int
		_ = f.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM core.storage_objects WHERE id = $1) + (SELECT count(*) FROM core.storage_chunks WHERE object_id = $1)`, id).Scan(&n)
		return n > 0
	}
	if exists(stale) || exists(gone) || !exists(fresh) {
		t.Fatalf("stale=%v gone=%v fresh=%v", exists(stale), exists(gone), exists(fresh))
	}
	if read(t, st, "keep") != "keep" {
		t.Fatal("committed object touched")
	}
}

// TestR_3_OrphanCollectors: every collector runs with the limit and grace, a failing or panicking one does not stop
// the others, an inactive module's collector is skipped, duplicate names are refused.
func TestR_3_OrphanCollectors(t *testing.T) {
	m := storage.New(storage.Config{OrphanLimit: 3, DownloadKey: []byte("k")})
	var gotLimit int
	var gotBefore time.Time
	reg := module.Registry{Extensions: []module.NamedExtensions{
		{Module: "a", Extensions: module.Extensions{OrphanCollectors: []module.OrphanCollector{
			{Name: "a.ok", MinAge: 10 * time.Minute, Collect: func(_ context.Context, before time.Time, limit int) (int, error) {
				gotLimit, gotBefore = limit, before
				return 99, nil // clamped to the limit in metrics/results
			}},
			{Name: "a.panics", Collect: func(context.Context, time.Time, int) (int, error) { panic("boom") }},
			{Name: "a.fails", Collect: func(context.Context, time.Time, int) (int, error) { return 1, errors.New("x") }},
		}}},
		{Module: "off", Extensions: module.Extensions{OrphanCollectors: []module.OrphanCollector{
			{Name: "off.x", Collect: func(context.Context, time.Time, int) (int, error) { t.Error("inactive module ran"); return 0, nil }},
		}}},
	}}
	if err := m.SetRegistry(reg); err != nil {
		t.Fatal(err)
	}
	m.Active = func(mod string) bool { return mod != "off" }
	res := m.RunOrphanCollectors(context.Background())
	if res["a.ok"] != 3 || gotLimit != 3 || time.Since(gotBefore) < 10*time.Minute || res["a.fails"] != 1 {
		t.Fatalf("res=%v limit=%d before=%v", res, gotLimit, gotBefore)
	}
	if _, ran := res["off.x"]; ran {
		t.Fatal("inactive collector reported")
	}
	dup := module.Registry{Extensions: []module.NamedExtensions{{Module: "a", Extensions: module.Extensions{OrphanCollectors: []module.OrphanCollector{
		{Name: "a.x", Collect: func(context.Context, time.Time, int) (int, error) { return 0, nil }},
		{Name: "a.x", Collect: func(context.Context, time.Time, int) (int, error) { return 0, nil }}}}}}}
	if err := m.SetRegistry(dup); err == nil {
		t.Fatal("duplicate collector names must be refused")
	}
}
