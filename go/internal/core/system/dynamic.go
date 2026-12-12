package system

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Hand-written SQL, not sqlc: core.goose_db_version is created by goose at migration time, so it is not part of
// the migrations sqlc reads as schema.

// migrationVersion returns the newest applied migration version (0 when none).
func migrationVersion(ctx context.Context, db *pgxpool.Pool) (int64, error) {
	var ver int64
	err := db.QueryRow(ctx, `SELECT COALESCE(MAX(version_id), 0) FROM core.goose_db_version`).Scan(&ver)
	return ver, err
}
