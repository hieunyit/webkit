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
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// Security review findings H-A, M-A, M-B, M-C and the duplicate service account mapping, on a real PostgreSQL.

func replay(ctx context.Context) context.Context { return actorctx.WithTransactionalReplay(ctx) }

// otherUser creates a user with an elevated cookie session, the manage grant and (optionally) a runner service
// account in the gate's scope. It returns the user, the service account and the session.
func (g *gateEnv) otherUser(t *testing.T) (uuid.UUID, uuid.UUID, string, *auth.Session) {
	t.Helper()
	uid := newUser(t, g.core)
	cookie, sess, err := g.svc.CreateSession(t.Context(), g.core, auth.NewSession{UserID: uid, State: auth.StateActive}, auth.ReqMeta{})
	if err != nil {
		t.Fatal(err)
	}
	g.exec(t, `UPDATE core.sessions SET elevated_until=now()+interval '15 min' WHERE id_hash=$1`, sess.IDHash)
	sa := uuid.New()
	g.exec(t, `INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,$2,$3)`, sa, sa.String(), uid)
	g.exec(t, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id) VALUES
 ('user',$1,$3,'p2iso','group',$4),('service_account',$2,$3,'p2iso','group',$4)`, uid, sa, g.role, g.intent.Human.Scope.ID)
	return uid, sa, cookie, sess
}

func (g *gateEnv) credentialCount(t *testing.T, sa uuid.UUID) int {
	t.Helper()
	var n int
	if err := g.core.QueryRow(t.Context(), `SELECT count(*) FROM core.machine_credentials WHERE service_account_id=$1`, sa).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// H-A through the real adapter: a user cannot bind a runner to a service account owned by someone else, and the
// refusal does not occupy the machine_sa slot of the owner.
func TestMachineEnrollmentRequiresOwnServiceAccount(t *testing.T) {
	g := newGate(t)
	_ = clientCA(t, g)
	_, bobSA, bobCookie, bobSession := g.otherUser(t)

	foreign := g.intent
	foreign.ServiceAccountID = bobSA
	err := g.human(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, foreign)
		return err
	})
	if !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("enrolling another user's service account: %v, want permission denied", err)
	}
	if n := g.credentialCount(t, bobSA); n != 0 {
		t.Fatalf("the refused enrollment left %d credential rows on the service account of another user", n)
	}
	// The owner still gets the slot: no 409 caused by the refused attempt.
	bob := foreign
	bob.RunnerID = uuid.New()
	if err := g.humanAs(t, bobCookie, bobSession, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, bob)
		return err
	}); err != nil {
		t.Fatalf("owner enrollment: %v", err)
	}
	// The own service account works.
	if err := g.human(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Machines.CreateEnrollmentInTx(replay(ctx), tx, g.intent)
		return err
	}); err != nil {
		t.Fatalf("own service account: %v", err)
	}
}

// rawProofs writes a human proof and an enrollment machine proof for the open plugin transaction on a separate
// core connection (as the host does) and calls core_api.machine_require, bypassing the host pre-checks so the SQL
// gate is the only defence under test.
func (g *gateEnv) rawEnroll(t *testing.T, action string, user uuid.UUID, session *auth.Session, humanPerm string, humanScope uuid.UUID, elevated bool, runner, sa, scope uuid.UUID) error {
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
		g.exec(t, `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,human_proof,token_hash,credential_expiry,expires_at)
 VALUES ($1,$2,$3,$4,$5,$6,'group',$7,'prod','1',nextval('core.machine_generation'),$8,$9,now()+interval '1 hour',clock_timestamp()+interval '15 seconds')`,
			mp, pid, txid, action, runner, sa, scope, hp, hash[:])
		var out uuid.UUID
		return tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, mp).Scan(&out)
	})
}

func isDenied(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "42501"
}

// H-A and M-A at the SQL gate: the human proof is checked against the machine operation, before any write.
func TestMachineRequireChecksHumanProof(t *testing.T) {
	g := newGate(t)
	scope := g.intent.Human.Scope.ID
	_, bobSA, _, _ := g.otherUser(t)
	alice := g.session.UserID
	type tc struct {
		name     string
		perm     string
		scope    uuid.UUID
		elevated bool
		sa       uuid.UUID
		denied   bool
	}
	for _, c := range []tc{
		{"foreign service account", pid + ":manage", scope, true, bobSA, true},
		{"permission mismatch", pid + ":runner", scope, true, g.intent.ServiceAccountID, true},
		{"scope mismatch", pid + ":manage", uuid.New(), true, g.intent.ServiceAccountID, true},
		{"not elevated", pid + ":manage", scope, false, g.intent.ServiceAccountID, true},
		{"matching proof", pid + ":manage", scope, true, g.intent.ServiceAccountID, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g.exec(t, `DELETE FROM core.machine_credentials WHERE plugin_id=$1`, pid)
			err := g.rawEnroll(t, "enroll", alice, g.session, c.perm, c.scope, c.elevated, uuid.New(), c.sa, scope)
			if c.denied != isDenied(err) || (!c.denied && err != nil) {
				t.Fatalf("got %v, want denied=%v", err, c.denied)
			}
			if c.denied {
				if n := g.credentialCount(t, c.sa); n != 0 {
					t.Fatalf("denied enrollment wrote %d credential rows", n)
				}
			}
		})
	}
	// Human authorization happens before any write: a taken service account slot is not revealed (no 23505)
	// to a caller whose proof is rejected.
	g.exec(t, `DELETE FROM core.machine_credentials WHERE plugin_id=$1`, pid)
	if err := g.rawEnroll(t, "enroll", alice, g.session, pid+":manage", scope, true, uuid.New(), g.intent.ServiceAccountID, scope); err != nil {
		t.Fatal(err)
	}
	err := g.rawEnroll(t, "enroll", alice, g.session, pid+":runner", scope, true, uuid.New(), g.intent.ServiceAccountID, scope)
	if !isDenied(err) {
		t.Fatalf("rejected human proof must be refused before the unique slot is touched: %v", err)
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

// A second runner on a service account that already has a live credential is a 409, not a 500, through the adapter.
func TestMachineEnrollmentDuplicateServiceAccountIs409(t *testing.T) {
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
	if err := enroll(uuid.New()); err != nil {
		t.Fatal(err)
	}
	err := enroll(uuid.New())
	if err == nil {
		t.Fatal("the second runner on the same service account must be refused")
	}
	if e := apierr.From(err); e.Status != 409 {
		t.Fatalf("status %d (%v), want 409", e.Status, err)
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
	sa := func(g *gateEnv) []any { return []any{g.intent.ServiceAccountID} }
	plugin := func(*gateEnv) []any { return []any{pid} }
	return []machineCondition{
		{name: "binding deleted", breakSQL: `DELETE FROM core.role_bindings WHERE subject_type='service_account' AND subject_id=$1`,
			fixSQL: `INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id) VALUES('service_account',$1,$2,'p2iso','group',$3)`,
			args:   sa, fixArgs: func(g *gateEnv) []any { return []any{g.intent.ServiceAccountID, g.role, g.intent.Human.Scope.ID} }},
		{name: "binding expired", breakSQL: `UPDATE core.role_bindings SET expires_at=now()-interval '1 second' WHERE subject_type='service_account' AND subject_id=$1`,
			fixSQL: `UPDATE core.role_bindings SET expires_at=NULL WHERE subject_type='service_account' AND subject_id=$1`, args: sa},
		{name: "role lost the runner permission", breakSQL: `DELETE FROM core.role_permissions WHERE role_id=$1 AND permission_code=$2`,
			fixSQL: `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,$2)`,
			args:   func(g *gateEnv) []any { return []any{g.role, pid + ":runner"} }},
		{name: "permission became global only", breakSQL: `UPDATE core.permissions SET is_global_only=true WHERE code=$1`,
			fixSQL: `UPDATE core.permissions SET is_global_only=false WHERE code=$1`, args: func(*gateEnv) []any { return []any{pid + ":runner"} }},
		// A fresh role, not viewer (it holds p2iso:runner already); the restore names that role exactly.
		{name: "binding moved to another scope", breakSQL: `UPDATE core.role_bindings SET scope_id=gen_random_uuid() WHERE subject_type='service_account' AND subject_id=$1`,
			fixSQL: `UPDATE core.role_bindings SET scope_id=$2 WHERE subject_type='service_account' AND subject_id=$1`, args: sa,
			fixArgs: func(g *gateEnv) []any { return []any{g.intent.ServiceAccountID, g.intent.Human.Scope.ID} }},
		{name: "binding role changed", breakSQL: `WITH r AS (INSERT INTO core.roles(name) VALUES ('zz-'||gen_random_uuid()) RETURNING id)
 UPDATE core.role_bindings SET role_id=(SELECT id FROM r) WHERE subject_type='service_account' AND subject_id=$1`,
			fixSQL: `UPDATE core.role_bindings SET role_id=$2 WHERE subject_type='service_account' AND subject_id=$1`, args: sa,
			fixArgs: func(g *gateEnv) []any { return []any{g.intent.ServiceAccountID, g.role} }},
		{name: "runner permission moved to another role", breakSQL: `WITH r AS (INSERT INTO core.roles(name) VALUES ('zz-moved-'||$1::uuid::text) RETURNING id)
 UPDATE core.role_permissions SET role_id=(SELECT id FROM r) WHERE role_id=$1 AND permission_code=$2`,
			fixSQL: `UPDATE core.role_permissions SET role_id=$1
 WHERE role_id=(SELECT id FROM core.roles WHERE name='zz-moved-'||$1::uuid::text) AND permission_code=$2`,
			args: func(g *gateEnv) []any { return []any{g.role, pid + ":runner"} }},
		{name: "permission module changed", breakSQL: `UPDATE core.permissions SET module='zz_other' WHERE code=$1`,
			fixSQL: `UPDATE core.permissions SET module=$2 WHERE code=$1`, args: func(*gateEnv) []any { return []any{pid + ":runner"} },
			fixArgs: func(*gateEnv) []any { return []any{pid + ":runner", pid} }},
		{name: "grant role renamed", breakSQL: `UPDATE core.plugin_grants SET role_name=role_name||'_moved' WHERE plugin_id=$1`,
			fixSQL: `UPDATE core.plugin_grants SET role_name=left(role_name, -6) WHERE plugin_id=$1 AND role_name LIKE '%\_moved'`, args: plugin},
		{name: "service account disabled", breakSQL: `UPDATE core.service_accounts SET status='disabled' WHERE id=$1`,
			fixSQL: `UPDATE core.service_accounts SET status='active' WHERE id=$1`, args: sa},
		{name: "owner disabled", breakSQL: `UPDATE core.users SET status='disabled' WHERE id=(SELECT owner_user_id FROM core.service_accounts WHERE id=$1)`,
			fixSQL: `UPDATE core.users SET status='active' WHERE id=(SELECT owner_user_id FROM core.service_accounts WHERE id=$1)`, args: sa},
		{name: "machine_tx grant removed", breakSQL: `UPDATE core.plugin_grants SET machine_tx=false WHERE plugin_id=$1`,
			fixSQL: `UPDATE core.plugin_grants SET machine_tx=true WHERE plugin_id=$1`, args: plugin},
		{name: "plugin disabled", breakSQL: `UPDATE core.plugins SET enabled=false WHERE id=$1`, fixSQL: `UPDATE core.plugins SET enabled=true WHERE id=$1`, args: plugin},
		{name: "plugin tripped", breakSQL: `UPDATE core.plugins SET state='tripped' WHERE id=$1`, fixSQL: `UPDATE core.plugins SET state='active' WHERE id=$1`, args: plugin},
		{name: "machine_tx approval dropped", breakSQL: `UPDATE core.plugins SET approved_capabilities=approved_capabilities-'machine_tx' WHERE id=$1`,
			fixSQL: `UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"machine_tx":true}'::jsonb WHERE id=$1`, args: plugin},
		{name: "certificate hash differs", breakSQL: `UPDATE core.machine_credentials SET certificate_hash=sha256('other'::bytea) WHERE service_account_id=$1`,
			fixSQL: "", args: sa},
		{name: "credential revoked", breakSQL: `UPDATE core.machine_credentials SET revoked_at=now() WHERE service_account_id=$1`, args: sa, keepRevoked: true},
		{name: "credential expired", breakSQL: `UPDATE core.machine_credentials SET expires_at=now()-interval '1 second' WHERE service_account_id=$1`, args: sa, keepRevoked: true},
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
	g.exec(t, `UPDATE core.machine_credentials SET revoked_at=NULL WHERE service_account_id=$1`, g.intent.ServiceAccountID)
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
				m.g.exec(t, `UPDATE core.machine_credentials SET certificate_hash=$2 WHERE service_account_id=$1`, m.g.intent.ServiceAccountID, certHash[:])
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
