package webkit

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
)

// ConnBudget is the Postgres connection plan of the whole deployment (Q2, docs/PERF.md "Sizing"), computed at serve
// start from config and the compiled plugins, and compared with what the server and the app role allow.
type ConnBudget struct {
	Replicas    int            // db.expected_replicas (Helm: replicaCount or autoscaling.maxReplicas, + maxSurge)
	PrivacyPool int            // separate webkit_privacy pool when its DSN is configured
	CorePool    int            // db.max_conns
	Listen      int            // dedicated LISTEN connections per pod (jobs wake-up, + plugin state when plugins exist)
	PluginPools map[string]int // effective limits.db_pool per plugin
	TrustedPool int            // the part of PluginPools opened as the app role (trusted plugins, R-M1)
	Reserved    int            // db.reserved_conns: migrate Job, partitions CronJob, psql
	// From the server: max_connections minus superuser_reserved_connections and reserved_connections, and the
	// CONNECTION LIMIT of the app role (-1 = none).
	ServerLimit int
	RoleLimit   int
}

// PerPod is the connections one replica may open: core pool + LISTEN + the privacy pool + every plugin pool.
func (b ConnBudget) PerPod() int {
	n := b.CorePool + b.Listen + b.PrivacyPool
	for _, p := range b.PluginPools {
		n += p
	}
	return n
}

// Total is replicas × PerPod + Reserved, the planned peak against max_connections.
func (b ConnBudget) Total() int { return b.Replicas*b.PerPod() + b.Reserved }

// RoleTotal is what the app role itself opens (core pool + LISTEN + trusted plugins' pools per pod; the pools of
// isolated plugins log in as their own roles).
func (b ConnBudget) RoleTotal() int { return b.Replicas * (b.CorePool + b.Listen + b.TrustedPool) }

// Ratio is the larger of Total/ServerLimit and RoleTotal/RoleLimit (0 when the server limits are unknown).
func (b ConnBudget) Ratio() float64 {
	r := 0.0
	if b.ServerLimit > 0 {
		r = float64(b.Total()) / float64(b.ServerLimit)
	}
	if b.RoleLimit >= 0 {
		rr := 1e9 // CONNECTION LIMIT 0: nothing fits
		if b.RoleLimit > 0 {
			rr = float64(b.RoleTotal()) / float64(b.RoleLimit)
		}
		r = max(r, rr)
	}
	return r
}

func (b ConnBudget) String() string {
	var plug []string
	sum := 0
	for id, n := range b.PluginPools {
		plug = append(plug, fmt.Sprintf("%s=%d", id, n))
		sum += n
	}
	slices.Sort(plug)
	s := fmt.Sprintf("%d replicas x (max_conns %d + listen %d + privacy pool %d + plugin pools %d [%s]) + reserved %d = %d of %d usable server connections",
		b.Replicas, b.CorePool, b.Listen, b.PrivacyPool, sum, strings.Join(plug, " "), b.Reserved, b.Total(), b.ServerLimit)
	if b.RoleLimit >= 0 {
		s += fmt.Sprintf("; app role %d of CONNECTION LIMIT %d", b.RoleTotal(), b.RoleLimit)
	}
	return s
}

// Check returns a warning above 80% and an error above 100% (unless allowOvercommit, then a warning).
func (b ConnBudget) Check(allowOvercommit bool) (warning string, err error) {
	r := b.Ratio()
	switch {
	case r > 1 && !allowOvercommit:
		return "", fmt.Errorf("db connection budget exceeded (%.0f%%): %s; lower db.max_conns / plugins.max_db_pool / replicas, "+
			"raise max_connections, put PgBouncer in front, or set db.allow_overcommit=true (docs/PERF.md \"Sizing\")", 100*r, b)
	case r > 0.8:
		return fmt.Sprintf("db connection budget at %.0f%% (warn > 80%%): %s", 100*r, b), nil
	}
	return "", nil
}

