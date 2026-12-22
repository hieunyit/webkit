package backend

import (
	"context"

	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"example.com/app/plugins/hints/backend/helper"
)

func middle(ctx context.Context, pool *pgxpool.Pool, id module.ID) any {
	return widgetName(ctx, pool, id)
}

func outer(ctx context.Context, pool *pgxpool.Pool, id module.ID) any { return middle(ctx, pool, id) }

func viaLiteral(ctx context.Context, pool *pgxpool.Pool, id int) any {
	return func() any { return pool.QueryRow(ctx, "SELECT 1 WHERE $1", id) }()
}

func noQuery(id int) int { return id * 2 }

func Transitive(ctx context.Context, pool *pgxpool.Pool, ids []module.ID) { // want Transitive:"queryHelper"
	for _, id := range ids {
		_ = outer(ctx, pool, id) // want `\[warning\] outer inside a loop calls a helper containing a database lookup`
	}
}

func Literals(ctx context.Context, pool *pgxpool.Pool, ids []int) { // want Literals:"queryHelper"
	for _, id := range ids {
		_ = viaLiteral(ctx, pool, id) // want `\[warning\] viaLiteral inside a loop calls a helper`
	}
	fetch := func(id int) any { return pool.QueryRow(ctx, "SELECT 1 WHERE $1", id) }
	for _, id := range ids {
		_ = fetch(id) // want `\[warning\] fetch inside a loop calls a helper`
	}
}

func CrossPackage(ctx context.Context, pool *pgxpool.Pool, ids []int) { // want CrossPackage:"queryHelper"
	for _, id := range ids {
		_ = helper.Wrapped(ctx, pool, id) // want `\[warning\] Wrapped inside a loop calls a helper`
	}
}

func Negative(ctx context.Context, pool *pgxpool.Pool, ids []int) { // want Negative:"queryHelper"
	for _, id := range ids {
		_ = noQuery(id)
		_ = helper.Pure(id)
	}
	_ = outer(ctx, pool, module.ID{})
}

func OtherPGXCalls(ctx context.Context, pool *pgxpool.Pool, tx pgx.Tx, ids []int) { // want OtherPGXCalls:"queryHelper"
	for _, id := range ids {
		_, _ = pool.Exec(ctx, "UPDATE widgets SET n = 1 WHERE id = $1", id) // want `\[warning\].*Exec inside a loop may issue one database query`
		_ = pool.SendBatch(ctx, id)                                         // want `\[warning\].*SendBatch inside a loop`
		_, _ = pool.CopyFrom(ctx, id, nil, nil)                             // want `\[warning\].*CopyFrom inside a loop`
		_, _ = tx.Exec(ctx, "DELETE FROM widgets", id)                      // want `\[warning\].*Exec inside a loop`
	}
}
