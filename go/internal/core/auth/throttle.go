package auth

import (
	"context"
	"encoding/hex"
	"strings"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/auth/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/platform/db"
)

// Delay is the progressive delay after n consecutive failures for one (account, IP): none for the first two,
// then 1 s doubling up to 15 min. Accounts are never hard-locked (AUTH-04).
func Delay(n int) time.Duration {
	if n < 3 {
		return 0
	}
	e := n - 3
	if e > 10 {
		e = 10
	}
	d := time.Second << e
	if d > 15*time.Minute {
		d = 15 * time.Minute
	}
	return d
}

func throttleKey(parts ...string) string {
	return hex.EncodeToString(sha(([]byte(strings.ToLower(strings.Join(parts, "|"))))))
}

// Hit counts one event in a fixed window stored in Postgres and reports whether it is within limit.
func (s *Service) Hit(ctx context.Context, scope, key string, limit int, window time.Duration) (bool, time.Duration, error) {
	r, err := s.q().ThrottleHit(ctx, store.ThrottleHitParams{Scope: scope, Key: key, WindowSecs: window.Seconds()})
	if err != nil {
		return false, 0, err
	}
	if int(r.Count) > limit {
		return false, time.Until(r.WindowStart.Add(window)), nil
	}
	return true, 0, nil
}

// Blocked returns the remaining progressive delay for the key, if any.
func (s *Service) Blocked(ctx context.Context, scope, key string) (time.Duration, error) {
	until, err := s.q().ThrottleNextAllowed(ctx, store.ThrottleNextAllowedParams{Scope: scope, Key: key})
	if err != nil {
		if db.IsNoRows(err) {
			return 0, nil
		}
		return 0, err
	}
	return time.Until(*until), nil
}

// throttlePolicy is the progressive delay of a scope: base doubling from the threshold-th attempt on, capped at max.
type throttlePolicy struct {
	threshold int
	base, max time.Duration
}

var (
	acctIPPolicy  = throttlePolicy{threshold: 3, base: time.Second, max: 15 * time.Minute} // see Delay
	mfaUserPolicy = throttlePolicy{threshold: MaxMFAAttempts, base: 30 * time.Second, max: 15 * time.Minute}
)

// take reserves one attempt on (scope, key) before the credential is checked (EXTERNAL-7 4.5): the read-then-count
// sequence let N parallel guesses through one gate. It answers rate_limited while the delay runs. The caller calls
// Clear after a right credential; a wrong one needs nothing more.
func (s *Service) take(ctx context.Context, scope, key string, p throttlePolicy) error {
	_, err := s.q().ThrottleTake(ctx, store.ThrottleTakeParams{Scope: scope, Key: key, Threshold: int32(p.threshold), BaseSecs: p.base.Seconds(), MaxSecs: p.max.Seconds()})
	if !db.IsNoRows(err) {
		return err
	}
	wait, err := s.Blocked(ctx, scope, key)
	if err != nil {
		return err
	}
	return apierr.RateLimited(retrySecs(wait))
}

func (s *Service) Clear(ctx context.Context, scope, key string) {
	besteffort.Do(ctx, besteffort.OpHousekeeping, s.q().ThrottleClear(ctx, store.ThrottleClearParams{Scope: scope, Key: key}), "kind", "throttle_clear")
}