// connBudget computes the plan from config and the compiled plugins, and reads the server limits.
func (a *App) connBudget(ctx context.Context) (ConnBudget, error) {
	b := ConnBudget{Replicas: a.cfg.DB.ExpectedReplicas, CorePool: a.cfg.DB.MaxConns, Listen: 1,
		Reserved: a.cfg.DB.ReservedConns, PluginPools: map[string]int{}, RoleLimit: -1}
	if a.cfg.DB.PrivacyURL != "" {
		for _, c := range a.comps {
			if _, ok := c.mod.(*privacy.Module); ok {
				b.PrivacyPool += privacy.PoolMaxConns
			}
		}
	}
	if a.hasPlugins() {
		b.Listen++ // LISTEN webkit_plugins
		for _, c := range a.comps {
			p, ok := c.mod.(module.Plugin)
			if !ok || !c.plugin {
				continue
			}
			m, err := module.ParseManifest(p.Manifest())
			if err != nil {
				continue // the plugin fails at Build; it opens no pool
			}
			if m.EffectiveIsolation() == module.IsolationRemote {
				continue // R1: remote has no pool here (a trusted plugin has its own capped pool on the core role, R-M1)
			}
			b.PluginPools[m.ID] = a.pluginDBPool(m)
			if a.pluginIsolation(m.ID) == module.IsolationTrusted {
				b.TrustedPool += b.PluginPools[m.ID]
			}
		}
	}
	if a.pool == nil {
		return b, nil
	}
	var maxConns, superRes, res int
	err := a.pool.QueryRow(ctx, `SELECT current_setting('max_connections')::int,
		current_setting('superuser_reserved_connections')::int,
		coalesce(nullif(current_setting('reserved_connections', true), '')::int, 0),
		coalesce((SELECT rolconnlimit FROM pg_roles WHERE rolname = current_user), -1)`).Scan(&maxConns, &superRes, &res, &b.RoleLimit)
	if err != nil {
		return b, err
	}
	b.ServerLimit = maxConns - superRes - res
	return b, nil
}

// checkConnBudget logs the plan, exports it and refuses to start above 100% (Q2).
func (a *App) checkConnBudget(ctx context.Context, export func(planned, limit, ratio float64)) error {
	b, err := a.connBudget(ctx)
	if err != nil {
		a.log.Warn("db connection budget: cannot read server limits", "err", err)
		return nil
	}
	if export != nil {
		export(float64(b.Total()), float64(b.ServerLimit), b.Ratio())
	}
	if pods := a.cfg.Int("plugins.max_pods", 10); len(b.PluginPools) > 0 && b.Replicas > pods {
		a.log.Warn("db.expected_replicas exceeds plugins.max_pods: plugin roles get CONNECTION LIMIT pool x max_pods + 2 at migrate time, "+
			"so the extra pods cannot open their plugin pools; raise plugins.max_pods and re-run migrate", "replicas", b.Replicas, "max_pods", pods)
	}
	warn, err := b.Check(a.cfg.DB.AllowOvercommit)
	if err != nil {
		return err
	}
	if warn != "" {
		if a.cfg.DB.AllowOvercommit && b.Ratio() > 1 {
			warn += " (db.allow_overcommit=true)"
		}
		a.log.Warn(warn)
	} else {
		a.log.Info("db connection budget", "plan", b.String(), "ratio", fmt.Sprintf("%.2f", b.Ratio()))
	}
	return nil
}

// checkSessionParams warns when the pool's sessions do not run with db.statement_timeout (SEC-20) or the G6 planner
// settings: a transaction pooler (PgBouncer) drops startup parameters (ignore_startup_parameters), so behind one they
// must be set on the app role instead (ALTER ROLE ... SET, docs/guides/pgbouncer.md).
func (a *App) checkSessionParams(ctx context.Context) {
	if a.pool == nil {
		return
	}
	var st, jit, pcm string
	if err := a.pool.QueryRow(ctx, `SELECT current_setting('statement_timeout'), current_setting('jit'), current_setting('plan_cache_mode')`).Scan(&st, &jit, &pcm); err != nil {
		return
	}
	want := a.cfg.DB.StatementTimeout
	if want <= 0 {
		want = 10 * time.Second
	}
	got, err := time.ParseDuration(pgDuration(st))
	if err != nil || got != want || jit != "off" || pcm != "force_custom_plan" {
		a.log.Error("db sessions do not carry the configured settings (startup parameters dropped by a connection pooler?): "+
			"set them on the app role, e.g. ALTER ROLE <app role> SET statement_timeout = '10s'; SET jit = off; SET plan_cache_mode = force_custom_plan "+
			"(docs/guides/pgbouncer.md)", "statement_timeout", st, "want", want.String(), "jit", jit, "plan_cache_mode", pcm)
	}
}

// pgDuration turns a SHOW value ("10s", "500ms", "1min", "0") into a Go duration string ("d" does not parse: a
// mismatch, which only means a warning).
func pgDuration(s string) string {
	switch {
	case s == "0":
		return "0s"
	case strings.HasSuffix(s, "min"):
		return strings.TrimSuffix(s, "in")
	}
	return s
}
