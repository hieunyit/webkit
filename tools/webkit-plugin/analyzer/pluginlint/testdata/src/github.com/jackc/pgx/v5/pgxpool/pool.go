// Package pgxpool is a stub of github.com/jackc/pgx/v5/pgxpool for the analyzer tests.
package pgxpool

import "context"

type Pool struct{}

func New(_ any, _ string) (*Pool, error) { return nil, nil }

func (*Pool) Query(_ context.Context, _ string, _ ...any) (any, error) { return nil, nil }

func (*Pool) QueryRow(_ context.Context, _ string, _ ...any) any { return nil }
