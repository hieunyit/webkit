package auth

import (
	"context"

	"github.com/google/uuid"
)

// AcctIPKey is the (email, IP) throttle key Login uses for password failures ("acct_ip" scope), for another password
// check of the same account (SSO confirmLink, EXT4 #4a).
func (s *Service) AcctIPKey(ctx context.Context, userID uuid.UUID, meta ReqMeta) (string, error) {
	u, err := s.userByID(ctx, userID)
	if err != nil {
		return "", err
	}
	return throttleKey(u.Email, meta.IP), nil
}

// AcctIPRecord counts a wrong password on key, or clears the throttle after a right one (as Login).
func (s *Service) AcctIPRecord(ctx context.Context, key string, passwordOK bool) error {
	if passwordOK {
		s.Clear(ctx, "acct_ip", key)
		return nil
	}
	return s.Fail(ctx, "acct_ip", key)
}
