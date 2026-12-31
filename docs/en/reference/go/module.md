# `go/module`: the module contract

Tier: stable (except Experimental symbols). The package only declares types and interfaces; the core implements them. Source: [module.go](../../../../go/module/module.go), [router.go](../../../../go/module/router.go), [write.go](../../../../go/module/write.go), [deps.go](../../../../go/module/deps.go), [ext.go](../../../../go/module/ext.go). Examples: [example_test.go](../../../../go/module/example_test.go), the [inventory](../../../../plugins/inventory/backend/module.go) plugin.

Related pages: [services in Deps](module-services.md), [plugins and the manifest](module-plugin.md).

## `Module`

```go
type Module interface {
	Name() string
	Permissions() []Permission
	Migrations() fs.FS // goose files at FS root, only in the module's own schema; nil = none
	Routes(r Router)   // mounted under /api/v1 after the shared middleware chain
	Jobs() []JobHandler
	Events() []Subscription
	AuditActions() []AuditAction
	Settings() []SettingDef
	Extensions() Extensions
	Init(ctx context.Context, d Deps) error
}
```

- `Name` has the form `[a-z][a-z0-9_]{1,30}`. It is the DB schema name, the i18n namespace and the log label.
- Embed `module.Base` and write only the methods you need. `Base` does not implement `Name`.
- `Init` receives `Deps`; keep it for the handlers. If it returns an error the app does not start (for a plugin, see `critical` in the manifest).
- Optional interfaces: `Runner` (`Run(ctx) error`, runs after every `Init`, must stop when `ctx` is cancelled), `Closer` (`Close(ctx) error`), `ServiceExporter`, `ServiceConsumer`, `OpenAPIProvider` (`OpenAPI() []byte`), `ServiceProvider` and `RegistryAware` (not for plugins).

## Declaring permissions, audit and settings

```go
func Perm(code, vi, en string, roles ...string) Permission
func Action(code, vi, en string) AuditAction
func (a AuditAction) WithFields(fields ...string) AuditAction
func Column(key, vi, en string) ColumnDef
```

- `Permission{Code, Description, GlobalOnly, DefaultRoles}`. `GlobalOnly` can only be granted globally. Built-in roles: `RoleSuperAdmin`, `RoleOwner`, `RoleAuditor`, `RoleEditor`, `RoleViewer`. A super admin always has every permission.
- `AuditAction.Fields` is the key allowlist of `AuditEntry.Changes`. With `nil`, only scalars and lists of scalars are kept. Keys such as password, token and secret are always blocked.
- `SettingDef{Key, Label, Schema, Default}`: the schema is a JSON Schema; read it with `Deps.Settings`.

## Routes and permissions

```go
type Router interface {
	Handle(method, path string, h http.Handler, opts ...RouteOption)
	GET, POST, PUT, PATCH, DELETE(path string, h http.HandlerFunc, opts ...RouteOption)
	Group(prefix string) Router
	Batch(path string, h http.HandlerFunc, opts ...RouteOption)
}
```

`path` is relative to `/api/v1`; the framework does not add the module name. Every ordinary route must have **exactly one** of `Require`, `Authenticated`, `Public`, or the app refuses to start.

| Option | What the router does |
|---|---|
| `Require(perms...)` | Needs **all** the permissions. Checked globally, or on the scope of `Scoped`/`ScopeFromBody`. |
| `Authenticated()` | Only needs a signed-in caller (session or token). |
| `Public()` | No authentication. |
| `Scoped(fn ScopeFunc)` | `fn(r)` returns a `*ScopeRef`; `nil` is checked globally. An error from `fn` is returned unchanged. |
| `ScopeFromBody(field, mod, kind)` | Reads a UUID from a top-level field of the JSON body (at most 1 MiB). Missing or `null` is checked globally; not a UUID is 422. Cannot be combined with `Scoped`. |
| `AnyScope(kind)` | Passes when the caller has the permission in at least one scope of that kind. The handler **must** filter with `Authz.ScopeFilter`. `AnyScope(AnyScopeAll)` accepts **any one** of the permissions in any scope; the handler must check the concrete scope. |
| `MergePatch()` | 415 when `Content-Type` is not `application/merge-patch+json`. |
| `RequireIfMatch()` | 428 when `If-Match` is missing. The handler still has to compare the version (412). |
| `WithTimeout(d)` | Its own deadline; the default is `server.request_timeout` (30 seconds). |
| `Streaming()` | No deadline, no write timeout, buffering off at the proxy. Cannot be combined with `WithTimeout`. |
| `WithMiddleware(mws...)` | Runs after authentication and the permission check, right around the handler. |
| `NoReplayStore()` | The response holds a one-time secret: it is not stored for replay by `Idempotency-Key`. |
| `Summary(text)` | A description of the route. |

The experimental `module.MachineOnly` option authorizes a machine POST with the single scoped permission `<plugin>:runner`. It adds that permission itself and enables transactional replay. Use it as the sole authorization option. The handler must call `Deps.Machines.RequireInTx` inside the same transaction as the protected work.

```go
r.POST("/rollfix/claim", p.claim, module.MachineOnly("rollfix:runner"))
```

See the [rolling-upgrade fixture](../../../../tools/contract/testdata/rolling-server/main.go) for the route and transaction.

Errors: no actor is 401 `unauthenticated`; a missing permission is 403 `permission_denied` with `required_permission`. A denied write is audited as `authz.permission_denied`; a denied GET is not.

