package pluginiso

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

// MigrateFuncs are the goose steps MigrateAsPlugin runs (internal/migrations; a parameter to avoid an import cycle).
type MigrateFuncs struct {
	// EnsureVersionTable creates <schema>.goose_db_version as the migrate role (migrations.EnsureVersionTable).
	EnsureVersionTable func(ctx context.Context, sdb *sql.DB, schema string, fsys fs.FS) error
	// Up applies the plugin migrations on a connection of the plugin role (migrations.UpPlugin).
	Up func(ctx context.Context, sdb *sql.DB, schema string, fsys fs.FS) error
}

// MigrateAsPlugin runs the migrations of plugin g.ID logged in as its own role webkit_plugin_<id> (P7,
// docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md C1), never with the migrate role's privileges:
//
//  1. as the migrate role (core, one transaction): create/update the login role (ensureRole: no membership, the migrate
//     role becomes a member of it), create schema <id>, its goose version table, and grant the plugin role CREATE on the
//     schema and DML on the version table for the duration of the run;
//  2. take the row lock core.locks 'plugins.migrate' (plugin roles cannot touch core.locks) on a dedicated connection;
//  3. connect as webkit_plugin_<id> with its password (session_user is the plugin role: SET ROLE / RESET ROLE /
//     SET SESSION AUTHORIZATION cannot reach anything else, the role is a member of no role), check the session, record
//     the backend in core.plugin_migrating (the watchdog leaves it alone) and run fns.Up;
//  4. always: revoke CREATE on the schema and the version-table grants again, forget the backend.
//
// Provision (grants, object hand-over, core.plugin_grants) runs afterwards as before.
func MigrateAsPlugin(ctx context.Context, core *pgxpool.Pool, g Grants, password string, fsys fs.FS, fns MigrateFuncs) (err error) {
	if err := ValidID(g.ID); err != nil {
		return err
	}
	if fns.Up == nil || fns.EnsureVersionTable == nil {
		return errors.New("pluginiso: MigrateAsPlugin needs EnsureVersionTable and Up")
	}
	if len(password) < 16 {
		return fmt.Errorf("pluginiso: plugin %s: DB password must be at least 16 characters (%s)", g.ID, PasswordEnv(g.ID))
	}
	verifier, err := scramVerifier(password)
	if err != nil {
		return err
	}
	role, schema := RoleName(g.ID), g.ID
	if err := pgx.BeginFunc(ctx, core, func(tx pgx.Tx) error {
		if g.External { // R1: the DBA created the role (ProvisionSQL)
			if err := externalRoleReady(ctx, tx, g); err != nil {
				return err
			}
		} else if err := ensureRole(ctx, tx, g, verifier); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+ident(schema)); err != nil {
			return err
		}
		// R1: <id>_api (exports for plugin_read) and the REFERENCES grants of core_references exist before the
		// migrations that create the views and the foreign keys.
		if _, err := tx.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+ident(schema+"_api")); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "REVOKE ALL ON SCHEMA "+ident(schema+"_api")+" FROM PUBLIC"); err != nil {
			return err
		}
		for _, t := range g.CoreReferences {
			if t != "users" && t != "groups" {
				return fmt.Errorf("core_references %q must be users or groups", t)
			}
			if g.External {
				continue // granted by the DBA script, verified by Provision
			}
			if _, err := tx.Exec(ctx, "GRANT REFERENCES (id) ON core."+ident(t)+" TO "+ident(role)); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("pluginiso: migrate %s: prepare: %w", g.ID, err)
	}
	msdb := stdlib.OpenDBFromPool(core)
	err = fns.EnsureVersionTable(ctx, msdb, schema, fsys)
	_ = msdb.Close()
	if err != nil {
		return err
	}
	grant := func(on bool) error {
		var stmts []string
		if on {
			stmts = []string{"GRANT USAGE, CREATE ON SCHEMA " + ident(schema) + " TO " + ident(role),
				"GRANT USAGE, CREATE ON SCHEMA " + ident(schema+"_api") + " TO " + ident(role),
				"GRANT SELECT, INSERT, UPDATE, DELETE ON " + ident(schema) + ".goose_db_version TO " + ident(role),
				"GRANT USAGE, SELECT, UPDATE ON ALL SEQUENCES IN SCHEMA " + ident(schema) + " TO " + ident(role)}
		} else {
			stmts = []string{"REVOKE CREATE ON SCHEMA " + ident(schema) + " FROM " + ident(role),
				"REVOKE CREATE ON SCHEMA " + ident(schema+"_api") + " FROM " + ident(role),
				"REVOKE ALL ON " + ident(schema) + ".goose_db_version FROM " + ident(role)}
		}
		if len(g.CoreReferences) > 0 { // R1: resolving core.users in the FK DDL needs USAGE, only while migrating
			if on {
				stmts = append(stmts, "GRANT USAGE ON SCHEMA core TO "+ident(role))
			} else {
				stmts = append(stmts, "REVOKE USAGE ON SCHEMA core FROM "+ident(role))
			}
		}
		return pgx.BeginFunc(context.WithoutCancel(ctx), core, func(tx pgx.Tx) error {
			for _, s := range stmts {
				if _, err := tx.Exec(ctx, s); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err := grant(true); err != nil {
		return fmt.Errorf("pluginiso: migrate %s: grant: %w", g.ID, err)
	}
	defer func() {
		if rerr := grant(false); rerr != nil && err == nil {
			err = fmt.Errorf("pluginiso: migrate %s: revoke: %w", g.ID, rerr)
		}
	}()

	lockConn, err := core.Acquire(ctx)
	if err != nil {
		return err
	}
	defer lockConn.Release()
	lockTx, err := lockConn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = lockTx.Rollback(context.WithoutCancel(ctx)) }()
	// Like migrations.rowLocker: the DDL session's timeouts must not end the wait for, or the hold of, this lock.
	if _, err := lockTx.Exec(ctx, `SELECT set_config('lock_timeout', '0', true), set_config('statement_timeout', '0', true),
		set_config('idle_in_transaction_session_timeout', '0', true)`); err != nil {
		return fmt.Errorf("pluginiso: migrate %s: lock: %w", g.ID, err)
	}
	if _, err := lockTx.Exec(ctx, `INSERT INTO core.locks (name) VALUES ('plugins.migrate')
		ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`); err != nil {
		return fmt.Errorf("pluginiso: migrate %s: lock: %w", g.ID, err)
	}

	cfg := core.Config().ConnConfig.Copy()
	cfg.User, cfg.Password = role, password
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	delete(cfg.RuntimeParams, "options")
	delete(cfg.RuntimeParams, "role")
	// The plugin role's guards (ALTER ROLE ... SET) are for request traffic; a migration may build an index for longer.
	cfg.RuntimeParams["search_path"] = schema + ", public"
	cfg.RuntimeParams["statement_timeout"] = "0"
	cfg.RuntimeParams["idle_in_transaction_session_timeout"] = "0"
	cfg.RuntimeParams["application_name"] = "webkit-plugin-migrate"
	sdb := stdlib.OpenDB(*cfg)
	sdb.SetMaxOpenConns(1)
	sdb.SetMaxIdleConns(1)
	sdb.SetConnMaxLifetime(0)
	sdb.SetConnMaxIdleTime(0)
	defer func() { _ = sdb.Close() }()
	var user, sessionUser string
	var pid int32
	var started time.Time
	if err := sdb.QueryRowContext(ctx, `SELECT current_user, session_user, pg_backend_pid(),
		(SELECT backend_start FROM pg_stat_activity WHERE pid = pg_backend_pid())`).Scan(&user, &sessionUser, &pid, &started); err != nil {
		return fmt.Errorf("pluginiso: migrate %s: connect as %s: %w", g.ID, role, err)
	}
	if user != role || sessionUser != role {
		return fmt.Errorf("pluginiso: migrate %s: session runs as %s/%s, want %s", g.ID, sessionUser, user, role)
	}
	// Keyed on (pid, backend_start): a later backend that reuses the pid is not exempt from the watchdog. Rows of
	// backends that are gone are removed here and by the watchdog.
	if _, err := core.Exec(ctx, `DELETE FROM core.plugin_migrating m WHERE NOT EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.pid = m.pid)`); err != nil {
		return err
	}
	if _, err := core.Exec(ctx, `INSERT INTO core.plugin_migrating (pid, plugin_id, backend_start) VALUES ($1, $2, $3)
		ON CONFLICT (pid) DO UPDATE SET plugin_id = EXCLUDED.plugin_id, backend_start = EXCLUDED.backend_start, started_at = now()`,
		pid, g.ID, started); err != nil {
		return err
	}
	defer func() {
		_, _ = core.Exec(context.WithoutCancel(ctx), `DELETE FROM core.plugin_migrating WHERE pid = $1`, pid)
	}()
	return fns.Up(ctx, sdb, schema, fsys)
}
