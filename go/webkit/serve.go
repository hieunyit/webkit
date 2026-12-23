package webkit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	"github.com/hieunyit/webkit/go/internal/platform/csvlist"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	wklog "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/middleware"
	"github.com/hieunyit/webkit/go/internal/platform/ops"
	"github.com/hieunyit/webkit/go/internal/platform/otel"
	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/idempotency"
)

// serve = standard middleware chain + probes/metrics/docs/SPA mounts + Start + Serve (+ internal ops listener).
func (a *App) serve(ctx context.Context) error {
	cfg := a.cfg
	if err := requireRedis(cfg); err != nil {
		return err
	}
	shutdown, err := otel.Setup(ctx, otel.Config{ServiceName: cfg.App.Name, ServiceVersion: Version, Environment: cfg.App.DeployEnv,
		Enabled: cfg.Observability.Tracing, OTLPEndpoint: cfg.Observability.OTLPEndpoint})
	if err != nil {
		return err
	}
	defer func() {
		octx, ocancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer ocancel()
		_ = shutdown(octx)
	}()

	if warnNoTrustedProxies(cfg, os.Getenv("KUBERNETES_SERVICE_HOST") != "") {
		a.log.Warn("server.trusted_proxies is empty while running behind a proxy/ingress: every client shares the proxy IP, so per-IP throttling becomes global and a single user can lock out others. Set server.trusted_proxies to the ingress controller CIDR")
	}
	mx := metrics.New()
	ipFn := func(r *http.Request) string { return middleware.ClientIPFrom(r.Context()) }
	secure := middleware.SecurityHeadersOptions{EnableHSTS: strings.HasPrefix(cfg.App.BaseURL, "https://")}
	apiSecure := secure
	apiSecure.NoStoreDefault = true
	for _, mw := range preAuthChain(middleware.StandardPreAuthOptions{
		ServiceName: cfg.App.Name, BaseURL: cfg.App.BaseURL, TrustedProxies: cfg.Server.TrustedProxyPrefixes,
		Logger: a.log, Metrics: mx, SecurityHeaders: apiSecure,
		JSONMaxBytes: 1 << 20, UploadMaxBytes: uploadMaxBytes(cfg), RequestTimeout: a.requestTimeout(),
	}) {
		a.Middleware(Middleware(mw))
	}
	a.Middleware(Middleware(audit.Middleware)) // AUD-03: User-Agent into ctx for every audit entry
	c := a.core
	if c != nil {
		a.Middleware(
			c.auth.Middleware, // cookie (CSRF + Origin) or Bearer -> module.Actor
			Middleware(c.privacy.Service().RequireNoticeMiddleware()), // W2/PRIV-01: 403 privacy_notice_required until the latest notice is acknowledged (no notice published => pass)
			Middleware(middleware.Maintenance(func(ctx context.Context) bool {
				var m struct{ Enabled bool }
				_ = c.settings.Service().GetInto(ctx, "core.maintenance", &m)
				return m.Enabled
			}, 120)),
		)
	}
	// CSV-02 / API 4: Accept: text/csv on opted-in list endpoints (core: users, audit events; modules add theirs with CSVList).
	csvRoutes := append([]csvlist.Route{{Path: "/users"}, {Path: "/audit-events", Permission: "audit:export"}}, a.csvRoutes...)
	a.Middleware(func(next http.Handler) http.Handler {
		return csvlist.Middleware(csvlist.Options{Routes: csvRoutes, Authz: lazyAuthz{a}, Audit: func(ctx context.Context, path string, rows int) {
			if rec, ok := auditport.Outcome(a.deps.Audit); ok {
				besteffort.Do(wklog.WithLogger(ctx, a.log), besteffort.OpCSVExportAudit,
					rec.RecordOutcome(ctx, audit.ResultSuccess, module.AuditEntry{Action: "dataio.export.sync", TargetType: "export_kind", Changes: map[string]any{"kind": path, "rows": rows, "format": "csv"}}), "kind", path)
			}
		}})(next)
	})
	limiter := ratelimit.NewMemoryLimiter()
	// Root mounts bypass App.Middleware. MCP needs the standard request boundary and its own auth middleware so a
	// Webkit Bearer token is verified and mapped to the same actor/permission context as API requests.
	mcpPreAuth := middleware.StandardPreAuth(middleware.StandardPreAuthOptions{
		ServiceName: cfg.App.Name, BaseURL: cfg.App.BaseURL, TrustedProxies: cfg.Server.TrustedProxyPrefixes,
		Logger: a.log, Metrics: mx, SecurityHeaders: apiSecure, JSONMaxBytes: 1 << 20,
		UploadMaxBytes: uploadMaxBytes(cfg), RequestTimeout: a.requestTimeout(),
	})
	mcpPreAuth = append(mcpPreAuth, audit.Middleware)
	if c != nil {
		mcpPreAuth = append(mcpPreAuth, c.auth.Middleware)
	}
	mcpPreAuth = append(mcpPreAuth, ratelimit.Middleware(limiter, ratelimit.RegularAPIRule(cfg.Limits.APIPerMinute, ipFn)))
	rootBoundary := middleware.Chain(mcpPreAuth...)
	a.wrapRoot("/mcp", rootBoundary)
	// S4: with several replicas the sensitive route limits (search, imports/exports, client-errors, SSO) must be shared:
	// in Redis (default), or in core.rate_limits with limits.rate_limit_store=postgres. The hot regular-API limiter stays
	// per pod.
	routeLimiter, err := a.routeLimiter(limiter)
	if err != nil {
		return err
	}
	bulkAlert := func(ctx context.Context, actor, path string, total int) {
		a.log.Warn("security alert: bulk read over 20000 records/hour", "actor", actor, "records", total, "path", path)
		if rec, ok := auditport.Outcome(a.deps.Audit); ok {
			besteffort.Do(wklog.WithLogger(ctx, a.log), besteffort.OpBulkReadAudit,
				rec.RecordOutcome(ctx, audit.ResultSuccess, module.AuditEntry{Action: "security.bulk_read", TargetType: "actor", Changes: map[string]any{"actor": actor, "records": total}}), "path", path)
		}
	}
	// A65 (gap #4): rows/hour counted in the route limiter's store (postgres: shared by every pod). Q2: with the
	// postgres store the per-request UPSERT is replaced by per-actor sums flushed every limits.bulk_read_flush_interval
	// (one multi-row UPSERT per flush per pod); the alert lags by at most that interval (docs/PERF.md "Q — DBA").
	bulkRead := ratelimit.BulkReadAlertCounter(ratelimit.CounterOf(routeLimiter), ratelimit.BulkReadLimit, func(r *http.Request, actor string, total int) {
		bulkAlert(r.Context(), actor, r.URL.Path, total)
	})
	// limits.bulk_read_flush_interval 0 = no batching (one UPSERT per list read, the pre-Q2 behaviour).
	if bc, ok := routeLimiter.(ratelimit.BatchCounter); ok && cfg.Duration("limits.bulk_read_flush_interval", 5*time.Second) > 0 {
		b := ratelimit.NewBulkReadBatcher(bc, ratelimit.BulkReadLimit, bulkAlert, ratelimit.BatcherOptions{
			FlushInterval: cfg.Duration("limits.bulk_read_flush_interval", 5*time.Second),
			MaxKeys:       cfg.Int("limits.bulk_read_flush_keys", 500)})
		bulkRead = b.Middleware()
		a.bulkReads = b
		mx.RegisterBulkReadBatcher(func() (reads, flushes int64) { st := b.Stats(); return st.Reads, st.Flushes })
	}
	a.Middleware(
		Middleware(ratelimit.RouteRules(routeLimiter, ipFn)), // spec 7: search, imports/exports, client-errors, SSO
		Middleware(bulkRead),
		Middleware(ratelimit.Middleware(limiter, ratelimit.RegularAPIRule(cfg.Limits.APIPerMinute, ipFn))),
	)
	// Behind the permission guard of each route (EXTERNAL-7 #9): a caller who lost the permission gets 403, not a replay.
	// The pool exists when the first request arrives.
	a.idempotency = func(next http.Handler) http.Handler {
		// R3: a multipart upload with an Idempotency-Key is spooled up to the upload limit plus multipart framing
		return idempotency.Middleware(idempotency.NewPGStore(a.Pool()), idempotency.Options{MaxUploadBody: uploadMaxBytes(cfg) + 1<<20})(next)
	}

	if err := a.Start(ctx, cfg.Bool("migrate.on_start", false)); err != nil { // OPS-03: default false (Helm Job migrates)
		return err
	}
	defer a.Close()
	if a.bulkReads != nil { // Q2: timed flushes while serving; wait for Run and flush before the pool closes
		bctx, bcancel := context.WithCancel(ctx)
		var bulkWG sync.WaitGroup
		bulkWG.Add(1)
		go func() {
			defer bulkWG.Done()
			a.bulkReads.Run(bctx)
		}()
		defer func() {
			bcancel()
			bulkWG.Wait()
			fctx, fc := context.WithTimeout(context.Background(), 5*time.Second)
			defer fc()
			if err := a.bulkReads.Close(fctx); err != nil {
				a.log.Warn("bulk-read counter final flush failed", "err", err)
			}
		}()
	}
	if err := a.checkConnBudget(ctx, mx.RegisterConnBudget); err != nil { // Q2: refuse a plan above max_connections
		return err
	}
	a.checkSessionParams(ctx) // Q2: statement_timeout & co lost behind a transaction pooler
	mx.RegisterDBPool(a.Pool())
	mx.RegisterJobs(a.Pool(), 10*time.Second)
	mx.RegisterAuditPartitions(a.Pool(), 5*time.Minute) // Q1: spec 7.3, alert WebkitAuditPartitionMissing
	mx.RegisterBuildInfo(Version, Commit)

	// OPS-01: /metrics and /readyz are cluster-internal only. With server.ops_addr set (default :9090) they are served on
	// that separate port, which the ingress never routes to; otherwise (ops_addr "-") they share the main port (dev only).
	opsAddr := cfg.String("server.ops_addr", ":9090")
	probes := http.NewServeMux()
	probes.Handle("/healthz", ops.HealthzHandler())
	probes.Handle("/readyz", a.readyz())
	probes.Handle("/metrics", mx.Handler())
	a.mountPprof(probes, opsAddr)
	if opsAddr == "" || opsAddr == "-" {
		a.Mount("/healthz", ops.HealthzHandler())
		a.Mount("/readyz", a.readyz())
		a.Mount("/metrics", mx.Handler())
	} else {
		a.Mount("/healthz", ops.HealthzHandler()) // liveness only; no internals
		a.opsSrv = &http.Server{Addr: opsAddr, Handler: probes, ReadHeaderTimeout: 10 * time.Second}
	}
	if c != nil {
		// EXT4 #4d: mounts bypass the router chain, so the docs get the regular API limiter (after auth: per actor).
		docsRL := ratelimit.Middleware(limiter, ratelimit.RegularAPIRule(cfg.Limits.APIPerMinute, ipFn))
		docs := middleware.RequestID(middleware.SecurityHeaders(apiSecure)(c.auth.Middleware(docsRL(requireActor(c.system.DocsHandler("/api/docs/core.openapi.yaml"))))))
		a.Mount("/api/docs", docs)
		a.Mount("/api/openapi.json", docs)
	}
	a.Mount("/.well-known/security.txt", securityTxt(cfg.String("app.security_contact", ""), cfg.App.BaseURL))
	if dir := webDir(); dir != "" {
		a.Mount("/", spaChain(dir, secure))
	}
	return a.Serve(ctx)
}

