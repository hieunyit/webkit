package pluginiso_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/module"
)

// Machine enrollment and the core-managed runner identity (M-A, M-B, M-C), on a real PostgreSQL.

func replay(ctx context.Context) context.Context { return actorctx.WithTransactionalReplay(ctx) }

// otherUser creates a user with an elevated cookie session and <plugin>:manage on scope. It returns the user and the
// session.
func (g *gateEnv) otherUser(t *testing.T, scope uuid.UUID) (uuid.UUID, string, *auth.Session) {
	t.Helper()
	uid := newUser(t, g.core)
	cookie, sess, err := g.svc.CreateSession(t.Context(), g.core, auth.NewSession{UserID: uid, State: auth.StateActive}, auth.ReqMeta{})
	if err != nil {
		t.Fatal(err)
	}
	g.exec(t, `UPDATE core.sessions SET elevated_until=now()+interval '15 min' WHERE id_hash=$1`, sess.IDHash)
	g.exec(t, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id) VALUES
 ('user',$1,$2,'p2iso','group',$3)`, uid, g.role, scope)
	return uid, cookie, sess
}

// credentialScope returns the scope a runner's credential row names, or uuid.Nil without one.
func (g *gateEnv) credentialScope(t *testing.T, runner uuid.UUID) uuid.UUID {
	t.Helper()
	var scope uuid.UUID
	err := g.core.QueryRow(t.Context(), `SELECT scope_id FROM core.machine_credentials WHERE plugin_id=$1 AND runner_id=$2`, pid, runner).Scan(&scope)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

// The runner identity is managed by the core: a manager of the scope enrolls a runner without a service account or a
// runner binding; a runner id stays bound to its first scope, so a manager of another scope cannot take it over, not
// even after a revocation; a user without <plugin>:manage on the scope cannot enroll.
// A group-backed scope kind (module.GroupScope, synced into core.machine_group_scopes): enrolling needs the group, and
// deleting the group revokes the runner in the same transaction.
func TestGroupScopeRunnerFollowsGroup(t *testing.T) {
	g := newGate(t)
	_ = clientCA(t, g)
	scope := g.intent.Human.Scope
	g.exec(t, `INSERT INTO core.machine_group_scopes(plugin_id,scope_kind) VALUES($1,$2) ON CONFLICT DO NOTHING`, scope.Module, scope.Kind)
	t.Cleanup(func() { // t.Context() is already cancelled here; a leftover row would refuse every later enrollment
		if _, err := g.core.Exec(context.Background(), `DELETE FROM core.machine_group_scopes WHERE plugin_id=$1`, scope.Module); err != nil {
			t.Error(err)
		}
	})
	enroll := func() error {
		return g.human(t, func(ctx context.Context, tx pgx.Tx) error {
			_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, g.intent)
			return err
		})
	}
	if err := enroll(); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("enrolling on a scope whose group does not exist: %v, want permission denied", err)
	}
	g.exec(t, `INSERT INTO core.groups(id,name) VALUES($1,$2)`, scope.ID, "runner-group-"+scope.ID.String()[:8])
	if err := enroll(); err != nil {
		t.Fatalf("enrolling on an existing group: %v", err)
	}
	g.exec(t, `DELETE FROM core.groups WHERE id=$1`, scope.ID)
	var revoked bool
	if err := g.core.QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL FROM core.machine_credentials WHERE runner_id=$1`, g.intent.RunnerID).Scan(&revoked); err != nil || !revoked {
		t.Fatalf("deleting the group left the runner live: revoked=%v err=%v", revoked, err)
	}
}

