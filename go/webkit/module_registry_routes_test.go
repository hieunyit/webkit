package webkit

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// ---- service registry (X1) ----

type Greeter interface{ Hello() string }

type greeter struct{}

func (greeter) Hello() string { return "hi" }

type svcMod struct {
	module.Base
	name     string
	provides []module.ServiceDef
	requires []string
	init     func(d module.Deps) error
}

func (m svcMod) Name() string                  { return m.name }
func (m svcMod) Provides() []module.ServiceDef { return m.provides }
func (m svcMod) Requires() []string            { return m.requires }
func (m svcMod) Init(_ context.Context, d module.Deps) error {
	if m.init != nil {
		return m.init(d)
	}
	return nil
}

func TestL_X1_ServiceRegistry(t *testing.T) {
	var g *greeter
	var initErr error
	var deps module.Deps
	provider := svcMod{name: "hello", provides: []module.ServiceDef{
		module.ProvideService[Greeter]("hello.greeter", func() Greeter { return *g }),
	}, init: func(module.Deps) error { g = &greeter{}; return nil }}
	consumer := svcMod{name: "client", requires: []string{"hello.greeter"}, init: func(d module.Deps) error {
		_, initErr = module.GetService[Greeter](d.Services, "hello.greeter")
		deps = d
		return nil
	}}
	// consumer registered first: resolution happens after every Init, so order does not matter
	if _, err := build(t, consumer, provider); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(initErr, module.ErrServicesNotReady) {
		t.Fatalf("lookup during Init: %v", initErr)
	}
	if got := module.MustService[Greeter](deps.Services, "hello.greeter").Hello(); got != "hi" {
		t.Fatal(got)
	}
	if _, err := module.GetService[Greeter](deps.Services, "nope"); !errors.Is(err, module.ErrServiceNotFound) {
		t.Fatal(err)
	}
	if _, err := module.GetService[io.Reader](deps.Services, "hello.greeter"); err == nil || !strings.Contains(err.Error(), "not io.Reader") {
		t.Fatalf("type mismatch: %v", err)
	}

	cases := map[string]struct {
		mods []module.Module
		want string
	}{
		"missing": {[]module.Module{svcMod{name: "client", requires: []string{"x.y"}}}, `module "client" requires service "x.y"`},
		"dup": {[]module.Module{
			svcMod{name: "a1", provides: []module.ServiceDef{module.ProvideService("s", func() int { return 1 })}},
			svcMod{name: "a2", provides: []module.ServiceDef{module.ProvideService("s", func() int { return 2 })}},
		}, `duplicate service "s" in modules "a1" and "a2"`},
		"cycle": {[]module.Module{
			svcMod{name: "aa", requires: []string{"b.s"}, provides: []module.ServiceDef{module.ProvideService("a.s", func() int { return 1 })}},
			svcMod{name: "bb", requires: []string{"c.s"}, provides: []module.ServiceDef{module.ProvideService("b.s", func() int { return 1 })}},
			svcMod{name: "cc", requires: []string{"a.s"}, provides: []module.ServiceDef{module.ProvideService("c.s", func() int { return 1 })}},
		}, "cycle between modules: aa -> bb -> cc -> aa"},
		"nil impl": {[]module.Module{svcMod{name: "nn", provides: []module.ServiceDef{
			module.ProvideService[Greeter]("n.g", func() Greeter { return nil })}}}, `service "n.g" resolved to nil`},
	}
	for n, c := range cases {
		_, err := build(t, c.mods...)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", n, err, c.want)
		}
	}
}

// ---- Deps.Pages (D1) ----

func TestL_D1_DepsPages(t *testing.T) {
	var pages module.PageCodec
	m := svcMod{name: "pg", init: func(d module.Deps) error { pages = d.Pages; return nil }}
	if _, err := build(t, m); err != nil {
		t.Fatal(err)
	}
	k := "x"
	tok := pages.EncodeCursor("f", []*string{&k})
	if got, err := pages.DecodeCursor(tok, "f", 1); err != nil || *got[0] != "x" {
		t.Fatal(got, err)
	}
	if _, err := pages.DecodeCursor(tok, "other", 1); err == nil {
		t.Fatal("filter mismatch accepted")
	}
}

// ---- route options (X3) ----

func serveL1(t *testing.T, a *App, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: uuid.New()}))
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, r)
	return w
}