func (a *App) readyz() http.Handler {
	return ops.ReadyzHandler(ops.Check{Name: "shutdown", Fn: func(context.Context) error {
		if a.draining.Load() {
			return errors.New("shutting down")
		}
		return nil
	}}, ops.DBCheck(a.Pool()), ops.MigrationCheck(a.Pool()))
}

// preAuthChain is middleware.StandardPreAuth without its final Timeout: the request deadline is applied per route
// (App.deadline: default server.request_timeout, module.WithTimeout, or none for module.Streaming), L1 / review X3.
func preAuthChain(opts middleware.StandardPreAuthOptions) []func(http.Handler) http.Handler {
	mws := middleware.StandardPreAuth(opts)
	return mws[:len(mws)-1] // StandardPreAuth documents Timeout as the last element (TestL_X3_PreAuthChainDropsTimeout)
}

func webDir() string {
	if d := os.Getenv("WEBKIT_WEB_DIR"); d != "" {
		return d
	}
	for _, d := range []string{"/app/web", "web/dist", "web/apps/demo/dist"} {
		if st, err := os.Stat(d + "/index.html"); err == nil && !st.IsDir() {
			return d
		}
	}
	return ""
}

func requireActor(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := module.ActorFrom(r.Context()); !ok {
			apierr.Write(w, r, apierr.Unauthenticated())
			return
		}
		h.ServeHTTP(w, r)
	})
}