func TestManagedRunnerIdentity(t *testing.T) {
	g := newGate(t)
	_ = clientCA(t, g)
	scope := g.intent.Human.Scope.ID
	_, bobCookie, bobSession := g.otherUser(t, scope)
	other := uuid.New()
	_, carolCookie, carolSession := g.otherUser(t, other)

	runner := g.intent
	runner.RunnerID = uuid.New()
	if err := g.humanAs(t, bobCookie, bobSession, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, runner)
		return err
	}); err != nil {
		t.Fatalf("a manager of the scope enrolls a runner: %v", err)
	}
	if got := g.credentialScope(t, runner.RunnerID); got != scope {
		t.Fatalf("credential scope %s, want %s", got, scope)
	}
	var enrolledBy uuid.UUID
	if err := g.core.QueryRow(t.Context(), `SELECT enrolled_by FROM core.machine_credentials WHERE runner_id=$1`, runner.RunnerID).Scan(&enrolledBy); err != nil || enrolledBy != bobSession.UserID {
		t.Fatalf("enrolled_by %s (%v), want %s", enrolledBy, err, bobSession.UserID)
	}
	if err := g.humanAs(t, bobCookie, bobSession, func(ctx context.Context, tx pgx.Tx) error {
		return g.deps.Machines.RevokeInTx(replay(ctx), tx, runner)
	}); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	moved := runner
	moved.Human.Scope = &module.ScopeRef{Module: pid, Kind: "group", ID: other}
	for name, fn := range map[string]func(context.Context, pgx.Tx) error{
		"enroll": func(ctx context.Context, tx pgx.Tx) error {
			_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, moved)
			return err
		},
		"revoke": func(ctx context.Context, tx pgx.Tx) error { return g.deps.Machines.RevokeInTx(replay(ctx), tx, moved) },
	} {
		if err := g.humanAs(t, carolCookie, carolSession, fn); !errors.Is(err, module.ErrPermissionDenied) {
			t.Fatalf("%s the runner of another scope: %v, want permission denied", name, err)
		}
	}
	if got := g.credentialScope(t, runner.RunnerID); got != scope {
		t.Fatalf("after the refused takeover the credential names scope %s, want %s", got, scope)
	}

	dave := g.intent
	dave.RunnerID = uuid.New()
	daveID := newUser(t, g.core)
	daveCookie, daveSession, err := g.svc.CreateSession(t.Context(), g.core, auth.NewSession{UserID: daveID, State: auth.StateActive}, auth.ReqMeta{})
	if err != nil {
		t.Fatal(err)
	}
	g.exec(t, `UPDATE core.sessions SET elevated_until=now()+interval '15 min' WHERE id_hash=$1`, daveSession.IDHash)
	if err := g.humanAs(t, daveCookie, daveSession, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, dave)
		return err
	}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("a user without %s:manage on the scope enrolls: %v, want permission denied", pid, err)
	}
	if got := g.credentialScope(t, dave.RunnerID); got != uuid.Nil {
		t.Fatal("the refused enrollment wrote a credential")
	}
}

// rawProofs writes a human proof and an enrollment machine proof for the open plugin transaction on a separate
// core connection (as the host does) and calls core_api.machine_require, bypassing the host pre-checks so the SQL
// gate is the only defence under test.
func (g *gateEnv) rawEnroll(t *testing.T, action string, user uuid.UUID, session *auth.Session, humanPerm string, humanScope uuid.UUID, elevated bool, runner, scope uuid.UUID) error {
	t.Helper()
	return g.deps.Tx.WithTx(t.Context(), func(tx pgx.Tx) error {
		ctx := t.Context()
		var txid int64
		if err := tx.QueryRow(ctx, `SELECT txid_current()`).Scan(&txid); err != nil {
			return err
		}
		hp, mp := uuid.New(), uuid.New()
		g.exec(t, `INSERT INTO core.human_tx_proofs (id,plugin_id,transaction_id,user_id,session_id_hash,permission,scope_module,scope_kind,scope_id,require_elevated,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,$2,'group',$7,$8,clock_timestamp()+interval '15 seconds')`, hp, pid, txid, user, session.IDHash, humanPerm, humanScope, elevated)
		hash := sha256.Sum256(mp[:])
		g.exec(t, `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,scope_kind,scope_id,env,protocol,generation,human_proof,token_hash,credential_expiry,expires_at)
 VALUES ($1,$2,$3,$4,$5,'group',$6,'prod','1',nextval('core.machine_generation'),$7,$8,now()+interval '1 hour',clock_timestamp()+interval '15 seconds')`,
			mp, pid, txid, action, runner, scope, hp, hash[:])
		var out uuid.UUID
		return tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, mp).Scan(&out)
	})
}

