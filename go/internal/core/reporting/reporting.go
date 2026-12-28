// Package reporting is the dataset registry (R2, docs/en/guides/reporting.md): it collects the module.DatasetProvider
// of every component (Extensions.Datasets), serves them in-process (Deps.Datasets) and over HTTP (GET /datasets,
// POST /datasets/{dataset_id}:query), and contributes the core datasets (core.users_by_status, core.logins_daily,
// core.audit_daily, core.jobs, core.plugins).
//
// Every query goes through the same path: the dataset must exist and its module be active (plugin gate); the actor in
// ctx must hold every spec permission (system-wide, or on some scope for a Scoped dataset; RowLevelPermission
// system-wide for row-level output); the query is validated and normalized against the spec (allowlisted names,
// typed filter values, time range and row ceilings); the provider runs under the spec timeout with panic recovery and
// a registry-wide concurrency cap; its result must have exactly the requested columns and at most Limit rows.
package reporting

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	logx "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// MaxConcurrent is the number of dataset queries running at once across the process (all actors, all datasets);
// further queries wait for a slot until their own timeout.
const MaxConcurrent = 8

// MaxPerActor is the number of dataset queries one actor runs at once (review R-M3): an actor's further queries
// queue on the actor's own slots, so one user's slow queries hold at most MaxPerActor of the MaxConcurrent process
// slots and never starve other users. GET /datasets and :query are also rate limited per actor (ratelimit.DatasetsRule).
const MaxPerActor = 2

// CacheTTL is how long a result is reused for the same actor and the same normalized query (see Service.cached).
const CacheTTL = 15 * time.Second

const cacheMax = 512

type entry struct {
	module string
	spec   module.DatasetSpec
	prov   module.DatasetProvider
}

// Service is the registry; it implements module.DatasetRegistry.
type Service struct {
	DB    *pgxpool.Pool
	Authz module.Authz
	Clock module.Clock
	// Plugins hides the datasets of plugins that are not enabled. nil = none.
	Plugins plugingate.Gate

	mu     sync.RWMutex
	byID   map[string]*entry
	scopes []scopeKind // every ScopeProvider (core.audit_daily narrows by them)
	sem    chan struct{}

	amu    sync.Mutex
	actors map[string]*actorSlots // per-actor slots, removed when idle

	cmu     sync.Mutex
	cache   map[string]cacheItem
	expiry  list.List        // keys in insertion order (all entries have the same TTL), guarded by cmu
	pending map[string]*fill // in-flight cache fills, guarded by cmu
}

// scopeKind is a ScopeProvider: audit events carry its module in scope_module and its kind in scope_kind.
type scopeKind struct{ module, kind string }

type cacheItem struct {
	pos *list.Element
	res *module.DatasetResult
	exp time.Time
}

var _ module.DatasetRegistry = (*Service)(nil)

