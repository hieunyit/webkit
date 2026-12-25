package pluginiso_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/module"
)

// S11-MFOLD (migration 202612291000): the authentication of a runner request writes its request ticket, and the
// plugin transaction the host opened consumes it in core_api.machine_require. These tests hold the guarantees of a
// transaction-bound proof for the ticket: nobody but the host writes or reads one, it is used once, it is never sent on
// a transaction the host did not open, and it does not outlive a transaction that did not commit or a request that did
// not use it.

const runRoute = "p2iso/claim"

func (g *gateEnv) tickets(t *testing.T) []uuid.UUID {
	t.Helper()
	rows, err := g.core.Query(t.Context(), `SELECT id FROM core.machine_tx_proofs WHERE transaction_id IS NULL AND runner_id = $1`, g.intent.RunnerID)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// captureTicket records, before the plugin transaction starts, the ticket the request's authentication wrote.
func (m *machineHarness) captureTicket(t *testing.T) *uuid.UUID {
	t.Helper()
	var id uuid.UUID
	m.between = func() {
		ids := m.g.tickets(t)
		if len(ids) != 1 {
			t.Errorf("tickets after authentication: %d, want 1", len(ids))
			return
		}
		id = ids[0]
	}
	return &id
}

func isInsufficientPrivilege(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "42501"
}

// pluginRequire calls machine_require with id as the plugin role in a transaction of its own.
func (g *gateEnv) pluginRequire(t *testing.T, id uuid.UUID) error {
	t.Helper()
	return pgx.BeginFunc(t.Context(), g.b.Pool(pid), func(tx pgx.Tx) error {
		var runner uuid.UUID
		return tx.QueryRow(t.Context(), machineRequireSQL, id).Scan(&runner)
	})
}

func TestMachineTicketPluginRoleCannotMintReadOrReuse(t *testing.T) {
	m := newMachineHarness(t)
	g := m.g
	cred := m.exchange(t, false)
	ticket := m.captureTicket(t)
	if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
		t.Fatalf("request: %d", code)
	}
	m.between = nil
	if *ticket == uuid.Nil {
		t.Fatal("no ticket captured")
	}
	if n := len(g.tickets(t)); n != 0 {
		t.Fatalf("%d tickets left after a committed request", n)
	}
	// Used once: the same id, even known to the plugin, is refused in any later transaction.
	if err := g.pluginRequire(t, *ticket); !isInsufficientPrivilege(err) {
		t.Fatalf("consumed ticket reused: %v", err)
	}
	// The plugin role can neither write nor read tickets (no usage on schema core), so it can neither mint one nor
	// learn a live one.
	pool := g.b.Pool(pid)
	ctx := t.Context()
	minted := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO core.machine_tx_proofs (id,plugin_id,action,runner_id,service_account_id,scope_kind,
		scope_id,env,protocol,generation,expires_at) VALUES ($1,$2,'require',$3,$4,'group',$5,'prod','1',$6,now()+interval '15 seconds')`,
		minted, pid, g.intent.RunnerID, g.intent.ServiceAccountID, g.intent.Human.Scope.ID, cred.gen); !isInsufficientPrivilege(err) {
		t.Fatalf("plugin role wrote a ticket: %v", err)
	}
	if _, err := pool.Exec(ctx, `SELECT id FROM core.machine_tx_proofs`); !isInsufficientPrivilege(err) {
		t.Fatalf("plugin role read the tickets: %v", err)
	}
	if err := g.pluginRequire(t, minted); !isInsufficientPrivilege(err) {
		t.Fatalf("unknown ticket accepted: %v", err)
	}
	// A transaction-bound proof cannot be turned into a ticket either: only rows without a transaction id are tickets,
	// and the table refuses a ticket for enrollment or revocation.
	if _, err := g.core.Exec(ctx, `INSERT INTO core.machine_tx_proofs (id,plugin_id,action,runner_id,service_account_id,scope_kind,
		scope_id,env,protocol,generation,human_proof,expires_at) VALUES ($1,$2,'revoke',$3,$4,'group',$5,'prod','1',$6,$1,now()+interval '15 seconds')`,
		uuid.New(), pid, g.intent.RunnerID, g.intent.ServiceAccountID, g.intent.Human.Scope.ID, cred.gen); err == nil {
		t.Fatal("a revoke ticket was accepted")
	}
}

// A ticket does not outlive a plugin transaction that did not commit: refused by machine_require, rolled back by the
// handler after the check, or refused for its isolation level.
func TestMachineTicketDroppedWhenTransactionDoesNotCommit(t *testing.T) {
	m := newMachineHarness(t)
	g := m.g
	cred := m.exchange(t, false)
	gone := func(t *testing.T, id *uuid.UUID) {
		t.Helper()
		if *id == uuid.Nil {
			t.Fatal("no ticket captured")
		}
		if n := len(g.tickets(t)); n != 0 {
			t.Fatalf("%d tickets left", n)
		}
		if err := g.pluginRequire(t, *id); !isInsufficientPrivilege(err) {
			t.Fatalf("ticket of an aborted transaction accepted: %v", err)
		}
	}
	t.Run("rolled back after the check", func(t *testing.T) {
		ticket := m.captureTicket(t)
		m.post = func(context.Context, pgx.Tx) error { return errors.New("handler failed") }
		defer func() { m.post = nil }()
		if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 403 {
			t.Fatalf("request: %d", code)
		}
		if err := *m.requireErr.Load(); err != nil {
			t.Fatalf("the check itself failed: %v", err)
		}
		gone(t, ticket)
	})
	t.Run("refused", func(t *testing.T) {
		ticket := m.captureTicket(t)
		capture := m.between
		m.between = func() {
			capture()
			g.exec(t, `UPDATE core.service_accounts SET status='disabled' WHERE id=$1`, g.intent.ServiceAccountID)
			g.unrevoke(t)
		}
		if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 403 {
			t.Fatalf("request: %d", code)
		}
		if err := *m.requireErr.Load(); !errors.Is(err, module.ErrPermissionDenied) {
			t.Fatalf("RequireInTx: %v", err)
		}
		g.exec(t, `UPDATE core.service_accounts SET status='active' WHERE id=$1`, g.intent.ServiceAccountID)
		g.unrevoke(t)
		gone(t, ticket)
	})
	t.Run("repeatable read", func(t *testing.T) {
		ticket := m.captureTicket(t)
		m.inTx = func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SET TRANSACTION ISOLATION LEVEL REPEATABLE READ`)
			return err
		}
		defer func() { m.inTx = nil }()
		if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 403 {
			t.Fatalf("request: %d", code)
		}
		if err := *m.requireErr.Load(); !errors.Is(err, auth.ErrMachineTxIsolation) {
			t.Fatalf("RequireInTx: %v, want ErrMachineTxIsolation", err)
		}
		gone(t, ticket)
	})
	m.between = nil
	if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
		t.Fatalf("credential unusable afterwards: %d", code)
	}
}

