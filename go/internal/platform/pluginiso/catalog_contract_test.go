package pluginiso_test

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	corecatalog "github.com/hieunyit/webkit/contracts/core-api"
	"github.com/hieunyit/webkit/go/internal/platform/pluginiso"
)

var (
	mayReadRe    = regexp.MustCompile(`plugin_may_read\('([^']*)'::text\)`)
	mayReadSrcRe = regexp.MustCompile(`core\.plugin_may_read\('([^']*)'\)`)
)

// catalogProblems compares schema core_api of the connected database with the catalog: the same objects (nothing
// more, nothing less), the same columns / signatures, security_barrier views that gate rows with
// core.plugin_may_read('<id>'), SECURITY DEFINER functions with a fixed search_path that resolve the caller through
// core.plugin_caller(), and no privilege of PUBLIC on any of them.
func catalogProblems(ctx context.Context, q pgx.Tx, cat *corecatalog.Catalog) ([]string, error) {
	var out []string
	bad := func(f string, a ...any) { out = append(out, fmt.Sprintf(f, a...)) }
	// the catalog spells types as the migrations do (timestamptz); compare PostgreSQL's canonical names
	canon := map[string]string{}
	norm := func(t string) (string, error) {
		if c, ok := canon[t]; ok {
			return c, nil
		}
		var c string
		if err := q.QueryRow(ctx, `SELECT format_type($1::regtype, NULL)`, t).Scan(&c); err != nil {
			return "", fmt.Errorf("type %q: %w", t, err)
		}
		canon[t] = c
		return c, nil
	}

	rows, err := q.Query(ctx, `SELECT c.relname, c.relkind::text, coalesce(c.reloptions, '{}'),
		  CASE WHEN c.relkind = 'v' THEN pg_get_viewdef(c.oid) ELSE '' END,
		  has_table_privilege('public', c.oid, 'SELECT'),
		  array(SELECT a.attname || ' ' || format_type(a.atttypid, a.atttypmod) FROM pg_attribute a
		         WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum)
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'core_api' AND c.relkind NOT IN ('i', 'I', 'c', 't') ORDER BY 1`)
	if err != nil {
		return nil, err
	}
	type rel struct {
		kind, def  string
		opts, cols []string
		public     bool
	}
	rels := map[string]rel{}
	for rows.Next() {
		var name string
		var r rel
		if err := rows.Scan(&name, &r.kind, &r.opts, &r.def, &r.public, &r.cols); err != nil {
			rows.Close()
			return nil, err
		}
		rels[name] = r
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for name, r := range rels {
		if o, ok := cat.Lookup(name); !ok || o.Kind != corecatalog.KindView || r.kind != "v" {
			bad("core_api.%s (relkind %s) is in the database but not a view of contracts/core-api/catalog.yaml", name, r.kind)
		}
	}
	for _, o := range cat.Views() {
		r, ok := rels[o.ID]
		if !ok {
			bad("core_api.%s is in the catalog but not in the database", o.ID)
			continue
		}
		var want []string
		for _, c := range o.Columns {
			t, err := norm(c.Type)
			if err != nil {
				return nil, err
			}
			want = append(want, c.Name+" "+t)
		}
		if !slices.Equal(r.cols, want) {
			bad("core_api.%s columns: database %v, catalog %v", o.ID, r.cols, want)
		}
		if !slices.Contains(r.opts, "security_barrier=true") {
			bad("core_api.%s is not security_barrier (%v)", o.ID, r.opts)
		}
		if r.public {
			bad("core_api.%s: PUBLIC has SELECT", o.ID)
		}
		var guards []string
		for _, m := range mayReadRe.FindAllStringSubmatch(r.def, -1) {
			guards = append(guards, m[1])
		}
		if !slices.Equal(guards, []string{o.ID}) {
			bad("core_api.%s must gate rows with exactly core.plugin_may_read('%s'), found %v", o.ID, o.ID, guards)
		}
	}

	rows, err = q.Query(ctx, `SELECT p.proname, p.prokind::text, p.prosecdef, coalesce(p.proconfig, '{}'),
		  pg_get_function_identity_arguments(p.oid), pg_get_function_result(p.oid), p.prosrc,
		  has_function_privilege('public', p.oid, 'EXECUTE')
		FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'core_api' ORDER BY 1, 5`)
	if err != nil {
		return nil, err
	}
	type fn struct {
		kind, args, ret, src string
		secdef, public       bool
		cfg                  []string
	}
	fns := map[string][]fn{}
	for rows.Next() {
		var name string
		var f fn
		if err := rows.Scan(&name, &f.kind, &f.secdef, &f.cfg, &f.args, &f.ret, &f.src, &f.public); err != nil {
			rows.Close()
			return nil, err
		}
		fns[name] = append(fns[name], f)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for name, list := range fns {
		if o, ok := cat.Lookup(name); !ok || o.Kind != corecatalog.KindFunction {
			bad("core_api.%s(%s) is in the database but not a function of contracts/core-api/catalog.yaml", name, list[0].args)
		} else if len(list) != 1 {
			bad("core_api.%s has %d overloads; the catalog describes one", name, len(list))
		}
	}
	for _, o := range cat.Functions() {
		list := fns[o.ID]
		if len(list) == 0 {
			bad("core_api.%s is in the catalog but not in the database", o.SQLSignature())
			continue
		}
		f := list[0]
		var args []string
		for _, a := range o.Signature.Arguments {
			t, err := norm(a.Type)
			if err != nil {
				return nil, err
			}
			args = append(args, a.Name+" "+t)
		}
		var ret string
		if o.Signature.Returns != corecatalog.ReturnsTable {
			if ret, err = norm(o.Signature.Returns); err != nil {
				return nil, err
			}
		} else {
			var cols []string
			for _, c := range o.Signature.Columns {
				t, err := norm(c.Type)
				if err != nil {
					return nil, err
				}
				cols = append(cols, c.Name+" "+t)
			}
			ret = "TABLE(" + strings.Join(cols, ", ") + ")"
		}
		if f.args != strings.Join(args, ", ") || f.ret != ret || f.kind != "f" {
			bad("core_api.%s: database (%s) %s, catalog (%s) %s", o.ID, f.args, f.ret, strings.Join(args, ", "), ret)
		}
		if !f.secdef || !slices.Contains(f.cfg, "search_path=pg_catalog, pg_temp") {
			bad("core_api.%s must be SECURITY DEFINER with search_path = pg_catalog, pg_temp (%v %v)", o.ID, f.secdef, f.cfg)
		}
		if f.public {
			bad("core_api.%s: PUBLIC has EXECUTE", o.ID)
		}
		if view, ok := o.ReadView(); ok {
			// a read function gates its caller exactly like its view, and never touches the e-mail
			var guards []string
			for _, m := range mayReadSrcRe.FindAllStringSubmatch(f.src, -1) {
				guards = append(guards, m[1])
			}
			if len(guards) == 0 || slices.ContainsFunc(guards, func(g string) bool { return g != view }) {
				bad("core_api.%s must gate its caller with core.plugin_may_read('%s') only, found %v", o.ID, view, guards)
			}
			if strings.Contains(strings.ToLower(f.src), "email") {
				bad("core_api.%s reads an e-mail", o.ID)
			}
		} else if !strings.Contains(f.src, "core.plugin_caller()") {
			bad("core_api.%s does not resolve its caller through core.plugin_caller()", o.ID)
		}
	}
	slices.Sort(out)
	return out, nil
}

// TestCoreAPICatalogMatchesDatabase (PR-03, gap G4): after every core migration, schema core_api is exactly
// contracts/core-api/catalog.yaml. A view or function added in SQL without the catalog, or in the catalog without SQL,
// fails here, and so does a changed column, signature, guard, security_barrier or PUBLIC grant.
func TestCoreAPICatalogMatchesDatabase(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	cat := corecatalog.Default()
	inTx := func(t *testing.T, ddl string) []string {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if ddl != "" {
			if _, err := tx.Exec(ctx, ddl); err != nil {
				t.Fatal(err)
			}
		}
		p, err := catalogProblems(ctx, tx, cat)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := inTx(t, ""); len(p) > 0 {
		t.Fatalf("schema core_api differs from contracts/core-api/catalog.yaml:\n  %s", strings.Join(p, "\n  "))
	}
	// the check itself catches drift in both directions (DDL rolled back)
	for name, c := range map[string]struct{ ddl, want string }{
		"view without catalog": {`CREATE VIEW core_api.zz_extra WITH (security_barrier) AS SELECT 1 AS x`, "core_api.zz_extra (relkind v) is in the database"},
		"catalog without view": {`ALTER VIEW core_api.stats_plugins RENAME TO zz_stats_plugins`, "core_api.stats_plugins is in the catalog but not in the database"},
		"function without catalog": {`CREATE FUNCTION core_api.zz_fn() RETURNS int LANGUAGE sql AS 'SELECT 1'`,
			"core_api.zz_fn() is in the database"},
		"wrong guard": {`CREATE OR REPLACE VIEW core_api.users_public WITH (security_barrier) AS
			SELECT u.id, u.name, u.status FROM core.users u WHERE (SELECT core.plugin_may_read('users_contact'))`,
			"core_api.users_public must gate rows"},
		"no barrier":   {`ALTER VIEW core_api.groups_public RESET (security_barrier)`, "core_api.groups_public is not security_barrier"},
		"public grant": {`GRANT SELECT ON core_api.users_contact TO PUBLIC`, "core_api.users_contact: PUBLIC has SELECT"},
	} {
		p := inTx(t, c.ddl)
		if !slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, c.want) }) {
			t.Errorf("%s: want a problem containing %q, got %q", name, c.want, p)
		}
	}
}

