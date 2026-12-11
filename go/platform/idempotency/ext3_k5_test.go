package idempotency

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
)

func testCaller(*http.Request) string { return "test:caller" }

// EXT3: /auth/* responses (TOTP secret of :enrollMfa, recovery codes of :confirmMfa) and anonymous callers are never
// stored in core.idempotency_keys nor replayed; an authenticated non-auth route still is (W4).
func TestEXT3_IdempotencySkipsAuthAndAnonymous(t *testing.T) {
	actor := module.Actor{SubjectType: "user", ID: uuid.New()}
	cases := []struct {
		path      string
		withActor bool
		stored    bool
	}{
		{"/api/v1/auth/sessions/current:enrollMfa", true, false},
		{"/api/v1/auth/sessions/current:confirmMfa", true, false},
		{"/api/v1/auth/sessions", false, false},
		{"/api/v1/auth/password:reset", false, false},
		{"/api/v1/items", false, false},
		{"/api/v1/imports", true, true},
	}
	for _, c := range cases {
		store := NewMemoryStore()
		calls := 0
		h := Middleware(store)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.WriteHeader(201)
			_, _ = w.Write([]byte(`{"secret":"JBSWY3DPEHPK3PXP","recovery_codes":["a-b"]}`))
		}))
		key := uuid.New().String()
		for i := 0; i < 2; i++ {
			r := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(`{}`))
			r.Header.Set(HeaderKey, key)
			if c.withActor {
				r = r.WithContext(module.WithActor(r.Context(), actor))
			}
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		if got := len(store.recs) == 1; got != c.stored {
			t.Errorf("%s actor=%v: stored=%v want %v", c.path, c.withActor, got, c.stored)
		}
		if want := map[bool]int{true: 1, false: 2}[c.stored]; calls != want {
			t.Errorf("%s actor=%v: calls=%d want %d", c.path, c.withActor, calls, want)
		}
	}
}