func isDenied(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "42501"
}

// M-A at the SQL gate: the human proof is checked against the machine operation, before any write. A proof without
// require_elevated is accepted: the host writes it only when policies.step_up is off, and core_api.human_require
// enforces the elevation of a proof that asks for it.
func TestMachineRequireChecksHumanProof(t *testing.T) {
	g := newGate(t)
	scope := g.intent.Human.Scope.ID
	alice := g.session.UserID
	type tc struct {
		name     string
		perm     string
		scope    uuid.UUID
		elevated bool
		denied   bool
	}
	for _, c := range []tc{
		{"permission mismatch", pid + ":runner", scope, true, true},
		{"scope mismatch", pid + ":manage", uuid.New(), true, true},
		{"proof without elevation (step-up off)", pid + ":manage", scope, false, false},
		{"matching proof", pid + ":manage", scope, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g.exec(t, `DELETE FROM core.machine_credentials WHERE plugin_id=$1`, pid)
			runner := uuid.New()
			err := g.rawEnroll(t, "enroll", alice, g.session, c.perm, c.scope, c.elevated, runner, scope)
			if c.denied != isDenied(err) || (!c.denied && err != nil) {
				t.Fatalf("got %v, want denied=%v", err, c.denied)
			}
			if c.denied && g.credentialScope(t, runner) != uuid.Nil {
				t.Fatal("denied enrollment wrote a credential row")
			}
		})
	}
	// Human authorization happens before any write: a runner id that is taken is not revealed (no conflict) to a
	// caller whose proof is rejected.
	g.exec(t, `DELETE FROM core.machine_credentials WHERE plugin_id=$1`, pid)
	taken := uuid.New()
	if err := g.rawEnroll(t, "enroll", alice, g.session, pid+":manage", scope, true, taken, scope); err != nil {
		t.Fatal(err)
	}
	err := g.rawEnroll(t, "enroll", alice, g.session, pid+":runner", scope, true, taken, scope)
	if !isDenied(err) {
		t.Fatalf("a rejected human proof must be refused before the credential row is touched: %v", err)
	}
}

// machineHarness is an HTTPS server with the exchange routes and a runner route that calls RequireInTx.
type machineHarness struct {
	g   *gateEnv
	srv *httptest.Server
	// between, when set, runs after the request authenticated and before the plugin transaction asks machine_require.
	between func()
	// inTx, when set, runs in the plugin transaction before RequireInTx (the domain work of a runner endpoint).
	inTx func(context.Context, pgx.Tx) error
	// held, when set, runs in the plugin transaction after RequireInTx succeeded, before the commit.
	held func()
	// guard, when set, is the router's permission guard of the runner route (Authz.Check on the credential scope).
	guard module.Authz
	// wrap, when set, replaces the transaction the handler passes to RequireInTx (a plugin's wrapper).
	wrap func(pgx.Tx) pgx.Tx
	// post, when set, runs in the plugin transaction after RequireInTx succeeded; an error rolls the transaction back.
	post func(context.Context, pgx.Tx) error
	// runnerOf, when set, names the runner of a request (perf harness with many runners); default the gate's runner.
	runnerOf func(*http.Request) uuid.UUID
	// requireErr is the error RequireInTx returned in the last request (requests of these tests are sequential).
	requireErr atomic.Pointer[error]
}

type credential struct {
	token string
	cert  tls.Certificate
	key   *ecdsa.PrivateKey
	gen   int64
}

func newMachineHarness(t *testing.T) *machineHarness {
	t.Helper()
	return newMachineHarnessWith(t, newGate(t))
}

