package webkit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// L4: MergePatch answers 415 and RequireIfMatch 428, in that order, after the permission check (403 first) and
// before WithMiddleware; a request passing both reaches the handler.
func TestL4_RouteMergePatchAndRequireIfMatch(t *testing.T) {
	var reached []string
	mw := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached = append(reached, "mw"); h.ServeHTTP(w, r) })
	}
	ok := func(w http.ResponseWriter, r *http.Request) { reached = append(reached, "h"); w.WriteHeader(204) }
	m := tm{name: "pre", setup: func(r module.Router) {
		r.PATCH("/items/{id}", ok, module.Require("x:read"), module.MergePatch(), module.RequireIfMatch(), module.WithMiddleware(mw))
		r.POST("/items/{id}:archive", ok, module.Require("x:read"), module.RequireIfMatch())
		r.PATCH("/locked/{id}", ok, module.Require("x:write"), module.MergePatch(), module.RequireIfMatch())
	}}
	a := New(&config.Config{}).Use(m).SetDeps(func(d *module.Deps) { d.Authz = allow{deny: "x:write"} })
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	do := func(method, path, ct, ifMatch string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		if ifMatch != "" {
			r.Header.Set("If-Match", ifMatch)
		}
		r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w.Code
	}
	const mp = "application/merge-patch+json"
	for _, c := range []struct {
		method, path, ct, ifMatch string
		want                      int
	}{
		{"PATCH", "/api/v1/locked/1", "application/json", "", 403},    // permission before preconditions
		{"PATCH", "/api/v1/items/1", "application/json", "", 415},     // 415 before 428
		{"PATCH", "/api/v1/items/1", "application/json", `"1"`, 415},  // plain JSON refused
		{"PATCH", "/api/v1/items/1", mp + "; charset=utf-8", "", 428}, // parameters allowed
		{"PATCH", "/api/v1/items/1", mp, `"1"`, 204},
		{"POST", "/api/v1/items/1:archive", "application/json", "", 428},
		{"POST", "/api/v1/items/1:archive", "application/json", " ", 428},
		{"POST", "/api/v1/items/1:archive", "application/json", `"3"`, 204},
	} {
		reached = nil
		if got := do(c.method, c.path, c.ct, c.ifMatch); got != c.want {
			t.Errorf("%s %s ct=%q if-match=%q: %d want %d", c.method, c.path, c.ct, c.ifMatch, got, c.want)
		}
		if c.want != 204 && len(reached) > 0 {
			t.Errorf("%s %s: rejected request reached %v", c.method, c.path, reached)
		}
	}
	reached = nil
	if do("PATCH", "/api/v1/items/1", mp, `"1"`); strings.Join(reached, ",") != "mw,h" {
		t.Errorf("WithMiddleware must run after the preconditions: %v", reached)
	}
}
