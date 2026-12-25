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
// host's estimate of the drain loop's backlog is in entries, the unit a drain reports). audit.Service notes every
// plugin entry where it queues it, so a batch (entries appended at the end on the outer transaction) is covered.
//
// A tracked transaction is also known by its connection (pgx.Tx.Conn), which a savepoint transaction (tx.Begin)
// shares with its parent: an entry queued on a savepoint of the tracked transaction counts for it. The connection is
// held by the transaction until it ends, and tracking stops before. An entry queued on a transaction that is not
// tracked (a plugin's own pool transaction) is chained by the drain loop. Noting is only a hint to drain sooner: a
// wrong note costs one drain, a missed one delays the entry until the drain loop's next pass.

var queued sync.Map // pgx.Tx or *pgx.Conn -> *atomic.Int64

// TrackQueued starts tracking tx; the returned func stops tracking and reports how many entries NoteQueued saw on tx
// (or on a savepoint of it) meanwhile. An untrackable tx reports 1: the caller drains, as before, and counts it as one
// entry.
func TrackQueued(tx pgx.Tx) (done func() int) {
	if !trackable(tx) {
		return func() int { return 1 }
	}
	n := new(atomic.Int64)
	queued.Store(tx, n)
	conn := connOf(tx)
	if conn != nil {
		if _, taken := queued.LoadOrStore(conn, n); taken {
			conn = nil // already tracked through another transaction value: leave that registration alone
		}
	}
	return func() int {
		queued.CompareAndDelete(tx, n)
		if conn != nil {
			queued.CompareAndDelete(conn, n)
		}
		return int(n.Load())
	}
}

// NoteQueued records that one plugin audit entry was queued on tx (no-op when neither tx nor its connection is
// tracked).
func NoteQueued(tx pgx.Tx) {
	if !trackable(tx) {
		return
	}
	v, ok := queued.Load(tx)
	if !ok {
		if c := connOf(tx); c != nil {
			v, ok = queued.Load(c)
		}
	}
	if ok {
		v.(*atomic.Int64).Add(1)
	}
}

func trackable(tx pgx.Tx) bool {
	return tx != nil && reflect.TypeOf(tx).Comparable()
}

// connOf returns tx.Conn(), or nil when the transaction has none or its Conn panics (a test double, a wrapper that
// does not implement it): tracking by connection is best effort.
func connOf(tx pgx.Tx) (c *pgx.Conn) {
	defer func() {
		if recover() != nil {
			c = nil
		}
	}()
	return tx.Conn()
}