// newMachineHarnessWith serves the runner route on gate g. guard, when set, runs after MachineRoute as the router's
// permission guard does (webkit router: Authz.Check of the route permission on the credential scope).
func newMachineHarnessWith(t *testing.T, g *gateEnv) *machineHarness {
	t.Helper()
	roots := clientCA(t, g)
	intent := module.MachineIntent{Permission: pid + ":runner", RunnerID: g.intent.RunnerID, Scope: *g.intent.Human.Scope, Env: g.intent.Env, Protocol: g.intent.Protocol}
	m := &machineHarness{g: g}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r, sc, err := auth.MachineRoute(r, pid, pid+":runner")
		if err != nil {
			w.WriteHeader(403)
			return
		}
		if m.guard != nil {
			if err := m.guard.Check(r.Context(), pid+":runner", sc); err != nil {
				w.WriteHeader(403)
				return
			}
		}
		if m.between != nil {
			m.between()
		}
		if err := g.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error {
			if m.inTx != nil {
				if err := m.inTx(r.Context(), tx); err != nil {
					return err
				}
			}
			gate := tx
			if m.wrap != nil {
				gate = m.wrap(tx)
			}
			want := intent
			if m.runnerOf != nil {
				want.RunnerID = m.runnerOf(r)
			}
			_, err := g.deps.Machines.RequireInTx(r.Context(), gate, want)
			m.requireErr.Store(&err)
			if err != nil {
				return err
			}
			if m.held != nil {
				m.held()
			}
			if m.post != nil {
				return m.post(r.Context(), tx)
			}
			return nil
		}); err != nil {
			w.WriteHeader(403)
		}
	})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/machine-enrollments", g.svc.ExchangeMachine)
	mux.HandleFunc("POST /api/v1/auth/machine-renewals", g.svc.ExchangeMachine)
	mux.Handle("/", g.mgr.WrapHTTP(pid, false, h))
	srv := httptest.NewUnstartedServer(g.svc.Middleware(mux))
	srv.TLS = &tls.Config{ClientCAs: roots, ClientAuth: tls.VerifyClientCertIfGiven, MinVersion: tls.VersionTLS13}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	m.srv = srv
	return m
}

// do posts and returns the status and the decoded credential material (safe to call from goroutines).
func (m *machineHarness) do(ctx context.Context, path, token string, cert *tls.Certificate, body any) (int, map[string]any, error) {
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", m.srv.URL+"/api/v1/"+path, bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	tr := m.srv.Client().Transport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	if cert != nil {
		tr.TLSClientConfig.Certificates = []tls.Certificate{*cert}
	}
	resp, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out := map[string]any{}
	if resp.StatusCode == 200 {
		_ = json.NewDecoder(resp.Body).Decode(&out)
	}
	return resp.StatusCode, out, nil
}

func (m *machineHarness) csr(t *testing.T) (map[string]any, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: m.g.intent.RunnerID.String()}}, key)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{"plugin_id": pid, "runner_id": m.g.intent.RunnerID,
		"csr_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: raw}))}, key
}

