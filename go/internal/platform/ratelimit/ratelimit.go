// Package ratelimit implements in-memory (regular API) and PostgreSQL-backed (shared/auth) rate limiters (PLT-06, spec section 7).
package ratelimit

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

type Decision struct {
	Allowed           bool
	Limit             int
	Remaining         int
	ResetSeconds      int
	RetryAfterSeconds int
	WindowSeconds     int
}

type Limiter interface {
	Allow(ctx context.Context, scope, key string, limit int, window time.Duration) (Decision, error)
}

// DefaultMaxBuckets bounds MemoryLimiter map size so high-cardinality IP spray cannot OOM the pod.
const DefaultMaxBuckets = 50000

// MemoryLimiter is a per-replica fixed-window rate limiter for regular API traffic (limits.api_per_minute).
type MemoryLimiter struct {
	mu         sync.Mutex
	buckets    map[string]*memBucket
	now        func() time.Time
	lastGC     time.Time
	maxBuckets int
}

type memBucket struct {
	count int
	start time.Time
	win   time.Duration
}

func NewMemoryLimiter(nowFn ...func() time.Time) *MemoryLimiter {
	now := func() time.Time { return time.Now().UTC() }
	if len(nowFn) > 0 && nowFn[0] != nil {
		now = nowFn[0]
	}
	return &MemoryLimiter{
		buckets:    map[string]*memBucket{},
		now:        now,
		lastGC:     now(),
		maxBuckets: DefaultMaxBuckets,
	}
}

// SetMaxBuckets overrides the hard bucket cap (default DefaultMaxBuckets).
func (m *MemoryLimiter) SetMaxBuckets(n int) {
	m.mu.Lock()
	if n > 0 {
		m.maxBuckets = n
	}
	m.mu.Unlock()
}

// evictLocked runs periodic GC and enforces the hard maxBuckets cap (evicting expired entries first,
// then older entries if still at/above cap) so high-cardinality key spray cannot exhaust pod memory.
func (m *MemoryLimiter) evictLocked(now time.Time) {
	capN := m.maxBuckets
	if capN <= 0 {
		capN = DefaultMaxBuckets
	}
	full := len(m.buckets) >= capN
	gcDue := len(m.buckets) > 1000 && now.Sub(m.lastGC) > 5*time.Minute
	if !full && !gcDue {
		return
	}
	for k, b := range m.buckets {
		if now.Sub(b.start) >= b.win {
			delete(m.buckets, k)
		}
	}
	m.lastGC = now
	if len(m.buckets) < capN {
		return
	}
	// All buckets are still active within their window: evict the older half in O(n) without sorting,
	// falling back to trimming to half capacity if timestamps are identical (same-tick burst).
	target := capN / 2
	if target < 1 {
		clear(m.buckets)
		return
	}
	var minT, maxT time.Time
	first := true
	for _, b := range m.buckets {
		if first {
			minT, maxT, first = b.start, b.start, false
			continue
		}
		if b.start.Before(minT) {
			minT = b.start
		}
		if b.start.After(maxT) {
			maxT = b.start
		}
	}
	if maxT.After(minT) {
		mid := minT.Add(maxT.Sub(minT) / 2)
		for k, b := range m.buckets {
			if !b.start.After(mid) {
				delete(m.buckets, k)
			}
		}
	}
	for k := range m.buckets {
		if len(m.buckets) <= target {
			break
		}
		delete(m.buckets, k)
	}
}

func (m *MemoryLimiter) Allow(_ context.Context, scope, key string, limit int, window time.Duration) (Decision, error) {
	if limit <= 0 || window <= 0 {
		return Decision{Allowed: true}, nil
	}
	now := m.now()
	winSec := int(math.Ceil(window.Seconds()))
	bk := scope + "\x00" + key

	m.mu.Lock()
	defer m.mu.Unlock()

	b, ok := m.buckets[bk]
	if !ok || now.Sub(b.start) >= window {
		if !ok {
			m.evictLocked(now)
		}
		b = &memBucket{count: 0, start: now, win: window}
		m.buckets[bk] = b
	}
	reset := int(math.Ceil((window - now.Sub(b.start)).Seconds()))
	if reset < 1 {
		reset = 1
	}
	if b.count >= limit {
		return Decision{
			Allowed:           false,
			Limit:             limit,
			Remaining:         0,
			ResetSeconds:      reset,
			RetryAfterSeconds: reset,
			WindowSeconds:     winSec,
		}, nil
	}
	b.count++
	return Decision{
		Allowed:       true,
		Limit:         limit,
		Remaining:     limit - b.count,
		ResetSeconds:  reset,
		WindowSeconds: winSec,
	}, nil
}

