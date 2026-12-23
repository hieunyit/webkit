package auditport

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/module"
)

// The context values below are the batch side of auditing (J1): the public go/platform/batch package sets them and
// the core audit service reads them, without either importing the other.

type (
	batchKey struct{}
	deferKey struct{}
)

// WithBatchID makes every audit entry written with ctx carry id as its batch_id.
func WithBatchID(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, batchKey{}, id)
}

// BatchID returns the batch_id set by WithBatchID.
func BatchID(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(batchKey{}).(uuid.UUID)
	return id, ok
}

// DeferredEntry is one buffered audit entry, with the context it was written with.
type DeferredEntry struct {
	Ctx    context.Context
	Entry  module.AuditEntry
	Plugin string // id of the writing plugin, "" for the core
}

// DeferredWriter writes entries buffered in a Deferred. Deferred.Flush calls it with consecutive entries of this
// writer, in order; their contexts no longer carry the Deferred, so nothing is buffered again.
type DeferredWriter interface {
	WriteDeferred(tx pgx.Tx, entries []DeferredEntry) error
}

// Deferred buffers the audit entries written with a context from WithDeferred (J1, go/platform/batch): a batch
// would otherwise take the chain head (FOR UPDATE) at its first object and hold it, blocking every audit write in
// the system and deadlocking with single-object writes that lock their row first and the chain head last. The batch
// drops the entries of objects that roll back (Truncate) and appends the rest at the end (Flush), in its
// transaction: the chain head is held only for those last appends, one entry per object as before.
type Deferred struct{ items []deferred }

type deferred struct {
	DeferredEntry
	w DeferredWriter
}

// WithDeferred makes the audit service's InTx buffer entries into d instead of writing them.
func WithDeferred(ctx context.Context, d *Deferred) context.Context {
	return context.WithValue(ctx, deferKey{}, d)
}

// DeferredFrom returns the buffer set by WithDeferred, or nil.
func DeferredFrom(ctx context.Context) *Deferred {
	d, _ := ctx.Value(deferKey{}).(*Deferred)
	return d
}

// Add buffers e, to be written by w at Flush.
func (d *Deferred) Add(w DeferredWriter, e DeferredEntry) {
	d.items = append(d.items, deferred{DeferredEntry: e, w: w})
}

// Len is the number of buffered entries (a mark for Truncate).
func (d *Deferred) Len() int { return len(d.items) }

// Truncate drops the entries buffered after mark (an object rolled back to its savepoint).
func (d *Deferred) Truncate(mark int) {
	clear(d.items[mark:])
	d.items = d.items[:mark]
}

// Flush writes the buffered entries in tx, in order, each run of the same writer in one WriteDeferred call.
func (d *Deferred) Flush(tx pgx.Tx) error {
	var run []DeferredEntry
	var w DeferredWriter
	flush := func() error {
		if len(run) == 0 {
			return nil
		}
		err := w.WriteDeferred(tx, run)
		run = run[:0]
		return err
	}
	for _, it := range d.items {
		if it.w != w {
			if err := flush(); err != nil {
				return err
			}
			w = it.w
		}
		e := it.DeferredEntry
		e.Ctx = WithDeferred(e.Ctx, nil)
		run = append(run, e)
	}
	if err := flush(); err != nil {
		return err
	}
	d.items = nil
	return nil
}
