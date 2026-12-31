package pluginiso

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Config configures the per-plugin Deps builder.
type Config struct {
	MainURL          string              // the app's DB URL (plugin DSNs are derived from it)
	DeployEnv        string              // app.deploy_env: dev envs may derive plugin passwords (see Password)
	StatementTimeout time.Duration       // plugin pool statement_timeout (default db.DefaultStatementTimeout)
	Getenv           func(string) string // default os.Getenv
	Egress           EgressOptions       // timeouts, body cap and test seams; Rules come from each manifest
	// Integrations is the effective integration policy source of Deps.Integrations (A4, plugins.Manager.Integration);
	// nil = every integration request is refused.
	Integrations IntegrationSource
	// Q2: pool shape of every plugin pool (see PoolOptions): exec mode of db.query_exec_mode, idle/lifetime.
	QueryExecMode   pgx.QueryExecMode
	MaxConnIdleTime time.Duration // default 2m
	MaxConnLifetime time.Duration // default 30m (+ jitter)
	// Ceilings bound the per-plugin session guards (Guards); the pool sends the plugin's statement_timeout.
	Ceilings GuardCeilings
	// PluginIDs returns the ids of every plugin of the build: Deps.Secrets refuses a name in the env namespace of a
	// plugin whose id extends the reader's (COR-06). nil = only the reader's own namespace is checked.
	PluginIDs func() []string
	// Tracer, when set, observes every query of every plugin pool (tests count statements per request).
	Tracer pgx.QueryTracer
}

// Builder builds plugin-scoped module.Deps (plugin-contract §4) and owns the plugin pools. Pools stay open while a
// plugin is disabled, failed at runtime or tripped: the data obligations (PersonalData, Anonymize, retention jobs,
// audit forward) keep running on them. Close releases them at shutdown.
type Builder struct {
	cfg Config

	mu        sync.Mutex
	pools     map[string]*pgxpool.Pool
	closeDone chan struct{}

	syncMu   sync.Mutex
	syncDone bool
}

// New returns a Builder.
func New(cfg Config) *Builder {
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	if cfg.StatementTimeout <= 0 {
		cfg.StatementTimeout = db.DefaultStatementTimeout
	}
	return &Builder{cfg: cfg, pools: map[string]*pgxpool.Pool{}}
}

// subscriptionLister is implemented by the core jobs service (event type -> subscription names of this build).
type subscriptionLister interface {
	Subscriptions() map[string][]string
}

// Build returns base with DB, Tx, Audit, Events, Jobs, Notify, Users, HTTP and Secrets replaced by implementations scoped to
// plugin id: its own login role and pool (dbPool conns), core_api for every write to the core, the core_api.users_public
// view for Users (or ErrPermissionDenied without core_read users_public), egress allowlist, declared secrets.
// An error (no password, the role cannot log in, the role is privileged) marks the plugin failed. The capabilities
// are m's; the app uses BuildWith with the approved set (P7, review H3).
func (b *Builder) Build(ctx context.Context, id string, m *module.PluginManifest, dbPool int, base module.Deps) (module.Deps, error) {
	if m == nil {
		return base, errors.New("pluginiso: nil manifest")
	}
	caps := m.Capabilities
	return b.BuildWith(ctx, id, m, dbPool, base, func() module.Capabilities { return caps })
}