// RequireInTx is a gate for the rest of the transaction only when it runs on the transaction itself. Called inside a
// savepoint that the plugin then rolls back (ROLLBACK TO SAVEPOINT), what core_api.machine_require did is undone: the
// credential row is no longer locked for the rest of the transaction, and the ticket it consumed is back. That ticket
// is not usable by anyone (its id never leaves the host, which marks it used) and expires after 15 seconds; the proof
// cleanup removes it. The contract (module.Machines, docs/architecture/human-transaction-authorization.md) says not to
// call RequireInTx inside a savepoint that may be rolled back.
func TestMachineRequireInsideRolledBackSavepoint(t *testing.T) {
	m := newMachineHarness(t)
	g := m.g
	cred := m.exchange(t, false)
	// locked reports whether a writer of the credential row would wait (NOWAIT: 55P03 instead of waiting).
	locked := func(ctx context.Context) bool {
		_, err := g.core.Exec(ctx, `SELECT 1 FROM core.machine_credentials WHERE runner_id = $1 FOR UPDATE NOWAIT`, g.intent.RunnerID)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "55P03" {
			return true
		}
		if err != nil {
			t.Errorf("lock probe: %v", err)
		}
		return false
	}
	t.Run("on the transaction", func(t *testing.T) {
		var held bool
		m.post = func(ctx context.Context, tx pgx.Tx) error { held = locked(ctx); return nil }
		defer func() { m.post = nil }()
		if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
			t.Fatalf("request: %d", code)
		}
		if !held {
			t.Fatal("the credential row was not locked after RequireInTx")
		}
		if n := len(g.tickets(t)); n != 0 {
			t.Fatalf("%d tickets left after a committed request", n)
		}
	})
	t.Run("inside a rolled-back savepoint", func(t *testing.T) {
		ticket := m.captureTicket(t)
		var held bool
		m.inTx = func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SAVEPOINT plugin_sp`)
			return err
		}
		m.post = func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT plugin_sp`); err != nil {
				return err
			}
			held = locked(ctx)
			return nil
		}
		defer func() { m.inTx, m.post, m.between = nil, nil, nil }()
		if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
			t.Fatalf("request: %d", code)
		}
		if held {
			t.Fatal("the credential row stayed locked after ROLLBACK TO SAVEPOINT; update the contract")
		}
		left := g.tickets(t)
		if len(left) != 1 || left[0] != *ticket {
			t.Fatalf("tickets left: %v, want the consumed ticket %v back", left, *ticket)
		}
		g.exec(t, `DELETE FROM core.machine_tx_proofs WHERE id = $1`, *ticket)
	})
	if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
		t.Fatalf("credential unusable afterwards: %d", code)
	}
}

