package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/hosttx"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/module"
)

// Seal returns the Deps handed to plugin id's Init (P7, review C2 "structural fix"). Every interface field is
// replaced by an adapter whose only state is a func value (a closure over the core implementation): the adapter
// types have no field that points at a core service, the core pool, a key or the config, so even a plugin that
// reflects over its Deps (reflect is banned by pluginlint anyway) finds nothing but funcs it may already call.
// Closures are opaque to reflect; only unsafe, linkname or cgo (banned too) could read what they capture, which is
// why docs/en/guides/plugin-isolation.md treats in-process plugins as trusted code and an out-of-process plugin as the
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
	if d.Machines != nil {
		enabled := func() bool { return m.Active(id) && m.Capabilities(id).MachineTx }
		create, revoke, require := d.Machines.CreateEnrollmentInTx, d.Machines.RevokeInTx, d.Machines.RequireInTx
		out.Machines = machineFuncs{
			require: func(ctx context.Context, tx pgx.Tx, i module.MachineIntent) (module.MachineRef, error) {
				if !enabled() {
					return module.MachineRef{}, module.ErrPermissionDenied
				}
				return require(ctx, tx, i)
			},
			create: func(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) (module.EnrollmentRef, error) {
				if !enabled() || !m.Capabilities(id).HumanTx {
					return module.EnrollmentRef{}, module.ErrPermissionDenied
				}
				return create(ctx, tx, i)
			},
			revoke: func(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) error {
				if !enabled() || !m.Capabilities(id).HumanTx {
					return module.ErrPermissionDenied
				}
				return revoke(ctx, tx, i)
			},
		}
	}
	if d.Human != nil {
		out.Human = module.HumanFunc(func(ctx context.Context, tx pgx.Tx, intent module.HumanIntent) (module.HumanRef, error) {
			if !m.Active(id) || !m.Capabilities(id).HumanTx {
				return module.HumanRef{}, module.ErrPermissionDenied
			}
			return d.Human.RequireInTx(ctx, tx, intent)
		})
	}
	if d.Audit != nil {
		out.Audit = auditFunc(d.Audit.InTx)
	}
	if d.Users != nil {
		out.Users = usersFuncs{get: d.Users.Get, many: d.Users.GetMany}
	}
	out.Directory = SealDirectory(d.Directory)
	out.Capabilities = module.NewCapabilitySet(func(c string) bool { return m.Capabilities(id).Has(c) })
	if d.CoreStats != nil {
		out.CoreStats = coreStatsFuncs{audit: d.CoreStats.AuditRange, logins: d.CoreStats.LoginsRange}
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
	if d.Integrations != nil { // A4: a closure; the policy source and the credentials stay in the core transport
		out.Integrations = integrationsFunc(d.Integrations.Client)
	}
	if d.Storage != nil { // R3: closures only, the namespace and quota stay in the core implementation
		out.Storage = SealStorage(d.Storage)
	}
	if d.Datasets != nil { // R2: closures only; ids outside the approved capabilities.datasets_read are hidden/refused
		out.Datasets = m.sealDatasets(id, d.Datasets)
	}
	if m.ws != nil { // plan v2 A5: the plugin's own scratch directory; closures only
		out.Workspace = sealWorkspace(m.ws.For(id))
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
// for the plugin transactions it runs itself (privacy, ownership transfer, import commits). A transaction that queued
// no entry through the plugin's Deps.Audit (auditport.NoteQueued) is not followed by a drain: that drain was one more
// core transaction for every runner poll; whatever else is queued is chained by the drain loop. In a machine request
// (actorctx.MachineRequest: a runner, which never reads the audit trail) the drain loop is woken instead, so the
// entries of concurrent runner requests are chained by one core transaction, off the request path.
//
// It also registers the transaction it opens with hosttx (the host may give it a request ticket, auth.RequireInTx) and
// runs the hosttx.OnAbort functions when the transaction does not commit (error, failed commit, panic).
func (m *Manager) DrainingTx(inner module.TxRunner) module.TxRunner {
	with := inner.WithTx
	return txFunc(func(ctx context.Context, fn func(tx pgx.Tx) error) error {
		queued, committed := 0, false
		var onAbort []func()
		defer func() {
			if !committed {
				for _, f := range onAbort {
					f()
				}
			}
		}()
		if err := with(ctx, func(tx pgx.Tx) error {
			done := auditport.TrackQueued(tx)
			end := hosttx.Track(tx)
			defer func() { queued, onAbort = done(), end() }() // also when fn panics: the tracking entries must not leak
			return fn(tx)
		}); err != nil {
			return err
		}
		committed = true
		if queued > 0 {
			// A machine request leaves its entries to the drain loop, unless the loop is behind (machineDrainLag): then it
			// waits for a drain (drainBehind), so requests slow down instead of the queue filling up. The estimate is in
			// entries, like the count a drain subtracts from it (P4-01).
			switch {
			case !actorctx.MachineRequest(ctx) || !m.auditLoopOn.Load():
				m.drainAudit(ctx)
			case m.auditBehind.Add(int64(queued)) <= machineDrainLag:
				m.wakeAudit()
			default:
				m.drainBehind(ctx)
			}
		}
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

type integrationsFunc func(id string) (module.HTTPClient, error)

func (f integrationsFunc) Client(id string) (module.HTTPClient, error) { return f(id) }

// SealStorage wraps a module.Storage in a closure-only adapter (R3, same rule as the other sealed Deps fields).
func SealStorage(s module.Storage) module.Storage {
	seal := func(context.Context, string) error { return module.ErrStorageSealUnsupported }
	if store, ok := s.(module.SealableStorage); ok {
		seal = store.SealAndDelete
	}
	return storageFuncs{put: s.Put, get: s.Get, stat: s.Stat, del: s.Delete, list: s.List, presign: s.PresignGet, usage: s.Usage, seal: seal}
}

type storageFuncs struct {
	put     func(context.Context, string, io.Reader, module.PutOptions) (module.ObjectInfo, error)
	get     func(context.Context, string) (io.ReadCloser, module.ObjectInfo, error)
	stat    func(context.Context, string) (module.ObjectInfo, error)
	del     func(context.Context, string) error
	list    func(context.Context, string, string, int) (module.ObjectPage, error)
	presign func(context.Context, string, module.PresignOptions) (string, error)
	usage   func(context.Context) (module.StorageUsage, error)
	seal    func(context.Context, string) error
}

func (f storageFuncs) Put(ctx context.Context, k string, r io.Reader, o module.PutOptions) (module.ObjectInfo, error) {
	return f.put(ctx, k, r, o)
}
func (f storageFuncs) Get(ctx context.Context, k string) (io.ReadCloser, module.ObjectInfo, error) {
	return f.get(ctx, k)
}
func (f storageFuncs) Stat(ctx context.Context, k string) (module.ObjectInfo, error) {
	return f.stat(ctx, k)
}
func (f storageFuncs) Delete(ctx context.Context, k string) error { return f.del(ctx, k) }
func (f storageFuncs) List(ctx context.Context, p, t string, n int) (module.ObjectPage, error) {
	return f.list(ctx, p, t, n)
}
func (f storageFuncs) PresignGet(ctx context.Context, k string, o module.PresignOptions) (string, error) {
	return f.presign(ctx, k, o)
}
func (f storageFuncs) Usage(ctx context.Context) (module.StorageUsage, error) { return f.usage(ctx) }
func (f storageFuncs) SealAndDelete(ctx context.Context, k string) error {
	if f.seal == nil {
		return module.ErrStorageSealUnsupported
	}
	return f.seal(ctx, k)
}

// sealDatasets wraps Deps.Datasets for plugin id (R2): Catalog keeps the ids covered by the approved
// capabilities.datasets_read, Query answers ErrNotFound for any other id before the registry runs it. The
// registry still checks the actor's permissions on every call.
func (m *Manager) sealDatasets(id string, r module.DatasetRegistry) module.DatasetRegistry {
	catalog, query := r.Catalog, r.Query
	allowed := func(ds string) bool { return module.MatchCapability(m.Capabilities(id).DatasetsRead, ds) }
	return datasetsFuncs{
		catalog: func(ctx context.Context) ([]module.DatasetSpec, error) {
			all, err := catalog(ctx)
			out := make([]module.DatasetSpec, 0, len(all))
			for _, s := range all {
				if allowed(s.ID) {
					out = append(out, s)
				}
			}
			return out, err
		},
		query: func(ctx context.Context, ds string, q module.DatasetQuery) (*module.DatasetResult, error) {
			if !allowed(ds) { // not a violation: plugins pass ids chosen by their users (reports); same answer as unknown
				return nil, fmt.Errorf("dataset %q not in capabilities.datasets_read: %w", ds, module.ErrNotFound)
			}
			return query(ctx, ds, q)
		},
	}
}

type datasetsFuncs struct {
	catalog func(context.Context) ([]module.DatasetSpec, error)
	query   func(context.Context, string, module.DatasetQuery) (*module.DatasetResult, error)
}

func (f datasetsFuncs) Catalog(ctx context.Context) ([]module.DatasetSpec, error) {
	return f.catalog(ctx)
}
func (f datasetsFuncs) Query(ctx context.Context, id string, q module.DatasetQuery) (*module.DatasetResult, error) {
	return f.query(ctx, id, q)
}

// SealDirectory wraps each reader of a module.Directory in a closure-only adapter (PR-10, same rule as the other
// sealed Deps fields); nil readers stay nil.
func SealDirectory(d module.Directory) module.Directory {
	var out module.Directory
	if u := d.Users; u != nil {
		out.Users = dirUsersFuncs{get: u.Get, many: u.GetMany, search: u.Search, page: u.Page}
	}
	if g := d.Groups; g != nil {
		out.Groups = dirGroupsFuncs{get: g.Get, many: g.GetMany, search: g.Search, page: g.Page}
	}
	if m := d.Memberships; m != nil {
		out.Memberships = dirMembershipsFuncs{members: m.MembersPage, groups: m.UserGroupsPage, has: m.HasMember}
	}
	return out
}

type dirUsersFuncs struct {
	get    func(context.Context, uuid.UUID) (module.DirectoryUser, error)
	many   func(context.Context, []uuid.UUID) (map[uuid.UUID]module.DirectoryUser, error)
	search func(context.Context, string, module.PageRequest) (module.Page[module.DirectoryUser], error)
	page   func(context.Context, module.PageRequest) (module.Page[module.DirectoryUser], error)
}

func (f dirUsersFuncs) Get(ctx context.Context, id uuid.UUID) (module.DirectoryUser, error) {
	return f.get(ctx, id)
}
func (f dirUsersFuncs) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]module.DirectoryUser, error) {
	return f.many(ctx, ids)
}
func (f dirUsersFuncs) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	return f.search(ctx, q, p)
}
func (f dirUsersFuncs) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryUser], error) {
	return f.page(ctx, p)
}

