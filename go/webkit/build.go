package webkit

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/httpx"
)

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}$`)
var paramRe = regexp.MustCompile(`\{[^}/]*\}`)

// Build validates every component (names, duplicates, route guards), runs Provide/SetRegistry/Init and
// builds the HTTP handler. It needs no DB unless components use it, so it is usable in tests (see SetDeps).
func (a *App) Build(ctx context.Context) error {
	if err := a.collect(); err != nil {
		return err
	}
	for _, c := range a.comps {
		if p, ok := c.mod.(module.ServiceProvider); ok {
			if err := p.Provide(&a.deps); err != nil {
				return fmt.Errorf("%s: provide: %w", c.mod.Name(), err)
			}
		}
	}
	for _, c := range a.comps {
		if r, ok := c.mod.(module.RegistryAware); ok {
			if err := r.SetRegistry(a.reg); err != nil {
				return fmt.Errorf("%s: registry: %w", c.mod.Name(), err)
			}
		}
	}
	for _, c := range a.comps {
		d := a.deps
		d.Config = a.cfg.Section(c.mod.Name())
		d.Log = a.log.With("module", c.mod.Name())
		if d.Clock == nil {
			d.Clock = module.ClockFunc(time.Now)
		}
		if err := c.mod.Init(ctx, d); err != nil {
			return fmt.Errorf("%s: init: %w", c.mod.Name(), err)
		}
	}
	a.h = a.handler()
	return nil
}

func (a *App) collect() error {
	seen := map[string]string{} // kind:key -> module
	dup := func(kind, key, mod string) error {
		k := kind + ":" + key
		if o, ok := seen[k]; ok {
			return fmt.Errorf("duplicate %s %q in modules %q and %q", kind, key, o, mod)
		}
		seen[k] = mod
		return nil
	}
	a.reg = module.Registry{}
	a.routers = nil
	for _, c := range a.comps {
		m, n := c.mod, c.mod.Name()
		if !nameRe.MatchString(n) {
			return fmt.Errorf("invalid module name %q", n)
		}
		if err := dup("module", n, n); err != nil {
			return err
		}
		a.reg.Modules = append(a.reg.Modules, m)
		for _, p := range m.Permissions() {
			if err := dup("permission", p.Code, n); err != nil {
				return err
			}
			a.reg.Permissions = append(a.reg.Permissions, p)
		}
		for _, j := range m.Jobs() {
			if err := dup("job", j.Name, n); err != nil {
				return err
			}
			a.reg.Jobs = append(a.reg.Jobs, j)
		}
		for _, s := range m.Events() {
			if err := dup("subscription", s.Name, n); err != nil {
				return err
			}
			a.reg.Subscriptions = append(a.reg.Subscriptions, s)
		}
		for _, x := range m.AuditActions() {
			if err := dup("audit action", x.Code, n); err != nil {
				return err
			}
			a.reg.AuditActions = append(a.reg.AuditActions, x)
		}
		for _, s := range m.Settings() {
			if err := dup("setting", s.Key, n); err != nil {
				return err
			}
			a.reg.Settings = append(a.reg.Settings, s)
		}
		a.reg.Extensions = append(a.reg.Extensions, module.NamedExtensions{Module: n, Extensions: m.Extensions()})
		rc := &collector{app: a, module: n}
		m.Routes(rc)
		if rc.err != nil {
			return fmt.Errorf("%s: %w", n, rc.err)
		}
		for _, ri := range rc.infos {
			if err := dup("route", ri.Method+" "+paramRe.ReplaceAllString(ri.Path, "{}"), n); err != nil {
				return err
			}
			a.reg.Routes = append(a.reg.Routes, ri)
		}
		a.routers = append(a.routers, rc)
	}
	return nil
}

func (a *App) handler() http.Handler {
	root := chi.NewRouter()
	api := chi.NewRouter()
	httpx.SetRouterFallbacks(api) // D2: problem+json 404/405
	for _, mw := range a.mws {
		api.Use(mw)
	}
	for _, rc := range a.routers {
		for _, r := range rc.routes {
			api.Method(r.info.Method, strings.TrimPrefix(r.info.Path, "/api/v1"), r.h)
		}
	}
	for _, r := range a.root {
		root.Mount(r.pattern, r.h)
	}
	root.Mount("/api/v1", api)
	return root
}
