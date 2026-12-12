// Package webkit is the application kernel: webkit.New(webkit.MustLoadConfig()).Use(mods...).Run().
package webkit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/platform/csvlist"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/reqvalidate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// Middleware is the shared chain applied to every /api/v1 route (request id, logging, auth, CSRF, rate limit... from platform/*).
type Middleware func(http.Handler) http.Handler

type component struct {
	mod  module.Module
	core bool
}

type App struct {
	dbTracer          pgx.QueryTracer
	cfg               *config.Config
	log               *slog.Logger
	comps             []component
	mws               []Middleware
	root              []rootRoute
	csvRoutes         []csvlist.Route // extra list endpoints that honour Accept: text/csv
	deps              module.Deps     // shared service fields; per-module copies get Config/Log
	pool              *pgxpool.Pool
	reg               module.Registry
	routers           []*collector
	h                 http.Handler
	opsSrv            *http.Server           // internal probes/metrics listener (nil when shared with the main port)
	core              *core                  // default core components (nil when the caller registered its own via UseCore)
	svcDefs           []svcDef               // services exported by modules (module.ServiceExporter), collected in Build
	validator         *reqvalidate.Validator // api.validate_requests (PLT-01 schema step), built in Build
	deprecatedClients clientLabels           // client label set of webkit_deprecated_calls_total
}

type rootRoute struct {
	pattern string
	h       http.Handler
}

func New(cfg *config.Config) *App {
	return &App{cfg: cfg, log: newLogger(os.Stdout, cfg)}
}

// newLogger builds the JSON logger with SEC-11 redaction and observability.log_level (W3). In production the
// attribute keys are also allowlisted (gap #11): keys outside the built-in list and observability.log_allowlist_extra
// log "[FILTERED]".
func newLogger(w io.Writer, cfg *config.Config) *slog.Logger {
	level := "info"
	if cfg != nil && cfg.Observability.LogLevel != "" {
		level = cfg.Observability.LogLevel
	}
	return wklog.NewWithOptions(w, wklog.Options{Level: level, Allowlist: cfg.IsProduction(),
		ExtraKeys: cfg.List("observability.log_allowlist_extra", nil)})
}

// Use registers application modules (after core components), in order; migrations run in this order.
func (a *App) Use(mods ...module.Module) *App {
	for _, m := range mods {
		a.comps = append(a.comps, component{mod: m})
	}
	return a
}

// UseCore registers framework core components (auth, iam, rbac, audit...). Core components:
// share schema `core` and the single embedded migration FS (their Migrations() should return nil),
// are initialised before modules, and may implement module.ServiceProvider to fill Deps.
func (a *App) UseCore(mods ...module.Module) *App {
	for _, m := range mods {
		a.comps = append(a.comps, component{mod: m, core: true})
	}
	return a
}

// Middleware appends to the chain wrapped around /api/v1 (outermost first).
func (a *App) Middleware(mws ...Middleware) *App { a.mws = append(a.mws, mws...); return a }

// CSVList opts module list endpoints (path relative to /api/v1, e.g. "/resources") into Accept: text/csv negotiation.
// permission, if not empty, is an extra export permission required for the CSV form.
func (a *App) CSVList(path, permission string) *App {
	a.csvRoutes = append(a.csvRoutes, csvlist.Route{Path: path, Permission: permission})
	return a
}

// Mount attaches a handler outside /api/v1 (e.g. /healthz, /metrics, SPA static files). Pattern is a chi pattern.
func (a *App) Mount(pattern string, h http.Handler) *App {
	a.root = append(a.root, rootRoute{pattern, h})
	return a
}

func (a *App) Logger() *slog.Logger     { return a.log }
func (a *App) SetLogger(l *slog.Logger) { a.log = l }
func (a *App) Handler() http.Handler    { return a.h }

// Deps returns the shared deps (valid after Build/Run started); tests may pre-fill fields via SetDeps.
func (a *App) SetDeps(f func(d *module.Deps)) *App { f(&a.deps); return a }

// Run is the project's single entry point (spec 4.1): it installs the default core components and the
// standard middleware, then executes the CLI command in os.Args: serve (default) | migrate | create-admin |
// reset-mfa | anonymize-copy | routes. serve validates config, migrates (or waits for the Job), serves HTTP and
// workers and shuts down gracefully on SIGINT/SIGTERM. It exits the process with status 1 on error.
func (a *App) Run() {
	args := os.Args[1:]
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := a.RunCommand(ctx, cmd, args); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		a.log.Error("webkit stopped", "err", err)
		stop()
		os.Exit(1)
	}
}

