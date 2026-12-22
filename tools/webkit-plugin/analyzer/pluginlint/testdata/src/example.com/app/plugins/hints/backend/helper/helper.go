// Package helper holds a query helper in another package of the same plugin (found through analysis facts).
package helper

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Lookup(ctx context.Context, pool *pgxpool.Pool, id int) any {
	return pool.QueryRow(ctx, "SELECT name FROM widgets WHERE id = $1", id)
}

// Wrapped reaches the query only through Lookup (cross-package and transitive).
func Wrapped(ctx context.Context, pool *pgxpool.Pool, id int) any { return Lookup(ctx, pool, id) }

func Pure(id int) int { return id + 1 }
