// Package pgx is a stub of github.com/jackc/pgx/v5 for the analyzer tests.
package pgx

type Conn struct{}
type Rows interface{ Next() bool }

func Connect(_ any, _ string) (*Conn, error) { return nil, nil }
