package auth

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/go/internal/core/auth/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// AcctIPKey is the (email, IP) throttle key Login uses for password checks ("acct_ip" scope).
func (s *Service) AcctIPKey(ctx context.Context, userID uuid.UUID, meta ReqMeta) (string, error) {
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return throttleKey(u.Email, meta.IP), nil
}

// CheckLinkPassword checks the local password of userID for SSO confirmLink. The attempt counts in the (email, IP)
// throttle of Login ("acct_ip", EXT4 #4a), so guesses here slow down password logins, but that delay does not block
// here: the gate is the caller's TakeMFAAttempt, five attempts per session (SSO-05) plus the per-user delay.
func (s *Service) CheckLinkPassword(ctx context.Context, userID uuid.UUID, pw string, meta ReqMeta) (bool, error) {
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return false, err
	}
	good, _, err := s.checkPassword(ctx, throttleKey(u.Email, meta.IP), u, pw, false)
	return good, err
}

// checkPassword verifies pw against u (nil = unknown account) with constant work (AUTH-05). Order matters: the slot
// first, so a full server does not burn an attempt; then the attempt, reserved before the check; then the check.
// gate=false counts the attempt without refusing it while a delay runs. hasFactor (a confirmed second factor) is set for
// a right password only.
func (s *Service) checkPassword(ctx context.Context, key string, u *userRow, pw string, gate bool) (good, hasFactor bool, err error) {
	release, err := acquirePasswordSlot(ctx)
	if err != nil {
		return false, false, err
	}
	defer release()
	if err := s.take(ctx, "acct_ip", key, acctIPPolicy); err != nil && (gate || !isRateLimited(err)) {
		return false, false, err
	}
	hash := dummyHash()
	if u != nil && u.Hash != "" {
		hash = u.Hash
	}
	if !VerifyPassword(pw, hash) || u == nil || u.Hash == "" {
		return false, false, nil
	}
	hasFactor, err = s.q().ThrottleClearHasFactor(ctx, store.ThrottleClearHasFactorParams{Scope: "acct_ip", Key: key, UserID: u.ID})
	return err == nil, hasFactor, err
}

func isRateLimited(err error) bool {
	var ae *apierr.Error
	return errors.As(err, &ae) && ae.Code == apierr.CodeRateLimited
}