// TestCoreAPICatalogObligationsMatchPluginMayRead: the views flagged obligation: true are exactly the ones
// core.plugin_may_read keeps readable for a disabled or tripped plugin; every other view needs enabled + active.
func TestCoreAPICatalogObligationsMatchPluginMayRead(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	views := corecatalog.ViewNames()
	// a plugin whose role is this session's user, granted and approved every view (rolled back)
	if _, err := tx.Exec(ctx, `INSERT INTO core.plugin_grants (plugin_id, role_name, core_read) VALUES ('zzcatalog', session_user, $1)`, views); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash,
		approved_capabilities) VALUES ('zzcatalog', true, 'active', '1.0.0', 'x', jsonb_build_object('core_read', $1::text[]))`, views); err != nil {
		t.Fatal(err)
	}
	for _, st := range []struct {
		enabled bool
		state   string
	}{{true, "active"}, {false, "active"}, {true, "tripped"}, {true, "pending_approval"}, {true, "failed"}, {true, "missing"}} {
		if _, err := tx.Exec(ctx, `UPDATE core.plugins SET enabled = $1, state = $2 WHERE id = 'zzcatalog'`, st.enabled, st.state); err != nil {
			t.Fatal(err)
		}
		active := st.enabled && st.state == "active"
		for _, o := range corecatalog.Default().Views() {
			var may bool
			if err := tx.QueryRow(ctx, `SELECT core.plugin_may_read($1)`, o.ID).Scan(&may); err != nil {
				t.Fatal(err)
			}
			if want := active || o.Obligation; may != want {
				t.Errorf("enabled=%v state=%s: plugin_may_read(%s) = %v, catalog says %v (obligation %v, requires_active %v)",
					st.enabled, st.state, o.ID, may, want, o.Obligation, o.RequiresActive)
			}
		}
	}
}

// TestCoreAPICatalogDrivesProvisioning: pluginiso.CoreViews is the catalog's view list (the provisioning check of
// core_read and verifyExternal iterate over it).
func TestCoreAPICatalogDrivesProvisioning(t *testing.T) {
	if !slices.Equal(pluginiso.CoreViews, corecatalog.ViewNames()) {
		t.Fatalf("CoreViews %v, catalog %v", pluginiso.CoreViews, corecatalog.ViewNames())
	}
}

// TestCoreAPICatalogGrantsMatchSQL (PR-04, PR-15E): core.core_api_function_grants declares exactly the catalog
// functions (grant: capability), each by its full signature (Object.SQLSignature: schema, name, argument types) with
// the catalog capability, and each signature resolves to the one core_api function of that name. So pluginiso.Provision
// (GRANT ... ON FUNCTION <SQLSignature>) and core.plugin_core_api_apply grant EXECUTE on the same pg_proc rows; a
// core_api function the migrations add without declaring its signature (a new name or an overload) is never granted,
// whatever the manifest declares (plan v2 rule: a new read function is not granted by default).
func TestCoreAPICatalogGrantsMatchSQL(t *testing.T) {
	pool := connectDB(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	type decl struct {
		capability string
		resolved   *string // core_api.<name> of the function the signature resolves to
	}
	rows, err := tx.Query(ctx, `SELECT m.signature, m.capability,
		  (SELECT n.nspname || '.' || p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE p.oid = m.fn)
		FROM core.core_api_function_grants() m`)
	if err != nil {
		t.Fatal(err)
	}
	sqlDecl := map[string]decl{}
	for rows.Next() {
		var sig string
		var d decl
		if err := rows.Scan(&sig, &d.capability, &d.resolved); err != nil {
			t.Fatal(err)
		}
		if _, dup := sqlDecl[sig]; dup {
			t.Errorf("%s declared twice in core.core_api_function_grants", sig)
		}
		sqlDecl[sig] = d
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	catSigs := map[string]bool{}
	for _, o := range corecatalog.Default().Functions() {
		sig := o.SQLSignature()
		catSigs[sig] = true
		d, ok := sqlDecl[sig]
		if o.Grant != corecatalog.GrantCapability || !ok || d.capability != o.Capability {
			t.Errorf("%s: catalog grant %s capability %s, SQL declaration %+v (declared %v)", sig, o.Grant, o.Capability, d, ok)
		}
		if ok && (d.resolved == nil || *d.resolved != corecatalog.Schema+"."+o.ID) {
			t.Errorf("%s: the SQL declaration resolves to %v, want the function %s.%s", sig, d.resolved, corecatalog.Schema, o.ID)
		}
		if !(pluginiso.Grants{AuditActions: []string{"x.y"}, EventsPublish: []string{"x.y"}, Jobs: []string{"x.y"}, Notify: true,
			HumanTx: true, MachineTx: true, CoreRead: corecatalog.ViewNames()}).HasCapability(o.Capability) {
			t.Errorf("core_api.%s: capability %s unknown to pluginiso.Grants.HasCapability", o.ID, o.Capability)
		}
	}
	for sig := range sqlDecl {
		if !catSigs[sig] {
			t.Errorf("%s is declared in core.core_api_function_grants but is not a catalog function signature", sig)
		}
	}
	var unexpected []string
	if err := tx.QueryRow(ctx, `SELECT coalesce(array_agg(fn::text), '{}') FROM core.core_api_unexpected_functions()`).Scan(&unexpected); err != nil {
		t.Fatal(err)
	}
	if len(unexpected) > 0 {
		t.Fatalf("core_api functions without a declared signature: %v", unexpected)
	}
	if _, err := tx.Exec(ctx, `CREATE FUNCTION core_api.zz_users_search(text) RETURNS SETOF uuid LANGUAGE sql AS 'SELECT NULL::uuid'`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.plugin_grants (plugin_id, role_name, core_read, audit_actions, events_publish, jobs, notify, human_tx, machine_tx, prefixes)
		VALUES ('zzgrant', 'zzgrant_role', $1, '{zzgrant.a}', '{zzgrant.e}', '{zzgrant.j}', true, true, true, '{zzgrant}')`, corecatalog.ViewNames()); err != nil {
		t.Fatal(err)
	}
	var allowed []string
	// A2: without a core.plugins row nothing is approved: the provisioned views keep their SELECT (the row gate
	// core.plugin_may_read answers zero rows), no function is granted.
	if err := tx.QueryRow(ctx, `SELECT core.plugin_core_api_allowed('zzgrant')`).Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	if views := corecatalog.ViewNames(); !slices.Equal(allowed, slices.Sorted(slices.Values(views))) {
		t.Fatalf("every capability declared, no core.plugins row: allowed %v, want the views only %v", allowed, views)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO core.plugins (id, enabled, state, version_installed, approved_capabilities_hash,
		approved_capabilities) VALUES ('zzgrant', true, 'active', '1.0.0', 'x', jsonb_build_object('core_read', $1::text[],
		'audit_actions', '["zzgrant.a"]'::jsonb, 'events_publish', '["zzgrant.e"]'::jsonb, 'jobs', '["zzgrant.j"]'::jsonb,
		'notify', true, 'human_tx', true, 'machine_tx', true))`, corecatalog.ViewNames()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT core.plugin_core_api_allowed('zzgrant')`).Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(allowed, "core_api.human_require(uuid)") {
		t.Fatalf("approved human_tx capability did not include exact function signature: %v", allowed)
	}
	if _, err := tx.Exec(ctx, `UPDATE core.plugins SET approved_capabilities = approved_capabilities - 'human_tx' WHERE id = 'zzgrant'`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT core.plugin_core_api_allowed('zzgrant')`).Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(allowed, "core_api.human_require(uuid)") {
		t.Fatalf("unapproved human_tx capability remained granted: %v", allowed)
	}
	if _, err := tx.Exec(ctx, `UPDATE core.plugins SET approved_capabilities = approved_capabilities || '{"human_tx":true}'::jsonb WHERE id = 'zzgrant'`); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT core.plugin_core_api_allowed('zzgrant')`).Scan(&allowed); err != nil {
		t.Fatal(err)
	}
	var want []string // the views by name, the functions by declared signature
	for _, o := range corecatalog.Default().Objects {
		if o.Kind == corecatalog.KindFunction {
			want = append(want, o.SQLSignature())
		} else {
			want = append(want, o.ID)
		}
	}
	slices.Sort(want)
	slices.Sort(allowed) // SQL orders with the database collation
	if !slices.Equal(allowed, want) {
		t.Fatalf("every capability declared and approved: allowed %v, want the whole catalog %v (and never zz_users_search)", allowed, want)
	}
}