// Counter adds n to the fixed-window counter of (scope, key) and returns the total after the add (A65: the bulk-read
// volume is counted in rows, not requests). A window that has ended restarts at n. MemoryLimiter counts per replica;
// PGLimiter counts in core.rate_limits, shared by every replica, so the crossing of a threshold is seen exactly once
// cluster-wide (the add that moves the total over it).
type Counter interface {
	Add(ctx context.Context, scope, key string, n int, window time.Duration) (total int, err error)
}

// Add implements Counter per replica (the buckets are those of Allow, keyed by scope).
func (m *MemoryLimiter) Add(_ context.Context, scope, key string, n int, window time.Duration) (int, error) {
	now := m.now()
	bk := scope + "\x00" + key
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.buckets[bk]
	if !ok || now.Sub(b.start) >= window {
		if !ok {
			m.evictLocked(now)
		}
		b = &memBucket{start: now, win: window}
		m.buckets[bk] = b
	}
	b.count += n
	return b.count, nil
}

// PGLimiter stores rate-limit counters in PostgreSQL (core.rate_limits) so limits hold across replicas & restarts.
// When now is nil (production default), queries use PostgreSQL now() to avoid cross-replica clock skew.
type PGLimiter struct {
	pool *pgxpool.Pool
	now  func() time.Time
}

func NewPGLimiter(pool *pgxpool.Pool, nowFn ...func() time.Time) *PGLimiter {
	var now func() time.Time
	if len(nowFn) > 0 && nowFn[0] != nil {
		now = nowFn[0]
	}
	return &PGLimiter{pool: pool, now: now}
}

func (p *PGLimiter) nowArg() *time.Time {
	if p.now == nil {
		return nil
	}
	t := p.now()
	return &t
}

func (p *PGLimiter) Allow(ctx context.Context, scope, key string, limit int, window time.Duration) (Decision, error) {
	if limit <= 0 || window <= 0 {
		return Decision{Allowed: true}, nil
	}
	winSec := int(math.Ceil(window.Seconds()))
	if winSec < 1 {
		winSec = 1
	}

	var count int
	var winStart, dbNow time.Time
	// Fast-path read when already over limit in an active window avoids row-lock and WAL write churn;
	// otherwise upsert atomically with DB now() (or injected test clock) and int32 overflow protection.
	err := p.pool.QueryRow(ctx, `
		WITH cur AS (
			SELECT count, window_start, COALESCE($3::timestamptz, now()) AS ts
			FROM core.rate_limits
			WHERE scope = $1 AND key = $2
			  AND count > $5
			  AND window_start + make_interval(secs => window_seconds) > COALESCE($3::timestamptz, now())
		),
		ups AS (
			INSERT INTO core.rate_limits (scope, key, count, window_start, window_seconds)
			SELECT $1, $2, 1, COALESCE($3::timestamptz, now()), $4
			WHERE NOT EXISTS (SELECT 1 FROM cur)
			ON CONFLICT (scope, key) DO UPDATE
			SET count = CASE
					WHEN core.rate_limits.window_start + make_interval(secs => core.rate_limits.window_seconds) <= COALESCE($3::timestamptz, now()) THEN 1
					ELSE LEAST(core.rate_limits.count::bigint + 1, 2147483647)::int
				END,
				window_start = CASE
					WHEN core.rate_limits.window_start + make_interval(secs => core.rate_limits.window_seconds) <= COALESCE($3::timestamptz, now()) THEN COALESCE($3::timestamptz, now())
					ELSE core.rate_limits.window_start
				END,
				window_seconds = $4
			RETURNING count, window_start, COALESCE($3::timestamptz, now()) AS ts
		)
		SELECT count, window_start, ts FROM cur
		UNION ALL
		SELECT count, window_start, ts FROM ups
	`, scope, key, p.nowArg(), winSec, limit).Scan(&count, &winStart, &dbNow)
	if err != nil {
		return Decision{}, err
	}

	elapsed := dbNow.Sub(winStart)
	reset := int(math.Ceil((window - elapsed).Seconds()))
	if reset < 1 {
		reset = 1
	}
	if count > limit {
		return Decision{
			Allowed:           false,
			Limit:             limit,
			Remaining:         0,
			ResetSeconds:      reset,
			RetryAfterSeconds: reset,
			WindowSeconds:     winSec,
		}, nil
	}
	return Decision{
		Allowed:       true,
		Limit:         limit,
		Remaining:     limit - count,
		ResetSeconds:  reset,
		WindowSeconds: winSec,
	}, nil
}

