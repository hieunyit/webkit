// Package testkit is the Go test kit for webkit modules (spec 9.1): an in-process app, a throwaway test
// database, a fake user and fake permissions, and a small HTTP helper. Typical use:
//
//	e := testkit.New(t, testkit.Allow("thing:read"), mymod.Module())          // no Postgres
//	e := testkit.NewWithDB(t, testkit.Allow("thing:read"), mymod.Module())    // needs WEBKIT_TEST_DB
//	w := e.Do("GET", "/api/v1/things", nil)
package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/hieunyit/webkit/go/internal/core/audit"
	"github.com/hieunyit/webkit/go/internal/core/reporting"
	"github.com/hieunyit/webkit/go/internal/migrations"
	"github.com/hieunyit/webkit/go/internal/testdb"
	"github.com/hieunyit/webkit/go/internal/webkithook"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/idempotency"
	"github.com/hieunyit/webkit/go/testkit/contract"
	"github.com/hieunyit/webkit/go/webkit"
)

// Authz is a fake module.Authz: permissions held system-wide plus scope ids on which every permission is held.
type Authz struct {
	Global map[string]bool
	Scopes map[uuid.UUID]bool
}

// Allow grants the given permissions system-wide.
func Allow(perms ...string) Authz {
	g := map[string]bool{}
	for _, p := range perms {
		g[p] = true
	}
	return Authz{Global: g}
}

// AllowScopes grants every permission, but only on the given scope ids.
func AllowScopes(ids ...uuid.UUID) Authz {
	s := map[uuid.UUID]bool{}
	for _, id := range ids {
		s[id] = true
	}
	return Authz{Global: map[string]bool{}, Scopes: s}
}

func (a Authz) Check(_ context.Context, perm string, scope *module.ScopeRef) error {
	if a.Global[perm] || (scope != nil && a.Scopes[scope.ID]) {
		return nil
	}
	return &module.PermissionError{Permission: perm}
}

// HasAnyScopePermission reports the permission held system-wide or (every permission is held on its scopes) on any scope.
func (a Authz) HasAnyScopePermission(_ context.Context, perm string) (bool, error) {
	return a.Global[perm] || len(a.Scopes) > 0, nil
}

func (a Authz) ScopeFilter(_ context.Context, perm, _ string) (module.ScopeSet, error) {
	if a.Global[perm] {
		return module.ScopeSet{All: true}, nil
	}
	var ids []uuid.UUID
	for id := range a.Scopes {
		ids = append(ids, id)
	}
	return module.ScopeSet{IDs: ids}, nil
}

// Env is a built test app. Pool is nil for New (no DB).
type Env struct {
	T     *testing.T
	App   *webkit.App
	Pool  *pgxpool.Pool
	Actor uuid.UUID // the fake user every request is made as (unless Anon)
}

// New builds an app with the modules and fake permissions, without a database.
// Only routes whose permission check fails before any query can be exercised.
func New(t *testing.T, authz Authz, mods ...module.Module) *Env {
	t.Helper()
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "testkit-audit-hmac-key-0123456789abcdef")
	e := &Env{T: t, Actor: uuid.New()}
	app := webkit.New(&config.Config{}).Use(mods...)
	app.SetDeps(func(d *module.Deps) { d.Authz = authz })
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("testkit build: %v", err)
	}
	e.App = app
	return e
}

// ConnectDB opens WEBKIT_TEST_DB and applies the core migrations. With no URL configured it skips the test, or fails
// it when WEBKIT_TEST_REQUIRE_DB=1.
func ConnectDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := testdb.URL(t)
	ctx := context.Background()
	pool, err := db.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatalf("testkit connect: %v", err)
	}
	t.Cleanup(pool.Close)
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }() // wraps the shared pool; close error is irrelevant
	if err := migrations.Up(ctx, sdb, "core", migrations.Core()); err != nil {
		t.Fatal(err)
	}
	return pool
}

// ResetModuleSchema drops and re-migrates the module's own schema (named after the module).
//
// Dropping is destructive, so it only runs on a database whose name contains "test" as a whole word (webkit_test,
// test_core) or when WEBKIT_TEST_ALLOW_DROP=1. Otherwise the test fails with t.Fatal and nothing is dropped. NewWithDB
// and NewWithDBContract call it for every module they are given.
func ResetModuleSchema(t *testing.T, pool *pgxpool.Pool, m module.Module) {
	t.Helper()
	resetModuleSchema(t, pool, m)
}

// resetModuleSchema is ResetModuleSchema on testing.TB, so that a test can observe the refusal.
func resetModuleSchema(t testing.TB, pool *pgxpool.Pool, m module.Module) {
	t.Helper()
	testdb.DropSchemas(t, pool, m.Name())
	if m.Migrations() == nil {
		return
	}
	sdb := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sdb.Close() }() // wraps the shared pool; close error is irrelevant
	if err := migrations.Up(context.Background(), sdb, m.Name(), m.Migrations()); err != nil {
		t.Fatal(err)
	}
}

