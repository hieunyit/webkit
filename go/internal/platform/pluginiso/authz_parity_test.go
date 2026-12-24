package pluginiso_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/module"
)

// ARC-09 (N-22): the permission decision exists three times, in the Go RBAC queries (rbac.Service.Check, the host
// pre-check of human_tx and machine_tx), in core_api.human_require and in core_api.machine_require (202612290505,
// require branch rewritten by 202612290506). These tests run every cell of a decision matrix through the Go check and
// through the SQL function on the same fixture and compare the two answers.
//
// A cell either has the same answer on both sides or records the intended difference in why. The SQL function is
// the authority and may be narrower than Go, never wider: a cell where SQL allows and Go denies fails as a real
// divergence even if a want field says so (an operator could then grant through the database what the host refuses).
// The table "Go vs SQL decision table" in docs/architecture/human-transaction-authorization.md lists the same
// differences; keep both in step.

const (
	parityGlobalOnly = pid + ":arc09_global" // a global-only permission of the plugin
	parityForeignMod = "zzarc09"             // a module that is not the plugin
	parityForeign    = parityForeignMod + ":manage"
	superAdminRole   = "01900000-0000-7000-8000-000000000001" // seeded by 202612010003
)

type parityEnv struct {
	g      *gateEnv
	authz  *rbac.Service
	scope  module.ScopeRef
	manage uuid.UUID // role with <plugin>:manage, the global-only permission and the foreign permission
	runner uuid.UUID // role with <plugin>:runner only
}