type dirGroupsFuncs struct {
	get    func(context.Context, uuid.UUID) (module.DirectoryGroup, error)
	many   func(context.Context, []uuid.UUID) (map[uuid.UUID]module.DirectoryGroup, error)
	search func(context.Context, string, module.PageRequest) (module.Page[module.DirectoryGroup], error)
	page   func(context.Context, module.PageRequest) (module.Page[module.DirectoryGroup], error)
}

func (f dirGroupsFuncs) Get(ctx context.Context, id uuid.UUID) (module.DirectoryGroup, error) {
	return f.get(ctx, id)
}
func (f dirGroupsFuncs) GetMany(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]module.DirectoryGroup, error) {
	return f.many(ctx, ids)
}
func (f dirGroupsFuncs) Search(ctx context.Context, q string, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	return f.search(ctx, q, p)
}
func (f dirGroupsFuncs) Page(ctx context.Context, p module.PageRequest) (module.Page[module.DirectoryGroup], error) {
	return f.page(ctx, p)
}

type dirMembershipsFuncs struct {
	members func(context.Context, uuid.UUID, module.PageRequest) (module.Page[module.GroupMembership], error)
	groups  func(context.Context, uuid.UUID, module.PageRequest) (module.Page[module.GroupMembership], error)
	has     func(context.Context, uuid.UUID, uuid.UUID) (bool, error)
}