type denyAuthz struct{}

func (denyAuthz) Check(_ context.Context, perm string, _ *module.ScopeRef) error {
	return &module.PermissionError{Permission: perm}
}
func (denyAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{}, nil
}

// A request that never reaches a plugin transaction leaves no ticket behind.
func TestMachineTicketReleasedWhenUnused(t *testing.T) {
	m := newMachineHarness(t)
	cred := m.exchange(t, false)
	m.guard = denyAuthz{}
	if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 403 {
		t.Fatalf("request: %d", code)
	}
	if n := len(m.g.tickets(t)); n != 0 {
		t.Fatalf("%d tickets left by a request refused before its transaction", n)
	}
}

// recordingTx is a plugin's wrapper around its transaction: it sees every statement and argument sent through it.
type recordingTx struct {
	pgx.Tx
	mu   *sync.Mutex
	sqls *[]string
	args *[]any
}

func (r recordingTx) note(sql string, args []any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	*r.sqls = append(*r.sqls, sql)
	*r.args = append(*r.args, args...)
}

func (r recordingTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	r.note(sql, args)
	return r.Tx.QueryRow(ctx, sql, args...)
}

func (r recordingTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	r.note(sql, args)
	return r.Tx.Query(ctx, sql, args...)
}

func (r recordingTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.note(sql, args)
	return r.Tx.Exec(ctx, sql, args...)
}

// The ticket id is sent only on the transaction the host opened. RequireInTx on any other transaction value (a
// wrapper, the plugin's own pool transaction) gets a transaction-bound proof, as before, and the unused ticket is
// deleted by that same host statement.
func TestMachineTicketNeverSentOnPluginTransaction(t *testing.T) {
	m := newMachineHarness(t)
	cred := m.exchange(t, false)
	ticket := m.captureTicket(t)
	var mu sync.Mutex
	var sqls []string
	var args []any
	m.wrap = func(tx pgx.Tx) pgx.Tx { return recordingTx{Tx: tx, mu: &mu, sqls: &sqls, args: &args} }
	if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
		t.Fatalf("request: %d", code)
	}
	mu.Lock()
	defer mu.Unlock()
	if *ticket == uuid.Nil {
		t.Fatal("no ticket captured")
	}
	for _, a := range args {
		if a == *ticket {
			t.Fatal("the ticket id was sent on the plugin's transaction value")
		}
	}
	if len(sqls) != 2 || sqls[1] != machineRequireSQL {
		t.Fatalf("statements on the wrapper: %q, want the transaction id read, then machine_require of a bound proof", sqls)
	}
	if n := len(m.g.tickets(t)); n != 0 {
		t.Fatalf("%d tickets left", n)
	}
}

// The router's guard of a runner route (rbac.Service.Check) costs no statement on the credential scope, which the
// authentication of the request has just matched exactly, and still looks up any other scope.
func TestMachineRouteGuardUsesAuthentication(t *testing.T) {
	b := newBudget(t)
	cred := b.m.exchange(t, false)
	authz := b.m.guard
	other := uuid.New()
	var otherErr error
	b.m.guard = guardFunc(func(ctx context.Context, perm string, scope *module.ScopeRef) error {
		otherErr = authz.Check(ctx, perm, &module.ScopeRef{Module: scope.Module, Kind: scope.Kind, ID: other})
		return authz.Check(ctx, perm, scope)
	})
	c := b.measure(t, cred, 1, nil)
	var pe *module.PermissionError
	if !errors.As(otherErr, &pe) {
		t.Fatalf("another scope: %v, want a permission error", otherErr)
	}
	// The other scope was looked up (its ancestors, from the scope provider on the plugin pool, do not reach the token
	// scope); the credential scope added nothing to the authentication and the transaction.
	if c.plugin.auto != 1 || c.host.stmts != 1 {
		t.Fatalf("cost: %s", c)
	}
}

type guardFunc func(context.Context, string, *module.ScopeRef) error

