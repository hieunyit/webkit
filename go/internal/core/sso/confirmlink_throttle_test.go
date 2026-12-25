package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/internal/core/auth"
)

// EXT4 #4a: confirmLink records a wrong password in the (email, IP) acct_ip throttle like Login, and a successful
// link clears both that throttle and the per-user MFA throttle even when the user has no factor.
func TestN6_4a_ConfirmLinkThrottleBookkeeping(t *testing.T) {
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
	call := func(pw string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"password":"`+pw+`"}`))
		r.Header.Set("Content-Type", "application/json")
		sess, err := s.LookupSession(ctx, sc.Value, false)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		m.confirmLink(rec, r.WithContext(auth.WithSession(r.Context(), sess)))
		return rec
	}
	count := func(scope string) (n int) {
		pool.QueryRow(ctx, `SELECT count(*) FROM core.auth_throttle WHERE scope=$1`, scope).Scan(&n)
		return n
	}
	if rec := call("wrong-wrong-wrong"); rec.Code != 401 {
		t.Fatalf("wrong: %d %s", rec.Code, rec.Body.String())
	}
	if count("acct_ip") != 1 || count("mfa_user") != 1 {
		t.Fatalf("after failure: acct_ip=%d mfa_user=%d", count("acct_ip"), count("mfa_user"))
	}
	if rec := call("correct horse battery staple"); rec.Code != 200 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body.String())
	}
	if count("acct_ip") != 0 || count("mfa_user") != 0 {
		t.Fatalf("after success (user %s has no factor): acct_ip=%d mfa_user=%d", uid, count("acct_ip"), count("mfa_user"))
	}
	// The key is the one Login uses for this account and IP.
	if key, err := s.AcctIPKey(ctx, uid, auth.ReqMeta{IP: "192.0.2.1"}); err != nil || key == "" {
		t.Fatal(err)
	}
}