func (m *machineHarness) enrollment(t *testing.T, revoke bool) string {
	t.Helper()
	var ref module.EnrollmentRef
	if err := m.g.human(t, func(ctx context.Context, tx pgx.Tx) error {
		ctx = replay(ctx)
		if revoke {
			if err := m.g.deps.Machines.RevokeInTx(ctx, tx, m.g.intent); err != nil {
				return err
			}
		}
		var err error
		ref, err = m.g.deps.Machines.CreateEnrollmentInTx(ctx, tx, m.g.intent)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return ref.Token
}

func toCredential(t *testing.T, out map[string]any, key *ecdsa.PrivateKey) credential {
	t.Helper()
	pemText, _ := out["certificate_pem"].(string)
	leaf, _ := pem.Decode([]byte(pemText))
	token, _ := out["token"].(string)
	gen, _ := out["generation"].(float64)
	if leaf == nil || token == "" {
		t.Fatalf("missing leaf or token: %v", out)
	}
	return credential{token: token, cert: tls.Certificate{Certificate: [][]byte{leaf.Bytes}, PrivateKey: key}, key: key, gen: int64(gen)}
}

func (m *machineHarness) status(t *testing.T, path, token string, cert *tls.Certificate, body any) int {
	t.Helper()
	code, _, err := m.do(t.Context(), path, token, cert, body)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// exchange enrolls (revoking first when a row exists) and trades the enrollment token for a credential.
func (m *machineHarness) exchange(t *testing.T, revoke bool) credential {
	t.Helper()
	token := m.enrollment(t, revoke)
	body, key := m.csr(t)
	code, out, err := m.do(t.Context(), "auth/machine-enrollments", token, nil, body)
	if err != nil || code != 200 {
		t.Fatalf("exchange: %d %v", code, err)
	}
	return toCredential(t, out, key)
}

func (m *machineHarness) soonDue(t *testing.T) {
	t.Helper()
	m.g.exec(t, `UPDATE core.machine_credentials SET expires_at=now()+interval '11 hours' WHERE runner_id=$1`, m.g.intent.RunnerID)
}

// M-B: a credential is unusable while the plugin is not active and works again, without re-enrollment, once it is.
func TestMachineCredentialBlockedWhileInactive(t *testing.T) {
	m := newMachineHarness(t)
	g := m.g
	const run, renew = "p2iso/claim", "auth/machine-renewals"
	blocked := func(t *testing.T, cred credential) {
		t.Helper()
		if code := m.status(t, run, cred.token, &cred.cert, nil); code == 200 {
			t.Fatal("blocked credential reached the runner route")
		}
		body, _ := m.csr(t)
		if code := m.status(t, renew, cred.token, &cred.cert, body); code != 401 {
			t.Fatalf("renewal while blocked: %d", code)
		}
		if err := g.deps.Tx.WithTx(t.Context(), func(pgx.Tx) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	cred := m.exchange(t, false)
	if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
		t.Fatalf("baseline: %d", code)
	}
	for _, state := range []string{"tripped", "failed", "missing", "pending_approval"} {
		g.exec(t, `UPDATE core.plugins SET state=$2 WHERE id=$1`, pid, state)
		m.soonDue(t)
		blocked(t, cred)
		// The enrollment exchange is blocked too: a pending enrollment token cannot be redeemed meanwhile.
		g.exec(t, `UPDATE core.plugins SET state='active' WHERE id=$1`, pid)
		if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
			t.Fatalf("state %s: credential did not recover without re-enrollment: %d", state, code)
		}
	}
	// A manifest hash change: pending_approval with machine_tx still approved keeps the credential, which works
	// again after re-approval.
	g.exec(t, `UPDATE core.plugins SET state='pending_approval' WHERE id=$1`, pid)
	var kept bool
	if err := g.core.QueryRow(t.Context(), `SELECT revoked_at IS NULL AND (SELECT approved_capabilities->'machine_tx'='true'::jsonb FROM core.plugins WHERE id=$1) FROM core.machine_credentials WHERE runner_id=$2`,
		pid, g.intent.RunnerID).Scan(&kept); err != nil || !kept {
		t.Fatalf("pending_approval must keep the credential and the machine_tx approval: %v %v", kept, err)
	}
	g.exec(t, `UPDATE core.plugins SET state='active' WHERE id=$1`, pid)
	m.soonDue(t)
	body, key := m.csr(t)
	code, out, err := m.do(t.Context(), renew, cred.token, &cred.cert, body)
	if err != nil || code != 200 {
		t.Fatalf("renewal after re-approval: %d %v", code, err)
	}
	renewed := toCredential(t, out, key)
	if code := m.status(t, run, renewed.token, &renewed.cert, nil); code != 200 {
		t.Fatalf("renewed credential: %d", code)
	}
	// An enrollment token cannot be redeemed while the plugin is not active either.
	g.exec(t, `UPDATE core.machine_credentials SET revoked_at=now() WHERE runner_id=$1`, g.intent.RunnerID)
	token := m.enrollment(t, false)
	g.exec(t, `UPDATE core.plugins SET state='tripped' WHERE id=$1`, pid)
	body, _ = m.csr(t)
	if code := m.status(t, "auth/machine-enrollments", token, nil, body); code != 401 {
		t.Fatalf("enrollment exchange while tripped: %d", code)
	}
	g.exec(t, `UPDATE core.plugins SET state='active' WHERE id=$1`, pid)
	if code := m.status(t, "auth/machine-enrollments", token, nil, body); code != 200 {
		t.Fatalf("enrollment exchange after recovery: %d", code)
	}
}

// M-C: two renewals with the same credential race; exactly one wins and only its credential is valid.
func TestMachineConcurrentRenewalsSingleWinner(t *testing.T) {
	m := newMachineHarness(t)
	g := m.g
	for round := 0; round < 5; round++ {
		cred := m.exchange(t, round > 0)
		m.soonDue(t)
		const n = 4
		type result struct {
			code int
			out  map[string]any
			key  *ecdsa.PrivateKey
		}
		results := make([]result, n)
		bodies := make([]map[string]any, n)
		for i := range bodies {
			var key *ecdsa.PrivateKey
			bodies[i], key = m.csr(t)
			results[i].key = key
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				code, out, err := m.do(context.Background(), "auth/machine-renewals", cred.token, &cred.cert, bodies[i])
				if err != nil {
					code = -1
				}
				results[i].code, results[i].out = code, out
			}()
		}
		close(start)
		wg.Wait()
		winners := 0
		var winner credential
		for _, r := range results {
			switch r.code {
			case 200:
				winners++
				winner = toCredential(t, r.out, r.key)
			case 401:
			default:
				t.Fatalf("round %d: unexpected status %d", round, r.code)
			}
		}
		if winners != 1 {
			t.Fatalf("round %d: %d renewals succeeded, want exactly 1", round, winners)
		}
		if code := m.status(t, "p2iso/claim", cred.token, &cred.cert, nil); code == 200 {
			t.Fatal("the renewed-away credential still works")
		}
		if code := m.status(t, "p2iso/claim", winner.token, &winner.cert, nil); code != 200 {
			t.Fatalf("winner credential: %d", code)
		}
		var rows int
		if err := g.core.QueryRow(t.Context(), `SELECT count(*) FROM core.machine_credentials WHERE runner_id=$1 AND revoked_at IS NULL`, g.intent.RunnerID).Scan(&rows); err != nil || rows != 1 {
			t.Fatalf("live credentials %d %v", rows, err)
		}
	}
}

// M-C: a revocation racing a renewal always ends revoked and the renewed credential is unusable.
func TestMachineRevokeRacingRenewal(t *testing.T) {
	m := newMachineHarness(t)
	g := m.g
	for round := 0; round < 5; round++ {
		cred := m.exchange(t, round > 0)
		m.soonDue(t)
		body, key := m.csr(t)
		start := make(chan struct{})
		var wg sync.WaitGroup
		var code int
		var out map[string]any
		var revokeErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			c, o, err := m.do(context.Background(), "auth/machine-renewals", cred.token, &cred.cert, body)
			if err != nil {
				c = -1
			}
			code, out = c, o
		}()
		go func() {
			defer wg.Done()
			<-start
			revokeErr = g.humanGoroutine(func(ctx context.Context, tx pgx.Tx) error {
				return g.deps.Machines.RevokeInTx(replay(ctx), tx, g.intent)
			})
		}()
		close(start)
		wg.Wait()
		if revokeErr != nil {
			t.Fatalf("round %d revoke: %v", round, revokeErr)
		}
		if code != 200 && code != 401 {
			t.Fatalf("round %d renewal status %d", round, code)
		}
		var revoked bool
		if err := g.core.QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL FROM core.machine_credentials WHERE runner_id=$1`, g.intent.RunnerID).Scan(&revoked); err != nil || !revoked {
			t.Fatalf("round %d: final state not revoked: %v %v", round, revoked, err)
		}
		if code == 200 {
			renewed := toCredential(t, out, key)
			if c := m.status(t, "p2iso/claim", renewed.token, &renewed.cert, nil); c == 200 {
				t.Fatalf("round %d: renewed credential works after revocation", round)
			}
		}
		if c := m.status(t, "p2iso/claim", cred.token, &cred.cert, nil); c == 200 {
			t.Fatal("old credential works after revocation")
		}
	}
}

// humanGoroutine is g.human without testing.T calls that are unsafe off the test goroutine.
func (g *gateEnv) humanGoroutine(fn func(context.Context, pgx.Tx) error) error {
	req := httptest.NewRequest("POST", "https://host/api/v1/p2iso/write", nil)
	req.AddCookie(&http.Cookie{Name: g.svc.Cfg.CookieName, Value: g.cookie})
	req.Header.Set("Origin", "https://host")
	req.Header.Set("Csrf-Token", g.svc.CSRFToken(g.session))
	rec := httptest.NewRecorder()
	var result error
	entered := false
	g.svc.Middleware(g.mgr.WrapHTTP(pid, false, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		entered = true
		result = g.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error { return fn(r.Context(), tx) })
	}))).ServeHTTP(rec, req)
	if !entered {
		return errors.New("guard refused the request")
	}
	return result
}

// Many runners may be enrolled in one scope (there is no per-account slot any more); enrolling a runner id that still
// has a live credential is refused until it is revoked.
func TestMachineEnrollmentManyRunnersOneLiveCredentialEach(t *testing.T) {
	g := newGate(t)
	_ = clientCA(t, g)
	enroll := func(runner uuid.UUID) error {
		i := g.intent
		i.RunnerID = runner
		return g.human(t, func(ctx context.Context, tx pgx.Tx) error {
			_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, i)
			return err
		})
	}
	first := uuid.New()
	if err := enroll(first); err != nil {
		t.Fatal(err)
	}
	if err := enroll(uuid.New()); err != nil {
		t.Fatalf("a second runner in the same scope: %v", err)
	}
	if err := enroll(first); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("re-enrolling a live runner id: %v, want permission denied", err)
	}
}

// machineCondition breaks one condition of the machine authorization and restores it. Triggers retire the credential
// (revoked_at) when a plugin, grant, service account or owner is disabled; unrevoke undoes only that side effect so the
// condition under test, not revoked_at, is what has to reject.
type machineCondition struct {
	name        string
	breakSQL    string
	fixSQL      string // "" = not restorable (the credential stays revoked or expired)
	args        func(g *gateEnv) []any
	fixArgs     func(g *gateEnv) []any // when the restore takes other arguments than the break
	keepRevoked bool                   // the case is about revoked_at itself
}

func machineConditions() []machineCondition {
	runner := func(g *gateEnv) []any { return []any{g.intent.RunnerID} }
	plugin := func(*gateEnv) []any { return []any{pid} }
	perm := func(*gateEnv) []any { return []any{pid + ":runner"} }
	return []machineCondition{
		{name: "runner permission no longer declared", breakSQL: `DELETE FROM core.permissions WHERE code=$1`,
			fixSQL: `INSERT INTO core.permissions(code,module) VALUES($1,$2)`, args: perm,
			fixArgs: func(*gateEnv) []any { return []any{pid + ":runner", pid} }},
		{name: "permission became global only", breakSQL: `UPDATE core.permissions SET is_global_only=true WHERE code=$1`,
			fixSQL: `UPDATE core.permissions SET is_global_only=false WHERE code=$1`, args: perm},
		{name: "permission module changed", breakSQL: `UPDATE core.permissions SET module='zz_other' WHERE code=$1`,
			fixSQL: `UPDATE core.permissions SET module=$2 WHERE code=$1`, args: perm,
			fixArgs: func(*gateEnv) []any { return []any{pid + ":runner", pid} }},
		{name: "grant role renamed", breakSQL: `UPDATE core.plugin_grants SET role_name=role_name||'_moved' WHERE plugin_id=$1`,
			fixSQL: `UPDATE core.plugin_grants SET role_name=left(role_name, -6) WHERE plugin_id=$1 AND role_name LIKE '%\_moved'`, args: plugin},
		{name: "machine_tx grant removed", breakSQL: `UPDATE core.plugin_grants SET machine_tx=false WHERE plugin_id=$1`,
			fixSQL: `UPDATE core.plugin_grants SET machine_tx=true WHERE plugin_id=$1`, args: plugin},
		{name: "plugin disabled", breakSQL: `UPDATE core.plugins SET enabled=false WHERE id=$1`, fixSQL: `UPDATE core.plugins SET enabled=true WHERE id=$1`, args: plugin},
		{name: "plugin tripped", breakSQL: `UPDATE core.plugins SET state='tripped' WHERE id=$1`, fixSQL: `UPDATE core.plugins SET state='active' WHERE id=$1`, args: plugin},
		{name: "machine_tx approval dropped", breakSQL: `UPDATE core.plugins SET approved_capabilities=approved_capabilities-'machine_tx' WHERE id=$1`,
			fixSQL: `UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"machine_tx":true}'::jsonb WHERE id=$1`, args: plugin},
		{name: "certificate hash differs", breakSQL: `UPDATE core.machine_credentials SET certificate_hash=sha256('other'::bytea) WHERE runner_id=$1`,
			fixSQL: "", args: runner},
		{name: "credential revoked", breakSQL: `UPDATE core.machine_credentials SET revoked_at=now() WHERE runner_id=$1`, args: runner, keepRevoked: true},
		{name: "credential expired", breakSQL: `UPDATE core.machine_credentials SET expires_at=now()-interval '1 second' WHERE runner_id=$1`, args: runner, keepRevoked: true},
	}
}

