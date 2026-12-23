package pluginiso_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// ARC-09 part 2: the cells part 1 (authz_parity_test.go) left open. Same rule: SQL may be narrower than Go, never
// wider, except in cells marked hostOnly, where the host refuses on state the database does not hold (pod-local
// plugin health, the request-start session check) and no proof row is ever written for the SQL gate to see.

// Outcomes of one side of a cell.
const (
	allow  = "allow"
	deny   = "deny"   // permission denied (SQLSTATE 42501, module.ErrPermissionDenied)
	reauth = "reauth" // reauthentication required (SQLSTATE WK401, module.ErrReauthenticationRequired)
)

// sqlOutcome runs fn in a plugin transaction and classifies the result; any other error fails the test.
func (p *parityEnv) sqlOutcome(t *testing.T, fn func(ctx context.Context, tx pgx.Tx, txid int64) error) string {
	t.Helper()
	err := p.g.deps.Tx.WithTx(t.Context(), func(tx pgx.Tx) error {
		var txid int64
		if err := tx.QueryRow(t.Context(), `SELECT txid_current()`).Scan(&txid); err != nil {
			return err
		}
		return fn(t.Context(), tx, txid)
	})
	var pe *pgconn.PgError
	switch {
	case err == nil:
		return allow
	case errors.As(err, &pe) && pe.Code == "42501":
		return deny
	case errors.As(err, &pe) && pe.Code == "WK401":
		return reauth
	default:
		t.Fatalf("sql decision: %v", err)
		return ""
	}
}

// humanProofOpts are the proof fields part 1 fixes (no elevation, no idle bound, scope module = plugin).
type humanProofOpts struct {
	elevated    bool
	idleSeconds *int
	scopeModule string // "" = the scope's own module
}

// writeHumanProof inserts a human proof for txid on a core connection, as the host does after its pre-checks.
func (p *parityEnv) writeHumanProof(t *testing.T, txid int64, user uuid.UUID, session *auth.Session, perm string, scope *module.ScopeRef, o humanProofOpts) uuid.UUID {
	t.Helper()
	proof := uuid.New()
	t.Cleanup(func() { p.restore(t, `DELETE FROM core.human_tx_proofs WHERE id=$1`, proof) })
	var mod, kind, sid any
	if scope != nil {
		mod, kind, sid = scope.Module, scope.Kind, scope.ID
		if o.scopeModule != "" {
			mod = o.scopeModule
		}
	}
	var idle any
	if o.idleSeconds != nil {
		idle = *o.idleSeconds
	}
	p.g.exec(t, `INSERT INTO core.human_tx_proofs (id,plugin_id,transaction_id,user_id,session_id_hash,permission,scope_module,scope_kind,scope_id,require_elevated,expires_at,idle_seconds)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,clock_timestamp()+interval '15 seconds',$11)`,
		proof, pid, txid, user, session.IDHash, perm, mod, kind, sid, o.elevated, idle)
	return proof
}

// humanOutcome is humanSQL with the proof options and the WK401 outcome.
func (p *parityEnv) humanOutcome(t *testing.T, s humanCookie, perm string, scope *module.ScopeRef, o humanProofOpts) string {
	t.Helper()
	return p.sqlOutcome(t, func(ctx context.Context, tx pgx.Tx, txid int64) error {
		proof := p.writeHumanProof(t, txid, s.user, s.session, perm, scope, o)
		var out uuid.UUID
		return tx.QueryRow(ctx, `SELECT core_api.human_require($1)`, proof).Scan(&out)
	})
}

// manageSQL writes an elevated <plugin>:manage human proof and an enroll or revoke machine proof on scope and runs
// core_api.machine_require, as machineAdapter.manage does after its pre-checks.
func (p *parityEnv) manageSQL(t *testing.T, action string, s humanCookie, sa, runner uuid.UUID, scope module.ScopeRef) string {
	t.Helper()
	return p.sqlOutcome(t, func(ctx context.Context, tx pgx.Tx, txid int64) error {
		hp := p.writeHumanProof(t, txid, s.user, s.session, pid+":manage", &scope, humanProofOpts{elevated: true})
		mp := uuid.New()
		t.Cleanup(func() { p.restore(t, `DELETE FROM core.machine_tx_proofs WHERE id=$1`, mp) })
		hash := sha256.Sum256(mp[:])
		p.g.exec(t, `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,token_hash,credential_expiry,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'prod','1',nextval('core.machine_generation'),$9,$10,now()+interval '1 hour',clock_timestamp()+interval '15 seconds')`,
			mp, pid, txid, action, runner, sa, scope.Kind, scope.ID, hp, hash[:])
		var out uuid.UUID
		return tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, mp).Scan(&out)
	})
}

