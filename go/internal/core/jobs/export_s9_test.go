package jobs

import (
	"context"
	"time"
)

// RunSchedulesWith runs the cron loop with a fake timer (tests).
func RunSchedulesWith(ctx context.Context, s *Service, after func(time.Duration) <-chan time.Time) {
	s.runSchedules(ctx, after)
}

// NextScheduleTick exposes the cron loop's wait (tests).
func NextScheduleTick(now time.Time, failed bool) time.Duration { return nextScheduleTick(now, failed) }
