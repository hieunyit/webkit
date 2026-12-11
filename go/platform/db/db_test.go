package db

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func TestDB_NewIDUUIDv7(t *testing.T) {
	id1 := NewID()
	time.Sleep(2 * time.Millisecond)
	id2 := NewID()
	if id1.Version() != uuid.Version(7) || id2.Version() != uuid.Version(7) {
		t.Fatalf("expected UUIDv7, got v%d / v%d", id1.Version(), id2.Version())
	}
	if id1.String() >= id2.String() {
		t.Fatalf("expected time-ordered UUIDv7: %s >= %s", id1, id2)
	}
}

func TestSEC20_ConnectStatementTimeoutAndWithTx(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := Connect(ctx, dsn, 4)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer pool.Close()

	var st string
	if err := pool.QueryRow(ctx, `SHOW statement_timeout`).Scan(&st); err != nil {
		t.Fatalf("SHOW statement_timeout: %v", err)
	}
	if st != "10s" && st != "10000ms" {
		t.Fatalf("expected 10s statement_timeout, got %q", st)
	}

	// Verify WithTx rolls back on error
	sentinel := errors.New("rollback me")
	if err := WithTx(ctx, pool, func(tx pgx.Tx) error {
		var one int
		if err := tx.QueryRow(ctx, `SELECT 1`).Scan(&one); err != nil {
			return err
		}
		return sentinel
	}); !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}
