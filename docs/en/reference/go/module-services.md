# `go/module`: services in `Deps`

`Deps` is everything the core hands to a module in `Init`. Source: [deps.go](../../../../go/module/deps.go).

| Field | Type | Notes |
|---|---|---|
| `DB`, `Tx` | `*pgxpool.Pool`, `TxRunner` | The module's pool (an isolated plugin has its own role). `Tx.WithTx(ctx, fn)` commits on `nil`. |
| `Authz`, `Audit`, `Events`, `Jobs` | | See [module](module.md). |
| `Users` | `UserReader` | `Get` (`ErrNotFound`), `GetMany`. |
| `Notify` | `Notifier` | `Send(ctx, tx, Notification)`. A plugin needs `capabilities.notify`. |
| `Settings` | `Settings` | `Get`, `GetInto`: the DB value, or `Default` when there is none. |
| `Config`, `Log`, `Clock` | | The `modules.<name>` section; a logger tagged with the module name; `Clock.Now()`. |
| `Pages` | `PageCodec` | Signs page tokens. Used with [pagination](pagination.md). |
| `Services` | `Services` | [Service registry](module.md#services-between-modules). |
| `Storage`, `Datasets` | | See below. |
| `HTTP`, `Secrets`, `Integrations`, `Directory`, `Capabilities`, `Workspace` | | Mostly for plugins; `nil` or empty for a plain module (`Capabilities` is empty, not nil). |
| `Go` | `PluginGoFunc` | Runs a goroutine tied to the app lifecycle, with recover. Plugins use it instead of `go`. |
| `Human`, `Machines`, `CoreStats` | | Experimental. |

## Storage

Source: [storage.go](../../../../go/module/storage.go).

```go
type Storage interface {
	Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (ObjectInfo, error)
	Get(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error)
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix, pageToken string, limit int) (ObjectPage, error)
	PresignGet(ctx context.Context, key string, opts PresignOptions) (string, error)
	Usage(ctx context.Context) (StorageUsage, error)
}
```

- Each module has its own namespace. A key is 1-512 characters of `A-Za-z0-9._/-`, with no leading `/`, empty segment, `.` or `..`.
- `Put` replaces an object atomically and is idempotent per key. `PutOptions{ContentType, Filename, MaxSize, Scan}`; `Scan` runs the antivirus and fails when the scanner does not answer.
- `List`: `limit` 1-1000, default 100. `Delete` writes audit; deleting a missing key is not an error.
- `PresignGet` returns a same-origin URL, 5 minutes by default, 1 hour at most; a later `Put`/`Delete` turns the URL into a 404.
- A plugin needs `capabilities.storage`, or every call returns `ErrStorageNotDeclared`.
- Errors (`errors.Is`): `ErrNotFound`, `ErrStorageNotDeclared`, `ErrStorageQuota`, `ErrObjectTooLarge`, `ErrInvalidObjectKey`, `ErrInfected`, `ErrScanUnavailable`, `ErrStorageUnavailable`. Convert them to HTTP with [upload.Problem](upload.md).
- `SealableStorage` and `SealAndDelete(ctx, store, key)`: a single-use key that cannot be written again. A store without support returns `ErrStorageSealUnsupported` (writing a sealed key returns `ErrStorageKeySealed`).

## Dataset

Source: [dataset.go](../../../../go/module/dataset.go). Guide: [reporting](../../guides/reporting.md).

```go
type DatasetProvider interface {
	Dataset() DatasetSpec
	Query(ctx context.Context, q DatasetQuery) (*DatasetResult, error)
}
type DatasetRegistry interface {
	Catalog(ctx context.Context) ([]DatasetSpec, error)
	Query(ctx context.Context, id string, q DatasetQuery) (*DatasetResult, error)
}
```

- `DatasetSpec.ID` has the form `<module>.<name>`; declare `Metrics`, `Dimensions`, `Filters`, `Permissions`, `Scoped`, `TimeDimension`, `DrillDown`.
- The registry calls `Spec.Normalize(q, now)` before the provider: it fills in the metric, time range and limit, and rejects names outside the allowlist with a `*DatasetQueryError` (422).
- The provider's `Query` **must** narrow the data to what the actor in `ctx` may see (`Scoped` datasets).
- Ceilings: `MaxRows` 1000 by default, 10000 at most; range 30 days by default, 731 at most; timeout 5s by default, 15s at most.
- Filter operators: `eq`, `ne`, `in`, `gte`, `lte`. `Ops` defaults to `eq`, `ne`, `in`.
- Build the SQL with [platform/dataset](dataset.md). A plugin that reads another dataset needs `capabilities.datasets_read`.

## Directory

Source: [directory.go](../../../../go/module/directory.go). Only for plugins; check `deps.Directory.Available()`.

- `Users`: `Get`, `GetMany`, `Search`, `Page`. `Groups`: `Get`, `GetMany`, `Search`, `Page`. `Memberships`: `MembersPage`, `UserGroupsPage`, `HasMember`.
- Keyset pagination: `PageRequest{After, Limit}` → `Page[T]{Items, Next}`; there is no total.
- Limits: 50 by default, at most 100 (users/groups) or 200 (memberships); `GetMany` takes at most 500 ids, more is `ErrInvalidArgument`. For many ids use `LoadUsers`, `LoadGroups`, `UserNames` or `BatchLoad` instead of one call each.
- A missing capability is a `*PermissionError`, not an empty list. A timeout or lost connection is `ErrUnavailable` (safe to retry).
- Before a sync treats an empty directory as "everything was deleted", call `deps.Capabilities.Require(module.CapUsersDirectory)`.

## Capabilities

`CapabilitySet.Has(name)` and `Require(name)` return the **current** approval state; they only report and grant nothing. Names look like `core_read:users_directory`, `notify`, `datasets_read:<id>`.

## Outbound calls: HTTP, Secrets, Integrations

- `Deps.HTTP` (`HTTPClient`): only reaches hosts in `capabilities.egress`; private, link-local and metadata addresses are blocked at dial time. For a library that needs an `*http.Client`, use `StdClient()` and do not replace its `Transport`.
- `Deps.Secrets.Get(name)`: a declared env variable `WEBKIT_PLUGIN_<ID>_*`; a name outside the list is `ErrSecretNotDeclared`.
- `Deps.Integrations.Client(id)`: a profile configured by the operator; the transport injects the credential. `ErrIntegrationNotDeclared`, `ErrIntegrationUnavailable`.

## Workspace

The plugin's own scratch directory ([workspace.go](../../../../go/module/workspace.go)): `Create`, `Append`, `Open`, `Stat`, `List`, `MkdirAll`, `Remove`, `Usage`. It has a quota; files are deleted after a TTL (1 hour by default, swept every 10 minutes). Errors: `ErrWorkspacePath`, `ErrWorkspaceQuota`, `ErrWorkspaceClosed`. Keep data that must last in `Storage`.
