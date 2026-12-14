package iam

import "context"

// RunInactiveLock exposes the nightly job to the package's external tests.
func (s *Service) RunInactiveLock(ctx context.Context) error { return s.runInactiveLock(ctx) }
