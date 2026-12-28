# `go/testkit` and `go/testkit/contract`

Tier: test-support. Source: [testkit.go](../../../../go/testkit/testkit.go), [querycount.go](../../../../go/testkit/querycount.go), [xpermission.go](../../../../go/testkit/xpermission.go), [contract](../../../../go/testkit/contract). Examples: [example_test.go](../../../../go/testkit/example_test.go), [inventory module_test.go](../../../../plugins/inventory/backend/module_test.go).

An in-process app, a test DB, a fake user and fake permissions.

```go
func New(t *testing.T, authz Authz, mods ...module.Module) *Env       // no DB
func NewWithDB(t *testing.T, authz Authz, mods ...module.Module) *Env // needs WEBKIT_TEST_DB
func NewWithDBContract(t *testing.T, authz Authz, spec string, mods ...module.Module) *Env
func Allow(perms ...string) Authz       // global permissions
func AllowScopes(ids ...uuid.UUID) Authz // every permission, only on these scopes
func (e *Env) Do(method, path string, body any, opts ...ReqOpt) Resp
```

`Env{T, App, Pool, Actor}`. `ReqOpt`: `Anon()`, `As(id)`, `Header(k, v)`, `ContentType(ct)`. `Resp` is an `*httptest.ResponseRecorder` with `JSON()` and `ProblemCode()`.

- `New`: can only test paths that are refused before a query.
- `NewWithDB`: core audit + storage, **drops and migrates again** the schema of each module, has `Idempotency-Key`, and checks every exchange against the core OpenAPI. Without `WEBKIT_TEST_DB` the test is skipped, or fails when `WEBKIT_TEST_REQUIRE_DB=1`.
- Schemas are dropped only when the DB name contains `test` (for example `webkit_test`) or `WEBKIT_TEST_ALLOW_DROP=1`.

```go
e := testkit.New(t, testkit.Allow(), pingModule{})
w := e.Do(http.MethodPost, "/api/v1/ping", nil)
if w.Code != http.StatusForbidden || w.ProblemCode() != "permission_denied" {
	t.Fatalf("got %d %s", w.Code, w.Body.String())
}
```

## Other tools

| Function | Used for |
|---|---|
| `ConnectDB(t)`, `ResetModuleSchema(t, pool, m)`, `NewUser(t, pool)` | Assembling the app yourself. |
| `AuditCore()`, `ReportingCore()` | Single core components for `UseCore`. `AuditCore` needs `WEBKIT_KEYS_AUDIT_HMAC`. |
| `CheckPluginMigrations(t, p)` | Runs the plugin migration guard without a DB. |
| `CheckXPermission(t, routes, known, specs...)`, `XPermissionProblems` | Compares `x-permission`/`x-public` in the OpenAPI with the registered routes (`App.Routes`). |
| `QueryCounter` | Attach with `App.SetDBTracer`; `Budget(t, label, limit, fn)` catches N+1. Run sequentially (`go test -p 1`). |
| `NewDirectory`, `CoreStats`, `FoldName`, `Directory` | Aliases of [moduletest](moduletest.md). |

## contract

```go
func Middleware(t testing.TB, moduleSpecFiles ...string) func(http.Handler) http.Handler
```

Put it **outermost** (`App.Middleware`). It checks that every request/response matches an operation in `core.openapi.yaml` and the module's spec (paths are relative to the test package directory); a mismatch fails the test. A bad request is reported only when the server answers below 400; responses are always checked. Paths that are in no spec are ignored.

## Pitfalls

- `testkit` does not run real auth, rate limiting or CSRF.
- `Env.Do` sends `Content-Type: application/json`; a PATCH with `MergePatch()` needs `ContentType("application/merge-patch+json")`.
