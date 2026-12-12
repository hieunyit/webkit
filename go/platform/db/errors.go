package db

import (
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// IsUniqueViolation reports whether err is a Postgres unique_violation (23505). Handlers map it to
// apierr.AlreadyExists; nothing else may look at SQLSTATE codes.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// IsNoRows reports whether err is pgx.ErrNoRows, for flows where "no row" is control flow (dedupe, claim, upsert race)
// rather than a 404. Use NotFound when it should become an API error.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// NotFound maps pgx.ErrNoRows to apierr.NotFound and passes every other error through unchanged.
func NotFound(err error) error {
	if IsNoRows(err) {
		return apierr.NotFound()
	}
	return err
}