// humanCookie is humanSubject with the raw cookie, for the session lookup the auth middleware runs.
type humanCookie struct {
	humanSubject
	cookie string
}

func (p *parityEnv) newHumanCookie(t *testing.T, elevated bool) humanCookie {
	t.Helper()
	uid := newUser(t, p.g.core)
	cookie, sess, err := p.g.svc.CreateSession(t.Context(), p.g.core, auth.NewSession{UserID: uid, State: auth.StateActive}, auth.ReqMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if elevated {
		p.g.exec(t, `UPDATE core.sessions SET elevated_until=now()+interval '15 min' WHERE id_hash=$1`, sess.IDHash)
	}
	return humanCookie{humanSubject{user: uid, session: sess}, cookie}
}

// goSession is the host's view of the session at request start: the middleware lookup (idle and absolute limits,
// user status) without extending last_seen_at. nil: the middleware refuses the request.
func (p *parityEnv) goSession(t *testing.T, s humanCookie) *auth.Session {
	t.Helper()
	sess, err := p.g.svc.LookupSession(t.Context(), s.cookie, true)
	if errors.Is(err, auth.ErrSessionInvalid) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// goHuman is the host decision of humanProof for a session read at request start: RBAC first, then elevation.
func (p *parityEnv) goHuman(t *testing.T, sess *auth.Session, perm string, scope *module.ScopeRef, requireElevated bool) string {
	t.Helper()
	switch {
	case sess == nil:
		return deny
	case !p.goAllows(t, "user", sess.UserID, perm, scope):
		return deny
	case requireElevated && !sess.Elevated(time.Now()):
		return reauth
	}
	return allow
}

// ownsServiceAccount mirrors machineAdapter.ownsServiceAccount, the host H-A check before an enrollment proof.
func (p *parityEnv) ownsServiceAccount(t *testing.T, user, sa uuid.UUID) bool {
	t.Helper()
	var owned bool
	if err := p.g.core.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM core.service_accounts
 WHERE id = $1 AND owner_user_id = $2 AND status = 'active')`, sa, user).Scan(&owned); err != nil {
		t.Fatal(err)
	}
	return owned
}

// outcomeCell is one cell of the part 2 tables. why records an intended difference (SQL narrower); hostOnly records a
// cell where the host refuses on state the database gate does not see.
type outcomeCell struct {
	name            string
	goWant, sqlWant string
	why, hostOnly   string
}

func checkOutcome(t *testing.T, c outcomeCell, goGot, sqlGot string) {
	t.Helper()
	if sqlGot == allow && goGot != allow && c.hostOnly == "" {
		t.Fatalf("REAL DIVERGENCE: SQL allows, Go answers %s (%s)", goGot, c.name)
	}
	if (c.goWant != c.sqlWant) != (c.why != "" || c.hostOnly != "") {
		t.Fatalf("cell %q: a difference needs a why or hostOnly, and only a difference may have one", c.name)
	}
	if goGot != c.goWant || sqlGot != c.sqlWant {
		t.Fatalf("go=%s sql=%s, want go=%s sql=%s %s%s", goGot, sqlGot, c.goWant, c.sqlWant, c.why, c.hostOnly)
	}
}

// Plugin state as plugins.Manager holds it in memory (Seal: Active and the capability) against the rows the SQL gates
// re-read. Each cell uses a fresh Manager on the database (Refresh = the NOTIFY or TTL reload).
func TestARC09_ManagerStateMatchesDatabase(t *testing.T) {
	p := newParity(t)
	scope := p.scope
	var savedHash string
	if err := p.g.core.QueryRow(t.Context(), `SELECT approved_capabilities_hash FROM core.plugins WHERE id=$1`, pid).Scan(&savedHash); err != nil {
		t.Fatal(err)
	}
	type cell struct {
		outcomeCell
		apply, restore string
		args           func(m *plugins.Manager) []any // extra arguments of apply after the plugin id
		local          func(m *plugins.Manager)       // pod-local change after Refresh
		stale          bool                           // apply after Refresh: the cache has not seen it yet
	}
	cells := []cell{
		{outcomeCell: outcomeCell{name: "active and approved", goWant: allow, sqlWant: allow}},
		{outcomeCell: outcomeCell{name: "disabled", goWant: deny, sqlWant: deny},
			apply: `UPDATE core.plugins SET enabled=false WHERE id=$1`, restore: `UPDATE core.plugins SET enabled=true WHERE id=$1`},
		{outcomeCell: outcomeCell{name: "tripped", goWant: deny, sqlWant: deny},
			apply: `UPDATE core.plugins SET state='tripped' WHERE id=$1`, restore: `UPDATE core.plugins SET state='active' WHERE id=$1`},
		{outcomeCell: outcomeCell{name: "pending approval", goWant: deny, sqlWant: deny},
			apply: `UPDATE core.plugins SET state='pending_approval' WHERE id=$1`, restore: `UPDATE core.plugins SET state='active' WHERE id=$1`},
		{outcomeCell: outcomeCell{name: "capabilities not approved", goWant: deny, sqlWant: deny},
			apply:   `UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"human_tx":false,"machine_tx":false}'::jsonb WHERE id=$1`,
			restore: `UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"human_tx":true,"machine_tx":true}'::jsonb WHERE id=$1`},
		{outcomeCell: outcomeCell{name: "capabilities not granted", goWant: allow, sqlWant: deny,
			why: "Manager does not read core.plugin_grants (the provisioned role grants); SQL requires the grant"},
			apply:   `UPDATE core.plugin_grants SET human_tx=false, machine_tx=false WHERE plugin_id=$1`,
			restore: `UPDATE core.plugin_grants SET human_tx=true, machine_tx=true WHERE plugin_id=$1`},
		{outcomeCell: outcomeCell{name: "approval hash = manifest hash, capability not in approved set", goWant: allow, sqlWant: deny,
			why: "with the manifest's own approval hash Manager uses the manifest capabilities; SQL reads approved_capabilities"},
			apply: `UPDATE core.plugins SET approved_capabilities_hash=$2,
 approved_capabilities=approved_capabilities||'{"human_tx":false,"machine_tx":false}'::jsonb WHERE id=$1`,
			args: func(m *plugins.Manager) []any { return []any{m.Get(pid).Hash} },
			restore: `UPDATE core.plugins SET approved_capabilities_hash='` + savedHash + `',
 approved_capabilities=approved_capabilities||'{"human_tx":true,"machine_tx":true}'::jsonb WHERE id=$1`},
		{outcomeCell: outcomeCell{name: "disabled, cache not yet refreshed", goWant: allow, sqlWant: deny,
			why: "Manager answers from its cache until the NOTIFY or CacheTTL reload; SQL reads the row in the transaction"},
			stale: true, apply: `UPDATE core.plugins SET enabled=false WHERE id=$1`, restore: `UPDATE core.plugins SET enabled=true WHERE id=$1`},
		{outcomeCell: outcomeCell{name: "failed on this pod only", goWant: deny, sqlWant: allow,
			hostOnly: "a startup failure is pod-local (the DB row stays active); the host refuses before any proof is written"},
			local: func(m *plugins.Manager) { m.Fail(pid, "test", "ARC-09") }},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			h := p.newHuman(t)
			p.bind(t, "user", h.user, p.manage, &scope, false)
			mc := p.newMachine(t)
			p.bind(t, "service_account", mc.sa, p.runner, &scope, false)
			m := plugins.New(plugins.Config{}, nil)
			if _, err := m.Register(gatePlugin{}); err != nil {
				t.Fatal(err)
			}
			m.SetDB(p.g.core)
			apply := func() {
				if c.apply == "" {
					return
				}
				args := []any{pid}
				if c.args != nil {
					args = append(args, c.args(m)...)
				}
				p.g.exec(t, c.apply, args...)
				t.Cleanup(func() { p.restore(t, c.restore, pid) })
			}
			if !c.stale {
				apply()
			}
			if err := m.Refresh(t.Context()); err != nil {
				t.Fatal(err)
			}
			if c.stale {
				apply()
			}
			if c.local != nil {
				c.local(m)
			}
			decide := func(ok bool) string {
				if ok {
					return allow
				}
				return deny
			}
			goHuman := decide(m.Active(pid) && m.Capabilities(pid).HumanTx)
			goMachine := decide(m.Active(pid) && m.Capabilities(pid).MachineTx)
			checkOutcome(t, c.outcomeCell, goHuman, decide(p.humanSQL(t, h.user, h.session, pid+":manage", &scope)))
			checkOutcome(t, c.outcomeCell, goMachine, decide(p.machineSQL(t, mc)))
		})
	}
}

