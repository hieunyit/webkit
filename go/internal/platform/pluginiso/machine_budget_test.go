package pluginiso_test

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// poolCounter counts what one pool sends while on: statements (BEGIN/COMMIT/ROLLBACK apart), statements sent outside
// a transaction (each is its own transaction), commits and rollbacks. Every traced call is one round trip.
type poolCounter struct {
	on                                 atomic.Bool
	mu                                 sync.Mutex
	stmts, auto, begins, commits, rbks int
	sqls                               map[string]int
}

func (c *poolCounter) TraceQueryStart(ctx context.Context, conn *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if !c.on.Load() {
		return ctx
	}
	s := strings.ToUpper(strings.TrimSpace(d.SQL))
	idle := conn.PgConn().TxStatus() == 'I'
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case s == "BEGIN" || strings.HasPrefix(s, "BEGIN "):
		c.begins++
	case s == "COMMIT":
		c.commits++
	case s == "ROLLBACK":
		c.rbks++
	default:
		c.stmts++
		if idle {
			c.auto++
		}
		if c.sqls == nil {
			c.sqls = map[string]int{}
		}
		f := strings.Join(strings.Fields(d.SQL), " ")
		c.sqls[f[:min(len(f), 70)]]++
	}
	return ctx
}

func (*poolCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type poolCount struct{ stmts, auto, begins, commits, rbks int }

func (c *poolCounter) take() (poolCount, map[string]int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := poolCount{c.stmts, c.auto, c.begins, c.commits, c.rbks}
	sqls := c.sqls
	c.stmts, c.auto, c.begins, c.commits, c.rbks, c.sqls = 0, 0, 0, 0, 0, nil
	return n, sqls
}

// xacts: one per autocommit statement plus one per COMMIT (pg_stat_database.xact_commit).
func (n poolCount) xacts() int      { return n.auto + n.commits }
func (n poolCount) roundTrips() int { return n.stmts + n.begins + n.commits + n.rbks }

// groupScope is a plugin scope provider reading the plugin's own pool once per Get, like CronHub's group provider.
type groupScope struct {
	pool   *pgxpool.Pool
	parent map[uuid.UUID]uuid.UUID // set before the requests of a test
}

func (groupScope) Kind() string       { return "group" }
func (groupScope) Label() module.I18n { return module.I18n{"en": "Group"} }
func (s groupScope) Get(ctx context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	var got uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT $1::uuid`, id).Scan(&got); err != nil {
		return nil, err
	}
	info := &module.ScopeInfo{ID: got}
	if p, ok := s.parent[got]; ok {
		info.ParentID = &p
	}
	return info, nil
}
func (groupScope) List(context.Context, string, int) ([]module.ScopeInfo, error) { return nil, nil }
func (groupScope) Condition(string, []uuid.UUID, int) (string, []any)            { return "false", nil }

type budget struct {
	host, plugin, core *poolCounter
	m                  *machineHarness
	parent             map[uuid.UUID]uuid.UUID // group scope parents (groupScope)
}

// newBudget is the machine harness with the router's guard (rbac.Service.Check with the plugin's scope provider on
// its pool) and a counter on every pool: host (authentication, proofs, RBAC), plugin, core (audit drain).
func newBudget(t *testing.T) *budget {
	t.Helper()
	return newBudgetWith(t, "")
}

// newBudgetWith is newBudget with manifest limits for the plugin.
func newBudgetWith(t *testing.T, limits string) *budget {
	t.Helper()
	b := &budget{host: &poolCounter{}, plugin: &poolCounter{}, core: &poolCounter{}}
	g := newGateWith(t, gateOpts{pluginTracer: b.plugin, hostTracer: b.host, limits: limits})
	cfg := g.core.Config()
	cfg.ConnConfig.Tracer = b.core
	core, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(core.Close)
	g.audit.DB = core // the drain runs on the core pool
	b.m = newMachineHarnessWith(t, g)
	authz := rbac.NewService(g.svc.DB, nil, nil)
	b.parent = map[uuid.UUID]uuid.UUID{}
	authz.RegisterScope(pid, groupScope{pool: g.b.Pool(pid), parent: b.parent})
	b.m.guard = authz
	g.mgr.SetAuditDrain(g.audit.DrainPlugin)
	g.mgr.SetAuditPending(g.audit.PluginPending)
	loop, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); g.mgr.RunAuditLoop(loop) }() // as Manager.Run does
	t.Cleanup(func() { stop(); <-done })
	return b
}

type requestCost struct {
	host, plugin, core poolCount
	sqls               map[string]int
}

func (c requestCost) xacts() int {
	return c.host.xacts() + c.plugin.xacts() + c.core.xacts()
}

func (c requestCost) roundTrips() int {
	return c.host.roundTrips() + c.plugin.roundTrips() + c.core.roundTrips()
}

func (c requestCost) String() string {
	keys := make([]string, 0, len(c.sqls))
	for k := range c.sqls {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	f := func(name string, n poolCount) {
		fmt.Fprintf(&b, " %s{stmts=%d auto=%d begin=%d commit=%d rollback=%d}", name, n.stmts, n.auto, n.begins, n.commits, n.rbks)
	}
	fmt.Fprintf(&b, "xacts=%d round_trips=%d", c.xacts(), c.roundTrips())
	f("host", c.host)
	f("plugin", c.plugin)
	f("core", c.core)
	for _, k := range keys {
		fmt.Fprintf(&b, "\n  %d x %s", c.sqls[k], k)
	}
	return b.String()
}

// measure sends n runner requests and returns the total cost; settle waits for background work (deferred drain).
func (b *budget) measure(t *testing.T, cred credential, n int, settle func()) requestCost {
	t.Helper()
	for _, c := range []*poolCounter{b.host, b.plugin, b.core} {
		c.take()
		c.on.Store(true)
	}
	for range n {
		if code := b.m.status(t, "p2iso/claim", cred.token, &cred.cert, nil); code != 200 {
			t.Fatalf("request: %d", code)
		}
	}
	if settle != nil {
		settle()
	}
	var out requestCost
	out.sqls = map[string]int{}
	for _, p := range []struct {
		c   *poolCounter
		dst *poolCount
		tag string
	}{{b.host, &out.host, "host"}, {b.plugin, &out.plugin, "plugin"}, {b.core, &out.core, "core"}} {
		p.c.on.Store(false)
		n, sqls := p.c.take()
		*p.dst = n
		for k, v := range sqls {
			out.sqls[p.tag+": "+k] += v
		}
	}
	return out
}

// settleDrain waits until the drain loop has chained every queued entry of the plugin; it returns the entries queued
// when it started and the time they took.
func (b *budget) settleDrain(t *testing.T) (backlog int, took time.Duration) {
	t.Helper()
	start := time.Now()
	deadline := start.Add(60 * time.Second)
	for first := true; ; first = false {
		var n int
		if err := b.m.g.core.QueryRow(t.Context(), `SELECT count(*) FROM core.audit_plugin_pending WHERE plugin_id = $1`, pid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if first {
			backlog = n
		}
		if n == 0 {
			return backlog, time.Since(start)
		}
		if time.Now().After(deadline) {
			rows, _ := b.m.g.core.Query(t.Context(), `SELECT state || ' ' || coalesce(wait_event_type,'') || ' ' || coalesce(wait_event,'') || ' ' ||
				left(query, 80) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()`)
			act, _ := pgx.CollectRows(rows, pgx.RowTo[string])
			t.Fatalf("%d plugin audit entries still queued; sessions: %q", n, act)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestMachineRequestBudget counts, per runner request (machine route, as the webkit router serves it: authentication,
// route guard, plugin transaction with RequireInTx), the statements, round trips and transactions on every pool, with
// and without one plugin audit entry (docs/PERF.md, "Gộp transaction của request máy"). Before S11-MFOLD: 5 (6 with the
// audit entry) transactions and 8 (19) round trips per request; now 2 transactions and 4 (5) round trips on the
// request path, and the audit drain on the drain loop.
func TestMachineRequestBudget(t *testing.T) {
	for _, withAudit := range []bool{false, true} {
		t.Run(fmt.Sprintf("audit=%v", withAudit), func(t *testing.T) {
			b := newBudget(t)
			cred := b.m.exchange(t, false)
			b.m.inTx = func(ctx context.Context, tx pgx.Tx) error {
				if !withAudit {
					return nil
				}
				return b.m.g.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.note", TargetType: "runner"})
			}
			for range 5 { // warm the statement caches of the pooled connections
				if code := b.m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
					t.Fatalf("warmup: %d", code)
				}
			}
			b.settleDrain(t)
			const n = 10
			start := time.Now()
			c := b.measure(t, cred, n, func() { b.settleDrain(t) })
			ticks := int(time.Since(start)/time.Second) + 1 // the drain loop also runs every second
			t.Logf("BUDGET audit=%v n=%d total: %s", withAudit, n, c)
			domain := 0
			if withAudit {
				domain = n // core_api.audit_append
			}
			// Host: one autocommit statement (authentication + ticket). Plugin: BEGIN, machine_require, the domain
			// statements, COMMIT. Nothing else on the request path.
			if c.host != (poolCount{stmts: n, auto: n}) {
				t.Errorf("host pool: %+v, want %d autocommit statements", c.host, n)
			}
			if c.plugin != (poolCount{stmts: n + domain, begins: n, commits: n}) {
				t.Errorf("plugin pool: %+v, want %d transactions of %d statements", c.plugin, n, 1+domain/n)
			}
			if got := c.host.xacts() + c.plugin.xacts(); got != 2*n {
				t.Errorf("request path: %d transactions for %d requests, want 2 each", got, n)
			}
			if got := c.host.roundTrips() + c.plugin.roundTrips(); got != (4*n + domain) {
				t.Errorf("request path: %d round trips for %d requests, want %d", got, n, 4*n+domain)
			}
			// The drain runs on the drain loop, off the request path: at most a drain and a queue count per request
			// (sequential requests here; under concurrency one drain chains the entries of many), plus the loop's pass
			// every second.
			if c.core.xacts() > 2*domain+ticks || (!withAudit && c.core.xacts() > ticks) {
				t.Errorf("audit drain: %+v", c.core)
			}
			if t.Failed() {
				t.Log(c)
			}
		})
	}
}