// Add implements Counter in core.rate_limits (one atomic upsert): the counter is shared by every replica.
func (p *PGLimiter) Add(ctx context.Context, scope, key string, n int, window time.Duration) (int, error) {
	winSec := int(math.Ceil(window.Seconds()))
	if winSec < 1 {
		winSec = 1
	}
	var total int
	err := p.pool.QueryRow(ctx, `
		INSERT INTO core.rate_limits (scope, key, count, window_start, window_seconds)
		VALUES ($1, $2, $5, COALESCE($3::timestamptz, now()), $4)
		ON CONFLICT (scope, key) DO UPDATE
		SET count = CASE
				WHEN core.rate_limits.window_start + make_interval(secs => core.rate_limits.window_seconds) <= COALESCE($3::timestamptz, now()) THEN $5
				ELSE LEAST(core.rate_limits.count::bigint + $5, 2147483647)::int
			END,
			window_start = CASE
				WHEN core.rate_limits.window_start + make_interval(secs => core.rate_limits.window_seconds) <= COALESCE($3::timestamptz, now()) THEN COALESCE($3::timestamptz, now())
				ELSE core.rate_limits.window_start
			END,
			window_seconds = $4
		RETURNING count
	`, scope, key, p.nowArg(), winSec, n).Scan(&total)
	return total, err
}

// CleanupBatch is the number of rows Cleanup deletes per statement (Q2): each batch is its own short transaction,
// so a large backlog never holds row locks or a long snapshot (autovacuum keeps up between batches).
const CleanupBatch = 1000

// Cleanup deletes the expired rows of core.rate_limits (window ended at or before now) in batches of CleanupBatch,
// until a batch comes back short or ctx ends, and returns the number deleted. Live windows are never touched.
//
// The candidate scan walks rate_limits_window_start_idx from the oldest window (ORDER BY window_start, LIMIT): rows
// older than the longest window are all expired, so each batch reads about CleanupBatch index entries; only the last
// batch meets the live rows of long windows (1 h), which the expiry predicate skips. FOR UPDATE SKIP LOCKED leaves a
// row an upsert is renewing to that upsert (the predicate is re-checked on the locked version). The jobs module runs
// it every 5 minutes (jobs.rate_limits_cleanup).
func (p *PGLimiter) Cleanup(ctx context.Context, now time.Time) (int64, error) {
	var total int64
	for {
		tag, err := p.pool.Exec(ctx, `
			WITH victims AS (
				SELECT scope, key FROM core.rate_limits
				 WHERE window_start < $1 AND window_start + make_interval(secs => window_seconds) <= $1
				 ORDER BY window_start
				 LIMIT $2
				   FOR UPDATE SKIP LOCKED)
			DELETE FROM core.rate_limits r USING victims v WHERE r.scope = v.scope AND r.key = v.key`,
			now, CleanupBatch)
		if err != nil {
			return total, err
		}
		total += tag.RowsAffected()
		if tag.RowsAffected() < CleanupBatch || ctx.Err() != nil {
			return total, nil
		}
	}
}

// WriteHeaders emits RateLimit-Policy and RateLimit response headers per spec section 3.3.
func WriteHeaders(w http.ResponseWriter, d Decision) {
	if d.Limit <= 0 {
		return
	}
	w.Header().Set("RateLimit-Policy", fmt.Sprintf("%d;w=%d", d.Limit, d.WindowSeconds))
	w.Header().Set("RateLimit", fmt.Sprintf("limit=%d, remaining=%d, reset=%d", d.Limit, d.Remaining, d.ResetSeconds))
}

type Rule struct {
	Scope      string
	Limit      int
	Window     time.Duration
	KeyFn      func(r *http.Request) string
	SilentDrop bool // true for POST /client-errors (spec section 7)
}