// super_admin and a service account without the shared database's role_permissions: each cell fixes whether the
// seeded super_admin role holds <plugin>:runner and restores the row afterwards.
func TestARC09_MachineSuperAdminFixedFixture(t *testing.T) {
	p := newParity(t)
	scope := p.scope
	runner := pid + ":runner"
	var had bool
	if err := p.g.core.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM core.role_permissions WHERE role_id=$1 AND permission_code=$2)`,
		p.superAdmin(), runner).Scan(&had); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			p.restore(t, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES ($1,$2) ON CONFLICT DO NOTHING`, p.superAdmin(), runner)
		} else {
			p.restore(t, `DELETE FROM core.role_permissions WHERE role_id=$1 AND permission_code=$2`, p.superAdmin(), runner)
		}
	})
	for _, c := range []struct {
		name  string
		grant bool
		want  bool
	}{
		// No super_admin shortcut for a service account on either side.
		{"super_admin without the runner permission", false, false},
		{"super_admin holding the runner permission", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.grant {
				p.g.exec(t, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES ($1,$2) ON CONFLICT DO NOTHING`, p.superAdmin(), runner)
			} else {
				p.g.exec(t, `DELETE FROM core.role_permissions WHERE role_id=$1 AND permission_code=$2`, p.superAdmin(), runner)
			}
			m := p.newMachine(t)
			p.bind(t, "service_account", m.sa, p.superAdmin(), &scope, false)
			goAllow, sqlAllow := p.goAllows(t, "service_account", m.sa, runner, &scope), p.machineSQL(t, m)
			if goAllow != c.want || sqlAllow != c.want {
				t.Fatalf("go=%v sql=%v, want both %v", goAllow, sqlAllow, c.want)
			}
		})
	}
}

// treeScopes is a ScopeProvider of the plugin's "group" kind with parent links, as a plugin with nested scopes
// registers it.
type treeScopes map[uuid.UUID]uuid.UUID // child -> parent

func (treeScopes) Kind() string       { return "group" }
func (treeScopes) Label() module.I18n { return module.I18n{"en": "Group"} }
func (s treeScopes) Get(_ context.Context, id uuid.UUID) (*module.ScopeInfo, error) {
	info := &module.ScopeInfo{ID: id}
	if parent, ok := s[id]; ok {
		info.ParentID = &parent
	}
	return info, nil
}
func (treeScopes) List(context.Context, string, int) ([]module.ScopeInfo, error) { return nil, nil }
func (treeScopes) Condition(string, []uuid.UUID, int) (string, []any)            { return "false", nil }

// Scope inheritance exists only in Go: rbac resolves the ancestors of the requested scope through the registered
// ScopeProvider, while the SQL gates match the exact (module, kind, id) of the proof.
func TestARC09_ScopeInheritanceIsGoOnly(t *testing.T) {
	p := newParity(t)
	parent, grand := uuid.New(), uuid.New()
	child := p.scope.ID
	p.authz.RegisterScope(pid, treeScopes{child: parent, parent: grand})
	at := func(id uuid.UUID) *module.ScopeRef { return &module.ScopeRef{Module: pid, Kind: "group", ID: id} }
	const why = "Go grants a binding on an ancestor scope (ScopeProvider parents); SQL matches the exact scope"
	t.Run("human", func(t *testing.T) {
		for _, c := range []struct {
			outcomeCell
			bound, asked uuid.UUID
		}{
			{outcomeCell{name: "binding on the parent", goWant: allow, sqlWant: deny, why: why}, parent, child},
			{outcomeCell{name: "binding on the grandparent", goWant: allow, sqlWant: deny, why: why}, grand, child},
			{outcomeCell{name: "binding on the child, parent requested", goWant: deny, sqlWant: deny}, child, parent},
			{outcomeCell{name: "binding on the requested scope", goWant: allow, sqlWant: allow}, child, child},
		} {
			t.Run(c.name, func(t *testing.T) {
				s := p.newHumanCookie(t, false)
				p.bind(t, "user", s.user, p.manage, at(c.bound), false)
				goGot := p.goHuman(t, p.goSession(t, s), pid+":manage", at(c.asked), false)
				checkOutcome(t, c.outcomeCell, goGot, p.humanOutcome(t, s, pid+":manage", at(c.asked), humanProofOpts{}))
			})
		}
	})
	t.Run("machine require, binding on the parent of the credential scope", func(t *testing.T) {
		m := p.newMachine(t)
		p.bind(t, "service_account", m.sa, p.runner, at(parent), false)
		goGot := allow
		if !p.goAllows(t, "service_account", m.sa, pid+":runner", at(child)) {
			goGot = deny
		}
		sqlGot := deny
		if p.machineSQL(t, m) {
			sqlGot = allow
		}
		checkOutcome(t, outcomeCell{name: "machine", goWant: allow, sqlWant: deny, why: why}, goGot, sqlGot)
	})
	t.Run("enrollment, user bound on the parent", func(t *testing.T) {
		s := p.newHumanCookie(t, true)
		sa := uuid.New()
		p.g.exec(t, `INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,$2,$3)`, sa, sa.String(), s.user)
		p.bind(t, "user", s.user, p.manage, at(parent), false)
		goGot := p.goHuman(t, p.goSession(t, s), pid+":manage", at(child), true)
		checkOutcome(t, outcomeCell{name: "enroll", goWant: allow, sqlWant: deny, why: why}, goGot,
			p.manageSQL(t, "enroll", s, sa, uuid.New(), *at(child)))
	})
}

// Elevation (WK401) and the idle timeout: the host decides on the session read at request start, the SQL gate re-reads
// the session row in the plugin transaction.
func TestARC09_ElevationAndIdleTimeout(t *testing.T) {
	p := newParity(t)
	scope := p.scope
	idle := int(p.g.svc.Cfg.IdleTimeout / time.Second)
	type cell struct {
		outcomeCell
		elevated  bool                              // session elevated at creation
		require   bool                              // the intent requires elevation
		noBinding bool                              // the user lacks the permission
		before    func(t *testing.T, s humanCookie) // DB change before the host reads the session
		after     func(t *testing.T, s humanCookie) // DB change after the host read it, before the gate
		opts      humanProofOpts
	}
	idleFor := func(t *testing.T, s humanCookie) {
		p.g.exec(t, `UPDATE core.sessions SET last_seen_at=now()-make_interval(secs => $2) WHERE id_hash=$1`, s.session.IDHash, idle+60)
	}
	endElevation := func(t *testing.T, s humanCookie) {
		p.g.exec(t, `UPDATE core.sessions SET elevated_until=clock_timestamp() WHERE id_hash=$1`, s.session.IDHash)
	}
	cells := []cell{
		{outcomeCell: outcomeCell{name: "elevated session, elevation required", goWant: allow, sqlWant: allow}, elevated: true, require: true},
		{outcomeCell: outcomeCell{name: "not elevated, elevation required", goWant: reauth, sqlWant: reauth}, require: true},
		{outcomeCell: outcomeCell{name: "not elevated, elevation not required", goWant: allow, sqlWant: allow}},
		{outcomeCell: outcomeCell{name: "not elevated and no permission: permission first", goWant: deny, sqlWant: deny}, require: true, noBinding: true},
		{outcomeCell: outcomeCell{name: "elevation ended after the request read the session", goWant: allow, sqlWant: reauth,
			why: "the host checks the session it loaded at request start; SQL re-reads elevated_until in the transaction"},
			elevated: true, require: true, after: endElevation},
		{outcomeCell: outcomeCell{name: "session within the idle timeout", goWant: allow, sqlWant: allow}, opts: humanProofOpts{idleSeconds: &idle}},
		{outcomeCell: outcomeCell{name: "session idle", goWant: deny, sqlWant: deny}, before: idleFor, opts: humanProofOpts{idleSeconds: &idle}},
		{outcomeCell: outcomeCell{name: "session went idle after the request read it", goWant: allow, sqlWant: deny,
			why: "the middleware checked idleness at request start; SQL re-checks last_seen_at against the proof's idle_seconds"},
			after: idleFor, opts: humanProofOpts{idleSeconds: &idle}},
		{outcomeCell: outcomeCell{name: "session idle, proof without idle_seconds", goWant: deny, sqlWant: allow,
			hostOnly: "a proof without idle_seconds (written by a binary older than 202612290505) leaves idleness to the middleware"},
			before: idleFor},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			s := p.newHumanCookie(t, c.elevated)
			if !c.noBinding {
				p.bind(t, "user", s.user, p.manage, &scope, false)
			}
			if c.before != nil {
				c.before(t, s)
			}
			o := c.opts
			o.elevated = c.require
			// The SQL side of an idle session goes first: the host lookup deletes an idle session.
			var goGot, sqlGot string
			if c.before != nil {
				sqlGot = p.humanOutcome(t, s, pid+":manage", &scope, o)
				goGot = p.goHuman(t, p.goSession(t, s), pid+":manage", &scope, c.require)
			} else {
				goGot = p.goHuman(t, p.goSession(t, s), pid+":manage", &scope, c.require)
				if c.after != nil {
					c.after(t, s)
				}
				sqlGot = p.humanOutcome(t, s, pid+":manage", &scope, o)
			}
			checkOutcome(t, c.outcomeCell, goGot, sqlGot)
		})
	}
}

// The enroll and revoke branches of core_api.machine_require against the host pre-checks of machineAdapter.manage
// (RBAC on the human intent, elevation, H-A ownership for an enrollment).
func TestARC09_EnrollRevokeMatchesHost(t *testing.T) {
	p := newParity(t)
	scope := p.scope
	type cell struct {
		outcomeCell
		action string
		setup  func(t *testing.T, s humanCookie) (sa, runner uuid.UUID)
	}
	ownSA := func(t *testing.T, owner uuid.UUID) uuid.UUID {
		sa := uuid.New()
		p.g.exec(t, `INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,$2,$3)`, sa, sa.String(), owner)
		return sa
	}
	bound := func(t *testing.T, s humanCookie) { p.bind(t, "user", s.user, p.manage, &scope, false) }
	cells := []cell{
		{outcomeCell: outcomeCell{name: "enroll: manager owning the service account", goWant: allow, sqlWant: allow}, action: "enroll",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) {
				bound(t, s)
				return ownSA(t, s.user), uuid.New()
			}},
		{outcomeCell: outcomeCell{name: "enroll: no manage binding", goWant: deny, sqlWant: deny}, action: "enroll",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) { return ownSA(t, s.user), uuid.New() }},
		{outcomeCell: outcomeCell{name: "enroll: global manage binding", goWant: allow, sqlWant: allow}, action: "enroll",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) {
				p.bind(t, "user", s.user, p.manage, nil, false)
				return ownSA(t, s.user), uuid.New()
			}},
		{outcomeCell: outcomeCell{name: "enroll: super_admin", goWant: allow, sqlWant: allow}, action: "enroll",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) {
				p.bind(t, "user", s.user, p.superAdmin(), nil, false)
				return ownSA(t, s.user), uuid.New()
			}},
		{outcomeCell: outcomeCell{name: "enroll: service account of another user", goWant: deny, sqlWant: deny}, action: "enroll",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) {
				bound(t, s)
				return ownSA(t, newUser(t, p.g.core)), uuid.New()
			}},
		{outcomeCell: outcomeCell{name: "enroll: own service account disabled", goWant: deny, sqlWant: deny}, action: "enroll",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) {
				bound(t, s)
				sa := ownSA(t, s.user)
				p.g.exec(t, `UPDATE core.service_accounts SET status='disabled' WHERE id=$1`, sa)
				return sa, uuid.New()
			}},
		// newMachine's service account belongs to another user: revocation has no ownership check on either side, a
		// manager of the scope may revoke any runner in it.
		{outcomeCell: outcomeCell{name: "revoke: manager, live credential (service account owned by another user)", goWant: allow, sqlWant: allow}, action: "revoke",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) {
				bound(t, s)
				m := p.newMachine(t)
				return m.sa, m.runner
			}},
		{outcomeCell: outcomeCell{name: "revoke: no manage binding", goWant: deny, sqlWant: deny}, action: "revoke",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) { m := p.newMachine(t); return m.sa, m.runner }},
		{outcomeCell: outcomeCell{name: "revoke: no such credential", goWant: allow, sqlWant: deny,
			why: "the host does not read machine_credentials before revoking; SQL refuses when no credential matches"}, action: "revoke",
			setup: func(t *testing.T, s humanCookie) (uuid.UUID, uuid.UUID) {
				bound(t, s)
				return ownSA(t, s.user), uuid.New()
			}},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			s := p.newHumanCookie(t, true)
			sa, runner := c.setup(t, s)
			goGot := p.goHuman(t, p.goSession(t, s), pid+":manage", &scope, true)
			if goGot == allow && c.action == "enroll" && !p.ownsServiceAccount(t, s.user, sa) {
				goGot = deny
			}
			checkOutcome(t, c.outcomeCell, goGot, p.manageSQL(t, c.action, s, sa, runner, scope))
		})
	}
	t.Run("enroll and revoke need an elevated session", func(t *testing.T) {
		for _, action := range []string{"enroll", "revoke"} {
			s := p.newHumanCookie(t, false)
			p.bind(t, "user", s.user, p.manage, &scope, false)
			sa, runner := ownSA(t, s.user), uuid.New()
			if action == "revoke" {
				m := p.newMachine(t)
				sa, runner = m.sa, m.runner
			}
			goGot := p.goHuman(t, p.goSession(t, s), pid+":manage", &scope, true)
			checkOutcome(t, outcomeCell{name: action, goWant: reauth, sqlWant: reauth}, goGot, p.manageSQL(t, action, s, sa, runner, scope))
		}
	})
}

// Observation cell (ARC-09 report, not a decision table row): a proof whose scope module is not the calling plugin.
// The host refuses such an intent before writing a proof (humanProof: Scope.Module must be the plugin id); the test
// asserts that and only logs what the SQL function answers for a proof written that way.
func TestARC09_HumanProofScopeModuleObservation(t *testing.T) {
	p := newParity(t)
	foreign := module.ScopeRef{Module: parityForeignMod, Kind: p.scope.Kind, ID: p.scope.ID}
	s := p.newHumanCookie(t, false)
	p.bind(t, "user", s.user, p.manage, &foreign, false)
	p.bind(t, "user", s.user, p.manage, &p.scope, false)
	h := p.g.svc.HumanForPlugin(pid, p.authz)
	for _, c := range []struct {
		scope module.ScopeRef
		want  error
	}{{p.scope, nil}, {foreign, module.ErrPermissionDenied}} {
		err := p.g.humanAs(t, s.cookie, s.session, func(ctx context.Context, tx pgx.Tx) error {
			_, err := h.RequireInTx(ctx, tx, module.HumanIntent{Permission: pid + ":manage", Scope: &c.scope})
			return err
		})
		if !errors.Is(err, c.want) || (c.want == nil && err != nil) {
			t.Fatalf("host, scope module %q: %v, want %v", c.scope.Module, err, c.want)
		}
	}
	t.Logf("human_require for a proof with scope module %q (caller %q): %s", foreign.Module, pid,
		p.humanOutcome(t, s, pid+":manage", &foreign, humanProofOpts{}))
}