// spaChain wraps the SPA with the mandatory SEC-02/SEC-21 headers (strict CSP, nosniff, frame-ancestors 'none'...).
func spaChain(dir string, secure middleware.SecurityHeadersOptions) http.Handler {
	return middleware.RequestID(middleware.SecurityHeaders(secure)(spaHandler(dir)))
}

// spaHandler serves the built SPA; unknown paths (client routes) fall back to index.html.
// Security headers (strict CSP without unsafe-inline, nosniff, frame-ancestors 'none', Referrer-Policy...) are applied by the caller.
func spaHandler(dir string) http.Handler {
	root := http.Dir(dir)
	fsrv := http.FileServer(root)
	sums := &sourceSums{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.URL.Path) // R2-S7: resolve ./ and ../ before any filesystem access
		if strings.ContainsRune(r.URL.Path, 0) {
			apierr.Write(w, r, apierr.New("not_found"))
			return
		}
		if p == "/api" || strings.HasPrefix(p, "/api/") {
			apierr.Write(w, r, apierr.New("not_found"))
			return
		}
		if ext := path.Ext(p); ext == ".br" || ext == ".gz" { // variants are reached by Accept-Encoding only
			apierr.Write(w, r, apierr.New("not_found"))
			return
		}
		if st, err := os.Stat(dir + p); err != nil || st.IsDir() { // #nosec G703 -- p is path.Clean of an absolute path
			w.Header().Set("Cache-Control", "no-cache")
			if servePrecompressed(w, r, root, sums, "/index.html") {
				return
			}
			http.ServeFile(w, r, dir+"/index.html")
			return
		}
		if strings.HasPrefix(p, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			if servePrecompressed(w, r, root, sums, p) {
				return
			}
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = p
		fsrv.ServeHTTP(w, r2)
	})
}

