package plugins

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/auditport"
	"github.com/hieunyit/webkit/go/internal/platform/hosttx"
	"github.com/hieunyit/webkit/go/module"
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

// txCommitFails runs fn and then fails the commit (the transaction is rolled back).
type txCommitFails struct{ tx pgx.Tx }

func (r txCommitFails) WithTx(_ context.Context, fn func(pgx.Tx) error) error {
	if err := fn(r.tx); err != nil {
		return err
	}
	return errors.New("commit failed")
}

// S11-MFOLD: DrainingTx registers the transaction it opens with hosttx and runs the OnAbort functions exactly when the
// transaction does not commit (fn error, failed commit, panic); a transaction it did not open is not a host
// transaction, and registration ends with fn.
func TestDrainingTxRunsAbortHooksUnlessCommitted(t *testing.T) {
	m := New(Config{}, nil)
	ctx := t.Context()
	boom := errors.New("boom")
	run := func(r module.TxRunner, fn func(pgx.Tx) error) (aborted int, registered bool, err error) {
		err = m.DrainingTx(r).WithTx(ctx, func(tx pgx.Tx) error {
			registered = hosttx.OnAbort(tx, func() { aborted++ })
			return fn(tx)
		})
		return aborted, registered, err
	}
	for _, c := range []struct {
		name    string
		r       module.TxRunner
		fn      func(pgx.Tx) error
		aborted int
	}{
		{"committed", txOnce{tx: &drainTx{}}, func(pgx.Tx) error { return nil }, 0},
		{"fn error", txOnce{tx: &drainTx{}}, func(pgx.Tx) error { return boom }, 1},
		{"commit failed", txCommitFails{tx: &drainTx{}}, func(pgx.Tx) error { return nil }, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			n, ok, _ := run(c.r, c.fn)
			if !ok || n != c.aborted {
				t.Fatalf("registered=%v aborted=%d, want true %d", ok, n, c.aborted)
			}
		})
	}
	t.Run("panic", func(t *testing.T) {
		n := 0
		func() {
			defer func() { _ = recover() }()
			_ = m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(ctx, func(tx pgx.Tx) error {
				hosttx.OnAbort(tx, func() { n++ })
				panic("boom")
			})
		}()
		if n != 1 {
			t.Fatalf("aborted=%d after a panic, want 1", n)
		}
	})
	t.Run("not a host transaction", func(t *testing.T) {
		if hosttx.OnAbort(&drainTx{}, func() {}) || hosttx.OnAbort(sliceTx{}, func() {}) {
			t.Fatal("a transaction the host did not open accepted an abort hook")
		}
		var inner pgx.Tx
		if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(ctx, func(tx pgx.Tx) error { inner = tx; return nil }); err != nil {
			t.Fatal(err)
		}
		if hosttx.OnAbort(inner, func() {}) {
			t.Fatal("registration outlived the transaction")
		}
	})
}

