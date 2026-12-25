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

// O1 C: the fingerprint covers the raw query: the same key with ?dry_run=true is not a replay of the real call.
func TestO_C_FingerprintIncludesQuery(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	var calls atomic.Int32
	h := Middleware(NewMemoryStore(), Options{Now: func() time.Time { return now }, CallerFn: testCaller})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		httpx.JSON(w, 200, map[string]string{"q": r.URL.RawQuery})
	}))
	key := uuid.New().String()
	send := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", target, strings.NewReader(`{}`))
		r.Header.Set(HeaderKey, key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := send("/api/v1/things/1:archive?dry_run=true"); w.Code != 200 || calls.Load() != 1 {
		t.Fatalf("first: %d", w.Code)
	}
	if w := send("/api/v1/things/1:archive?dry_run=true"); w.Header().Get(HeaderReplay) != "true" || calls.Load() != 1 {
		t.Fatalf("same query must replay: %d %q", w.Code, w.Header().Get(HeaderReplay))
	}
	if w := send("/api/v1/things/1:archive"); w.Code != 422 || calls.Load() != 1 {
		t.Fatalf("other query must be idempotency_key_reused: %d %s", w.Code, w.Body.String())
	}
	if Fingerprint("c", "POST", "/p", nil) == nil {
		t.Fatal("fingerprint")
	}
}
