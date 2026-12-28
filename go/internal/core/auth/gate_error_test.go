package auth

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

func TestGateErrorMapsDatabaseRefusals(t *testing.T) {
	if err := gateError(&pgconn.PgError{Code: "42501"}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("42501: %v", err)
	}
	if err := gateError(&pgconn.PgError{Code: "WK401"}); !errors.Is(err, module.ErrReauthenticationRequired) {
		t.Fatalf("WK401: %v", err)
	}
	dup := &pgconn.PgError{Code: "23505", ConstraintName: "machine_credentials_generation_key"}
	err := gateError(dup)
	if e := apierr.From(err); e.Status != 409 {
		t.Fatalf("23505: want 409, got %d (%v)", e.Status, err)
	}
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe != dup {
		t.Fatal("23505: the SQLSTATE cause must stay reachable")
	}
	other := errors.New("boom")
	if !errors.Is(gateError(other), other) {
		t.Fatal("other errors pass through")
	}
}
