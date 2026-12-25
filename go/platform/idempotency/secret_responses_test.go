package idempotency

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestARC4_04_PathDoesNotDisableReplay: only module.NoReplayStore keeps a response out of the store (the core secret
// routes set it, checked by testkit). A path that merely ends like one of them keeps the normal replay guarantee, so a
// retry does not run the handler a second time.
func TestARC4_04_PathDoesNotDisableReplay(t *testing.T) {
	for _, path := range []string{"/api/v1/parser/tokens", "/api/v1/x/api-tokens", "/api/v1/x/scim-tokens",
		"/api/v1/x/mfa-factors", "/api/v1/x/recovery-codes:regenerate"} {
		calls := 0
		h := Middleware(NewMemoryStore(), Options{CallerFn: testCaller})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			w.WriteHeader(201)
		}))
		key := uuid.New().String()
		var w *httptest.ResponseRecorder
		for range 2 {
			r := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
			r.Header.Set(HeaderKey, key)
			w = httptest.NewRecorder()
			h.ServeHTTP(w, r)
		}
		if calls != 1 || w.Code != 201 || w.Header().Get(HeaderReplay) != "true" {
			t.Fatalf("%s: calls=%d status=%d replay=%q, want one run and a replay", path, calls, w.Code, w.Header().Get(HeaderReplay))
		}
	}
}

// W4: a bare Cache-Control no-store (the API default) must not disable idempotency.
func TestW4_NoStoreHeaderKeepsReplay(t *testing.T) {
	store := NewMemoryStore()
	h := Middleware(store, Options{CallerFn: testCaller})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"s":"x"}`))
	}))
	r := httptest.NewRequest("POST", "/api/v1/other", strings.NewReader(`{}`))
	r.Header.Set(HeaderKey, uuid.New().String())
	h.ServeHTTP(httptest.NewRecorder(), r)
	if len(store.recs) != 1 {
		t.Fatalf("non-secret no-store response must be stored for replay: %d", len(store.recs))
	}
}
