package backend

import (
	"context"

	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgxpool"
)

func widgetName(ctx context.Context, pool *pgxpool.Pool, id module.ID) any {
	return pool.QueryRow(ctx, "SELECT name FROM widgets WHERE id = $1", id)
}
