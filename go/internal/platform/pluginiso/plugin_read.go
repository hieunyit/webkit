package pluginiso

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// recordPluginRead (R1, plugin-contract §R.4) replaces the plugin_read pairs of reader g.ID in
// core.plugin_read_grants and revokes whatever the reader held on other plugins' <id>_api schemas: the grants are
// re-applied by core.plugin_read_apply() (ApplyPluginRead) from the rows, the plugin states and the approvals.
func recordPluginRead(ctx context.Context, tx pgx.Tx, g Grants) error {
	role := RoleName(g.ID)
	rows, err := tx.Query(ctx, `SELECT nspname::text FROM pg_namespace WHERE nspname LIKE '%\_api' AND nspname NOT IN ('core_api', $1)`,
		g.ID+"_api")
	if err != nil {
		return err
	}
	schemas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, s := range schemas {
		for _, st := range []string{"REVOKE ALL ON ALL TABLES IN SCHEMA " + ident(s) + " FROM " + ident(role),
			"REVOKE USAGE ON SCHEMA " + ident(s) + " FROM " + ident(role)} {
			if _, err := tx.Exec(ctx, st); err != nil {
				return fmt.Errorf("plugin_read: %w", err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM core.plugin_read_grants WHERE reader_id = $1`, g.ID); err != nil {
		return fmt.Errorf("plugin_read: %w", err)
	}
	for _, e := range g.PluginRead {
		t, obj, _ := module.PluginReadTarget(e)
		if _, err := tx.Exec(ctx, `INSERT INTO core.plugin_read_grants (reader_id, target_id, object) VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING`, g.ID, t, obj); err != nil {
			return fmt.Errorf("plugin_read: %w", err)
		}
	}
	return nil
}

// Querier runs one query (*pgxpool.Pool, pgx.Tx, *pgx.Conn).
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ApplyPluginRead runs core.plugin_read_apply() (R1): SELECT on <target>_api.<object> and USAGE on the schema for each
// recorded plugin_read pair while both plugins are enabled and present and the pair is approved; revoked otherwise.
// The core calls it at startup (after Sync) and after :enable, :disable and :approveCapabilities; the migrate job
// after provisioning. It returns the number of granted pairs.
func ApplyPluginRead(ctx context.Context, q Querier) (int, error) {
	var n int
	if err := q.QueryRow(ctx, `SELECT core.plugin_read_apply()`).Scan(&n); err != nil {
		return 0, fmt.Errorf("pluginiso: plugin_read apply: %w", err)
	}
	return n, nil
}