// Start validates config, connects the DB, migrates (if migrate.on_start) and builds the app without serving.
// CLI subcommands (create-admin, reset-mfa...) use it to get initialised services; call Close when done.
func (a *App) Start(ctx context.Context, migrate bool) error {
	if err := a.cfg.Validate(); err != nil {
		return err
	}
	apierr.SetBaseURL(a.cfg.App.BaseURL)
	a.applyLimits()
	if err := a.Connect(ctx); err != nil {
		return err
	}
	if migrate {
		if err := a.Migrate(ctx); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	return a.Build(ctx)
}

// Connect opens the DB pool (idempotent).
func (a *App) Connect(ctx context.Context) error {
	if a.pool != nil {
		return nil
	}
	url := a.cfg.DB.URL
	pool, err := db.ConnectWithOptions(ctx, url, a.dbOptions())
	if err != nil {
		return fmt.Errorf("db: %w", err)
	}
	a.pool = pool
	a.deps.DB, a.deps.Tx = pool, db.Tx{Pool: pool}
	return nil
}

// dbOptions maps db.max_conns / db.statement_timeout (PERF G6b) and db.min_conns / max_conn_lifetime /
// max_conn_idle_time / health_check_period (P4a) from config to the pool.
func (a *App) dbOptions() db.Options {
	return db.Options{MaxConns: int32(a.cfg.DB.MaxConns), MinConns: int32(a.cfg.DB.MinConns), StatementTimeout: a.cfg.DB.StatementTimeout,
		MaxConnLifetime: a.cfg.DB.MaxConnLifetime, MaxConnIdleTime: a.cfg.DB.MaxConnIdleTime, HealthCheckPeriod: a.cfg.DB.HealthCheckPeriod,
		Tracer: a.dbTracer}
}

// SetDBTracer attaches a pgx query tracer to the pool Connect opens (testkit.QueryCounter); call before Start/Connect.
func (a *App) SetDBTracer(t pgx.QueryTracer) *App { a.dbTracer = t; return a }

// applyLimits applies limits.page_size_max process-wide (PLT-02).
func (a *App) applyLimits() { pagination.SetMaxPageSize(a.cfg.Limits.PageSizeMax) }

// Close releases the DB pool.
func (a *App) Close() {
	if a.pool != nil {
		a.pool.Close()
	}
}

// Pool is the DB pool (after Connect/Start).
func (a *App) Pool() *pgxpool.Pool { return a.pool }

// Deps returns the shared deps (filled by providers after Build).
func (a *App) Deps() module.Deps { return a.deps }

// Registry returns everything the components declared (after Build).
func (a *App) Registry() module.Registry { return a.reg }

// Serve starts Runners (workers) and the HTTP server after Start, until ctx is done; it shuts down gracefully.
func (a *App) Serve(ctx context.Context) error {
	a.h = a.handler() // picks up Mounts added after Start
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	errc := make(chan error, len(a.comps)+3)
	var workers sync.WaitGroup // W5: every Runner is awaited before the DB pool closes
	for _, c := range a.comps {
		if r, ok := c.mod.(module.Runner); ok {
			workers.Add(1)
			go func() {
				defer workers.Done()
				defer func() {
					if p := recover(); p != nil {
						errc <- fmt.Errorf("runner panic: %v", p)
					}
				}()
				if err := r.Run(runCtx); err != nil && runCtx.Err() == nil {
					errc <- err
				}
			}()
		}
	}
	if a.opsSrv != nil {
		go func() {
			a.log.Info("ops listening", "addr", a.opsSrv.Addr)
			if err := a.opsSrv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errc <- err
			}
		}()
	}
	srv := &http.Server{Addr: a.cfg.HTTP.Addr, Handler: a.h, ReadHeaderTimeout: a.cfg.HTTP.ReadHeaderTimeout,
		ReadTimeout: a.cfg.HTTP.ReadTimeout, WriteTimeout: a.cfg.HTTP.WriteTimeout, IdleTimeout: 120 * time.Second}
	go func() {
		a.log.Info("listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-errc:
	}
	cancel()
	sctx, scancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer scancel()
	if a.opsSrv != nil {
		_ = a.opsSrv.Shutdown(sctx)
	}
	if err := srv.Shutdown(sctx); err != nil && runErr == nil {
		runErr = err
	}
	done := make(chan struct{})
	go func() { workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-sctx.Done():
		a.log.Warn("shutdown: workers did not stop within timeout")
	}
	for i := len(a.comps) - 1; i >= 0; i-- { // D1: optional Close(ctx) hook, reverse registration order, before the pool closes
		if cl, ok := a.comps[i].mod.(module.Closer); ok {
			if err := cl.Close(sctx); err != nil {
				a.log.Warn("module close failed", "module", a.comps[i].mod.Name(), "err", err)
			}
		}
	}
	return runErr
}
