package webkit

import (
	"context"
	"database/sql"
	"io/fs"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/module"
)

// Migrate runs core migrations first, then each module's own, in Use order.
// Each schema has its own goose table <schema>.goose_db_version. Requires a.pool (set by Run or SetPool).
func (a *App) Migrate(ctx context.Context) error {
	sdb := stdlib.OpenDBFromPool(a.pool)
	defer func() { _ = sdb.Close() }()                   // wraps the shared pool; close error is irrelevant
	lockDB := stdlib.OpenDB(*a.pool.Config().ConnConfig) // its own connection: a small pool must not run out because of it
	defer func() { _ = lockDB.Close() }()
	release, err := migrations.Exclusive(ctx, lockDB, "migrations")
	if err != nil {
		return err
	}
	defer release()
	if err := up(ctx, sdb, "core", migrations.Core()); err != nil {
		return err
	}
	for _, c := range a.comps {
		if c.core {
			continue
		}
		fsys := c.mod.Migrations()
		if fsys == nil {
			continue
		}
		if p, ok := c.mod.(module.Plugin); ok && c.plugin {
			switch a.pluginIsolation(p.Name()) {
			case module.IsolationTrusted: // R1: migrated like a core module, as the migrate role
				if err := up(ctx, sdb, c.mod.Name(), fsys); err != nil {
					return err
				}
				continue
			case module.IsolationRemote: // R1: out of process, its own database
				continue
			}
			// P7 (review C1): a plugin's migrations run logged in as its own role, never as the migrate role.
			if err := a.migratePlugin(ctx, p, fsys); err != nil {
				return err
			}
			continue
		}
		if err := up(ctx, sdb, c.mod.Name(), fsys); err != nil {
			return err
		}
	}
	return a.provisionPlugins(ctx) // P2: plugin login roles, grants, core_api allowlists
}

// migratePlugin runs the migrations of plugin p as webkit_plugin_<id> (pluginiso.MigrateAsPlugin, P7).
func (a *App) migratePlugin(ctx context.Context, p module.Plugin, fsys fs.FS) error {
	g, pw, err := a.pluginGrants(p)
	if err != nil {
		return err
	}
	return pluginiso.MigrateAsPlugin(ctx, a.pool, g, pw, fsys, pluginiso.MigrateFuncs{
		EnsureVersionTable: migrations.EnsureVersionTable, Up: migrations.UpPlugin})
}

func up(ctx context.Context, sdb *sql.DB, schema string, fsys fs.FS) error {
	return migrations.Up(ctx, sdb, schema, fsys)
}