// NewUser inserts a fake active user into core.users and returns its id.
func NewUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO core.users (id, email, name) VALUES ($1, $2, 'T') ON CONFLICT DO NOTHING`, id, id.String()+"@example.com"); err != nil {
		t.Fatal(err)
	}
	return id
}

// AuditCore returns the framework's audit core component on its own, for tests that hand-build an app with
// webkit.New(cfg).UseCore(testkit.AuditCore()).Use(mod) and need Deps.Audit to write real core.audit_log rows
// without installing the full default core (auth, iam, rbac...). Set WEBKIT_KEYS_AUDIT_HMAC in the test first.
// NewWithDB already does this for you.
func AuditCore() module.Module { return audit.New() }

// ReportingCore returns the framework's dataset registry core component on its own (R2): GET /datasets, POST
// /datasets/{id}:query and Deps.Datasets over the Extensions.Datasets of the app's modules, for tests that hand-build
// an app with webkit.New(cfg).UseCore(testkit.AuditCore(), testkit.ReportingCore()).Use(mod).
func ReportingCore() module.Module { return reporting.New() }

// NewWithDB builds an app on the test database (core audit + storage, R3; with the runtime contract check of the core OpenAPI document; for a module's own
// document add contract.Middleware(t, "api/<module>.openapi.yaml") to your app): core + audit, module schemas freshly migrated, a fake
// Actor taken from the X-Actor header, Idempotency-Key middleware, and the fake permissions.
func NewWithDB(t *testing.T, authz Authz, mods ...module.Module) *Env {
	t.Helper()
	return newWithDB(t, authz, nil, mods)
}

// NewWithDBContract is NewWithDB that also checks every exchange of the module's routes against its own OpenAPI
// document (path relative to the test's package, e.g. "../api/<id>.openapi.yaml"): a handler answering what the spec
// does not declare fails the test.
func NewWithDBContract(t *testing.T, authz Authz, spec string, mods ...module.Module) *Env {
	t.Helper()
	return newWithDB(t, authz, []string{spec}, mods)
}

// CheckPluginMigrations runs, without a database, the guard the server applies to a plugin's migrations before
// running them (own schema only, no DO/EXECUTE, SECURITY DEFINER, GRANT, SET ROLE, core.*): a migration it refuses
// would stop `migrate` and so the server.
func CheckPluginMigrations(t *testing.T, p module.Module) {
	t.Helper()
	if p.Migrations() == nil {
		return
	}
	if err := migrations.CheckPluginSchema(p.Name(), p.Migrations()); err != nil {
		t.Fatal(err)
	}
}

func newWithDB(t *testing.T, authz Authz, specs []string, mods []module.Module) *Env {
	t.Helper()
	t.Setenv("WEBKIT_KEYS_AUDIT_HMAC", "testkit-audit-hmac-key-0123456789abcdef")
	pool := ConnectDB(t)
	for _, m := range mods {
		ResetModuleSchema(t, pool, m)
	}
	e := &Env{T: t, Pool: pool}
	e.Actor = NewUser(t, pool)
	app := webkit.New(&config.Config{}).UseCore(audit.New(), webkit.StorageComponent()).Use(mods...). // R3: Deps.Storage
														Middleware(
			contract.Middleware(t, specs...), // every exchange is validated against api/core.openapi.yaml (+ specs)
			func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if id, err := uuid.Parse(r.Header.Get("X-Actor")); err == nil {
						r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: id}))
					}
					next.ServeHTTP(w, r)
				})
			},
		).
		SetDeps(func(d *module.Deps) { d.DB, d.Tx, d.Authz = pool, db.Tx{Pool: pool}, authz })
	// Idempotency-Key per route, inside the permission guard, as Serve installs it: route options such as
	// module.NoReplayStore and TransactionalReplay behave as in production.
	webkithook.SetRouteIdempotency(app, idempotency.Middleware(idempotency.NewPGStore(pool)))
	if err := app.Build(context.Background()); err != nil {
		t.Fatalf("testkit build: %v", err)
	}
	e.App = app
	return e
}

// Resp wraps the recorder with JSON helpers.
type Resp struct{ *httptest.ResponseRecorder }

// JSON decodes the body into a map (nil on failure).
func (r Resp) JSON() map[string]any {
	var m map[string]any
	_ = json.Unmarshal(r.Body.Bytes(), &m) // decode-ignored: documented as nil on failure
	return m
}

// ProblemCode is the `code` of an application/problem+json body.
func (r Resp) ProblemCode() string { s, _ := r.JSON()["code"].(string); return s }

// ReqOpt customises one request.
type ReqOpt func(*reqCfg)

type reqCfg struct {
	hdr  map[string]string
	ct   string
	anon bool
}

// Header sets a request header.
func Header(k, v string) ReqOpt {
	return func(c *reqCfg) {
		if c.hdr == nil {
			c.hdr = map[string]string{}
		}
		c.hdr[k] = v
	}
}

// ContentType overrides the default application/json.
func ContentType(ct string) ReqOpt { return func(c *reqCfg) { c.ct = ct } }

// Anon sends the request without an authenticated Actor.
func Anon() ReqOpt { return func(c *reqCfg) { c.anon = true } }

// As sends the request as the given user id.
func As(id uuid.UUID) ReqOpt { return Header("X-Actor", id.String()) }

// Do performs an in-process HTTP request as Env.Actor (unless Anon/As). body is JSON-encoded when non-nil.
func (e *Env) Do(method, path string, body any, opts ...ReqOpt) Resp {
	e.T.Helper()
	var c reqCfg
	for _, o := range opts {
		o(&c)
	}
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	r := httptest.NewRequest(method, path, &buf)
	if c.ct == "" && body != nil {
		c.ct = "application/json"
	}
	if c.ct != "" {
		r.Header.Set("Content-Type", c.ct)
	}
	for k, v := range c.hdr {
		r.Header.Set(k, v)
	}
	if !c.anon {
		if r.Header.Get("X-Actor") == "" {
			r.Header.Set("X-Actor", e.Actor.String())
		}
		if e.Pool == nil { // no auth middleware without a DB: put the actor into the context directly
			id, _ := uuid.Parse(r.Header.Get("X-Actor"))
			r = r.WithContext(module.WithActor(r.Context(), module.Actor{SubjectType: "user", ID: id}))
		}
	}
	w := httptest.NewRecorder()
	e.App.Handler().ServeHTTP(w, r)
	return Resp{w}
}