func (f dirMembershipsFuncs) MembersPage(ctx context.Context, g uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return f.members(ctx, g, p)
}
func (f dirMembershipsFuncs) UserGroupsPage(ctx context.Context, u uuid.UUID, p module.PageRequest) (module.Page[module.GroupMembership], error) {
	return f.groups(ctx, u, p)
}
func (f dirMembershipsFuncs) HasMember(ctx context.Context, g, u uuid.UUID) (bool, error) {
	return f.has(ctx, g, u)
}

type coreStatsFuncs struct {
	audit  func(context.Context, module.StatsRange) ([]module.AuditDayCount, error)
	logins func(context.Context, module.StatsRange) ([]module.LoginDayCount, error)
}

func (f coreStatsFuncs) AuditRange(ctx context.Context, r module.StatsRange) ([]module.AuditDayCount, error) {
	return f.audit(ctx, r)
}
func (f coreStatsFuncs) LoginsRange(ctx context.Context, r module.StatsRange) ([]module.LoginDayCount, error) {
	return f.logins(ctx, r)
}

// Workspaces hands out the per-plugin scratch directories (go/internal/platform/workspace implements it).
type Workspaces interface {
	For(id string) module.Workspace
	Purge(id string) error
}

// SetWorkspaces wires Deps.Workspace (plan v2 A5): Seal gives each plugin its own, and a plugin that is disabled,
// tripped, failed or missing has its directory removed at the next Refresh.
func (m *Manager) SetWorkspaces(w Workspaces) { m.ws = w }

