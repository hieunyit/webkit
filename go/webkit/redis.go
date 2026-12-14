package webkit

import (
	"crypto/hmac"
	"crypto/sha256"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/multitracer"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/metrics"
	"github.com/hieunyit/webkit/go/internal/platform/rediskit"
)

// redisState is the optional Redis of the app (docs/adr/ADR-redis-optional.md); zero without WEBKIT_REDIS_URL.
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