func newParity(t *testing.T) *parityEnv {
	t.Helper()
	g := newGate(t)
	p := &parityEnv{g: g, authz: rbac.NewService(g.core, nil, nil), manage: uuid.New(), runner: uuid.New(),
		scope: module.ScopeRef{Module: pid, Kind: "group", ID: uuid.New()}}
	g.dropPermissions(t, parityGlobalOnly, parityForeign)
	g.exec(t, `INSERT INTO core.permissions(code,module,is_global_only) VALUES ($1,$2,true),($3,$4,false)
 ON CONFLICT (code) DO UPDATE SET module=EXCLUDED.module, is_global_only=EXCLUDED.is_global_only`,
		parityGlobalOnly, pid, parityForeign, parityForeignMod)
	g.exec(t, `INSERT INTO core.roles(id,name) VALUES ($1,$2),($3,$4)`, p.manage, "arc09-"+p.manage.String(), p.runner, "arc09-"+p.runner.String())
	g.exec(t, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES ($1,$2),($1,$3),($1,$4),($5,$6)`,
		p.manage, pid+":manage", parityGlobalOnly, parityForeign, p.runner, pid+":runner")
	return p
}

// bind inserts a role binding; scope nil is a global binding, expired puts expires_at in the past.
func (p *parityEnv) bind(t *testing.T, subjectType string, subject, role uuid.UUID, scope *module.ScopeRef, expired bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var mod, kind, sid any
	if scope != nil {
		mod, kind, sid = scope.Module, scope.Kind, scope.ID
	}
	p.g.exec(t, `INSERT INTO core.role_bindings(id,subject_type,subject_id,role_id,scope_module,scope_kind,scope_id,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,CASE WHEN $8::boolean THEN now()-interval '1 minute' END)`, id, subjectType, subject, role, mod, kind, sid, expired)
	return id
}

// group creates a group with user as member (expired: the membership has expired) and returns its id.
func (p *parityEnv) group(t *testing.T, user uuid.UUID, expired bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	p.g.exec(t, `INSERT INTO core.groups(id,name) VALUES ($1,$2)`, id, "arc09-"+id.String())
	p.g.exec(t, `INSERT INTO core.group_members(group_id,user_id,expires_at) VALUES ($1,$2,CASE WHEN $3::boolean THEN now()-interval '1 minute' END)`,
		id, user, expired)
	return id
}

// restore runs a cleanup statement; t.Context() is already canceled when cleanups run.
func (p *parityEnv) restore(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := p.g.core.Exec(context.Background(), query, args...); err != nil {
		t.Error(err)
	}
}

func (p *parityEnv) superAdmin() uuid.UUID { return uuid.MustParse(superAdminRole) }

// goAllows is the Go decision: rbac.Service.Check for the subject, as the host pre-check runs it.
func (p *parityEnv) goAllows(t *testing.T, subjectType string, subject uuid.UUID, perm string, scope *module.ScopeRef) bool {
	t.Helper()
	ctx := module.WithActor(context.Background(), module.Actor{SubjectType: subjectType, ID: subject})
	err := p.authz.Check(ctx, perm, scope)
	var pe *module.PermissionError
	switch {
	case err == nil:
		return true
	case errors.As(err, &pe):
		return false
	default:
		t.Fatalf("rbac check: %v", err)
		return false
	}
}

// sqlDecision runs fn in a plugin transaction: nil is allow, SQLSTATE 42501 deny, anything else fails the test.
func (p *parityEnv) sqlDecision(t *testing.T, fn func(ctx context.Context, tx pgx.Tx, txid int64) error) bool {
	t.Helper()
	err := p.g.deps.Tx.WithTx(t.Context(), func(tx pgx.Tx) error {
		var txid int64
		if err := tx.QueryRow(t.Context(), `SELECT txid_current()`).Scan(&txid); err != nil {
			return err
		}
		return fn(t.Context(), tx, txid)
	})
	switch {
	case err == nil:
		return true
	case isDenied(err):
		return false
	default:
		t.Fatalf("sql decision: %v", err)
		return false
	}
}

// humanSQL writes a human proof for the open plugin transaction on a core connection (as the host does, without
// its pre-checks) and consumes it with core_api.human_require.
func (p *parityEnv) humanSQL(t *testing.T, user uuid.UUID, session *auth.Session, perm string, scope *module.ScopeRef) bool {
	t.Helper()
	proof := uuid.New()
	defer p.g.exec(t, `DELETE FROM core.human_tx_proofs WHERE id=$1`, proof) // a refused proof stays until expiry
	var mod, kind, sid any
	if scope != nil {
		mod, kind, sid = scope.Module, scope.Kind, scope.ID
	}
	return p.sqlDecision(t, func(ctx context.Context, tx pgx.Tx, txid int64) error {
		p.g.exec(t, `INSERT INTO core.human_tx_proofs (id,plugin_id,transaction_id,user_id,session_id_hash,permission,scope_module,scope_kind,scope_id,require_elevated,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,false,clock_timestamp()+interval '15 seconds')`, proof, pid, txid, user, session.IDHash, perm, mod, kind, sid)
		var out uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT core_api.human_require($1)`, proof).Scan(&out); err != nil {
			return err
		}
		if out != user {
			t.Fatalf("human_require returned %s, want %s", out, user)
		}
		return nil
	})
}

// humanSubject is a fresh active user with an active cookie session (not elevated: no cell requires elevation).
type humanSubject struct {
	user    uuid.UUID
	session *auth.Session
}

func (p *parityEnv) newHuman(t *testing.T) humanSubject {
	t.Helper()
	uid := newUser(t, p.g.core)
	_, sess, err := p.g.svc.CreateSession(t.Context(), p.g.core, auth.NewSession{UserID: uid, State: auth.StateActive}, auth.ReqMeta{})
	if err != nil {
		t.Fatal(err)
	}
	return humanSubject{user: uid, session: sess}
}

type parityCell struct {
	name   string
	perm   string // default <plugin>:manage (human) or <plugin>:runner (machine)
	global bool   // the request carries no scope
	// request, when set, is the request scope instead of p.scope (human cells only).
	request func(p *parityEnv) *module.ScopeRef
	setup   func(t *testing.T, p *parityEnv, subject uuid.UUID, extra any)
	// goAllow and sqlAllow are the expected decisions. same: only assert that both sides agree (the fixture does not
	// fix the answer, e.g. the permissions the shared database gave super_admin).
	goAllow, sqlAllow, same bool
	why                     string // the intended difference when goAllow != sqlAllow
}

