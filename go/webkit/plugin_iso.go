package webkit

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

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
		Ceilings: a.pluginGuardCeilings(), Integrations: a.pm().Integration, PluginIDs: a.pm().IDs})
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
	if a.pluginIsolation(mod) == module.IsolationTrusted { // R1: the core role; R-M1: its own capped pool
		if b, ok := a.pluginDeps.(*pluginiso.Builder); ok {
			if p := b.Pool(mod); p != nil {
				return db.Tx{Pool: p}, true
			}
		}
		return a.deps.Tx, true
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

// pluginIsolation is the effective isolation of compiled plugin name ("" when it is not a plugin). R-H1 (review of
// wave R): `isolation: trusted` in the compiled manifest is not enough. A plugin runs trusted (migrations as the
// migrate role, the core role for its pool) only when that manifest is approved: its approval hash equals the
// committed plugins.capabilities.json (App.PluginGitApprovals, approval_mode git) or the approved hash recorded in
// core.plugins (an earlier deploy's approval of the same manifest, which covers isolation). Otherwise it runs
// isolated (own role, plugin migration guard): a plugin.yaml flipped to trusted without that review gains nothing.
// The decision is taken once per process.
func (a *App) pluginIsolation(name string) string {
	a.isoMu.Lock()
	defer a.isoMu.Unlock()
	if v, ok := a.isoCache[name]; ok {
		return v
	}
	var m *module.PluginManifest
	if a.plugins != nil {
		if p := a.plugins.Get(name); p != nil {
			m = p.Manifest
		}
	}
	if m == nil {
		for _, c := range a.comps {
			if p, ok := c.mod.(module.Plugin); ok && c.plugin && c.mod.Name() == name {
				if pm, err := module.ParseManifest(p.Manifest()); err == nil {
					m = pm
				}
			}
		}
	}
	if m == nil {
		return ""
	}
	iso := m.EffectiveIsolation()
	if iso == module.IsolationTrusted && !a.trustedApproved(m) {
		a.log.Warn("plugin declares isolation: trusted without an approval of that manifest (committed "+
			"plugins.capabilities.json or core.plugins); it runs isolated", "plugin", name)
		iso = module.IsolationIsolated
	}
	if a.isoCache == nil {
		a.isoCache = map[string]string{}
	}
	a.isoCache[name] = iso
	return iso
}

// trustedApproved: the trusted manifest m is git-approved by this build, or its approval hash is the approved one in
// core.plugins.
func (a *App) trustedApproved(m *module.PluginManifest) bool {
	hash := m.ApprovalHash()
	if m.EffectiveApprovalMode() != module.ApprovalGit {
		return false
	}
	if a.plugins != nil && a.plugins.GitHash(m.ID) == hash {
		return true
	}
	if a.pool == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var approved string
	if err := a.pool.QueryRow(ctx, `SELECT approved_capabilities_hash FROM core.plugins WHERE id = $1`, m.ID).Scan(&approved); err != nil {
		return false
	}
	return approved == hash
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
		n = plugins.TierDBPool(m.EffectiveTier(), ceil) // R1: the tier's default
	}
	return min(n, ceil)
}

// provisionPlugins runs at migrate time, after every plugin schema is migrated: it creates or updates the login
// role of each compiled plugin, its grants on core_api and its own schema, and its core.plugin_grants allowlists
// (pluginiso.Provision). The migrate role needs CREATEROLE (docs/en/runbook.md); the app role never runs this.
func (a *App) provisionPlugins(ctx context.Context) error {
	for _, c := range a.comps {
		// Only modules registered with UsePlugin: a plugin type wired with Use (tests, single-binary apps) is a plain
		// module on the core pool and gets no role.
		p, ok := c.mod.(module.Plugin)
		if !ok || !c.plugin || a.pluginIsolation(p.Name()) != module.IsolationIsolated {
			continue // R1: (approved) trusted plugins use the core role, remote ones have no database role here
		}
		g, pw, err := a.pluginGrants(p)
		if err != nil {
			return err
		}
		if err := a.recordUnapprovedTrusted(ctx, p); err != nil {
			return err
		}
		if err := pluginiso.Provision(ctx, a.pool, g, pw); err != nil {
			return err
		}
	}
	// R1: plugin_read grants of the recorded pairs, per plugin state and approval (no-op before the first start).
	if _, err := pluginiso.ApplyPluginRead(ctx, a.pool); err != nil {
		return err
	}
	// PR-04: core_api privileges of every plugin role, including roles of plugins no longer in this build.
	return pluginiso.ApplyCoreAPI(ctx, a.pool, "")
}

