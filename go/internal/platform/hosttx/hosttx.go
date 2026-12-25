// Package hosttx tracks the plugin transactions the host opened itself and will end itself (plugins.Manager.DrainingTx
// hands them to plugin code inside Deps.Tx.WithTx). Core code may give such a transaction something it would not
// give a transaction value the plugin passed in (a plugin can wrap pgx.Tx and see every statement and argument sent on
// the wrapper), provided it can undo it when the transaction does not commit: OnAbort registers that undo.
package hosttx

import (
	"reflect"
	"sync"

	"github.com/jackc/pgx/v5"
)

type entry struct {
	mu      sync.Mutex
	ended   bool
	onAbort []func()
}

var open sync.Map // pgx.Tx -> *entry

// Track registers tx as a host transaction. Call end when the plugin code that received tx returns (before the commit):
// it stops the tracking and returns the functions registered with OnAbort, which the caller runs once it knows the
// transaction did not commit.
func Track(tx pgx.Tx) (end func() []func()) {
	if !trackable(tx) {
		return func() []func() { return nil }
	}
	e := &entry{}
	open.Store(tx, e)
	return func() []func() {
		open.CompareAndDelete(tx, e)
		e.mu.Lock()
		defer e.mu.Unlock()
		e.ended = true
		return e.onAbort
	}
}

// OnAbort registers fn to run after tx ends without a commit. It reports false, registering nothing, when tx is not a
// tracked host transaction (a plugin's own transaction, a wrapper, a nested savepoint transaction) or already ended.
func OnAbort(tx pgx.Tx, fn func()) bool {
	if !trackable(tx) {
		return false
	}
	v, ok := open.Load(tx)
	if !ok {
		return false
	}
	e := v.(*entry)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ended {
		return false
	}
	e.onAbort = append(e.onAbort, fn)
	return true
}

func trackable(tx pgx.Tx) bool {
	return tx != nil && reflect.TypeOf(tx).Comparable()
}
