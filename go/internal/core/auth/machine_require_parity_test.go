package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/platform/db"
)

// ARC-09: the per-request machine authentication (machineAuthSQL, run by the auth middleware) against the
// require branch of core_api.machine_require (run in the plugin transaction for the proof the host writes after that
// authentication). Each condition is broken in turn on one fixture. machine_require is the authority and may refuse
// more, never less: a case where it accepts what machineAuthSQL refuses fails as a real divergence. Cases about the
// bearer token or the client certificate are absent: the proof carries neither, it exists only once the request
// authenticated. Intended differences carry a why.
func TestARC09_MachineAuthSQLMatchesMachineRequire(t *testing.T) {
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

	// The plugin role: core.plugin_caller() reads session_user, so the call runs under SET LOCAL SESSION
	// AUTHORIZATION (the test connects as a superuser, like the CI service container). Roles are cluster-wide: a
	// random name, dropped at the end.
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	role := "arc09_mreq_" + hex.EncodeToString(suffix)
	if _, err := pool.Exec(ctx, `CREATE ROLE `+role+` NOLOGIN`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DROP OWNED BY `+role)
		_, _ = pool.Exec(context.Background(), `DROP ROLE IF EXISTS `+role)
	})

	const plugin = "mreqp"
	user, sa, roleID, scope, runner := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	token, cert := sha256.Sum256([]byte("token")), sha256.Sum256([]byte("cert"))
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO core.plugins(id,enabled,state,version_installed,approved_capabilities_hash,approved_capabilities) VALUES($1,true,'active','1','h','{"machine_tx":true}')`, []any{plugin}},
		{`INSERT INTO core.plugin_grants(plugin_id,role_name,machine_tx) VALUES($1,$2,true)`, []any{plugin, role}},
		{`GRANT USAGE ON SCHEMA core_api TO ` + role, nil},
		{`GRANT EXECUTE ON FUNCTION core_api.machine_require(uuid) TO ` + role, nil},
		{`INSERT INTO core.users(id,email,status) VALUES($1,'mreq@x.test','active')`, []any{user}},
		{`INSERT INTO core.service_accounts(id,name,owner_user_id) VALUES($1,'mreq',$2)`, []any{sa, user}},
		{`INSERT INTO core.permissions(code,module) VALUES($1,$2)`, []any{plugin + ":runner", plugin}},
		{`INSERT INTO core.roles(id,name) VALUES($1,'mreq')`, []any{roleID}},
		{`INSERT INTO core.role_permissions(role_id,permission_code) VALUES($1,$2)`, []any{roleID, plugin + ":runner"}},
		{`INSERT INTO core.role_bindings(subject_type,subject_id,role_id,scope_module,scope_kind,scope_id) VALUES('service_account',$1,$2,$3,'group',$4)`, []any{sa, roleID, plugin, scope}},
		{`INSERT INTO core.machine_credentials(plugin_id,runner_id,service_account_id,owner_user_id,scope_kind,scope_id,env,protocol,generation,token_hash,certificate_hash,expires_at)
 VALUES($1,$2,$3,$4,'group',$5,'prod','1',nextval('core.machine_generation'),$6,$7,now()+interval '1 day')`, []any{plugin, runner, sa, user, scope, token[:], cert[:]}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, q.sql)
		}
	}
	var generation int64
	if err := pool.QueryRow(ctx, `SELECT generation FROM core.machine_credentials WHERE runner_id=$1`, runner).Scan(&generation); err != nil {
		t.Fatal(err)
	}

	// requireAccepts writes the proof the host writes for the authenticated credential and consumes it as the plugin.
	// The transaction is aborted afterwards either way (the caller rolls it back).
	requireAccepts := func(t *testing.T, tx pgx.Tx) bool {
		t.Helper()
		var txid int64
		if err := tx.QueryRow(ctx, `SELECT txid_current()`).Scan(&txid); err != nil {
			t.Fatal(err)
		}
		proof := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO core.machine_tx_proofs (id,plugin_id,transaction_id,action,runner_id,service_account_id,scope_kind,scope_id,env,protocol,generation,expires_at)
 VALUES ($1,$2,$3,'require',$4,$5,'group',$6,'prod','1',$7,clock_timestamp()+interval '15 seconds')`, proof, plugin, txid, runner, sa, scope, generation); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SET LOCAL SESSION AUTHORIZATION `+role); err != nil {
			t.Fatal(err)
		}
		var out uuid.UUID
		err := tx.QueryRow(ctx, `SELECT core_api.machine_require($1)`, proof).Scan(&out)
		var pe *pgconn.PgError
		switch {
		case err == nil:
			if out != runner {
				t.Fatalf("machine_require returned %s, want %s", out, runner)
			}
			return true
		case errors.As(err, &pe) && pe.Code == "42501":
			return false
		default:
			t.Fatalf("machine_require: %v", err)
			return false
		}
	}
	authAccepts := func(t *testing.T, tx pgx.Tx) bool {
		t.Helper()
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 `+machineAuthSQL+`) x`, token[:], cert[:]).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n > 0
	}

	cases := []struct {
		name          string
		sql           string
		keep          bool // keep revoked_at as the statement leaves it (the case is about revocation)
		auth, require bool // expected decisions
		why           string
	}{
		{name: "baseline accepted", auth: true, require: true},
		{name: "credential revoked", sql: `UPDATE core.machine_credentials SET revoked_at=now()`, keep: true},
		{name: "credential expired", sql: `UPDATE core.machine_credentials SET expires_at=now()-interval '1 second'`, keep: true},
		{name: "credential without a certificate", sql: `UPDATE core.machine_credentials SET certificate_hash=NULL`},
		{name: "credential rotated after authentication", sql: `UPDATE core.machine_credentials SET generation=nextval('core.machine_generation')`,
			auth: true, why: "the proof is bound to the generation the request authenticated; a rotation in between invalidates it"},
		{name: "plugin disabled", sql: `UPDATE core.plugins SET enabled=false`},
		{name: "plugin not active", sql: `UPDATE core.plugins SET state='tripped'`},
		{name: "approval dropped", sql: `UPDATE core.plugins SET approved_capabilities='{}'`},
		{name: "grant removed", sql: `UPDATE core.plugin_grants SET machine_tx=false`},
		{name: "service account disabled", sql: `UPDATE core.service_accounts SET status='disabled'`},
		{name: "owner differs from the account's", sql: `WITH u AS (INSERT INTO core.users(email,status) VALUES('o@x.test','active') RETURNING id)
 UPDATE core.service_accounts SET owner_user_id=(SELECT id FROM u)`},
		{name: "owner disabled", sql: `UPDATE core.users SET status='disabled'`},
		{name: "binding deleted", sql: `DELETE FROM core.role_bindings`},
		{name: "binding expired", sql: `UPDATE core.role_bindings SET expires_at=now()-interval '1 second'`},
		{name: "binding global", sql: `UPDATE core.role_bindings SET scope_module=NULL, scope_kind=NULL, scope_id=NULL`},
		{name: "binding in another scope", sql: `UPDATE core.role_bindings SET scope_id=gen_random_uuid()`},
		{name: "binding in another kind", sql: `UPDATE core.role_bindings SET scope_kind='other'`},
		{name: "binding in another module", sql: `UPDATE core.role_bindings SET scope_module='other'`},
		{name: "role lost the permission", sql: `DELETE FROM core.role_permissions`},
		{name: "permission global only", sql: `UPDATE core.permissions SET is_global_only=true`},
		{name: "permission of another module", sql: `UPDATE core.permissions SET module='other'`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if (c.auth != c.require) != (c.why != "") {
				t.Fatal("an intended difference needs a why, and only a difference may have one")
			}
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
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
			auth := authAccepts(t, tx)
			require := requireAccepts(t, tx)
			if require && !auth {
				t.Fatalf("REAL DIVERGENCE: machine_require accepts what machineAuthSQL refuses")
			}
			if auth != c.auth || require != c.require {
				t.Fatalf("machineAuthSQL=%v machine_require=%v, want %v/%v %s", auth, require, c.auth, c.require, c.why)
			}
		})
	}
}
