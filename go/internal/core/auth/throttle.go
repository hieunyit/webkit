package auth

import (
	"context"
	"encoding/hex"
	"strings"
	"time"

	"github.com/hieunyit/webkit/go/internal/core/auth/store"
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

// BlockedState is Blocked plus whether a throttle row exists at all (one statement), so callers can skip Clear.
func (s *Service) BlockedState(ctx context.Context, scope, key string) (wait time.Duration, exists bool, err error) {
	until, err := s.q().ThrottleState(ctx, store.ThrottleStateParams{Scope: scope, Key: key})
	if err != nil {
		if db.IsNoRows(err) {
			return 0, false, nil
		}
		return 0, false, err
	}
	if until != nil && time.Until(*until) > 0 {
		return time.Until(*until), true, nil
	}
	return 0, true, nil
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

// Fail records a failure and sets next_allowed_at from Delay.
func (s *Service) Fail(ctx context.Context, scope, key string) error {
	n, err := s.q().ThrottleFail(ctx, store.ThrottleFailParams{Scope: scope, Key: key})
	if err != nil {
		return err
	}
	if d := Delay(int(n)); d > 0 {
		err = s.q().ThrottleSetDelay(ctx, store.ThrottleSetDelayParams{Scope: scope, Key: key, DelaySecs: d.Seconds()})
	}
	return err
}

func (s *Service) Clear(ctx context.Context, scope, key string) {
	_ = s.q().ThrottleClear(ctx, store.ThrottleClearParams{Scope: scope, Key: key})
}
