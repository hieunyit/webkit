package webkit

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"gopkg.in/yaml.v3"

	"github.com/hieunyit/webkit/go/module"
)

// r1Plugin is a minimal plugin with its own migrations; Init keeps its Deps (plugin-contract §R tests).
type r1Plugin struct {
	module.Base
	id, manifest string
	mig          fstest.MapFS
	deps         module.Deps
	onInit       func(context.Context, module.Deps) error
}

func (p *r1Plugin) Name() string     { return p.id }
func (p *r1Plugin) Manifest() []byte { return []byte(p.manifest) }
func (p *r1Plugin) Migrations() fs.FS {
	if p.mig == nil {
		return nil
	}
	return p.mig
}
func (p *r1Plugin) Init(ctx context.Context, d module.Deps) error {
	p.deps = d
	if p.onInit != nil {
		return p.onInit(ctx, d)
	}
	return nil
}

func r1Manifest(id, extra string) string {
	return "id: " + id + "\nname: {vi: " + id + ", en: " + id + "}\nversion: 1.0.0\ndefault_enabled: true\n" + extra
}

// r1Snapshot is plugins.capabilities.json for manifests (the manifest fields as JSON, as `webkit-plugin sync` writes them).
func r1Snapshot(t *testing.T, ps ...*r1Plugin) string {
	t.Helper()
	out := map[string]any{}
	for _, p := range ps {
		var m map[string]any
		if err := yaml.Unmarshal([]byte(p.manifest), &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "name")
		out[p.id] = m
	}
	b, _ := json.Marshal(map[string]any{"plugins": out})
	return string(b)
}

