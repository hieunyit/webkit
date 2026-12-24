package pluginiso_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	corecatalog "github.com/hieunyit/webkit/contracts/core-api"
	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/module"
)

// PR-05 (plan v2 §9.2, §16): the lifecycle × object matrix of schema core_api, generated from
// contracts/core-api/catalog.yaml. For every view and function of the catalog and every scenario below, the test
// computes the expected outcome from the catalog flags (capability, obligation, requires_active) and the scenario,
// then runs the object as the plugin's own login role:
//
//	priv  the role holds no privilege: 42501 "permission denied for view|function" (PR-04, core.plugin_core_api_apply)
//	body  the role holds the privilege, the function refuses the caller: 42501 raised by core_api.<fn> / plugin_caller
//	rows  the view returns its rows (more than zero: the test seeds every source table)
//	none  the view returns zero rows (core.plugin_may_read is false)
//	ok    the function runs (each call in a transaction rolled back)
const (
	outPriv = "priv"
	outBody = "body"
	outRows = "rows"
	outNone = "none"
	outOK   = "ok"
)

const (
	pa = "zzpra" // plugin A: every view, every function capability
	pb = "zzprb" // plugin B: users_public and events_publish only
)

type prScenario struct {
	name      string
	enabled   bool
	state     string
	noPlugins bool                 // no core.plugins row (A2: nothing approved, not active)
	noGrants  bool                 // no core.plugin_grants row (orphan role)
	approval  map[string]any       // approved_capabilities (nil with noPlugins)
	manifest  *module.Capabilities // provisioned manifest of A (nil: full)
}

func prFullCaps() module.Capabilities {
	return module.Capabilities{
		CoreRead: corecatalog.ViewNames(), AuditActions: []string{pa + ".x"}, EventsPublish: []string{pa + ".e"},
		Jobs: []string{pa + ".j"}, Notify: true, HumanTx: true, MachineTx: true,
	}
}

func prApproval(c module.Capabilities) map[string]any {
	return map[string]any{"core_read": nonNilS(c.CoreRead), "audit_actions": nonNilS(c.AuditActions),
		"events_publish": nonNilS(c.EventsPublish), "jobs": nonNilS(c.Jobs), "notify": c.Notify, "human_tx": c.HumanTx, "machine_tx": c.MachineTx}
}

