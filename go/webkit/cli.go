package webkit

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/privacy"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/validate"
)

const commands = "serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|rotate-keys|maintenance|audit-verify|budget|routes"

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
		return a.cliAnonymize(ctx, args)
	case "maintenance":
		return a.cliMaintenance(ctx, args)
	case "audit-verify":
		return a.cliAuditVerify(ctx, args)
	case "budget":
		return a.cliBudget(ctx, args)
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
		return os.WriteFile(out, []byte(sql), 0o600) // #nosec G703 -- path typed by the operator on the command line
	}
	if u := a.cfg.DB.MigrateURL; u != "" {
		a.cfg.DB.URL = u
	}
	if err := a.connectDDL(ctx); err != nil {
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
	email, ok := validate.NormalizeEmail(args[0])
	if !ok {
		return fmt.Errorf("invalid email %q: must be a valid email address with domain (e.g. admin@example.com)", args[0])
	}
	name := email
	if utf8.RuneCountInString(name) > 120 {
		name = string([]rune(name)[:120])
	}
	if cmd == "create-admin" && len(args) > 1 {
		rest := args[1:]
		// The name is positional (create-admin EMAIL [NAME]); --name NAME / --name=NAME are accepted too. Any other
		// flag is an error, not part of the name.
		switch {
		case rest[0] == "--name":
			rest = rest[1:]
		case strings.HasPrefix(rest[0], "--name="):
			rest = append([]string{strings.TrimPrefix(rest[0], "--name=")}, rest[1:]...)
		case strings.HasPrefix(rest[0], "-"):
			return fmt.Errorf("unknown flag %q: usage create-admin EMAIL [NAME]", rest[0])
		}
		name = strings.TrimSpace(strings.Join(rest, " "))
		if name == "" || utf8.RuneCountInString(name) > 120 {
			return errors.New("name must be 1-120 characters")
		}
	}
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

const anonymizeUsage = "usage: anonymize-copy --confirm-database=NAME [--allow-quarantine-left]"

// cliAnonymize implements `anonymize-copy --confirm-database=NAME [--allow-quarantine-left]` (PRIV-06, COR-01). The
// operator names the database the command is about to rewrite; it is compared with current_database() before anything
// is written (Start, whose plugin sync writes, included), so a WEBKIT_DB_URL pointing at the wrong database stops here.
func (a *App) cliAnonymize(ctx context.Context, args []string) error {
	if config.IsProductionEnv(a.cfg.App.DeployEnv) { // fail closed: an unset or unknown value counts as production
		return errors.New("anonymize-copy refuses to run with app.deploy_env=production (PRIV-06)")
	}
	fs := flag.NewFlagSet("anonymize-copy", flag.ContinueOnError)
	confirm := fs.String("confirm-database", "", "name of the database copy to anonymize (must equal current_database())")
	allowQuarantine := fs.Bool("allow-quarantine-left", false, "succeed even when the login may not delete core.audit_plugin_quarantine")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w (%s)", err, anonymizeUsage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q (%s)", fs.Arg(0), anonymizeUsage)
	}
	want := strings.TrimSpace(*confirm)
	if want == "" {
		return fmt.Errorf("anonymize-copy rewrites the whole database: name it with --confirm-database (%s)", anonymizeUsage)
	}
	if err := a.Connect(ctx); err != nil {
		return err
	}
	defer a.Close()
	var got string
	if err := a.Pool().QueryRow(ctx, `SELECT current_database()`).Scan(&got); err != nil {
		return fmt.Errorf("anonymize-copy: reading current_database(): %w", err)
	}
	if got != want {
		return fmt.Errorf("anonymize-copy refuses to run: connected to database %q but --confirm-database=%q; nothing was changed", got, want)
	}
	// Without the core privacy module the AnonymizeProvider hooks of modules and plugins cannot be collected, and the
	// copy would keep their personal data while reporting success: refuse instead.
	if a.core == nil || a.core.privacy == nil {
		return errors.New("anonymize-copy refuses to run: the app has no core privacy module, so module and plugin anonymize hooks would be skipped; nothing was changed")
	}
	// COR-01: the app is built (not only connected) so the AnonymizeProvider of every module runs, and plugin providers
	// get their own pools. Start reuses the pool checked above.
	if err := a.Start(ctx, false); err != nil {
		return err
	}
	opts := privacy.AnonymizeCopyOptions{AllowQuarantineLeft: *allowQuarantine, Anonymizers: a.core.privacy.CopyAnonymizers()}
	st, err := privacy.AnonymizeCopyWith(ctx, a.Pool(), opts)
	if st != nil {
		fmt.Printf("%+v\n", *st)
	}
	if err != nil {
		if st != nil && st.State == privacy.CopyStatePartial {
			return fmt.Errorf("anonymize-copy left the copy PARTIAL (anonymize_copy.state=partial): fix the cause and re-run until it exits 0: %w", err)
		}
		return err
	}
	fmt.Printf("anonymize-copy: database %q anonymized (anonymize_copy.state=%s)\n", got, st.State)
	return nil
}

// DefaultMigrateLockTimeout is the default of db.migrate_lock_timeout.
const DefaultMigrateLockTimeout = 5 * time.Second

// ddlOptions are the pool options of the migrate and partitions commands: no statement_timeout (db.statement_timeout,
// 10s, is for requests: an index build or a partition check on a large table takes longer), and lock_timeout =
// db.migrate_lock_timeout, so DDL waiting behind a long transaction gives up instead of queueing every query of the
// table behind it. The caller (the Helm Job, backoffLimit) retries.
func (a *App) ddlOptions() db.Options {
	opts := a.dbOptions()
	opts.DisableStatementTimeout = true
	opts.LockTimeout = a.cfg.Duration("db.migrate_lock_timeout", DefaultMigrateLockTimeout)
	return opts
}

func (a *App) connectDDL(ctx context.Context) error {
	if a.pool != nil {
		return nil
	}
	if err := a.openRedis(); err != nil {
		return err
	}
	pool, err := db.ConnectWithOptions(ctx, a.cfg.DB.URL, a.ddlOptions())
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	a.pool = pool
	a.deps.DB, a.deps.Tx = pool, db.Tx{Pool: pool}
	return nil
}

// migrateOnStart runs Migrate on a short-lived pool with ddlOptions, then returns to the request pool
// (migrate.on_start, `webkit routes`, create-admin).
func (a *App) migrateOnStart(ctx context.Context) error {
	ddl, err := db.ConnectWithOptions(ctx, a.cfg.DB.URL, a.ddlOptions())
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	defer ddl.Close()
	app := a.pool
	a.pool = ddl
	defer func() { a.pool = app }()
	return a.Migrate(ctx)
}

// cliPartitions creates upcoming audit partitions and detaches (or, with --drop, drops) those past retention (spec 7.3).
// It runs with the migrate (DDL) role from WEBKIT_DB_MIGRATE_URL, as a Helm CronJob.
func (a *App) cliPartitions(ctx context.Context, args []string) error {
	if u := a.cfg.DB.MigrateURL; u != "" {
		a.cfg.DB.URL = u
	}
	if err := a.connectDDL(ctx); err != nil {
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
