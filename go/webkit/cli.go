package webkit

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

const commands = "serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|rotate-keys|routes"

// RunCommand executes one CLI command (see Run). Core components and the standard middleware are installed first.
func (a *App) RunCommand(ctx context.Context, cmd string, args []string) error {
	a.installCore()
	switch cmd {
	case "serve":
		return a.serve(ctx)
	case "migrate":
		return a.cliMigrate(ctx, args)
	case "partitions":
		return a.cliPartitions(ctx, args)
	case "create-admin", "reset-mfa":
		return a.cliAdmin(ctx, cmd, args)
	case "rotate-keys":
		return a.cliRotateKeys(ctx, args)
	case "anonymize-copy":
		return a.cliAnonymize(ctx)
	case "routes":
		routes, err := a.Routes(ctx)
		if err != nil {
			return err
		}
		for _, r := range routes {
			fmt.Println(r.Method, r.Path, r.Module, strings.Join(r.Spec.Perms, ","), r.Spec.Public, r.Spec.Authenticated)
		}
		return nil
	}
	return fmt.Errorf("unknown command %q (%s)", cmd, commands)
}

func (a *App) cliMigrate(ctx context.Context, args []string) error {
	if len(args) >= 1 && strings.HasPrefix(args[0], "--plugin-sql") { // R1: DBA script, no database connection
		out := strings.TrimPrefix(strings.TrimPrefix(args[0], "--plugin-sql"), "=")
		if out == "" && len(args) >= 2 {
			out = args[1]
		}
		if out == "" {
			return errors.New("usage: migrate --plugin-sql <file|->")
		}
		sql, err := a.PluginProvisionSQL()
		if err != nil {
			return err
		}
		if out == "-" {
			fmt.Print(sql)
			return nil
		}
		return os.WriteFile(out, []byte(sql), 0o600)
	}
	if u := a.cfg.DB.MigrateURL; u != "" {
		a.cfg.DB.URL = u
	}
	if err := a.Connect(ctx); err != nil {
		return err
	}
	defer a.Close()
	if err := a.Migrate(ctx); err != nil {
		return err
	}
	fmt.Println("migrations applied")
	return nil
}

func (a *App) cliAdmin(ctx context.Context, cmd string, args []string) error {
	if a.core == nil {
		return errors.New(cmd + " needs the default core components")
	}
	if len(args) < 1 {
		return fmt.Errorf("usage: %s EMAIL [NAME]", cmd)
	}
	email := strings.ToLower(strings.TrimSpace(args[0]))
	if err := a.Start(ctx, a.cfg.Bool("migrate.on_start", false)); err != nil {
		return err
	}
	defer a.Close()
	svc, d := a.core.auth.Service(), a.Deps()
	var tok, path string
	err := d.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		id, err := userIDByEmail(ctx, tx, email)
		if cmd == "reset-mfa" {
			if err != nil {
				return fmt.Errorf("user %s: %w", email, err)
			}
			path = "/reactivate"
			tok, err = svc.ResetMFA(ctx, tx, id)
			return err
		}
		if err == nil {
			return fmt.Errorf("user %s already exists", email)
		}
		if !db.IsNoRows(err) {
			return err
		}
		name := email
		if len(args) > 1 {
			name = strings.Join(args[1:], " ")
		}
		id = db.NewID()
		if err := insertInvitedSuperAdmin(ctx, tx, id, db.NewID(), email, name, a.cfg.DefaultLocale); err != nil {
			return err
		}
		if tok, err = svc.IssueInvitation(ctx, tx, id); err != nil {
			return err
		}
		path = "/invite"
		return d.Audit.InTx(ctx, tx, module.AuditEntry{Action: "auth.admin_created", TargetType: "user", TargetID: id,
			// SEC-27 (gap #2): counted as rbac.super_admin_granted by the audit core. The CLI process serves no
			// /metrics, so its counter increment is never scraped: the audit row is the record of this grant.
			Changes: map[string]any{"via": "cli", "super_admin": true, "grants_super_admin": true}})
	})
	if err != nil {
		return err
	}
	fmt.Printf("%s%s/%s\n", strings.TrimRight(a.cfg.App.BaseURL, "/"), path, tok)
	return nil
}

// isProduction reports the production deploy_env (default "production"; "prod" accepted as an alias).
func isProduction(env string) bool {
	switch strings.ToLower(strings.TrimSpace(env)) {
	case "production", "prod":
		return true
	}
	return false
}

func (a *App) cliAnonymize(ctx context.Context) error {
	if isProduction(a.cfg.App.DeployEnv) {
		return errors.New("anonymize-copy refuses to run with app.deploy_env=production (PRIV-06)")
	}
	if err := a.Connect(ctx); err != nil {
		return err
	}
	defer a.Close()
	st, err := privacy.AnonymizeCopy(ctx, a.Pool())
	if err != nil {
		return err
	}
	fmt.Printf("%+v\n", *st)
	return nil
}

// cliPartitions creates upcoming audit partitions and detaches (or, with --drop, drops) those past retention (spec 7.3).
// It runs with the migrate (DDL) role from WEBKIT_DB_MIGRATE_URL, as a Helm CronJob.
func (a *App) cliPartitions(ctx context.Context, args []string) error {
	if u := a.cfg.DB.MigrateURL; u != "" {
		a.cfg.DB.URL = u
	}
	if err := a.Connect(ctx); err != nil {
		return err
	}
	defer a.Close()
	drop := len(args) > 0 && args[0] == "--drop"
	// The core.audit.retention_months setting wins; the config value is only the fallback when no setting exists.
	months := a.cfg.Audit.RetentionMonths
	if m, ok := audit.RetentionMonthsSetting(ctx, a.Pool()); ok {
		months = m
	}
	n, err := audit.RunPartitions(ctx, a.Pool(), months, drop)
	if err != nil {
		return err
	}
	fmt.Printf("audit partitions maintained (retired=%d)\n", n)
	return nil
}

// Routes starts the app (migrating), returns every registered /api/v1 route with its permission spec and closes it.
// It backs the `routes` command and the x-permission checks (testkit.CheckXPermission).
func (a *App) Routes(ctx context.Context) ([]module.RouteInfo, error) {
	a.installCore()
	if err := a.Start(ctx, true); err != nil {
		return nil, err
	}
	defer a.Close()
	return a.Registry().Routes, nil
}