func nonNilS(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// prEffective is what the scenario gives A: the views of the provisioned manifest (privilege) and those of them the
// approval covers (rows), the function capabilities of the manifest narrowed by the approval. A2: no core.plugins row
// is an empty approval of a plugin that is not active (before A2 it was "first start": everything provisioned).
func prEffective(sc prScenario) (views, approvedViews []string, caps map[string]bool, active bool) {
	m := prFullCaps()
	if sc.manifest != nil {
		m = *sc.manifest
	}
	caps = map[string]bool{}
	if sc.noGrants {
		return nil, nil, caps, false
	}
	give := func(c string, list []string, approved any) {
		if len(list) == 0 {
			return
		}
		al, _ := approved.([]string)
		for _, e := range list {
			if slices.Contains(al, e) {
				caps[c] = true
			}
		}
	}
	give("audit_actions", m.AuditActions, sc.approval["audit_actions"])
	give("events_publish", m.EventsPublish, sc.approval["events_publish"])
	give("jobs", m.Jobs, sc.approval["jobs"])
	if m.Notify && sc.approval["notify"] == true {
		caps["notify"] = true
	}
	if m.MachineTx && sc.approval["machine_tx"] == true {
		caps["machine_tx"] = true
	}
	if m.HumanTx && sc.approval["human_tx"] == true {
		caps["human_tx"] = true
	}
	al, _ := sc.approval["core_read"].([]string)
	for _, v := range m.CoreRead {
		views = append(views, v)
		if slices.Contains(al, v) {
			approvedViews = append(approvedViews, v)
			caps[corecatalog.ReadCapabilityPrefix+v] = true // read functions (PR-07): EXECUTE with the approved view
		}
	}
	return views, approvedViews, caps, !sc.noPlugins && sc.enabled && sc.state == "active"
}

func prExpect(o corecatalog.Object, sc prScenario) string {
	views, approvedViews, caps, active := prEffective(sc)
	if o.Kind == corecatalog.KindView {
		switch {
		case !slices.Contains(views, o.ID):
			return outPriv
		case !slices.Contains(approvedViews, o.ID):
			return outNone
		case active || o.Obligation:
			return outRows
		default:
			return outNone
		}
	}
	switch {
	case !caps[o.Capability]:
		return outPriv
	case o.ID == "human_require" || o.ID == "machine_require": // random proof is invalid; reaching the guarded function proves EXECUTE was granted
		return outBody
	case o.RequiresActive && !active:
		return outBody
	default:
		return outOK
	}
}

type prEnv struct {
	t     *testing.T
	core  *pgxpool.Pool
	user  uuid.UUID
	conns map[string]*pgx.Conn
	pws   map[string]string
}

func (e *prEnv) connect(id string) *pgx.Conn {
	e.t.Helper()
	cfg, err := pgx.ParseConfig(testdb.URL(e.t))
	if err != nil {
		e.t.Fatal(err)
	}
	cfg.User, cfg.Password = pluginiso.RoleName(id), e.pws[id]
	c, err := pgx.ConnectConfig(context.Background(), cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

func (e *prEnv) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.core.Exec(context.Background(), sql, args...); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

func (e *prEnv) apply() {
	e.t.Helper()
	if err := pluginiso.ApplyCoreAPI(context.Background(), e.core, ""); err != nil {
		e.t.Fatal(err)
	}
}

// call runs a catalog function as plugin id on conn with arguments that pass every check of the function for id,
// in a transaction rolled back.
func (e *prEnv) call(conn *pgx.Conn, fn, owner string) error {
	var q string
	var args []any
	switch fn {
	case "publish_event":
		q, args = `SELECT core_api.publish_event(gen_random_uuid(), $1, '{}'::jsonb)`, []any{owner + ".e"}
	case "enqueue_job":
		q, args = `SELECT core_api.enqueue_job(gen_random_uuid(), $1, '{}'::jsonb, NULL, NULL, NULL)`, []any{owner + ".j"}
	case "audit_append":
		q = `SELECT core_api.audit_append(gen_random_uuid(), now(), 'system', NULL, NULL, $1, 'item', NULL, NULL, NULL, NULL,
			'success', '{}'::jsonb, '', NULL, '', NULL, '', '', '', '', false, decode(repeat('00', 32), 'hex'))`
		args = []any{owner + ".x"}
	case "notify_send":
		q, args = `SELECT core_api.notify_send($1, $2, '{"en":"t"}'::jsonb, '{"en":"b"}'::jsonb, '', '{}'::jsonb)`, []any{e.user, owner + ".x"}
	case "machine_require":
		q = `SELECT core_api.machine_require(gen_random_uuid())`
	case "human_require":
		q = `SELECT core_api.human_require(gen_random_uuid())`
	case "users_search":
		q = `SELECT count(*) FROM core_api.users_search('t', NULL, NULL, 10)`
	case "users_page":
		q = `SELECT count(*) FROM core_api.users_page(NULL, NULL, 10)`
	case "groups_search":
		q = `SELECT count(*) FROM core_api.groups_search('pr05', NULL, NULL, 10)`
	case "groups_page":
		q = `SELECT count(*) FROM core_api.groups_page(NULL, NULL, 10)`
	case "group_members_page":
		q = `SELECT count(*) FROM core_api.group_members_page(gen_random_uuid(), NULL, 10)`
	case "user_groups_page":
		q, args = `SELECT count(*) FROM core_api.user_groups_page($1, NULL, 10)`, []any{e.user}
	case "group_has_member":
		q, args = `SELECT core_api.group_has_member(gen_random_uuid(), $1)`, []any{e.user}
	case "stats_audit_range", "stats_logins_range": // PR-09
		q = `SELECT count(*) FROM core_api.` + fn + `((now() AT TIME ZONE 'UTC')::date - 30, (now() AT TIME ZONE 'UTC')::date + 1)`
	default:
		e.t.Fatalf("no probe for core_api.%s: add one (every catalog function is in the matrix)", fn)
	}
	ctx := context.Background()
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, q, args...)
	return err
}

func prClassify(err error, kind string, n int) string {
	var pe *pgconn.PgError
	switch {
	case err == nil && kind == corecatalog.KindView && n > 0:
		return outRows
	case err == nil && kind == corecatalog.KindView:
		return outNone
	case err == nil:
		return outOK
	case errors.As(err, &pe) && pe.Code == "42501" && strings.HasPrefix(pe.Message, "permission denied for "):
		return outPriv
	case errors.As(err, &pe) && pe.Code == "42501":
		return outBody
	}
	return "error: " + err.Error()
}

func (e *prEnv) observe(conn *pgx.Conn, o corecatalog.Object, owner string) string {
	if o.Kind == corecatalog.KindView {
		var n int
		err := conn.QueryRow(context.Background(), `SELECT count(*)::int FROM core_api.`+o.ID).Scan(&n)
		return prClassify(err, o.Kind, n)
	}
	return prClassify(e.call(conn, o.ID, owner), o.Kind, 0)
}

func setupPR05(t *testing.T) *prEnv {
	t.Helper()
	core := connectDB(t)
	ctx := context.Background()
	e := &prEnv{t: t, core: core, conns: map[string]*pgx.Conn{},
		pws: map[string]string{pa: "pr05-plugin-a-password-0123456789", pb: "pr05-plugin-b-password-0123456789"}}
	clean := func() {
		for _, id := range []string{pa, pb} {
			for _, s := range []string{`DROP SCHEMA IF EXISTS ` + id + ` CASCADE`, `DROP SCHEMA IF EXISTS ` + id + `_api CASCADE`,
				`DELETE FROM core.plugin_grants WHERE plugin_id = '` + id + `'`, `DELETE FROM core.plugins WHERE id = '` + id + `'`,
				`DELETE FROM core.jobs WHERE module = '` + id + `'`, `DELETE FROM core.plugin_notify_rate WHERE plugin_id = '` + id + `'`} {
				_, _ = core.Exec(context.Background(), s)
			}
			var exists bool
			_ = core.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1)`, pluginiso.RoleName(id)).Scan(&exists)
			if exists {
				_, _ = core.Exec(context.Background(), `DROP OWNED BY `+pluginiso.RoleName(id))
				_, _ = core.Exec(context.Background(), `DROP ROLE `+pluginiso.RoleName(id))
			}
		}
	}
	clean()
	t.Cleanup(clean)

	// seed every source table so a readable view has rows
	e.user = newUser(t, core)
	group := uuid.New()
	e.exec(`INSERT INTO core.groups (id, name) VALUES ($1, $2)`, group, "pr05-"+group.String())
	e.exec(`INSERT INTO core.group_members (group_id, user_id) VALUES ($1, $2)`, group, e.user)
	t.Cleanup(func() { _, _ = core.Exec(context.Background(), `DELETE FROM core.groups WHERE id = $1`, group) })
	e.exec(`INSERT INTO core.jobs (id, name, module, status) VALUES ($1, $2, $3, 'succeeded')`, uuid.New(), pa+".seed", pa)
	am := audit.New()
	if err := am.SetRegistry(module.Registry{}); err != nil {
		t.Fatal(err)
	}
	svc := am.Service()
	svc.DB, svc.HMACKey, svc.TamperEvidence = core, []byte("testkit-audit-hmac-key-0123456789abcdef"), true
	if err := pgx.BeginFunc(ctx, core, func(tx pgx.Tx) error {
		return svc.InTx(ctx, tx, module.AuditEntry{Action: "auth.login", TargetType: "user", TargetID: e.user})
	}); err != nil {
		t.Fatal(err)
	}

	e.provision(pa, prFullCaps())
	e.provision(pb, module.Capabilities{CoreRead: []string{"users_public"}, EventsPublish: []string{pb + ".e"}})
	e.setPlugin(pa, true, "active", prApproval(prFullCaps()))
	e.setPlugin(pb, true, "active", prApproval(module.Capabilities{CoreRead: []string{"users_public"}, EventsPublish: []string{pb + ".e"}}))
	e.apply()
	// every view has rows for the core (no core.plugin_grants row for this session's role)
	for _, o := range corecatalog.Default().Views() {
		var n int
		if err := core.QueryRow(ctx, `SELECT count(*)::int FROM core_api.`+o.ID).Scan(&n); err != nil || n == 0 {
			t.Fatalf("seed: core_api.%s has %d rows for the core (%v)", o.ID, n, err)
		}
	}
	e.conns[pa], e.conns[pb] = e.connect(pa), e.connect(pb)
	return e
}

func (e *prEnv) provision(id string, c module.Capabilities) {
	e.t.Helper()
	m := &module.PluginManifest{ID: id, Capabilities: c}
	if err := pluginiso.Provision(context.Background(), e.core, pluginiso.GrantsFor(m, nil, 2), e.pws[id]); err != nil {
		e.t.Fatal(err)
	}
}

func (e *prEnv) setPlugin(id string, enabled bool, state string, approval map[string]any) {
	e.t.Helper()
	aj, _ := json.Marshal(approval)
	e.exec(`INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash, approved_capabilities)
		VALUES ($1, $2, $3, '1.0.0', 'x', $4) ON CONFLICT (id) DO UPDATE SET enabled = EXCLUDED.enabled, state = EXCLUDED.state,
		approved_capabilities = EXCLUDED.approved_capabilities`, id, enabled, state, aj)
}

// TestPR05_LifecycleMatrix: every catalog object × every lifecycle state of plugin A, plus "no core.plugins row", "no
// core.plugin_grants row", a narrowed manifest, a narrowed and a revoked approval. Privileges are reconciled the
// way the core does it after a state or approval change (core.plugin_core_api_apply) and after a manifest change
// (pluginiso.Provision).
func TestPR05_LifecycleMatrix(t *testing.T) {
	e := setupPR05(t)
	full := prApproval(prFullCaps())
	narrowManifest := module.Capabilities{CoreRead: []string{"users_public", "stats_jobs"}, AuditActions: []string{pa + ".x"}}
	narrowApproval := map[string]any{"core_read": []string{"users_public", "stats_plugins"}, "audit_actions": []string{pa + ".x"}}
	scenarios := []prScenario{
		{name: "active", enabled: true, state: "active", approval: full},
		{name: "disabled", enabled: false, state: "active", approval: full},
		{name: "tripped", enabled: true, state: "tripped", approval: full},
		{name: "pending_approval", enabled: true, state: "pending_approval", approval: narrowApproval},
		{name: "failed", enabled: true, state: "failed", approval: full},
		{name: "missing", enabled: true, state: "missing", approval: full},
		{name: "no core.plugins row (A2: nothing)", noPlugins: true},
		{name: "narrowed approval (re-approved, active)", enabled: true, state: "active", approval: narrowApproval},
		{name: "revoked approval (empty, active)", enabled: true, state: "active", approval: map[string]any{}},
		{name: "narrowed manifest (provisioned again)", enabled: true, state: "active", approval: full, manifest: &narrowManifest},
		{name: "no core.plugin_grants row", enabled: true, state: "active", approval: full, noGrants: true},
	}
	ctx := context.Background()
	for _, sc := range scenarios {
		// reset A to its full manifest, then put it in the scenario
		e.provision(pa, prFullCaps())
		if sc.manifest != nil {
			e.provision(pa, *sc.manifest)
		}
		if sc.noPlugins {
			e.exec(`DELETE FROM core.plugins WHERE id = $1`, pa)
		} else {
			e.setPlugin(pa, sc.enabled, sc.state, sc.approval)
		}
		if sc.noGrants {
			e.exec(`DELETE FROM core.plugin_grants WHERE plugin_id = $1`, pa)
		}
		e.apply()
		tally := map[string]int{}
		for _, o := range corecatalog.Default().Objects {
			want := prExpect(o, sc)
			tally[want]++
			if got := e.observe(e.conns[pa], o, pa); got != want {
				t.Errorf("%s: core_api.%s (%s, capability %s, obligation %v, requires_active %v): got %s, want %s",
					sc.name, o.ID, o.Kind, o.Capability, o.Obligation, o.RequiresActive, got, want)
			}
		}
		t.Logf("%-40s %v", sc.name, tally)
		// the database's own view of the rule agrees with the Go one
		if !sc.noGrants {
			var allowed []string
			if err := e.core.QueryRow(ctx, `SELECT core.plugin_core_api_allowed($1)`, pa).Scan(&allowed); err != nil {
				t.Fatal(err)
			}
			var want []string // views by name, functions by declared signature (PR-15E)
			for _, o := range corecatalog.Default().Objects {
				if prExpect(o, sc) == outPriv {
					continue
				}
				if o.Kind == corecatalog.KindFunction {
					want = append(want, o.SQLSignature())
				} else {
					want = append(want, o.ID)
				}
			}
			slices.Sort(want)
			slices.Sort(allowed)
			if !slices.Equal(allowed, want) {
				t.Errorf("%s: core.plugin_core_api_allowed = %v, want %v", sc.name, allowed, want)
			}
		}
		// apply is idempotent: a second run changes nothing
		var n int
		if err := e.core.QueryRow(ctx, `SELECT core.plugin_core_api_apply()`).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: second core.plugin_core_api_apply() ran %d statements (%v)", sc.name, n, err)
		}
	}
	e.provision(pa, prFullCaps())
	e.setPlugin(pa, true, "active", full)
	e.apply()

	// Plugin B: only users_public and publish_event; nothing A holds.
	for _, o := range corecatalog.Default().Objects {
		want := outPriv
		switch o.ID {
		case "users_public":
			want = outRows
		case "publish_event":
			want = outOK
		}
		if got := e.observe(e.conns[pb], o, pb); got != want {
			t.Errorf("plugin B: core_api.%s: got %s, want %s", o.ID, got, want)
		}
	}
	// A plugin cannot use the names of another: B publishing A's event, A publishing B's event.
	if got := prClassify(e.call(e.conns[pb], "publish_event", pa), corecatalog.KindFunction, 0); got != outBody {
		t.Errorf("B publishes an event of A: %s", got)
	}
	if got := prClassify(e.call(e.conns[pa], "publish_event", pb), corecatalog.KindFunction, 0); got != outBody {
		t.Errorf("A publishes an event of B: %s", got)
	}
}

// TestPR05_G3_OrphanRole: a plugin role whose core.plugin_grants row is gone keeps a stale grant (re-granted here by
// hand, as if the reconciliation had not run): core.plugin_may_read gives it no row and core.plugin_caller refuses it
// (G3). A core role (no row, not webkit_plugin_*) still reads every row.
func TestPR05_G3_OrphanRole(t *testing.T) {
	e := setupPR05(t)
	ctx := context.Background()
	e.exec(`DELETE FROM core.plugin_grants WHERE plugin_id = $1`, pa)
	e.apply()
	for _, o := range corecatalog.Default().Objects {
		if got := e.observe(e.conns[pa], o, pa); got != outPriv {
			t.Errorf("orphan role after apply: core_api.%s: %s, want %s", o.ID, got, outPriv)
		}
	}
	role := pluginiso.RoleName(pa)
	e.exec(`GRANT SELECT ON core_api.users_contact, core_api.users_public, core_api.stats_jobs TO ` + role)
	e.exec(`GRANT EXECUTE ON FUNCTION core_api.publish_event(uuid, text, jsonb) TO ` + role)
	for _, v := range []string{"users_contact", "users_public", "stats_jobs"} {
		o, _ := corecatalog.Default().Lookup(v)
		if got := e.observe(e.conns[pa], o, pa); got != outNone {
			t.Errorf("orphan role with a stale grant: core_api.%s: %s, want %s", v, got, outNone)
		}
	}
	err := e.call(e.conns[pa], "publish_event", pa)
	if got := prClassify(err, corecatalog.KindFunction, 0); got != outBody || !strings.Contains(err.Error(), "is not a plugin role") {
		t.Errorf("orphan role with a stale EXECUTE: %v", err)
	}
	// a read function gates like its view: the orphan role is refused, not answered (PR-07)
	e.exec(`GRANT EXECUTE ON FUNCTION core_api.users_search(text, text, uuid, integer) TO ` + role)
	if err := e.call(e.conns[pa], "users_search", pa); prClassify(err, corecatalog.KindFunction, 0) != outBody {
		t.Errorf("orphan role with a stale EXECUTE on users_search: %v", err)
	}
	// a read function gates like its view: the orphan role is refused, not answered (PR-09)
	e.exec(`GRANT EXECUTE ON FUNCTION core_api.stats_audit_range(date, date) TO ` + role)
	if err := e.call(e.conns[pa], "stats_audit_range", pa); prClassify(err, corecatalog.KindFunction, 0) != outBody {
		t.Errorf("orphan role with a stale EXECUTE on stats_audit_range: %v", err)
	}
	var n int
	if err := e.core.QueryRow(ctx, `SELECT count(*)::int FROM core_api.users_contact`).Scan(&n); err != nil || n == 0 {
		t.Errorf("core role: users_contact %d rows (%v)", n, err)
	}
	e.apply() // the stale grants go
	for _, o := range corecatalog.Default().Objects {
		if got := e.observe(e.conns[pa], o, pa); got != outPriv {
			t.Errorf("orphan role after the second apply: core_api.%s: %s", o.ID, got)
		}
	}
}

// TestPR05_RevocationOnOpenConnection: what an existing plugin connection sees when its capabilities are taken away
// by another session (committed), with pgx's default statement cache (the statement is prepared once and executed
// again on the same connection):
//   - approval narrowed (core.plugins), privileges not reconciled yet: the next statement reads no row of the view
//     and the function refuses the caller (42501), the row gate reads the new approval;
//   - after core.plugin_core_api_apply (what the core runs after an approval change): the next statement is refused
//     by the missing EXECUTE (42501); the view keeps its SELECT (the approval of a view is a row gate) and reads no row;
//   - manifest narrowed (the migrate job provisions again): the next statement on the view is refused (42501);
//   - inside an open READ COMMITTED transaction that already read the view, when its SELECT is revoked: the next
//     statement of that transaction is logged, not asserted (PostgreSQL re-reads the ACL when the transaction takes a
//     new lock); the first statement after the transaction is refused (42501).
func TestPR05_RevocationOnOpenConnection(t *testing.T) {
	e := setupPR05(t)
	ctx := context.Background()
	c := e.conns[pa]
	uc, _ := corecatalog.Default().Lookup("users_contact")
	up, _ := corecatalog.Default().Lookup("users_public")
	ns, _ := corecatalog.Default().Lookup("notify_send")
	check := func(step string, o corecatalog.Object, want string) {
		t.Helper()
		if got := e.observe(c, o, pa); got != want {
			t.Errorf("%s: %s %s, want %s", step, o.ID, got, want)
		}
	}
	check("before", uc, outRows)
	check("before", ns, outOK)
	narrowed := prApproval(prFullCaps())
	narrowed["core_read"] = []string{"users_public"}
	narrowed["notify"] = false
	e.setPlugin(pa, true, "active", narrowed)
	check("approval narrowed, not reconciled", uc, outNone)
	check("approval narrowed, not reconciled", ns, outBody)
	e.apply()
	check("approval narrowed, reconciled", uc, outNone)
	check("approval narrowed, reconciled", ns, outPriv)
	check("approval narrowed, reconciled", up, outRows)
	narrowManifest := prFullCaps()
	narrowManifest.CoreRead = []string{"users_public"}
	e.provision(pa, narrowManifest)
	check("manifest narrowed", uc, outPriv)
	check("manifest narrowed", up, outRows)

	// inside an open transaction
	tx, err := c.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM core_api.users_public`).Scan(&n); err != nil || n == 0 {
		t.Fatalf("in tx before: %d %v", n, err)
	}
	narrowManifest.CoreRead = nil
	e.provision(pa, narrowManifest)
	err = tx.QueryRow(ctx, `SELECT count(*)::int FROM core_api.users_public`).Scan(&n)
	t.Logf("same open transaction, after its SELECT was revoked elsewhere: %s (rows %d, err %v)", prClassify(err, corecatalog.KindView, n), n, err)
	_ = tx.Rollback(ctx)
	check("first statement after the transaction", up, outPriv)

	// re-approval and the full manifest give the privileges back to the same connection (bounded by core.plugin_grants)
	e.provision(pa, prFullCaps())
	e.setPlugin(pa, true, "active", prApproval(prFullCaps()))
	e.apply()
	check("restored", uc, outRows)
	check("restored", ns, outOK)
}

// TestPR04_InventoryKeepsItsGrants: the provisioning of the inventory plugin (plugins/inventory/plugin.yaml) still
// grants everything it uses: EXECUTE on the four core_api functions (audit_actions, events_publish, jobs, notify are
// all declared) and SELECT on users_public and users_contact; the plugin without a capability gets no function.
func TestPR04_InventoryKeepsItsGrants(t *testing.T) {
	raw, err := os.ReadFile("../../../../plugins/inventory/plugin.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m, err := module.ParseManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	script, err := pluginiso.ProvisionSQL([]pluginiso.Grants{pluginiso.GrantsFor(m, nil, 4)}, "webkit", "webkit_migrate", "webkit_app")
	if err != nil {
		t.Fatal(err)
	}
	role := `"` + pluginiso.RoleName(m.ID) + `"`
	grants := pluginiso.GrantsFor(m, nil, 4)
	var fns []string // the write functions inventory declares; no directory view means no read function (PR-07)
	for _, o := range corecatalog.Default().Functions() {
		if _, read := o.ReadView(); !read && grants.HasCapability(o.Capability) {
			fns = append(fns, o.SQLSignature())
		}
	}
	want := []string{"GRANT EXECUTE ON FUNCTION " + strings.Join(fns, ", ") + " TO " + role,
		`GRANT SELECT ON core_api."users_public" TO ` + role, `GRANT SELECT ON core_api."users_contact" TO ` + role}
	for _, w := range want {
		if !strings.Contains(script, w) {
			t.Errorf("inventory DBA script lacks %q", w)
		}
	}
	bare, err := pluginiso.ProvisionSQL([]pluginiso.Grants{{ID: "zzbare", CoreRead: []string{"users_public"}}}, "webkit", "webkit_migrate", "webkit_app")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(bare, "GRANT EXECUTE ON FUNCTION core_api.") {
		t.Errorf("a plugin without function capabilities is granted a core_api function:\n%s", bare)
	}
	// a read function follows its view: core_read users_directory gives users_search and users_page, nothing else
	dir, err := pluginiso.ProvisionSQL([]pluginiso.Grants{{ID: "zzdir", CoreRead: []string{"users_directory"}}}, "webkit", "webkit_migrate", "webkit_app")
	if err != nil {
		t.Fatal(err)
	}
	if w := `GRANT EXECUTE ON FUNCTION core_api.users_search(text, text, uuid, integer), core_api.users_page(text, uuid, integer) TO "webkit_plugin_zzdir"`; !strings.Contains(dir, w) {
		t.Errorf("users_directory plugin: script lacks %q:\n%s", w, dir)
	}

	// a read function follows its view: core_read stats_audit_daily gives stats_audit_range, nothing else (PR-09)
	stats, err := pluginiso.ProvisionSQL([]pluginiso.Grants{{ID: "zzstats", CoreRead: []string{"stats_audit_daily"}}}, "webkit", "webkit_migrate", "webkit_app")
	if err != nil {
		t.Fatal(err)
	}
	if w := `GRANT EXECUTE ON FUNCTION core_api.stats_audit_range(date, date) TO "webkit_plugin_zzstats"`; !strings.Contains(stats, w) || strings.Contains(stats, "stats_logins_range") {
		t.Errorf("stats_audit_daily plugin: script must grant exactly stats_audit_range:\n%s", stats)
	}

}
