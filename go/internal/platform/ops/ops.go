// Package ops implements operational endpoints: /healthz, /readyz, /metrics, /api/v1/meta, and POST /client-errors (OPS-01, OPS-02, OPS-10).
package ops

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

// Check is a named readiness probe function.
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
}

// DBCheck verifies PostgreSQL connectivity within a short timeout.
func DBCheck(pool *pgxpool.Pool) Check {
	return Check{
		Name: "db",
		Fn: func(ctx context.Context) error {
			if pool == nil {
				return apierr.Unavailable(5)
			}
			cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			return pool.Ping(cctx)
		},
	}
}

// MigrationCheck verifies that core.goose_db_version exists and has at least one applied migration (OPS-01).
func MigrationCheck(pool *pgxpool.Pool) Check {
	return Check{
		Name: "migrations",
		Fn: func(ctx context.Context) error {
			if pool == nil {
				return apierr.Unavailable(5)
			}
			cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			var cnt int
			if err := pool.QueryRow(cctx, `SELECT count(*) FROM core.goose_db_version WHERE is_applied`).Scan(&cnt); err != nil {
				return err
			}
			if cnt < 1 {
				return apierr.Unavailable(5)
			}
			return nil
		},
	}
}

// HealthzHandler handles GET /healthz (liveness: fast, no DB check, OPS-01).
func HealthzHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// ReadyzHandler handles GET /readyz (readiness: DB + migrations + custom checks, OPS-01).
func ReadyzHandler(checks ...Check) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		results := make(map[string]string, len(checks))
		allOK := true
		for _, ch := range checks {
			if ch.Fn == nil {
				continue
			}
			if err := ch.Fn(r.Context()); err != nil {
				results[ch.Name] = "fail"
				allOK = false
			} else {
				results[ch.Name] = "ok"
			}
		}
		if !allOK {
			apierr.Write(w, r, apierr.Unavailable(5).With("checks", results))
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"status": "ok",
			"checks": results,
		})
	}
}

// Meta is the response of GET /api/v1/meta (OPS-01).
type Meta struct {
	Version       string          `json:"version"`
	AppName       string          `json:"app_name"`
	DeployEnv     string          `json:"deploy_env"`
	Locales       []string        `json:"locales"`
	DefaultLocale string          `json:"default_locale"`
	Modules       []string        `json:"modules"`
	Features      map[string]bool `json:"features"`
	Maintenance   bool            `json:"maintenance"`
}

// MetaFromConfig builds a Meta snapshot from config, active module names, and optional maintenance flag.
func MetaFromConfig(cfg *config.Config, version string, modules []string, maintenance bool) Meta {
	if modules == nil {
		modules = []string{}
	}
	feats := map[string]bool{}
	if cfg != nil {
		for k, v := range cfg.Features {
			feats[k] = v
		}
		return Meta{
			Version:       version,
			AppName:       cfg.App.Name,
			DeployEnv:     cfg.App.DeployEnv,
			Locales:       cfg.Locales,
			DefaultLocale: cfg.DefaultLocale,
			Modules:       modules,
			Features:      feats,
			Maintenance:   maintenance,
		}
	}
	return Meta{Version: version, Modules: modules, Features: feats, Maintenance: maintenance}
}

// MetaHandler handles GET /api/v1/meta.
func MetaHandler(fn func(ctx context.Context) Meta) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, http.StatusOK, fn(r.Context()))
	}
}

type ClientErrorReport struct {
	Message   string `json:"message"`
	Stack     string `json:"stack,omitempty"`
	URL       string `json:"url,omitempty"`
	Component string `json:"component,omitempty"`
	Release   string `json:"release,omitempty"`
}

// ClientErrorsHandler handles POST /client-errors (OPS-10): redacts query params/secrets and logs via slog.
// Wrap with ratelimit.Middleware(memLimiter, ratelimit.ClientErrorsRule(...)) for silent-drop 30/min throttling.
func ClientErrorsHandler(logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var rep ClientErrorReport
		if err := httpx.Decode(r, &rep); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if len(rep.Message) > 1024 {
			rep.Message = rep.Message[:1024]
		}
		if len(rep.Stack) > 4096 {
			rep.Stack = rep.Stack[:4096]
		}
		cleanURL := sanitizeURL(rep.URL)
		if logger != nil {
			attrs := []any{
				"request_id", apierr.RequestID(r.Context()),
				"message", rep.Message,
				"url", cleanURL,
				"component", rep.Component,
				"release", rep.Release,
				"stack", rep.Stack,
			}
			if a, ok := module.ActorFrom(r.Context()); ok {
				attrs = append(attrs, "user_id", a.ID.String())
			}
			logger.Warn("client_error", attrs...)
		}
		httpx.NoContent(w)
	}
}

func sanitizeURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.User = nil
	return u.String()
}

type MountOptions struct {
	Pool        *pgxpool.Pool
	Metrics     *metrics.Collector
	Logger      *slog.Logger
	RateLimiter ratelimit.Limiter
	IPFn        func(*http.Request) string
	ExtraChecks []Check
}

// Mount attaches /healthz, /readyz, /metrics, and /client-errors using an App.Mount-compatible callback.
func Mount(mountFn func(pattern string, h http.Handler), opts MountOptions) {
	mountFn("/healthz", HealthzHandler())

	checks := make([]Check, 0, 2+len(opts.ExtraChecks))
	if opts.Pool != nil {
		checks = append(checks, DBCheck(opts.Pool), MigrationCheck(opts.Pool))
	}
	checks = append(checks, opts.ExtraChecks...)
	mountFn("/readyz", ReadyzHandler(checks...))

	if opts.Metrics != nil {
		mountFn("/metrics", opts.Metrics.Handler())
	}

	var ceHandler http.Handler = ClientErrorsHandler(opts.Logger)
	if opts.RateLimiter != nil {
		ceHandler = ratelimit.Middleware(opts.RateLimiter, ratelimit.ClientErrorsRule(opts.IPFn))(ceHandler)
	}
	mountFn("/client-errors", ceHandler)
}
