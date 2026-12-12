package webkit

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// newPluginIso returns the isolated plugin Deps builder (P2, plugin-contract §4): each plugin gets its own login role
// webkit_plugin_<id> and pool, core_api for writes to the core, an egress-allowlisted Deps.HTTP and Deps.Secrets.
func (a *App) newPluginIso() *pluginiso.Builder {
	mode, _ := db.ParseQueryExecMode(a.cfg.DB.QueryExecMode) // validated by config.Validate
	b := pluginiso.New(pluginiso.Config{MainURL: a.cfg.DB.URL, DeployEnv: a.cfg.App.DeployEnv,
		StatementTimeout: a.cfg.DB.StatementTimeout, QueryExecMode: mode,
		MaxConnIdleTime: a.cfg.Duration("plugins.db_pool_idle_time", 2*time.Minute), MaxConnLifetime: a.cfg.DB.MaxConnLifetime,
		Ceilings: a.pluginGuardCeilings()})
	metrics.SetPluginPoolSource(b.PoolStats)
	return b
}

// wirePluginObligations points the core privacy, iam and dataio components at the plugin pools: a plugin's AnonymizeProvider runs
// as privacy.JobAnonymizePlugin on its own pool, never in the core transaction (its tables belong to its role).
// A plugin without a pool (it failed to connect) still gets the job, which retries until the pool is up.
func (a *App) wirePluginObligations() {
	if a.core == nil {
		return
	}
	lookup := a.pluginTx
	if a.core.privacy != nil {
		a.core.privacy.SetPluginTx(lookup)
	}
	if a.core.iam != nil && a.core.iam.Service() != nil { // P5: OwnershipProvider.Transfer of plugins (IAM-04)
		a.core.iam.Service().PluginTx = lookup
	}
	if a.core.dataio != nil { // P5: ImportKind commits of plugins (CSV-01)
		a.core.dataio.SetPluginTx(lookup)
	}
}

// pluginTx returns the TxRunner of plugin mod's own pool (nil while it has none) and whether mod is a plugin.
func (a *App) pluginTx(mod string) (module.TxRunner, bool) {
	if !a.isPluginModule(mod) {
		return nil, false
	}
	b, ok := a.pluginDeps.(*pluginiso.Builder)
	if !ok { // SharedDeps fallback: the plugin runs on the core pool anyway
		return a.deps.Tx, true
	}
	if p := b.Pool(mod); p != nil {
		return a.pm().DrainingTx(db.Tx{Pool: p}), true // P7: queued plugin audit entries chained after the commit
	}
	return nil, true
}

func (a *App) isPluginModule(name string) bool {
	for _, c := range a.comps {
		if c.plugin && c.mod.Name() == name {
			return true
		}
	}
	return false
}

// pluginGuardCeilings are the core ceilings of the plugin DB session guards (Q2): db.statement_timeout,
// plugins.max_lock_timeout (10s), plugins.max_idle_in_transaction_timeout (60s), server.request_timeout.
func (a *App) pluginGuardCeilings() pluginiso.GuardCeilings {
	return pluginiso.GuardCeilings{StatementTimeout: a.cfg.DB.StatementTimeout,
		LockTimeout:     a.cfg.Duration("plugins.max_lock_timeout", 10*time.Second),
		IdleInTxTimeout: a.cfg.Duration("plugins.max_idle_in_transaction_timeout", time.Minute),
		RequestTimeout:  a.requestTimeout()}
}

// pluginDBPool is limits.db_pool after the core ceiling plugins.max_db_pool (same rule as the plugin runtime).
func (a *App) pluginDBPool(m *module.PluginManifest) int {
	ceil := a.cfg.Int("plugins.max_db_pool", 8)
	n := m.Limits.DBPool
	if n <= 0 {
		n = plugins.DefaultDBPool
	}
	return min(n, ceil)
}

// provisionPlugins runs at migrate time, after every plugin schema is migrated: it creates or updates the login
// role of each compiled plugin, its grants on core_api and its own schema, and its core.plugin_grants allowlists
// (pluginiso.Provision). The migrate role needs CREATEROLE (docs/runbook.md); the app role never runs this.
func (a *App) provisionPlugins(ctx context.Context) error {
	for _, c := range a.comps {
		// Only modules registered with UsePlugin: a plugin type wired with Use (tests, single-binary apps) is a plain
		// module on the core pool and gets no role.
		p, ok := c.mod.(module.Plugin)
		if !ok || !c.plugin {
			continue
		}
		g, pw, err := a.pluginGrants(p)
		if err != nil {
			return err
		}
		if err := pluginiso.Provision(ctx, a.pool, g, pw); err != nil {
			return err
		}
	}
	return nil
}

// pluginGrants derives the migrate-time grants and the DB password of plugin p from its manifest.
func (a *App) pluginGrants(p module.Plugin) (pluginiso.Grants, string, error) {
	m, err := module.ParseManifest(p.Manifest())
	if err != nil {
		return pluginiso.Grants{}, "", fmt.Errorf("plugin %s: manifest: %w", p.Name(), err)
	}
	pw, err := pluginiso.Password(m.ID, a.cfg.App.DeployEnv, os.Getenv)
	if err != nil {
		return pluginiso.Grants{}, "", err
	}
	g := pluginiso.GrantsFor(m, p, a.pluginDBPool(m))
	g.MaxPods = a.cfg.Int("plugins.max_pods", 10)
	g.AuditMaxPending = a.cfg.Int("plugins.audit_max_pending", 10000)
	g.Guards = pluginiso.Guards(m.Limits, a.pluginGuardCeilings()) // Q2: role statement/lock/idle-in-tx timeouts
	return g, pw, nil
}
