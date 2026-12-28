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
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/auth"
	"github.com/hieunyit/webkit/go/internal/platform/actorctx"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

type gatePlugin struct {
	fakePlugin
	limits string // manifest limits (perf harness: no rate limit in the way)
}

func (p gatePlugin) Manifest() []byte {
	return []byte(`id: p2iso
name: {en: Test, vi: Test}
version: 1.0.0
default_enabled: true
capabilities: {human_tx: true, machine_tx: true}
` + p.limits)
}

type allowAuthz struct{}

func (allowAuthz) Check(context.Context, string, *module.ScopeRef) error { return nil }
func (allowAuthz) ScopeFilter(context.Context, string, string) (module.ScopeSet, error) {
	return module.ScopeSet{All: true}, nil
}

type gateEnv struct {
	*env
	svc     *auth.Service
	mgr     *plugins.Manager
	intent  module.EnrollmentIntent
	session *auth.Session
	cookie  string
	role    uuid.UUID
}

func (g *gateEnv) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := g.core.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

// dropPermissions removes, when the test ends, the permissions a fixture inserted without a description: the database
// is shared with other packages, whose GET /permissions rejects such rows. Role grants go with them (ON DELETE CASCADE).
func (g *gateEnv) dropPermissions(t *testing.T, codes ...string) {
	t.Helper()
	t.Cleanup(func() { // t.Context() is already canceled here
		if _, err := g.core.Exec(context.Background(), `DELETE FROM core.permissions WHERE code = ANY($1)`, codes); err != nil {
			t.Error(err)
		}
	})
}

func newGate(t *testing.T) *gateEnv {
	t.Helper()
	return newGateWith(t, gateOpts{})
}

// gateOpts: tracers on the plugin pool and on the host pool (nil: none), manifest limits of the plugin.
type gateOpts struct {
	pluginTracer, hostTracer pgx.QueryTracer
	limits                   string
	execMode                 pgx.QueryExecMode // plugin pools (db.query_exec_mode); 0: the default
}

