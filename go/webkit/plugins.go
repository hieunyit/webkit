package webkit

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/csvlist"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/platform/workspace"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// UsePlugin registers drop-in plugins (plugins/<id>, PLATFORM-EXT-PLAN §1): modules with an embedded plugin.yaml.
// They are initialised after the core and plain modules' order, like Use, but the core gates them by state
// (enabled, disabled, failed, tripped, missing, pending_approval), checks at startup that every registration lies in
// the manifest's capabilities, isolates their faults (recover, concurrency, rate limit, circuit breaker) and serves
// them through GET/POST /plugins. A manifest that does not parse, or whose id differs from Name(), stops Build.
func (a *App) UsePlugin(ps ...module.Plugin) *App {
	for _, p := range ps {
		a.comps = append(a.comps, component{mod: p, plugin: true})
	}
	return a
}

// pm returns the plugin manager (created on first use).
func (a *App) pm() *plugins.Manager {
	if a.plugins == nil {
		a.plugins = plugins.New(plugins.Config{}, a.log)
	}
	return a.plugins
}

func (a *App) hasPlugins() bool {
	for _, c := range a.comps {
		if c.plugin {
			return true
		}
	}
	return false
}

// pluginConfig maps webkit.yaml plugins.* (core ceilings and breaker) to the manager config.
func (a *App) pluginConfig() plugins.Config {
	c := plugins.Config{RequestTimeout: a.requestTimeout(), CoreVersion: Version}
	if a.cfg != nil {
		c.MaxConcurrency = a.cfg.Int("plugins.max_concurrency", 256)
		c.MaxDBPool = a.cfg.Int("plugins.max_db_pool", 8)
		c.MaxJobWorkers = a.cfg.Int("jobs.concurrency", 4)
		c.MaxRateLimit = float64(a.cfg.Int("plugins.max_rate_limit", 5000))
		c.BreakerThreshold = a.cfg.Int("plugins.breaker.threshold", 20)
		c.BreakerWindow = a.cfg.Duration("plugins.breaker.window", time.Minute)
		// A tripped plugin returns to service by itself (bounds are applied by plugins.Config: cooldown 30s..1h).
		c.BreakerCooldown = a.cfg.Duration("plugins.breaker.cooldown", 5*time.Minute)
		c.BreakerMaxCooldown = a.cfg.Duration("plugins.breaker.max_cooldown", time.Hour)
		c.BreakerResetAfter = a.cfg.Duration("plugins.breaker.reset_after", 30*time.Minute)
		c.BreakerMaxRecoveries = a.cfg.Int("plugins.breaker.max_recoveries", 5)
		c.BreakerManual = !a.cfg.Bool("plugins.breaker.auto_recover", true)
		c.CacheTTL = a.cfg.Duration("plugins.cache_ttl", 30*time.Second)
		c.DevAutoApprove = a.cfg.Bool(devAutoApproveKey, false) && !a.cfg.IsProduction()
		c.LenientEnvNamespace = !a.cfg.Bool("plugins.strict_env_namespace", true)
	}
	return c
}

// devAutoApproveKey (R-04): outside production, the first install of an isolated plugin is approved by the deploy
// (local development, test harnesses). Refused in production: there only the committed snapshot or a super admin
// approves a first install.
const devAutoApproveKey = "plugins.approval.dev_auto_approve"

