package idempotency

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/httpx"
)

// TestP_5_ReauthRetryIsNotReplayed: a 403 reauth_required (or any 401/403/429) is a decision about the caller at that
// moment, not the outcome of the operation. The web client retries it with the same Idempotency-Key right after the
// user re-authenticated; the retry must run the handler, not replay the stored 403 (found by the P5 real e2e: every
// elevated plugin :enable/:disable failed once). A 499 (the client closed the request) is not an outcome either.
func TestP_5_ReauthRetryIsNotReplayed(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, statusClientClosedRequest} {
		var calls atomic.Int32
		h := Middleware(NewMemoryStore(), Options{Now: func() time.Time { return now }, CallerFn: testCaller})(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					w.WriteHeader(status)
					return
				}
				httpx.JSON(w, http.StatusOK, map[string]any{"ok": true})
			}))
		key := uuid.NewString()
		do := func() *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", "/api/v1/plugins/x:disable", strings.NewReader(`{}`))
			r.Header.Set(HeaderKey, key)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		if w := do(); w.Code != status {
			t.Fatalf("%d: first %d", status, w.Code)
		}
		if w := do(); w.Code != http.StatusOK || w.Header().Get(HeaderReplay) != "" || calls.Load() != 2 {
			t.Fatalf("%d: retry must execute, got %d replay=%q calls=%d", status, w.Code, w.Header().Get(HeaderReplay), calls.Load())
		}
		if w := do(); w.Code != http.StatusOK || w.Header().Get(HeaderReplay) != "true" || calls.Load() != 2 {
			t.Fatalf("%d: the successful outcome is replayed: %d calls=%d", status, w.Code, calls.Load())
		}
	}
}
