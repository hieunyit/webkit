package auth

import (
	"context"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// maintenanceRetryAfter matches the Retry-After of the Maintenance middleware (serve.go).
const maintenanceRetryAfter = 120

func (s *Service) maintenanceOn(ctx context.Context) bool {
	if s.Settings == nil {
		return false
	}
	var m struct{ Enabled bool }
	if err := s.Settings.GetInto(ctx, "core.maintenance", &m); err != nil {
		return false // same as the Maintenance middleware
	}
	return m.Enabled
}

// MaintenanceDenied returns 503 unavailable with is_maintenance while core.maintenance is on and the user is not a
// super admin (COR-03): the sign-in steps stay open during maintenance so a super admin can sign in, but nobody else
// gets a session. Call it only once the credentials are proven, so that 401 vs 503 says nothing about who is a super
// admin, and before anything is written for the user (session, login history, MFA factor).
func (s *Service) MaintenanceDenied(ctx context.Context, super bool) error {
	if super || !s.maintenanceOn(ctx) {
		return nil
	}
	return apierr.Unavailable(maintenanceRetryAfter).With("is_maintenance", true)
}

// MaintenanceDeniedFor is MaintenanceDenied for a user id (uuid.Nil, an account about to be created: never a super
// admin).
func (s *Service) MaintenanceDeniedFor(ctx context.Context, userID uuid.UUID) error {
	if !s.maintenanceOn(ctx) {
		return nil
	}
	super := false
	if userID != uuid.Nil {
		v, err := s.q().UserIsSuper(ctx, userID)
		if err != nil {
			return err
		}
		super = v
	}
	return s.MaintenanceDenied(ctx, super)
}
