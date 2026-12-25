package idempotency

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
)

// TestAPI4_02_PreconditionFailureIsNotReplayed: 412 and 428 say the request was not applied because of its If-Match,
// which is not part of the fingerprint. A retry with the same key and a corrected If-Match must run the handler.
func TestAPI4_02_PreconditionFailureIsNotReplayed(t *testing.T) {
	for _, status := range []int{http.StatusPreconditionFailed, http.StatusPreconditionRequired} {
		var calls atomic.Int32
		h := Middleware(NewMemoryStore(), Options{CallerFn: testCaller})(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Header.Get("If-Match") != `"v2"` {
					w.WriteHeader(status)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
		key := uuid.NewString()
		do := func(ifMatch string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("PATCH", "/api/v1/things/1", strings.NewReader(`{}`))
			r.Header.Set(HeaderKey, key)
			r.Header.Set("If-Match", ifMatch)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		if w := do(`"v1"`); w.Code != status {
			t.Fatalf("%d: first %d", status, w.Code)
		}
		if w := do(`"v2"`); w.Code != http.StatusOK || w.Header().Get(HeaderReplay) != "" || calls.Load() != 2 {
			t.Fatalf("%d: retry must execute, got %d replay=%q calls=%d", status, w.Code, w.Header().Get(HeaderReplay), calls.Load())
		}
	}
}

// A 415 refusal is about the Content-Type, which is not part of the fingerprint: a retry with the same key and body
// under the right media type must run the handler.
func TestUnsupportedMediaTypeIsNotReplayed(t *testing.T) {
	var calls atomic.Int32
	h := Middleware(NewMemoryStore(), Options{CallerFn: testCaller})(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.Header.Get("Content-Type") != "application/merge-patch+json" {
				w.WriteHeader(http.StatusUnsupportedMediaType)
				return
			}
			w.WriteHeader(http.StatusOK)
		}))
	key := uuid.NewString()
	do := func(contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PATCH", "/api/v1/things/1", strings.NewReader(`{}`))
		r.Header.Set(HeaderKey, key)
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("application/json"); w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("first %d", w.Code)
	}
	if w := do("application/merge-patch+json"); w.Code != http.StatusOK || w.Header().Get(HeaderReplay) != "" || calls.Load() != 2 {
		t.Fatalf("retry must execute, got %d replay=%q calls=%d", w.Code, w.Header().Get(HeaderReplay), calls.Load())
	}
}
