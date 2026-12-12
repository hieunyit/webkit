package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// Seal returns the Deps handed to plugin id's Init (P7, review C2 "structural fix"). Every interface field is
// replaced by an adapter whose only state is a func value (a closure over the core implementation): the adapter
// types have no field that points at a core service, the core pool, a key or the config, so even a plugin that
// reflects over its Deps (reflect is banned by pluginlint anyway) finds nothing but funcs it may already call.
// Closures are opaque to reflect; only unsafe, linkname or cgo (banned too) could read what they capture, which is
// why docs/guides/plugin-isolation.md treats in-process plugins as trusted code and an out-of-process plugin as the
// boundary for untrusted code.
//
// On top of the shape, Seal adds the plugin-only rules: Settings reads only the plugin's own keys, Services only the
// names in requires_services (review M2), Go runs only while the plugin is active (review H3), Clock and Config are
// copies.
func (m *Manager) Seal(life context.Context, id string, d module.Deps, wg *sync.WaitGroup) module.Deps {
	p := m.plugins[id]
	out := module.Deps{DB: d.DB, Log: d.Log, HTTP: d.HTTP}
	if d.Tx != nil {
		out.Tx = m.DrainingTx(d.Tx)
	}
	if d.Authz != nil {
		out.Authz = authzFuncs{check: d.Authz.Check, filter: d.Authz.ScopeFilter}
	}
	if d.Audit != nil {
		out.Audit = auditFunc(d.Audit.InTx)
	}
	if d.Users != nil {
		out.Users = usersFuncs{get: d.Users.Get, many: d.Users.GetMany}
	}
	if d.Jobs != nil {
		out.Jobs = jobsFunc(d.Jobs.Enqueue)
	}
	if d.Events != nil {
		if b, ok := d.Events.(batchSetter); ok {
			out.Events = batchEventsFuncs{eventsFunc: d.Events.Publish, batch: b.SetBatchHandler}
		} else {
			out.Events = eventsFunc(d.Events.Publish)
		}
	}
	if d.Notify != nil {
		out.Notify = notifyFunc(d.Notify.Send)
	}
	if d.Settings != nil {
		out.Settings = m.pluginSettings(id, d.Settings)
	}
	if d.Config != nil {
		c := d.Config
		out.Config = configFuncs{decode: c.Decode, str: c.String, b: c.Bool, i: c.Int}
	}
	if d.Clock != nil {
		out.Clock = module.ClockFunc(d.Clock.Now)
	}
	if d.Pages != nil {
		out.Pages = pagesFuncs{enc: d.Pages.EncodeCursor, dec: d.Pages.DecodeCursor}
	}
	if d.Services != nil {
		var allowed []string
		if p != nil {
			allowed = slices.Clone(p.Manifest.RequiresServices)
		}
		lookup := d.Services.Lookup
		out.Services = servicesFunc(func(name string) (any, error) {
			if !slices.Contains(allowed, name) {
				m.Violate(id, "service_lookup", name)
				return nil, fmt.Errorf("service %q is not in requires_services: %w", name, module.ErrServiceNotFound)
			}
			return lookup(name)
		})
	}
	if d.Secrets != nil {
		out.Secrets = secretsFunc(d.Secrets.Get)
	}
	if wg != nil {
		out.Go = m.pluginGo(life, id, wg)
	} else if d.Go != nil {
		out.Go = d.Go
	}
	return out
}

// DrainingTx wraps a TxRunner on a plugin pool: after a commit it chains the plugin audit entries the transaction
// queued (P7), so they are in core.audit_events before the response is written (read-your-writes). The core uses it
// for the plugin transactions it runs itself (privacy, ownership transfer, import commits).
func (m *Manager) DrainingTx(inner module.TxRunner) module.TxRunner {
	with := inner.WithTx
	return txFunc(func(ctx context.Context, fn func(tx pgx.Tx) error) error {
		if err := with(ctx, fn); err != nil {
			return err
		}
		m.drainAudit(ctx)
		return nil
	})
}

// pluginSettings: a plugin reads only the settings it registered (Module.Settings) or declared in
// capabilities.settings (keys "<id>." / "<resource>."), never core settings (review, Low).
func (m *Manager) pluginSettings(id string, s module.Settings) module.Settings {
	own := map[string]bool{}
	if p := m.plugins[id]; p != nil && p.Module != nil {
		for _, d := range p.Module.Settings() {
			own[d.Key] = true
		}
	}
	allowed := func(key string) error {
		if own[key] || module.MatchCapability(m.Capabilities(id).Settings, key) {
			return nil
		}
		m.Violate(id, "setting_read", key)
		return &module.PermissionError{Permission: "setting " + key}
	}
	get, into := s.Get, s.GetInto
	return settingsFuncs{
		get: func(ctx context.Context, key string) (json.RawMessage, error) {
			if err := allowed(key); err != nil {
				return nil, err
			}
			return get(ctx, key)
		},
		into: func(ctx context.Context, key string, v any) error {
			if err := allowed(key); err != nil {
				return err
			}
			return into(ctx, key, v)
		},
	}
}

