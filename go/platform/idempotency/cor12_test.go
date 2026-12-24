package idempotency

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
)

// cor12Handler answers status with a one-time secret and counts its calls; inner, when set, runs inside the handler
// (a concurrent duplicate while the first request holds the key).
func cor12Handler(calls *int, status int, inner func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*calls++
		if inner != nil {
			inner()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Location", "/api/v1/me/api-tokens/1")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"token":"wk_COR12_SECRET"}`))
	})
}

// cor12Do sends a POST with key through h, marking the request as a module.NoReplayStore route when noStore is set
// (the router does this in production).
func cor12Do(h http.Handler, path, key string, noStore bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"name":"t"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(HeaderKey, key)
	if noStore {
		r = r.WithContext(actorctx.WithNoReplayStore(r.Context()))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func problemCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return p.Code
}

// COR-12: a NoReplayStore route keeps the key, never the response. A retry with the same key and body after a 2xx is
// refused (422 idempotency_key_reused, no secret, handler not run again); a concurrent duplicate is 409.
func TestCOR12_NoReplayStoreKeepsKeyNotResponse(t *testing.T) {
	store := NewMemoryStore()
	mw := Middleware(store, Options{CallerFn: testCaller})
	key := uuid.NewString()
	calls := 0
	var dup *httptest.ResponseRecorder
	var h http.Handler
	h = mw(cor12Handler(&calls, http.StatusCreated, func() {
		if calls == 1 {
			dup = cor12Do(h, "/api/v1/plugin-x/credentials", key, true)
		}
	}))

	first := cor12Do(h, "/api/v1/plugin-x/credentials", key, true)
	if first.Code != http.StatusCreated || !strings.Contains(first.Body.String(), "wk_COR12_SECRET") {
		t.Fatalf("first: %d %s", first.Code, first.Body)
	}
	if dup == nil || dup.Code != http.StatusConflict || problemCode(t, dup) != "idempotency_key_in_progress" {
		t.Fatalf("concurrent duplicate must be 409 in progress: %+v", dup)
	}
	rec := store.recs[memKey("test:caller", key)]
	if rec == nil || rec.Status != StatusCompleted || rec.ResponseStatus != http.StatusCreated || len(rec.ResponseBody) != 0 {
		t.Fatalf("stored record: %+v", rec)
	}
	if len(rec.ResponseHeaders) != 1 || rec.ResponseHeaders.Get(headerNotStored) == "" {
		t.Fatalf("only the not-stored marker may be kept, got headers %v", rec.ResponseHeaders)
	}

	retry := cor12Do(h, "/api/v1/plugin-x/credentials", key, true)
	if retry.Code != http.StatusUnprocessableEntity || problemCode(t, retry) != "idempotency_key_reused" || calls != 1 {
		t.Fatalf("retry: %d %s (calls=%d)", retry.Code, retry.Body, calls)
	}
	if strings.Contains(retry.Body.String(), "wk_COR12_SECRET") || retry.Header().Get(HeaderReplay) != "" ||
		retry.Header().Get(headerNotStored) != "" || retry.Header().Get("Location") != "" {
		t.Fatalf("retry leaked the response or the marker: %v %s", retry.Header(), retry.Body)
	}
	if !strings.Contains(retry.Body.String(), "not stored for replay") {
		t.Fatalf("retry detail: %s", retry.Body)
	}

	// Another body with the same key is still the usual 422 mismatch.
	r := httptest.NewRequest(http.MethodPost, "/api/v1/plugin-x/credentials", strings.NewReader(`{"name":"other"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set(HeaderKey, key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r.WithContext(actorctx.WithNoReplayStore(r.Context())))
	if w.Code != http.StatusUnprocessableEntity || calls != 1 {
		t.Fatalf("other body: %d (calls=%d)", w.Code, calls)
	}
}

// COR-12: a NoReplayStore request that did not succeed keeps nothing, so a retry with the same key runs again.
func TestCOR12_NoReplayStoreFailureRunsAgain(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusInternalServerError} {
		store := NewMemoryStore()
		calls := 0
		h := Middleware(store, Options{CallerFn: testCaller})(cor12Handler(&calls, status, nil))
		key := uuid.NewString()
		for range 2 {
			if w := cor12Do(h, "/api/v1/plugin-x/credentials", key, true); w.Code != status {
				t.Fatalf("%d: got %d", status, w.Code)
			}
		}
		if calls != 2 || len(store.recs) != 0 {
			t.Fatalf("%d: calls=%d records=%d", status, calls, len(store.recs))
		}
	}
}

// COR-12: without the option nothing changes: a 2xx is stored and replayed, and the SECREV-M1 suffix list still drops
// secret routes that do not set it (defence in depth).
func TestCOR12_DefaultUnchanged(t *testing.T) {
	store := NewMemoryStore()
	calls := 0
	h := Middleware(store, Options{CallerFn: testCaller})(cor12Handler(&calls, http.StatusCreated, nil))
	key := uuid.NewString()
	cor12Do(h, "/api/v1/resources", key, false)
	w := cor12Do(h, "/api/v1/resources", key, false)
	if w.Code != http.StatusCreated || w.Header().Get(HeaderReplay) != "true" || calls != 1 ||
		!strings.Contains(w.Body.String(), "wk_COR12_SECRET") {
		t.Fatalf("default replay: %d %v %s (calls=%d)", w.Code, w.Header(), w.Body, calls)
	}

	store, calls, key = NewMemoryStore(), 0, uuid.NewString()
	h = Middleware(store, Options{CallerFn: testCaller})(cor12Handler(&calls, http.StatusCreated, nil))
	cor12Do(h, "/api/v1/plugin-x/tokens", key, false)
	if w := cor12Do(h, "/api/v1/plugin-x/tokens", key, false); w.Code != http.StatusCreated || calls != 2 || len(store.recs) != 0 {
		t.Fatalf("suffix fallback: %d calls=%d records=%d", w.Code, calls, len(store.recs))
	}
}

// COR-12 on Postgres: the row of a NoReplayStore route has no response body and no response header but the marker,
// and a retry with the same key is refused without running the handler.
func TestCOR12_NoReplayStorePG(t *testing.T) {
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := migrations.Up(ctx, stdlib.OpenDBFromPool(pool), "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	caller := "cor12:" + uuid.NewString()
	defer func() { _, _ = pool.Exec(ctx, `DELETE FROM core.idempotency_keys WHERE caller_key = $1`, caller) }()
	calls := 0
	h := Middleware(NewPGStore(pool), Options{CallerFn: func(*http.Request) string { return caller }})(cor12Handler(&calls, http.StatusCreated, nil))
	key := uuid.NewString()
	if w := cor12Do(h, "/api/v1/me/api-tokens", key, true); w.Code != http.StatusCreated {
		t.Fatalf("first: %d %s", w.Code, w.Body)
	}
	var status string
	var respStatus *int
	var hdr string
	var body []byte
	if err := pool.QueryRow(ctx, `SELECT status, response_status, coalesce(response_headers::text, ''), response_body
		FROM core.idempotency_keys WHERE caller_key = $1 AND key = $2`, caller, key).Scan(&status, &respStatus, &hdr, &body); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || respStatus == nil || *respStatus != http.StatusCreated || body != nil {
		t.Fatalf("row: status=%s response_status=%v body=%q", status, respStatus, body)
	}
	if strings.Contains(hdr, "Location") || strings.Contains(hdr, "Content-Type") || !strings.Contains(hdr, headerNotStored) {
		t.Fatalf("response_headers: %s", hdr)
	}
	var leaked bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM core.idempotency_keys WHERE caller_key = $1
		AND (position('wk_COR12_SECRET' in coalesce(convert_from(response_body, 'UTF8'), '')) > 0
		  OR position('wk_COR12_SECRET' in coalesce(response_headers::text, '')) > 0))`, caller).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked {
		t.Fatal("secret stored in core.idempotency_keys")
	}
	if w := cor12Do(h, "/api/v1/me/api-tokens", key, true); w.Code != http.StatusUnprocessableEntity || calls != 1 {
		t.Fatalf("retry: %d %s (calls=%d)", w.Code, w.Body, calls)
	}
}

// COR-12: a NoReplayStore 2xx larger than MaxResponse is streamed and still recorded as not stored (422 on retry);
// 401, 403 and 429 keep nothing, so the retry runs again.
func TestCOR12_NoReplayStoreOversizeAndCallerDecisions(t *testing.T) {
	store := NewMemoryStore()
	calls := 0
	big := strings.Repeat("s", 64)
	h := Middleware(store, Options{CallerFn: testCaller, MaxResponse: 16})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(big))
	}))
	key := uuid.NewString()
	if w := cor12Do(h, "/api/v1/plugin-x/credentials", key, true); w.Code != http.StatusCreated || w.Body.String() != big {
		t.Fatalf("oversize first: %d %q", w.Code, w.Body)
	}
	rec := store.recs[memKey("test:caller", key)]
	if rec == nil || len(rec.ResponseBody) != 0 || rec.ResponseHeaders.Get(headerNotStored) == "" || rec.ResponseHeaders.Get(headerBodyOmitted) != "" {
		t.Fatalf("oversize record: %+v", rec)
	}
	if w := cor12Do(h, "/api/v1/plugin-x/credentials", key, true); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), "not stored for replay") || calls != 1 {
		t.Fatalf("oversize retry: %d %s (calls=%d)", w.Code, w.Body, calls)
	}

	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests} {
		store := NewMemoryStore()
		calls := 0
		h := Middleware(store, Options{CallerFn: testCaller})(cor12Handler(&calls, status, nil))
		key := uuid.NewString()
		for range 2 {
			if w := cor12Do(h, "/api/v1/plugin-x/credentials", key, true); w.Code != status {
				t.Fatalf("%d: got %d", status, w.Code)
			}
		}
		if calls != 2 || len(store.recs) != 0 {
			t.Fatalf("%d: calls=%d records=%d", status, calls, len(store.recs))
		}
	}
}

// COR-12 review: the markers belong to the middleware. A handler that sets them on a default route neither turns its
// replay into a 422 nor gets them stored; the stored response still replays.
func TestCOR12_HandlerCannotSetMarkers(t *testing.T) {
	for _, marker := range []string{headerNotStored, headerBodyOmitted} {
		store := NewMemoryStore()
		calls := 0
		h := Middleware(store, Options{CallerFn: testCaller})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.Header().Set(marker, "1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"1"}`))
		}))
		key := uuid.NewString()
		cor12Do(h, "/api/v1/resources", key, false)
		rec := store.recs[memKey("test:caller", key)]
		if rec == nil || rec.ResponseHeaders.Get(marker) != "" || string(rec.ResponseBody) != `{"id":"1"}` {
			t.Fatalf("%s: stored %+v", marker, rec)
		}
		w := cor12Do(h, "/api/v1/resources", key, false)
		if w.Code != http.StatusCreated || w.Header().Get(HeaderReplay) != "true" || w.Body.String() != `{"id":"1"}` || calls != 1 {
			t.Fatalf("%s: replay %d %v %s (calls=%d)", marker, w.Code, w.Header(), w.Body, calls)
		}
	}
}
