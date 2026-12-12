package webkit

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/platform/config"
	inventory "github.com/hieunyit/webkit/plugins/inventory/backend"
)

// TestP_5_ProvisionNonSuperuserMigrate runs the production setup of docs/runbook.md §2.1b on a fresh database:
//   - the migrate role is NOT a superuser: LOGIN CREATEROLE, owner of the database (nothing else);
//   - the app logs in with a role that is only a member of webkit_app (no DDL, no plugin table access);
//   - one plugin role is new (created by the migrate role), the other (inventory) already exists in the cluster,
//     created by someone else: on PG16+ CREATEROLE alone cannot alter it, provisioning explains the one-time grant.
//
// Then the app (as the app role) serves the plugin through its own login role: CRUD with audit, CSV import commit,
// ownership transfer on disable, while the app role itself cannot read the plugin's tables.
func TestP_5_ProvisionNonSuperuserMigrate(t *testing.T) {
	dsn := os.Getenv("WEBKIT_TEST_DB")
	if dsn == "" {
		t.Skip("WEBKIT_TEST_DB not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn) // superuser of the test cluster: plays the DBA
	if err != nil {
		t.Fatal(err)
	}
	const dbName, migRole, appRole, pw = "webkit_p5_prod", "webkit_p5_migrate", "webkit_p5_app", "p5-role-password-0123456789"
	for _, s := range []string{
		`DROP DATABASE IF EXISTS ` + dbName + ` WITH (FORCE)`,
		`DROP ROLE IF EXISTS webkit_plugin_p5prov`,
		`DO $$ BEGIN CREATE ROLE ` + migRole + `; EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
		`DO $$ BEGIN CREATE ROLE ` + appRole + `; EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
		`ALTER ROLE ` + migRole + ` LOGIN NOSUPERUSER CREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS PASSWORD '` + pw + `'`,
		`ALTER ROLE ` + appRole + ` LOGIN NOSUPERUSER NOCREATEROLE NOCREATEDB NOREPLICATION NOBYPASSRLS PASSWORD '` + pw + `'`,
		// webkit_plugin_inventory exists in the cluster (other databases) and was created by the superuser
		`DO $$ BEGIN CREATE ROLE webkit_plugin_inventory; EXCEPTION WHEN duplicate_object THEN NULL; END $$`,
		`REVOKE webkit_plugin_inventory FROM ` + migRole + ` CASCADE`,
		`CREATE DATABASE ` + dbName + ` OWNER ` + migRole,
	} {
		if _, err := admin.Exec(ctx, s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	t.Cleanup(func() { // registered first: runs after the apps closed
		_, _ = admin.Exec(context.Background(), `DROP DATABASE IF EXISTS `+dbName+` WITH (FORCE)`)
		_ = admin.Close(context.Background())
	})
	roleURL := func(role string) string {
		u, _ := url.Parse(dsn)
		u.User = url.UserPassword(role, pw)
		u.Path = "/" + dbName
		return u.String()
	}
	p5Keys(t)
	t.Setenv("WEBKIT_APP_DEPLOY_ENV", "dev") // derived plugin passwords (the runbook's production uses Secrets)
	newApp := func(role string) *App {
		t.Setenv("WEBKIT_DB_URL", roleURL(role))
		cfg, err := config.Load("../../webkit.yaml")
		if err != nil {
			t.Fatal(err)
		}
		a := New(cfg)
		a.SetLogger(slog.New(slog.NewTextHandler(io.Discard, nil)))
		a.UsePlugin(inventory.New(), &p5Fake{id: "p5prov", manifest: p5FakeManifest("p5prov", "")})
		a.installCore()
		if err := a.Connect(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(a.Close)
		return a
	}

	// 1. migrate as the CREATEROLE-only role: the pre-existing plugin role cannot be managed yet
	mig := newApp(migRole)
	err = mig.Migrate(ctx)
	if err == nil || !strings.Contains(err.Error(), "WITH ADMIN OPTION") {
		t.Fatalf("pre-existing role without ADMIN OPTION: want the runbook hint, got %v", err)
	}
	// the DBA's one-time step from the error / runbook
	if _, err := admin.Exec(ctx, `GRANT webkit_plugin_inventory TO `+migRole+` WITH ADMIN OPTION`); err != nil {
		t.Fatal(err)
	}
	if err := mig.Migrate(ctx); err != nil {
		t.Fatalf("migrate as a non-superuser CREATEROLE role: %v", err)
	}
	if err := mig.Migrate(ctx); err != nil { // idempotent (every deploy runs it)
		t.Fatalf("second migrate: %v", err)
	}
	var super, created bool
	if err := mig.Pool().QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil || super {
		t.Fatalf("migrate role must not be a superuser (%v)", err)
	}
	if err := mig.Pool().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'webkit_plugin_p5prov' AND rolcanlogin AND NOT rolsuper)`).Scan(&created); err != nil || !created {
		t.Fatalf("new plugin role not created: %v", err)
	}
	var canCreate bool
	if err := mig.Pool().QueryRow(ctx, `SELECT has_schema_privilege('webkit_plugin_inventory', 'inventory', 'CREATE')`).Scan(&canCreate); err != nil || canCreate {
		t.Fatalf("the plugin role must not keep CREATE on its schema (SEC-14): %v", err)
	}
	mig.Close()

	// 2. the operator grants the app role its group (runbook: GRANT webkit_app TO <app login>)
	if _, err := admin.Exec(ctx, `GRANT webkit_app TO `+appRole); err != nil {
		t.Fatal(err)
	}

	// 3. serve as the app role
	app := newApp(appRole)
	if err := app.Start(ctx, false); err != nil {
		t.Fatalf("start as the app role: %v", err)
	}
	app.deps.Authz = allow{}
	e := &p5Env{t: t, app: app}
	e.actor = e.user("Prod Admin")
	if _, err := app.Pool().Exec(ctx, `INSERT INTO core.role_bindings(subject_type,subject_id,role_id)
		SELECT 'user',$1,id FROM core.roles WHERE code='super_admin'`, e.actor); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"inventory", "p5prov"} {
		if st := app.pm().State(id); st != "enabled" {
			r, d := app.pm().Get(id).Failed()
			t.Fatalf("%s: %s (%s %s)", id, st, r, d)
		}
	}
	// the app role cannot touch the plugin's tables: only the plugin pool can
	if _, err := app.Pool().Exec(ctx, `SELECT count(*) FROM inventory.resources`); err == nil {
		t.Fatal("the app role must not read inventory.resources")
	}
	owner := e.user("Prod Owner")
	w := e.do("POST", "/api/v1/resources", `{"name":"prod-1","kind":"server","owner_user_id":"`+owner.String()+`"}`)
	if w.Code != 201 {
		t.Fatalf("create as the plugin role: %d %s", w.Code, w.Body)
	}
	if w := e.do("GET", "/api/v1/p5prov", ""); w.Code != 204 {
		t.Fatalf("p5prov: %d %s", w.Code, w.Body)
	}
	w = e.upload("resources", "create_only", "name,kind,owner_user_id\nprod-2,database,"+owner.String()+"\n")
	if w.Code != 202 && w.Code != 201 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	impID, _ := p5JSON(t, w)["id"].(string)
	e.drain()
	if w := e.do("POST", "/api/v1/imports/"+impID+":commit", "", "If-Match", e.etag("/api/v1/imports/"+impID)); w.Code != 202 && w.Code != 200 {
		t.Fatalf("commit: %d %s", w.Code, w.Body)
	}
	e.drain()
	if w := e.do("GET", "/api/v1/imports/"+impID, ""); !strings.Contains(w.Body.String(), `"status":"succeeded"`) {
		t.Fatalf("import as the app role: %s", w.Body)
	}
	to := e.user("Prod Successor")
	if w := e.do("POST", "/api/v1/users/"+owner.String()+":disable", `{"reason":"left","transfer_to_user_id":"`+to.String()+`"}`,
		"If-Match", e.etag("/api/v1/users/"+owner.String())); w.Code != 200 {
		t.Fatalf("disable with transfer: %d %s", w.Code, w.Body)
	}
	e.drain()
	var moved int
	plug := pluginPool(t, app, "inventory")
	if err := plug.QueryRow(ctx, `SELECT count(*) FROM inventory.resources WHERE owner_user_id = $1`, to).Scan(&moved); err != nil || moved != 2 {
		t.Fatalf("transfer on the plugin pool: %d %v", moved, err)
	}
	if pd := app.core.privacy.ModulePersonalData(ctx, to); pd["inventory"] == nil {
		t.Fatal("DSAR must reach the plugin as the app role")
	}
}

// pluginPool returns the isolated pool of plugin id (pluginiso builder).
func pluginPool(t *testing.T, a *App, id string) *pgxpool.Pool {
	t.Helper()
	b, ok := a.pluginDeps.(interface{ Pool(string) *pgxpool.Pool })
	if !ok || b.Pool(id) == nil {
		t.Fatalf("no pool for plugin %s", id)
	}
	return b.Pool(id)
}