// setupPlugins runs after collect, before Provide: it parses the manifests, checks webkit_compat, requires and the
// capabilities against the actual registrations, opts the declared CSV lists in and hands the gate to the core
// components (plugingate.Aware). A failing critical plugin stops Build; any other is marked failed.
func (a *App) setupPlugins() error {
	m := a.pm()
	m.SetLogger(a.log)
	a.preparedApproval = false // A2: every Build prepares again before its first plugin Init
	if a.gitApprovalsErr != nil {
		return a.gitApprovalsErr
	}
	if a.cfg.IsProduction() && a.cfg.Bool(devAutoApproveKey, false) {
		return fmt.Errorf("%s is not allowed in production (app.deploy_env); approve plugins with plugins.capabilities.json or in System > Plugins", devAutoApproveKey)
	}
	if !a.pluginsReady {
		m.Configure(a.pluginConfig())
		for _, c := range a.comps {
			if !c.plugin {
				continue
			}
			p, err := m.Register(c.mod.(module.Plugin))
			if err != nil {
				return err
			}
			for _, path := range p.Manifest.Backend.CSVLists {
				a.csvRoutes = append(a.csvRoutes, csvlist.Route{Path: path})
			}
		}
		a.pluginsReady = true
	}
	if a.cfg != nil { // A4: integration profiles; a broken profile stops Build (nothing is approved from it)
		ints, err := plugins.PoliciesFromConfig(a.cfg.Plugins.Integrations)
		if err != nil {
			return err
		}
		m.SetIntegrations(ints)
	}
	m.SetDB(a.pool)
	m.SetListenURL(a.cfg.DB.ListenURL)
	if a.pool != nil && a.hasPlugins() { // P7 (M1, H3): approvals decide plugin limits before any plugin code runs
		// A read here (limits, criticality); preparePlugins persists the approvals before the first plugin Init.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := m.Refresh(ctx)
		cancel()
		if err != nil {
			// Do not initialize plugins from their shipped manifests when the persisted approval state is unavailable.
			// Init can access secrets and egress through the capability-scoped Deps, so a DB read failure must fail closed.
			return fmt.Errorf("load plugin approval state: %w", err)
		}
		m.ApplyApproval()
	}
	for _, p := range m.Plugins() {
		if p.Manifest.EffectiveIsolation() == module.IsolationRemote { // R1: the remote runtime is not in this build
			if err := a.failPlugin(p, plugins.ReasonIncompatible, "isolation: remote needs the out-of-process runtime",
				plugins.Violation{Kind: "isolation", Value: "remote runtime not available"}); err != nil {
				return err
			}
		}
		if r := p.Manifest.WebkitCompat; r != "" {
			if rng, err := module.ParseSemverRange(r); err == nil && !rng.Contains(Version) {
				if err := a.failPlugin(p, plugins.ReasonIncompatible, "webkit "+Version+" outside "+r); err != nil {
					return err
				}
			}
		}
		reg := plugins.Registrations{}
		for _, ri := range a.reg.Routes {
			if ri.Module == p.ID {
				reg.Routes = append(reg.Routes, ri)
			}
		}
		if ex, ok := p.Module.(module.ServiceExporter); ok {
			for _, d := range ex.Provides() {
				reg.Provides = append(reg.Provides, d.Name)
			}
		}
		if cs, ok := p.Module.(module.ServiceConsumer); ok {
			reg.Requires = cs.Requires()
		}
		reg.FrontendSlots = a.pluginSlots[p.ID]
		v := append(a.collided[p.ID], plugins.Verify(p, reg)...)
		v = append(v, verifyPluginRead(m, p)...)
		v = append(v, coreOnlyHooks(p.Module)...)
		if len(v) > 0 {
			if err := a.failPlugin(p, plugins.ReasonCapabilityViolation, fmt.Sprintf("%d registrations outside the declared capabilities", len(v)), v...); err != nil {
				return err
			}
		}
	}
	m.CheckRequires()
	a.checkPluginNamespaces()
	if a.nsErr != nil {
		return a.nsErr
	}
	for _, p := range m.Plugins() {
		if r, _ := p.Failed(); r != "" && m.Critical(p.ID) {
			return fmt.Errorf("plugin %s (critical) failed: %s", p.ID, r)
		}
	}
	for _, c := range a.comps {
		if c.plugin { // R-02 L1: core-only hook
			continue
		}
		if g, ok := c.mod.(plugingate.Aware); ok {
			g.SetPluginGate(m)
		}
	}
	return nil
}

// coreOnlyHooks (R-02 L1): the init hooks of core components (module.ServiceProvider: the shared core Deps,
// module.RegistryAware: every contribution, plugingate.Aware: the plugin runtime) are never called on a plugin. A
// plugin implementing one is a capability violation: it would otherwise run on a state it silently never got.
func coreOnlyHooks(mod module.Module) []plugins.Violation {
	var out []plugins.Violation
	if _, ok := mod.(module.ServiceProvider); ok {
		out = append(out, plugins.Violation{Kind: "core_hook", Value: "Provide (module.ServiceProvider is core-only)"})
	}
	if _, ok := mod.(module.RegistryAware); ok {
		out = append(out, plugins.Violation{Kind: "core_hook", Value: "SetRegistry (module.RegistryAware is core-only)"})
	}
	if _, ok := mod.(plugingate.Aware); ok {
		out = append(out, plugins.Violation{Kind: "core_hook", Value: "SetPluginGate (plugingate.Aware is core-only)"})
	}
	return out
}

