package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

// Up applies fsys into schema (created if missing) with its own <schema>.goose_db_version table.
//
// R2: a module may also create objects in <schema>_api (the views a plugin exports for plugin_read, R.4); Up creates
// that schema too when a migration names it, so the same plugin also migrates as a plain module (app.Use, tests).
func Up(ctx context.Context, sdb *sql.DB, schema string, fsys fs.FS) error {
	api := schema != "core" && fsys != nil && namesAPISchema(schema, fsys)
	check := fsys
	if api {
		check = apiAsOwnSchema(schema, fsys)
	}
	if err := CheckModuleSchema(schema, check); err != nil {
		return err
	}
	if _, err := sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS `+schema); err != nil {
		return fmt.Errorf("schema %s: %w", schema, err)
	}
	if api {
		if _, err := sdb.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS `+schema+`_api`); err != nil {
			return fmt.Errorf("schema %s_api: %w", schema, err)
		}
	}
	store, err := database.NewStore(goose.DialectPostgres, schema+".goose_db_version")
	if err != nil {
		return err
	}
	// P7: a row of core.locks, not goose's advisory key (a plugin role could take that one, see rowLocker).
	p, err := goose.NewProvider("", sdb, concurrentIndexFS{fsys}, goose.WithStore(store), goose.WithLocker(newRowLocker(schema)), goose.WithAllowOutofOrder(true))
	if err != nil {
		return fmt.Errorf("%s: %w", schema, err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate %s: %w", schema, err)
	}
	return nil
}

// UpPlugin applies the migrations of a plugin on sdb, a connection logged in as the plugin's own role (P7,
// pluginiso.MigrateAsPlugin): CheckPluginSchema first, no CREATE SCHEMA (the migrate role created it) and no session
// lock (the caller holds core.locks 'plugins.migrate'; plugin roles cannot use the core's lock). The version table
// <schema>.goose_db_version must exist (EnsureVersionTable, as the migrate role).
func UpPlugin(ctx context.Context, sdb *sql.DB, schema string, fsys fs.FS) error {
	if err := CheckPluginSchema(schema, fsys); err != nil {
		return err
	}
	p, err := pluginProvider(sdb, schema, fsys)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate %s: %w", schema, err)
	}
	return nil
}

// EnsureVersionTable creates <schema>.goose_db_version (with goose's version 0 row) when missing, on sdb (the migrate
// role, which then owns it; the plugin role only gets DML on it while its migrations run).
func EnsureVersionTable(ctx context.Context, sdb *sql.DB, schema string, fsys fs.FS) error {
	p, err := pluginProvider(sdb, schema, fsys)
	if err != nil {
		return err
	}
	if _, err := p.GetDBVersion(ctx); err != nil {
		return fmt.Errorf("%s: version table: %w", schema, err)
	}
	return nil
}

func pluginProvider(sdb *sql.DB, schema string, fsys fs.FS) (*goose.Provider, error) {
	store, err := database.NewStore(goose.DialectPostgres, schema+".goose_db_version")
	if err != nil {
		return nil, err
	}
	p, err := goose.NewProvider("", sdb, concurrentIndexFS{fsys}, goose.WithStore(store), goose.WithAllowOutofOrder(true))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", schema, err)
	}
	return p, nil
}

// namesAPISchema reports whether a .sql file of fsys qualifies a name with "<schema>_api." (R2).
func namesAPISchema(schema string, fsys fs.FS) bool {
	re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(schema) + `_api"?\s*\.`)
	found := false
	_ = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".sql") || found {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		found = err == nil && re.Match(b)
		return nil
	})
	return found
}