// S11-MFOLD: in a machine request the queued entries are chained by the drain loop (woken, off the request path) when
// it runs; otherwise, and for every other request, right after the commit as before.
func TestDrainingTxDefersDrainForMachineRequests(t *testing.T) {
	m := New(Config{}, nil)
	drains := 0
	m.SetAuditDrain(func(context.Context) (int, error) { drains++; return 0, nil })
	queue := func(tx pgx.Tx) error { auditport.NoteQueued(tx); return nil }
	machine := actorctx.WithMachineRequest(t.Context())
	if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(machine, queue); err != nil || drains != 1 {
		t.Fatalf("no drain loop: err=%v drains=%d, want a drain after the commit", err, drains)
	}
	m.auditLoopOn.Store(true) // as RunAuditLoop does
	defer m.auditLoopOn.Store(false)
	drains = 0
	if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(machine, queue); err != nil || drains != 0 {
		t.Fatalf("machine request: err=%v drains=%d, want none on the request path", err, drains)
	}
	select {
	case <-m.auditWake:
	default:
		t.Fatal("the drain loop was not woken")
	}
	if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(t.Context(), queue); err != nil || drains != 1 {
		t.Fatalf("other request: err=%v drains=%d, want a drain after the commit", err, drains)
	}
	// A drain loop that falls behind: once machineDrainLag entries were left to it, a machine request chains its
	// entries itself again; the drain loop's measure of the queue resets the estimate.
	drains = 0
	m.auditBehind.Store(0)
	// The drain chains the entry: a drain that chains nothing while the estimate stays behind is retried (P4-02).
	m.SetAuditDrain(func(context.Context) (int, error) { drains++; return 1, nil })
	for i := range machineDrainLag {
		if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(machine, queue); err != nil || drains != 0 {
			t.Fatalf("machine request %d: err=%v drains=%d, want none on the request path", i, err, drains)
		}
	}
	if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(machine, queue); err != nil || drains != 1 {
		t.Fatalf("machine request with the loop behind: err=%v drains=%d, want a drain after the commit", err, drains)
	}
	m.SetAuditPending(func(context.Context) (int, error) { return 0, nil })
	m.measureAuditBehind(t.Context()) // as the drain loop does after a pass that left the estimate positive
	if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(machine, queue); err != nil || drains != 1 {
		t.Fatalf("machine request after the loop caught up: err=%v drains=%d, want none on the request path", err, drains)
	}
	// A drain that chained entries but not all of them lowers the estimate by what it chained.
	m.auditBehind.Store(machineDrainLag + 50)
	m.SetAuditDrain(func(context.Context) (int, error) { drains++; return 100, nil })
	m.drainAudit(t.Context())
	if got := m.auditBehind.Load(); got != machineDrainLag-50 {
		t.Fatalf("estimate after chaining 100: %d, want %d", got, machineDrainLag-50)
	}
	m.drainAudit(t.Context())
	m.drainAudit(t.Context())
	if got := m.auditBehind.Load(); got != 0 {
		t.Fatalf("estimate went to %d, want it clamped at 0", got)
	}
}

// S11-MFOLD: machine requests that find the drain loop behind share one drain instead of queueing their own.
func TestDrainBehindSharesOneDrain(t *testing.T) {
	m := New(Config{}, nil)
	var drains atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	m.SetAuditDrain(func(context.Context) (int, error) {
		if drains.Add(1) == 1 {
			close(started)
			<-release
		}
		return 0, nil
	})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); m.drainBehind(t.Context()) }()
	<-started
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); m.drainBehind(t.Context()) }()
	}
	time.Sleep(200 * time.Millisecond) // the followers find the drain in flight
	close(release)
	wg.Wait()
	if n := drains.Load(); n != 1 {
		t.Fatalf("%d drains, want the followers to wait for the one in flight", n)
	}
	m.drainBehind(t.Context())
	if n := drains.Load(); n != 2 {
		t.Fatalf("%d drains after the flight ended, want a new one", n)
	}
}

// P4-01: the backlog estimate counts queued entries, not transactions. A machine request that queues several entries
// per transaction must make later machine requests drain on the request path once machineDrainLag entries (not
// transactions) were left to the drain loop; the drain lowers the estimate by the entries it chained, so both sides use
// the same unit.
func TestDrainingTxBacklogCountsEntries(t *testing.T) {
	const perTx = 5
	m := New(Config{}, nil)
	drains := 0
	m.SetAuditDrain(func(context.Context) (int, error) { drains++; return 0, nil })
	m.auditLoopOn.Store(true)
	defer m.auditLoopOn.Store(false)
	queue := func(tx pgx.Tx) error {
		for range perTx {
			auditport.NoteQueued(tx)
		}
		return nil
	}
	machine := actorctx.WithMachineRequest(t.Context())
	for i := range machineDrainLag / perTx {
		if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(machine, queue); err != nil || drains != 0 {
			t.Fatalf("machine request %d: err=%v drains=%d, want none on the request path", i, err, drains)
		}
	}
	if got := m.auditBehind.Load(); got != machineDrainLag {
		t.Fatalf("estimate = %d after %d entries, want %d", got, machineDrainLag, machineDrainLag)
	}
	if err := m.DrainingTx(txOnce{tx: &drainTx{}}).WithTx(machine, queue); err != nil || drains == 0 {
		t.Fatalf("machine request past the lag: err=%v drains=%d, want a drain on the request path", err, drains)
	}
}

