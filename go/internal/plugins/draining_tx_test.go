package plugins

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/auditport"
)

type drainTx struct{ pgx.Tx }

// sliceTx is not comparable, so it cannot be tracked.
type sliceTx struct {
	pgx.Tx
	_ []int
}

type txOnce struct{ tx pgx.Tx }

func (r txOnce) WithTx(_ context.Context, fn func(pgx.Tx) error) error { return fn(r.tx) }

// DrainingTx chains queued plugin audit entries after a commit only when the transaction queued one through the
// plugin's Deps.Audit (auditport.NoteQueued): read-your-writes is kept, and a transaction that queued nothing (a
// runner poll) no longer costs a drain transaction. An untrackable transaction keeps the old behaviour.
func TestDrainingTxDrainsOnlyAfterQueuedEntries(t *testing.T) {
	m := New(Config{}, nil)
	drains := 0
	m.SetAuditDrain(func(context.Context) (int, error) { drains++; return 0, nil })
	ctx := t.Context()
	boom := errors.New("boom")
	cases := []struct {
		name string
		tx   pgx.Tx
		fn   func(pgx.Tx) error
		want int
		err  error
	}{
		{name: "nothing queued", tx: &drainTx{}, fn: func(pgx.Tx) error { return nil }},
		{name: "entry queued", tx: &drainTx{}, fn: func(tx pgx.Tx) error { auditport.NoteQueued(tx); return nil }, want: 1},
		{name: "entry queued twice", tx: &drainTx{}, fn: func(tx pgx.Tx) error {
			auditport.NoteQueued(tx)
			auditport.NoteQueued(tx)
			return nil
		}, want: 1},
		{name: "rolled back", tx: &drainTx{}, fn: func(tx pgx.Tx) error { auditport.NoteQueued(tx); return boom }, err: boom},
		{name: "another transaction queued", tx: &drainTx{}, fn: func(pgx.Tx) error { auditport.NoteQueued(&drainTx{}); return nil }},
		{name: "untrackable transaction", tx: sliceTx{}, fn: func(pgx.Tx) error { return nil }, want: 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			drains = 0
			err := m.DrainingTx(txOnce{tx: c.tx}).WithTx(ctx, c.fn)
			if !errors.Is(err, c.err) {
				t.Fatalf("err = %v, want %v", err, c.err)
			}
			if drains != c.want {
				t.Fatalf("drains = %d, want %d", drains, c.want)
			}
		})
	}
	// Tracking ends with the transaction: a later NoteQueued on the same value is not remembered.
	tx := &drainTx{}
	drains = 0
	if err := m.DrainingTx(txOnce{tx: tx}).WithTx(ctx, func(pgx.Tx) error { return nil }); err != nil {
		t.Fatal(err)
	}
	auditport.NoteQueued(tx)
	if err := m.DrainingTx(txOnce{tx: tx}).WithTx(ctx, func(pgx.Tx) error { return nil }); err != nil || drains != 0 {
		t.Fatalf("stale mark drained: %v %d", err, drains)
	}
}
