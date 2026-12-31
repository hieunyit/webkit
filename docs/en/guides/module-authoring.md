# Writing a business module

This guide is for authors of modules (`go/module`) and follows the order of the work (commands to run and check every day: [the dev loop](dev-loop.md)): [create](#1-create), [declare](#2-declare), [migrate](#3-migrate), [test](#4-test), [ship](#5-ship). After that comes a [reference by task](#reference-by-task) for each API. Every API there is opt-in: older modules keep working as before.

## 1. Create

Choose between a plain module and a plugin with the [decision table](module-vs-plugin.md). New business features should be **plugins**: backend and frontend live together in `plugins/<id>/`, with a manifest that declares permissions. Module code does not change when it is packaged as a plugin; what is specific to plugins (manifest, capabilities, isolation, lifecycle) is in [plugins.md](plugins.md).

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts             # once: dependencies of the plugin CLI
node tools/webkit-plugin/bin/webkit-plugin.mjs new assets --crud   # generates plugins/assets/ and runs sync
go mod tidy                                                      # adds the plugin's Go dependencies to go.mod
(cd web && npm install)                                          # adds the plugin workspace to web/package-lock.json
node tools/webkit-plugin/bin/webkit-plugin.mjs sync              # generate API types after installing web dependencies
```

The CLI prints these steps on its `next:` lines. If you skip `go mod tidy`, `go build` can fail on a missing module; if you skip `npm install`, `doctor` reports `WEBKIT-GEN-001`. Other options (`--profile`, `add capability`, `doctor`, `preflight`) are in [plugins.md](plugins.md#developing-plugins-with-the-cli).

A plain Go module (not packaged as a plugin) is a type that implements `module.Module`, attached to the app with `Use`:

```go
func main() { webkit.New(webkit.MustLoadConfig()).Use(hello.Module()).Run() }
```

The smallest example (one permission, one route, no DB) is [examples/hello](../../../examples/hello/hello.go). Run `go mod tidy` after adding a new import.

### The API surface you may import

A module imports only the public packages listed in the table in [public-api.md](public-api.md) (including `go/platform/{dataset,twophase,upload}` and `go/module/moduletest`; each package has a stability tier). Everything else is in `go/internal/...`, and the Go compiler blocks imports of it from outside `go/`. Two common replacements:

- `system.OpenAPIProvider` → `module.OpenAPIProvider` (the same interface, see [OpenAPI](#a-modules-openapi-in-apidocs)).
- A test that needs real audit writes without the whole core: `webkit.New(cfg).UseCore(testkit.AuditCore()).Use(mod)` (instead of `audit.New()`).

### Worked example: inventory

`plugins/inventory` is the sample plugin that uses the APIs in this document (Go in `backend/`, UI in `frontend/`). Use the table below to find the implementation of a specific feature. Module code does not change when it is packaged as a plugin; what is specific to plugins (manifest, capabilities, isolation, lifecycle) is in [plugins.md](plugins.md).

| Task | How inventory does it | File |
|---|---|---|
| List | `pagination.ServeList(w, r, m.deps.Pages, listSchema, ListSource{Prepare: AndScope, Fetch, Count, Expand: {"owner_user": m.expandOwners}})`; sort keys are read from the `db` tag | handlers.go |
| Body validation | the struct `resourceInput` with `validate`/`code`/`msg` tags; shared by create, patch, archive and import | handlers.go, ext.go |
| Reading dynamic rows | `SELECT r.* ...` + `pgx.CollectRows(rows, pgx.RowToStructByName[store.InventoryResource])` (sqlc.yaml enables `emit_db_tags`) | store.go |
| API type | `Resource` embeds the sqlc row; json tags and hidden fields (`version` → `json:"-"`) are declared with `go_struct_tag` in sqlc.yaml | store.go, sqlc.yaml |
| Creating with a scope | `module.ScopeFromBody("scope_id", "inventory", "customer")`, without re-reading `r.Body` | module.go |
| Preconditions | `module.MergePatch()` (415) and `module.RequireIfMatch()` (428), run after the permission check | module.go |
| Write + audit + event | `module.Write(ctx, m.deps, fn)`; `change(action, res, reason, diff)` builds the `module.Change` (nil when there is no diff) | handlers.go, store.go |
| PATCH / archive | `m.rows().Update(r, tx, id, func(next) { return crud.Apply(next, &patch) })`; the archive dry run uses `Preview` | handlers.go, store.go |
| Import | `crud.ImportKind(crud.ImportSpec[Resource]{Parse, Find, Merge, Insert, Update})`; the natural key is the name of an active resource | ext.go |
| Metadata | `module.Perm`, `module.Action`, `module.Column` | module.go, ext.go |
| Service | `Provides()` → `inventory.resources` (interface `inventory.Resources`) | module.go, ext.go |
| DSAR | `PersonalData` exports the resources a user owns; there is no `Anonymize` because only `owner_user_id` is kept | ext.go |
| Configuration | `Config{SearchLimit}` read with `Deps.Config.Decode`; can be set through the env alone, `WEBKIT_MODULES_INVENTORY_SEARCH_LIMIT` | module.go |
| API docs | `plugins/inventory/openapi.go`: `//go:embed api/inventory.openapi.yaml`; backend `OpenAPI() []byte { return inventory.OpenAPISpec }` | module.go |
| Owner | `checkOwner` through `Deps.Users` (`core_api.users_public`), no FK to `core.users`; `owner_user` (a UserRef with email) through `core_read: users_contact` | store.go, handlers.go |
| Plugin | `New() module.Plugin` + `Manifest()`; `plugin.yaml` declares capabilities; `cmd/server/plugins_gen.go` registers it | module.go, ../plugin.yaml |

Inventory does not implement `ScopeProvider`: it has no customer table, and a scope is only a UUID. A module with a scope table should also implement `BatchGet` (see [ScopeProvider.BatchGet](#scopeproviderbatchget)).

## 2. Declare

Embed `module.Base` and implement only the methods you need. `Name()` must match `[a-z][a-z0-9_]{1,30}`: it is also the DB schema name, the i18n namespace and the log label.

| Method | What it declares |
|---|---|
| `Permissions()` | Permission codes (`resource:write`), vi/en descriptions, default roles |
| `Routes(r)` | Routes under `/api/v1`; each picks `module.Require`, `Public` or `Authenticated` |
| `Migrations()` | Goose files of the module's own schema ([step 3](#3-migrate)) |
| `Jobs()`, `Events()` | Job handlers and event subscribers |
| `AuditActions()` | Audit actions and the [field allowlist](#allowlist-of-audit-fields-auditactionwithfields-auditentryfields) |
| `Settings()` | The module's system settings |
| `Extensions()` | Search, ownership, scope, import/export, personal data, datasets... |
| `Init(ctx, deps)` | Receives `module.Deps` (DB, Tx, Authz, Audit, Users, Jobs, Events...) |

Short metadata declarations: `module.Perm(code, vi, en, roles...)`, `module.Action(code, vi, en)`, `module.Column(key, vi, en)`. For a plugin, permissions and capabilities must also be in `plugin.yaml`; run `make plugin-sync` after editing the manifest.

A module's routes and spec:

### Route preconditions: `module.MergePatch()`, `module.RequireIfMatch()`

```go
r.PATCH("/items/{id}", m.patch, module.Require("item:write"), byID, module.MergePatch(), module.RequireIfMatch())
```

- `MergePatch()`: 415 `unsupported_media_type` when the Content-Type is not `application/merge-patch+json` (parameters such as `; charset=utf-8` are allowed).
- `RequireIfMatch()`: 428 `if_match_required` when the `If-Match` header is missing. Comparing it with the version (412) is still the handler's job, see `crud.Rows`.
- Order: authentication → permission check (401/403) → 415 → 428 → `WithMiddleware` → handler. A refused request never reaches the handler.

### Taking the scope from the body: ScopeFromBody

```go
r.POST("/resources", m.create, module.Require("resource:write"), module.ScopeFromBody("scope_id", "inventory", "customer"))
```

- The router reads the body once, at most 1 MiB; a larger body is 413.
- The permission is checked on the scope `{inventory, customer, body.scope_id}`.
- When the field is missing or `null`, the permission is checked globally. When it is not a UUID, the response is 422.
- The handler gets the body intact and can read it again. The module does not need to read and refill `r.Body`.
- Cannot be combined with `Scoped`.

### Route options: WithTimeout, Streaming, WithMiddleware, NoReplayStore

There is no hard 30s timeout in the shared middleware chain any more. Deadlines are now set per route:

- **Default:** `server.request_timeout`, 30s by default.
- **`module.WithTimeout(d)`:** a deadline for this route, which also moves the server's write deadline. Use it for long synchronous exports.
- **`module.Streaming()`:** for SSE or chunked downloads. The route has no request deadline, no write deadline, and the header `X-Accel-Buffering: no`.
  - Flush with `http.NewResponseController(w).Flush()`.
  - The handler must exit when `r.Context()` ends.
  - Cannot be combined with `WithTimeout`.
- **`module.WithMiddleware(mw...)`:** middleware for this route, outermost first. It runs after authentication and the permission check, so a refused request never reaches it.
- **`module.NoReplayStore()`:** for a route that returns a one-time secret (API token, TOTP secret, recovery codes, enrollment
  token). The `Idempotency-Key` middleware still holds the key but does not store the response (headers, body) in
  `core.idempotency_keys`:
  - A duplicate request while the first is running: 409 `idempotency_key_in_progress`, as by default.
  - The same key and body again after a 2xx response: 422 `idempotency_key_reused`. The handler does not run again and
    the old response is not replayed. A client that lost the first response sends a new request with a new key, gets a new secret,
    and should revoke the secret it never received.
  - After a response other than 2xx (4xx, 5xx): the key is dropped, and the same key makes the handler run again.
  - A route without this option keeps the default behavior (stored and replayed). The core routes that issue secrets already have it.
    This is the only mechanism: the middleware does not guess from the path, so a route that issues secrets without this option gets its response stored. At registration, a POST route whose path ends in something like `/tokens`, `/api-tokens`, `/scim-tokens`, `/mfa-factors` or `/recovery-codes:regenerate` without this option (and without `TransactionalReplay()`) is logged as one `WARN` line with the method, path and module. A
    `TransactionalReplay()` route bypasses the idempotency store entirely, so it does not need this option.

### Detection of duplicate routes

At startup, two routes with the same method and path are detected, even when they are in two different modules or use different parameter names (`/items/{id}` and `/items/{item_id}`). `Build` then returns an error that names both modules, for example: `duplicate route "GET /api/v1/items/{}" in modules "first" and "second"`.

### A module's OpenAPI in /api/docs

A module implements `module.OpenAPIProvider` (an optional interface, `go/module/openapi.go`) to have its spec merged into the API documentation:

```go
//go:embed api/inventory.openapi.yaml
var openAPISpec []byte

// OpenAPI contributes the spec to /api/docs and /api/openapi.json.
func (m *Module) OpenAPI() []byte { return openAPISpec }
```

- `GET /api/docs` (requires sign-in): a self-hosted Redoc 3.2.0 (gzip embedded in the binary, refreshed with `tools/vendor-redoc.sh`). The page has no inline script; its own CSP `system.DocsCSP` only relaxes `style-src 'unsafe-inline'` for Redoc's CSS-in-JS. Redoc telemetry is off and the CSP blocks every outbound connection.
- `GET /api/openapi.json` (or `/api/docs?format=json`): the core spec + every module, as JSON.
- Merge rules: a `$ref` to `core.openapi.yaml#...` becomes an internal ref; a module's components are renamed to `<module>.<Name>` (e.g. `inventory.Resource`), so two modules that both have `Item` do not collide. Paths get the mount prefix: the module's `servers[0].url` minus `/api/v1` (e.g. `/api/v1/billing` → `/billing/...`).
- A merge error makes `SetRegistry` return an error and the server does not start. Errors include: a path+method that duplicates the core or another module (different parameter names still count as a duplicate), a duplicate `operationId`, a `$ref` to another file, a dangling `$ref`, a `servers` value outside `/api/v1`. A project that uses webkit checks this by starting the app on a throwaway database: `go run ./cmd/server routes` (the command runs migrations, builds the app and prints the routes, and exits with an error when merging fails). The framework's internal tests call `system.MergeOpenAPI` directly, but that package is in `go/internal`, so code outside the webkit repo cannot import it.

#### Request validation against the spec at runtime, and the changelog
- The merged spec is also what the server validates requests with (`api.validate_requests`: `off` | `log` | `enforce`; the default is `log` when `app.deploy_env=production` and `enforce` elsewhere and in tests). This step comes after the permission check and before `WithMiddleware` and the handler. A module writes nothing extra: any route whose METHOD + path matches an operation in the spec is validated.
- Validated: JSON bodies (`application/json`, `*+json`), query and path parameters. Not validated: headers/cookies (If-Match and Idempotency-Key keep the handler's 428/400), multipart and other non-JSON bodies, `Streaming()` routes, SCIM, and bodies of `r.Batch` (the `batch` package validates them and returns `batch_too_large`/428). `format` (uuid, email...) is not checked at this step; handlers still parse ids as before.
- A violation is a 422 `validation_failed` with one entry per error: `pointer` (a JSON pointer, e.g. `/labels/Bad`) or `parameter`, and `code` (`required`, `too_long`, `not_in_enum`, `unknown_field`...). A wrong Content-Type, broken JSON, a body that is too large and a missing body are still answered by the handler (415/400/413). A route that is not in the spec is not blocked, so an operation missing from the spec does not get this layer: keep the spec complete.
- What this means when writing a spec: the spec must match the handler, or valid requests get a 422 in dev/test. Error messages from this step are generic (e.g. "The value must be one of: server, database, cluster"); the handler's own messages remain only for errors the spec cannot express.
- Changelog: add `info.x-changelog` (newest first, `{version, date, changes[]}`, the first entry matching `info.version`; required by Spectral `wk-changelog`). `/api/docs` shows a "Changelog" section with the core changelog and that of each module.
- Zod for forms: `npm run gen:api` generates `api/schema.zod.ts` next to `schema.d.ts` (one export `XSchema` per component, `XInputSchema` without readOnly fields, `<OperationId>BodySchema` for inline bodies). Forms use `.pick/.extend/.refine` on the generated schemas instead of hand-written ones.

## 3. Migrate

`Migrations()` returns an `fs.FS` with goose files `*.sql` (`-- +goose Up` / `-- +goose Down`) right at its root:

```go
//go:embed migrations/*.sql
var migrationFS embed.FS

func (*Module) Migrations() fs.FS {
	sub, _ := fs.Sub(migrationFS, "migrations") // cannot fail: the directory is embedded
	return sub
}
```

- Only touch the schema that equals `Name()`. The app creates the schema before migrating; the version table is `<schema>.goose_db_version`.
- File names are `YYYYMMDDHHMM_description.sql`. Do not edit a released migration: add a new file with a later timestamp than the last one.
- Prefer expand-only changes, so that an image rollback still runs on the new schema ([runbook 2.0b](../runbook.md#20b-upgrades-rollback-and-multiple-replicas)).
- The app migrates at startup when `migrate.on_start` is on; production normally turns it off and runs the `migrate` command in a separate Job.
- An `isolated` plugin runs its migrations with its own DB role and has its SQL checked: see [plugin-security-rules.md](plugin-security-rules.md) and [plugin-isolation.md](plugin-isolation.md).

Conventions for columns and data types: [ARCHITECTURE.md](../ARCHITECTURE.md#migrations-files-and-numbering). Example: `plugins/inventory/backend/migrations/`.

## 4. Test

- **Without a DB:** `testkit.New(t, testkit.Allow("greeting:read"), hello.Module())` builds an app with fake permissions. Use it only for paths that do not query the DB, for example 401/403 checks. Sample: [examples/hello/hello_test.go](../../../examples/hello/hello_test.go).
- **A plugin, without a DB:** `go/module/moduletest` fakes the Directory, capabilities, datasets, workspace... ([plugins.md](plugins.md#unit-tests-without-a-database-gomodulemoduletest)).
- **With a DB:** set `WEBKIT_TEST_DB` to a separate, disposable test DB. `testkit.NewWithDB` builds the app on it; `testkit.NewWithDBContract` also compares exchanges with the OpenAPI spec. Without the variable the tests are skipped (`go test -v` shows it). Run `go test -p 1` when several packages share one DB.
- **Permissions:** test the denied case too, and a valid ID that belongs to another scope.
- **Before committing (plugins):** `webkit-plugin preflight <id>`; add `--fast` while you are editing.

Commands by the scope of the change: [docs/ai/TASKS.md](../../ai/TASKS.md).

## 5. Ship

1. Regenerate files and check them: `make plugin-sync`, `make plugin-check` (plugins). Do not edit generated files by hand.
2. A plugin that asks for more permissions must be approved: review `plugins.capabilities.json`, and an admin approves again after the deploy ([plugins.md](plugins.md#isolation-levels-tiers-and-approval)).
3. Deploy: run `migrate` before the new binary serves traffic ([plugins.md](plugins.md#deploying), [upgrading.md](upgrading.md)).
4. Enable the plugin: the skeleton sets `default_enabled: false`, so after the first deploy the plugin is disabled (menu hidden, routes return 404 `plugin_disabled`). A super admin enables it in System › Plugins. Approve a `pending_approval` plugin first ([plugins.md](plugins.md#isolation-levels-tiers-and-approval)). To have it on from the first install, set `default_enabled: true` before deploying.

## Reference by task

| You need | Section |
|---|---|
| Lists, pagination, filtering by scope | [Lists](#lists-and-queries) |
| Writing data, validation, audit, import, bulk | [Writes](#writing-data-and-audit) |
| Services between modules, scope, configuration, personal data, datasets | [Integration](#integrating-with-the-core) |
| Jobs, events, shutdown | [Background work](#background-work) |
| Files, uploads, multi-step operations | [Storage](#file-storage-depsstorage) |
| UI | [Frontend](#frontend) |

## Lists and queries

### Paginated lists: `Deps.Pages` and `pagination.ServeList`

In `Init`, every module receives `Deps.Pages` (type `module.PageCodec`). This codec signs page tokens with the key `WEBKIT_KEYS_PAGE_TOKEN`, separately per module name. Modules therefore no longer encode cursors themselves.

A list handler declares only a `query.Schema` (an allowlist of filter and sort columns) and a `pagination.ListSource`:

```go
var schema = query.Schema{
	Fields:      map[string]query.FieldSpec{"status": {Column: "r.status", Kind: query.KindString}},
	SortFields:  map[string]string{"name": "r.name", "created_at": "r.created_at", "id": "r.id"},
	DefaultSort: []query.SortTerm{{Field: "created_at", Column: "r.created_at", Desc: true}},
	IDColumn:    "r.id",
}

func (m *Mod) list(w http.ResponseWriter, r *http.Request) {
	pagination.ServeList(w, r, m.deps.Pages, schema, pagination.ListSource[Item]{
		Prepare: func(ctx context.Context, l *pagination.List) error {
			set, err := m.deps.Authz.ScopeFilter(ctx, "item:read", "customer")
			l.AndScope(set, "r.scope_id") // or l.And(cond, args...) with placeholders starting at l.NextArg()
			return err
		},
		Fetch: m.fetch, // SELECT ... WHERE where ORDER BY orderBy LIMIT limit
		Count: m.count, // optional, used when include_total=true
		Key:   func(it Item, f string) any { /* return the value of sort column f: time.Time, uuid, string */ },
	})
}
```

- `ParseList` reads the parameters `page_size`, `page_token`, `include_total`, `order_by`, `fields`, `expand` and the filters in the schema.
- A modified token, or a token reused with another filter or `order_by`, is 400.
- Sort columns must be NOT NULL. The id column is the tie-breaker.
- To control each step yourself, use `ParseList`, `l.Where()`, `l.CountWhere()` and `ListPage`.

### Lists: `ListSource.Expand` and sort keys read from tags

```go
pagination.ServeList(w, r, m.deps.Pages, schema, pagination.ListSource[Item]{
	Prepare: ..., Fetch: m.fetch, Count: m.count, // Key left empty
	Expand:  map[string]func(context.Context, []Item) error{"owner_user": m.expandOwners},
})
```

- `Expand`: a `?expand=` value that is not in the map is a 400 `invalid_request` before any query. The hook of each value is called once on the page of results; when a hook fails, the request fails. A nil map keeps the old behavior.
- `Key` nil: sort keys are read by reflection from the field whose `db` tag (then `json`) equals the column name without its alias (`r.created_at` → `created_at`), including embedded structs. A column without a field returns 500 before any query, never a broken cursor. To use it directly: `pagination.RowKey[T](sorts)`.

### Counting rows hidden by scope: `hidden_count`

A list filtered by permission scope must say how many rows match the filter but lie outside the scope, and return only that number. It never returns ids or contents of hidden rows.

- Add the scope condition with `l.AndScope(set, col)` or `l.AndScopeCond(cond, args...)` (for example `provider.Condition(col, ids, l.NextArg())`). Do not use `l.And` for scope conditions, because `And` treats them as the caller's filter.
- The client sends `include_hidden_count=true`. `RunList`/`ServeList` then calls `ListSource.Count` again with `l.HiddenWhere()`: every condition that is not a scope condition, `AND NOT COALESCE(<scope condition>, FALSE)`. The result goes into `Page.HiddenCount` (`hidden_count`). The module writes nothing extra.
- It is computed only on request, because it costs one more count query. `ScopeSet.All` (super admin, global permission) returns 0 without a query. A caller with no scope at all (an empty `ScopeSet`) does not get the field, so the number does not leak to someone without any permission on the collection.
- A handler that writes its own SQL: use `l.HiddenWhere()` directly. `where == ""` means 0; `ok == false` means leave the field out.
- OpenAPI: add `$ref: core.openapi.yaml#/components/parameters/IncludeHiddenCount` to the list GET. `hidden_count` is already in the `Page` schema.
- Web: `<ListPage hiddenCount={data?.hidden_count} />` or `<HiddenCountNote count={...} />` shows "N items are hidden by your permission scope".

## Writing data and audit

### Write + audit + event in one tx: `module.Write`

```go
res, err := module.Write(ctx, m.deps, func(tx pgx.Tx) (Item, *module.Change, error) {
	it, err := m.q.WithTx(tx).InsertItem(ctx, p)
	return it, &module.Change{
		Audit: module.AuditEntry{Action: "item.create", TargetType: "item", TargetID: it.ID, Changes: diff},
		Event: "billing.item.created", Data: map[string]any{"id": it.ID},
	}, err
})
```

- `fn` runs in `Deps.Tx`; when `Tx` is nil, a transaction is opened on `Deps.DB`.
- The returned `Change` is audited (`Audit.InTx`) and its event published (`Events.Publish`) **in the same tx**.
- An error at any step (fn, audit, publish) rolls everything back; `Write` returns the zero T and the error.
- `Change` nil: commits without audit. Use it for a PATCH that changes nothing, or a dry run.
- With a `Change` but a nil `Deps.Audit`, it returns `module.ErrNoAudit`: a write is never committed without audit. With a nil `Deps.Events`, only the event is skipped (unit tests).
- When you are already in a tx (`CommitRow`, `Transfer`), call `m.deps.Record(ctx, tx, change)`.

### Declarative validation: `platform/validate`

No extra dependency. Declare rules with tags on the request struct:

```go
type createBody struct {
	Name   string            `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"The name must be 1-120 characters"`
	Kind   string            `json:"kind" validate:"oneof=server|database|cluster"`
	Note   *string           `json:"note" validate:"trim,runes=..500"`
	Labels map[string]string `json:"labels" validate:"labels"`
}
if err := validate.Decode(r, &body); err != nil { httpx.Fail(w, r, err); return } // or validate.DecodeMergePatch
```

| Rule | Meaning | Default error code |
|---|---|---|
| `trim` | `strings.TrimSpace` in place (string, *string) | — |
| `required` | a string that is not empty after trimming; a non-nil pointer/map/slice | `required` |
| `runes=MIN..MAX` | length in characters, one end may be left out | `too_short` / `too_long` |
| `oneof=a\|b` | a value from the list | `not_in_enum` |
| `labels` | as `httpx.ValidateLabels`; map[string]*string skips null values (merge patch deletes a label) | per key |

- A nil pointer (a field missing from a PATCH) skips every rule except `required`.
- The tags `code` and `msg` replace the field's code and message (except for `labels`).
- Errors use the existing 422 `validation_failed` format; the pointer is `/<json name>`.
- For extra checks (by actor, by DB), use `validate.Fields(&body)`, append your `FieldError`s and return `apierr.Validation(errs...)`.
- Import reuses the same struct: `validate.Columns(validate.Fields(&in))` gives a map of errors per column.
- A bad tag is a programming error: `Fields` panics (the recoverer returns 500), so every route needs at least one test.

### PATCH with a row lock, If-Match and automatic diff: `platform/crud`

```go
rows := crud.Rows[Item]{
	Lock:    func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Item, error) { /* SELECT ... FOR UPDATE; db.NotFound */ },
	Store:   func(ctx context.Context, tx pgx.Tx, next Item) (Item, error) { /* UPDATE ... version+1 WHERE version=$n; 412 when it loses */ },
	Version: func(it Item) int64 { return it.Version },
}
var patch struct { // allowlist of editable fields
	Name   *string            `json:"name" validate:"trim,runes=1..120"`
	Labels map[string]*string `json:"labels" validate:"labels"`
}
// inside module.Write:
res, diff, err := rows.Update(r, tx, id, func(next *Item) error { return crud.Apply(next, &patch) })
return res, changeOrNil(diff), err
```

- `Rows.Update`: locks the row, compares `If-Match` with the version (428 missing, 412 mismatch, 404 not found), lets `edit` change a copy, and calls `Store` only when `crud.Diff` is not empty. `diff == nil` means nothing changed: no write, no version bump, no audit.
- `Rows.Preview`: the same checks and `edit`, but no write (a dry run). `Rows.Apply`: like Update without a request (imports, jobs); the version is still checked in `Store`.
- `crud.Apply(dst, patch)`: copies each non-nil `*V` field to the field with the same JSON name; `map[string]*V` is merged into a copy of the map (null deletes). A patch field that the row lacks, or of the wrong type, returns an error. JSON null cannot clear a field through `*V`; handle nullable fields yourself.
- `crud.Diff(before, after, fields...)` returns `{"before": {...}, "after": {...}}` by JSON name. Fields with `json:"-"` (version, secrets) never reach the audit.
- `edit` must replace maps/slices instead of modifying them in place (`Apply` already does), or the diff will not see the change.

### Import by natural key: `crud.ImportKind`

`crud.ImportKind(crud.ImportSpec[T]{...})` returns a `module.ImportKindV2` (`create_only`, `upsert`). The module declares:

- `Parse`: a CSV row to a record, with errors per column;
- `Find`: finds the existing record by key (tx is nil in the preview, and the commit tx at commit);
- `Merge`: merges the new record into the old one, or returns an error (another scope, an immutable field);
- `Insert`, `Update`: write with audit through `Deps.Record`. `Update` receives the diff.

The adapter decides `create` / `update` / `unchanged` (empty diff), reports `KeyColumn` = `ExistsMessage` for a duplicate key in `create_only`, plans each row again inside the commit tx, and implements the older `ValidateRow`/`CommitRow` as `create_only`.

### ImportKindV2: mode, scope, params

When an ImportKind also implements `module.ImportKindV2`, it receives a `module.ImportRequest{Mode, Scope, Params}`.

- Methods to implement: `Modes()`, `ValidateRowV2` and `CommitRowV2`.
- `ValidateRowV2` returns an `ImportRowPlan{Errors, Action}`, where Action is `create`, `update` or `unchanged`. The preview counts by this Action. An `unchanged` row is not committed.
- A mode that is not in `Modes()` is refused at `POST /imports` (422).
- An older kind, with only `ValidateRow` and `CommitRow`, works as before and accepts every mode.

### Bulk operations: `r.Batch` + `platform/batch`

`POST /<collection>:batch<Action>` with the body `{ids: [...]}` or `{filter: {...}}`, at most 200 items. Write a function that works on
ONE object inside a tx (extracted from the single-object handler so that both share it), then:

```go
r.Batch("/resources:batchDelete", batch.Handler(batch.Spec[batch.None]{
	Deps:       func() module.Deps { return m.deps },
	Permission: "resource:archive",           // checked on the scope of EACH object
	Scope:      m.batchScopes,                // ids -> scope, one query
	Filter:     m.batchFilter("resource:archive"), // optional: "select all N results"
	Apply: func(ctx context.Context, tx pgx.Tx, id uuid.UUID, _ *batch.None) (*module.Change, error) {
		return m.deleteIn(ctx, tx, id)
	},
}), module.Require("resource:archive"), module.AnyScope(scopeKind))
```

Use `Mode: batch.PerItem` for an action whose items are independent; put email and other work outside the DB in `batch.AfterCommit`. Details,
the HTTP contract and a sample OpenAPI: [bulk-actions.md](bulk-actions.md). A full example: `plugins/inventory/backend/batch.go`.

### Allowlist of audit fields: `AuditAction.WithFields`, `AuditEntry.Fields`

Declare the keys of `AuditEntry.Changes` that an action may write to the audit log. Keys outside the list are dropped.

```go
func (*Module) AuditActions() []module.AuditAction {
	return []module.AuditAction{
		module.Action("item.update", "Sửa item", "Update item").WithFields("name", "status", "labels"),
	}
}
```

- A diff of the form `{"before": {...}, "after": {...}}` (made by `crud.Diff`) still works: the allowlist filters the keys inside before/after.
- `AuditEntry.Fields` overrides the action's allowlist for one entry. `WithFields()` without arguments means no `changes` are written.
- The denylist (`password`, `token`, `secret`, `api_key`, ...) applies at every level, even to allowed fields.
- An action without an allowlist uses the backward compatible default: scalars, lists of scalars and their before/after pairs are kept. Free-form nested objects are dropped, with one log warning per action.
- The allowlists of core actions are in `go/internal/core/audit/redact.go` (`coreAuditFields`).
- Plugins: the `changes` of one entry are at most 1 MiB (1048576 bytes, measured on the text form of the `jsonb`, fixed). Above that `core_api.audit_append` refuses with SQLSTATE `22023` and the plugin's whole transaction rolls back. Record ids, changed fields and a short summary, not whole documents or long lists.

### A write refused by a handler is audited automatically

A module does not need to audit its refusal of a write. The handler only returns `apierr.PermissionDenied(perm)` (or `module.ErrPermissionDenied`, `self_action_forbidden`) through `httpx.Fail`.

Error messages:
- `title`, `detail` and `message` are written in English and short. The UI translates by `code` with `pointer`/`parameter`.
- Do not put `err.Error()` in a message; use `.WithCause(err)`.
- Errors in query parameters use `apierr.Param`; errors at the root of the body use `apierr.Field("", …)`.
- `required_permission` holds only a permission code. An operation that needs a role returns `apierr.RoleRequired("super_admin")` (field `required_role`).
- An old version is always `etag_mismatch`.

The router writes `authz.permission_denied` once, after the handler returns and in a separate transaction. The entry has the actor, `route`, `permission`, and a target taken from the last `{x_id}` in the path. A denied read is not audited.

Bulk operations (`platform/batch`) are audited in the same way, for each refused object, with the `batch_id`. See [bulk-actions.md](bulk-actions.md).

### Allowlist of log keys in production

In production, the app logger (`Deps.Log`) prints only the values of attribute keys in the allowlist. A key outside it is still printed, but its value becomes `"[FILTERED]"`. The default allowlist holds the framework's keys (`request_id`, `err`, `user_id`, `module`, `id`, `name`, `count`... see `wklog.DefaultAllowedKeys()`). When a module logs keys of its own, the operator adds them:

```yaml
observability:
  log_allowlist_extra: [sku, warehouse]   # or the env variable WEBKIT_OBSERVABILITY_LOG_ALLOWLIST_EXTRA=sku,warehouse
```

- Prefer the common keys (`id`, `name`, `count`, `err`) to new ones.
- Do not log personal data (email, names) under an allowed key.
- The denylist (`password`, `token`, `secret`...) always applies, outside production too.

## Integrating with the core

### Synchronous calls between modules: the service registry

A module that provides a service implements `module.ServiceExporter`:

```go
func (m *Billing) Provides() []module.ServiceDef {
	return []module.ServiceDef{module.ProvideService[billing.Invoices]("billing.invoices", func() billing.Invoices { return m.svc })}
}
```

A module that uses a service implements `module.ServiceConsumer`, and gets it with `module.MustService` or `module.GetService`:

```go
func (m *CRM) Requires() []string { return []string{"billing.invoices"} }
inv := module.MustService[billing.Invoices](m.deps.Services, "billing.invoices")
```

The application refuses to start, with a clear error message, in these cases:

- a duplicate service name: the error names both modules;
- no provider for a service in `Requires`;
- a dependency cycle between modules (`aa -> bb -> cc -> aa`);
- a service that is nil or of the wrong type.

Services are resolved only after every `Init` has finished, so look them up in a handler, job or Runner. In `Init`, `GetService` returns `ErrServicesNotReady`.

### ScopeProvider.BatchGet

When a module's ScopeProvider also implements `module.ScopeBatchGetter`, `BatchGet(ctx, ids)` returns `map[id]*ScopeInfo` in one query.

- RBAC uses it to name the scopes on a page of role bindings and in the list of effective permissions. Each kind of scope costs one call instead of one `Get` per binding (N+1).
- Without it, the framework calls `Get` for each distinct id through `module.GetScopes`.

### Module configuration declared only in the env

`Deps.Config.Decode(&cfg)` takes keys from two sources: the keys in the YAML, and the json tags of the target struct. A key set only in the env, for example `WEBKIT_MODULES_BILLING_GATEWAY_URL`, is therefore read without a placeholder in `webkit.yaml`.

- An env string is converted to the field's type: number, bool, `time.Duration` (`"45s"`), `[]string` (`"a,b"` or a JSON array), or any JSON value.
- Nested structs map to dotted keys.
- A YAML key that is not in the struct is still an error (strict).
- `Section.Keys()` lists the keys present in the YAML.

### Personal data: PersonalDataProvider and AnonymizeProvider

Declare these two providers in `Extensions`:

```go
module.Extensions{PersonalData: []module.PersonalDataProvider{p}, Anonymize: []module.AnonymizeProvider{p}}
```

- `ExportPersonalData(ctx, userID)` supplies data for `GET /me/personal-data` (DSAR). The result is under `modules.<module>.<Kind()>`. When a provider fails, its section is `{"error":"unavailable"}` and the rest is still exported.
- `AnonymizeUser(ctx, tx, userID)` runs in the transaction of `POST /users/{id}:anonymize`. If it fails, the whole anonymization is cancelled. It must be idempotent.

### Report datasets: `module.DatasetProvider`

A module declares datasets (metrics, dimensions, typed filters, permissions, row ceilings) in `Extensions.Datasets`. The core registry
checks the current viewer's permission, validates the query against the allowlist, runs the provider with a timeout and returns only aggregated data
(`GET /datasets`, `POST /datasets/{dataset_id}:query`, `Deps.Datasets`). The provider of a `Scoped` dataset narrows the rows
to the viewer's scope itself (`Authz.ScopeFilter`); build the SQL with `go/platform/dataset` (`Source`, `Run`). A plugin declares ids
in `capabilities.datasets` (provided) and `capabilities.datasets_read` (queried). Details and authorization rules:
[reporting.md](reporting.md).

## Background work

### Timeouts for jobs and subscribers

In 1.x, job handlers and event subscribers have **no timeout** by default. Turn it on per handler with `Timeout`, or for every handler that declares none with the configuration `jobs.handler_timeout` (env `WEBKIT_JOBS_HANDLER_TIMEOUT`, for example `5m`):

```go
{Name: "inventory.refresh", Timeout: 2 * time.Minute, Handle: m.refresh}                             // module.JobHandler
{Name: "inventory.on_user_disabled", Event: "user.disabled", Timeout: 10 * time.Second, Handle: h} // module.Subscription
```

- A non-zero `Timeout` beats the configuration. A negative number means no timeout even when the configuration sets one. For a subscription delivered in batches, `Timeout` covers the whole batch.
- When time is up the context is cancelled. An error returned after that counts as a failed attempt (code `handler_timeout`, with the usual retry and backoff). A handler that still returns `nil` counts as successful, so that effects already made are not repeated. Both cases are logged and increase `webkit_handler_timeouts_total{module, kind}` (`kind`: `job` or `event`).
- Go cannot stop a goroutine: the handler must pass `ctx` to every I/O call. A handler that ignores `ctx` keeps its worker (and the job's lease) until it returns.
- Cancelling midway can leave partial effects; handlers must be idempotent.
- `jobs.handler_timeout` also applies to the core's long jobs (export, import, data cleanup). Set it above the longest job that really runs.

How to choose the value:

- **Jobs:** take the p99 and the maximum of `webkit_job_handler_duration_seconds` (by `module`) from a real environment, then leave a margin of a few times. The histogram stops at 300 s; measure longer jobs from logs or the `core.jobs` table.
- **Event subscribers:** each pod has one dispatcher by default (see below), so the throughput ceiling is 1 / (bookkeeping + handler time), and one slow handler makes every other subscription wait. Reference measurements (on a loaded machine): an empty handler about 148 events/s, a 10 ms handler about 54 events/s; a subscriber that sleeps 1 s makes another subscriber's next event wait more than 1 s. Set subscriber timeouts in seconds; for longer work, enqueue a job in the subscriber.
- While a handler runs, the dispatcher renews the delivery's lease, so another replica does not pick it up; the 10-minute lease only matters for deliveries of a process that stopped or lost its DB connection. A handler that hangs and ignores `ctx` holds its delivery until the process restarts.
- A plugin's handler must wait for one of the plugin's worker slots (`limits.job_workers`) when they are busy. That wait counts towards the timeout.
- Subscribers have no duration metric yet; measure with the handler's own metrics or traces before setting a tight value.

### Job leases

A worker holds (claims) one run of a job for a lease period and renews it every lease/3 while `Handle` runs, so long jobs do not lose their claim. When the replica that runs a job stops abruptly, another replica picks the job up about one lease after the last renewal. Set `JobHandler.Lease` per job (for example `20 * time.Second` for a frequent job that must not wait long after an incident), or `jobs.lease_duration` (env `WEBKIT_JOBS_LEASE_DURATION`, `5m` by default) for every job that declares none. Values below 5s are raised to 5s. A lease is not a timeout: it does not cancel the handler.

```go
{Name: "inventory.heartbeat", Schedule: "* * * * *", Lease: 20 * time.Second, Handle: m.heartbeat} // module.JobHandler
```

### Several event dispatchers

`events.concurrency` (env `WEBKIT_EVENTS_CONCURRENCY`, `1` by default) is the number of dispatchers per pod. Raising it alone does not make things run in parallel: the subscription must also declare `Unordered`.

```go
{Name: "inventory.index_resource", Event: "inventory.resource.created", Unordered: true, Handle: h} // module.Subscription
```

- Subscriptions without `Unordered` share one lane: each process runs at most one such delivery at a time, in `next_attempt_at` order, as with a single dispatcher. There was never an ordering guarantee between replicas (or when a delivery is retried).
- An `Unordered` subscription runs in parallel with other subscriptions and with itself, up to `events.concurrency - 1` deliveries, so that one hanging subscriber cannot take every dispatcher. With `events.concurrency: 2`, an `Unordered` subscription still runs one delivery at a time. Handlers must be idempotent and must not depend on order.
- The limit above is per subscription. Several hanging subscribers at once can still take every dispatcher, so keep timeouts.
- Every dispatcher that is running a handler may use a DB connection: `db.max_conns` must be enough for `jobs.concurrency`, `events.concurrency` and requests.

### Cleaning up at shutdown: module.Closer

A module can also implement `Close(ctx context.Context) error`. It is called when the application shuts down, in reverse registration order:

- after the HTTP server and every Runner have stopped;
- before the DB pool is closed.

Its ctx has a 30s limit. An error is only logged and does not block other modules. Use it to flush buffers and close outbound connections or the module's own pools.

## File storage: `Deps.Storage`

`Deps.Storage` (`module.Storage`) is the module's object store. Every key is in its own namespace (the module name or plugin
id), so two plugins that use the same key do not see each other's objects. Bytes are stored where the operator configures:
the table `core.storage_chunks` (default) or an S3-compatible bucket (`storage.backend: s3`, signed with SigV4 by the core's own client and
credentials). A plugin never sees credentials, the bucket name or internal URLs. The egress/SSRF rules therefore do not apply
to Storage.

```go
info, err := d.Storage.Put(ctx, "reports/2026-12.pdf", r, module.PutOptions{ContentType: "application/pdf", Filename: "Report.pdf", MaxSize: 5 << 20})
rc, info, err := d.Storage.Get(ctx, key)            // a stream, remember to Close
info, err = d.Storage.Stat(ctx, key)                 // module.ErrNotFound when missing
page, err := d.Storage.List(ctx, "reports/", token, 100)
url, err := d.Storage.PresignGet(ctx, key, module.PresignOptions{TTL: 10 * time.Minute}) // "/api/v1/files/<token>"
err = d.Storage.Delete(ctx, key)                     // audit storage.object.delete (namespace, key, size)
```

- `Put` streams and reserves quota gradually as bytes arrive (256 KB first, at most 8 MB per step), so bytes
  still being uploaded count towards the quota. An overwrite reserves only what exceeds the old version. Bytes are written as a `pending` version and become visible (`committed`) only when the last transaction
  checks the quota again and returns the reservation. A Put that makes no progress for longer than `storage.pending_ttl` (1 hour) is cleaned up and
  returns an error. Overwrites are atomic: readers see the old
  or the new version, never a mix. Possible errors: `ErrObjectTooLarge`, `ErrStorageQuota` (bytes or number of
  objects), `ErrInvalidObjectKey`. With `PutOptions.Scan` also `ErrInfected` and `ErrScanUnavailable`.
- `PresignGet` returns a same-origin URL. The token is signed with HMAC, expires after 5 minutes by default (1 hour at most) and is bound to that exact version
  of the object: after another Put or a Delete, or when the owning plugin is disabled, the old URL is a 404. The core streams the file itself; the browser never talks to
  the bucket. The response always carries `nosniff`, the CSP `sandbox` and, by default, `attachment`. Only images and PDFs are shown inline, when called
  with `Inline: true`.
- A plugin must declare `capabilities.storage: {quota_mb, max_object_mb, max_objects}`. The values are capped by the core's ceilings
  (`storage.max_quota_mb`, `storage.max_object_mb`, `storage.max_objects`). This capability appears in the approval
  diff and is intersected with the approved version: an update that raises the quota has no effect until it is approved. For a plugin that does not declare it,
  every call returns `ErrStorageNotDeclared`. Core modules and plain modules use the core's ceilings.
- Metrics: `webkit_storage_operations_total{namespace,op,result}`, `webkit_storage_usage_{bytes,objects}`,
  `webkit_storage_quota_bytes`, `webkit_storage_bytes_{written,read}_total`, `webkit_storage_scans_total`.
- Missing or truncated bytes in the store are a read error (`io.ErrUnexpectedEOF`, or `ErrNotFound` when all are gone), not
  a short file that looks complete: always check the error of `Read`/`io.Copy`.
- An unfinished write (a crash during a write, overwrite or delete) leaves `pending`/`deleting` rows. The job `storage.reconcile` (every 5 minutes)
  deletes the bytes of these rows and then the rows.

### Upload: `platform/upload`

```go
r.POST("/items/{id}/files", m.upload, module.Require("item:write"), byID, module.WithTimeout(2*time.Minute))

f, err := upload.Store(r, m.deps.Storage, key, upload.Options{MaxBytes: 10 << 20, Allowed: upload.Images, Scan: true})
if err != nil { apierr.Write(w, r, err); return } // the error is already problem+json
```

`Store`/`Receive` read the multipart body as a stream, without buffering the whole file. The package:
- checks `MaxBytes` (413 `payload_too_large` with `max_bytes`);
- detects the file type from magic bytes and compares it with the allowlist (415 `file_type_not_allowed`). The Content-Type and extension sent by the
  client are ignored; HTML, SVG and XML pass only with an exact entry;
- cleans the file name (base name only, without control characters and bidi overrides);
- runs the antivirus with `Scan` (422 `file_infected`; 503 when ClamAV is configured but does not answer, i.e. fail-closed);
- returns 409 `storage_quota_exceeded` when the quota is used up.

The ceiling of a multipart body on every route is `limits.upload_max_mb` (10 by default). Idempotency-Key still works: the middleware
spools the body and fingerprints it part by part, not by boundary. A client that retries with a new boundary still
gets the old response. On the web, use `api.upload(path, formData, { onProgress, signal, idempotencyKey })` (webkit-core,
XHR with progress, CSRF, errors by `code`) and `UploadField` (webkit-ui, lazy, with drag and drop, progress, cancel, retry with the same
key, aria-live).

### Consistency across several steps: `platform/twophase` (pending → committed)

Use it when one write goes both to the DB and outside it: a Storage put, a service of another plugin, an HTTP call.

```go
runner := &twophase.Runner{Tx: d.Tx, Table: "inventory.pending_ops", Handlers: map[string]twophase.Handler{
	"attachment.put": {External: verify, Commit: commit, Undo: deleteObject, Rollback: deletePendingRow, MaxAttempts: 3},
}}
op, err := runner.RunWith(ctx, "attachment.put", key, payload, insertPendingRow, streamUploadIntoStorage)
```

The steps:
1. One transaction writes the operation as `pending` (the key `(kind, idem_key)` is unique) and runs `prepare` (the business row in
   a pending state).
2. The external step runs outside the transaction and must be idempotent per `Op.ID`.
3. A second transaction runs `Commit` (marks the row committed, audit, event) and moves the operation to `committed`.

An error, crash or timeout in between leaves the operation `pending`. The reconciler (`runner.Job(name, schedule, grace)`, or
`Reconcile` in a job of yours; a plugin must declare the job name in `capabilities.jobs`) handles these operations: it retries
`External` + `Commit` at most `MaxAttempts` times; after that (or on a `twophase.Permanent` error) it rolls back:
it moves to `rolling_back` (from then on it can no longer commit), calls `Undo` outside a transaction, then runs `Rollback` and records
`rolled_back`. `Undo` and `Rollback` must be idempotent: they can run again after a crash, and `Undo` must succeed even when
`External` never ran. A table created from the older DDL needs its CHECK on `state` widened (sample: inventory, migration 202612231205). Pods lease operations with `FOR UPDATE SKIP LOCKED`. Calling `Run` again with the same key continues a pending
operation, replays a committed one, or returns `ErrRolledBack`. The table is in the module's schema (DDL:
`twophase.Schema("<schema>.pending_ops")`) because a plugin role may not write `core.*`. Metric:
`webkit_twophase_reconciled_total{table,outcome}`. Tests of crashes between the steps: `go/platform/twophase/twophase_test.go`.

### Cleaning up orphans: `Extensions.OrphanCollectors`

```go
OrphanCollectors: []module.OrphanCollector{{Name: "inventory.attachments", MinAge: time.Hour, Collect: m.collectOrphans}},
```

The core job `storage.orphan_gc` (`*/15 * * * *` by default) runs every collector in turn. Each collector has a deadline
(`storage.orphan_gc.timeout`) and a limit on items per run (`storage.orphan_gc.limit`). An error or panic in one
collector does not block the others. A plugin's collector runs only while the plugin is enabled, and its name must start with
`<id>.`. Metric: `webkit_orphan_gc_{collected_total,errors_total,duration_seconds}{collector}`.

### A saga over events: deleting an attachment (inventory)

1. The `DELETE` handler marks the row `deleting`, publishes `inventory.attachment.deleted` and audits `inventory.file_deleted`,
   all three in one transaction.
2. The subscription `inventory.attachment_cleanup` calls `Storage.Delete(key)` and then deletes the row.

Both steps are idempotent and events are delivered at least once, so a crash at any point is completed by the
redelivery. The same pattern fits flows such as "a report saves a file to Storage and then updates the schedule row": the event carries a deterministic key
(from the schedule id + period), step 1 does the Put (idempotent per key), step 2 updates the row `WHERE last_key IS DISTINCT FROM key`.
The collector removes files that the schedule row no longer points to.

The whole example is in `plugins/inventory/backend/attachments.go`. The integration tests in `go/webkit`
for isolated plugins cover upload, Idempotency-Key, signed URLs, the delete saga, the collector and the reconciler after a crash.
Sidecars (ffmpeg, Chrome PDF, ClamAV): [plugin-sidecars.md](plugin-sidecars.md).

## Frontend

### A typed client for a module

`npm run gen:api` generates `schema.d.ts` for the core and for each module spec:
- `examples/<mod>/api/*.openapi.yaml` → `examples/<mod>/web/api/` and `apps/demo/src/modules/<mod>/api/`;
- a project's `api/<mod>.openapi.yaml` → `src/modules/<mod>/api/` (or `apps/*/src/modules/<mod>/api/`) when the module directory already exists.

`npm run check:api` (part of `verify`) fails when the types differ from the spec. In a module:

```ts
// modules/inventory/api/client.ts
import { createTypedClient, useAuth } from '@hieunyit/webkit-core';
import type { paths } from './schema';
export function useInventoryApi() {
  const { api } = useAuth();
  return useMemo(() => createTypedClient<paths>(api), [api]);
}
// in a page
const inv = useInventoryApi();
await inv.GET('/resources', { query: { label: 'env:prod', page_token } });   // typed query and response
await inv.POST('/resources', { body: { name, kind, labels }, idempotencyKey }); // a wrong field is a tsc error
```

A full example is in `plugins/inventory/frontend/pages/ResourceList.tsx`.

### A module's i18n and duplicate routes

- The `i18n.vi/en` bundles of all modules load in parallel as soon as `createApp` is called. The shell renders only once they are loaded: it waits in `<Suspense>` through `createModuleI18nResource`, so raw keys no longer flash. When a bundle fails, the app is not blocked (the error goes to the console and the UI shows keys).
- `validateModules` (called in `createApp`) throws a `ModuleValidationError` when two routes match the same URL. The comparison uses `routeConflictKey`: a trailing `/` is dropped, and `$id`, `:id` and `{id}` are treated the same. Example message: `Duplicate route path "/items/$itemId" declared by modules "a" ("/items/$id") and "b"`. A module may not declare `/` or the shell's prefixes: `/login`, `/settings`, `/admin`, `/inbox`, `/forgot`, `/reset`, `/invite`, `/reactivate`, `/email`, `/session-expired`.
- To catch this in CI instead of when the app opens, add a test `validateModules([inventory, billing, ...])`.

### Tab slots, icons and breadcrumbs

- `user.detail.tabs` and `settings.personal.tabs`: only the entry of the open tab is mounted and lazily loaded (`<Slot onlyId>`); other tabs do not load their chunk.
- Icons: declare `icons: { box: BoxIcon }` in `defineModule`, then use `nav[].icon: 'box'`. A module's icons add to or override the shell's default set.
- Breadcrumbs: `routes[].title` is an i18n key in the module's namespace (`title: 'title.detail'` → `inventory:title.detail`) or plain text. A route with parameters (`/resources/$id`) gets this label too. The label updates when the language changes.

### Selecting several rows and bulk actions in the UI

- Table: `enableSelection` + `bulkActions` on `DataTable` (Shift+click selects a range, Esc clears, a "select all N results" banner). The column layout is saved to `preferences.table_layouts[tableId]`.
- Action: `defineBulkAction({ id, label, icon, permission, mode, confirm, supportsFilter, appliesTo, paramsForm, run })` in the page, then `useBulkTable({ tableId, actions, filter })` (webkit-app). The hook handles the permission check, confirmation, batches of ≤200, progress, per-row results and retries.
- A module contributes an action to any table through the slot `list.bulkActions`: `defineBulkAction({ tables: ['inventory.resources'], permission, ... })`. `permission` and `tables` are required.
- Details and examples: [bulk-actions.md › Frontend](bulk-actions.md#frontend). Full example: `plugins/inventory/frontend/bulk.ts` and `pages/ResourceList.tsx`.
