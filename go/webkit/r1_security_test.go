package webkit

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
)

func testDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	return dsn
}

func dbUser(t *testing.T, d module.Deps) (u string) {
	t.Helper()
	if err := d.DB.QueryRow(context.Background(), `SELECT current_user::text`).Scan(&u); err != nil {
		t.Fatal(err)
	}
	return u
}

// TestR_1_TrustedOnlyWhenApproved (R-H1): an installed isolated plugin whose plugin.yaml is flipped to
// `isolation: trusted` keeps its own role for migrations and Deps and waits for an approval; the committed snapshot
// makes it trusted; the recorded approval of exactly that manifest keeps it trusted in a later build without the
// snapshot; another manifest change takes it back to isolated.
func TestR_1_TrustedOnlyWhenApproved(t *testing.T) {
	const id, role = "r1flip", "webkit_plugin_r1flip"
	who := func(n string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE r1flip.who" + n + " AS SELECT current_user::text AS u;\n")}
	}
	mk := func(extra string, versions ...string) *r1Plugin {
		p := &r1Plugin{id: id, manifest: r1Manifest(id, "tier: light\n"+extra), mig: fstest.MapFS{}}
		for _, v := range versions {
			p.mig["0000"+v+"_x.sql"] = who(v)
		}
		return p
	}
	r1DropSchemas(t, id)
	ctx := context.Background()
	start := func(p *r1Plugin, snapshot bool, ids ...string) *p5Env {
		return p5DBAppWith(t, func(a *App) {
			if snapshot {
				a.PluginGitApprovals(r1Snapshot(t, p))
			}
		}, ids, p)
	}
	check := func(step string, e *p5Env, p *r1Plugin, table, wantState string, wantTrusted bool) {
		t.Helper()
		defer e.app.Close()
		if st := e.app.pm().State(id); st != wantState {
			t.Fatalf("%s: state %s, want %s", step, st, wantState)
		}
		var migrated, me string
		if err := e.app.Pool().QueryRow(ctx, `SELECT u, current_user::text FROM r1flip.`+table).Scan(&migrated, &me); err != nil {
			t.Fatal(err)
		}
		want := role
		if wantTrusted {
			want = me
		}
		if migrated != want {
			t.Fatalf("%s: migrations ran as %s, want %s", step, migrated, want)
		}
		if u := dbUser(t, p.deps); u != want {
			t.Fatalf("%s: Deps.DB runs as %s, want %s", step, u, want)
		}
		if p.deps.DB == e.app.Pool() {
			t.Fatalf("%s: the plugin got the core pool", step)
		}
		run, ok := e.app.pluginTx(id)
		if !ok || run == nil {
			t.Fatalf("%s: no pluginTx", step)
		}
		if err := run.WithTx(ctx, func(tx pgx.Tx) error { return tx.QueryRow(ctx, `SELECT current_user::text`).Scan(&me) }); err != nil || me != want {
			t.Fatalf("%s: pluginTx runs as %s, want %s (%v)", step, me, want, err)
		}
	}
	p := mk("", "1")
	check("installed isolated", start(p, false, id), p, "who1", "enabled", false)
	p = mk("isolation: trusted\n", "1", "2")
	check("flipped without approval", start(p, false), p, "who2", "pending_approval", false)
	p = mk("isolation: trusted\n", "1", "2", "3")
	check("committed snapshot", start(p, true), p, "who3", "enabled", true)
	p = mk("isolation: trusted\n", "1", "2", "3", "4")
	check("recorded approval", start(p, false), p, "who4", "enabled", true)
	p = mk("isolation: trusted\ncapabilities:\n  audit_actions: [\"r1flip.*\"]\n", "1", "2", "3", "4", "5")
	check("changed again", start(p, false), p, "who5", "pending_approval", false)

	// First install of an unapproved trusted plugin: nothing is approved by default.
	r1DropSchemas(t, id)
	p = mk("isolation: trusted\n", "1")
	e := start(p, false, id)
	if n := e.count(`SELECT count(*)::int FROM core.plugins WHERE id = 'r1flip' AND approved_capabilities_hash = '' AND state = 'pending_approval'`); n != 1 {
		t.Fatal("a first install of an unapproved trusted plugin must wait for an approval")
	}
	check("first install", e, p, "who1", "pending_approval", false)
}

