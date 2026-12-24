package pluginiso_test

import (
	"context"
	"sync"
	"testing"
	"time"
)

// waitForLock returns once a backend of this database runs query and waits on a lock. It fails the test when finished
// closes first (the statement completed without waiting) or after 20 s.
func (g *gateEnv) waitForLock(t *testing.T, query string, finished <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var n int
		if err := g.core.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query = $1`, query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			return
		}
		select {
		case <-finished:
			t.Fatalf("completed without waiting for the other transaction: %s", query)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("not waiting on a lock after 20 s: %s", query)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// restoreShared undoes, at the end of the test, a condition on a row that outlives the harness (core.permissions is
// not recreated by newGate). The restore statement is idempotent.
func restoreShared(t *testing.T, m *machineHarness, c machineCondition) {
	switch c.name {
	case "permission became global only", "permission module changed", "grant role renamed":
		args := c.args
		if c.fixArgs != nil {
			args = c.fixArgs
		}
		t.Cleanup(func() { // t.Context() is already cancelled here
			if _, err := m.g.core.Exec(context.Background(), c.fixSQL, args(m.g)...); err != nil {
				t.Error(err)
			}
		})
	}
}

const machineRequireSQL = `SELECT core_api.machine_require($1)`

// lockConditions adds, for the two lock tests only, the changes that cannot be undone within one harness: deletions
// (ON DELETE CASCADE removes the credential) and a new service account owner (core.machine_retire revokes). The owner
// itself cannot be deleted while it owns the service account (service_accounts_owner_user_id_fkey).
func lockConditions() []machineCondition {
	sa := func(g *gateEnv) []any { return []any{g.intent.ServiceAccountID} }
	return append(machineConditions(),
		machineCondition{name: "plugin deleted", breakSQL: `DELETE FROM core.plugins WHERE id=$1`,
			args: func(*gateEnv) []any { return []any{pid} }, keepRevoked: true},
		machineCondition{name: "service account deleted", breakSQL: `DELETE FROM core.service_accounts WHERE id=$1`, args: sa, keepRevoked: true},
		machineCondition{name: "service account owner changed", breakSQL: `WITH u AS (INSERT INTO core.users(id,email,name)
 VALUES (gen_random_uuid(), gen_random_uuid()::text||'@example.com', 'T') RETURNING id)
 UPDATE core.service_accounts SET owner_user_id=(SELECT id FROM u) WHERE id=$1`, args: sa},
	)
}

// A change that revokes or narrows a machine credential, committed while a runner transaction that passed
// core_api.machine_require is still open, waits for that transaction to end (it is ordered after the runner's write),
// and the next request is refused. machine_require locks only the credential row; each case reaches it through the
// row itself, a retirement trigger, ON DELETE CASCADE or a fence trigger (migration 202612290930).
func TestMachineChangeWaitsForOpenMachineTransaction(t *testing.T) {
	const run = "p2iso/claim"
	for _, c := range lockConditions() {
		t.Run(c.name, func(t *testing.T) {
			m := newMachineHarness(t)
			restoreShared(t, m, c)
			cred := m.exchange(t, false)
			if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
				t.Fatalf("baseline: %d", code)
			}
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock() // a failed case must not leave the request (and the server) waiting
			m.held = func() { close(entered); <-release }
			reqDone := make(chan struct{})
			var reqCode int
			go func() {
				defer close(reqDone)
				reqCode, _, _ = m.do(t.Context(), run, cred.token, &cred.cert, nil)
			}()
			select {
			case <-entered:
			case <-reqDone:
				t.Fatalf("runner transaction refused before the change: %d", reqCode)
			}
			m.held = nil
			wDone := make(chan struct{})
			var wErr error
			go func() {
				defer close(wDone)
				_, wErr = m.g.core.Exec(t.Context(), c.breakSQL, c.args(m.g)...)
			}()
			m.g.waitForLock(t, c.breakSQL, wDone)
			unblock()
			<-reqDone
			if reqCode != 200 {
				t.Fatalf("runner transaction that held the lock: %d", reqCode)
			}
			<-wDone
			if wErr != nil {
				t.Fatal(wErr)
			}
			if code := m.status(t, run, cred.token, &cred.cert, nil); code == 200 {
				t.Fatal("credential still accepted after the change committed")
			}
		})
	}
}

// The other order: the change is made but not committed when the runner transaction asks machine_require. The check
// waits for it and then refuses by the changed condition itself (a retirement revocation is undone inside the same
// change, so the credential row alone does not decide).
func TestMachineRequireWaitsForUncommittedChange(t *testing.T) {
	const run = "p2iso/claim"
	for _, c := range lockConditions() {
		if c.name == "certificate hash differs" {
			continue // a TLS-layer condition, not read by machine_require
		}
		t.Run(c.name, func(t *testing.T) {
			m := newMachineHarness(t)
			restoreShared(t, m, c)
			cred := m.exchange(t, false)
			if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
				t.Fatalf("baseline: %d", code)
			}
			ctx := t.Context()
			tx, err := m.g.core.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			if _, err := tx.Exec(ctx, c.breakSQL, c.args(m.g)...); err != nil {
				t.Fatal(err)
			}
			if !c.keepRevoked {
				if _, err := tx.Exec(ctx, `UPDATE core.machine_credentials SET revoked_at = NULL
					WHERE service_account_id = $1 AND revoked_at IS NOT NULL`, m.g.intent.ServiceAccountID); err != nil {
					t.Fatal(err)
				}
			}
			reqDone := make(chan struct{})
			var reqCode int
			go func() {
				defer close(reqDone)
				reqCode, _, _ = m.do(ctx, run, cred.token, &cred.cert, nil)
			}()
			m.g.waitForLock(t, machineRequireSQL, reqDone)
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			<-reqDone
			if reqCode != 403 {
				t.Fatalf("machine_require accepted after waiting for the change: %d", reqCode)
			}
			if c.fixSQL != "" {
				c.restore(t, m.g)
				if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
					t.Fatalf("did not recover once restored: %d", code)
				}
			}
		})
	}
}
