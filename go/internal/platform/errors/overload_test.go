package errors

import (
	"context"
	stderrors "errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestInternalMapsDBOverloadTo503(t *testing.T) {
	for name, err := range map[string]error{
		"statement_timeout": fmt.Errorf("x: %w", &pgconn.PgError{Code: "57014"}),
		"lock_timeout":      &pgconn.PgError{Code: "55P03"},
		"deadline":          fmt.Errorf("y: %w", context.DeadlineExceeded),
	} {
		if e := Internal(err); e.Status != 503 {
			t.Errorf("%s: status %d want 503", name, e.Status)
		}
	}
	if e := Internal(stderrors.New("boom")); e.Status != 500 {
		t.Errorf("plain error: status %d want 500", e.Status)
	}
}