// verifyPluginRead (R1): every plugin_read entry names a compiled plugin that exports the object.
func verifyPluginRead(m *plugins.Manager, p *plugins.Plugin) []plugins.Violation {
	var out []plugins.Violation
	for _, e := range p.Manifest.Capabilities.PluginRead {
		t, obj, _ := module.PluginReadTarget(e)
		tp := m.Get(t)
		if tp == nil || !slices.Contains(tp.Manifest.Capabilities.Exports, obj) {
			out = append(out, plugins.Violation{Kind: "plugin_read", Value: e + " (not exported by " + t + ")"})
		}
	}
	return out
}

// checkPluginNamespaces (P7, review H4): the name prefixes of a plugin (its id and capabilities.resources) are its own.
// A plugin whose prefix is the name of another module or core component, or the id or a declared resource of a plugin
// registered before it, is failed (capability_violation): its events, jobs, settings and permissions would pass for
// the other one's. Its database grants are refused too (pluginiso.Provision, core.plugin_caller).
func (a *App) checkPluginNamespaces() {
	m := a.pm()
	a.nsErr = nil
	owner := map[string]string{}
	for _, c := range a.comps {
		if !c.plugin {
			owner[c.mod.Name()] = c.mod.Name()
		}
	}
	for _, p := range m.Plugins() {
		var v []plugins.Violation
		prefixes := append([]string{p.ID}, p.Manifest.Capabilities.Resources...)
		for _, pre := range prefixes {
			if o, ok := owner[pre]; ok && o != p.ID {
				v = append(v, plugins.Violation{Kind: "resource", Value: pre + " (namespace of " + o + ")"})
			}
		}
		if len(v) > 0 {
			if err := a.failPlugin(p, plugins.ReasonCapabilityViolation, "name prefix owned by another module or plugin", v...); err != nil {
				a.nsErr = err
			}
			continue
		}
		for _, pre := range prefixes {
			owner[pre] = p.ID
		}
	}
}

// failPlugin marks p failed; a critical plugin turns the failure into a startup error.
func (a *App) failPlugin(p *plugins.Plugin, reason, detail string, v ...plugins.Violation) error {
	if a.pm().Critical(p.ID) {
		return fmt.Errorf("plugin %s (critical): %s: %s %v", p.ID, reason, detail, v)
	}
	a.pm().Fail(p.ID, reason, detail, v...)
	return nil
}

// preparePlugins (plan v2 A2) resolves, persists and reconciles the approval of every compiled plugin
// (plugins.Manager.Prepare: core.plugins rows, committed-snapshot approvals with their audit, pending_approval, the
// plugin_read and core_api privileges of the plugin roles) and reloads the limits. It runs once per Build, before the
// first plugin Init and after the core components' Init: the plugins component has wired the audit of a deploy's
// approval by then, and no plugin role has a pool yet (the pools are built by initPlugin). syncPlugins finalizes after
// every Init. A failure stops Build: plugin code must never run on an approval state the database does not hold.
func (a *App) preparePlugins(ctx context.Context) error {
	m := a.pm()
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := m.Prepare(pctx); err != nil {
		return fmt.Errorf("prepare plugin approval state: %w", err)
	}
	m.ApplyApproval()
	a.preparedApproval = true
	return nil
}