```go
r.PATCH("/resources/{resource_id}", m.handlePatch, module.Require("resource:write"), module.Scoped(m.scopeOf),
	module.MergePatch(), module.RequireIfMatch())
```

## The actor and authorization in handlers

```go
func ActorFrom(ctx context.Context) (Actor, bool) // {SubjectType "user"|"service_account", ID, SessionID, Super, IP, RequestID}
func WithActor(ctx context.Context, a Actor) context.Context

type Authz interface {
	Check(ctx context.Context, perm string, scope *ScopeRef) error // nil, hoặc *PermissionError
	ScopeFilter(ctx context.Context, perm, scopeKind string) (ScopeSet, error)
}
```

`ScopeSet{All, IDs}`: `All` means no filter; `All == false` with empty `IDs` means **nothing is visible**. `ScopeRef{Module, Kind, ID}`; `scope == nil` means global. `errors.Is(err, module.ErrPermissionDenied)` is true for a `*PermissionError`.

## Writes, audit, events

```go
type Change struct {
	Audit AuditEntry
	Event string // "<module>.<resource>.<verb>"; "" = no event
	Data  any
}
func Write[T any](ctx context.Context, d Deps, fn func(tx pgx.Tx) (T, *Change, error)) (T, error)
func (d Deps) Record(ctx context.Context, tx pgx.Tx, c *Change) error
```

- `Write` runs `fn` in one transaction (`Deps.Tx`, or `Deps.DB`), then writes the event and the audit entry **in the same transaction**. An error at any step rolls everything back and returns the zero value.
- `Change == nil`: commits without audit. Use it only when nothing changed (a PATCH with no change, a dry run).
- `Deps.Audit == nil` with a `Change`: returns `ErrNoAudit`. `Deps.Events == nil`: the event is skipped, audit is still written.
- Use `Record` when you are already in someone else's transaction (`ImportKind.CommitRow`, `OwnershipProvider.Transfer`).

```go
name, err := module.Write(ctx, m.deps, func(tx pgx.Tx) (string, *module.Change, error) {
	// ... SQL on tx ...
	return "a", &module.Change{Audit: module.AuditEntry{Action: "item.create", TargetType: "item", TargetID: id}}, nil
})
```

`AuditEntry{Action, TargetType, TargetID, Changes, Reason, Scope, BatchID, Result, Fields}`. `Result` is `success` (default), `failure` or `denied`.

## Jobs and events

```go
type JobHandler struct {
	Name, Schedule string // Schedule: cron; "" = enqueue only
	Handle         func(ctx context.Context, j Job) error
	Obligation     bool          // plugin: still runs when the plugin is disabled
	Timeout, Lease time.Duration // 0 = jobs.handler_timeout / jobs.lease_duration (default 5m)
}
type Subscription struct {
	Name, Event string
	Handle      func(ctx context.Context, e Event) error
	Timeout     time.Duration
	Unordered   bool // may run in parallel when events.concurrency > 1
}
```

Delivery is **at least once**: handlers must be idempotent. Enqueue with `Deps.Jobs.Enqueue(ctx, tx, module.EnqueueRequest{Name, Payload, RunAt, Key})`; pass `tx` so the job exists only if the data committed. `Key` prevents duplicates. A handler must respect `ctx`; Go cannot stop it.

## Extensions

`Extensions()` returns the optional hooks:

| Field | Interface | Used for |
|---|---|---|
| `Search` | `SearchProvider` (plus `ScopedSearchProvider`) | `GET /search`. **The provider must filter by the actor's permissions itself.** |
| `Scope` | `ScopeProvider` (plus `ScopeBatchGetter`, `GroupScope`) | Scope objects for role bindings. `GroupScope`: the scope ids are core group ids; deleting the group revokes the `machine_tx` runners on it and removes the role bindings on that scope. |
| `Ownership` | `OwnershipProvider` | Transferring ownership before a user is locked. |
| `ImportKinds`, `ExportKinds` | `ImportKind` (`ImportKindV2`), `ExportKind` | `/imports`, `/exports`. See [crud.ImportKind](crud.md#import-by-natural-key). |
| `Notifications` | `NotificationType` | Notification types sent through `Deps.Notify`. |
| `SavedFilters` | `SavedFilterTarget` | Saved filters. |
| `PersonalData`, `Anonymize` | `PersonalDataProvider`, `AnonymizeProvider` | Exporting and anonymizing personal data. `Anonymize` must be idempotent. |
| `OrphanCollectors` | `OrphanCollector` | Cleaning up after multi-step writes. |
| `Datasets` | `DatasetProvider` | [Reports](module-services.md#dataset). |
| `MCPTools` | `MCPToolProvider` | Tools for the MCP gateway. |

## Services between modules

```go
func ProvideService[T any](name string, get func() T) ServiceDef
func GetService[T any](s Services, name string) (T, error)
func MustService[T any](s Services, name string) T
```

The provider implements `Provides()`, the consumer implements `Requires()`. A missing provider, a duplicate name or a dependency cycle stops the app from starting. Look services up in a handler/job, **not** in `Init` (it returns `ErrServicesNotReady`).

## Common pitfalls

- Using `AnyScope` and forgetting `ScopeFilter`: the route leaks data from outside the scope.
- Writing with `Deps.DB` outside `Write`: audit is lost, or not in the same transaction.
- An audit action or permission name that is not declared in the manifest (plugins): the plugin is marked `failed`.

## Tests

[moduletest](moduletest.md) for unit tests without a DB; [testkit](testkit.md) for tests over HTTP with Postgres.