// TestR_1_UnapprovedTrustedMigrationCannotTouchCore (R-H1, the attack): DDL on schema core in an unapproved trusted
// plugin's migration is refused by the plugin guard and changes nothing.
func TestR_1_UnapprovedTrustedMigrationCannotTouchCore(t *testing.T) {
	const id = "r1evil"
	r1DropSchemas(t, id)
	p5Keys(t)
	t.Setenv("WEBKIT_DB_URL", testDSN(t))
	cfg, err := config.Load("../../webkit.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := &r1Plugin{id: id, manifest: r1Manifest(id, "isolation: trusted\n"), mig: fstest.MapFS{"00001_x.sql": {Data: []byte(
		"-- +goose Up\nCREATE TABLE r1evil.t (id int);\nALTER TABLE core.groups ADD COLUMN r1_evil int;\n")}}}
	app := New(cfg)
	app.UsePlugin(p)
	app.installCore()
	if err := app.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if _, err := app.Pool().Exec(ctx, `DELETE FROM core.plugins WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := app.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "core") {
		t.Fatalf("migrate: %v", err)
	}
	var n int
	if err := app.Pool().QueryRow(ctx, `SELECT count(*)::int FROM information_schema.columns WHERE table_schema = 'core'
		AND table_name = 'groups' AND column_name = 'r1_evil'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("core.groups was altered: %d %v", n, err)
	}
}