// checkCell compares the two answers with the expectation of the cell and the SQL ⊆ Go invariant.
func checkCell(t *testing.T, c parityCell, goAllow, sqlAllow bool) {
	t.Helper()
	if sqlAllow && !goAllow {
		t.Fatalf("REAL DIVERGENCE: SQL allows, Go denies (%s)", c.name)
	}
	if c.same {
		if goAllow != sqlAllow {
			t.Fatalf("go=%v sql=%v, want the same decision", goAllow, sqlAllow)
		}
		return
	}
	if (c.goAllow != c.sqlAllow) != (c.why != "") {
		t.Fatalf("cell %q: an intended difference needs a why, and only a difference may have one", c.name)
	}
	if goAllow != c.goAllow || sqlAllow != c.sqlAllow {
		t.Fatalf("go=%v sql=%v, want go=%v sql=%v %s", goAllow, sqlAllow, c.goAllow, c.sqlAllow, c.why)
	}
}

func TestARC09_HumanRequireMatchesGoRBAC(t *testing.T) {
	p := newParity(t)
	scoped := func(p *parityEnv) *module.ScopeRef { s := p.scope; return &s }
	other := func() *module.ScopeRef {
		return &module.ScopeRef{Module: pid, Kind: "group", ID: uuid.New()}
	}
	foreignScope := func(p *parityEnv) *module.ScopeRef {
		return &module.ScopeRef{Module: parityForeignMod, Kind: p.scope.Kind, ID: p.scope.ID}
	}
	cells := []parityCell{
		{name: "no binding", setup: func(*testing.T, *parityEnv, uuid.UUID, any) {}},
		{name: "user global binding, scoped request", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, nil, false) }},
		{name: "user global binding, global request", global: true, goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, nil, false) }},
		{name: "user exact scope binding", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, scoped(p), false) }},
		{name: "user scope binding, global request", global: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, scoped(p), false) }},
		{name: "user binding on another scope id",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, other(), false) }},
		{name: "user binding on another scope module, same kind and id",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "user", u, p.manage, &module.ScopeRef{Module: parityForeignMod, Kind: p.scope.Kind, ID: p.scope.ID}, false)
			}},
		{name: "user binding on another scope kind, same module and id", goAllow: true,
			why: "Go matches (scope_module, scope_id) and ignores scope_kind; SQL matches the exact (module, kind, id)",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "user", u, p.manage, &module.ScopeRef{Module: pid, Kind: "folder", ID: p.scope.ID}, false)
			}},
		{name: "user binding expired",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, scoped(p), true) }},
		{name: "user binding revoked (deleted)",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				id := p.bind(t, "user", u, p.manage, scoped(p), false)
				p.g.exec(t, `DELETE FROM core.role_bindings WHERE id=$1`, id)
			}},
		{name: "role without the permission",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.runner, scoped(p), false) }},
		{name: "group global binding, active membership", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "group", p.group(t, u, false), p.manage, nil, false)
			}},
		{name: "group scope binding, active membership", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "group", p.group(t, u, false), p.manage, scoped(p), false)
			}},
		{name: "group scope binding, membership expired",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "group", p.group(t, u, true), p.manage, scoped(p), false)
			}},
		{name: "group binding expired, membership active",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "group", p.group(t, u, false), p.manage, scoped(p), true)
			}},
		{name: "group scope binding, membership revoked (deleted)",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				gid := p.group(t, u, false)
				p.bind(t, "group", gid, p.manage, scoped(p), false)
				p.g.exec(t, `DELETE FROM core.group_members WHERE group_id=$1`, gid)
			}},
		{name: "super_admin global binding, scoped request", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.superAdmin(), nil, false) }},
		{name: "super_admin global binding, global request", global: true, goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.superAdmin(), nil, false) }},
		{name: "super_admin exact scope binding", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "user", u, p.superAdmin(), scoped(p), false)
			}},
		{name: "super_admin binding on another scope",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "user", u, p.superAdmin(), other(), false)
			}},
		{name: "super_admin binding expired",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.superAdmin(), nil, true) }},
		{name: "super_admin via group", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "group", p.group(t, u, false), p.superAdmin(), nil, false)
			}},
		{name: "global-only permission, global binding, global request", perm: parityGlobalOnly, global: true, goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, nil, false) }},
		{name: "global-only permission, global binding, scoped request", perm: parityGlobalOnly, goAllow: true,
			why:   "Go enforces is_global_only only when a binding is created; SQL refuses a global-only permission with a scope",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, nil, false) }},
		{name: "global-only permission, scope binding, scoped request", perm: parityGlobalOnly, goAllow: true,
			why:   "Go enforces is_global_only only when a binding is created; SQL refuses a global-only permission with a scope",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, scoped(p), false) }},
		{name: "global-only permission, super_admin, scoped request", perm: parityGlobalOnly, goAllow: true,
			why:   "SQL refuses a global-only permission with a scope before it looks at bindings, super_admin included",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.superAdmin(), nil, false) }},
		{name: "permission of another module", perm: parityForeign, global: true, goAllow: true,
			why:   "Go RBAC does not know the calling plugin; SQL requires core.permissions.module = plugin",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, nil, false) }},
		{name: "unknown permission, super_admin", perm: pid + ":arc09_unknown", global: true, goAllow: true,
			why:   "Go super_admin passes every code; SQL requires the permission to exist in core.permissions for the plugin",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.superAdmin(), nil, false) }},
		// 202612290701: a scoped proof must name a scope of the calling plugin. The host refuses such an intent
		// before its RBAC check; SQL re-checks it whatever bindings exist.
		{name: "proof scope of another module, global binding", request: foreignScope, goAllow: true,
			why:   "Go RBAC does not know the calling plugin; SQL requires the proof scope module = plugin",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, nil, false) }},
		{name: "proof scope of another module, binding on that scope", request: foreignScope, goAllow: true,
			why: "Go RBAC does not know the calling plugin; SQL requires the proof scope module = plugin",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "user", u, p.manage, foreignScope(p), false)
			}},
		{name: "proof scope of another module, super_admin", request: foreignScope, goAllow: true,
			why:   "SQL requires the proof scope module = plugin before it looks at bindings, super_admin included",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.superAdmin(), nil, false) }},
		{name: "proof scope of the plugin, binding on that scope", request: scoped, goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) { p.bind(t, "user", u, p.manage, scoped(p), false) }},
		{name: "user not active", goAllow: true,
			why: "Go RBAC does not read users.status (the auth middleware refuses an inactive user); SQL re-checks it",
			setup: func(t *testing.T, p *parityEnv, u uuid.UUID, _ any) {
				p.bind(t, "user", u, p.manage, scoped(p), false)
				p.g.exec(t, `UPDATE core.users SET status='disabled' WHERE id=$1`, u)
			}},
		{name: "session not active (SQL only)", goAllow: true,
			why: "sessions are not an RBAC input (the middleware resolves the session); SQL re-checks the exact session",
			setup: func(t *testing.T, p *parityEnv, _ uuid.UUID, extra any) {
				s := extra.(humanSubject)
				p.bind(t, "user", s.user, p.manage, scoped(p), false)
				p.g.exec(t, `UPDATE core.sessions SET expires_at=now()-interval '1 second' WHERE id_hash=$1`, s.session.IDHash)
			}},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			s := p.newHuman(t)
			c.setup(t, p, s.user, s)
			perm := c.perm
			if perm == "" {
				perm = pid + ":manage"
			}
			var scope *module.ScopeRef
			switch {
			case c.request != nil:
				scope = c.request(p)
			case !c.global:
				scope = scoped(p)
			}
			checkCell(t, c, p.goAllows(t, "user", s.user, perm, scope), p.humanSQL(t, s.user, s.session, perm, scope))
		})
	}
}

