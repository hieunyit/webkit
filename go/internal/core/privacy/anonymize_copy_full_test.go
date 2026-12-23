package privacy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

// cor01Emptied are the tables anonymize-copy must leave empty (COR-01 acceptance).
var cor01Emptied = []string{
	"mfa_factors", "webauthn_credentials", "recovery_codes", "known_devices", "password_resets", "invitations",
	"email_changes", "api_tokens", "scim_tokens", "machine_credentials", "machine_tx_proofs", "human_tx_proofs",
	"import_rows", "imports", "exports_chunks", "exports", "sessions", "jobs", "outbox_events", "event_deliveries",
	"notifications", "idempotency_keys", "rate_limits", "auth_throttle", "audit_plugin_pending", "audit_plugin_quarantine",
}

// cor01DB creates a database of its own next to WEBKIT_TEST_DB (<name>_<suffix>), migrated, and drops it after the
// test: anonymize-copy rewrites every row of the database, which must not touch the rows other tests share.
func cor01DB(t *testing.T, suffix string) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := pgx.Identifier{strings.TrimPrefix(u.Path, "/") + "_" + suffix}.Sanitize()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	for _, s := range []string{`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`, `CREATE DATABASE ` + name} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	t.Cleanup(func() {
		c, err := pgx.Connect(context.Background(), dsn)
		if err == nil {
			_, _ = c.Exec(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
			_ = c.Close(context.Background())
		}
	})
	u.Path = "/" + strings.TrimPrefix(u.Path, "/") + "_" + suffix
	pool, err := db.Connect(ctx, u.String(), 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	err = migrations.Up(ctx, sdb, "core", migrations.Core())
	_ = sdb.Close()
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

// recordingAnonymizer is a module.AnonymizeProvider that records the users it was called for.
type recordingAnonymizer struct {
	kind  string
	fail  error
	users map[uuid.UUID]int
}

func (r *recordingAnonymizer) Kind() string { return r.kind }
func (r *recordingAnonymizer) AnonymizeUser(_ context.Context, _ pgx.Tx, id uuid.UUID) error {
	if r.fail != nil {
		return r.fail
	}
	if r.users == nil {
		r.users = map[uuid.UUID]int{}
	}
	r.users[id]++
	return nil
}

const origHash = "$argon2id$v=19$m=65536,t=1,p=4$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g"

type cor01Fixture struct {
	marker     string
	uid, other uuid.UUID
}

// cor01Seed fills every table that holds a credential or personal data of a user (catalog: migrations
// 202612010002_auth, 007_dataio, 202612111850, 202612290400, 202612290503..0505). The marker is in the email and name.
func cor01Seed(t *testing.T, pool *pgxpool.Pool) cor01Fixture {
	t.Helper()
	ctx := context.Background()
	marker := "cor01x" + strings.ReplaceAll(uuid.NewString()[:13], "-", "")
	email := marker + "@example.com"
	name := "Nguyen " + marker
	uid, other := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", strings.Fields(sql)[2], err)
		}
	}
	h32 := func() []byte { b := uuid.New(); return append(b[:], b[:]...) }
	future := time.Now().Add(time.Hour)
	pluginID := "cor01p" + marker[6:14]
	exec(`INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,$3,'active'), ($4,$5,'Other','active')`,
		uid, email, name, other, "other-"+marker+"@example.com")
	exec(`INSERT INTO core.credentials (user_id, password_hash) VALUES ($1,$2)`, uid, origHash)
	fid := uuid.New()
	exec(`INSERT INTO core.mfa_factors (id,user_id,type,label,secret_enc,key_version) VALUES ($1,$2,'webauthn',$3,'\x01',1)`, fid, uid, email)
	exec(`INSERT INTO core.webauthn_credentials (factor_id,credential_id,credential) VALUES ($1,$2,jsonb_build_object('user',$3::text))`, fid, h32(), email)
	exec(`INSERT INTO core.recovery_codes (user_id,code_hash) VALUES ($1,$2)`, uid, h32())
	exec(`INSERT INTO core.known_devices (user_id,fingerprint) VALUES ($1,$2)`, uid, h32())
	exec(`INSERT INTO core.password_resets (user_id,kind,token_hash,expires_at) VALUES ($1,'reset',$2,$3)`, uid, h32(), future)
	exec(`INSERT INTO core.invitations (user_id,token_hash,expires_at) VALUES ($1,$2,$3)`, uid, h32(), future)
	exec(`INSERT INTO core.email_changes (user_id,new_email,token_hash,expires_at) VALUES ($1,$2,$3,$4)`, uid, "new-"+email, h32(), future)
	exec(`INSERT INTO core.api_tokens (owner_type,owner_id,name,token_hash,expires_at) VALUES ('user',$1,$2,$3,$4)`, uid, email, h32(), future)
	exec(`INSERT INTO core.scim_tokens (name,token_hash,expires_at) VALUES ($1,$2,$3)`, email, h32(), future)
	exec(`INSERT INTO core.sessions (id_hash,user_id,state,expires_at,ip,user_agent) VALUES ($1,$2,'active',$3,'203.0.113.9',$4)`, h32(), uid, future, marker)
	exec(`INSERT INTO core.login_events (user_id,ip,user_agent) VALUES ($1,'203.0.113.9',$2)`, uid, marker)
	exec(`INSERT INTO core.user_privacy_keys (user_id,key_material) VALUES ($1,$2)`, uid, []byte(marker))
	exec(`INSERT INTO core.identities (user_id,provider_id,issuer,subject,email_at_link) VALUES ($1,'oidc','https://idp.example',$2,$2)`, uid, email)
	// machine_tx (PR #89) and human_tx proofs
	exec(`INSERT INTO core.plugins (id,enabled,version_installed,approved_capabilities_hash,approved_capabilities) VALUES ($1,true,'1','h','{}')`, pluginID)
	said := uuid.New()
	exec(`INSERT INTO core.service_accounts (id,name,owner_user_id) VALUES ($1,'cor01-sa',$2)`, said, uid)
	var gen int64
	if err := pool.QueryRow(ctx, `SELECT nextval('core.machine_generation')`).Scan(&gen); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO core.machine_credentials (plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,env,protocol,generation,token_hash,certificate_hash,expires_at)
		VALUES ($1,$2,$3,$4,'site',$2,'prod','https',$5,$6,$7,$8)`, pluginID, uuid.New(), said, uid, gen, h32(), h32(), future)
	exec(`INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,token_hash,expires_at)
		VALUES ($1,$2,1,'require',$1,$3,'site',$1,'prod','https',$4,$5,$6)`, uuid.New(), pluginID, said, gen, h32(), future)
	exec(`INSERT INTO core.human_tx_proofs (id,plugin_id,transaction_id,user_id,session_id_hash,permission,require_elevated,expires_at)
		VALUES ($1,$2,1,$3,$4,'x:write',false,$5)`, uuid.New(), pluginID, uid, h32(), future)
	// dataio
	imp, exp := uuid.New(), uuid.New()
	exec(`INSERT INTO core.imports (id,kind,mode,created_by,expires_at,filename) VALUES ($1,'users','create_only',$2,$3,$4)`, imp, uid, future, marker+".csv")
	exec(`INSERT INTO core.import_rows (import_id,line,status,raw_data) VALUES ($1,1,'create',jsonb_build_object('email',$2::text,'name',$3::text))`, imp, email, name)
	exec(`INSERT INTO core.exports (id,kind,format,created_by,expires_at,filename,file_data) VALUES ($1,'users','csv',$2,$3,$4,$5)`, exp, uid, future, marker+".csv", []byte(email))
	exec(`INSERT INTO core.exports_chunks (export_id,seq,data) VALUES ($1,0,$2)`, exp, []byte(email+","+name))
	// queues and caches
	exec(`INSERT INTO core.jobs (id,name,payload) VALUES ($1,'notify.email',jsonb_build_object('to',$2::text))`, uuid.New(), email)
	ev := uuid.New()
	exec(`INSERT INTO core.outbox_events (id,type,data) VALUES ($1,'user.created',jsonb_build_object('email',$2::text))`, ev, email)
	exec(`INSERT INTO core.event_deliveries (event_id,subscription,last_error) VALUES ($1,'cor01',$2)`, ev, email)
	exec(`INSERT INTO core.notifications (id,user_id,type,body) VALUES ($1,$2,'x',jsonb_build_object('vi',$3::text))`, uuid.New(), uid, name)
	exec(`INSERT INTO core.idempotency_keys (caller_key,key,fingerprint,status,expires_at,response_body) VALUES ($1,$1,'\x00','completed',$2,$3)`, marker, future, []byte(email))
	exec(`INSERT INTO core.rate_limits (scope,key,window_seconds) VALUES ('login',$1,60)`, email)
	exec(`INSERT INTO core.auth_throttle (scope,key) VALUES ('login',$1)`, email)
	for _, tbl := range []string{"audit_plugin_pending", "audit_plugin_quarantine"} {
		exec(`INSERT INTO core.`+tbl+` (id,plugin_id,occurred_at,actor_type,action,result,changes,entry_mac,ip,user_agent,actor_name,actor_email)
			VALUES ($1,$2,now(),'user','x.y','success','{}','\x00','203.0.113.9',$3,$4,$5)`, uuid.New(), pluginID, marker, name, email)
	}

	return cor01Fixture{marker: marker, uid: uid, other: other}
}

func cor01Count(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM core.`+table).Scan(&n); err != nil {
		t.Fatalf("%s: %v", table, err)
	}
	return n
}

