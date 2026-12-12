package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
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
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		_ = conn.Close()
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO core.locks (name) VALUES ($1) ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`, l.name); err != nil {
		_ = tx.Rollback()
		_ = conn.Close()
		return fmt.Errorf("migrations: lock %s: %w", l.name, err)
	}
	l.conn, l.tx = conn, tx
	return nil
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
