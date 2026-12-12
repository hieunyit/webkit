package webkit

import (
	"context"
	"database/sql"
	"io/fs"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
)

// Migrate runs core migrations first, then each module's own, in Use order.
// Each schema has its own goose table <schema>.goose_db_version. Requires a.pool (set by Run or SetPool).
func (a *App) Migrate(ctx context.Context) error {
	sdb := stdlib.OpenDBFromPool(a.pool)
	defer func() { _ = sdb.Close() }() // wraps the shared pool; close error is irrelevant
	if err := up(ctx, sdb, "core", migrations.Core()); err != nil {
		return err
	}
	for _, c := range a.comps {
		if c.core {
			continue
		}
		if fsys := c.mod.Migrations(); fsys != nil {
			if err := up(ctx, sdb, c.mod.Name(), fsys); err != nil {
				return err
			}
		}
	}
	return nil
}

func up(ctx context.Context, sdb *sql.DB, schema string, fsys fs.FS) error {
	return migrations.Up(ctx, sdb, schema, fsys)
}
