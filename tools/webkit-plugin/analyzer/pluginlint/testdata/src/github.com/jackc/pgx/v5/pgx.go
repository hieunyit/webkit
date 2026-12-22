// Package pgx is a stub of github.com/jackc/pgx/v5 for the analyzer tests.
package pgx

type Conn struct{}
type Rows interface{ Next() bool }

func Connect(_ any, _ string) (*Conn, error) { return nil, nil }

// Tx is the transaction interface: its methods are what a plugin calls inside Deps.DB transactions.
type Tx interface {
	Query(ctx any, sql string, args ...any) (Rows, error)
	Exec(ctx any, sql string, args ...any) (any, error)
}
