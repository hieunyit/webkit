# webkit - core architecture

Go module: `github.com/hieunyit/webkit` (go.mod at the root). Spec: `docs/spec.md`. Build/test: `make build|test|lint` (Docker golang:1.27), database: `make db`.

## Package map
| Package | Role |
|---|---|
| `go/module` | The contract: Module, Router, Require/Public, Permission, Deps + service interfaces, Extensions |
| `go/webkit` | The app: `New(cfg).UseCore(...).Use(...).Run()`; startup checks, migrations, HTTP, graceful shutdown |
| `go/platform/*` | Public API for modules; the package list and stability tiers are in [public-api.md](guides/public-api.md) (errors/httpx are facades over the versions in `go/internal/platform`) |
| `go/internal/platform/*` (middleware, log, metrics, otel, keys, mail, ratelimit, ops...) | Technical foundation, used by the framework only |
| `go/internal/core/*`, `go/internal/plugins`, `coreExports` | Core packages, see [Core components](#core-components) |
| `go/internal/migrations` | `embed` of `core/*.sql` (`migrations.Core()`) |

Dependencies point one way: module -> `go/module` + `go/platform/*` (public surface: `docs/en/guides/public-api.md`; everything else is in `go/internal`); the core implements the interfaces of `go/module`; `go/module` does not import the core. A module must NOT import another module. Import `go/platform/errors` under the alias `apierr`.

## Main interfaces (`go/module`)
- `Module`: Name, Permissions, Migrations, Routes, Jobs, Events, AuditActions, Settings, Extensions, Init(ctx, Deps). Embed `module.Base` for empty defaults.
- `Router`: GET/POST/PUT/PATCH/DELETE/Handle/Group; every ordinary route MUST have exactly one of `module.Require(perms...)`, `module.Authenticated()` (sign-in only, e.g. /me/*; scoped permissions are checked in the handler) or `module.Public()`; `module.Scoped(func(r)(*ScopeRef,error))` is optional. The framework calls `Authz.Check` for Require (it needs an `Actor` in ctx, otherwise it returns 401).
- `Deps`: `DB *pgxpool.Pool`, `Tx TxRunner`(WithTx), `Authz`(Check, ScopeFilter), `Audit`(InTx), `Users`(Get, GetMany), `Jobs`(Enqueue(ctx, tx, req)), `Events`(Publish(ctx, tx, type, data)), `Notify`(Send(ctx, tx, n)), `Settings`(Get, GetInto), `Config`, `Log`, `Clock`.
- Context: `module.WithActor(ctx, Actor)` / `ActorFrom(ctx)`, set by the authentication middleware. `*PermissionError` (errors.Is `ErrPermissionDenied`).
- `Extensions`: Search, Ownership, Scope, ImportKinds, ExportKinds, Notifications, SavedFilters (interfaces/structs in `ext.go`).
- Optional for components: `ServiceProvider.Provide(*Deps)`, `RegistryAware.SetRegistry(Registry)`, `Runner.Run(ctx)`, `CoreComponent`.

The experimental `module.MachineOnly` option authorizes a machine POST with the single scoped permission `<plugin>:runner`. It adds that permission itself and enables transactional replay. Use it as the sole authorization option. The handler must call `Deps.Machines.RequireInTx` inside the same transaction as the protected work.

```go
r.POST("/rollfix/claim", p.claim, module.MachineOnly("rollfix:runner"))
```

See the [rolling-upgrade fixture](../../tools/contract/testdata/rolling-server/main.go) for the route and transaction.

## Core components
`go/webkit/defaults.go` assembles the core components with `UseCore`, in the order of the `mods` list (this is also the Provide/SetRegistry/Init order). The table lists every element of `mods`; when you add or remove a component, change `mods` and this table, and do not write the total anywhere else.

| Component | Source | Role |
|---|---|---|
| `settings` | `go/internal/core/settings` | System settings, validated against the JSON Schema that modules declare |
| `jobs` | `go/internal/core/jobs` | Postgres job queue (`SKIP LOCKED`), cron schedules |
| `audit` | `go/internal/core/audit` | Append-only audit trail written in the transaction |
| `notify` | `go/internal/core/notify` | In-app notifications, email sent through the job queue |
| `mcp` | `go/internal/core/mcp` | Stateless MCP surface that uses the user's scoped API tokens |
| `rbac` | `go/internal/core/rbac` | Permissions, system and custom roles, role bindings |
| `auth` | `go/internal/core/auth` | Password and MFA sign-in, server-side sessions, CSRF, API tokens |
| `sso` | `go/internal/core/sso` | OIDC relying party, SCIM 2.0, SSO admin endpoints |
| `me` | `go/internal/core/me` | Own profile, preferences, sessions, MFA, API tokens, identities |
| `iam` | `go/internal/core/iam` | User lifecycle, invitations, groups, service accounts |
| `dataio` | `go/internal/core/dataio` | Two-step CSV import, data export |
| `storage` | `go/internal/core/storage` | Object store with one namespace per module or plugin, `Deps.Storage` |
| `search` | `go/internal/core/search` | Global search (Ctrl+K) across the core and modules |
| `reporting` | `go/internal/core/reporting` | Dataset registry for reports (`module.DatasetProvider`) |
| `reports` | `go/internal/core/reports` | Saved dashboards and report execution |
| `privacy` | `go/internal/core/privacy` | Versioned personal data notice and its acknowledgements |
| `system` | `go/internal/core/system` | `/meta`, `/client-errors`, `/api/docs` |
| `plugins` | `go/internal/plugins` | Plugin runtime: registration, enable/disable gate, role and DB pool isolation |
| `coreExports` | `go/webkit/coreexports.go` | The framework's own `core.users` export kind |

Source of truth: `go/webkit/defaults.go` (the `mods` list).

## How a core package registers
Each core package exports `func Component() module.Module` (a Name such as `auth`, `iam`, `rbac`, `audit`... that matches the module regex). `go/webkit/defaults.go` already assembles every core component (see the table above); a project does not call `UseCore` itself. The explicit form, used in tests:
```go
app := webkit.New(cfg).UseCore(rbac.Component(), audit.Component(), auth.Component() /*...*/)
```
`UseCore` differs from `Use`: (1) schema `core`, ONE goose table `core.goose_db_version`, migrations in `go/internal/migrations/core/` (Migrations() returns nil); (2) Init runs before modules; (3) registration order = Provide/SetRegistry/Init order.
The `Build` lifecycle: check names and duplicates (permission, job, subscription, audit action, setting key, route `METHOD path`) and invalid route authorization -> startup error; then `Provide` (the core fills `d.Authz`, `d.Audit`... in the shared Deps) -> `SetRegistry` (the core receives every permission/job/event/setting/route/extension of every component; for example rbac syncs permissions to the database, jobs picks up handlers) -> `Init` (each component gets a copy of Deps with its `modules.<name>` Config and a labelled Log) -> `Runner.Run` (workers) + HTTP. Attach shared middleware with `app.Middleware(...)`, and routes outside /api/v1 (healthz, metrics, SPA) with `app.Mount`.
A core package that serves core routes implements `Routes(r)` like a normal module (paths relative to `/api/v1`). A core package that only provides a service (such as audit) may have no routes.
API errors: always `apierr.Write(w, r, err)` / `httpx.Fail`; `apierr.New(code)`, `PermissionDenied`, `Validation(...)`, and `apierr.Register(code, status, title)` for new codes.

## Migrations: files and numbering
Goose, SQL files `NNNNN_description.sql` (with `-- +goose Up/Down`). The core uses `YYYYMMDDHHMM_description.sql` (one version table, out-of-order runs allowed). Touch only schema `core`; plural table names, uuid ids (UUIDv7 generated in the app), `created_at/updated_at timestamptz`, `version bigint` for editable objects (spec 7.1). Module migrations: a schema equal to `Name()`, version table `<schema>.goose_db_version`, an FS whose root holds `*.sql` (use `fs.Sub` on the `embed`), names `YYYYMMDDHHMM_description.sql`. The app creates the schema before it migrates; `202612010000_init.sql` only creates the extensions ltree, pg_trgm and citext. Set `migrate.on_start=false` to run migrations in a separate Job (`app.Migrate`).

## Testing
- Unit: `make test` (or `docker run ... go test ./go/<pkg>/...`, see COMMON.md).
- With Postgres: `make db`, then `WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable'` and run docker with `--network host`; integration tests call `t.Skip` when the variable is missing. Use your own schema/table names or clean up the data, so that agents do not collide.
- Routes/guards: build `webkit.New(&config.Config{}).UseCore/Use(...).SetDeps(func(d){ d.Authz = fake })`, then `Build(ctx)` and call `Handler()` with httptest (see `go/webkit/app_test.go`).
- Name tests after the feature code (`TestAUTH01_...`).

## Configuration
`webkit.yaml` < env `WEBKIT_<KEY>` (dots -> `_`, upper case). A secret key (`*secret`, `*password`, `db.url`...) in the file -> the app refuses to start; set it through env (`WEBKIT_DB_URL`). Main keys: app.name, app.base_url, app.deploy_env, app.token_prefix, locales, default_locale, http.addr, db.url, db.max_conns, features.*, migrate.on_start; modules read `modules.<name>.*` through `Deps.Config`.

## Wiring
`cmd/server/main.go` only has `app := webkit.New(webkit.MustLoadConfig()); registerPlugins(app); app.UsePlugin(extraPlugins...); app.Run()` (`registerPlugins` is in `plugins_gen.go`, generated by `make plugin-sync` from the `plugins/*/plugin.yaml` manifests; a project made with `create-webkit-app` uses `app.Use(<module>.Module())` as in spec 4.1). All core wiring is in `go/webkit`: `defaults.go` (the core components in the [table above](#core-components), UseCore in Provide/SetRegistry/Init order, installed by `Run`/`RunCommand` when the project has not called `UseCore`), `serve.go` (the standard middleware chain, the mounts `/healthz`, `/api/docs`, the SPA with a strict CSP and security headers, `/.well-known/security.txt`, and the separate ops port 9090 for `/metrics` and `/readyz`), `cli.go` (the commands `serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|routes`). The build version is set with `-X github.com/hieunyit/webkit/go/webkit.Version=...`. `App.Start` (validate+connect+migrate+Build), then `App.Serve`; the app and the tests share `migrations.Up`. Real projects come from `tools/create-webkit-app` (go.mod has `require github.com/hieunyit/webkit` and no framework code; `--webkit-path` points to a local checkout for dev/CI). Operations: `docs/en/runbook.md`.