// BuildWith is Build with the effective capabilities read from caps on every call (the manifest narrowed to the
// approved set, plugins.Manager.Capabilities): core_read, egress, secrets and notify follow an approval without a
// restart, and a capability added by an update but not approved yet is refused (P7, review H3). The pool and its
// guards come from the manifest limits.
func (b *Builder) BuildWith(ctx context.Context, id string, m *module.PluginManifest, dbPool int, base module.Deps,
	caps func() module.Capabilities) (module.Deps, error) {
	if m == nil || caps == nil {
		return base, errors.New("pluginiso: nil manifest")
	}
	auditor, ok := base.Audit.(PluginAuditor)
	if !ok {
		return base, fmt.Errorf("pluginiso: plugin %s: the core audit service (%T) cannot write plugin entries", id, base.Audit)
	}
	pool, err := b.pool(ctx, id, dbPool, b.Guards(m.Limits).StatementTimeout)
	if err != nil {
		return base, err
	}
	if err := b.syncSubscriptions(ctx, base); err != nil {
		return base, err
	}
	d := base
	d.DB, d.Tx = pool, db.Tx{Pool: pool}
	// P7 (review C2): the core audit service is captured by a closure, never stored in a field a plugin can reach.
	d.Audit = auditFunc(func(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
		return auditor.InTxPlugin(ctx, tx, id, e)
	})
	ev := Events{ID: id, Pool: pool}
	if bs, ok := base.Events.(interface {
		SetBatchHandler(string, int, int, func(context.Context, []module.Event) error)
	}); ok {
		ev.Batch = bs.SetBatchHandler
	}
	d.Events = ev
	d.Jobs = Jobs{ID: id, Pool: pool}
	d.Notify = Notify{ID: id, Pool: pool, EnabledFn: func() bool { return caps().Notify }}
	d.Users = Users{Pool: pool, Caps: func() []string { return caps().CoreRead }}
	// PR-10: the Directory SDK and CoreStats on the plugin's own pool (its role's grants decide), checked first against
	// the approved core_read.
	sdk := NewDirectorySDK(pool, func() []string { return caps().CoreRead })
	if base.Clock != nil {
		sdk.Now = base.Clock.Now
	}
	d.Directory, d.CoreStats = sdk.Directory(), sdk.Stats()
	eo := b.cfg.Egress
	eo.Rules = nil
	for _, r := range m.Capabilities.Egress {
		eo.Rules = append(eo.Rules, EgressRule{Host: r.Host, Ports: r.Ports, AllowPrivate: privateHost(r.Host)})
	}
	eo.Allow = func(host string, port int) bool { return egressAllowed(caps().Egress, host, port) }
	d.HTTP = module.NewHTTPClient(NewHTTPClient(id, eo))
	d.Secrets = Secrets{ID: id, DeclaredFn: func() []string { return caps().Secrets }, Getenv: b.cfg.Getenv, PluginIDs: b.cfg.PluginIDs}
	d.Integrations = b.integrations(id, m)
	return d, nil
}

// BuildTrusted returns base (the core Deps: core role, core audit/events/jobs already wrapped with the capability
// checks of plugins.SharedDeps) with the egress-allowlisted Deps.HTTP and the declared Deps.Secrets of plugin id: a
// trusted plugin (plugin-contract §R.2) shares the core's database access but not an open network. R-M1: DB and Tx are
// the plugin's own pool **on the core role** (app DSN), capped at dbPool connections (the tier's db_pool after the
// core ceiling), so a trusted plugin's slow queries cannot take the core pool's connections; JOIN, FK and one
// transaction with core.* work as for a core module.
func (b *Builder) BuildTrusted(ctx context.Context, id string, m *module.PluginManifest, dbPool int, base module.Deps,
	caps func() module.Capabilities) (module.Deps, error) {
	pool, err := b.trustedPool(ctx, id, dbPool, b.Guards(m.Limits).StatementTimeout)
	if err != nil {
		return base, err
	}
	base.DB, base.Tx = pool, db.Tx{Pool: pool}
	// Plan v2 A3: the Directory SDK of a trusted plugin answers from core.* on this pool (the core role) with the
	// statements of the core_api functions (DirectorySDK.Direct), after the check of the approved core_read. It needs no
	// EXECUTE on core_api (the functions belong to the migrate role and stay that way) and no new privilege. CoreStats
	// stays nil: the statistics functions refuse a core role; trusted code uses Deps.Datasets.
	sdk := NewTrustedDirectorySDK(pool, func() []string { return caps().CoreRead })
	base.Directory, base.CoreStats = sdk.Directory(), nil
	eo := b.cfg.Egress
	eo.Rules = nil
	for _, r := range m.Capabilities.Egress {
		eo.Rules = append(eo.Rules, EgressRule{Host: r.Host, Ports: r.Ports, AllowPrivate: privateHost(r.Host)})
	}
	eo.Allow = func(host string, port int) bool { return egressAllowed(caps().Egress, host, port) }
	base.HTTP = module.NewHTTPClient(NewHTTPClient(id, eo))
	base.Secrets = Secrets{ID: id, DeclaredFn: func() []string { return caps().Secrets }, Getenv: b.cfg.Getenv, PluginIDs: b.cfg.PluginIDs}
	base.Integrations = b.integrations(id, m)
	return base, nil
}

