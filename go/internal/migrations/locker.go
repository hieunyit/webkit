package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5/pgconn"
)

// rowLocker serializes migration runs with a row lock on core.locks instead of goose's default session advisory lock
// (P7 re-review, H2 remainder): pg_advisory_lock is EXECUTE-able by PUBLIC unless a superuser revokes it, so with a
// non-superuser migrate role a plugin session could take goose's fixed advisory key and block every core migration.
// Plugin roles have no privilege on schema core, so they cannot take this lock. The lock lives in a transaction on a
// dedicated connection held for the whole run; Unlock ends it.
type rowLocker struct {
	name string

	mu   sync.Mutex
	conn *sql.Conn
	tx   *sql.Tx
}

func newRowLocker(schema string) *rowLocker { return &rowLocker{name: "migrate." + schema} }

// Lock implements lock.Locker.
func (l *rowLocker) Lock(ctx context.Context, db *sql.DB) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	// First run: core.locks does not exist yet (its migration has not run). Create it here as the migrate role; the
	// P7 migration uses CREATE TABLE IF NOT EXISTS with the same shape. A concurrent first run may race on the catalog:
	// retry once.
	ensure := func() error {
		if _, err := conn.ExecContext(ctx, `CREATE SCHEMA IF NOT EXISTS core`); err != nil {
			return err
		}
		_, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS core.locks (name text PRIMARY KEY)`)
		return err
	}
	if err := ensure(); err != nil {
		if err2 := ensure(); err2 != nil {
			_ = conn.Close()
			return fmt.Errorf("migrations: lock table: %w", errors.Join(err, err2))
		}
	}
	// The lock transaction sits idle for as long as the migrations run: neither the server's
	// idle_in_transaction_session_timeout (the lock would be lost silently in the middle of a long CREATE INDEX) nor the
	// statement_timeout may apply to it. It holds a row lock on core.locks and no snapshot, so it does not block CREATE
	// INDEX CONCURRENTLY; its transaction id does hold back vacuum cleanup until the run ends.
	//
	// A second migrator must not sit in a blocking INSERT while it waits: that statement holds a snapshot, and the
	// CREATE INDEX CONCURRENTLY of the migrator that holds the lock waits for every older snapshot to end, so the two
	// would wait for each other forever (review R-10; Postgres cannot see the cycle, it spans two sessions of one
	// process). The wait is therefore a series of short attempts: each INSERT gives up after lockAttempt
	// (lock_timeout, SQLSTATE 55P03) and the next one starts at once, so the waiter is blocked by the lock itself, never
	// by a timer, and no snapshot older than lockAttempt is ever held.
	for {
		if err := ctx.Err(); err != nil {
			_ = conn.Close()
			return err
		}
		got, err := l.attempt(ctx, conn)
		if err != nil {
			_ = conn.Close()
			return err
		}
		if got {
			l.conn = conn
			return nil
		}
	}
}

// lockAttempt bounds one INSERT of a waiting migrator (see Lock).
const lockAttempt = "200ms"

// attempt tries to take the row lock for at most lockAttempt. It reports false when the row is held by another run;
// on success l.tx holds the lock.
func (l *rowLocker) attempt(ctx context.Context, conn *sql.Conn) (bool, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	for _, q := range []string{"SET LOCAL idle_in_transaction_session_timeout = 0", "SET LOCAL statement_timeout = 0",
		"SET LOCAL lock_timeout = '" + lockAttempt + "'"} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			_ = tx.Rollback()
			return false, fmt.Errorf("migrations: locker %s: %w", q, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO core.locks (name) VALUES ($1) ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`, l.name); err != nil {
		_ = tx.Rollback()
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "55P03" { // lock_not_available: still held, try again
			return false, nil
		}
		return false, fmt.Errorf("migrations: lock %s: %w", l.name, err)
	}
	l.tx = tx
	return true, nil
}

// Unlock implements lock.Locker.
func (l *rowLocker) Unlock(context.Context, *sql.DB) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tx == nil {
		return nil
	}
	err := l.tx.Commit()
	_ = l.conn.Close()
	l.tx, l.conn = nil, nil
	return err
}

// Exclusive serializes whole migrate runs: it waits for, then holds, the core.locks row name until release (not
// "migrate.<module>", the name of a goose run). The lock of
// each goose run covers only that run; what comes between them (plugin roles, grants, hand-over of objects) changes the
// same catalog rows, and two overlapping migrators (a retried Job, migrate.on_start on several pods) would fail there
// with "tuple concurrently updated".
func Exclusive(ctx context.Context, db *sql.DB, name string) (release func(), err error) {
	l := &rowLocker{name: name}
	if err := l.Lock(ctx, db); err != nil {
		return nil, err
	}
	return func() { _ = l.Unlock(ctx, db) }, nil
}