// machineSubject is a runner credential of an active service account owned by an active user, in p.scope.
type machineSubject struct {
	owner, sa, runner uuid.UUID
	generation        int64
}

func (p *parityEnv) newMachine(t *testing.T) machineSubject {
	t.Helper()
	m := machineSubject{owner: newUser(t, p.g.core), sa: uuid.New(), runner: uuid.New()}
	p.g.exec(t, `INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,$2,$3)`, m.sa, m.sa.String(), m.owner)
	token, cert := make([]byte, 32), make([]byte, 32)
	_, _ = rand.Read(token)
	_, _ = rand.Read(cert)
	if err := p.g.core.QueryRow(t.Context(), `INSERT INTO core.machine_credentials
 (plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,env,protocol,generation,token_hash,certificate_hash,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,'prod','1',nextval('core.machine_generation'),$7,$8,now()+interval '1 hour') RETURNING generation`,
		pid, m.runner, m.sa, m.owner, p.scope.Kind, p.scope.ID, token, cert).Scan(&m.generation); err != nil {
		t.Fatal(err)
	}
	return m
}

// machineSQL writes a 'require' machine proof for the credential and consumes it with core_api.machine_require.
func (p *parityEnv) machineSQL(t *testing.T, m machineSubject) bool {
	t.Helper()
	proof := uuid.New()
	defer p.g.exec(t, `DELETE FROM core.machine_tx_proofs WHERE id=$1`, proof)
	return p.sqlDecision(t, func(ctx context.Context, tx pgx.Tx, txid int64) error {
		p.g.exec(t, `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,expires_at)
 VALUES ($1,$2,$3,'require',$4,$5,$6,$7,'prod','1',$8,clock_timestamp()+interval '15 seconds')`,
			proof, pid, txid, m.runner, m.sa, p.scope.Kind, p.scope.ID, m.generation)
		var out uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, proof).Scan(&out); err != nil {
			return err
		}
		if out != m.runner {
			t.Fatalf("machine_require returned %s, want %s", out, m.runner)
		}
		return nil
	})
}