func TestL_X3_RouteTimeoutStreamingMiddleware(t *testing.T) {
	deadline := map[string]time.Duration{}
	rec := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if d, ok := r.Context().Deadline(); ok {
				deadline[name] = time.Until(d)
			} else {
				deadline[name] = -1
			}
			w.WriteHeader(204)
		}
	}
	var order []string
	mw := func(tag string) func(http.Handler) http.Handler {
		return func(h http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { order = append(order, tag); h.ServeHTTP(w, r) })
		}
	}
	m := tm{name: "rt", setup: func(r module.Router) {
		r.GET("/def", rec("def"), module.Require("x:read"))
		r.GET("/long", rec("long"), module.Require("x:read"), module.WithTimeout(5*time.Minute))
		r.GET("/sse", rec("sse"), module.Require("x:read"), module.Streaming())
		r.GET("/mw", rec("mw"), module.Require("x:read"), module.WithMiddleware(mw("a"), mw("b")))
		r.GET("/denied", rec("denied"), module.Require("x:write"), module.WithMiddleware(mw("never")))
	}}
	a := New(&config.Config{}).Use(m).SetDeps(func(d *module.Deps) { d.Authz = allow{deny: "x:write"} })
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"def", "long", "sse", "mw", "denied"} {
		w := serveL1(t, a, "GET", "/api/v1/"+p, "")
		if p == "sse" && w.Header().Get("X-Accel-Buffering") != "no" {
			t.Error("streaming route must disable proxy buffering")
		}
		if p == "denied" && w.Code != 403 {
			t.Errorf("denied: %d", w.Code)
		}
	}
	if d := deadline["def"]; d <= 25*time.Second || d > 30*time.Second {
		t.Errorf("default deadline %v", d)
	}
	if d := deadline["long"]; d <= 4*time.Minute {
		t.Errorf("WithTimeout deadline %v", d)
	}
	if deadline["sse"] != -1 {
		t.Errorf("Streaming route has a deadline: %v", deadline["sse"])
	}
	if strings.Join(order, ",") != "a,b" {
		t.Errorf("middleware order %v (denied route must not reach its middleware)", order)
	}
	for n, opts := range map[string][]module.RouteOption{
		"streaming+timeout": {module.Require("x"), module.Streaming(), module.WithTimeout(time.Second)},
		"negative timeout":  {module.Require("x"), module.WithTimeout(-time.Second)},
		"scoped+body":       {module.Require("x"), module.Scoped(func(*http.Request) (*module.ScopeRef, error) { return nil, nil }), module.ScopeFromBody("s", "m", "k")},
	} {
		bad := tm{name: "bad", setup: func(r module.Router) { r.GET("/x", rec("x"), opts...) }}
		if _, err := build(t, bad); err == nil {
			t.Errorf("%s: expected startup error", n)
		}
	}
}

// The global chain no longer carries the 30s Timeout: preAuthChain drops StandardPreAuth's last element, which
// must be that Timeout (guards against a reorder of StandardPreAuth).
func TestL_X3_PreAuthChainDropsTimeout(t *testing.T) {
	opts := middleware.StandardPreAuthOptions{RequestTimeout: time.Minute}
	full, ours := middleware.StandardPreAuth(opts), preAuthChain(opts)
	if len(ours) != len(full)-1 {
		t.Fatal(len(ours), len(full))
	}
	var has bool
	full[len(full)-1](http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, has = r.Context().Deadline()
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if !has {
		t.Fatal("last StandardPreAuth middleware is not the Timeout")
	}
}

// ---- ScopeFromBody (X6) ----

type scopeAuthz struct{ got **module.ScopeRef }

func (a scopeAuthz) Check(_ context.Context, _ string, s *module.ScopeRef) error {
	*a.got = s
	return nil
}
func (scopeAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

func TestL_X6_ScopeFromBody(t *testing.T) {
	var got *module.ScopeRef
	var body string
	m := tm{name: "sb", setup: func(r module.Router) {
		r.POST("/things", func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			w.WriteHeader(201)
		}, module.Require("x:write"), module.ScopeFromBody("scope_id", "inv", "customer"))
	}}
	a := New(&config.Config{}).Use(m).SetDeps(func(d *module.Deps) { d.Authz = scopeAuthz{&got} })
	if err := a.Build(context.Background()); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	in := `{"name":"a","scope_id":"` + id.String() + `"}`
	if w := serveL1(t, a, "POST", "/api/v1/things", in); w.Code != 201 || body != in {
		t.Fatalf("%d body=%q", w.Code, body)
	}
	if got == nil || got.ID != id || got.Module != "inv" || got.Kind != "customer" {
		t.Fatalf("scope %+v", got)
	}
	for _, in := range []string{`{"name":"a"}`, `{"scope_id":null}`, `not json`} {
		got = &module.ScopeRef{}
		if w := serveL1(t, a, "POST", "/api/v1/things", in); w.Code != 201 || got != nil || body != in {
			t.Errorf("%s: %d scope=%v body=%q", in, w.Code, got, body)
		}
	}
	if w := serveL1(t, a, "POST", "/api/v1/things", `{"scope_id":"nope"}`); w.Code != 422 {
		t.Errorf("bad uuid: %d", w.Code)
	}
	if w := serveL1(t, a, "POST", "/api/v1/things", `{"x":"`+strings.Repeat("a", maxScopeBody)+`"}`); w.Code != 413 {
		t.Errorf("oversized body: %d", w.Code)
	}
}

// ---- duplicate routes (D9) ----

func TestL_D9_DuplicateRouteNamesBothModules(t *testing.T) {
	r1 := tm{name: "first", setup: func(r module.Router) {
		r.GET("/items/{item_id}", func(http.ResponseWriter, *http.Request) {}, module.Public())
	}}
	r2 := tm{name: "second", setup: func(r module.Router) {
		r.GET("/items/{id}", func(http.ResponseWriter, *http.Request) {}, module.Public())
	}}
	_, err := build(t, r1, r2)
	if err == nil || !strings.Contains(err.Error(), `"first" and "second"`) || !strings.Contains(err.Error(), "GET /api/v1/items/{}") {
		t.Fatalf("got %v", err)
	}
	r3 := tm{name: "third", setup: func(r module.Router) {
		r.POST("/items/{id}", func(http.ResponseWriter, *http.Request) {}, module.Public())
	}}
	if _, err := build(t, r1, r3); err != nil {
		t.Fatalf("different method is not a duplicate: %v", err)
	}
}
