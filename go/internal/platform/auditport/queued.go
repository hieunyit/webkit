package auditport

import (
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
)

// Plugin audit entries queued in a transaction (P7 queue, core_api.audit_append). The host chains a plugin's queued
// entries right after the commit of a Deps.Tx transaction (plugins.Manager.DrainingTx, read-your-writes); it used to
// do so after every plugin transaction, an extra core transaction per runner poll that queued nothing. TrackQueued
// and NoteQueued let it drain only after a transaction that queued an entry, and count the entries it queued (the
// host's estimate of the drain loop's backlog is in entries, the unit a drain reports). An entry queued on a
// transaction that is not tracked (a nested savepoint transaction, a plugin's own pool transaction) is chained by the
// drain loop.

var queued sync.Map // pgx.Tx -> *atomic.Int64

// TrackQueued starts tracking tx; the returned func stops tracking and reports how many entries NoteQueued saw on tx
// meanwhile. An untrackable tx reports 1: the caller drains, as before, and counts it as one entry.
func TrackQueued(tx pgx.Tx) (done func() int) {
	if !trackable(tx) {
		return func() int { return 1 }
	}
	n := new(atomic.Int64)
	queued.Store(tx, n)
	return func() int {
		queued.CompareAndDelete(tx, n)
		return int(n.Load())
	}
}

// NoteQueued records that one plugin audit entry was queued on tx (no-op when tx is not tracked).
func NoteQueued(tx pgx.Tx) {
	if !trackable(tx) {
		return
	}
	if n, ok := queued.Load(tx); ok {
		n.(*atomic.Int64).Add(1)
	}
}

func trackable(tx pgx.Tx) bool {
	return tx != nil && reflect.TypeOf(tx).Comparable()
}