// initPlugin builds the plugin's Deps (P2 isolated builder, or the shared-pool fallback) from the approved
// capabilities, seals them (closure-backed adapters only, P7) and runs Init with panic recovery and a deadline
// (plugins.init_timeout, default 30s). A failure or a timeout marks the plugin failed and the core keeps going,
// unless the manifest says critical: true.
func (a *App) initPlugin(ctx context.Context, mod module.Module, d module.Deps) (err error) {
	m := a.pm()
	p := m.Get(mod.Name())
	if p == nil {
		return mod.Init(ctx, d)
	}
	if !a.preparedApproval && a.pool != nil { // A2: before the first plugin Init, whatever its state
		if err := a.preparePlugins(ctx); err != nil {
			return err
		}
	}
	if r, _ := p.Failed(); r != "" {
		a.log.Warn("plugin not initialised", "plugin", p.ID, "reason", r)
		return nil
	}
	if a.core != nil && a.core.auth != nil && a.core.auth.Service() != nil {
		d.Human = a.core.auth.Service().HumanForPlugin(p.ID, d.Authz)
		d.Machines = a.core.auth.Service().MachinesForPlugin(p.ID, d.Authz)
	}
	var b plugins.DepsBuilder = plugins.SharedDeps{}
	trusted := a.pluginIsolation(p.ID) == module.IsolationTrusted // R-H1: only an approved trusted manifest
	if a.pluginDeps != nil && !trusted {
		b = a.pluginDeps
	}
	// R1: a trusted plugin keeps the core Deps (core role, on its own capped pool: BuildTrusted), with the Go capability
	// checks, the gate, the breaker, the limits and the sealing of every plugin; isolated plugins get their own role too.
	spec := m.SpecFor(p.ID)
	pd, derr := b.Deps(ctx, spec, d)
	if derr == nil && trusted {
		if iso, ok := a.pluginDeps.(*pluginiso.Builder); ok {
			pd, derr = iso.BuildTrusted(ctx, p.ID, p.Manifest, p.Limits.DBPool, pd, spec.Capabilities)
		}
	}
	if derr != nil {
		return a.failPlugin(p, plugins.ReasonDepsFailed, derr.Error())
	}
	life := a.lifetime()
	pd = m.Seal(life.ctx, p.ID, pd, &life.wg)
	timeout := 30 * time.Second
	if a.cfg != nil {
		timeout = a.cfg.Duration("plugins.init_timeout", timeout)
	}
	ictx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type result struct {
		err      error
		panicked any
	}
	done := make(chan result, 1)
	go func() { // the core cannot stop a goroutine: a plugin that ignores ctx keeps it until it returns (documented)
		defer func() {
			if v := recover(); v != nil {
				a.log.Error("plugin Init panicked", "plugin", p.ID, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
				done <- result{panicked: v}
			}
		}()
		done <- result{err: mod.Init(ictx, pd)}
	}()
	select {
	case r := <-done:
		switch {
		case r.panicked != nil:
			return a.failPlugin(p, plugins.ReasonInitFailed, fmt.Sprintf("panic: %v", r.panicked))
		case r.err != nil:
			return a.failPlugin(p, plugins.ReasonInitFailed, r.err.Error())
		}
		return nil
	case <-ictx.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return a.failPlugin(p, plugins.ReasonInitFailed, fmt.Sprintf("Init did not return within %s (plugins.init_timeout)", timeout))
	}
}

// wirePluginAudit (P7): the core audit service chains the plugin audit entries queued by core_api.audit_append
// (after each plugin Deps.Tx commit, on NOTIFY, every second), and a forged queued entry counts toward the plugin's
// breaker. It also configures the DB watchdog (plugins.watchdog.*).
func (a *App) wirePluginAudit() {
	if !a.hasPlugins() {
		return
	}
	m := a.pm()
	if s, ok := a.deps.Audit.(*audit.Service); ok {
		s.OnForged = func(id string) { m.Violate(id, "audit_forged", "queued audit entry whose MAC does not verify") }
		m.SetAuditDrain(s.DrainPlugin)
		m.SetAuditPending(s.PluginPending)
	}
	if a.cfg == nil {
		m.SetWatchdog(plugins.WatchdogConfig{})
		return
	}
	ceil := a.pluginGuardCeilings()
	m.SetWatchdog(plugins.WatchdogConfig{IdleInTx: ceil.IdleInTxTimeout, Blocking: ceil.LockTimeout,
		Statement:    max(2*a.cfg.DB.StatementTimeout, 30*time.Second),
		MaxXact:      a.cfg.Duration("plugins.watchdog.max_transaction_age", 5*time.Minute),
		Interval:     a.cfg.Duration("plugins.watchdog.interval", 5*time.Second),
		AdvisoryHold: a.cfg.Duration("plugins.watchdog.advisory_hold", 30*time.Second),
		Disabled:     !a.cfg.Bool("plugins.watchdog.enabled", true)})
}

// wirePluginWorkspace gives every plugin its Deps.Workspace (plan v2 A5) and starts the sweep (plugins.workspace.dir,
// deployment (default: app.name), quota_mb 256, max_file_mb, ttl 1h, cleanup_interval 10m). The files live in
// <dir>/webkit-workspaces/<deployment>; the app refuses to start when dir holds data webkit did not create (R-01). A
// plugin directory is removed when its plugin is not active (disabled, tripped, failed, missing) and when no compiled
// plugin owns it (uninstalled).
func (a *App) wirePluginWorkspace() error {
	if !a.hasPlugins() || a.workspaces != nil {
		return nil
	}
	m := a.pm()
	c := workspace.Config{NewTicker: a.workspaceTicker, Active: m.IsActivePlugin, Known: m.IsPlugin, Log: a.log}
	if a.cfg != nil {
		c.Dir = a.cfg.String("plugins.workspace.dir", "")
		c.Deployment = a.cfg.String("plugins.workspace.deployment", workspace.DeploymentID(a.cfg.App.Name))
		c.Quota = int64(a.cfg.Int("plugins.workspace.quota_mb", 256)) << 20
		c.MaxFileBytes = int64(a.cfg.Int("plugins.workspace.max_file_mb", 0)) << 20
		c.TTL = a.cfg.Duration("plugins.workspace.ttl", workspace.DefaultTTL)
		c.Interval = a.cfg.Duration("plugins.workspace.cleanup_interval", workspace.DefaultInterval)
	}
	ws, err := workspace.New(c)
	if err != nil {
		return fmt.Errorf("plugin workspace: %w", err)
	}
	a.workspaces = ws
	m.SetWorkspaces(a.workspaces)
	life := a.lifetime()
	life.wg.Go(func() { ws.Run(life.ctx) })
	return nil
}

// syncPlugins records the startup result in core.plugins (after every Init): the finalize step of preparePlugins
// (A2). R-02 L3: it also runs for a build without plugins (a deploy 1 -> 0 plugins), whenever the core plugins
// component (core.plugins) is registered: the rows of the plugins no longer compiled in are marked missing, never
// deleted, so their approval is kept for a later deploy that brings them back.
func (a *App) syncPlugins(ctx context.Context) error {
	if a.pool == nil || (!a.hasPlugins() && !a.hasPluginsComponent()) {
		return nil
	}
	return a.pm().Sync(ctx)
}

// hasPluginsComponent: the core plugins component (owner of core.plugins) is registered.
func (a *App) hasPluginsComponent() bool {
	for _, c := range a.comps {
		if _, ok := c.mod.(*plugins.Component); ok {
			return true
		}
	}
	return false
}

// A failed Build can be retried. Keep its wait group separate from the next
// attempt in case an uncooperative goroutine outlives the shutdown deadline.
type appLifetime struct {
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
	stopOnce sync.Once
}

func (a *App) lifetime() *appLifetime {
	if a.life == nil {
		ctx, cancel := context.WithCancel(context.Background())
		a.life = &appLifetime{ctx: ctx, cancel: cancel}
	}
	return a.life
}

// stopGoroutines joins the sweep and Deps.Go once, even when Close follows a
// failed Build or Serve. Serve shares its remaining worker budget with this wait.
func (a *App) stopGoroutines(ctx context.Context) {
	life := a.life
	if life == nil {
		return
	}
	life.stopOnce.Do(func() {
		ctx, cancel := context.WithTimeout(ctx, workerShutdownTimeout)
		defer cancel()
		life.cancel()
		done := make(chan struct{})
		go func() { life.wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			a.log.Warn("shutdown: app goroutines did not stop within timeout")
		}
	})
}

// pluginRunnable: a plugin Runner starts unless the plugin failed at startup (it has no usable Deps then).
func (a *App) pluginRunnable(name string) bool {
	if a.plugins == nil || !a.plugins.IsPlugin(name) {
		return true
	}
	r, _ := a.plugins.Get(name).Failed()
	return r == ""
}

// closePlugins releases the plugin pools after the Runners stopped.
func (a *App) closePlugins(ctx context.Context) {
	a.pluginsCloseOnce.Do(func() {
		if a.workspaces != nil {
			_ = a.workspaces.Close()
		}
		if a.pluginDeps != nil {
			if err := a.pluginDeps.Close(ctx); errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				a.log.Warn("shutdown: plugin pool close continuing after timeout")
			} else if err != nil {
				a.log.Warn("plugin deps close failed", "err", err)
			}
		}
	})
}