// trustedPool opens (once) the capped pool of trusted plugin id on the app's DSN (core role).
func (b *Builder) trustedPool(ctx context.Context, id string, size int, statementTimeout time.Duration) (*pgxpool.Pool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closeDone != nil {
		return nil, errors.New("pluginiso: builder closed")
	}
	if p, ok := b.pools[id]; ok {
		return p, nil
	}
	o := PoolOptions{MaxConns: int32(max(size, 1)), StatementTimeout: statementTimeout, QueryExecMode: b.cfg.QueryExecMode,
		MaxConnIdleTime: b.cfg.MaxConnIdleTime, MaxConnLifetime: b.cfg.MaxConnLifetime}
	p, err := db.ConnectWithOptions(ctx, b.cfg.MainURL, o.dbOptions())
	if err != nil {
		return nil, fmt.Errorf("pluginiso: trusted plugin %s: connect: %w", id, err)
	}
	b.pools[id] = p
	return p, nil
}

type auditFunc func(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error

func (f auditFunc) InTx(ctx context.Context, tx pgx.Tx, e module.AuditEntry) error {
	return f(ctx, tx, e)
}

// egressAllowed: host:port is covered by one of the (approved) egress rules.
func egressAllowed(rules []module.EgressRule, host string, port int) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, r := range rules {
		h := strings.ToLower(r.Host)
		wildcard := strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:]) && len(host) > len(h)-1
		if h != host && !wildcard {
			continue
		}
		ports := r.Ports
		if len(ports) == 0 {
			ports = []int{443}
		}
		if slices.Contains(ports, port) {
			return true
		}
	}
	return false
}

// privateHost: an egress rule naming localhost or a cluster-local service is an explicit declaration that the plugin
// talks to a private address (loopback/private ranges then pass the dial check; cloud metadata never does).
func privateHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	return h == "localhost" || strings.HasSuffix(h, ".svc") || strings.HasSuffix(h, ".svc.cluster.local") ||
		strings.HasSuffix(h, ".cluster.local")
}

// Guards are the DB session guards of a plugin with these manifest limits (Q2): Config.Ceilings, the statement
// ceiling defaulting to Config.StatementTimeout. The migrate job sets the same values on the role.
func (b *Builder) Guards(l module.PluginLimits) DBGuards {
	c := b.cfg.Ceilings
	if c.StatementTimeout <= 0 {
		c.StatementTimeout = b.cfg.StatementTimeout
	}
	return Guards(l, c)
}

func (b *Builder) pool(ctx context.Context, id string, size int, statementTimeout time.Duration) (*pgxpool.Pool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closeDone != nil {
		return nil, errors.New("pluginiso: builder closed")
	}
	if p, ok := b.pools[id]; ok {
		return p, nil
	}
	dsn, err := URL(id, b.cfg.MainURL, b.cfg.DeployEnv, b.cfg.Getenv)
	if err != nil {
		return nil, err
	}
	p, err := OpenPool(ctx, id, dsn, PoolOptions{MaxConns: int32(max(size, 1)), StatementTimeout: statementTimeout,
		QueryExecMode: b.cfg.QueryExecMode, MaxConnIdleTime: b.cfg.MaxConnIdleTime, MaxConnLifetime: b.cfg.MaxConnLifetime,
		Tracer: b.cfg.Tracer})
	if err != nil {
		return nil, err
	}
	b.pools[id] = p
	return p, nil
}

// Pool returns the pool of plugin id (nil before Build).
func (b *Builder) Pool(id string) *pgxpool.Pool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pools[id]
}

