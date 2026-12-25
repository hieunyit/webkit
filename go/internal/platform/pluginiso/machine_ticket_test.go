package pluginiso_test

import (
	"context"
	"errors"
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