// The machine decision table: the SQL gate accepts only a binding of the service account itself, on exactly the
// credential scope, of a role holding <plugin>:runner that is not global-only. Go RBAC is wider; each cell where it
// allows and SQL refuses is an intended difference and is asserted in both directions.
func TestARC09_MachineRequireMatchesGoRBAC(t *testing.T) {
	p := newParity(t)
	scoped := func(p *parityEnv) *module.ScopeRef { s := p.scope; return &s }
	cells := []parityCell{
		{name: "no binding", setup: func(*testing.T, *parityEnv, uuid.UUID, any) {}},
		{name: "exact scope binding", goAllow: true, sqlAllow: true,
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, scoped(p), false)
			}},
		{name: "global binding", goAllow: true,
			why: "SQL accepts only a binding on exactly the credential scope, never a global one",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, nil, false)
			}},
		{name: "binding on another scope id",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, &module.ScopeRef{Module: pid, Kind: p.scope.Kind, ID: uuid.New()}, false)
			}},
		{name: "binding on another scope kind, same module and id", goAllow: true,
			why: "Go matches (scope_module, scope_id) and ignores scope_kind; SQL matches the exact (module, kind, id)",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, &module.ScopeRef{Module: pid, Kind: "folder", ID: p.scope.ID}, false)
			}},
		{name: "binding expired",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, scoped(p), true)
			}},
		{name: "binding revoked (deleted)",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				id := p.bind(t, "service_account", sa, p.runner, scoped(p), false)
				p.g.exec(t, `DELETE FROM core.role_bindings WHERE id=$1`, id)
			}},
		{name: "role without the runner permission",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.manage, scoped(p), false)
			}},
		// Neither side has a super_admin shortcut for a service account: both read role_permissions, whatever the
		// shared database gave super_admin.
		{name: "super_admin exact scope binding", same: true,
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.superAdmin(), scoped(p), false)
			}},
		{name: "runner permission global-only", goAllow: true,
			why: "Go enforces is_global_only only when a binding is created; SQL refuses a global-only runner permission",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, scoped(p), false)
				p.g.exec(t, `UPDATE core.permissions SET is_global_only=true WHERE code=$1`, pid+":runner")
				t.Cleanup(func() { p.restore(t, `UPDATE core.permissions SET is_global_only=false WHERE code=$1`, pid+":runner") })
			}},
		{name: "credential revoked (SQL only)", goAllow: true,
			why: "the credential is not an RBAC input (the machine middleware reads it); SQL re-checks it",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, scoped(p), false)
				p.g.exec(t, `UPDATE core.machine_credentials SET revoked_at=now() WHERE service_account_id=$1`, sa)
			}},
		{name: "credential expired (SQL only)", goAllow: true,
			why: "the credential is not an RBAC input (the machine middleware reads it); SQL re-checks it",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, scoped(p), false)
				p.g.exec(t, `UPDATE core.machine_credentials SET expires_at=now()-interval '1 second' WHERE service_account_id=$1`, sa)
			}},
		{name: "service account disabled", goAllow: true,
			why: "Go RBAC does not read service_accounts.status (the machine middleware does); SQL re-checks it",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, _ any) {
				p.bind(t, "service_account", sa, p.runner, scoped(p), false)
				p.g.exec(t, `UPDATE core.service_accounts SET status='disabled' WHERE id=$1`, sa)
			}},
		{name: "owner user not active", goAllow: true,
			why: "Go RBAC does not read the owner (the machine middleware does); SQL re-checks it",
			setup: func(t *testing.T, p *parityEnv, sa uuid.UUID, extra any) {
				p.bind(t, "service_account", sa, p.runner, scoped(p), false)
				p.g.exec(t, `UPDATE core.users SET status='locked' WHERE id=$1`, extra.(machineSubject).owner)
			}},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			m := p.newMachine(t)
			c.setup(t, p, m.sa, m)
			checkCell(t, c, p.goAllows(t, "service_account", m.sa, pid+":runner", scoped(p)), p.machineSQL(t, m))
		})
	}
}

