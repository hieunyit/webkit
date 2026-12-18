package webkit

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/plugins"
	"github.com/hieunyit/webkit/go/module"
)

// Plan v2 A2 (docs/DECISIONS.md "v2 A2"): the approval of every compiled plugin is resolved, persisted in
// core.plugins and reconciled with the database privileges of its role before Plugin.Init; a missing core.plugins row
// approves nothing. The tests observe, from inside Init, the row (core pool) and what the plugin role can do.

const a2ID = "a2boot"

// a2Manifest: v1 reads users_public; v2 adds a job (a capability v1's approval does not cover).
func a2Manifest(id, version string, jobs bool, extra string) string {
	m := "id: " + id + "\nname: {vi: " + id + ", en: " + id + "}\nversion: " + version + "\ndefault_enabled: true\n" + extra +
		"capabilities:\n  core_read: [users_public]\n"
	if jobs {
		m += "  jobs: [\"" + id + ".sync\"]\n"
	}
	return m
}

// a2Obs is what a plugin saw during its Init.
type a2Obs struct {
	row     bool   // core.plugins row present
	state   string // its state
	hash    string // its approved_capabilities_hash
	users   int    // rows of core_api.users_public read by the plugin role
	enqueue bool   // the plugin role holds EXECUTE on core_api.enqueue_job
	goJobs  []string
}

// a2Plugin records a2Obs in Init. core is filled by the setup of p5DBAppWith (the app's core pool).
func a2Plugin(t *testing.T, id, manifest string, obs *a2Obs, core **pgxpool.Pool, app **App) *r1Plugin {
	return &r1Plugin{id: id, manifest: manifest, onInit: func(ctx context.Context, d module.Deps) error {
		*obs = a2Observe(ctx, t, *core, d.DB, id)
		obs.goJobs = (*app).pm().Capabilities(id).Jobs
		return nil
	}}
}

func a2Observe(ctx context.Context, t *testing.T, core, role *pgxpool.Pool, id string) a2Obs {
	t.Helper()
	var o a2Obs
	err := core.QueryRow(ctx, `SELECT state, approved_capabilities_hash FROM core.plugins WHERE id = $1`, id).Scan(&o.state, &o.hash)
	switch {
	case err == nil:
		o.row = true
	case !errors.Is(err, pgx.ErrNoRows):
		t.Errorf("read core.plugins: %v", err)
	}
	if err := role.QueryRow(ctx, `SELECT count(*)::int FROM core_api.users_public`).Scan(&o.users); err != nil {
		t.Errorf("plugin role reads users_public: %v", err)
	}
	if err := role.QueryRow(ctx, `SELECT coalesce(bool_or(has_function_privilege(p.oid, 'EXECUTE')), false)
		FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'core_api' AND p.proname = 'enqueue_job'`).Scan(&o.enqueue); err != nil {
		t.Errorf("plugin role EXECUTE check: %v", err)
	}
	return o
}

// a2Start starts the app with plugin manifest (and the committed snapshot of it when snap) and returns what the plugin
// saw in Init. reset deletes the core.plugins row first (first install).
func a2Start(t *testing.T, id, manifest string, snap, reset bool) (*p5Env, a2Obs, *plugins.Plugin) {
	t.Helper()
	var obs a2Obs
	var core *pgxpool.Pool
	var app *App
	p := a2Plugin(t, id, manifest, &obs, &core, &app)
	var ids []string
	if reset {
		ids = []string{id}
	}
	e := p5DBAppWith(t, func(a *App) {
		core, app = a.Pool(), a
		if snap {
			a.PluginGitApprovals(r1Snapshot(t, p))
		}
		a2User(t, a)
	}, ids, p)
	return e, obs, e.app.pm().Get(id)
}