func newGateWith(t *testing.T, o gateOpts) *gateEnv {
	t.Helper()
	pluginTracer, hostTracer := o.pluginTracer, o.hostTracer
	g := &gateEnv{env: setupMode(t, pluginTracer, o.execMode), mgr: plugins.New(plugins.Config{DevAutoApprove: true}, nil), role: uuid.New()}
	ctx := t.Context()
	if _, err := g.mgr.Register(gatePlugin{limits: o.limits}); err != nil {
		t.Fatal(err)
	}
	g.exec(t, `UPDATE core.plugin_grants SET human_tx=true,machine_tx=true WHERE plugin_id=$1`, pid)
	g.exec(t, `UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"human_tx":true,"machine_tx":true}'::jsonb WHERE id=$1`, pid)
	if err := pluginiso.ApplyCoreAPI(ctx, g.core, pid); err != nil {
		t.Fatal(err)
	}
	var err error
	// Run the host side of admission with runtime privileges. Fixture setup
	// and concurrent IAM changes continue using the migration pool.
	cfg := g.core.Config()
	cfg.ConnConfig.RuntimeParams["role"] = "webkit_app"
	if hostTracer != nil {
		cfg.ConnConfig.Tracer = hostTracer
	}
	host, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(host.Close)
	g.svc, err = auth.NewService(host, nil, auth.Config{BaseURL: "https://host", CSRFKey: []byte("test"), StepUp: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.svc.Audit = g.audit
	// The host pre-check passes: these tests exercise the database gate (core_api.human_require / machine_require).
	g.deps.Human = g.svc.HumanForPlugin(pid, allowAuthz{})
	g.deps.Machines = g.svc.MachinesForPlugin(pid, allowAuthz{})
	g.deps = g.mgr.Seal(ctx, pid, g.deps, nil)
	g.intent = module.EnrollmentIntent{RunnerID: uuid.New(), ServiceAccountID: uuid.New(), Env: "prod", Protocol: "1",
		Human: module.HumanIntent{Permission: pid + ":manage", Scope: &module.ScopeRef{Module: pid, Kind: "group", ID: uuid.New()}, RequireElevated: true}}
	uid := newUser(t, g.core)
	g.cookie, g.session, err = g.svc.CreateSession(ctx, g.core, auth.NewSession{UserID: uid, State: auth.StateActive}, auth.ReqMeta{})
	if err != nil {
		t.Fatal(err)
	}
	g.exec(t, `UPDATE core.sessions SET elevated_until=now()+interval '15 min' WHERE id_hash=$1`, g.session.IDHash)
	g.exec(t, `INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,$2,$3)`, g.intent.ServiceAccountID, g.intent.ServiceAccountID.String(), uid)
	g.dropPermissions(t, pid+":manage", pid+":runner")
	g.exec(t, `INSERT INTO core.permissions(code,module) VALUES('p2iso:manage','p2iso'),('p2iso:runner','p2iso') ON CONFLICT DO NOTHING`)
	g.exec(t, `INSERT INTO core.roles(id,name) VALUES($1,$2)`, g.role, g.role.String())
	g.exec(t, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES ($1,'p2iso:manage'),($1,'p2iso:runner')`, g.role)
	g.exec(t, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id) VALUES
 ('user',$1,$2,'p2iso','group',$3),('service_account',$4,$2,'p2iso','group',$3)`, uid, g.role, g.intent.Human.Scope.ID, g.intent.ServiceAccountID)
	return g
}

func (g *gateEnv) human(t *testing.T, fn func(context.Context, pgx.Tx) error) error {
	t.Helper()
	return g.humanAs(t, g.cookie, g.session, fn)
}

// humanAs runs fn in a plugin transaction on a POST request carrying the given user's cookie session.
func (g *gateEnv) humanAs(t *testing.T, cookie string, session *auth.Session, fn func(context.Context, pgx.Tx) error) error {
	t.Helper()
	req := httptest.NewRequest("POST", "https://host/api/v1/p2iso/write", nil)
	req.AddCookie(&http.Cookie{Name: g.svc.Cfg.CookieName, Value: cookie})
	req.Header.Set("Origin", "https://host")
	req.Header.Set("Csrf-Token", g.svc.CSRFToken(session))
	rec := httptest.NewRecorder()
	var result error
	entered := false
	g.svc.Middleware(g.mgr.WrapHTTP(pid, false, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		entered = true
		result = g.deps.Tx.WithTx(r.Context(), func(tx pgx.Tx) error { return fn(r.Context(), tx) })
	}))).ServeHTTP(rec, req)
	if !entered {
		t.Fatalf("guard refused request %d", rec.Code)
	}
	return result
}

// policies.step_up off: an intent with RequireElevated passes on a session that never re-authenticated, on the host
// and in core_api.human_require (the proof is written without require_elevated).
func TestHumanTransactionStepUpOff(t *testing.T) {
	g := newGate(t)
	g.svc.Cfg.StepUp = false
	g.exec(t, `UPDATE core.sessions SET elevated_until=NULL WHERE id_hash=$1`, g.session.IDHash)
	err := g.human(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Human.RequireInTx(ctx, tx, g.intent.Human)
		return err
	})
	if err != nil {
		t.Fatalf("RequireElevated with step-up off: %v", err)
	}
	g.svc.Cfg.StepUp = true
	err = g.human(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Human.RequireInTx(ctx, tx, g.intent.Human)
		return err
	})
	if !errors.Is(err, module.ErrReauthenticationRequired) {
		t.Fatalf("RequireElevated with step-up on, session not elevated: %v", err)
	}
}

