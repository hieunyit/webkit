package auth

import (
	"context"
	"crypto/sha256"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
)

// machineAuthSQL (per request) is the machineBindingSQL join rewritten for planning cost. Both must accept and reject
// the same credentials: each condition is broken in turn on the same fixture and the two queries must agree, and each
// broken condition must reject (so dropping its EXISTS group or filter from either query fails this test).
func TestMachineAuthSQLMatchesBinding(t *testing.T) {
	ctx := context.Background()
	pool, err := db.Connect(ctx, testdb.URL(t), 3)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	testdb.ResetCore(t, pool)
	sdb := stdlib.OpenDBFromPool(pool)
	defer sdb.Close()
	if _, err := pool.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS core`); err != nil {
		t.Fatal(err)
	}
	st, _ := database.NewStore(goose.DialectPostgres, "core.goose_db_version")
	locker, _ := lock.NewPostgresSessionLocker()
	p, err := goose.NewProvider("", sdb, migrations.Core(), goose.WithStore(st), goose.WithSessionLocker(locker), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}

	const plugin = "msqlp"
	user, sa, role, scope := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	token, cert := sha256.Sum256([]byte("token")), sha256.Sum256([]byte("cert"))
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO core.plugins(id,enabled,state,version_installed,approved_capabilities_hash,approved_capabilities) VALUES($1,true,'active','1','h','{"machine_tx":true}')`, []any{plugin}},
		{`INSERT INTO core.plugin_grants(plugin_id,role_name,machine_tx) VALUES($1,'msqlp_role',true)`, []any{plugin}},
		{`INSERT INTO core.users(id,email,status) VALUES($1,'msql@x.test','active')`, []any{user}},
		{`INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,'msql',$2)`, []any{sa, user}},
		{`INSERT INTO core.permissions(code,module) VALUES($1,$2)`, []any{plugin + ":runner", plugin}},
		{`INSERT INTO core.roles(id,name) VALUES($1,'msql')`, []any{role}},
		{`INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,$2)`, []any{role, plugin + ":runner"}},
		{`INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id) VALUES('service_account',$1,$2,$3,'group',$4)`, []any{sa, role, plugin, scope}},
		{`INSERT INTO core.machine_credentials(plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,env,protocol,generation,token_hash,certificate_hash,expires_at)
 VALUES($1,$2,$3,$4,'group',$5,'prod','1',nextval('core.machine_generation'),$6,$7,now()+interval '1 day')`, []any{plugin, uuid.New(), sa, user, scope, token[:], cert[:]}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, q.sql)
		}
	}

	accepts := func(tx pgx.Tx, sql string, tok, crt []byte) bool {
		t.Helper()
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 `+sql+`) x`, tok, crt).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
	other := sha256.Sum256([]byte("other"))
	cases := []struct {
		name string
		sql  string // run in a transaction that is rolled back; "" = only the arguments change
		tok  []byte
		crt  []byte
		keep bool // keep revoked_at as the statement leaves it (the case is about revocation)
	}{
		{name: "baseline accepted", tok: token[:], crt: cert[:]},
		{name: "unknown token", tok: other[:], crt: cert[:]},
		{name: "different certificate", tok: token[:], crt: other[:]},
		{name: "no certificate", tok: token[:], crt: nil},
		{name: "credential revoked", sql: `UPDATE core.machine_credentials SET revoked_at=now()`, tok: token[:], crt: cert[:], keep: true},
		{name: "credential expired", sql: `UPDATE core.machine_credentials SET expires_at=now()-interval '1 second'`, tok: token[:], crt: cert[:], keep: true},
		{name: "plugin disabled", sql: `UPDATE core.plugins SET enabled=false`, tok: token[:], crt: cert[:]},
		{name: "plugin not active", sql: `UPDATE core.plugins SET state='tripped'`, tok: token[:], crt: cert[:]},
		{name: "approval dropped", sql: `UPDATE core.plugins SET approved_capabilities='{}'`, tok: token[:], crt: cert[:]},
		{name: "grant removed", sql: `UPDATE core.plugin_grants SET machine_tx=false`, tok: token[:], crt: cert[:]},
		{name: "service account disabled", sql: `UPDATE core.service_accounts SET status='disabled'`, tok: token[:], crt: cert[:]},
		{name: "owner differs from the account's", sql: `WITH u AS (INSERT INTO core.users(email,status) VALUES('o@x.test','active') RETURNING id)
 UPDATE core.service_accounts SET owner_user_id=(SELECT id FROM u)`, tok: token[:], crt: cert[:]},
		{name: "owner disabled", sql: `UPDATE core.users SET status='disabled'`, tok: token[:], crt: cert[:]},
		{name: "binding deleted", sql: `DELETE FROM core.role_bindings`, tok: token[:], crt: cert[:]},
		{name: "binding expired", sql: `UPDATE core.role_bindings SET expires_at=now()-interval '1 second'`, tok: token[:], crt: cert[:]},
		{name: "binding in another scope", sql: `UPDATE core.role_bindings SET scope_id=gen_random_uuid()`, tok: token[:], crt: cert[:]},
		{name: "binding in another kind", sql: `UPDATE core.role_bindings SET scope_kind='other'`, tok: token[:], crt: cert[:]},
		{name: "role lost the permission", sql: `DELETE FROM core.role_permissions`, tok: token[:], crt: cert[:]},
		{name: "permission global only", sql: `UPDATE core.permissions SET is_global_only=true`, tok: token[:], crt: cert[:]},
		{name: "permission of another module", sql: `UPDATE core.permissions SET module='other'`, tok: token[:], crt: cert[:]},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if c.sql != "" {
				if _, err := tx.Exec(ctx, c.sql); err != nil {
					t.Fatal(err)
				}
			}
			if !c.keep { // a trigger retires the credential on disable; undo it so the condition itself has to reject
				if _, err := tx.Exec(ctx, `UPDATE core.machine_credentials SET revoked_at=NULL`); err != nil {
					t.Fatal(err)
				}
			}
			binding, auth := accepts(tx, machineBindingSQL, c.tok, c.crt), accepts(tx, machineAuthSQL, c.tok, c.crt)
			if binding != auth {
				t.Fatalf("machineBindingSQL accepts=%v, machineAuthSQL accepts=%v", binding, auth)
			}
			if want := c.name == "baseline accepted"; auth != want {
				t.Fatalf("accepts=%v, want %v", auth, want)
			}
		})
	}
}