func cor01State(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(context.Background(), `SELECT coalesce((SELECT value->>'state' FROM core.system_settings WHERE key='anonymize_copy.state'),'')`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestCOR01_AnonymizeCopyRemovesEveryCredentialAndPII runs anonymize-copy twice on a seeded database of its own, then
// checks that the tables are empty, the password no longer verifies, the status is kept, every provider ran for every
// user, the state marker is complete, and that the seeded marker is found in no text, jsonb, array or bytea column
// of schema core.
func TestCOR01_AnonymizeCopyRemovesEveryCredentialAndPII(t *testing.T) {
	pool := cor01DB(t, "cor01full")
	ctx := context.Background()
	fx := cor01Seed(t, pool)
	core := &recordingAnonymizer{kind: "core_rows"}
	plug := &recordingAnonymizer{kind: "plugin_rows"}
	ptx := &fakeTx{}
	opts := AnonymizeCopyOptions{Anonymizers: []CopyAnonymizer{{Module: "app", Provider: core}, {Module: "plug", Provider: plug, Plugin: true, Tx: ptx}}}
	for run := 1; run <= 2; run++ { // a second run is harmless
		st, err := AnonymizeCopyWith(ctx, pool, opts)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		if st.State != CopyStateComplete || cor01State(t, pool) != CopyStateComplete {
			t.Fatalf("run %d: state %q / %q", run, st.State, cor01State(t, pool))
		}
		if run == 1 && (st.UsersAnonymized != 2 || st.MachineCredentialsDeleted != 1 || st.TxProofsDeleted != 2 || st.PasswordsInvalidated != 1 ||
			st.IdentitiesScrubbed != 1 || st.ImportRowsDeleted != 1 || st.AuditQuarantineDeleted != 1 || st.ModuleAnonymizersRun != 1 || st.PluginAnonymizersRun != 1) {
			t.Fatalf("stats %+v", *st)
		}
		if run == 2 && (st.MachineCredentialsDeleted != 0 || st.TokensDeleted != 0 || st.PasswordsInvalidated != 0) {
			t.Fatalf("second run deleted again: %+v", *st)
		}
	}
	for _, tbl := range cor01Emptied {
		if n := cor01Count(t, pool, tbl); n != 0 {
			t.Errorf("core.%s: %d rows left", tbl, n)
		}
	}
	var hash, status, subject, linkEmail string
	if err := pool.QueryRow(ctx, `SELECT c.password_hash, u.status FROM core.credentials c JOIN core.users u ON u.id=c.user_id WHERE c.user_id=$1`, fx.uid).Scan(&hash, &status); err != nil {
		t.Fatal(err)
	}
	if hash == origHash || strings.HasPrefix(hash, "$argon2id$") || status != "active" { // COR-Q1: status kept
		t.Fatalf("password_hash=%q status=%q", hash, status)
	}
	if err := pool.QueryRow(ctx, `SELECT subject, email_at_link FROM core.identities WHERE user_id=$1`, fx.uid).Scan(&subject, &linkEmail); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(subject, "staging-") || !strings.HasSuffix(linkEmail, "@staging.invalid") {
		t.Fatalf("identity not scrubbed: %q %q", subject, linkEmail)
	}
	for _, r := range []*recordingAnonymizer{core, plug} {
		if len(r.users) != 2 || r.users[fx.uid] != 2 || r.users[fx.other] != 2 {
			t.Fatalf("%s provider calls: %v", r.kind, r.users)
		}
	}
	if ptx.calls != 2 {
		t.Fatalf("plugin transactions: %d", ptx.calls)
	}
	if left := cor01Find(t, pool, fx.marker); len(left) > 0 {
		t.Fatalf("marker %s still in: %s", fx.marker, strings.Join(left, ", "))
	}
}

// B2.3 / COR-01: a failing module AnonymizeProvider rolls the whole core transaction back: every credential and
// personal value is still there and no state marker is written.
func TestCOR01_AnonymizeCopyProviderFailureRollsBackCore(t *testing.T) {
	pool := cor01DB(t, "cor01rb")
	fx := cor01Seed(t, pool)
	before := map[string]int{}
	for _, tbl := range cor01Emptied {
		if before[tbl] = cor01Count(t, pool, tbl); before[tbl] == 0 {
			t.Fatalf("seed left core.%s empty", tbl)
		}
	}
	plug := &recordingAnonymizer{kind: "plugin_rows"}
	opts := AnonymizeCopyOptions{Anonymizers: []CopyAnonymizer{
		{Module: "app", Provider: &recordingAnonymizer{kind: "rows", fail: errors.New("provider broke")}},
		{Module: "plug", Provider: plug, Plugin: true, Tx: &fakeTx{}},
	}}
	st, err := AnonymizeCopyWith(context.Background(), pool, opts)
	if err == nil || !strings.Contains(err.Error(), "rolled back") || !strings.Contains(err.Error(), "app.rows") {
		t.Fatalf("want a rolled back error naming the provider, got %v", err)
	}
	if st.State != "" || cor01State(t, pool) != "" || len(plug.users) != 0 {
		t.Fatalf("state %q / %q, plugin calls %d", st.State, cor01State(t, pool), len(plug.users))
	}
	for tbl, n := range before {
		if got := cor01Count(t, pool, tbl); got != n {
			t.Errorf("core.%s: %d rows, want %d", tbl, got, n)
		}
	}
	if left := cor01Find(t, pool, fx.marker); len(left) < 5 {
		t.Fatalf("marker found in only %v: the core changes were not rolled back", left)
	}
}

// COR-01 review: a plugin failure after the core commit leaves anonymize_copy.state=partial; a re-run that succeeds
// turns it complete.
func TestCOR01_AnonymizeCopyPartialUntilPluginsSucceed(t *testing.T) {
	pool := cor01DB(t, "cor01part")
	ctx := context.Background()
	fx := cor01Seed(t, pool)
	bad := &recordingAnonymizer{kind: "rows", fail: errors.New("plugin db down")}
	opts := AnonymizeCopyOptions{Anonymizers: []CopyAnonymizer{{Module: "plug", Provider: bad, Plugin: true, Tx: &fakeTx{}}}}
	st, err := AnonymizeCopyWith(ctx, pool, opts)
	if err == nil || !strings.Contains(err.Error(), "plug") || st.State != CopyStatePartial || cor01State(t, pool) != CopyStatePartial {
		t.Fatalf("want partial: err=%v state=%q/%q", err, st.State, cor01State(t, pool))
	}
	if n := cor01Count(t, pool, "machine_credentials"); n != 0 { // the core part is committed
		t.Fatalf("core not committed: %d machine credentials", n)
	}
	bad.fail = nil
	if st, err = AnonymizeCopyWith(ctx, pool, opts); err != nil || st.State != CopyStateComplete || cor01State(t, pool) != CopyStateComplete {
		t.Fatalf("re-run: err=%v state=%q", err, cor01State(t, pool))
	}
	if bad.users[fx.uid] != 1 {
		t.Fatalf("plugin provider calls: %v", bad.users)
	}
}

// COR-01 review: a login that may not delete core.audit_plugin_quarantine (webkit_app) fails the run before anything
// commits, unless AllowQuarantineLeft accepts the rows left.
func TestCOR01_AnonymizeCopyQuarantineLeftNeedsConsent(t *testing.T) {
	pool := cor01DB(t, "cor01q")
	ctx := context.Background()
	fx := cor01Seed(t, pool)
	asApp := func(opts AnonymizeCopyOptions) (*AnonymizeCopyStats, error) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SET LOCAL ROLE webkit_app`); err != nil {
			t.Skipf("webkit_app role unavailable: %v", err)
		}
		// webkit_app cannot scrub audit_pii (the privacy role does) and the seed wrote none; it must not reach it.
		st, _, err := anonymizeCopyTx(ctx, tx, opts)
		return st, err
	}
	if _, err := asApp(AnonymizeCopyOptions{}); err == nil || !strings.Contains(err.Error(), "--allow-quarantine-left") {
		t.Fatalf("want a quarantine refusal, got %v", err)
	}
	st, err := asApp(AnonymizeCopyOptions{AllowQuarantineLeft: true})
	if err != nil || st.AuditQuarantineSkipped != 1 || st.AuditQuarantineDeleted != 0 {
		t.Fatalf("allowed run: %+v %v", st, err)
	}
	if left := cor01Find(t, pool, fx.marker); len(left) == 0 {
		t.Fatal("both runs were rolled back: the marker must still be there")
	}
}

// cor01Find returns the core columns (text-like, jsonb, arrays, bytea) holding needle.
func cor01Find(t *testing.T, q *pgxpool.Pool, needle string) []string {
	t.Helper()
	ctx := context.Background()
	rows, err := q.Query(ctx, `SELECT c.table_name, c.column_name, c.data_type FROM information_schema.columns c
		JOIN information_schema.tables t ON t.table_schema = c.table_schema AND t.table_name = c.table_name
		WHERE c.table_schema = 'core' AND t.table_type = 'BASE TABLE'
		  AND (c.data_type IN ('text','character varying','character','jsonb','json','bytea','ARRAY') OR c.udt_name = 'citext')`)
	if err != nil {
		t.Fatal(err)
	}
	type col struct{ table, column, typ string }
	var cols []col
	for rows.Next() {
		var c col
		if err := rows.Scan(&c.table, &c.column, &c.typ); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	rows.Close()
	if len(cols) < 50 {
		t.Fatalf("only %d columns scanned", len(cols))
	}
	var found []string
	for _, c := range cols {
		expr := fmt.Sprintf(`strpos(%s::text, $1) > 0`, pgx.Identifier{c.column}.Sanitize())
		if c.typ == "bytea" {
			expr = fmt.Sprintf(`position(convert_to($1, 'UTF8') in %s) > 0`, pgx.Identifier{c.column}.Sanitize())
		}
		var hit bool
		sql := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM ONLY %s WHERE %s)`, pgx.Identifier{"core", c.table}.Sanitize(), expr)
		if err := q.QueryRow(ctx, sql, needle).Scan(&hit); err != nil {
			t.Fatalf("%s.%s: %v", c.table, c.column, err)
		}
		if hit {
			found = append(found, c.table+"."+c.column)
		}
	}
	return found
}

