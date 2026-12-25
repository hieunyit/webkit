package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// G6b item 7: a wrong token (e.g. "Bearer undefined" from a client without a token) must be a fast 401: no throttle,
// rate-limit wait or lock is on the token path.
func TestG6b_GarbageBearerFast401(t *testing.T) {
	f := newFixture(t) // DB-backed, so well-formed garbage tokens really do a lookup
	h := f.s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	// the guard (not the middleware) answers 401 for anonymous requests; here a bad token is rejected by the middleware itself
	tokens := []string{"undefined", "null", "", "wk_" + strings.Repeat("z", 32), "wk_" + strings.Repeat("0", 5), strings.Repeat("x", 5000)}
	var wg sync.WaitGroup
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tok := tokens[i%len(tokens)]
			r := httptest.NewRequest("GET", "/api/v1/users", nil)
			r.Header.Set("Authorization", "Bearer "+tok)
			w := httptest.NewRecorder()
			t0 := time.Now()
			h.ServeHTTP(w, r)
			// the shortest throttle delay is 1 s; a tighter limit only measures how busy the machine is (60 in parallel, -race)
			if d := time.Since(t0); d > 500*time.Millisecond {
				t.Errorf("token %.12q took %v", tok, d)
			}
			if tok != "" && w.Code != 401 {
				t.Errorf("token %.12q: status %d, want 401", tok, w.Code)
			}
		}(i)
	}
	wg.Wait()
}