// Middleware enforces rule using limiter, writing RateLimit headers and 429 rate_limited (or 204 if SilentDrop).
func Middleware(limiter Limiter, rule Rule) func(http.Handler) http.Handler {
	keyFn := rule.KeyFn
	if keyFn == nil {
		keyFn = ByActorOrIP(nil)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dec, err := limiter.Allow(r.Context(), rule.Scope, keyFn(r), rule.Limit, rule.Window)
			if err != nil {
				// Fail open on transient store errors to avoid full outage? No — for security-critical PG limits callers
				// may want visibility; log/return 503 unavailable if PG is unreachable.
				apierr.Write(w, r, apierr.Unavailable(5).WithCause(err))
				return
			}
			WriteHeaders(w, dec)
			if !dec.Allowed {
				if rule.SilentDrop {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				apierr.Write(w, r, apierr.RateLimited(dec.RetryAfterSeconds))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ByActorOrIP keys by authenticated actor (subject_type:id), falling back to resolved client IP.
func ByActorOrIP(ipFn func(*http.Request) string) func(*http.Request) string {
	return func(r *http.Request) string {
		if a, ok := module.ActorFrom(r.Context()); ok {
			return a.SubjectType + ":" + a.ID.String()
		}
		if ipFn != nil {
			return "ip:" + ipFn(r)
		}
		return "ip:" + r.RemoteAddr
	}
}

// BySessionOrIP keys by active session ID, falling back to actor ID or client IP (spec section 7 /client-errors).
func BySessionOrIP(ipFn func(*http.Request) string) func(*http.Request) string {
	return func(r *http.Request) string {
		if a, ok := module.ActorFrom(r.Context()); ok {
			if a.SessionID != uuid.Nil {
				return "sess:" + a.SessionID.String()
			}
			return a.SubjectType + ":" + a.ID.String()
		}
		if ipFn != nil {
			return "ip:" + ipFn(r)
		}
		return "ip:" + r.RemoteAddr
	}
}

// ByIP keys strictly by client IP.
func ByIP(ipFn func(*http.Request) string) func(*http.Request) string {
	return func(r *http.Request) string {
		if ipFn != nil {
			return ipFn(r)
		}
		return r.RemoteAddr
	}
}

// Standard rules from spec section 7.
func RegularAPIRule(perMinute int, ipFn func(*http.Request) string) Rule {
	if perMinute <= 0 {
		perMinute = 600
	}
	return Rule{Scope: "api", Limit: perMinute, Window: time.Minute, KeyFn: ByActorOrIP(ipFn)}
}

func SearchRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "search", Limit: 60, Window: time.Minute, KeyFn: ByActorOrIP(ipFn)}
}

// DatasetsRule limits GET /datasets and POST /datasets/{id}:query per actor (R2, review R-M3): 60 per minute, so one
// user cannot keep the dataset registry's query slots busy; the registry also caps concurrent queries per actor.
func DatasetsRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "datasets", Limit: 60, Window: time.Minute, KeyFn: ByActorOrIP(ipFn)}
}

func ImportExportRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "dataio", Limit: 20, Window: time.Hour, KeyFn: ByActorOrIP(ipFn)}
}

func SCIMRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "scim", Limit: 300, Window: time.Minute, KeyFn: ByActorOrIP(ipFn)}
}

func ClientErrorsRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "client_errors", Limit: 30, Window: time.Minute, KeyFn: BySessionOrIP(ipFn), SilentDrop: true}
}

func AuthIPRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "auth_ip", Limit: 20, Window: time.Minute, KeyFn: ByIP(ipFn)}
}

func ReauthRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "reauth", Limit: 5, Window: 15 * time.Minute, KeyFn: ByActorOrIP(ipFn)}
}

func PasswordResetRequestRule(emailKeyFn func(*http.Request) string) Rule {
	return Rule{Scope: "password_reset_req", Limit: 3, Window: time.Hour, KeyFn: emailKeyFn}
}

func AuthTokenConfirmRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "auth_token_confirm", Limit: 10, Window: time.Hour, KeyFn: ByIP(ipFn)}
}

func SSOAuthRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "sso_auth", Limit: 30, Window: time.Minute, KeyFn: ByIP(ipFn)}
}

func SSOBackchannelLogoutRule(ipFn func(*http.Request) string) Rule {
	return Rule{Scope: "sso_backchannel_logout", Limit: 60, Window: time.Minute, KeyFn: ByIP(ipFn)}
}
