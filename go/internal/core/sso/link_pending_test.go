package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/auth"
)

// A pending link that cannot be read completely links nothing.
func TestConfirmLinkRefusesUnreadablePendingLink(t *testing.T) {
	m, s, ik, pool, h := setup(t, nil)
	ctx := context.Background()
	uid := addUser(t, pool, "ann@corp.vn", true)
	f := &flow{h: h, idp: ik}
	f.start(t, "/")
	ik.set("cid", f.nonce, "sub-ann", "ann@corp.vn", true, nil)
	var sc *http.Cookie
	for _, c := range f.callback(f.state, "").Result().Cookies() {
		if c.Name == "__Host-session" {
			sc = c
		}
	}
	if sc == nil {
		t.Fatal("no pending session")
	}
	if _, err := pool.Exec(ctx, `UPDATE core.sessions SET pending=jsonb_set(pending,'{link,email}','5') WHERE user_id=$1`, uid); err != nil {
		t.Fatal(err)
	}
	sess, err := s.LookupSession(ctx, sc.Value, false)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"password":"correct horse battery staple"}`))
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	m.confirmLink(rec, r.WithContext(auth.WithSession(r.Context(), sess)))
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM core.identities WHERE user_id=$1`, uid).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if rec.Code == 200 || n != 0 || !strings.Contains(rec.Body.String(), "invalid_state_transition") {
		t.Fatalf("unreadable link: status=%d identities=%d body=%s", rec.Code, n, rec.Body.String())
	}
}
