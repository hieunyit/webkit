package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// API-LOCATION: every 201 that starts a session (login, password reset, invitation acceptance) carries Location.
func TestAPI_SessionCreatedHasLocation(t *testing.T) {
	f := newFixture(t)
	f.user(t, "loc@x.vn", "active")
	raw, sess, err := f.s.Login(f.ctx, "loc@x.vn", goodPW, ReqMeta{IP: "198.51.100.9"})
	if err != nil {
		t.Fatal(err)
	}
	m := &Module{svc: f.s}
	w := httptest.NewRecorder()
	m.startSession(w, httptest.NewRequest("POST", "/api/v1/auth/sessions", nil), http.StatusCreated, raw, sess)
	if w.Code != http.StatusCreated || w.Header().Get("Location") != "/api/v1/auth/sessions/current" {
		t.Fatalf("201 without Location: %d %v", w.Code, w.Header())
	}
	w = httptest.NewRecorder()
	m.startSession(w, httptest.NewRequest("POST", "/x", nil), http.StatusOK, raw, sess)
	if w.Header().Get("Location") != "" {
		t.Fatal("200 must not carry Location")
	}
}