// securityTxt serves RFC 9116 /.well-known/security.txt (SEC-30). Contact: app.security_contact or a mailto on the base URL host.
func securityTxt(contact, baseURL string) http.Handler {
	if contact == "" {
		var host string // the host name only: a port or path of the base URL is not part of a mail domain
		if u, err := url.Parse(baseURL); err == nil {
			host = u.Hostname()
		}
		contact = "mailto:security@" + host
	}
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("Contact: " + contact + "\nExpires: " + time.Now().AddDate(1, 0, 0).UTC().Format(time.RFC3339) +
			"\nPreferred-Languages: vi, en\nCanonical: " + strings.TrimRight(baseURL, "/") + "/.well-known/security.txt\n"))
	})
}

// warnNoTrustedProxies reports the unsafe combination: empty trusted_proxies while the process runs in a cluster
// (or with an https base_url in production), i.e. almost certainly behind a reverse proxy (SECREV-M7). A dev deployment
// is not warned (CQ-10).
func warnNoTrustedProxies(cfg *config.Config, inCluster bool) bool {
	if len(cfg.Server.TrustedProxyPrefixes) > 0 || cfg.IsDev() {
		return false
	}
	return inCluster || (cfg.IsProduction() && strings.HasPrefix(cfg.App.BaseURL, "https://"))
}

// routeLimiter is the store of limits.rate_limit_store: "redis" (default; PLT-06/A64: replicas must share the counters
// of the sensitive routes), "postgres", or "memory" (per pod). Each store falls back to the next one when it fails, so
// an outage of Redis keeps the limits shared.
func (a *App) routeLimiter(memory *ratelimit.MemoryLimiter) (ratelimit.Limiter, error) {
	pg := &lazyPGLimiter{pool: a.Pool, fallback: memory, log: a.log}
	switch v := strings.TrimSpace(a.cfg.String("limits.rate_limit_store", "redis")); v {
	case "redis":
		return &redisLimiter{client: func() *rediskit.Client { return a.redis.client }, fallback: pg, log: a.log}, nil
	case "postgres":
		return pg, nil
	case "memory":
		return memory, nil
	default:
		return nil, fmt.Errorf("invalid config: limits.rate_limit_store: %q is not redis, postgres or memory", v)
	}
}