func TestHumanTransactionGate(t *testing.T) {
	g := newGate(t)
	for _, name := range []string{"allowed", "scope", "actor", "permission", "session", "idle", "elevation", "owner", "logout"} {
		t.Run(name, func(t *testing.T) {
			row := uuid.New()
			want := module.ErrPermissionDenied
			err := g.human(t, func(ctx context.Context, tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `INSERT INTO p2iso.items(id,name) VALUES($1,'protected')`, row); err != nil {
					return err
				}
				i := g.intent.Human
				switch name {
				case "allowed":
					want = nil
				case "scope":
					i.Scope = &module.ScopeRef{Module: pid, Kind: "group", ID: uuid.New()}
				case "actor":
					ctx = module.WithActor(ctx, module.Actor{SubjectType: "user", ID: uuid.New(), Super: true})
				case "permission":
					g.exec(t, `DELETE FROM core.role_permissions WHERE role_id=$1 AND permission_code='p2iso:manage'`, g.role)
				case "session":
					g.exec(t, `UPDATE core.sessions SET expires_at=now() WHERE id_hash=$1`, g.session.IDHash)
				case "idle":
					g.exec(t, `UPDATE core.sessions SET last_seen_at=now()-interval '1 hour' WHERE id_hash=$1`, g.session.IDHash)
				case "elevation":
					want = module.ErrReauthenticationRequired
					g.exec(t, `INSERT INTO core.sessions(id_hash,user_id,state,expires_at,elevated_until) VALUES ($1,$2,'active',now()+interval '1 hour',now()+interval '1 hour')`, []byte(uuid.NewString()[:32]), g.session.UserID)
					g.exec(t, `UPDATE core.sessions SET elevated_until=clock_timestamp() WHERE id_hash=$1`, g.session.IDHash)
				case "owner":
					g.exec(t, `UPDATE core.users SET status='disabled' WHERE id=$1`, g.session.UserID)
				case "logout":
					g.exec(t, `DELETE FROM core.sessions WHERE id_hash=$1`, g.session.IDHash)
				}
				ref, err := g.deps.Human.RequireInTx(ctx, tx, i)
				if err == nil {
					if ref.UserID != g.session.UserID {
						t.Error("wrong trusted user")
					}
					// On the other ordering a revoker must wait until commit.
					lockErr := pgx.BeginFunc(ctx, g.core, func(other pgx.Tx) error {
						if _, err := other.Exec(ctx, "SET LOCAL lock_timeout='75ms'"); err != nil {
							return err
						}
						_, err := other.Exec(ctx, `DELETE FROM core.role_permissions WHERE role_id=$1 AND permission_code='p2iso:manage'`, g.role)
						return err
					})
					var pe *pgconn.PgError
					if !errors.As(lockErr, &pe) || pe.Code != "55P03" {
						t.Errorf("revoker did not wait: %v", lockErr)
					}
				}
				return err
			})
			if !errors.Is(err, want) {
				t.Fatalf("got %v want %v", err, want)
			}
			var stored bool
			if err := g.core.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM p2iso.items WHERE id=$1)`, row).Scan(&stored); err != nil || stored != (want == nil) {
				t.Fatalf("stored=%v err=%v", stored, err)
			}
			g.exec(t, `INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,'p2iso:manage') ON CONFLICT DO NOTHING`, g.role)
			g.exec(t, `UPDATE core.sessions SET last_seen_at=now(),expires_at=now()+interval '1 hour',elevated_until=now()+interval '15 min' WHERE id_hash=$1`, g.session.IDHash)
			g.exec(t, `UPDATE core.users SET status='active' WHERE id=$1`, g.session.UserID)
		})
	}
}

func clientCA(t *testing.T, g *gateEnv) *x509.CertPool {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "gate"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(72 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDer, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/ca.pem", cert, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/key.pem", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDer}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := g.svc.LoadMachineCA(dir+"/ca.pem", dir+"/key.pem"); err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM(cert)
	return roots
}

func TestMachineTransactionGate(t *testing.T) {
	g := newGate(t)
	roots := clientCA(t, g)
	intent := module.MachineIntent{Permission: pid + ":runner", RunnerID: g.intent.RunnerID, Scope: *g.intent.Human.Scope, Env: g.intent.Env, Protocol: g.intent.Protocol}
	var enrollment module.EnrollmentRef
	if err := g.human(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := g.deps.Machines.CreateEnrollmentInTx(ctx, tx, g.intent)
		return err
	}); !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("enrollment on HTTP replay route: %v", err)
	}
	enroll := func(revoke bool) {
		t.Helper()
		if err := g.human(t, func(ctx context.Context, tx pgx.Tx) error {
			ctx = actorctx.WithTransactionalReplay(ctx)
			if revoke {
				if err := g.deps.Machines.RevokeInTx(ctx, tx, g.intent); err != nil {
					return err
				}
			}
			var err error
			enrollment, err = g.deps.Machines.CreateEnrollmentInTx(ctx, tx, g.intent)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	enroll(false)
	if _, err := g.deps.DB.Exec(t.Context(), "SELECT token_hash FROM core.machine_credentials"); err == nil {
		t.Fatal("machine secret table accessible by plugin")
	}
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("credential exposed to plugin")
		}
		r, _, err := auth.MachineRoute(r, pid, pid+":runner")
		if err != nil {
			w.WriteHeader(403)
			return
		}
		ctx := r.Context()
		err = g.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
			i := intent
			switch r.URL.Query().Get("case") {
			case "wrong-scope":
				i.Scope.ID = uuid.New()
			case "wrong-runner":
				i.RunnerID = uuid.New()
			case "revoke":
				g.exec(t, `UPDATE core.machine_credentials SET revoked_at=now() WHERE runner_id=$1`, i.RunnerID)
			case "owner":
				g.exec(t, `UPDATE core.users SET status='disabled' WHERE id=$1`, g.session.UserID)
			}
			ref, err := g.deps.Machines.RequireInTx(ctx, tx, i)
			if err == nil && (ref.ServiceAccountID != g.intent.ServiceAccountID || ref.Scope != i.Scope || ref.RunnerID != i.RunnerID) {
				t.Error("wrong machine ref")
			}
			if err == nil && r.URL.Query().Get("case") == "locked" {
				lockErr := pgx.BeginFunc(ctx, g.core, func(other pgx.Tx) error {
					if _, err := other.Exec(ctx, "SET LOCAL lock_timeout='75ms'"); err != nil {
						return err
					}
					_, err := other.Exec(ctx, `UPDATE core.machine_credentials SET revoked_at=now() WHERE runner_id=$1`, i.RunnerID)
					return err
				})
				var pe *pgconn.PgError
				if !errors.As(lockErr, &pe) || pe.Code != "55P03" {
					t.Errorf("revocation must wait: %v", lockErr)
				}
			}
			return err
		})
		if err != nil {
			if !errors.Is(err, module.ErrPermissionDenied) {
				t.Error(err)
			}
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
	defer srv.Close()
	type response struct {
		Certificate string `json:"certificate_pem"`
		Token       string `json:"token"`
		Generation  int64  `json:"generation"`
	}
	call := func(path, token string, cert *tls.Certificate, body any, want int) response {
		t.Helper()
		data, _ := json.Marshal(body)
		req, err := http.NewRequestWithContext(t.Context(), "POST", srv.URL+"/api/v1/"+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		tr := srv.Client().Transport.(*http.Transport).Clone()
		defer tr.CloseIdleConnections()
		if cert != nil {
			tr.TLSClientConfig.Certificates = []tls.Certificate{*cert}
		}
		resp, err := (&http.Client{Transport: tr}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s: status %d want %d", path, resp.StatusCode, want)
		}
		var out response
		if want == 200 && body != nil {
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	csr := func() (map[string]any, *ecdsa.PrivateKey) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: intent.RunnerID.String()}}, key)
		if err != nil {
			t.Fatal(err)
		}
		return map[string]any{"plugin_id": pid, "runner_id": intent.RunnerID, "csr_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: raw}))}, key
	}
	credential := func(out response, key *ecdsa.PrivateKey) *tls.Certificate {
		leaf, _ := pem.Decode([]byte(out.Certificate))
		if leaf == nil || out.Token == "" {
			t.Fatal("missing leaf or token")
		}
		return &tls.Certificate{Certificate: [][]byte{leaf.Bytes}, PrivateKey: key}
	}
	const begin = "auth/machine-enrollments"
	const renew = "auth/machine-renewals"
	const run = "p2iso/claim?case="
	body, key := csr()
	g.exec(t, `UPDATE core.machine_credentials SET expires_at=now() WHERE runner_id=$1`, intent.RunnerID)
	call(begin, enrollment.Token, nil, body, 401)
	enroll(true)
	body["plugin_id"] = "other"
	call(begin, enrollment.Token, nil, body, 401)
	body["plugin_id"] = pid
	bad, _ := csr()
	bad["csr_pem"] = "invalid"
	call(begin, enrollment.Token, nil, bad, 401)
	first := call(begin, enrollment.Token, nil, body, 200)
	if first.Generation != enrollment.Generation {
		t.Fatal("unexpected generation")
	}
	call(begin, enrollment.Token, nil, body, 401)
	cert := credential(first, key)
	call(run, first.Token, nil, nil, 401)
	call(run+"wrong-scope", first.Token, cert, nil, 403)
	call(run+"wrong-runner", first.Token, cert, nil, 403)
	call(run+"locked", first.Token, cert, nil, 200)
	body, key = csr()
	call(renew, first.Token, cert, body, 401)
	g.exec(t, `UPDATE core.machine_credentials SET expires_at=now()+interval '11 hours' WHERE runner_id=$1`, intent.RunnerID)
	second := call(renew, first.Token, cert, body, 200)
	if second.Generation <= first.Generation {
		t.Fatal("generation must increase")
	}
	call(renew, first.Token, cert, body, 401)
	call(run, first.Token, cert, nil, 401)
	call(run, second.Token, cert, nil, 401)
	cert = credential(second, key)
	call(run, second.Token, cert, nil, 200)
	call(run+"revoke", second.Token, cert, nil, 403)
	call(run, second.Token, cert, nil, 401)
	enroll(true)
	body, key = csr()
	third := call(begin, enrollment.Token, nil, body, 200)
	cert = credential(third, key)
	// The renewal commits, but the runner loses the response. Its old
	// credential cannot retrieve or mint a replacement. Recovery requires
	// elevated revocation and enrollment even when the new pair is unused.
	g.exec(t, `UPDATE core.machine_credentials SET expires_at=now()+interval '11 hours' WHERE runner_id=$1`, intent.RunnerID)
	lostBody, _ := csr()
	_ = call(renew, third.Token, cert, lostBody, 200)
	call(renew, third.Token, cert, lostBody, 401)
	call(run, third.Token, cert, nil, 401)
	enroll(true)
	body, key = csr()
	recovered := call(begin, enrollment.Token, nil, body, 200)
	cert = credential(recovered, key)
	call(run, recovered.Token, cert, nil, 200)
	call(run+"owner", recovered.Token, cert, nil, 403)
	g.exec(t, `UPDATE core.users SET status='active' WHERE id=$1`, g.session.UserID)
	call(run, recovered.Token, cert, nil, 401)
}

// H2: a transient plugin state (circuit breaker, failed start, replica without the plugin during a rolling deploy,
// re-approval) blocks machine use through machine_require's active-plugin join but never retires credentials; only
// disabling the plugin or removing the machine_tx approval does.
func TestMachineCredentialsSurviveTransientPluginStates(t *testing.T) {
	g := newGate(t)
	runner := uuid.New()
	tokenHash := sha256.Sum256(runner[:])
	g.exec(t, `INSERT INTO core.machine_credentials (plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,
		env,protocol,generation,token_hash,expires_at)
		VALUES ($1,$2,$3,$4,'group',$5,'prod','1',nextval('core.machine_generation'),$6,now()+interval '1 day')`,
		pid, runner, g.intent.ServiceAccountID, g.session.UserID, g.intent.Human.Scope.ID, tokenHash[:])
	revoked := func() bool {
		t.Helper()
		var r bool
		if err := g.core.QueryRow(t.Context(), `SELECT revoked_at IS NOT NULL FROM core.machine_credentials WHERE runner_id=$1`, runner).Scan(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, state := range []string{"tripped", "failed", "missing", "pending_approval", "active"} {
		g.exec(t, `UPDATE core.plugins SET state=$2 WHERE id=$1`, pid, state)
		if revoked() {
			t.Fatalf("state %s retired the machine credential", state)
		}
	}
	g.exec(t, `UPDATE core.plugins SET approved_capabilities=approved_capabilities-'machine_tx' WHERE id=$1`, pid)
	if !revoked() {
		t.Fatal("removing the machine_tx approval must retire the credential")
	}
	g.exec(t, `UPDATE core.machine_credentials SET revoked_at=NULL WHERE runner_id=$1`, runner)
	g.exec(t, `UPDATE core.plugins SET approved_capabilities=approved_capabilities||'{"machine_tx":true}'::jsonb WHERE id=$1`, pid)
	g.exec(t, `UPDATE core.plugins SET enabled=false WHERE id=$1`, pid)
	if !revoked() {
		t.Fatal("disabling the plugin must retire the credential")
	}
}