// a2User makes sure users_public has a row for the plugin to read.
func a2User(t *testing.T, a *App) {
	t.Helper()
	// core.users must exist before Start (which migrates): on a fresh database this test runs first in the package.
	// Only the core schema is migrated here; plugin migrations and provisioning stay in Start, as the test observes them.
	sdb := stdlib.OpenDBFromPool(a.Pool())
	defer func() { _ = sdb.Close() }()
	if err := up(context.Background(), sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Pool().Exec(context.Background(), `INSERT INTO core.users(email,name,status,locale)
		VALUES ('a2-' || gen_random_uuid() || '@example.com', 'A2', 'active', 'en')`); err != nil {
		t.Fatal(err)
	}
}

func a2Expect(t *testing.T, step string, o a2Obs, state, hash string, users, enqueue bool) {
	t.Helper()
	if !o.row || o.state != state || o.hash != hash || (o.users > 0) != users || o.enqueue != enqueue {
		t.Fatalf("%s: during Init row=%v state=%q hash=%q users=%d enqueue=%v; want state %q hash %q users>0 %v enqueue %v",
			step, o.row, o.state, o.hash, o.users, o.enqueue, state, hash, users, enqueue)
	}
	if (len(o.goJobs) > 0) != enqueue {
		t.Fatalf("%s: Go capabilities jobs %v during Init, want present=%v", step, o.goJobs, enqueue)
	}
}

// TestA2_BootstrapLifecycle: first install, restart, upgrade (without and with the committed snapshot), rollback
// (with the snapshot, then without it): every Init runs on the persisted approval with reconciled privileges, and a
// valid approval is never lost.
func TestA2_BootstrapLifecycle(t *testing.T) {
	v1 := a2Manifest(a2ID, "1.0.0", false, "")
	v2 := a2Manifest(a2ID, "2.0.0", true, "")
	h1, h2 := a2Hash(t, v1), a2Hash(t, v2)

	// 1. first install, isolated, no committed entry: the deploy approves it (docs/DECISIONS.md, P1 "first install"),
	// now persisted before Init instead of after.
	e, o, _ := a2Start(t, a2ID, v1, false, true)
	a2Expect(t, "first install", o, "active", h1, true, false)
	if st := e.app.pm().State(a2ID); st != "enabled" {
		t.Fatalf("first install: %s", st)
	}
	ver := e.count(`SELECT version::int FROM core.plugins WHERE id = $1`, a2ID)
	e.app.Close()

	// 2. restart, same build: same approval, no write at all.
	e, o, _ = a2Start(t, a2ID, v1, false, false)
	a2Expect(t, "restart", o, "active", h1, true, false)
	if v := e.count(`SELECT version::int FROM core.plugins WHERE id = $1`, a2ID); v != ver {
		t.Fatalf("restart rewrote the row: version %d -> %d", ver, v)
	}
	e.app.Close()

	// 3. upgrade without a matching committed entry: pending_approval before Init, the intersection of the old approval
	// and the new manifest (the new job is not executable, users_public still is).
	e, o, _ = a2Start(t, a2ID, v2, false, false)
	a2Expect(t, "upgrade, not approved", o, "pending_approval", h1, true, false)
	if st := e.app.pm().State(a2ID); st != "pending_approval" {
		t.Fatalf("upgrade, not approved: %s", st)
	}
	var before time.Time
	if err := e.app.Pool().QueryRow(context.Background(), `SELECT now()`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	e.app.Close()

	// 4. the same upgrade with the committed snapshot: approved by the deploy before Init, no admin click, audited.
	e, o, _ = a2Start(t, a2ID, v2, true, false)
	a2Expect(t, "upgrade, git-approved", o, "active", h2, true, true)
	if st := e.app.pm().State(a2ID); st != "enabled" {
		t.Fatalf("upgrade, git-approved: %s", st)
	}
	if n := e.count(`SELECT count(*)::int FROM core.audit_events WHERE action = 'plugin.capabilities_approved'
		AND changes->>'plugin' = $1 AND changes->>'approved_by' = 'deploy' AND changes->>'capabilities_hash' = $2
		AND occurred_at >= $3`, a2ID, h2, before); n != 1 {
		t.Fatalf("git approval audit rows: %d, want 1", n)
	}
	e.app.Close()

	// 5. rollback to v1 with its committed snapshot: v1 approved again, EXECUTE on the job function revoked before Init.
	e, o, _ = a2Start(t, a2ID, v1, true, false)
	a2Expect(t, "rollback, git-approved", o, "active", h1, true, false)
	e.app.Close()

	// 6. v2 again without the snapshot: pending, v1's approval kept; 7. back to v1 without the snapshot: active on the
	// kept approval (a valid approval is never lost on the way).
	e, o, _ = a2Start(t, a2ID, v2, false, false)
	a2Expect(t, "upgrade again, not approved", o, "pending_approval", h1, true, false)
	e.app.Close()
	e, o, _ = a2Start(t, a2ID, v1, false, false)
	a2Expect(t, "rollback, not approved", o, "active", h1, true, false)
	if st := e.app.pm().State(a2ID); st != "enabled" {
		t.Fatalf("rollback to the approved manifest: %s", st)
	}
}

// TestA2_GitApprovedFirstInstallAndMissingRow: a first install whose manifest equals the committed entry starts with its
// whole approval during Init; once its core.plugins row is gone, the database and the Go checks give it nothing.
func TestA2_GitApprovedFirstInstallAndMissingRow(t *testing.T) {
	ctx := context.Background()
	id := "a2git"
	v := a2Manifest(id, "1.0.0", true, "")
	e, o, p := a2Start(t, id, v, true, true)
	a2Expect(t, "git-approved first install", o, "active", a2Hash(t, v), true, true)
	role := p.Module.(*r1Plugin).deps.DB
	if _, err := e.app.Pool().Exec(ctx, `DELETE FROM core.plugins WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := e.app.pm().Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if c := e.app.pm().Capabilities(id); len(c.CoreRead) != 0 || len(c.Jobs) != 0 {
		t.Fatalf("Go capabilities without a core.plugins row: %+v", c)
	}
	var n int
	if err := role.QueryRow(ctx, `SELECT count(*)::int FROM core_api.users_public`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("users_public without a core.plugins row: %d %v", n, err)
	}
	_, err := role.Exec(ctx, `SELECT core_api.enqueue_job(gen_random_uuid(), $1, '{}', now(), NULL, NULL)`, id+".sync")
	if sqlState(err) != "42501" {
		t.Fatalf("enqueue_job without a core.plugins row: %v", err)
	}
}

// TestA2_UnapprovedTrustedPendingBeforeInit: a trusted plugin without the committed entry is pending_approval with
// nothing approved when its Init runs (on an isolated role).
func TestA2_UnapprovedTrustedPendingBeforeInit(t *testing.T) {
	id := "a2tru"
	e, o, _ := a2Start(t, id, a2Manifest(id, "1.0.0", true, "isolation: trusted\n"), false, true)
	a2Expect(t, "unapproved trusted", o, "pending_approval", "", false, false)
	if st := e.app.pm().State(id); st != "pending_approval" {
		t.Fatalf("unapproved trusted: %s", st)
	}
}

// TestA2_ConcurrentPrepare: two managers (two replicas) prepare the same plugins at the same time, both blocked on the
// core.locks row until it is released: one row, one deploy approval (one audit hook call), no error.
func TestA2_ConcurrentPrepare(t *testing.T) {
	ctx := context.Background()
	e := p5DBApp(t, nil)
	pool := e.app.Pool()
	id := "a2conc"
	man := a2Manifest(id, "2.0.0", true, "")
	snapPlugin := &r1Plugin{id: id, manifest: man}
	g, err := plugins.ParseGitApprovals("test", "", []byte(r1Snapshot(t, snapPlugin)))
	if err != nil {
		t.Fatal(err)
	}
	var approvals atomic.Int32
	mk := func() *plugins.Manager {
		m := plugins.New(plugins.Config{}, nil)
		if _, err := m.Register(&r1Plugin{id: id, manifest: man}); err != nil {
			t.Fatal(err)
		}
		m.SetDB(pool)
		m.SetGitApprovals(g)
		m.SetHooks(plugins.Hooks{OnGitApprove: func(context.Context, pgx.Tx, string, string, string, string, string) error {
			approvals.Add(1)
			return nil
		}})
		return m
	}
	hash := a2Hash(t, man)
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM core.plugins WHERE id = $1`, id) })
	race := func(step string) {
		t.Helper()
		m1, m2 := mk(), mk()
		hold, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := hold.Exec(ctx, `INSERT INTO core.locks (name) VALUES ('plugins.sync') ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name`); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, m := range []*plugins.Manager{m1, m2} {
			wg.Add(1)
			go func() { defer wg.Done(); errs[i] = m.Prepare(ctx) }()
		}
		// both replicas wait on the lock row before it is released (observed, not slept on)
		deadline := time.Now().Add(20 * time.Second)
		for {
			var waiting int
			if err := pool.QueryRow(ctx, `SELECT count(*)::int FROM pg_stat_activity WHERE wait_event_type = 'Lock'
				AND query LIKE '%plugins.sync%' AND pid <> pg_backend_pid()`).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting >= 2 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d managers waiting on the lock", step, waiting)
			}
		}
		if err := hold.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("%s: manager %d: %v", step, i, err)
			}
		}
		for i, m := range []*plugins.Manager{m1, m2} {
			if st := m.State(id); st != "enabled" {
				t.Fatalf("%s: manager %d sees %s", step, i, st)
			}
		}
		if n := e.count(`SELECT count(*)::int FROM core.plugins WHERE id = $1 AND state = 'active' AND approved_capabilities_hash = $2`, id, hash); n != 1 {
			t.Fatalf("%s: %d approved rows", step, n)
		}
	}
	_, _ = pool.Exec(ctx, `DELETE FROM core.plugins WHERE id = $1`, id)
	race("first install")
	if n := approvals.Load(); n != 0 {
		t.Fatalf("first install: %d approval hooks (the insert carries the deploy's approval)", n)
	}
	// an upgrade both replicas find approved by the committed snapshot: approved (and audited) once
	if _, err := pool.Exec(ctx, `UPDATE core.plugins SET approved_capabilities_hash = 'sha256v2:old', state = 'pending_approval' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	race("git-approved upgrade")
	if n := approvals.Load(); n != 1 {
		t.Fatalf("git-approved upgrade: %d approval hooks, want 1", n)
	}
}

// a2Hash is the approval hash of a manifest.
func a2Hash(t *testing.T, manifest string) string {
	t.Helper()
	m, err := module.ParseManifest([]byte(manifest))
	if err != nil {
		t.Fatal(err)
	}
	return m.ApprovalHash()
}
