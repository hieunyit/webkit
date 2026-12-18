package pluginiso

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// VerifyCoreAPI exposes verifyCoreAPI (the migrate job's core_api check) to the external tests.
func VerifyCoreAPI(ctx context.Context, tx pgx.Tx, id string) error {
	return verifyCoreAPI(ctx, tx, Grants{ID: id})
}