// pluginGo is Deps.Go of a plugin: like GoFunc (recover, plugin label, breaker), but fn starts only once the plugin is
// active (enabled, requirements enabled, not pending approval) and its ctx is cancelled as soon as the plugin is
// gated (disabled, tripped, failed, pending approval) or the app shuts down (review H3). A goroutine is not restarted.
func (m *Manager) pluginGo(life context.Context, id string, wg *sync.WaitGroup) module.PluginGoFunc {
	inner := m.GoFunc(life, id, wg)
	return func(name string, fn func(ctx context.Context)) {
		inner(name, func(ctx context.Context) {
			for !m.Active(id) {
				select {
				case <-ctx.Done():
					return
				case <-time.After(RunnerPoll):
				}
			}
			gctx, cancel := context.WithCancel(ctx)
			defer cancel()
			done := make(chan struct{})
			defer close(done)
			go func() {
				t := time.NewTicker(RunnerPoll)
				defer t.Stop()
				for {
					select {
					case <-done:
						return
					case <-gctx.Done():
						return
					case <-t.C:
						if !m.Active(id) {
							metrics.PluginRejected.WithLabelValues(id, "gated").Inc()
							cancel()
							return
						}
					}
				}
			}()
			fn(gctx)
		})
	}
}

// ---- closure-backed adapters (no field but funcs) ----

type txFunc func(ctx context.Context, fn func(tx pgx.Tx) error) error

func (f txFunc) WithTx(ctx context.Context, fn func(tx pgx.Tx) error) error { return f(ctx, fn) }

type authzFuncs struct {
	check  func(ctx context.Context, perm string, scope *module.ScopeRef) error
	filter func(ctx context.Context, perm, scopeKind string) (module.ScopeSet, error)
}

func (a authzFuncs) Check(ctx context.Context, perm string, scope *module.ScopeRef) error {
	return a.check(ctx, perm, scope)
}
func (a authzFuncs) ScopeFilter(ctx context.Context, perm, scopeKind string) (module.ScopeSet, error) {
	return a.filter(ctx, perm, scopeKind)
}

type auditFunc func(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error

func (f auditFunc) InTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
	return f(ctx, tx, e)
}

type usersFuncs struct {
	get  func(ctx context.Context, id uuid.UUID) (*module.User, error)
	many func(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*module.User, error)
}

func (u usersFuncs) Get(ctx context.Context, id uuid.UUID) (*module.User, error) {
	return u.get(ctx, id)
}
func (u usersFuncs) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*module.User, error) {
	return u.many(ctx, ids)
}

type jobsFunc func(ctx context.Context, tx pgx.Tx, r module.EnqueueRequest) error

func (f jobsFunc) Enqueue(ctx context.Context, tx pgx.Tx, r module.EnqueueRequest) error {
	return f(ctx, tx, r)
}

type eventsFunc func(ctx context.Context, tx pgx.Tx, eventType string, data any) error

func (f eventsFunc) Publish(ctx context.Context, tx pgx.Tx, eventType string, data any) error {
	return f(ctx, tx, eventType, data)
}

type batchEventsFuncs struct {
	eventsFunc
	batch func(name string, size, maxAttempts int, fn func(context.Context, []module.Event) error)
}

func (e batchEventsFuncs) SetBatchHandler(name string, size, maxAttempts int, fn func(context.Context, []module.Event) error) {
	e.batch(name, size, maxAttempts, fn)
}

type notifyFunc func(ctx context.Context, tx pgx.Tx, n module.Notification) error

func (f notifyFunc) Send(ctx context.Context, tx pgx.Tx, n module.Notification) error {
	return f(ctx, tx, n)
}

type settingsFuncs struct {
	get  func(ctx context.Context, key string) (json.RawMessage, error)
	into func(ctx context.Context, key string, v any) error
}

func (s settingsFuncs) Get(ctx context.Context, key string) (json.RawMessage, error) {
	return s.get(ctx, key)
}
func (s settingsFuncs) GetInto(ctx context.Context, key string, v any) error {
	return s.into(ctx, key, v)
}

type configFuncs struct {
	decode func(any) error
	str    func(key, def string) string
	b      func(key string, def bool) bool
	i      func(key string, def int) int
}

func (c configFuncs) Decode(into any) error          { return c.decode(into) }
func (c configFuncs) String(key, def string) string  { return c.str(key, def) }
func (c configFuncs) Bool(key string, def bool) bool { return c.b(key, def) }
func (c configFuncs) Int(key string, def int) int    { return c.i(key, def) }

type pagesFuncs struct {
	enc func(filterHash string, keys []*string) string
	dec func(tok, filterHash string, n int) ([]*string, error)
}

func (p pagesFuncs) EncodeCursor(filterHash string, keys []*string) string {
	return p.enc(filterHash, keys)
}
func (p pagesFuncs) DecodeCursor(tok, filterHash string, n int) ([]*string, error) {
	return p.dec(tok, filterHash, n)
}

type servicesFunc func(name string) (any, error)

func (f servicesFunc) Lookup(name string) (any, error) { return f(name) }

type secretsFunc func(name string) (string, error)

func (f secretsFunc) Get(name string) (string, error) { return f(name) }
