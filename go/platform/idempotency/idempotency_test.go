package idempotency

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/migrations"
	"github.com/hieunyit/webkit/go/platform/db"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/httpx"
)

func TestPLT05_IdempotencyMemory(t *testing.T) {
	store := NewMemoryStore()
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	var calls atomic.Int32

	h := Middleware(store, Options{Now: func() time.Time { return now }})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		httpx.Created(w, "/api/v1/items/1", map[string]any{"call": n})
	}))

	key := uuid.New().String()
	// 1. First request executes handler
	r1 := httptest.NewRequest("POST", "/api/v1/items", strings.NewReader(`{"name":"a"}`))
	r1.Header.Set(HeaderKey, key)
	w1 := httptest.NewRecorder()
	h.ServeHTTP(w1, r1)
	if w1.Code != 201 || w1.Header().Get("Location") != "/api/v1/items/1" || w1.Header().Get(HeaderReplay) != "" || calls.Load() != 1 {
		t.Fatalf("first: code=%d loc=%q replay=%q calls=%d", w1.Code, w1.Header().Get("Location"), w1.Header().Get(HeaderReplay), calls.Load())
	}

	// 2. Replay with same key and body -> cached response + Idempotent-Replayed: true
	r2 := httptest.NewRequest("POST", "/api/v1/items", strings.NewReader(`{"name":"a"}`))
	r2.Header.Set(HeaderKey, key)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, r2)
	if w2.Code != 201 || w2.Header().Get(HeaderReplay) != "true" || w2.Body.String() != w1.Body.String() || calls.Load() != 1 {
		t.Fatalf("replay: code=%d replay=%q calls=%d body=%s", w2.Code, w2.Header().Get(HeaderReplay), calls.Load(), w2.Body.String())
	}

	// 3. Same key, different body -> 422 idempotency_key_reused
	r3 := httptest.NewRequest("POST", "/api/v1/items", strings.NewReader(`{"name":"b"}`))
	r3.Header.Set(HeaderKey, key)
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, r3)
	var prob map[string]any
	_ = json.Unmarshal(w3.Body.Bytes(), &prob)
	if w3.Code != 422 || prob["code"] != apierr.CodeIdempotencyKeyReused {
		t.Fatalf("reused: code=%d body=%v", w3.Code, prob)
	}

	// 4. In-progress duplicate -> 409 idempotency_key_in_progress
	inProgKey := uuid.New().String()
	entered := make(chan struct{})
	release := make(chan struct{})
	hSlow := Middleware(store, Options{Now: func() time.Time { return now }})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		httpx.JSON(w, 200, map[string]bool{"ok": true})
	}))
	done := make(chan struct{})
	go func() {
		req := httptest.NewRequest("POST", "/api/v1/slow", strings.NewReader(`{}`))
		req.Header.Set(HeaderKey, inProgKey)
		hSlow.ServeHTTP(httptest.NewRecorder(), req)
		close(done)
	}()
	<-entered
	rDup := httptest.NewRequest("POST", "/api/v1/slow", strings.NewReader(`{}`))
	rDup.Header.Set(HeaderKey, inProgKey)
	wDup := httptest.NewRecorder()
	hSlow.ServeHTTP(wDup, rDup)
	close(release)
	<-done
	_ = json.Unmarshal(wDup.Body.Bytes(), &prob)
	if wDup.Code != 409 || prob["code"] != apierr.CodeIdempotencyKeyInProgress {
		t.Fatalf("in_progress: code=%d body=%v", wDup.Code, prob)
	}

	// 5. Invalid non-UUID header -> 400
	rBad := httptest.NewRequest("POST", "/api/v1/items", strings.NewReader(`{}`))
	rBad.Header.Set(HeaderKey, "not-a-uuid")
	wBad := httptest.NewRecorder()
	h.ServeHTTP(wBad, rBad)
	if wBad.Code != 400 {
		t.Fatalf("expected 400 for non-uuid key, got %d", wBad.Code)
	}

	// 6. Expired key (>24h) can be reused
	now = now.Add(25 * time.Hour)
	r4 := httptest.NewRequest("POST", "/api/v1/items", strings.NewReader(`{"name":"new"}`))
	r4.Header.Set(HeaderKey, key)
	w4 := httptest.NewRecorder()
	h.ServeHTTP(w4, r4)
	if w4.Code != 201 || calls.Load() != 2 {
		t.Fatalf("expired reuse failed: code=%d calls=%d", w4.Code, calls.Load())
	}
}

func TestPLT05_IdempotencyPGIntegration(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := migrations.Up(ctx, stdlib.OpenDBFromPool(pool), "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}

	store := NewPGStore(pool)
	caller := "test:" + uuid.NewString()
	key := uuid.NewString()
	now := time.Now().UTC()
	fp1 := Fingerprint(caller, "POST", "/api/v1/items", []byte(`{"x":1}`))
	fp2 := Fingerprint(caller, "POST", "/api/v1/items", []byte(`{"x":2}`))
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM core.idempotency_keys WHERE caller_key = $1`, caller)
	}()

	rec, acq, err := store.Begin(ctx, caller, key, fp1, now, DefaultTTL)
	if err != nil || !acq || rec != nil {
		t.Fatalf("begin: rec=%v acq=%v err=%v", rec, acq, err)
	}
	// While in progress
	rec, acq, err = store.Begin(ctx, caller, key, fp1, now, DefaultTTL)
	if err != nil || acq || rec == nil || rec.Status != StatusInProgress {
		t.Fatalf("in_progress check failed: rec=%+v acq=%v err=%v", rec, acq, err)
	}
	// Complete
	hdr := http.Header{"Content-Type": []string{"application/json"}, "Location": []string{"/api/v1/items/9"}}
	if err := store.Complete(ctx, caller, key, 201, hdr, []byte(`{"id":"9"}`), now.Add(DefaultTTL)); err != nil {
		t.Fatalf("complete: %v", err)
	}
	// Replay
	rec, acq, err = store.Begin(ctx, caller, key, fp1, now, DefaultTTL)
	if err != nil || acq || rec.Status != StatusCompleted || rec.ResponseStatus != 201 || string(rec.ResponseBody) != `{"id":"9"}` {
		t.Fatalf("replay check failed: %+v %v", rec, err)
	}
	// Different fingerprint returns stored fp so middleware emits 422
	rec, acq, err = store.Begin(ctx, caller, key, fp2, now, DefaultTTL)
	if err != nil || acq || string(rec.Fingerprint) != string(fp1) {
		t.Fatalf("fp mismatch check failed: %+v %v", rec, err)
	}
}