// r1DropSchemas drops the schemas (and goose tables) of plugins ids left by an earlier run.
func r1DropSchemas(t *testing.T, ids ...string) {
	t.Helper()
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	conn, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for _, id := range ids {
		for _, s := range []string{id, id + "_api"} {
			if _, err := conn.Exec(context.Background(), `DROP SCHEMA IF EXISTS `+s+` CASCADE`); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func sqlState(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

// TestR_1_IsolationLevels covers the three levels end to end on a real database (plugin-contract §R):
//   - trusted: core Deps (core role, own capped pool): JOIN core.users, FK to core, one transaction with a core write; no
//     plugin role; never approvable in the UI;
//   - isolated: plugin_read reads a declared export of another plugin and nothing else (undeclared export, base
//     table, undeclared core_api view users_directory); the grant follows :disable/:enable; FK to core.users(id)
//     works (cascade on delete, 23503 for an unknown user) without USAGE on schema core at run time;
//   - approval_mode git: a manifest equal to the committed snapshot is approved at startup by the deploy (audit
//     approved_by=deploy).
func TestR_1_IsolationLevels(t *testing.T) {
	ctx := context.Background()
	exp := &r1Plugin{id: "r1exp", manifest: r1Manifest("r1exp", "capabilities:\n  exports: [summary]\n"), mig: fstest.MapFS{
		"00001_init.sql": {Data: []byte(`-- +goose Up
CREATE TABLE r1exp.items (id int PRIMARY KEY, secret text NOT NULL);
INSERT INTO r1exp.items VALUES (1, 's1'), (2, 's2'), (3, 's3');
CREATE VIEW r1exp_api.summary AS SELECT count(*)::int AS n FROM r1exp.items;
CREATE VIEW r1exp_api.hidden AS SELECT secret FROM r1exp.items;
`)}}}
	rd := &r1Plugin{id: "r1read", manifest: r1Manifest("r1read", "requires: [r1exp]\ncapabilities:\n  plugin_read: [r1exp.summary]\n  core_references: [users]\n  core_read: [users_public]\n"),
		mig: fstest.MapFS{"00001_init.sql": {Data: []byte(`-- +goose Up
CREATE TABLE r1read.notes (id serial PRIMARY KEY, owner uuid NOT NULL REFERENCES core.users(id) ON DELETE CASCADE);
`)}}}
	tr := &r1Plugin{id: "r1tru", manifest: r1Manifest("r1tru", "isolation: trusted\ntier: light\n"), mig: fstest.MapFS{
		"00001_init.sql": {Data: []byte(`-- +goose Up
CREATE TABLE r1tru.notes (id serial PRIMARY KEY, owner uuid NOT NULL REFERENCES core.users(id));
`)}}}
	r1DropSchemas(t, "r1exp", "r1read", "r1tru") // fresh schemas: a core DROP ... CASCADE in another test drops plugin FKs
	snap := r1Snapshot(t, exp, rd, tr)
	ids := []string{"r1exp", "r1read", "r1tru"}
	e := p5DBAppWith(t, func(a *App) { a.PluginGitApprovals(snap) }, ids, exp, rd, tr)
	for _, id := range ids {
		if st := e.app.pm().State(id); st != "enabled" {
			r, v := e.app.pm().Get(id).Failed()
			t.Fatalf("%s: state %s (%s %v)", id, st, r, v)
		}
	}

	// --- isolated: plugin_read
	var n int
	if err := rd.deps.DB.QueryRow(ctx, `SELECT n FROM r1exp_api.summary`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("declared plugin_read: %d %v", n, err)
	}
	for _, q := range []string{`SELECT count(*) FROM r1exp_api.hidden`, `SELECT count(*) FROM r1exp.items`,
		`SELECT count(*) FROM core_api.users_directory`, `SELECT count(*) FROM core.users`} {
		if err := rd.deps.DB.QueryRow(ctx, q).Scan(&n); sqlState(err) != "42501" {
			t.Errorf("%s: want 42501, got %v", q, err)
		}
	}
	if err := exp.deps.DB.QueryRow(ctx, `SELECT n FROM r1exp_api.summary`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("exporter reads its own view: %v", err)
	}
	if w := e.action("r1read", "disable"); w.Code != 200 {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
	if err := rd.deps.DB.QueryRow(ctx, `SELECT n FROM r1exp_api.summary`).Scan(&n); sqlState(err) != "42501" {
		t.Fatalf("plugin_read must be revoked while the reader is disabled: %v", err)
	}
	if w := e.action("r1read", "enable"); w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body)
	}
	if err := rd.deps.DB.QueryRow(ctx, `SELECT n FROM r1exp_api.summary`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("plugin_read after enable: %v", err)
	}

	// --- isolated: FK to core.users(id)
	u := e.user("R1 owner")
	if _, err := rd.deps.DB.Exec(ctx, `INSERT INTO r1read.notes (owner) VALUES ($1)`, u); err != nil {
		t.Fatalf("FK insert: %v", err)
	}
	if _, err := rd.deps.DB.Exec(ctx, `INSERT INTO r1read.notes (owner) VALUES ($1)`, uuid.New()); sqlState(err) != "23503" {
		t.Fatalf("unknown user: want 23503, got %v", err)
	}
	if e.count(`SELECT count(*)::int FROM pg_roles WHERE rolname='webkit_plugin_r1read' AND has_schema_privilege(rolname, 'core', 'USAGE')`) != 0 {
		t.Fatal("the plugin role must not keep USAGE on schema core after its migrations")
	}
	if _, err := e.app.Pool().Exec(ctx, `DELETE FROM core.users WHERE id = $1`, u); err != nil {
		t.Fatalf("core delete with a plugin FK (cascade): %v", err)
	}
	if e.count(`SELECT count(*)::int FROM r1read.notes WHERE owner = $1`, u) != 0 {
		t.Fatal("ON DELETE CASCADE did not remove the plugin row")
	}

	// --- trusted: core role, JOIN and one transaction with the core
	if e.count(`SELECT count(*)::int FROM pg_roles WHERE rolname = 'webkit_plugin_r1tru'`) != 0 {
		t.Fatal("a trusted plugin gets no plugin role")
	}
	u2 := uuid.New()
	err := tr.deps.Tx.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO core.users(id,email,name,status,locale) VALUES($1,$2,'R1 trusted','active','en')`,
			u2, "r1-"+u2.String()[:12]+"@example.com"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO r1tru.notes (owner) VALUES ($1)`, u2)
		return err
	})
	if err != nil {
		t.Fatalf("trusted: one transaction with a core write: %v", err)
	}
	var name string
	if err := tr.deps.DB.QueryRow(ctx, `SELECT u.name FROM r1tru.notes n JOIN core.users u ON u.id = n.owner WHERE n.owner = $1`, u2).Scan(&name); err != nil || name != "R1 trusted" {
		t.Fatalf("trusted JOIN core.users: %q %v", name, err)
	}
	var v struct {
		Isolation, ApprovalMode, Tier string `json:"-"`
	}
	w := e.do("GET", "/api/v1/plugins/r1tru", "")
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	v.Isolation, _ = body["isolation"].(string)
	v.ApprovalMode, _ = body["approval_mode"].(string)
	v.Tier, _ = body["tier"].(string)
	if v.Isolation != "trusted" || v.ApprovalMode != "git" || v.Tier != "light" {
		t.Fatalf("plugin view: %s", w.Body)
	}
	if lim, _ := body["limits"].(map[string]any); lim["db_pool"].(float64) != 2 || lim["rate_limit"].(float64) != 200 {
		t.Fatalf("light tier limits: %v", body["limits"])
	}
	hash, _ := body["capabilities_hash"].(string)
	w = e.do("POST", "/api/v1/plugins/r1tru:approveCapabilities", `{"capabilities_hash":"`+hash+`"}`, "If-Match", e.etag("/api/v1/plugins/r1tru"))
	if w.Code != 409 || !strings.Contains(w.Body.String(), "capability_not_approved") || !strings.Contains(w.Body.String(), `"approval_mode":"git"`) {
		t.Fatalf("trusted approve in the UI: %d %s", w.Code, w.Body)
	}
}