// TestR_1_TrustedPluginCannotStarveCorePool (R-M1): a trusted plugin that holds every connection it can get waits on
// its own pool (the tier's db_pool); the core pool is untouched, and the connection plan counts the pool.
func TestR_1_TrustedPluginCannotStarveCorePool(t *testing.T) {
	const id = "r1hog"
	r1DropSchemas(t, id)
	p := &r1Plugin{id: id, manifest: r1Manifest(id, "isolation: trusted\ntier: light\n")}
	e := p5DBAppWith(t, func(a *App) { a.PluginGitApprovals(r1Snapshot(t, p)) }, []string{id}, p)
	ctx := context.Background()
	want := int32(e.app.pm().Get(id).Limits.DBPool)
	if got := p.deps.DB.Config().MaxConns; got != want || want != 2 {
		t.Fatalf("trusted pool: max_conns %d, tier db_pool %d, want 2", got, want)
	}
	before := e.app.Pool().Stat().AcquiredConns()
	for range want {
		c, err := p.deps.DB.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Release()
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if err := p.deps.Tx.WithTx(short, func(pgx.Tx) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a trusted plugin got a connection above its db_pool: %v", err)
	}
	if after := e.app.Pool().Stat().AcquiredConns(); after > before+1 { // a background poll of the core may hold one
		t.Fatalf("the plugin's connections came from the core pool: %d -> %d", before, after)
	}
	e.coreHealthy("while a trusted plugin holds its whole pool")
	b, err := e.app.connBudget(ctx)
	if err != nil || b.PluginPools[id] != 2 || b.TrustedPool != 2 || b.RoleTotal() != b.Replicas*(b.CorePool+b.Listen+2) {
		t.Fatalf("connection plan: %+v %v", b, err)
	}
}

// TestR_1_PluginReadFollowsState (wave R review, Low): the plugin_read grant is gone while the reader or the target is
// tripped, failed or pending approval, and Trip() itself removes it.
func TestR_1_PluginReadFollowsState(t *testing.T) {
	ctx := context.Background()
	exp := &r1Plugin{id: "r1src", manifest: r1Manifest("r1src", "capabilities:\n  exports: [summary]\n"), mig: fstest.MapFS{
		"00001_init.sql": {Data: []byte("-- +goose Up\nCREATE VIEW r1src_api.summary AS SELECT 7 AS n;\n")}}}
	rd := &r1Plugin{id: "r1dst", manifest: r1Manifest("r1dst", "requires: [r1src]\ncapabilities:\n  plugin_read: [r1src.summary]\n")}
	ids := []string{"r1src", "r1dst"}
	r1DropSchemas(t, ids...)
	e := p5DBApp(t, ids, exp, rd)
	can := func(step string, want bool) {
		t.Helper()
		var n int
		err := rd.deps.DB.QueryRow(ctx, `SELECT n FROM r1src_api.summary`).Scan(&n)
		if want && err != nil || !want && sqlState(err) != "42501" {
			t.Fatalf("%s: readable want %v, got %v", step, want, err)
		}
	}
	can("active", true)
	for _, id := range []string{"r1dst", "r1src"} {
		if err := e.app.pm().Trip(ctx, id, "test"); err != nil {
			t.Fatal(err)
		}
		can(id+" tripped", false)
		if w := e.action(id, "enable"); w.Code != 200 {
			t.Fatalf("enable %s: %d %s", id, w.Code, w.Body)
		}
		can(id+" enabled again", true)
		for _, st := range []string{"failed", "pending_approval", "tripped", "missing"} {
			apply := func(state string) {
				if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET state = $2 WHERE id = $1`, id, state); err != nil {
					t.Fatal(err)
				}
				if _, err := e.app.Pool().Exec(ctx, `SELECT core.plugin_read_apply()`); err != nil {
					t.Fatal(err)
				}
			}
			apply(st)
			can(id+" "+st, false)
			apply("active")
			can(id+" active", true)
		}
	}
}

// TestR_1_PluginRowDataStaysOutOfCoreLogs (R-H2): Postgres puts the failing row of a plugin table in the DETAIL of a
// constraint error; neither the core logger nor the problem response carries it.
func TestR_1_PluginRowDataStaysOutOfCoreLogs(t *testing.T) {
	ctx := context.Background()
	r1DropSchemas(t, "r1log")
	conn, err := pgx.Connect(ctx, testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	g := uuid.New()
	if _, err := tx.Exec(ctx, `CREATE SCHEMA r1log; CREATE TABLE r1log.t (secret text, g uuid NOT NULL REFERENCES core.groups(id) ON DELETE SET NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.groups (id, name) VALUES ($1, $2)`, g, "r1log-"+g.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO r1log.t VALUES ('TOPSECRET', $1)`, g); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `DELETE FROM core.groups WHERE id = $1`, g)
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || !strings.Contains(pe.Detail, "TOPSECRET") {
		t.Fatalf("expected a DETAIL with the row: %#v", err)
	}
	var buf bytes.Buffer
	l := log.New(&buf, "debug")
	l.Error("delete failed", "err", err, "wrapped", errors.Join(errors.New("iam"), err))
	l.Error("delete failed", "pg", *pe)
	w := httptest.NewRecorder()
	apierr.Write(w, httptest.NewRequest("DELETE", "/api/v1/groups/x", nil), err)
	for where, s := range map[string]string{"log": buf.String(), "response": w.Body.String()} {
		if strings.Contains(s, "TOPSECRET") {
			t.Errorf("plugin row data in the %s: %s", where, s)
		}
	}
	if !strings.Contains(buf.String(), "23502") {
		t.Errorf("the SQLSTATE must stay: %s", buf.String())
	}
}

// TestR_1_UnapprovedTrustedInitHasNoCapability (external review #7, 1.1): the first Init of a trusted plugin nobody
// approved runs before plugins.Sync; it must already find every capability withheld, in the database and in Go.
func TestR_1_UnapprovedTrustedInitHasNoCapability(t *testing.T) {
	const id = "r1unap"
	r1DropSchemas(t, id)
	users := -1
	var pubErr error
	p := &r1Plugin{id: id, manifest: r1Manifest(id, "isolation: trusted\ncapabilities:\n  core_read: [users_public]\n  events_publish: [\"r1unap.*\"]\n")}
	p.onInit = func(ctx context.Context, d module.Deps) error {
		if err := d.DB.QueryRow(ctx, `SELECT count(*)::int FROM core_api.users_public`).Scan(&users); err != nil {
			return err
		}
		_, pubErr = d.DB.Exec(ctx, `SELECT core_api.publish_event(gen_random_uuid(), 'r1unap.x', '{}')`)
		return nil
	}
	e := p5DBApp(t, []string{id}, p)
	if st := e.app.pm().State(id); st != "pending_approval" {
		t.Fatalf("state %s", st)
	}
	if users != 0 || sqlState(pubErr) != "42501" {
		t.Fatalf("Init read %d users, publish: %v", users, pubErr)
	}
	if c := e.app.pm().Capabilities(id); len(c.CoreRead)+len(c.EventsPublish)+len(c.Routes) != 0 {
		t.Fatalf("effective capabilities %+v", c)
	}
}

// TestR_1_LegacyApprovalNotCarriedToNewManifest (external review #7, 3.3): an approval stored before P7 hashes the
// capabilities alone. It is carried over for the same installed version of an isolated plugin, never for a manifest that
// asks for trusted or comes with another version, and not at a later restart either.
func TestR_1_LegacyApprovalNotCarriedToNewManifest(t *testing.T) {
	const id = "r1leg"
	ctx := context.Background()
	r1DropSchemas(t, id)
	mk := func(extra string) *r1Plugin {
		return &r1Plugin{id: id, manifest: r1Manifest(id, "tier: light\n"+extra)}
	}
	legacy := func(e *p5Env) {
		t.Helper()
		if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash = $2, state = 'active' WHERE id = $1`,
			id, e.app.pm().Get(id).Manifest.Capabilities.Hash()); err != nil {
			t.Fatal(err)
		}
		e.app.Close()
	}
	want := func(step string, p *r1Plugin, state, isolation string) *p5Env {
		t.Helper()
		e := p5DBAppWith(t, nil, nil, p)
		if st := e.app.pm().State(id); st != state {
			t.Fatalf("%s: state %s, want %s", step, st, state)
		}
		if iso := e.app.pluginIsolation(id); iso != isolation {
			t.Fatalf("%s: isolation %s, want %s", step, iso, isolation)
		}
		return e
	}
	e := p5DBApp(t, []string{id}, mk(""))
	legacy(e)
	legacy(want("same manifest", mk(""), "enabled", "isolated"))
	trusted := "isolation: trusted\n"
	want("flipped to trusted", mk(trusted), "pending_approval", "isolated").app.Close()
	want("second start", mk(trusted), "pending_approval", "isolated").app.Close()
	e = p5DBApp(t, []string{id}, mk(""))
	legacy(e)
	newer := func() *r1Plugin {
		p := mk("critical: true\n")
		p.manifest = strings.Replace(p.manifest, "version: 1.0.0", "version: 1.1.0", 1)
		return p
	}
	want("new version", newer(), "pending_approval", "isolated").app.Close()
	want("new version, second start", newer(), "pending_approval", "isolated").app.Close()
}

// TestR_1_PluginReadRevokedWhenReaderLeavesBuild (external review #7, 1.2): the last plugin with plugin_read is removed
// from the build: its role keeps nothing on the target's schema.
func TestR_1_PluginReadRevokedWhenReaderLeavesBuild(t *testing.T) {
	mk := func() *r1Plugin {
		return &r1Plugin{id: "r1gsrc", manifest: r1Manifest("r1gsrc", "capabilities:\n  exports: [summary]\n"), mig: fstest.MapFS{
			"00001_init.sql": {Data: []byte("-- +goose Up\nCREATE VIEW r1gsrc_api.summary AS SELECT 7 AS n;\n")}}}
	}
	rd := &r1Plugin{id: "r1gdst", manifest: r1Manifest("r1gdst", "requires: [r1gsrc]\ncapabilities:\n  plugin_read: [r1gsrc.summary]\n")}
	ids := []string{"r1gsrc", "r1gdst"}
	r1DropSchemas(t, ids...)
	const q = `SELECT (has_table_privilege('webkit_plugin_r1gdst', 'r1gsrc_api.summary', 'SELECT')
		OR has_schema_privilege('webkit_plugin_r1gdst', 'r1gsrc_api', 'USAGE'))::int`
	e := p5DBApp(t, ids, mk(), rd)
	if e.count(q) != 1 {
		t.Fatal("plugin_read not granted")
	}
	e.app.Close()
	if e = p5DBAppWith(t, nil, nil, mk()); e.count(q) != 0 {
		t.Fatal("a reader that left the build kept its plugin_read grant")
	}
}

// r1Obliged is a plugin whose data obligations use core_api: the export names the owner (users_contact), the
// anonymization checks the account (users_public) and records an audit entry in the same transaction.
type r1Obliged struct{ *r1Plugin }

func (p r1Obliged) AuditActions() []module.AuditAction {
	return []module.AuditAction{module.Action("r1obl.anonymized", "Ẩn danh", "Anonymized")}
}
func (p r1Obliged) Extensions() module.Extensions {
	return module.Extensions{PersonalData: []module.PersonalDataProvider{p}, Anonymize: []module.AnonymizeProvider{p}}
}
func (p r1Obliged) Kind() string { return "notes" }
func (p r1Obliged) ExportPersonalData(ctx context.Context, uid uuid.UUID) (any, error) {
	var name string
	var n int
	err := p.deps.DB.QueryRow(ctx, `SELECT u.name, (SELECT count(*)::int FROM r1obl.notes WHERE owner = $1)
		FROM core_api.users_contact u WHERE u.id = $1`, uid).Scan(&name, &n)
	return map[string]any{"name": name, "notes": n}, err
}
func (p r1Obliged) AnonymizeUser(ctx context.Context, tx pgx.Tx, uid uuid.UUID) error {
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM core_api.users_public WHERE id = $1`, uid).Scan(&id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM r1obl.notes WHERE owner = $1`, uid); err != nil {
		return err
	}
	return p.deps.Audit.InTx(ctx, tx, module.AuditEntry{Action: "r1obl.anonymized", TargetType: "user", TargetID: uid})
}

// TestR_1_InactivePluginKeepsObligationsOnly (DECISIONS 2026-12-23, core_api by plugin state): while a plugin is disabled,
// tripped, failed or pending approval, its personal data export and anonymization still work on its own role and
// the approved capabilities; the statistics views, member counts and notify_send are closed; an active plugin has all.
func TestR_1_InactivePluginKeepsObligationsOnly(t *testing.T) {
	const id = "r1obl"
	ctx := context.Background()
	r1DropSchemas(t, id)
	p := r1Obliged{&r1Plugin{id: id, manifest: r1Manifest(id, `capabilities:
  core_read: [users_public, users_contact, stats_users_by_status, stats_plugins, group_member_counts]
  audit_actions: ["r1obl.*"]
  personal_data: true
  notify: true
`), mig: fstest.MapFS{"00001_init.sql": {Data: []byte("-- +goose Up\nCREATE TABLE r1obl.notes (owner uuid NOT NULL);\n")}}}}
	e := p5DBApp(t, []string{id}, p)
	if st := e.app.pm().State(id); st != "enabled" {
		r, v := e.app.pm().Get(id).Failed()
		t.Fatalf("state %s (%s %v)", st, r, v)
	}
	group := uuid.New()
	if _, err := e.app.Pool().Exec(ctx, `WITH g AS (INSERT INTO core.groups (id, name) VALUES ($1, $2) RETURNING id)
		INSERT INTO core.group_members (group_id, user_id) SELECT id, $3 FROM g`, group, "r1obl-"+group.String(), e.actor); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = e.app.Pool().Exec(context.Background(), `DELETE FROM core.groups WHERE id = $1`, group) })
	var job module.JobHandler
	for _, j := range e.app.core.privacy.Jobs() {
		if j.Obligation && strings.Contains(j.Name, "anonymize") && strings.Contains(j.Name, "plugin") {
			job = j
		}
	}
	if job.Handle == nil {
		t.Fatal("plugin anonymize job not found")
	}
	open := func(step string, want bool) {
		t.Helper()
		for _, v := range []string{"stats_users_by_status", "stats_plugins", "group_member_counts"} {
			var n int
			if err := p.deps.DB.QueryRow(ctx, `SELECT count(*)::int FROM core_api.`+v).Scan(&n); err != nil || (n > 0) != want {
				t.Errorf("%s: %s returned %d rows, want readable %v (%v)", step, v, n, want, err)
			}
		}
		_, err := p.deps.DB.Exec(ctx, `SELECT core_api.notify_send($1, 'r1obl.x', '{"en":"t"}', '{"en":"b"}', '', '{}')`, e.actor)
		if want != (err == nil) || !want && sqlState(err) != "42501" {
			t.Errorf("%s: notify_send: %v", step, err)
		}
	}
	obligations := func(step string) {
		t.Helper()
		if _, err := p.deps.DB.Exec(ctx, `INSERT INTO r1obl.notes VALUES ($1)`, e.actor); err != nil {
			t.Fatal(err)
		}
		pd := e.app.core.privacy.ModulePersonalData(ctx, e.actor)
		got, _ := pd[id]["notes"].(map[string]any)
		if got["name"] != "P5 Admin" || got["notes"] != 1 {
			t.Errorf("%s: personal data export: %v", step, pd)
		}
		if err := job.Handle(ctx, module.Job{Name: job.Name, Payload: []byte(`{"user_id":"` + e.actor.String() + `","module":"r1obl","kind":"notes"}`)}); err != nil {
			t.Errorf("%s: anonymize: %v", step, err)
		}
		if n := e.count(`SELECT count(*)::int FROM r1obl.notes WHERE owner = $1`, e.actor); n != 0 {
			t.Errorf("%s: %d rows left after the anonymization", step, n)
		}
	}
	open("active", true)
	obligations("active")
	if w := e.action(id, "disable"); w.Code != 200 {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
	open("disabled", false)
	obligations("disabled")
	if w := e.action(id, "enable"); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	open("enabled again", true)
	if err := e.app.pm().Trip(ctx, id, "test"); err != nil {
		t.Fatal(err)
	}
	open("tripped", false)
	obligations("tripped")
	for _, st := range []string{"failed", "pending_approval"} {
		if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET state = $2 WHERE id = $1`, id, st); err != nil {
			t.Fatal(err)
		}
		open(st, false)
		obligations(st)
	}
	// The approval binds the obligations too: without users_public in it the anonymization cannot read the account.
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET approved_capabilities = '{}' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := job.Handle(ctx, module.Job{Name: job.Name, Payload: []byte(`{"user_id":"` + e.actor.String() + `","module":"r1obl","kind":"notes"}`)}); err == nil {
		t.Error("an obligation read a core view that is not approved")
	}
}