// IsActivePlugin reports whether id is a compiled plugin that is active now (the predicate of the workspace sweep).
func (m *Manager) IsActivePlugin(id string) bool { return m.IsPlugin(id) && m.Active(id) }

func (m *Manager) purgeInactiveWorkspaces() {
	if m.ws == nil {
		return
	}
	for _, id := range m.order {
		if !m.Active(id) {
			if err := m.ws.Purge(id); err != nil {
				m.log.Warn("plugin workspace purge failed", "plugin", id, "err", err)
			}
		}
	}
}

// sealWorkspace wraps a module.Workspace in a closure-only adapter (same rule as the other sealed Deps fields).
func sealWorkspace(w module.Workspace) module.Workspace {
	return workspaceFuncs{create: w.Create, app: w.Append, open: w.Open, stat: w.Stat, list: w.List, mkdir: w.MkdirAll,
		remove: w.Remove, usage: w.Usage}
}

type workspaceFuncs struct {
	create, app func(string) (io.WriteCloser, error)
	open        func(string) (io.ReadCloser, error)
	stat        func(string) (module.WorkspaceEntry, error)
	list        func(string) ([]module.WorkspaceEntry, error)
	mkdir       func(string) error
	remove      func(string) error
	usage       func() module.WorkspaceUsage
}

func (f workspaceFuncs) Create(n string) (io.WriteCloser, error) { return f.create(n) }
func (f workspaceFuncs) Append(n string) (io.WriteCloser, error) { return f.app(n) }
func (f workspaceFuncs) Open(n string) (io.ReadCloser, error)    { return f.open(n) }
func (f workspaceFuncs) Stat(n string) (module.WorkspaceEntry, error) {
	return f.stat(n)
}
func (f workspaceFuncs) List(n string) ([]module.WorkspaceEntry, error) { return f.list(n) }
func (f workspaceFuncs) MkdirAll(n string) error                        { return f.mkdir(n) }
func (f workspaceFuncs) Remove(n string) error                          { return f.remove(n) }
func (f workspaceFuncs) Usage() module.WorkspaceUsage                   { return f.usage() }

type machineFuncs struct {
	require func(context.Context, pgx.Tx, module.MachineIntent) (module.MachineRef, error)
	create  func(context.Context, pgx.Tx, module.EnrollmentIntent) (module.EnrollmentRef, error)
	revoke  func(context.Context, pgx.Tx, module.EnrollmentIntent) error
}

func (f machineFuncs) RequireInTx(ctx context.Context, tx pgx.Tx, i module.MachineIntent) (module.MachineRef, error) {
	return f.require(ctx, tx, i)
}
func (f machineFuncs) CreateEnrollmentInTx(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) (module.EnrollmentRef, error) {
	return f.create(ctx, tx, i)
}
func (f machineFuncs) RevokeInTx(ctx context.Context, tx pgx.Tx, i module.EnrollmentIntent) error {
	return f.revoke(ctx, tx, i)
}
