// Package pgxpool is a stub of github.com/jackc/pgx/v5/pgxpool for the analyzer tests.
package pgxpool

import "context"

type Pool struct{}

func New(_ any, _ string) (*Pool, error) { return nil, nil }

func (*Pool) Query(_ context.Context, _ string, _ ...any) (any, error) { return nil, nil }

func (*Pool) QueryRow(_ context.Context, _ string, _ ...any) any { return nil }

func (*Pool) Exec(_ context.Context, _ string, _ ...any) (any, error) { return nil, nil }

func (*Pool) SendBatch(_ context.Context, _ any) any { return nil }

func (*Pool) CopyFrom(_ context.Context, _ any, _ []string, _ any) (int64, error) { return 0, nil }
