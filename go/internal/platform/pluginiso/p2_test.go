package pluginiso_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
)

const pid = "p2iso"

type fakePlugin struct{ module.Base }

func (fakePlugin) Name() string { return pid }
func (fakePlugin) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action(pid+".item.create", "Tạo", "Create").WithFields("name", "qty"),
		module.Action(pid+".item.note", "Ghi chú", "Note"), // unregistered fields: default rules
	}
}

func manifest() *module.PluginManifest {
	return &module.PluginManifest{ID: pid, Capabilities: module.Capabilities{
		AuditActions:  []string{pid + ".item.create", pid + ".item.note"},
		EventsPublish: []string{pid + ".item.*"},
		Jobs:          []string{pid + ".sync"},
		CoreRead:      []string{"users_public"},
		Secrets:       []string{pluginiso.EnvPrefix(pid) + "API_KEY"},
	}}
}

type subs map[string][]string

func (s subs) Subscriptions() map[string][]string { return s }
func (subs) Publish(context.Context, pgx.Tx, string, any) error {
	return errors.New("core events must not be used by a plugin")
}

type env struct {
	core   *pgxpool.Pool
	deps   module.Deps
	audit  *audit.Service
	b      *pluginiso.Builder
	getenv func(string) string
}

// setup migrates the core and a plugin schema (with a view that reads core.users), provisions the plugin role and
// builds the plugin Deps on its own pool.
func setup(t *testing.T) *env {
	t.Helper()
	return setupWith(t, nil)
}

// setupWith is setup with a tracer on the plugin pool (nil: none).
func setupWith(t *testing.T, tracer pgx.QueryTracer) *env {
	t.Helper()
	return setupMode(t, tracer, 0)
}

// setupMode is setupWith with the plugin pools' query exec mode (db.query_exec_mode; 0: the default).
func setupMode(t *testing.T, tracer pgx.QueryTracer, mode pgx.QueryExecMode) *env {
	t.Helper()
	core := connectDB(t)
	ctx := context.Background()
	testdb.DropSchemas(t, core, pid)
	sdb := stdlib.OpenDBFromPool(core)
	defer func() { _ = sdb.Close() }()
	fs := fstest.MapFS{"0001_init.sql": {Data: []byte(`-- +goose Up
CREATE TABLE ` + pid + `.items (id uuid PRIMARY KEY, name text NOT NULL, owner_email text NOT NULL DEFAULT '');
CREATE VIEW ` + pid + `.leak AS SELECT id, email FROM core.users;
`)}}
	if err := migrations.Up(ctx, sdb, pid, fs); err != nil {
		t.Fatal(err)
	}
	mainURL := testdb.URL(t)
	getenv := func(string) string { return "" }
	pw, err := pluginiso.Password(pid, "test", getenv)
	if err != nil {
		t.Fatal(err)
	}
	m := manifest()
	if err := pluginiso.Provision(ctx, core, pluginiso.GrantsFor(m, fakePlugin{}, 4), pw); err != nil {
		t.Fatal(err)
	}
	prepared(t, core, pid)
	am := audit.New()
	if err := am.SetRegistry(module.Registry{Modules: []module.Module{fakePlugin{}}}); err != nil {
		t.Fatal(err)
	}
	svc := am.Service()
	// the HMAC key every test on this shared DB uses: one audit chain across packages
	svc.DB, svc.HMACKey, svc.TamperEvidence, svc.ForwardEvents = core, []byte("testkit-audit-hmac-key-0123456789abcdef"), true, true
	b := pluginiso.New(pluginiso.Config{MainURL: mainURL, DeployEnv: "test", Getenv: getenv, Tracer: tracer, QueryExecMode: mode})
	t.Cleanup(func() { _ = b.Close(ctx) })
	d, err := b.Build(ctx, pid, m, 4, module.Deps{DB: core, Audit: svc,
		Events: subs{pid + ".item.created": {"p2iso.listener"}, "core.audit.recorded": {"audit.forward"}}})
	if err != nil {
		t.Fatal(err)
	}
	return &env{core: core, deps: d, audit: svc, b: b, getenv: getenv}
}

