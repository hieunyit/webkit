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
// and NoteQueued let it drain only after a transaction that queued an entry. An entry queued on a transaction that
// is not tracked (a nested savepoint transaction, a plugin's own pool transaction) is chained by the drain loop.

var queued sync.Map // pgx.Tx -> *atomic.Bool

// TrackQueued starts tracking tx; the returned func stops tracking and reports whether NoteQueued saw tx meanwhile.
func TrackQueued(tx pgx.Tx) (done func() bool) {
	if !trackable(tx) {
		return func() bool { return true } // cannot be tracked: drain, as before
	}
	flag := new(atomic.Bool)
	queued.Store(tx, flag)
	return func() bool {
		queued.CompareAndDelete(tx, flag)
		return flag.Load()
	}
}

// NoteQueued records that a plugin audit entry was queued on tx (no-op when tx is not tracked).
func NoteQueued(tx pgx.Tx) {
	if !trackable(tx) {
		return
	}
	if f, ok := queued.Load(tx); ok {
		f.(*atomic.Bool).Store(true)
	}
}

func trackable(tx pgx.Tx) bool {
	return tx != nil && reflect.TypeOf(tx).Comparable()
}
