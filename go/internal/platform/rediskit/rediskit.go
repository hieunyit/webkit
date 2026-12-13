// Package rediskit is the optional Redis (7+, or Valkey 7.2+) store of the core: docs/adr/ADR-redis-optional.md.
// PostgreSQL stays the only required store and the source of truth. Redis holds only short-lived shared state, so every
// caller has a fallback and losing Redis, or everything in it, never fails a request.
package rediskit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrUnavailable is returned without touching the network while Redis is considered down (see Client.do).
var ErrUnavailable = errors.New("redis unavailable")

const (
	defaultTimeout  = 50 * time.Millisecond
	defaultCooldown = time.Second
)

type Options struct {
	// URL is redis://, or rediss:// for TLS with certificate verification. Secret: environment only.
	URL string
	// Prefix isolates this deployment's keys, e.g. "wk:prod:"; the ACL user of the deployment is limited to it.
	Prefix string
	// Timeout bounds one operation, connection included (default 50 ms): Redis must never make a request slow.
	Timeout time.Duration
	// Cooldown is how long operations fail at once after an error (default 1 s), so that an outage costs one timeout
	// per cooldown and not one per request.
	Cooldown time.Duration
	// RequireTLS refuses redis:// and unverified TLS (app.deploy_env=production, same rule as db.url, SEC-18).
	RequireTLS bool
}

type Client struct {
	rdb       redis.UniversalClient
	prefix    string
	timeout   time.Duration
	cooldown  time.Duration
	downUntil atomic.Int64 // unix nanoseconds
	failures  atomic.Int64
}

// New validates o and returns a client. It does not connect: the app starts without Redis and runs on the fallbacks.
func New(o Options) (*Client, error) {
	u, err := url.Parse(o.URL)
	if err != nil || u.Host == "" || (u.Scheme != "redis" && u.Scheme != "rediss") {
		return nil, errors.New("redis.url must be redis://host:port/db or rediss://host:port/db") // never echo it: it holds the password
	}
	if strings.TrimSpace(o.Prefix) == "" {
		return nil, errors.New("redis key prefix must not be empty")
	}
	ro, err := redis.ParseURL(o.URL)
	if err != nil {
		return nil, errors.New("redis.url is not a valid redis URL")
	}
	if o.RequireTLS && (ro.TLSConfig == nil || ro.TLSConfig.InsecureSkipVerify) {
		return nil, errors.New("redis.url must use rediss:// with certificate verification in production")
	}
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	if o.Cooldown <= 0 {
		o.Cooldown = defaultCooldown
	}
	ro.MaxRetries = -1 // a retried INCR counts twice, and the fallback is faster
	ro.ContextTimeoutEnabled = true
	ro.DialTimeout, ro.ReadTimeout, ro.WriteTimeout, ro.PoolTimeout = o.Timeout, o.Timeout, o.Timeout, o.Timeout
	return &Client{rdb: redis.NewClient(ro), prefix: o.Prefix, timeout: o.Timeout, cooldown: o.Cooldown}, nil
}

func (c *Client) Close() error { return c.rdb.Close() }

// Failures is the number of failed operations since start (metrics); calls skipped during a cooldown do not count.
func (c *Client) Failures() int64 { return c.failures.Load() }

// Ping reports whether Redis answers. Use it for metrics and startup logs, never for readiness: the app works without Redis.
func (c *Client) Ping(ctx context.Context) error {
	return c.do(ctx, func(ctx context.Context) error { return c.rdb.Ping(ctx).Err() })
}

// Key builds a key under the deployment prefix. The variable part is hashed: it may hold an IP address or a user id,
// which must not be readable in Redis, and its length and characters are the caller's.
func (c *Client) Key(space string, parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p)) + ":" + p)) // hash.Hash never returns an error
	}
	return c.prefix + space + ":" + hex.EncodeToString(h.Sum(nil)[:16])
}

// do runs fn under the operation timeout, and fails at once while Redis is in its cooldown after an error. The end of
// the caller's own context is not held against Redis.
func (c *Client) do(ctx context.Context, fn func(context.Context) error) error {
	if time.Now().UnixNano() < c.downUntil.Load() {
		return ErrUnavailable
	}
	octx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	err := fn(octx)
	if err == nil || errors.Is(err, redis.Nil) || ctx.Err() != nil {
		return err
	}
	c.failures.Add(1)
	c.downUntil.Store(time.Now().Add(c.cooldown).UnixNano())
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}