// prepared (A2) writes the core.plugins row plugins.Manager.Prepare writes before Init for the first install of an
// isolated plugin (enabled, active, approved = its provisioned grants) and reconciles the plugin role's core_api
// privileges, as the core does before any plugin code runs. Without it the database approves nothing.
func prepared(t *testing.T, core *pgxpool.Pool, id string) {
	t.Helper()
	ctx := context.Background()
	if _, err := core.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash,
		approved_capabilities)
		SELECT g.plugin_id, true, 'active', '1.0.0', 'test', jsonb_build_object('core_read', to_jsonb(g.core_read),
		       'audit_actions', to_jsonb(g.audit_actions), 'events_publish', to_jsonb(g.events_publish),
		       'jobs', to_jsonb(g.jobs), 'notify', g.notify, 'resources', to_jsonb(array_remove(g.prefixes, g.plugin_id)))
		  FROM core.plugin_grants g WHERE g.plugin_id = $1
		ON CONFLICT (id) DO UPDATE SET enabled = true, state = 'active', approved_capabilities_hash = 'test',
		  approved_capabilities = EXCLUDED.approved_capabilities`, id); err != nil {
		t.Fatal(err)
	}
	if err := pluginiso.ApplyCoreAPI(ctx, core, id); err != nil {
		t.Fatal(err)
	}
}

func connectDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }()
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	return pool
}

func newUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(), `INSERT INTO core.users (id, email, name) VALUES ($1, $2, 'T')`, id, id.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	return id
}

func headSeq(t *testing.T, e *env) int64 {
	t.Helper()
	var n int64
	if err := e.core.QueryRow(context.Background(), `SELECT last_seq FROM core.audit_chain_head`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// verifySince runs the core VerifyChain and fails on any mismatch of a row appended after start: the chain of the
// shared test database also holds rows other packages wrote with other keys.
func verifySince(t *testing.T, e *env, start int64) {
	t.Helper()
	res, err := e.audit.VerifyChain(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.HeadSeq <= start {
		t.Fatalf("no chained row appended (head %d, start %d)", res.HeadSeq, start)
	}
	for _, m := range res.Mismatches {
		// the first new row's link to pre-existing rows depends on what other packages left (their tamper tests)
		if m.Seq == start+1 && m.Reason == "prev_hash_mismatch" {
			continue
		}
		if m.Seq > start && m.Reason != "chain_head_mismatch" {
			t.Errorf("chain row %d written by the plugin does not verify: %s", m.Seq, m.Reason)
		}
	}
}

func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func mustDenied(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected permission denied, got nil", what)
	}
	if c := pgCode(err); c != "42501" && !errors.Is(err, module.ErrPermissionDenied) {
		t.Fatalf("%s: expected 42501, got %v", what, err)
	}
}

func TestP_P2_PluginRoleCannotReachCore(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	p := e.deps.DB

	var who, sp string
	if err := p.QueryRow(ctx, `SELECT current_user, current_setting('search_path')`).Scan(&who, &sp); err != nil {
		t.Fatal(err)
	}
	if who != pluginiso.RoleName(pid) || !strings.HasPrefix(sp, pid) || !strings.Contains(sp, "core_api") {
		t.Fatalf("session = %s, search_path = %s", who, sp)
	}
	for _, q := range []string{
		`SELECT count(*) FROM core.users`,
		`SELECT count(*) FROM core.audit_events`,
		`SELECT count(*) FROM core.plugin_grants`,
		`INSERT INTO core.role_bindings (id) VALUES (gen_random_uuid())`,
		`UPDATE core.users SET is_super_admin = true`,
		`DELETE FROM core.audit_events`,
		`SELECT * FROM core.plugin_caller()`,
		`SELECT count(*) FROM ` + pid + `.leak`,       // a view a plugin migration wrote over core.users runs as the plugin
		`SELECT count(*) FROM core_api.groups_public`, // not declared in core_read
		`INSERT INTO core_api.users_public VALUES (gen_random_uuid(), 'x', 'active')`,
		`CREATE TABLE ` + pid + `.ddl (id int)`, // no DDL from the pod
		`CREATE TABLE public.ddl (id int)`,
	} {
		_, err := p.Exec(ctx, q)
		mustDenied(t, q, err)
	}
	// SET ROLE / RESET ROLE / SET SESSION AUTHORIZATION give nothing.
	conn, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	for _, q := range []string{`SET ROLE webkit`, `SET ROLE webkit_app`, `SET SESSION AUTHORIZATION webkit`} {
		if _, err := conn.Exec(ctx, q); err == nil {
			t.Fatalf("%s succeeded", q)
		}
	}
	if _, err := conn.Exec(ctx, `RESET ROLE`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `RESET SESSION AUTHORIZATION`); err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(ctx, `SELECT count(*) FROM core.users`)
	mustDenied(t, "after RESET ROLE", err)
	if err := conn.QueryRow(ctx, `SELECT current_user`).Scan(&who); err != nil || who != pluginiso.RoleName(pid) {
		t.Fatalf("after RESET: %s %v", who, err)
	}

	// What it may do: its own tables, the declared view.
	uid := newUser(t, e.core)
	if _, err := p.Exec(ctx, `INSERT INTO items (id, name) VALUES ($1, 'a')`, uuid.New()); err != nil {
		t.Fatal(err)
	}
	u, err := e.deps.Users.Get(ctx, uid)
	if err != nil || u.ID != uid || u.Email != "" {
		t.Fatalf("users_public: %+v %v", u, err)
	}
	// The pool refuses a DSN that is not the plugin role.
	if err := pluginiso.CheckSession(ctx, e.core, pid); err == nil {
		t.Fatal("CheckSession accepted the core pool")
	}
}

// appendRaw calls core_api.audit_append directly, the way plugin code bypassing Deps.Audit could (P7: the function
// only queues; the entry MAC is the plugin's guess).
func appendRaw(ctx context.Context, tx pgx.Tx, action string, changes string, mac []byte) error {
	_, err := tx.Exec(ctx, `SELECT core_api.audit_append($1,now(),'user',$2,NULL,$3,'item',NULL,NULL,NULL,NULL,
		'success',$4::jsonb,'',NULL,'',NULL,'','','','',false,$5)`, uuid.New(), uuid.New(), action, changes, mac)
	return err
}

// drain chains the queued plugin audit entries (the app does it after each plugin transaction, P7).
func drain(t *testing.T, e *env) {
	t.Helper()
	if _, err := e.audit.DrainPlugin(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestP_P2_AuditAppendChecks(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	start := headSeq(t, e)
	try := func(name string, fn func(tx pgx.Tx) error) error {
		t.Helper()
		return pgx.BeginFunc(ctx, e.deps.DB, fn)
	}
	mac := make([]byte, 32)
	cases := []struct {
		name, action, changes string
		code                  string
	}{
		{"other prefix", "rbac.role.created", `{}`, "42501"},
		{"core prefix", "user.updated", `{}`, "42501"},
		{"undeclared own action", pid + ".item.delete", `{}`, "42501"},
		{"forbidden key", pid + ".item.create", `{"name":"a","password":"x"}`, "22023"},
		{"nested forbidden key", pid + ".item.note", `{"before":{"api_key":"x"}}`, "22023"},
		{"field outside allowlist", pid + ".item.create", `{"owner_email":"a@b.c"}`, "22023"},
		{"free-form object on unregistered action", pid + ".item.note", `{"blob":{"a":{"b":1}}}`, "22023"},
	}
	for _, c := range cases {
		err := try(c.name, func(tx pgx.Tx) error {
			return appendRaw(ctx, tx, c.action, c.changes, mac)
		})
		if pgCode(err) != c.code {
			t.Errorf("%s: got %v, want SQLSTATE %s", c.name, err, c.code)
		}
	}
	// P7: the chain head is not reachable any more, and a well-formed entry queued with raw SQL (forged actor, a MAC the
	// plugin cannot compute) is dropped by the core, never chained.
	if err := try("head", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `SELECT * FROM core_api.audit_chain_head()`)
		return err
	}); err == nil {
		t.Fatal("core_api.audit_chain_head is still callable")
	}
	var forged uuid.UUID
	if err := try("forged", func(tx pgx.Tx) error {
		forged = uuid.New()
		_, err := tx.Exec(ctx, `SELECT core_api.audit_append($1,now(),'user',$2,NULL,$3,'item',$4,NULL,NULL,NULL,
			'success','{}'::jsonb,'',NULL,'',NULL,'','','','',false,$5)`, uuid.New(), uuid.New(), pid+".item.create", forged, mac)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var reported []string
	e.audit.OnForged = func(p string) { reported = append(reported, p) }
	drain(t, e)
	e.audit.OnForged = nil
	var n int
	if err := e.core.QueryRow(ctx, `SELECT (SELECT count(*) FROM core.audit_events WHERE target_id = $1) +
		(SELECT count(*) FROM core.audit_plugin_pending WHERE target_id = $1)`, forged).Scan(&n); err != nil || n != 0 || len(reported) != 1 || reported[0] != pid {
		t.Fatalf("forged entry: rows=%d err=%v reported=%v", n, err, reported)
	}
	// Through Deps.Audit: another module's action is refused by the database too.
	err := try("deps", func(tx pgx.Tx) error {
		return e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: "rbac.role.created"})
	})
	if pgCode(err) != "42501" {
		t.Errorf("Deps.Audit rbac.*: %v", err)
	}
	// Redaction keeps the allowlist semantics: owner_email and the secret are dropped, the row is written, module = id.
	var id uuid.UUID
	if err := try("redact", func(tx pgx.Tx) error {
		id = uuid.New()
		return e.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: pid + ".item.create", TargetType: "item", TargetID: id,
			Changes: map[string]any{"name": "n", "owner_email": "a@b.c", "token": "t", "after": map[string]any{"qty": 2, "secret": 1}}})
	}); err != nil {
		t.Fatal(err)
	}
	drain(t, e)
	var mod, changes string
	if err := e.core.QueryRow(ctx, `SELECT module, changes::text FROM core.audit_events WHERE target_id = $1`, id).Scan(&mod, &changes); err != nil {
		t.Fatal(err)
	}
	if mod != pid || strings.Contains(changes, "owner_email") || strings.Contains(changes, "secret") || strings.Contains(changes, "token") ||
		!strings.Contains(changes, `"qty"`) {
		t.Fatalf("module=%s changes=%s", mod, changes)
	}
	// The forwarder outbox got core.audit.recorded for it.
	var fwd int
	if err := e.core.QueryRow(ctx, `SELECT count(*) FROM core.outbox_events o JOIN core.event_deliveries d ON d.event_id = o.id
		JOIN core.audit_events a ON a.id::text = o.data->>'id'
		WHERE o.type = 'core.audit.recorded' AND a.target_id = $1 AND d.subscription = 'audit.forward'`, id).Scan(&fwd); err != nil || fwd != 1 {
		t.Fatalf("forward outbox: %d %v", fwd, err)
	}
	// The whole chain, plugin rows included, verifies with the core's key.
	verifySince(t, e, start)
}

func TestP_P2_EventsAndJobsPrefixChecked(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	tx := func(fn func(tx pgx.Tx) error) error { return pgx.BeginFunc(ctx, e.deps.DB, fn) }
	for _, typ := range []string{"core.user.created", "rbac.role.updated", "other.item.created", pid + "x.item.created", pid + ".other"} {
		err := tx(func(t pgx.Tx) error { return e.deps.Events.Publish(ctx, t, typ, map[string]any{"a": 1}) })
		if pgCode(err) != "42501" {
			t.Errorf("publish %s: %v", typ, err)
		}
	}
	for _, name := range []string{"auth.cleanup", "jobs.retention", pid + ".undeclared"} {
		err := tx(func(t pgx.Tx) error { return e.deps.Jobs.Enqueue(ctx, t, module.EnqueueRequest{Name: name}) })
		if pgCode(err) != "42501" {
			t.Errorf("enqueue %s: %v", name, err)
		}
	}
	// Raw SQL with a forged module is ignored: module is the caller's id.
	if err := tx(func(t pgx.Tx) error {
		if err := e.deps.Events.Publish(ctx, t, pid+".item.created", map[string]any{"id": 1}); err != nil {
			return err
		}
		return e.deps.Jobs.Enqueue(ctx, t, module.EnqueueRequest{Name: pid + ".sync", Key: "k1", Payload: map[string]int{"n": 1}})
	}); err != nil {
		t.Fatal(err)
	}
	var src, sub, jmod string
	if err := e.core.QueryRow(ctx, `SELECT o.source, d.subscription FROM core.outbox_events o JOIN core.event_deliveries d ON d.event_id = o.id
		WHERE o.type = $1 ORDER BY o.created_at DESC LIMIT 1`, pid+".item.created").Scan(&src, &sub); err != nil {
		t.Fatal(err)
	}
	if err := e.core.QueryRow(ctx, `SELECT module FROM core.jobs WHERE name = $1 AND dedupe_key = 'k1'`, pid+".sync").Scan(&jmod); err != nil {
		t.Fatal(err)
	}
	if src != pid || sub != "p2iso.listener" || jmod != pid {
		t.Fatalf("source=%s sub=%s job module=%s", src, sub, jmod)
	}
	// Dedupe still works through the function (returns NULL, no error).
	if err := e.deps.Jobs.Enqueue(ctx, nil, module.EnqueueRequest{Name: pid + ".sync", Key: "k1"}); err != nil {
		t.Fatal(err)
	}
	_, _ = e.core.Exec(ctx, `DELETE FROM core.jobs WHERE name = $1`, pid+".sync")
}

func TestP_P2_DataAndAuditAtomic(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	start := headSeq(t, e)
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := e.core.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	insert := func(action string, fail bool) (uuid.UUID, error) {
		id := uuid.New()
		_, err := module.Write(ctx, e.deps, func(tx pgx.Tx) (uuid.UUID, *module.Change, error) {
			if _, err := tx.Exec(ctx, `INSERT INTO items (id, name) VALUES ($1, 'w')`, id); err != nil {
				return uuid.Nil, nil, err
			}
			if fail {
				return uuid.Nil, nil, errors.New("handler failed after the insert")
			}
			return id, &module.Change{Audit: module.AuditEntry{Action: action, TargetType: "item", TargetID: id,
				Changes: map[string]any{"name": "w"}}, Event: pid + ".item.created", Data: map[string]any{"id": id}}, nil
		})
		return id, err
	}
	// commit: row + audit + event
	id, err := insert(pid+".item.create", false)
	if err != nil {
		t.Fatal(err)
	}
	drain(t, e)
	if count(`SELECT count(*) FROM `+pid+`.items WHERE id = $1`, id) != 1 || count(`SELECT count(*) FROM core.audit_events WHERE target_id = $1`, id) != 1 ||
		count(`SELECT count(*) FROM core.outbox_events WHERE type = $1 AND data->>'id' = $2`, pid+".item.created", id.String()) != 1 {
		t.Fatal("commit did not write row + audit + event together")
	}
	// rollback by the handler
	id, err = insert(pid+".item.create", true)
	if err == nil || count(`SELECT count(*) FROM `+pid+`.items WHERE id = $1`, id) != 0 {
		t.Fatalf("handler error: %v", err)
	}
	// rollback by the audit write (undeclared action): the row goes too
	id, err = insert(pid+".item.purge", false)
	if err == nil || count(`SELECT count(*) FROM `+pid+`.items WHERE id = $1`, id) != 0 || count(`SELECT count(*) FROM core.audit_events WHERE target_id = $1`, id) != 0 {
		t.Fatalf("audit refusal did not roll the row back: %v", err)
	}
	verifySince(t, e, start)
}

func TestP_P2_ProvisionIdempotentAndIsolated(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	pw, _ := pluginiso.Password(pid, "test", e.getenv)
	// Re-provisioning (every migrate) keeps working and narrows grants: drop core_read.
	m := manifest()
	m.Capabilities.CoreRead = nil
	if err := pluginiso.Provision(ctx, e.core, pluginiso.GrantsFor(m, fakePlugin{}, 4), pw); err != nil {
		t.Fatal(err)
	}
	_, err := e.deps.DB.Exec(ctx, `SELECT count(*) FROM core_api.users_public`)
	mustDenied(t, "users_public after revoke", err)
	// A membership someone added is removed by the next provisioning.
	if _, err := e.core.Exec(ctx, `GRANT webkit_app TO `+pluginiso.RoleName(pid)); err != nil {
		t.Fatal(err)
	}
	if err := pluginiso.CheckSession(ctx, e.deps.DB, pid); err == nil {
		t.Fatal("CheckSession accepted a role that is a member of webkit_app")
	}
	if err := pluginiso.Provision(ctx, e.core, pluginiso.GrantsFor(manifest(), fakePlugin{}, 4), pw); err != nil {
		t.Fatal(err)
	}
	if err := pluginiso.CheckSession(ctx, e.deps.DB, pid); err != nil {
		t.Fatal(err)
	}
	// Bad grants are refused before touching the database.
	bad := pluginiso.GrantsFor(manifest(), fakePlugin{}, 4)
	bad.Resources = []string{"user"}
	if err := pluginiso.Provision(ctx, e.core, bad, pw); err == nil {
		t.Fatal("resource named like a core prefix accepted")
	}
	if err := pluginiso.Provision(ctx, e.core, pluginiso.GrantsFor(manifest(), fakePlugin{}, 4), "short"); err == nil {
		t.Fatal("short password accepted")
	}
}

func TestP_P2_PasswordAndURL(t *testing.T) {
	none := func(string) string { return "" }
	if _, err := pluginiso.Password("inv", "production", none); !errors.Is(err, pluginiso.ErrNoPassword) {
		t.Fatalf("production without secret: %v", err)
	}
	if _, err := pluginiso.Password("inv", "", none); !errors.Is(err, pluginiso.ErrNoPassword) {
		t.Fatalf("unset deploy env without secret: %v", err)
	}
	env := map[string]string{"WEBKIT_PLUGIN_INV_DB_PASSWORD": "s3cret-0123456789abcdef"}
	u, err := pluginiso.URL("inv", "postgres://app:p@db:5432/webkit?sslmode=require&options=-csearch_path%3Dcore", "production",
		func(k string) string { return env[k] })
	if err != nil || !strings.HasPrefix(u, "postgres://webkit_plugin_inv:s3cret-0123456789abcdef@db:5432/webkit?") ||
		!strings.Contains(u, "sslmode=require") || strings.Contains(u, "options") {
		t.Fatalf("url = %s, %v", u, err)
	}
	env["WEBKIT_PLUGIN_INV_DB_URL"] = "postgres://webkit_app:x@db/webkit"
	if _, err := pluginiso.URL("inv", "postgres://app:p@db/webkit", "production", func(k string) string { return env[k] }); err == nil {
		t.Fatal("DB_URL logging in as another role accepted")
	}
	a, _ := pluginiso.Password("inv", "dev", none)
	b, _ := pluginiso.Password("inv", "dev", none)
	c, _ := pluginiso.Password("other", "dev", none)
	if a == "" || a != b || a == c {
		t.Fatal("dev-derived passwords must be stable and per plugin")
	}
}

func TestP_P2_Secrets(t *testing.T) {
	env := map[string]string{"WEBKIT_PLUGIN_INV_API_KEY": "k", "WEBKIT_PLUGIN_INV_DB_PASSWORD": "p", "WEBKIT_KEYS_AUDIT_HMAC": "h"}
	s := pluginiso.Secrets{ID: "inv", Declared: []string{"WEBKIT_PLUGIN_INV_API_KEY", "WEBKIT_PLUGIN_INV_DB_PASSWORD"},
		Getenv: func(k string) string { return env[k] }}
	if v, err := s.Get("WEBKIT_PLUGIN_INV_API_KEY"); err != nil || v != "k" {
		t.Fatal(v, err)
	}
	if v, err := s.Get("API_KEY"); err != nil || v != "k" {
		t.Fatal(v, err)
	}
	for _, n := range []string{"WEBKIT_KEYS_AUDIT_HMAC", "WEBKIT_PLUGIN_INV_DB_PASSWORD", "WEBKIT_PLUGIN_OTHER_API_KEY", "../KEYS"} {
		if _, err := s.Get(n); !errors.Is(err, module.ErrSecretNotDeclared) {
			t.Errorf("%s: %v", n, err)
		}
	}
}

func TestProductionPluginOverrideRequiresVerifiedTLS(t *testing.T) {
	for _, tc := range []struct {
		env, mode string
		wantErr   bool
	}{
		{"production", "require", true},
		{"prod", "verify-full", false},
		{"test", "disable", false},
	} {
		t.Run(tc.env, func(t *testing.T) {
			getenv := func(name string) string {
				if name == pluginiso.URLEnv("inv") {
					return "postgres://webkit_plugin_inv:p@db/webkit?sslmode=" + tc.mode
				}
				return ""
			}
			_, err := pluginiso.URL("inv", "", tc.env, getenv)
			if (err != nil) != tc.wantErr {
				t.Fatalf("URL returned %v, want error %v", err, tc.wantErr)
			}
		})
	}
}

// Review3: an unknown deploy env is production for TLS purposes (fail closed), so a plugin DB_URL without verify-full is
// refused.
func TestP_P2_URLUnknownDeployEnvRequiresVerifiedTLS(t *testing.T) {
	env := map[string]string{"WEBKIT_PLUGIN_INV_DB_URL": "postgres://webkit_plugin_inv:x@db/webkit?sslmode=disable"}
	get := func(k string) string { return env[k] }
	if _, err := pluginiso.URL("inv", "postgres://app:p@db/webkit", "prodution", get); err == nil {
		t.Fatal("unknown deploy env accepted a plugin DB_URL without verified TLS")
	}
	if _, err := pluginiso.URL("inv", "postgres://app:p@db/webkit", "dev", get); err != nil {
		t.Fatalf("dev must still accept it: %v", err)
	}
}