// fakeTx is a module.TxRunner that runs fn without a database.
type fakeTx struct{ calls int }

func (f *fakeTx) WithTx(_ context.Context, fn func(pgx.Tx) error) error { f.calls++; return fn(nil) }

// COR-01: plugin providers run for every user on the plugin's own TxRunner; a failing plugin, or one without a pool,
// is named in the error while the others still run.
func TestCOR01_AnonymizeCopyPluginsReportFailures(t *testing.T) {
	users := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	ok, bad := &recordingAnonymizer{kind: "rows"}, &recordingAnonymizer{kind: "rows", fail: errors.New("boom")}
	tOK, tBad := &fakeTx{}, &fakeTx{}
	anons := []CopyAnonymizer{
		{Module: "core_mod", Provider: &recordingAnonymizer{kind: "core"}}, // runs in the core tx, not here
		{Module: "plug_bad", Provider: bad, Plugin: true, Tx: tBad},
		{Module: "plug_nopool", Provider: &recordingAnonymizer{kind: "rows"}, Plugin: true},
		{Module: "plug_ok", Provider: ok, Plugin: true, Tx: tOK},
	}
	st := &AnonymizeCopyStats{}
	err := anonymizeCopyPlugins(context.Background(), users, anons, st)
	if err == nil || !strings.Contains(err.Error(), "plug_bad") || !strings.Contains(err.Error(), "plug_nopool") || strings.Contains(err.Error(), "plug_ok") {
		t.Fatalf("error must name the failed plugins only: %v", err)
	}
	if len(ok.users) != len(users) || tOK.calls != 1 || st.PluginAnonymizersRun != 1 {
		t.Fatalf("healthy plugin: %d users, %d tx, stats %d", len(ok.users), tOK.calls, st.PluginAnonymizersRun)
	}
	if err := anonymizeCopyPlugins(context.Background(), users, anons[3:], &AnonymizeCopyStats{}); err != nil {
		t.Fatal(err)
	}
}

