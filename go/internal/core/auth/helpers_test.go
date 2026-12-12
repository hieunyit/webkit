package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
)

func httpHandler(f func(ctx context.Context)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { f(r.Context()); w.WriteHeader(200) })
}

func newReq(method, path, session string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.AddCookie(&http.Cookie{Name: "__Host-session", Value: session})
	return r
}

func serve(h http.Handler, r *http.Request) int {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}