func (f guardFunc) Check(ctx context.Context, perm string, scope *module.ScopeRef) error {
	return f(ctx, perm, scope)
}
func (guardFunc) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{}, nil
}

// S11-MFOLD: the ticket id stays a bound parameter whatever db.query_exec_mode the plugin pools use. Under the simple
// protocol pgx would otherwise write it into the statement text, which every session of the plugin role reads in
// pg_stat_activity.query.
func TestMachineTicketNotInStatementTextUnderSimpleProtocol(t *testing.T) {
	m := newMachineHarnessWith(t, newGateWith(t, gateOpts{execMode: pgx.QueryExecModeSimpleProtocol}))
	cred := m.exchange(t, false)
	ticket := m.captureTicket(t)
	var seen []string
	m.held = func() { // the plugin transaction is open, machine_require was its last statement
		rows, err := m.g.b.Pool(pid).Query(context.Background(),
			`SELECT query FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND query LIKE '%machine_require%'`)
		if err != nil {
			t.Error(err)
			return
		}
		seen, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Error(err)
		}
	}
	if code := m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
		t.Fatalf("request: %d", code)
	}
	if *ticket == uuid.Nil || len(seen) == 0 {
		t.Fatalf("ticket %v, statements seen %q: the check saw nothing", *ticket, seen)
	}
	for _, q := range seen {
		if strings.Contains(q, ticket.String()) {
			t.Fatalf("the ticket id is in the statement text other plugin sessions read: %q", q)
		}
	}
}

// S11-MFOLD: the guard skips the binding lookup only on exactly the credential scope (module, kind and id) for the
// token owner. Another kind, another module, an ancestor, a descendant or another actor is refused or gets the full
// check (a statement on the host pool).
func TestMachineRouteGuardShortCircuitOnlyOnExactScope(t *testing.T) {
	b := newBudget(t)
	cred := b.m.exchange(t, false)
	g := b.m.g.intent.Human.Scope // the credential scope
	ancestor, descendant := uuid.New(), uuid.New()
	b.parent[g.ID] = ancestor
	b.parent[descendant] = g.ID
	hostStmts := func() int { b.host.mu.Lock(); defer b.host.mu.Unlock(); return b.host.stmts }
	type result struct {
		err    error
		lookup bool // the full check ran a statement on the host pool
	}
	got := map[string]result{}
	authz := b.m.guard
	b.m.guard = guardFunc(func(ctx context.Context, perm string, scope *module.ScopeRef) error {
		owner, _ := module.ActorFrom(ctx)
		other := owner
		other.ID = uuid.New()
		for name, c := range map[string]struct {
			ctx   context.Context
			scope module.ScopeRef
		}{
			"exact":      {ctx, *scope},
			"kind":       {ctx, module.ScopeRef{Module: scope.Module, Kind: "other", ID: scope.ID}},
			"module":     {ctx, module.ScopeRef{Module: "othermod", Kind: scope.Kind, ID: scope.ID}},
			"ancestor":   {ctx, module.ScopeRef{Module: scope.Module, Kind: scope.Kind, ID: ancestor}},
			"descendant": {ctx, module.ScopeRef{Module: scope.Module, Kind: scope.Kind, ID: descendant}},
			"actor":      {module.WithActor(ctx, other), *scope},
		} {
			before := hostStmts()
			err := authz.Check(c.ctx, perm, &c.scope)
			got[name] = result{err: err, lookup: hostStmts() > before}
		}
		return authz.Check(ctx, perm, scope)
	})
	b.host.on.Store(true) // count the host statements of the checks
	if code := b.m.status(t, runRoute, cred.token, &cred.cert, nil); code != 200 {
		t.Fatalf("request: %d", code)
	}
	if r := got["exact"]; r.err != nil || r.lookup {
		t.Fatalf("credential scope: %+v, want allowed without a lookup", r)
	}
	// Anything else is refused, or gets the full check (whose answer is the usual RBAC one: a binding found by scope
	// id, inherited from an ancestor).
	for _, name := range []string{"kind", "module", "ancestor", "descendant", "actor"} {
		var pe *module.PermissionError
		if r := got[name]; !errors.As(r.err, &pe) && !r.lookup {
			t.Errorf("%s: %+v, want a permission error or the full check", name, r)
		}
	}
	for _, name := range []string{"module", "ancestor", "actor"} {
		var pe *module.PermissionError
		if r := got[name]; !errors.As(r.err, &pe) {
			t.Errorf("%s: %+v, want a permission error", name, r)
		}
	}
}