// recordUnapprovedTrusted writes the core.plugins row of a plugin that declares isolation: trusted without an approval and
// has no row yet: without one the database would read "first start, approved by the deploy" (core.plugin_caller) and the
// plugin's Init, which runs before plugins.Sync, would have every capability it declares (external review #7, 1.1).
func (a *App) recordUnapprovedTrusted(ctx context.Context, p module.Plugin) error {
	m, err := module.ParseManifest(p.Manifest())
	if err != nil || m.EffectiveIsolation() != module.IsolationTrusted {
		return err
	}
	_, err = a.pool.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash,
		approved_capabilities) VALUES ($1, $2, 'pending_approval', $3, '', '{}') ON CONFLICT (id) DO NOTHING`, m.ID, m.DefaultEnabled, m.Version)
	return err
}

// pluginProvisioning is plugins.provisioning (R1, plugin-contract §R.6): "managed" (default) or "external".
func (a *App) pluginProvisioning() (string, error) {
	switch v := a.cfg.String("plugins.provisioning", "managed"); v {
	case "managed", "external":
		return v, nil
	default:
		return "", fmt.Errorf("plugins.provisioning: %q must be managed or external", v)
	}
}

// PluginProvisionSQL returns the DBA script of every isolated plugin of this build (R1, plugins.provisioning:
// external): roles, CONNECTION LIMIT, ALTER ROLE guards and search_path, grants. `server migrate --plugin-sql
// <file|->` writes it; no database connection is needed (database and migrate role come from db.migrate_url).
func (a *App) PluginProvisionSQL() (string, error) {
	a.installCore()
	var gs []pluginiso.Grants
	for _, c := range a.comps {
		p, ok := c.mod.(module.Plugin)
		if !ok || !c.plugin || a.pluginIsolation(p.Name()) != module.IsolationIsolated {
			continue
		}
		m, err := module.ParseManifest(p.Manifest())
		if err != nil {
			return "", fmt.Errorf("plugin %s: manifest: %w", p.Name(), err)
		}
		g := a.pluginGrantsFor(m, p)
		gs = append(gs, g)
	}
	dsn := a.cfg.DB.MigrateURL
	if dsn == "" {
		dsn = a.cfg.DB.URL
	}
	dbname, migrateRole := "webkit", ""
	if pc, err := pgx.ParseConfig(dsn); err == nil {
		dbname, migrateRole = pc.Database, pc.User
	}
	appRole := ""
	if pc, err := pgx.ParseConfig(a.cfg.DB.URL); err == nil && pc.User != migrateRole {
		appRole = pc.User
	}
	return pluginiso.ProvisionSQL(gs, dbname, migrateRole, appRole)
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
	mode, err := a.pluginProvisioning()
	if err != nil {
		return pluginiso.Grants{}, "", err
	}
	g := a.pluginGrantsFor(m, p)
	g.External = mode == "external"
	return g, pw, nil
}

// pluginGrantsFor derives the migrate-time grants of plugin p from its manifest m.
func (a *App) pluginGrantsFor(m *module.PluginManifest, p module.Plugin) pluginiso.Grants {
	g := pluginiso.GrantsFor(m, p, a.pluginDBPool(m))
	g.MaxPods = a.cfg.Int("plugins.max_pods", 10)
	g.AuditMaxPending = a.cfg.Int("plugins.audit_max_pending", 10000)
	g.Guards = pluginiso.Guards(m.Limits, a.pluginGuardCeilings()) // Q2: role statement/lock/idle-in-tx timeouts
	return g
}
