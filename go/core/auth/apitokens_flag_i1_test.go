package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// AUTH-15: features.api_tokens=false rejects every already-issued Bearer token (401).
func TestAUTH15_FlagOffRejectsIssuedTokens(t *testing.T) {
	f := newFixture(t)
	uid := f.user(t, "flag@x.vn", "active")
	raw, _, err := f.s.IssueToken(f.ctx, f.pool, IssueTokenParams{OwnerType: OwnerUser, OwnerID: uid, Name: "ci", ExpiresAt: f.s.now().Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	h := f.s.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	call := func() int {
		r := httptest.NewRequest("GET", "/api/v1/things", nil).WithContext(context.Background())
		r.Header.Set("Authorization", "Bearer "+raw)
		return serve(h, r)
	}
	if c := call(); c != 200 {
		t.Fatalf("flag on: %d", c)
	}
	f.s.Cfg.APITokens = false
	if c := call(); c != 401 {
		t.Fatalf("flag off must give 401, got %d", c)
	}
	f.s.Cfg.APITokens = true
	if c := call(); c != 200 {
		t.Fatalf("flag back on: %d", c)
	}
}