// TestR_1_GitApprovalAtStartup: a git-mode plugin whose approved hash is stale but whose manifest equals the
// committed snapshot is approved at startup (approved_by deploy, file hash); without the snapshot it waits for an
// approval (pending_approval).
func TestR_1_GitApprovalAtStartup(t *testing.T) {
	ctx := context.Background()
	mk := func() *r1Plugin {
		return &r1Plugin{id: "r1git", manifest: r1Manifest("r1git", "tier: light\ncapabilities:\n  audit_actions: [\"r1git.*\"]\n")}
	}
	p := mk()
	e := p5DBApp(t, []string{"r1git"}, p)
	if _, err := e.app.Pool().Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash = 'sha256v2:stale' WHERE id = 'r1git'`); err != nil {
		t.Fatal(err)
	}
	e.app.Close()
	// restart without the snapshot: pending_approval
	e2 := p5DBAppWith(t, nil, nil, mk())
	if st := e2.app.pm().State("r1git"); st != "pending_approval" {
		t.Fatalf("without the snapshot: %s", st)
	}
	e2.app.Close()
	p3 := mk()
	e3 := p5DBAppWith(t, func(a *App) { a.PluginGitApprovals(r1Snapshot(t, p3)) }, nil, p3)
	if st := e3.app.pm().State("r1git"); st != "enabled" {
		t.Fatalf("with the committed snapshot: %s", st)
	}
	if n := e3.count(`SELECT count(*)::int FROM core.audit_events WHERE action = 'plugin.capabilities_approved'
		AND changes->>'plugin' = 'r1git' AND changes->>'approved_by' = 'deploy' AND changes->>'file_sha256' <> ''`); n < 1 {
		t.Fatalf("audit approved_by deploy: %d", n)
	}
	if e3.count(`SELECT count(*)::int FROM core.plugins WHERE id = 'r1git' AND approved_capabilities_hash = $1`, e3.app.pm().Get("r1git").Hash) != 1 {
		t.Fatal("approved hash not stored")
	}
}
