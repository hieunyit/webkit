package webkit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

type tm struct {
	module.Base
	name  string
	perms []string
	setup func(r module.Router)
}

func (t tm) Name() string { return t.name }
func (t tm) Permissions() []module.Permission {
	var o []module.Permission
	for _, p := range t.perms {
		o = append(o, module.Permission{Code: p})
	}
	return o
}
func (t tm) Routes(r module.Router) { t.setup(r) }

type allow struct{ deny string }

func (a allow) Check(_ context.Context, p string, _ *module.ScopeRef) error {
	if p == a.deny {
		return &module.PermissionError{Permission: p}
	}
	return nil
}
func (allow) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

var _ = pgx.ErrNoRows

func build(t *testing.T, mods ...module.Module) (*App, error) {
	a := New(&config.Config{}).Use(mods...)
	return a, a.Build(context.Background())
}

func TestStartupChecks(t *testing.T) {
	ok := func(r module.Router) { r.GET("/a", func(http.ResponseWriter, *http.Request) {}, module.Public()) }
	cases := map[string][]module.Module{
		"missing guard": {tm{name: "m1", setup: func(r module.Router) { r.GET("/a", func(http.ResponseWriter, *http.Request) {}) }}},
		"dup perm":      {tm{name: "m1", perms: []string{"x:r"}, setup: ok}, tm{name: "m2", perms: []string{"x:r"}, setup: func(module.Router) {}}},
		"dup route":     {tm{name: "m1", setup: ok}, tm{name: "m2", setup: ok}},
		"bad name":      {tm{name: "Bad", setup: ok}},
	}
	for n, mods := range cases {
		if _, err := build(t, mods...); err == nil {
			t.Errorf("%s: expected error", n)
		}
	}
}

func TestGuardEnforced(t *testing.T) {
	m := tm{name: "m1", setup: func(r module.Router) {
		r.GET("/open", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }, module.Public())
		r.GET("/x/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }, module.Require("x:read"))
		r.Group("/g").GET("/y", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }, module.Require("x:write"))
	}}
	a := New(&config.Config{}).Use(m).SetDeps(func(d *module.Deps) { d.Authz = allow{deny: "x:write"} })
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	do := func(path string, actor bool) int {
		r := httptest.NewRequest("GET", path, nil)
		if actor {
			r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user"}))
		}
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, r)
		return w.Code
	}
	for path, want := range map[string]int{"/api/v1/open": 204, "/api/v1/x/1": 204, "/api/v1/g/y": 403} {
		if got := do(path, true); got != want {
			t.Errorf("%s: %d want %d", path, got, want)
		}
	}
	if got := do("/api/v1/x/1", false); got != 401 {
		t.Errorf("anon: %d", got)
	}
	_ = strings.TrimSpace
}