// COR-01: CopyAnonymizers hands plugin providers the plugin pool and keeps module providers in the core transaction.
func TestCOR01_CopyAnonymizersSplitsPlugins(t *testing.T) {
	m := New()
	core, plug, nopool := &recordingAnonymizer{kind: "a"}, &recordingAnonymizer{kind: "b"}, &recordingAnonymizer{kind: "c"}
	if err := m.SetRegistry(module.Registry{Extensions: []module.NamedExtensions{
		{Module: "app", Extensions: module.Extensions{Anonymize: []module.AnonymizeProvider{core}}},
		{Module: "plug", Extensions: module.Extensions{Anonymize: []module.AnonymizeProvider{plug}}},
		{Module: "plug2", Extensions: module.Extensions{Anonymize: []module.AnonymizeProvider{nopool}}},
	}}); err != nil {
		t.Fatal(err)
	}
	tr := &fakeTx{}
	m.SetPluginTx(func(mod string) (module.TxRunner, bool) {
		switch mod {
		case "plug":
			return tr, true
		case "plug2":
			return nil, true
		}
		return nil, false
	})
	got := m.CopyAnonymizers()
	if len(got) != 3 || got[0].Plugin || got[0].Tx != nil || !got[1].Plugin || got[1].Tx != tr || !got[2].Plugin || got[2].Tx != nil {
		t.Fatalf("%+v", got)
	}
}