func newService() *Service {
	return &Service{byID: map[string]*entry{}, sem: make(chan struct{}, MaxConcurrent), actors: map[string]*actorSlots{},
		cache: map[string]cacheItem{}, pending: map[string]*fill{}}
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

// register adds the datasets of one component. An invalid or duplicate spec of a core component or plain module is
// an error (startup fails); a plugin's is logged and skipped (the startup capability check reports undeclared ids).
func (s *Service) register(mod string, isPlugin bool, provs []module.DatasetProvider) error {
	for _, p := range provs {
		spec := p.Dataset()
		err := spec.Validate()
		if err == nil && s.byID[spec.ID] != nil {
			err = fmt.Errorf("dataset %s is registered twice (%s, %s)", spec.ID, s.byID[spec.ID].module, mod)
		}
		prefix := mod + "."
		if mod == "reporting" {
			prefix = "core."
		}
		if err == nil && !strings.HasPrefix(spec.ID, prefix) {
			err = fmt.Errorf("dataset %s must be named %s<name>", spec.ID, prefix)
		}
		if err != nil {
			if isPlugin {
				logx.FromContext(context.Background()).Error("plugin dataset skipped", "plugin", mod, "err", err.Error())
				continue
			}
			return err
		}
		s.byID[spec.ID] = &entry{module: mod, spec: spec, prov: p}
	}
	return nil
}

// active reports whether the dataset's module is live.
func (s *Service) active(e *entry) bool { return plugingate.Active(s.Plugins, e.module) }

// Catalog implements module.DatasetRegistry: the datasets the actor may query, sorted by id.
func (s *Service) Catalog(ctx context.Context) ([]module.DatasetSpec, error) {
	if _, ok := module.ActorFrom(ctx); !ok {
		return nil, &module.PermissionError{Permission: "authenticated"}
	}
	s.mu.RLock()
	all := make([]*entry, 0, len(s.byID))
	for _, e := range s.byID {
		all = append(all, e)
	}
	s.mu.RUnlock()
	out := []module.DatasetSpec{}
	for _, e := range all {
		if !s.active(e) {
			continue
		}
		if _, err := s.authorize(ctx, e.spec, false); err != nil {
			continue
		}
		out = append(out, e.spec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Spec returns the spec of dataset id when the actor may query it (the catalog entry).
func (s *Service) Spec(ctx context.Context, id string) (module.DatasetSpec, error) {
	e, err := s.lookup(id)
	if err != nil {
		return module.DatasetSpec{}, err
	}
	if _, err := s.authorize(ctx, e.spec, false); err != nil {
		return module.DatasetSpec{}, err
	}
	return e.spec, nil
}

func (s *Service) lookup(id string) (*entry, error) {
	s.mu.RLock()
	e := s.byID[id]
	s.mu.RUnlock()
	if e == nil || !s.active(e) {
		return nil, fmt.Errorf("dataset %q: %w", id, module.ErrNotFound)
	}
	return e, nil
}

// authorize checks the spec permissions for the actor in ctx. global is true when every permission is held
// system-wide (the result does not depend on the actor's scopes, so it may be cached).
func (s *Service) authorize(ctx context.Context, spec module.DatasetSpec, rowLevel bool) (global bool, err error) {
	if _, ok := module.ActorFrom(ctx); !ok {
		return false, &module.PermissionError{Permission: spec.Permissions[0]}
	}
	if s.Authz == nil {
		return false, errors.New("reporting: authz not configured")
	}
	global = true
	for _, p := range spec.Permissions {
		if s.Authz.Check(ctx, p, nil) == nil {
			continue
		}
		global = false
		if !spec.Scoped || !s.anyScope(ctx, p) {
			return false, &module.PermissionError{Permission: p}
		}
	}
	if rowLevel {
		if err := s.Authz.Check(ctx, spec.RowLevelPermission, nil); err != nil {
			return false, &module.PermissionError{Permission: spec.RowLevelPermission}
		}
	}
	return global, nil
}

// anyScope reports perm held on at least one scope (rbac.Service.HasAnyScopePermission when available, else
// ScopeFilter over the registered scope kinds).
func (s *Service) anyScope(ctx context.Context, perm string) bool {
	if a, ok := s.Authz.(interface {
		HasAnyScopePermission(context.Context, string) (bool, error)
	}); ok {
		yes, err := a.HasAnyScopePermission(ctx, perm)
		return err == nil && yes
	}
	s.mu.RLock()
	kinds := slices.Clone(s.scopes)
	s.mu.RUnlock()
	for _, k := range kinds {
		if set, err := s.Authz.ScopeFilter(ctx, perm, k.kind); err == nil && (set.All || len(set.IDs) > 0) {
			return true
		}
	}
	return false
}

// Query implements module.DatasetRegistry.
func (s *Service) Query(ctx context.Context, id string, q module.DatasetQuery) (*module.DatasetResult, error) {
	res, _, err := s.query(ctx, id, q)
	return res, err
}

// query is Query that also returns the normalized query (time range applied).
func (s *Service) query(ctx context.Context, id string, q module.DatasetQuery) (*module.DatasetResult, module.DatasetQuery, error) {
	e, err := s.lookup(id)
	if err != nil {
		return nil, q, err
	}
	global, err := s.authorize(ctx, e.spec, q.RowLevel)
	if err != nil {
		return nil, q, err
	}
	nq, err := e.spec.Normalize(q, s.now())
	if err != nil {
		return nil, q, err
	}
	// Cache only results that cannot depend on the actor's scopes or carry rows: the permission check above runs on
	// every call, so a revoked actor is refused at once; only the numbers may be up to CacheTTL old.
	key := ""
	if global && !nq.RowLevel && !e.spec.NoCache {
		key = cacheKey(ctx, id, nq)
		s.cmu.Lock()
		res := s.cached(key)
		s.cmu.Unlock()
		if res != nil {
			return res, nq, nil
		}
	}
	qctx, cancel := context.WithTimeout(ctx, e.spec.EffectiveTimeout())
	defer cancel()
	if key != "" {
		res, err := s.runCached(qctx, e, nq, key)
		return res, nq, err
	}
	res, err := s.run(qctx, e, nq)
	return res, nq, err
}

// fill is one in-flight cache fill. res and err are written by the leader before done is closed.
type fill struct {
	done chan struct{}
	res  *module.DatasetResult
	err  error
}

// runCached coalesces concurrent identical queries: the first caller (leader) runs the provider and every concurrent
// caller waits for and shares the leader's result or error for that fill. There are no serial retries; the next
// caller after the fill ended starts a new one.
func (s *Service) runCached(ctx context.Context, e *entry, q module.DatasetQuery, key string) (*module.DatasetResult, error) {
	s.cmu.Lock()
	if res := s.cached(key); res != nil {
		s.cmu.Unlock()
		return res, nil
	}
	if ctx.Err() != nil {
		s.cmu.Unlock()
		return nil, apierr.Unavailable(1).WithDetail("The dataset query was canceled or timed out")
	}
	if f := s.pending[key]; f != nil {
		s.cmu.Unlock()
		select {
		case <-f.done:
			return f.res, f.err
		case <-ctx.Done():
			return nil, apierr.Unavailable(1).WithDetail("The dataset query was canceled or timed out")
		}
	}
	f := &fill{done: make(chan struct{})}
	s.pending[key] = f
	s.cmu.Unlock()

	res, err := s.run(ctx, e, q)

	s.cmu.Lock()
	if err == nil {
		s.store(key, res)
	}
	f.res, f.err = res, err
	delete(s.pending, key)
	close(f.done)
	s.cmu.Unlock()
	return res, err
}

func (s *Service) run(qctx context.Context, e *entry, q module.DatasetQuery) (res *module.DatasetResult, err error) {
	release, err := s.acquireActor(qctx)
	if err != nil {
		return nil, err
	}
	defer release()
	select {
	case s.sem <- struct{}{}:
		defer func() { <-s.sem }()
	case <-qctx.Done():
		return nil, apierr.Unavailable(1)
	}
	defer func() {
		if v := recover(); v != nil {
			if r, ok := s.Plugins.(plugingate.PanicReporter); ok && s.Plugins.IsPlugin(e.module) {
				r.RecordPanic(e.module, "dataset", v)
			} else {
				logx.FromContext(qctx).Error("dataset provider panicked", "module", e.module, "dataset", e.spec.ID, "panic", fmt.Sprint(v))
			}
			res, err = nil, apierr.Internal(fmt.Errorf("dataset %s: provider panicked", e.spec.ID))
		}
	}()
	res, err = e.prov.Query(qctx, q)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(qctx.Err(), context.DeadlineExceeded) {
			return nil, apierr.Unavailable(1).WithDetail("The dataset query timed out")
		}
		return nil, err
	}
	if err := checkResult(e.spec, q, res); err != nil {
		logx.FromContext(qctx).Error("dataset provider returned an invalid result", "module", e.module, "dataset", e.spec.ID, "err", err.Error())
		return nil, apierr.Internal(err)
	}
	return res, nil
}

type actorSlots struct {
	ch   chan struct{}
	refs int
}

// acquireActor takes one of the actor's MaxPerActor slots, waiting (in arrival order of the channel) until ctx ends.
func (s *Service) acquireActor(ctx context.Context) (func(), error) {
	a, _ := module.ActorFrom(ctx)
	key := a.SubjectType + ":" + a.ID.String()
	s.amu.Lock()
	sl := s.actors[key]
	if sl == nil {
		sl = &actorSlots{ch: make(chan struct{}, MaxPerActor)}
		s.actors[key] = sl
	}
	sl.refs++
	s.amu.Unlock()
	done := func() {
		s.amu.Lock()
		if sl.refs--; sl.refs == 0 {
			delete(s.actors, key)
		}
		s.amu.Unlock()
	}
	select {
	case sl.ch <- struct{}{}:
		return func() { <-sl.ch; done() }, nil
	case <-ctx.Done():
		done()
		return nil, apierr.Unavailable(1).WithDetail("Too many dataset queries in progress for this user")
	}
}

// checkResult enforces the contract on the provider's output: the requested columns in order, at most Limit rows of
// that width. A provider cannot add a column (e.g. an e-mail) the query did not ask for.
func checkResult(spec module.DatasetSpec, q module.DatasetQuery, res *module.DatasetResult) error {
	if res == nil {
		return fmt.Errorf("dataset %s: nil result", spec.ID)
	}
	if q.RowLevel { // one row per object: still only declared dimensions and metrics (review: no undeclared column)
		for _, c := range res.Columns {
			d, isDim := spec.Dimension(c.Name)
			m, isMetric := spec.Metric(c.Name)
			okDim := isDim && c.Role == "dimension" && c.Type == d.Type
			okMetric := isMetric && c.Role == "metric" && c.Type == m.Type
			if !okDim && !okMetric {
				return fmt.Errorf("dataset %s: row-level column %q is not a declared dimension or metric", spec.ID, c.Name)
			}
		}
	} else if !slices.Equal(spec.Columns(q), res.Columns) {
		return fmt.Errorf("dataset %s: result columns do not match the query", spec.ID)
	}
	if len(res.Rows) > q.Limit {
		return fmt.Errorf("dataset %s: %d rows above the limit %d", spec.ID, len(res.Rows), q.Limit)
	}
	for _, r := range res.Rows {
		if len(r) != len(res.Columns) {
			return fmt.Errorf("dataset %s: row width %d, want %d", spec.ID, len(r), len(res.Columns))
		}
	}
	if res.Rows == nil {
		res.Rows = [][]any{}
	}
	return nil
}

func cacheKey(ctx context.Context, id string, q module.DatasetQuery) string {
	a, _ := module.ActorFrom(ctx)
	b, _ := json.Marshal(q)
	sum := sha256.Sum256(append([]byte(a.SubjectType+":"+a.ID.String()+"|"+id+"|"), b...))
	return hex.EncodeToString(sum[:])
}

// cached must be called with cmu held.
func (s *Service) cached(key string) *module.DatasetResult {
	it, ok := s.cache[key]
	if !ok {
		return nil
	}
	if !s.now().Before(it.exp) {
		s.expiry.Remove(it.pos)
		delete(s.cache, key)
		return nil
	}
	return it.res
}

// store must be called with cmu held.
func (s *Service) store(key string, r *module.DatasetResult) {
	// Only evict for a new key, recycling the earliest expiry first (including expired entries).
	if old, ok := s.cache[key]; ok {
		s.expiry.Remove(old.pos)
	} else if len(s.cache) >= cacheMax {
		delete(s.cache, s.expiry.Remove(s.expiry.Front()).(string))
	}
	s.cache[key] = cacheItem{pos: s.expiry.PushBack(key), res: r, exp: s.now().Add(CacheTTL)}
}

// Module is the core reporting component.
type Module struct {
	module.Base
	svc *Service
}

// New returns the reporting component.
func New() *Module { return &Module{svc: newService()} }

// Component returns the reporting component as a module.Module.
func Component() module.Module { return New() }

func (m *Module) Name() string { return "reporting" }
func (m *Module) IsCore()      {}

// Service returns the registry.
func (m *Module) Service() *Service { return m.svc }

// SetPluginGate implements plugingate.Aware.
func (m *Module) SetPluginGate(g plugingate.Gate) { m.svc.Plugins = g }

// Provide implements module.ServiceProvider: Deps.Datasets is the registry (sealed per plugin by the plugin runtime).
func (m *Module) Provide(d *module.Deps) error {
	d.Datasets = m.svc
	return nil
}

// Extensions contributes the core datasets.
func (m *Module) Extensions() module.Extensions {
	return module.Extensions{Datasets: coreDatasets(m.svc)}
}

// SetRegistry implements module.RegistryAware.
func (m *Module) SetRegistry(r module.Registry) error {
	plugin := map[string]bool{}
	for _, mod := range r.Modules {
		if _, ok := mod.(module.Plugin); ok {
			plugin[mod.Name()] = true
		}
	}
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	m.svc.byID = map[string]*entry{}
	m.svc.scopes = nil
	for _, ext := range r.Extensions {
		for _, sp := range ext.Scope {
			if k := (scopeKind{module: ext.Module, kind: sp.Kind()}); !slices.Contains(m.svc.scopes, k) {
				m.svc.scopes = append(m.svc.scopes, k)
			}
		}
		if err := m.svc.register(ext.Module, plugin[ext.Module], ext.Datasets); err != nil {
			return err
		}
	}
	return nil
}

// Init implements module.Module.
func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc.DB, m.svc.Authz, m.svc.Clock = d.DB, d.Authz, d.Clock
	return nil
}

// Routes implements module.Module. Both routes only need a session: the registry checks each dataset's permissions.
func (m *Module) Routes(r module.Router) {
	p := module.Authenticated()
	r.GET("/datasets", m.handleCatalog, p, module.Summary("List datasets"))
	r.POST("/datasets/{dataset_id}:query", m.handleQuery, p, module.Summary("Query a dataset"))
}

// DatasetInfo is one catalog entry of GET /datasets.
type DatasetInfo struct {
	module.DatasetSpec
	Module    string `json:"module"`
	TimeoutMS int64  `json:"timeout_ms"`
}

func (m *Module) info(s module.DatasetSpec) DatasetInfo {
	m.svc.mu.RLock()
	mod := ""
	if e := m.svc.byID[s.ID]; e != nil {
		mod = e.module
	}
	m.svc.mu.RUnlock()
	if mod == "reporting" {
		mod = "core"
	}
	if s.Metrics == nil {
		s.Metrics = []module.DatasetMetric{}
	}
	if s.Dimensions == nil {
		s.Dimensions = []module.DatasetDimension{}
	}
	if s.Filters == nil {
		s.Filters = []module.DatasetFilter{}
	}
	if s.MaxRows <= 0 {
		s.MaxRows = s.EffectiveMaxRows()
	}
	return DatasetInfo{DatasetSpec: s, Module: mod, TimeoutMS: s.EffectiveTimeout().Milliseconds()}
}

func (m *Module) handleCatalog(w http.ResponseWriter, r *http.Request) {
	if _, err := httpx.RequireActor(r); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	specs, err := m.svc.Catalog(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := make([]DatasetInfo, 0, len(specs))
	for _, s := range specs {
		items = append(items, m.info(s))
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "datasets", items)
}

// QueryResult is the body of POST /datasets/{dataset_id}:query.
type QueryResult struct {
	DatasetID string `json:"dataset_id"`
	*module.DatasetResult
	From *time.Time `json:"start_at,omitempty"`
	To   *time.Time `json:"end_at,omitempty"`
}

func (m *Module) handleQuery(w http.ResponseWriter, r *http.Request) {
	if _, err := httpx.RequireActor(r); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id := chi.URLParam(r, "dataset_id")
	var q module.DatasetQuery
	if err := httpx.Decode(r, &q); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	res, nq, err := m.svc.query(r.Context(), id, q)
	if err != nil {
		httpx.Fail(w, r, HTTPError(err))
		return
	}
	out := QueryResult{DatasetID: id, DatasetResult: res, From: nq.From, To: nq.To}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, out)
}

// HTTPError maps registry errors to problem+json: a DatasetQueryError is 422 validation_failed with its pointer, a
// missing permission 403, an unknown dataset 404.
func HTTPError(err error) error {
	var qe *module.DatasetQueryError
	if errors.As(err, &qe) {
		return apierr.Validation(apierr.Field(qe.Pointer, qe.Code, qe.Message))
	}
	return apierr.From(err)
}
