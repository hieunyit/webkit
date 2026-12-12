// Package pgxpool is a stub of github.com/jackc/pgx/v5/pgxpool for the analyzer tests.
package pgxpool

type Pool struct{}

func New(_ any, _ string) (*Pool, error) { return nil, nil }
