package webkit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/multitracer"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
	"github.com/hieunyit/webkit/go/platform/config"
)

// requireRedis refuses to serve without a Redis endpoint: it is a standard component of a deployment (docs/adr/ADR-redis.md).
// Only the address is required, not a live Redis: an outage, at startup too, makes the app read PostgreSQL. The commands
// (migrate, partitions, create-admin...) run without it.
// When it is missing the rest of the configuration is validated too (CQ-10), so one run lists every problem.
func requireRedis(cfg *config.Config) error {
	if cfg.Redis.URL != "" {
		return nil
	}
	verr := &config.ValidationError{Problems: []string{"redis.url: required to serve, set WEBKIT_REDIS_URL (dev: docker compose up -d redis, then redis://localhost:6379/0)"}}
	var rest *config.ValidationError
	if err := cfg.Validate(); errors.As(err, &rest) {
		verr.Problems = append(verr.Problems, rest.Problems...)
	} else if err != nil {
		return errors.Join(verr, err)
	}
	return verr
}

// redisLimiter counts in Redis and hands over to fallback (PostgreSQL) while Redis fails. The client exists after Connect.
type redisLimiter struct {
	client   func() *rediskit.Client
	fallback *lazyPGLimiter
	log      *slog.Logger
}

// failed logs an error once per cooldown of the client, not once per request.
func (l *redisLimiter) failed(err error) {
	if !errors.Is(err, rediskit.ErrUnavailable) {
		l.log.Warn("redis rate limiter failed, counting in postgres", "err", err)
	}
}

func (l *redisLimiter) Allow(ctx context.Context, scope, key string, limit int, window time.Duration) (ratelimit.Decision, error) {
	d, err := rediskit.NewLimiter(l.client()).Allow(ctx, scope, key, limit, window)
	if err != nil {
		l.failed(err)
		return l.fallback.Allow(ctx, scope, key, limit, window)
	}
	return d, nil
}

// Add implements ratelimit.Counter (A65).
func (l *redisLimiter) Add(ctx context.Context, scope, key string, n int, window time.Duration) (int, error) {
	total, err := rediskit.NewLimiter(l.client()).Add(ctx, scope, key, n, window)
	if err != nil {
		l.failed(err)
		return l.fallback.Add(ctx, scope, key, n, window)
	}
	return total, nil
}

// AddBatch implements ratelimit.BatchCounter (the bulk-read batcher).
func (l *redisLimiter) AddBatch(ctx context.Context, scope string, keys []string, ns []int, window time.Duration) ([]int, error) {
	totals, err := rediskit.NewLimiter(l.client()).AddBatch(ctx, scope, keys, ns, window)
	if err != nil {
		l.failed(err)
		return l.fallback.AddBatch(ctx, scope, keys, ns, window)
	}
	return totals, nil
}

// redisState is the Redis of the app (docs/adr/ADR-redis.md); zero for a command without WEBKIT_REDIS_URL.
type redisState struct {
	client      *rediskit.Client
	principals  *auth.PrincipalCache
	invalidator *auth.Invalidator
}

// openRedis runs before the DB pool opens, because the pool carries the invalidator. It does not connect: Redis may be
// down at startup. Every command that can write (serve, migrate, create-admin) invalidates.
func (a *App) openRedis() error {
	if a.redis.client != nil || a.cfg.Redis.URL == "" {
		return nil
	}
	m := hmac.New(sha256.New, []byte(a.cfg.Keys.PageToken))
	m.Write([]byte("webkit redis keys v1"))
	c, err := rediskit.New(rediskit.Options{URL: a.cfg.Redis.URL, Prefix: a.cfg.Redis.Prefix, KeySecret: m.Sum(nil),
		RequireTLS: a.cfg.IsProduction(), Observe: metrics.ObserveRedis})
	if err != nil {
		return fmt.Errorf("redis: %w", err)
	}
	a.redis.client = c
	a.redis.principals = auth.NewPrincipalCache(c)
	// Also with redis.principal_cache=false: other pods may still read the cache while the setting rolls out.
	a.redis.invalidator = auth.NewInvalidator(a.redis.principals, a.log)
	return nil
}

func (a *App) tracer() pgx.QueryTracer {
	switch {
	case a.redis.invalidator == nil:
		return a.dbTracer
	case a.dbTracer == nil:
		return a.redis.invalidator
	}
	return multitracer.New(a.dbTracer, a.redis.invalidator)
}

// usePrincipalCache lets reads use the cache. The CSRF key is the one secret every pod must share already.
func (a *App) usePrincipalCache(s *auth.Service) {
	if a.redis.principals == nil || !a.cfg.Redis.PrincipalCache {
		return
	}
	if len(s.Cfg.CSRFKey) < 16 {
		a.log.Warn("redis: principal cache off, WEBKIT_KEYS_CSRF is not set")
		return
	}
	if err := a.redis.principals.UseKey(s.Cfg.CSRFKey); err != nil {
		a.log.Warn("redis: principal cache off", "err", err)
		return
	}
	s.Principals = a.redis.principals
}

func (a *App) closeRedis() {
	if a.redis.client != nil {
		_ = a.redis.client.Close()
	}
}
