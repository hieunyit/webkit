package idempotency

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSECREV_M1_SecretResponsesNotStored(t *testing.T) {
	for _, path := range []string{"/api/v1/me/api-tokens", "/api/v1/me/mfa-factors", "/api/v1/me/recovery-codes:regenerate",
		"/api/v1/service-accounts/x/tokens", "/api/v1/scim-tokens"} {
		store := NewMemoryStore()
		calls := 0
		h := Middleware(store, Options{CallerFn: testCaller})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"token":"wk_SECRET"}`))
		}))
		key := uuid.New().String()
		for i := 0; i < 2; i++ {
			r := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
			r.Header.Set(HeaderKey, key)
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		if calls != 2 {
			t.Fatalf("%s: response was replayed from storage (calls=%d)", path, calls)
		}
		for _, rec := range store.recs {
			if strings.Contains(string(rec.ResponseBody), "wk_SECRET") {
				t.Fatalf("%s: secret stored in idempotency record", path)
			}
		}
	}
	// W4: a bare Cache-Control no-store (the API default) must NOT disable idempotency on non-secret routes.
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
	_ = context.Background()
}