// P4-02: DrainPlugin claims rows with SKIP LOCKED, so a drain that runs while another one holds the oldest rows
// returns 0 at once. drainBehind must still hold a machine request back while the queue is behind: it joins the
// drain loop's pass in flight on this pod, and when its drain chained nothing while the estimate stays above
// machineDrainLag (another pod's drain holds the rows), it waits and tries again, up to drainBehindWait.
func TestDrainBehindWaitsWhileRowsAreHeld(t *testing.T) {
	t.Run("the drain loop's pass in flight", func(t *testing.T) {
		m := New(Config{}, nil)
		var active atomic.Int32
		first, release := make(chan struct{}), make(chan struct{})
		var calls, total atomic.Int32
		m.SetAuditDrain(func(context.Context) (int, error) {
			total.Add(1)
			if active.Add(1) > 1 { // rows locked by the pass in flight: SKIP LOCKED skips them all
				active.Add(-1)
				return 0, nil
			}
			defer active.Add(-1)
			if calls.Add(1) == 1 {
				close(first)
				<-release
				return machineDrainLag, nil
			}
			return 0, nil
		})
		m.auditBehind.Store(machineDrainLag + 50)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		loop := make(chan struct{})
		go func() { defer close(loop); m.RunAuditLoop(ctx) }()
		<-first
		done := make(chan struct{})
		go func() { defer close(done); m.drainBehind(t.Context()) }()
		select {
		case <-done:
			t.Fatal("drainBehind returned while the drain loop held the oldest rows")
		case <-time.After(300 * time.Millisecond):
		}
		// The request joined the loop's pass: it started no drain of its own (which would skip the held rows and retry).
		if n := total.Load(); n != 1 {
			t.Fatalf("%d drains while the loop's pass was in flight, want the request to wait for that one", n)
		}
		close(release)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("drainBehind did not return after the pass ended")
		}
		cancel()
		<-loop
	})
	t.Run("rows held elsewhere", func(t *testing.T) {
		m := New(Config{}, nil)
		var calls atomic.Int32
		m.SetAuditDrain(func(context.Context) (int, error) {
			if calls.Add(1) < 4 {
				return 0, nil // another pod's drain holds the rows
			}
			return 100, nil
		})
		m.auditBehind.Store(machineDrainLag + 50)
		m.drainBehind(t.Context())
		if n := calls.Load(); n != 4 {
			t.Fatalf("%d drains, want drainBehind to retry until a drain chains entries", n)
		}
	})
	t.Run("bounded", func(t *testing.T) {
		m := New(Config{}, nil)
		m.SetAuditDrain(func(context.Context) (int, error) { return 0, nil })
		m.auditBehind.Store(machineDrainLag + 50)
		start := time.Now()
		m.drainBehind(t.Context())
		if d := time.Since(start); d > drainBehindWait+time.Second {
			t.Fatalf("drainBehind waited %v, want at most about %v", d, drainBehindWait)
		}
	})
}

// P4-02 review: drainBehindWait bounds the whole wait, also when the request itself starts the drain: that drain gets
// what is left of the budget, not the 3 s of a drain loop pass.
func TestDrainBehindBoundsItsOwnDrain(t *testing.T) {
	m := New(Config{}, nil)
	m.SetAuditDrain(func(ctx context.Context) (int, error) { <-ctx.Done(); return 0, ctx.Err() }) // a drain that waits
	m.auditBehind.Store(machineDrainLag + 50)
	start := time.Now()
	m.drainBehind(t.Context())
	if d := time.Since(start); d > drainBehindWait+500*time.Millisecond {
		t.Fatalf("drainBehind waited %v, want about %v", d, drainBehindWait)
	}
}