// Plugin state is not an RBAC input: the Go side gates it in plugins.Manager (Seal: Active and the capability), the
// SQL side re-reads core.plugins and core.plugin_grants. With a granting fixture, both functions allow while the
// plugin is active and approved and refuse in every other state below. Parity of the in-memory Manager state with
// these rows is left to S5 (see the report of ARC-09).
func TestARC09_PluginStateGatesBothFunctions(t *testing.T) {
	p := newParity(t)
	scope := p.scope
	states := []struct {
		name, apply, restore string
	}{
		{"active and approved", ``, ``},
		{"disabled", `UPDATE core.plugins SET enabled=false WHERE id=$1`, `UPDATE core.plugins SET enabled=true WHERE id=$1`},
		{"tripped", `UPDATE core.plugins SET state='tripped' WHERE id=$1`, `UPDATE core.plugins SET state='active' WHERE id=$1`},
		{"pending approval", `UPDATE core.plugins SET state='pending_approval' WHERE id=$1`, `UPDATE core.plugins SET state='active' WHERE id=$1`},
		{"capabilities not approved",
			`UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"human_tx":false,"machine_tx":false}'::jsonb WHERE id=$1`,
			`UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"human_tx":true,"machine_tx":true}'::jsonb WHERE id=$1`},
		{"capabilities not granted", `UPDATE core.plugin_grants SET human_tx=false, machine_tx=false WHERE plugin_id=$1`,
			`UPDATE core.plugin_grants SET human_tx=true, machine_tx=true WHERE plugin_id=$1`},
	}
	for _, st := range states {
		t.Run(st.name, func(t *testing.T) {
			h := p.newHuman(t)
			p.bind(t, "user", h.user, p.manage, &scope, false)
			m := p.newMachine(t)
			p.bind(t, "service_account", m.sa, p.runner, &scope, false)
			if !p.goAllows(t, "user", h.user, pid+":manage", &scope) || !p.goAllows(t, "service_account", m.sa, pid+":runner", &scope) {
				t.Fatal("fixture: Go RBAC must allow both subjects")
			}
			if st.apply != "" {
				p.g.exec(t, st.apply, pid)
				t.Cleanup(func() { p.restore(t, st.restore, pid) })
			}
			want := st.apply == ""
			if got := p.humanSQL(t, h.user, h.session, pid+":manage", &scope); got != want {
				t.Errorf("human_require: allow=%v, want %v", got, want)
			}
			if got := p.machineSQL(t, m); got != want {
				t.Errorf("machine_require: allow=%v, want %v", got, want)
			}
		})
	}
}
