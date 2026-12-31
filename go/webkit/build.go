package webkit

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/hieunyit/webkit/go/internal/core/system"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/keys"
	"github.com/hieunyit/webkit/go/internal/platform/reqvalidate"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,30}$`)
var paramRe = regexp.MustCompile(`\{[^}/]*\}`)

// Build validates every component (names, duplicates, route guards), runs Provide/SetRegistry/Init and
// builds the HTTP handler. It needs no DB unless components use it, so it is usable in tests (see SetDeps).
func (a *App) Build(ctx context.Context) (err error) {
	defer func() {
		if err != nil {
			a.stopGoroutines(context.Background())
			a.life = nil
			if a.workspaces != nil {
				_ = a.workspaces.Close()
				a.workspaces = nil
				a.pm().SetWorkspaces(nil)
			}
			a.closePrivacy()
		}
	}()
	if a.cfg.Loaded() && a.cfg.Keys.PageToken != "" { // B7-P: one source for every page-token signer, before any module Init
		keys.SetPageToken(a.cfg.Keys.PageToken)
	}
	if err := a.collect(); err != nil {
		return err
	}
	if err := a.setupPlugins(); err != nil { // P1: manifests, capability check, gate for the core components
		return err
	}
	for _, c := range a.comps {
		if c.plugin { // R-02 L1: core-only hook, a plugin never gets the shared core Deps (failed in setupPlugins)
			continue
		}
		if p, ok := c.mod.(module.ServiceProvider); ok {
			if err := p.Provide(&a.deps); err != nil {
				return fmt.Errorf("%s: provide: %w", c.mod.Name(), err)
			}
		}
	}
	for _, c := range a.comps {
		if c.plugin { // R-02 L1: core-only hook, a plugin never sees every contribution
			continue
		}
		if r, ok := c.mod.(module.RegistryAware); ok {
			if err := r.SetRegistry(a.reg); err != nil {
				return fmt.Errorf("%s: registry: %w", c.mod.Name(), err)
			}
		}
	}
	if err := a.checkAuditRecorder(); err != nil {
		return err
	}
	a.wirePluginAudit()
	if err := a.wirePluginWorkspace(); err != nil {
		return err
	}
	svcs := &serviceRegistry{}
	if _, own := a.deps.Services.(*serviceRegistry); a.deps.Services == nil || own { // keep a registry injected by SetDeps
		a.deps.Services = svcs
	}
	for _, c := range a.comps {
		d := a.deps
		d.Config = a.cfg.Section(c.mod.Name())
		d.Log = a.log.With("module", c.mod.Name())
		if d.Clock == nil {
			d.Clock = module.ClockFunc(time.Now)
		}
		if d.Pages == nil { // L1: module-namespaced keyset page tokens signed with the app page-token key
			d.Pages = pagination.NewKeysetCodec(pagination.KeyFor(c.mod.Name()))
		}
		if d.Go == nil {
			life := a.lifetime()
			d.Go = a.pm().GoFunc(life.ctx, c.mod.Name(), &life.wg)
		}
		if d.Storage == nil { // R3: per-module namespace and quota
			d.Storage = a.storageFor(c)
		}
		if c.plugin { // P1: isolated Deps, failure marks the plugin failed instead of stopping the app
			if err := a.initPlugin(ctx, c.mod, d); err != nil {
				return err
			}
			continue
		}
		if err := c.mod.Init(ctx, d); err != nil {
			return fmt.Errorf("%s: init: %w", c.mod.Name(), err)
		}
	}
	if a.plugins != nil { // P5: plugin services follow the gate; a broken plugin provider never stops Build
		svcs.gate = a.plugins
		svcs.soft = func(mod string, err error) bool {
			p := a.plugins.Get(mod)
			if p == nil || a.plugins.Critical(mod) {
				return false
			}
			if r, _ := p.Failed(); r == "" {
				a.plugins.Fail(mod, plugins.ReasonInitFailed, err.Error())
			}
			a.log.Error("plugin service unavailable", "plugin", mod, "err", err)
			return true
		}
	}
	if err := svcs.resolve(a.svcDefs); err != nil {
		return err
	}
	if err := a.syncPlugins(ctx); err != nil {
		return err
	}
	v, err := a.requestValidator()
	if err != nil {
		return err
	}
	a.validator = v
	a.h = a.handler()
	return nil
}

// checkAuditRecorder: denials and failed attempts are written through the auditport interfaces. With the core audit
// component present, a Deps.Audit that lacks them (a decorator forwarding InTx only) fails Build; an app assembled
// without that component (tests) starts, with one warning.
func (a *App) checkAuditRecorder() error {
	missing := auditport.Missing(a.deps.Audit)
	if len(missing) == 0 {
		return nil
	}
	for _, c := range a.comps {
		if c.core && c.mod.Name() == "audit" {
			return fmt.Errorf("audit: Deps.Audit (%T) does not implement %s: a wrapper of the core audit service must forward it",
				a.deps.Audit, strings.Join(missing, ", "))
		}
	}
	a.log.Warn("audit cannot record denied or failed outcomes: Deps.Audit lacks the recorder methods",
		"err", "missing "+strings.Join(missing, ", "))
	return nil
}

// svcDef is a ServiceDef with the module that exports it.
type svcDef struct {
	module string
	def    module.ServiceDef
}

// serviceRegistry implements module.Services (L1, review X1): filled once after every Init, read-only afterwards.
type serviceRegistry struct {
	mu    sync.RWMutex
	ready bool
	impls map[string]any
	owner map[string]string // service -> exporting module
	// gate (P5): a plugin's service is not found while the plugin is not active (disabled, tripped, failed...).
	gate interface{ Active(string) bool }
	// soft (P5): called when a provider of mod fails to resolve; true = leave the service out (a non-critical
	// plugin, marked failed) instead of failing Build.
	soft func(mod string, err error) bool
}

func (s *serviceRegistry) Lookup(name string) (any, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.ready {
		return nil, module.ErrServicesNotReady
	}
	v, ok := s.impls[name]
	if !ok {
		return nil, module.ErrServiceNotFound
	}
	if mod := s.owner[name]; s.gate != nil && mod != "" && !s.gate.Active(mod) {
		return nil, fmt.Errorf("%w: plugin %s is not enabled", module.ErrServiceNotFound, mod)
	}
	return v, nil
}

// resolve calls every ServiceDef.Get and checks the result is a non-nil value of the declared type.
func (s *serviceRegistry) resolve(defs []svcDef) error {
	impls := make(map[string]any, len(defs))
	owner := make(map[string]string, len(defs))
	for _, d := range defs {
		v, err := resolveOne(d)
		if err != nil {
			if s.soft != nil && s.soft(d.module, err) {
				continue
			}
			return err
		}
		impls[d.def.Name], owner[d.def.Name] = v, d.module
	}
	s.mu.Lock()
	s.impls, s.owner, s.ready = impls, owner, true
	s.mu.Unlock()
	return nil
}

func resolveOne(d svcDef) (v any, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%s: service %q getter panicked: %v", d.module, d.def.Name, p)
		}
	}()
	v = d.def.Get()
	rv := reflect.ValueOf(v)
	if v == nil || ((rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface || rv.Kind() == reflect.Map ||
		rv.Kind() == reflect.Func) && rv.IsNil()) {
		return nil, fmt.Errorf("%s: service %q resolved to nil (set it up in Init)", d.module, d.def.Name)
	}
	if t := d.def.Type; t != nil {
		if (t.Kind() == reflect.Interface && !rv.Type().Implements(t)) || (t.Kind() != reflect.Interface && rv.Type() != t) {
			return nil, fmt.Errorf("%s: service %q is %T, declared as %v", d.module, d.def.Name, v, t)
		}
	}
	return v, nil
}

// checkServices validates the static service graph: every required name has a provider and the module-level
// "requires a service of" relation has no cycle (A needs B's service and B needs A's).
func checkServices(defs []svcDef, requires map[string][]string, order []string) error {
	provider := map[string]string{}
	for _, d := range defs {
		provider[d.def.Name] = d.module
	}
	edges := map[string][]string{}
	for _, m := range order {
		for _, name := range requires[m] {
			p, ok := provider[name]
			if !ok {
				return fmt.Errorf("module %q requires service %q, which no module provides (Use the providing module, or check the name)", m, name)
			}
			if p != m && !slices.Contains(edges[m], p) {
				edges[m] = append(edges[m], p)
			}
		}
	}
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var stack []string
	var visit func(m string) error
	visit = func(m string) error {
		color[m] = grey
		stack = append(stack, m)
		for _, n := range edges[m] {
			switch color[n] {
			case grey:
				i := slices.Index(stack, n)
				return fmt.Errorf("service dependency cycle between modules: %s -> %s", strings.Join(stack[i:], " -> "), n)
			case white:
				if err := visit(n); err != nil {
					return err
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[m] = black
		return nil
	}
	for _, m := range order {
		if color[m] == white {
			if err := visit(m); err != nil {
				return err
			}
		}
	}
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
	a.svcDefs = nil
	a.collided = nil
	requires := map[string][]string{}
	var order []string
	for _, c := range a.comps {
		m, n := c.mod, c.mod.Name()
		if !nameRe.MatchString(n) {
			return fmt.Errorf("invalid module name %q", n)
		}
		var pre *collector
		if c.plugin { // P5: a plugin that collides with the core or another module is failed, it never stops the app
			var v []plugins.Violation
			if pre, v = a.pluginCollisions(seen, m); len(v) > 0 {
				if a.collided == nil {
					a.collided = map[string][]plugins.Violation{}
				}
				a.collided[n] = v
				continue
			}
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
		if ex, ok := m.(module.ServiceExporter); ok {
			for _, d := range ex.Provides() {
				if d.Name == "" || d.Get == nil {
					return fmt.Errorf("%s: service definitions need a name and a getter (use module.ProvideService)", n)
				}
				if err := dup("service", d.Name, n); err != nil {
					return err
				}
				a.svcDefs = append(a.svcDefs, svcDef{module: n, def: d})
			}
		}
		if cs, ok := m.(module.ServiceConsumer); ok {
			requires[n] = cs.Requires()
		}
		order = append(order, n)
		a.reg.Extensions = append(a.reg.Extensions, module.NamedExtensions{Module: n, Extensions: m.Extensions()})
		rc := pre
		if rc == nil {
			rc = &collector{app: a, module: n}
			m.Routes(rc)
		}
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
	return checkServices(a.svcDefs, requires, order)
}

// pluginCollisions checks, before anything of plugin m is registered, every name it would register against seen
// (kind:key -> module, filled by the modules before it). A collision with the core (a core permission, route, audit
// action, job...) is an attempt to take over or shadow a core contribution: the plugin is left out of the registry
// and marked failed (capability_violation) in setupPlugins. It returns the plugin's route collector for reuse.
func (a *App) pluginCollisions(seen map[string]string, m module.Module) (*collector, []plugins.Violation) {
	n := m.Name()
	var out []plugins.Violation
	check := func(kind, vkind, key string) {
		if o, ok := seen[kind+":"+key]; ok {
			out = append(out, plugins.Violation{Kind: vkind, Value: key + " (already registered by " + o + ")"})
		}
	}
	check("module", "route", n)
	for _, p := range m.Permissions() {
		check("permission", "permission", p.Code)
	}
	for _, j := range m.Jobs() {
		check("job", "job", j.Name)
	}
	for _, s := range m.Events() {
		check("subscription", "event_subscribe", s.Name)
	}
	for _, x := range m.AuditActions() {
		check("audit action", "audit_action", x.Code)
	}
	for _, s := range m.Settings() {
		check("setting", "setting", s.Key)
	}
	if ex, ok := m.(module.ServiceExporter); ok {
		for _, d := range ex.Provides() {
			check("service", "service", d.Name)
		}
	}
	rc := &collector{app: a, module: n}
	m.Routes(rc)
	for _, ri := range rc.infos {
		check("route", "route", ri.Method+" "+paramRe.ReplaceAllString(ri.Path, "{}"))
	}
	return rc, out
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
			r.val.h = a.validator.Wrap(r.info.Method, r.info.Path, reqvalidate.RouteOptions{Skip: r.val.skip, SkipBody: r.val.skipBody}, r.val.next)
			h := r.h
			if r.info.Method == http.MethodGet && !r.info.Spec.Streaming { // A34/A62: weak ETag + 304 on 200 JSON
				h = httpx.ConditionalGET(h)
			}
			h = a.deprecation(r.info, h)                           // 10.3/A43: Deprecation/Sunset/Link + webkit_deprecated_calls_total
			if a.plugins != nil && a.plugins.IsPlugin(rc.module) { // P1: gate + isolation, outermost
				h = a.plugins.WrapHTTP(rc.module, r.info.Spec.Streaming, h)
			}
			api.Method(r.info.Method, strings.TrimPrefix(r.info.Path, "/api/v1"), h)
		}
	}
	for _, r := range a.root {
		root.Mount(r.pattern, r.h)
	}
	root.Mount("/api/v1", api)
	return root
}

// requestValidator builds the runtime request validator (PLT-01 schema step) from api.validate_requests and the merged
// core+module OpenAPI document (the one /api/docs serves). Default: log in production (first release: surface drift
// without rejecting traffic), enforce elsewhere (dev, test, staging, and apps built from a bare config in tests).
func (a *App) requestValidator() (*reqvalidate.Validator, error) {
	def := reqvalidate.Enforce
	if a.cfg.IsProduction() {
		def = reqvalidate.Log
	}
	mode, err := reqvalidate.ParseMode(a.cfg.String("api.validate_requests", ""), def)
	if err != nil {
		return nil, err
	}
	// The merged document is indexed in every mode: the deprecation step (Deprecation/Sunset headers) reads it too.
	spec, err := system.MergeModuleSpecs(a.reg.Modules)
	if err != nil {
		return nil, err
	}
	return reqvalidate.New(spec, mode, a.log)
}
