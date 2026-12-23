package privacy

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

// cor01Tx opens a transaction on WEBKIT_TEST_DB that the test rolls back: anonymize-copy rewrites the whole database,
// which other tests share, so nothing of it may be committed.
func cor01Tx(t *testing.T) pgx.Tx {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 2)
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
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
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

// TestCOR01_AnonymizeCopyRemovesEveryCredentialAndPII seeds every table that holds a credential or personal data of
// a user (catalog: migrations 202612010002_auth, 007_dataio, 202612111850, 202612290400, 202612290503..0505), runs the
// core part of anonymize-copy twice, then checks that the tables are empty, the password no longer verifies, and that
// the seeded marker (in the email and name) is found in no text, jsonb, array or bytea column of schema core.
func TestCOR01_AnonymizeCopyRemovesEveryCredentialAndPII(t *testing.T) {
	tx := cor01Tx(t)
	ctx := context.Background()
	marker := "cor01x" + strings.ReplaceAll(uuid.NewString()[:13], "-", "")
	email := marker + "@example.com"
	name := "Nguyen " + marker
	uid, other := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", strings.Fields(sql)[2], err)
		}
	}
	h32 := func() []byte { b := uuid.New(); return append(b[:], b[:]...) }
	future := time.Now().Add(time.Hour)
	pluginID := "cor01p" + marker[6:14]
	exec(`INSERT INTO core.users (id, email, name, status) VALUES ($1,$2,$3,'active'), ($4,$5,'Other','active')`,
		uid, email, name, other, "other-"+marker+"@example.com")
	const origHash = "$argon2id$v=19$m=65536,t=1,p=4$c2FsdHNhbHRzYWx0c2FsdA$aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g"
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
	if err := tx.QueryRow(ctx, `SELECT nextval('core.machine_generation')`).Scan(&gen); err != nil {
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

	core := &recordingAnonymizer{kind: "core_rows"}
	plug := &recordingAnonymizer{kind: "plugin_rows"}
	anons := []CopyAnonymizer{{Module: "app", Provider: core}, {Module: "plug", Provider: plug, Plugin: true}}
	var users []uuid.UUID
	for run := 1; run <= 2; run++ { // a second run is harmless
		st, us, err := anonymizeCopyTx(ctx, tx, anons)
		if err != nil {
			t.Fatalf("run %d: %v", run, err)
		}
		users = us
		if run == 1 && (st.MachineCredentialsDeleted != 1 || st.TxProofsDeleted != 2 || st.PasswordsInvalidated < 1 ||
			st.IdentitiesScrubbed < 1 || st.ImportRowsDeleted < 1 || st.ModuleAnonymizersRun != 1) {
			t.Fatalf("stats %+v", *st)
		}
		if run == 2 && (st.MachineCredentialsDeleted != 0 || st.TokensDeleted != 0 || st.PasswordsInvalidated != 0) {
			t.Fatalf("second run deleted again: %+v", *st)
		}
	}
	for _, tbl := range cor01Emptied {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM core.`+tbl).Scan(&n); err != nil || n != 0 {
			t.Errorf("core.%s: %d rows left (%v)", tbl, n, err)
		}
	}
	var hash, status, subject, linkEmail string
	if err := tx.QueryRow(ctx, `SELECT c.password_hash, u.status FROM core.credentials c JOIN core.users u ON u.id=c.user_id WHERE c.user_id=$1`, uid).Scan(&hash, &status); err != nil {
		t.Fatal(err)
	}
	if hash == origHash || strings.HasPrefix(hash, "$argon2id$") || status != "active" { // COR-Q1: status kept
		t.Fatalf("password_hash=%q status=%q", hash, status)
	}
	if err := tx.QueryRow(ctx, `SELECT subject, email_at_link FROM core.identities WHERE user_id=$1`, uid).Scan(&subject, &linkEmail); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(subject, "staging-") || !strings.HasSuffix(linkEmail, "@staging.invalid") {
		t.Fatalf("identity not scrubbed: %q %q", subject, linkEmail)
	}
	// Module providers ran for every user of the copy, the seeded ones included; plugin providers are left for
	// anonymizeCopyPlugins.
	if core.users[uid] != 2 || core.users[other] != 2 || len(core.users) != len(users) || len(plug.users) != 0 {
		t.Fatalf("module anonymizer calls: %d users, %d listed, plugin %d", len(core.users), len(users), len(plug.users))
	}
	if left := cor01Find(t, tx, marker); len(left) > 0 {
		t.Fatalf("marker %s still in: %s", marker, strings.Join(left, ", "))
	}
}

// cor01Find returns the core columns (text-like, jsonb, arrays, bytea) holding needle.
func cor01Find(t *testing.T, tx pgx.Tx, needle string) []string {
	t.Helper()
	ctx := context.Background()
	rows, err := tx.Query(ctx, `SELECT c.table_name, c.column_name, c.data_type FROM information_schema.columns c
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
		q := fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM ONLY %s WHERE %s)`, pgx.Identifier{"core", c.table}.Sanitize(), expr)
		if err := tx.QueryRow(ctx, q, needle).Scan(&hit); err != nil {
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