var errNoPool = errors.New("rate limiter: database pool not ready")

// lazyPGLimiter defers the pool lookup (the pool exists only after Build) and fails open to the per-pod limiter if the
// database limiter errors, so a DB blip never turns into a global outage of search/SSO.
type lazyPGLimiter struct {
	pool     func() *pgxpool.Pool
	fallback ratelimit.Limiter
	log      *slog.Logger
	pg       atomic.Pointer[ratelimit.PGLimiter]
}

// limiter returns the database limiter, or nil while there is no pool yet (nothing is cached then, so a call made
// before Build cannot leave the limiter without a database for the life of the process).
func (l *lazyPGLimiter) limiter() *ratelimit.PGLimiter {
	if pg := l.pg.Load(); pg != nil {
		return pg
	}
	pool := l.pool()
	if pool == nil {
		return nil
	}
	l.pg.CompareAndSwap(nil, ratelimit.NewPGLimiter(pool))
	return l.pg.Load()
}

func (l *lazyPGLimiter) Allow(ctx context.Context, scope, key string, limit int, window time.Duration) (ratelimit.Decision, error) {
	pg := l.limiter()
	if pg == nil {
		return l.fallback.Allow(ctx, scope, key, limit, window)
	}
	d, err := pg.Allow(ctx, scope, key, limit, window)
	if err != nil {
		l.log.Warn("pg rate limiter failed, using per-pod limiter", "err", err)
		return l.fallback.Allow(ctx, scope, key, limit, window)
	}
	return d, nil
}

// Add implements ratelimit.Counter (BulkReadAlertCounter, A65) with the same fail-open: a database error counts the
// rows in the per-pod fallback instead.
func (l *lazyPGLimiter) Add(ctx context.Context, scope, key string, n int, window time.Duration) (int, error) {
	pg := l.limiter()
	if pg == nil {
		if c, ok := l.fallback.(ratelimit.Counter); ok {
			return c.Add(ctx, scope, key, n, window)
		}
		return 0, errNoPool
	}
	total, err := pg.Add(ctx, scope, key, n, window)
	if err != nil {
		l.log.Warn("pg rate limiter failed, counting per pod", "err", err)
		if c, ok := l.fallback.(ratelimit.Counter); ok {
			return c.Add(ctx, scope, key, n, window)
		}
	}
	return total, err
}

// AddBatch implements ratelimit.BatchCounter (the bulk-read batcher, Q2) with the same fail-open per pod.
func (l *lazyPGLimiter) AddBatch(ctx context.Context, scope string, keys []string, ns []int, window time.Duration) ([]int, error) {
	pg := l.limiter()
	if pg == nil {
		if c, ok := l.fallback.(ratelimit.BatchCounter); ok {
			return c.AddBatch(ctx, scope, keys, ns, window)
		}
		return nil, errNoPool
	}
	totals, err := pg.AddBatch(ctx, scope, keys, ns, window)
	if err != nil {
		l.log.Warn("pg rate limiter failed, counting per pod", "err", err)
		if c, ok := l.fallback.(ratelimit.BatchCounter); ok {
			return c.AddBatch(ctx, scope, keys, ns, window)
		}
	}
	return totals, err
}

// lazyAuthz reads Deps.Authz at call time (it is provided during Build, after the middleware chain is declared).
type lazyAuthz struct{ a *App }

func (l lazyAuthz) Check(ctx context.Context, perm string, scope *module.ScopeRef) error {
	if l.a.deps.Authz == nil { // fail closed, like the route guard
		return apierr.Internal(errors.New("authz not configured"))
	}
	return l.a.deps.Authz.Check(ctx, perm, scope)
}
func (l lazyAuthz) ScopeFilter(ctx context.Context, perm, kind string) (module.ScopeSet, error) {
	if l.a.deps.Authz == nil {
		return module.ScopeSet{}, apierr.Internal(errors.New("authz not configured"))
	}
	return l.a.deps.Authz.ScopeFilter(ctx, perm, kind)
}
