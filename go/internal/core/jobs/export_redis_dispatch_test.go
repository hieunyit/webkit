package jobs

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// ClaimRedisDispatchOnly takes the Redis publish claim of one due job and stops there, as a replica killed between
// the claim and the publish would (tests).
func ClaimRedisDispatchOnly(ctx context.Context, s *Service) (uuid.UUID, bool, error) {
	id, _, ok, err := s.claimRedisDispatch(ctx)
	return id, ok, err
}

// PublishStale publishes a job id without a claim, as a stalled replica that publishes late would (tests).
func PublishStale(ctx context.Context, s *Service, id uuid.UUID) error {
	return s.Redis.PublishJob(ctx, id.String())
}

// RunSchedulesWith runs the cron loop with a fake timer (tests).
func RunSchedulesWith(ctx context.Context, s *Service, after func(time.Duration) <-chan time.Time) {
	s.runSchedules(ctx, after)
}

// NextScheduleTick exposes the cron loop's wait (tests).
func NextScheduleTick(now time.Time, failed bool) time.Duration { return nextScheduleTick(now, failed) }

// WarnRedisDispatchConfig runs the Init check of the Redis dispatch windows (tests).
func WarnRedisDispatchConfig(s *Service) { s.warnRedisDispatchConfig() }

// ReleaseRedisDispatch runs the release a worker does for a stream entry it could not claim (tests).
func ReleaseRedisDispatch(ctx context.Context, s *Service, id uuid.UUID) int64 {
	return s.releaseRedisDispatch(ctx, id)
}
