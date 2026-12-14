// Package rediskit is the optional Redis (7+, or Valkey 7.2+) store of the core: docs/adr/ADR-redis-optional.md.
// PostgreSQL stays the only required store and the source of truth. Redis holds only short-lived shared state, so every
// caller has a fallback and losing Redis, or everything in it, never fails a request.
package rediskit

import (
	"context"
	"crypto/hmac"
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
	// KeySecret (at least 16 bytes, the same on every pod) keys the hash of the variable part of a key. Without it, the
	// hash of an IP address could be reversed by trying them all.
	KeySecret []byte
	// Timeout bounds one operation, connection included (default 50 ms): Redis must never make a request slow.
	Timeout time.Duration
	// Cooldown is how long operations fail at once after an error (default 1 s), so that an outage costs one timeout
	// per cooldown and not one per request.
	Cooldown time.Duration
	// RequireTLS refuses redis:// and unverified TLS (app.deploy_env=production, same rule as db.url, SEC-18).
	RequireTLS bool
	// Observe, when set, is told about every operation that reached the network (metrics).
	Observe func(op string, d time.Duration, err error)
}

type Client struct {
	rdb       redis.UniversalClient
	prefix    string
	secret    []byte
	timeout   time.Duration
	cooldown  time.Duration
	downUntil atomic.Int64 // unix nanoseconds
	failures  atomic.Int64
	observe   func(op string, d time.Duration, err error)
}

type voidLogger struct{}

func (voidLogger) Printf(context.Context, string, ...any) {}

// go-redis prints every failed dial to stderr, unstructured; Observe and the returned errors already report them.
func init() { redis.SetLogger(voidLogger{}) }

// New validates o and returns a client. It does not connect: the app starts without Redis and runs on the fallbacks.
func New(o Options) (*Client, error) {
	u, err := url.Parse(o.URL)
	if err != nil || u.Host == "" || (u.Scheme != "redis" && u.Scheme != "rediss") {
		return nil, errors.New("redis.url must be redis://host:port/db or rediss://host:port/db") // never echo it: it holds the password
	}
	if strings.TrimSpace(o.Prefix) == "" {
		return nil, errors.New("redis key prefix must not be empty")
	}
	if len(o.KeySecret) < 16 {
		return nil, errors.New("redis key secret must have at least 16 bytes")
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
	ro.MaxRetries = -1   // a retried INCR counts twice, and the fallback is faster
	ro.DialerRetries = 1 // the cooldown decides when to try again
	ro.ContextTimeoutEnabled = true
	ro.DialTimeout, ro.ReadTimeout, ro.WriteTimeout, ro.PoolTimeout = o.Timeout, o.Timeout, o.Timeout, o.Timeout
	return &Client{rdb: redis.NewClient(ro), prefix: o.Prefix, secret: o.KeySecret, timeout: o.Timeout, cooldown: o.Cooldown, observe: o.Observe}, nil
}

func (c *Client) Close() error { return c.rdb.Close() }

// Failures is the number of failed operations since start (metrics); calls skipped during a cooldown do not count.
func (c *Client) Failures() int64 { return c.failures.Load() }

// Ping reports whether Redis answers. Use it for metrics and startup logs, never for readiness: the app works without Redis.
func (c *Client) Ping(ctx context.Context) error {
	return c.do(ctx, "ping", func(ctx context.Context) error { return c.rdb.Ping(ctx).Err() })
}

// Plain is a key under the deployment prefix whose parts are readable in Redis: fixed names, random ids and hashes of
// random secrets only. Personal data (an IP address, an e-mail) goes through Key.
func (c *Client) Plain(parts ...string) string { return c.prefix + strings.Join(parts, ":") }

// MGet reads keys in one round trip; a missing key is "" (no caller stores empty values).
func (c *Client) MGet(ctx context.Context, keys ...string) ([]string, error) {
	out := make([]string, len(keys))
	err := c.do(ctx, "mget", func(ctx context.Context) error {
		vals, err := c.rdb.MGet(ctx, keys...).Result()
		for i, v := range vals {
			out[i], _ = v.(string)
		}
		return err
	})
	return out, err
}

// Script is a Lua script, sent by hash after its first use. Keys it derives itself rule out Redis Cluster (one endpoint
// with failover is what the ADR asks for).
type Script struct{ s *redis.Script }

func NewScript(src string) Script { return Script{redis.NewScript(src)} }

// Run executes s and returns its integer result. must = also try during the cooldown: for an invalidation, skipping is
// worse than one more timeout.
func (c *Client) Run(ctx context.Context, op string, must bool, s Script, keys []string, args ...any) (int64, error) {
	var n int64
	fn := func(ctx context.Context) (err error) {
		n, err = s.s.Run(ctx, c.rdb, keys, args...).Int64()
		return err
	}
	if must {
		return n, c.try(ctx, op, fn)
	}
	return n, c.do(ctx, op, fn)
}

// Key builds a key under the deployment prefix. The variable part is hashed: it may hold an IP address or a user id,
// which must not be readable in Redis, and its length and characters are the caller's.
func (c *Client) Key(space string, parts ...string) string {
	h := hmac.New(sha256.New, c.secret)
	for _, p := range parts {
		h.Write([]byte(strconv.Itoa(len(p)) + ":" + p)) // hash.Hash never returns an error
	}
	return c.prefix + space + ":" + hex.EncodeToString(h.Sum(nil)[:16])
}

// do runs fn under the operation timeout, and fails at once while Redis is in its cooldown after an error. The end of
// the caller's own context is not held against Redis.
func (c *Client) do(ctx context.Context, op string, fn func(context.Context) error) error {
	if time.Now().UnixNano() < c.downUntil.Load() {
		return ErrUnavailable
	}
	return c.try(ctx, op, fn)
}

func (c *Client) try(ctx context.Context, op string, fn func(context.Context) error) error {
	octx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	start := time.Now()
	err := fn(octx)
	if errors.Is(err, redis.Nil) {
		err = nil // an answer, not a failure; callers see the missing value
	}
	if c.observe != nil && (err == nil || ctx.Err() == nil) { // a caller that left is not a Redis failure
		c.observe(op, time.Since(start), err)
	}
	if err == nil || ctx.Err() != nil {
		return err
	}
	if errors.Is(err, redis.ErrPoolTimeout) { // this pod is busy, Redis is not down: no cooldown for the other calls
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	c.failures.Add(1)
	c.downUntil.Store(time.Now().Add(c.cooldown).UnixNano())
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}
