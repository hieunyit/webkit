package rediskit

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/hieunyit/webkit/go/internal/platform/ratelimit"
)

// windowScript adds ARGV[1] to the fixed-window counter KEYS[1] (window ARGV[2] ms, started by the first add) unless it
// already reached the limit ARGV[3] (0 = no limit). It returns {counted, total, ms left}. One script, so a counter can
// never be left without an expiry; Redis' clock decides the window, so pods with skewed clocks agree.
//
// A counter without time left (PTTL 0 in the last millisecond of its window, or -1 without an expiry) belongs to an
// ended window: the add starts a new one at ARGV[1] instead of counting on top of it. INCRBY by the difference keeps
// the command set of the documented ACL.
const windowScript = `
local total = tonumber(redis.call('GET', KEYS[1]) or '0')
local left = redis.call('PTTL', KEYS[1])
local limit = tonumber(ARGV[3])
if left <= 0 then
  total = redis.call('INCRBY', KEYS[1], tonumber(ARGV[1]) - total)
  redis.call('PEXPIRE', KEYS[1], ARGV[2])
  return {1, total, tonumber(ARGV[2])}
end
if limit > 0 and total >= limit then return {0, total, left} end
total = redis.call('INCRBY', KEYS[1], ARGV[1])
return {1, total, left}`

var window = redis.NewScript(windowScript)

// Limiter is the Redis implementation of ratelimit.Limiter, Counter and BatchCounter: limits hold across all pods
// without writing to PostgreSQL. It returns an error when Redis is down; wrap it with a fallback.
type Limiter struct{ c *Client }

func NewLimiter(c *Client) *Limiter { return &Limiter{c: c} }

var (
	_ ratelimit.Limiter      = (*Limiter)(nil)
	_ ratelimit.Counter      = (*Limiter)(nil)
	_ ratelimit.BatchCounter = (*Limiter)(nil)
)

func (l *Limiter) Allow(ctx context.Context, scope, key string, limit int, win time.Duration) (ratelimit.Decision, error) {
	if limit <= 0 || win <= 0 {
		return ratelimit.Decision{Allowed: true}, nil
	}
	var r []int64
	err := l.c.do(ctx, "rate_limit", func(ctx context.Context) (err error) {
		r, err = window.Run(ctx, l.c.rdb, []string{l.c.Key("rl", scope, key)}, 1, win.Milliseconds(), limit).Int64Slice()
		return err
	})
	if err != nil {
		return ratelimit.Decision{}, err
	}
	if len(r) != 3 {
		return ratelimit.Decision{}, errors.New("redis: unexpected reply of the window script")
	}
	reset := max(int(math.Ceil(float64(r[2])/1000)), 1)
	d := ratelimit.Decision{Allowed: r[0] == 1, Limit: limit, ResetSeconds: reset, WindowSeconds: int(math.Ceil(win.Seconds()))}
	if d.Allowed {
		d.Remaining = max(limit-int(r[1]), 0)
	} else {
		d.RetryAfterSeconds = reset
	}
	return d, nil
}

func (l *Limiter) Add(ctx context.Context, scope, key string, n int, win time.Duration) (int, error) {
	t, err := l.AddBatch(ctx, scope, []string{key}, []int{n}, win)
	if err != nil {
		return 0, err
	}
	return t[0], nil
}

// AddBatch sends all adds in one pipeline. It is all or nothing for the caller only: after an error some counters may
// have moved, and counting them again in the fallback store is harmless (a separate window).
func (l *Limiter) AddBatch(ctx context.Context, scope string, keys []string, ns []int, win time.Duration) ([]int, error) {
	if len(keys) != len(ns) {
		return nil, errors.New("redis: AddBatch needs one count per key")
	}
	if len(keys) == 0 {
		return nil, nil
	}
	out := make([]int, len(keys))
	err := l.c.do(ctx, "rate_limit", func(ctx context.Context) error {
		cmds := make([]*redis.Cmd, len(keys))
		// EVAL, not EVALSHA: a pipeline cannot recover from NOSCRIPT after a failover or a script flush.
		if _, err := l.c.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
			for i, k := range keys {
				cmds[i] = window.Eval(ctx, p, []string{l.c.Key("rl", scope, k)}, ns[i], win.Milliseconds(), 0)
			}
			return nil
		}); err != nil {
			return err
		}
		for i, cmd := range cmds {
			r, err := cmd.Int64Slice()
			if err != nil {
				return err
			}
			if len(r) != 3 {
				return errors.New("unexpected reply of the window script")
			}
			out[i] = int(r[1])
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