// Stats implements plugins.DepsBuilder: the pool snapshot of plugin id (nil when the plugin has no pool).
func (b *Builder) Stats(id string) *plugins.PoolStats {
	p := b.Pool(id)
	if p == nil {
		return nil
	}
	s := p.Stat()
	return &plugins.PoolStats{Acquired: s.AcquiredConns(), Idle: s.IdleConns(), Max: s.MaxConns(),
		WaitCount: s.EmptyAcquireCount(), WaitDuration: s.EmptyAcquireWaitTime()}
}

// IDs lists the plugins with an open pool.
func (b *Builder) IDs() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.pools))
	for id := range b.pools {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// Close detaches every pool once. pgx cannot interrupt Close, so the caller's
// deadline bounds only the wait. Later callers may join the same drain.
func (b *Builder) Close(ctx context.Context) error {
	b.mu.Lock()
	done := b.closeDone
	if done == nil {
		done = make(chan struct{})
		b.closeDone = done
		pools := b.pools
		b.pools = nil
		b.mu.Unlock()

		var wg sync.WaitGroup
		for _, p := range pools {
			wg.Go(p.Close)
		}
		if len(pools) == 0 {
			close(done)
		} else {
			go func() { wg.Wait(); close(done) }()
		}
	} else {
		b.mu.Unlock()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		// A completed drain takes precedence over an expired worker budget.
		select {
		case <-done:
			return nil
		default:
			return ctx.Err()
		}
	}
}

// syncSubscriptions writes this build's event subscriptions to core.event_subscriptions (core pool), once, so
// core_api.publish_event fans plugin events out to them.
func (b *Builder) syncSubscriptions(ctx context.Context, base module.Deps) error {
	b.syncMu.Lock()
	defer b.syncMu.Unlock()
	if b.syncDone {
		return nil
	}
	l, ok := base.Events.(subscriptionLister)
	if !ok || base.DB == nil {
		b.syncDone = true
		return nil
	}
	if err := SyncSubscriptions(ctx, base.DB, l.Subscriptions()); err != nil {
		return err
	}
	b.syncDone = true
	return nil
}

// SyncSubscriptions replaces core.event_subscriptions with subs (event type -> subscription names) in one
// transaction on the core pool. During a rolling upgrade the last pod to start wins; both builds normally register
// the same subscriptions, and a delivery to a subscription a pod does not know fails and is retried by another pod.
func SyncSubscriptions(ctx context.Context, pool *pgxpool.Pool, subs map[string][]string) error {
	var types, names []string
	for t, ns := range subs {
		for _, n := range ns {
			types, names = append(types, t), append(names, n)
		}
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM core.event_subscriptions s
			WHERE NOT EXISTS (SELECT 1 FROM unnest($1::text[], $2::text[]) AS n(t, s) WHERE n.t = s.event_type AND n.s = s.subscription)`,
			types, names); err != nil {
			return fmt.Errorf("pluginiso: sync subscriptions: %w", err)
		}
		_, err := tx.Exec(ctx, `INSERT INTO core.event_subscriptions (event_type, subscription)
			SELECT t, s FROM unnest($1::text[], $2::text[]) AS n(t, s) ON CONFLICT DO NOTHING`, types, names)
		if err != nil {
			return fmt.Errorf("pluginiso: sync subscriptions: %w", err)
		}
		return nil
	})
}

// PoolStats returns the snapshot of every plugin pool (source of webkit_plugin_db_pool_* and webkit_db_pool_*{plugin}).
func (b *Builder) PoolStats() []metrics.PluginPoolStat {
	var out []metrics.PluginPoolStat
	for _, id := range b.IDs() {
		if p := b.Pool(id); p != nil {
			st := p.Stat() // Q2: full snapshot for webkit_db_pool_*{plugin}
			out = append(out, metrics.PluginPoolStat{Plugin: id, Acquired: float64(st.AcquiredConns()), Idle: float64(st.IdleConns()),
				Max: float64(st.MaxConns()), Stat: st})
		}
	}
	return out
}
