package idempotency

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// EXTERNAL-7 #9 and 4.6: token identity, the lease of a dead process, fencing, the response cap. On both stores.

func t1Stores(t *testing.T) map[string]Store {
	t.Helper()
	out := map[string]Store{"memory": NewMemoryStore()}
	if dsn, _ := testdb.ResolveURL(os.Getenv); dsn != "" {
		pool, err := db.Connect(context.Background(), dsn, 4)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		if err := migrations.Up(context.Background(), stdlib.OpenDBFromPool(pool), "core", migrations.Core()); err != nil {
			t.Fatal(err)
		}
		out["postgres"] = NewPGStore(pool)
	}
	return out
}

func t1Req(actor uuid.UUID, bearer, key string) *http.Request {
	r := httptest.NewRequest("POST", "/api/v1/items", strings.NewReader(`{"a":1}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(HeaderKey, key)
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	return r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: actor}))
}

func t1Do(h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestT_1_TokenIdentityInKey(t *testing.T) {
	for name, store := range t1Stores(t) {
		var calls atomic.Int32
		h := Middleware(store)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(201) }))
		u, key := uuid.New(), uuid.NewString()
		for _, step := range []struct {
			what, bearer string
			calls        int32
		}{
			{"session", "", 1}, {"session retry", "", 1},
			{"token A", "wkt_A", 2}, {"token A retry", "wkt_A", 2},
			{"token B of the same user", "wkt_B", 3},
		} {
			w := t1Do(h, t1Req(u, step.bearer, key))
			if w.Code != 201 || calls.Load() != step.calls {
				t.Errorf("%s, %s: %d, %d calls", name, step.what, w.Code, calls.Load())
			}
		}
		if c := defaultCallerKey(t1Req(u, "wkt_secret_value", key)); strings.Contains(c, "secret") {
			t.Errorf("the token itself is in the key: %s", c)
		}
	}
}

// A process killed while the request runs leaves in_progress behind: it blocks the key for the lease, not for 24 hours.
func TestT_1_DeadProcessFreesKey(t *testing.T) {
	for name, store := range t1Stores(t) {
		var skew atomic.Int64
		var calls atomic.Int32
		h := Middleware(store, Options{Now: func() time.Time { return time.Now().Add(time.Duration(skew.Load())).UTC() }})(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { calls.Add(1); w.WriteHeader(201) }))
		u, key := uuid.New(), uuid.NewString()
		r := t1Req(u, "", key)
		fp := Fingerprint(defaultCallerKey(r), r.Method, r.URL.Path, []byte(`{"a":1}`))
		if _, ok, err := store.Begin(context.Background(), defaultCallerKey(r), key, fp, time.Now().UTC(), DefaultLease); err != nil || !ok {
			t.Fatalf("%s: %v %v", name, ok, err) // the dead process: Begin and nothing after it
		}
		if w := t1Do(h, t1Req(u, "", key)); w.Code != 409 || calls.Load() != 0 {
			t.Errorf("%s: within the lease: %d, %d calls", name, w.Code, calls.Load())
		}
		skew.Store(int64(DefaultLease + time.Second))
		if w := t1Do(h, t1Req(u, "", key)); w.Code != 201 || calls.Load() != 1 {
			t.Errorf("%s: after the lease: %d, %d calls", name, w.Code, calls.Load())
		}
		if w := t1Do(h, t1Req(u, "", key)); w.Code != 201 || w.Header().Get(HeaderReplay) != "true" || calls.Load() != 1 {
			t.Errorf("%s: replay: %d, %d calls", name, w.Code, calls.Load())
		}
	}
}

// A live request that takes longer than the lease keeps its key, and its result is replayed for the whole TTL.
func TestT_1_SlowRequestKeepsKey(t *testing.T) {
	for name, store := range t1Stores(t) {
		var calls atomic.Int32
		started, release := make(chan struct{}), make(chan struct{})
		h := Middleware(store, Options{Lease: 300 * time.Millisecond})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				close(started)
				<-release
			}
			w.WriteHeader(201)
		}))
		u, key := uuid.New(), uuid.NewString()
		done := make(chan int, 1)
		go func() { done <- t1Do(h, t1Req(u, "", key)).Code }()
		<-started
		for end := time.Now().Add(900 * time.Millisecond); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if w := t1Do(h, t1Req(u, "", key)); w.Code != 409 {
				t.Errorf("%s: while it runs: %d", name, w.Code)
			}
		}
		close(release)
		if c := <-done; c != 201 {
			t.Errorf("%s: %d", name, c)
		}
		time.Sleep(400 * time.Millisecond) // past the last lease: the completed record must carry the TTL
		if w := t1Do(h, t1Req(u, "", key)); w.Header().Get(HeaderReplay) != "true" || calls.Load() != 1 {
			t.Errorf("%s: replay %q, %d calls", name, w.Header().Get(HeaderReplay), calls.Load())
		}
	}
}

// A request that lost its lease neither overwrites nor drops the record of the one that took the key over.
func TestT_1_LeaseFencing(t *testing.T) {
	ctx := context.Background()
	for name, store := range t1Stores(t) {
		ls := store.(leaseStore)
		caller, key, fp := "t1:"+uuid.NewString(), uuid.NewString(), []byte("fp")
		t1 := time.Now().UTC().Truncate(time.Microsecond)
		t2 := t1.Add(time.Minute)
		begin := func(at time.Time, ttl time.Duration) (*Record, bool) {
			t.Helper()
			rec, ok, err := store.Begin(ctx, caller, key, fp, at, ttl)
			if err != nil {
				t.Fatal(err)
			}
			return rec, ok
		}
		_, a := begin(t1, time.Second)
		_, b := begin(t2, time.Hour)
		if !a || !b {
			t.Fatalf("%s: an expired lease was not taken over", name)
		}
		if held, err := ls.renewLease(ctx, caller, key, t1, t2.Add(time.Hour)); err != nil || held {
			t.Errorf("%s: the old holder renewed: %v", name, err)
		}
		_ = ls.completeLease(ctx, caller, key, t1, 200, http.Header{}, []byte("old"), t2.Add(time.Hour))
		_ = ls.abortLease(ctx, caller, key, t1)
		if rec, ok := begin(t2, time.Hour); ok || rec.Status != StatusInProgress {
			t.Fatalf("%s: the old holder touched the new record: %+v", name, rec)
		}
		if err := ls.completeLease(ctx, caller, key, t2, 201, http.Header{}, []byte("new"), t2.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if rec, ok := begin(t2, time.Hour); ok || rec.Status != StatusCompleted || string(rec.ResponseBody) != "new" {
			t.Errorf("%s: %+v", name, rec)
		}
	}
}

// A response above the cap reaches the client whole, is not stored, and a retry does not run the operation again.
func TestT_1_ResponseCap(t *testing.T) {
	for name, store := range t1Stores(t) {
		for _, size := range []int{1000, 1024, 1025, 300_000} {
			var calls atomic.Int32
			chunk := bytes.Repeat([]byte("x"), 100)
			h := Middleware(store, Options{MaxResponse: 1024})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/csv")
				w.WriteHeader(201)
				for left := size; left > 0; left -= len(chunk) {
					_, _ = w.Write(chunk[:min(left, len(chunk))])
				}
			}))
			u, key := uuid.New(), uuid.NewString()
			w := t1Do(h, t1Req(u, "", key))
			if w.Code != 201 || w.Body.Len() != size || w.Header().Get("Content-Type") != "text/csv" || w.Header().Get(headerBodyOmitted) != "" {
				t.Errorf("%s %d: first answer %d, %d bytes, %v", name, size, w.Code, w.Body.Len(), w.Header())
			}
			again := t1Do(h, t1Req(u, "", key))
			if calls.Load() != 1 {
				t.Errorf("%s %d: executed %d times", name, size, calls.Load())
			}
			if size <= 1024 && (again.Code != 201 || again.Body.Len() != size) {
				t.Errorf("%s %d: replay %d, %d bytes", name, size, again.Code, again.Body.Len())
			}
			if size > 1024 && (again.Code != 422 || !strings.Contains(again.Body.String(), "idempotency_key_reused")) {
				t.Errorf("%s %d: retry %d %s", name, size, again.Code, again.Body)
			}
		}
	}
}