func (c machineCondition) restore(t *testing.T, g *gateEnv) {
	t.Helper()
	args := c.args
	if c.fixArgs != nil {
		args = c.fixArgs
	}
	g.exec(t, c.fixSQL, args(g)...)
}

func (g *gateEnv) unrevoke(t *testing.T) {
	t.Helper()
	g.exec(t, `UPDATE core.machine_credentials SET revoked_at=NULL WHERE runner_id=$1`, g.intent.RunnerID)
}

// Every condition of the per-request credential check (authenticateMachine) applies on the very next request, and the
// ones that can be restored recover: nothing is cached. Each case rejects through its own condition: the revocation a
// trigger would add is undone, so removing the matching EXISTS group or filter makes the case fail.
func TestMachineAuthorizationConditionsAreRevalidatedPerRequest(t *testing.T) {
	const run = "p2iso/claim"
	for _, c := range machineConditions() {
		t.Run(c.name, func(t *testing.T) {
			m := newMachineHarness(t)
			cred := m.exchange(t, false)
			if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
				t.Fatalf("baseline: %d", code)
			}
			certHash := sha256.Sum256(cred.cert.Certificate[0])
			m.g.exec(t, c.breakSQL, c.args(m.g)...)
			if !c.keepRevoked {
				m.g.unrevoke(t)
			}
			if code := m.status(t, run, cred.token, &cred.cert, nil); code == 200 {
				t.Fatal("credential still accepted on the next request")
			}
			switch {
			case c.fixSQL != "":
				c.restore(t, m.g)
			case c.name == "certificate hash differs":
				m.g.exec(t, `UPDATE core.machine_credentials SET certificate_hash=$2 WHERE runner_id=$1`, m.g.intent.RunnerID, certHash[:])
			default:
				return
			}
			if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
				t.Fatalf("credential did not recover once the condition was restored: %d", code)
			}
		})
	}
}

// The transaction check (core_api.machine_require) revalidates the credential by itself: the request passed
// authentication, then a condition changes before the plugin transaction asks, and the transaction is refused. The
// trigger revocation is undone so each case is rejected by its own lookup, not by the credential row alone.
func TestMachineRequireRevalidatesBindingInTransaction(t *testing.T) {
	const run = "p2iso/claim"
	for _, c := range machineConditions() {
		if c.name == "certificate hash differs" || c.name == "machine_tx approval dropped" {
			continue // not read by machine_require (the approval retires the credential; the hash is a TLS-layer check)
		}
		t.Run(c.name, func(t *testing.T) {
			m := newMachineHarness(t)
			cred := m.exchange(t, false)
			if code := m.status(t, run, cred.token, &cred.cert, nil); code != 200 {
				t.Fatalf("baseline: %d", code)
			}
			m.between = func() {
				m.g.exec(t, c.breakSQL, c.args(m.g)...)
				if !c.keepRevoked {
					m.g.unrevoke(t)
				}
			}
			code := m.status(t, run, cred.token, &cred.cert, nil)
			m.between = nil
			if code != 403 {
				t.Fatalf("transaction accepted a credential whose condition changed after authentication: %d", code)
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
