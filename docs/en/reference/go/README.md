# Go SDK reference

Each page describes one public package of the module `github.com/hieunyit/webkit`: what it is for, exact signatures, limits, returned errors, examples and common pitfalls. The package list, stability tiers and SemVer commitments are in [public-api.md](../../guides/public-api.md). Code outside the `go/` tree cannot import `go/internal/...`.

Read the doc comments locally: `cd go && go doc -all ./platform/pagination`.

## Where to start

| You want to | Page |
|---|---|
| Assemble an app, run the CLI | [webkit](webkit.md) |
| Write a module: routes, permissions, write + audit, jobs, events | [module](module.md) |
| Use the services in `module.Deps` (Storage, Directory, Dataset, Workspace...) | [module-services](module-services.md) |
| Write `plugin.yaml` | [module-plugin](module-plugin.md) |

## Packages

| Package | Tier | Page |
|---|---|---|
| `go/webkit` | stable | [webkit](webkit.md) |
| `go/module` | stable | [module](module.md), [services](module-services.md), [plugin](module-plugin.md) |
| `go/platform/config` | stable | [config](config.md) |
| `go/platform/db` | stable | [db](db.md) |
| `go/platform/errors` | stable | [errors](errors.md) |
| `go/platform/httpx` | stable | [httpx](httpx.md) |
| `go/platform/validate` | stable | [validate](validate.md) |
| `go/platform/crud` | stable | [crud](crud.md) |
| `go/platform/etag` | stable | [etag](etag.md) |
| `go/platform/query` | stable | [query](query.md) |
| `go/platform/pagination` | stable | [pagination](pagination.md) |
| `go/platform/batch` | stable | [batch](batch.md) |
| `go/platform/idempotency` | stable | [idempotency](idempotency.md) |
| `go/platform/upload` | stable | [upload](upload.md) |
| `go/platform/dataset` | stable | [dataset](dataset.md) |
| `go/platform/twophase` | experimental | [twophase](twophase.md) |
| `go/module/moduletest` | test-support | [moduletest](moduletest.md) |
| `go/testkit`, `go/testkit/contract` | test-support | [testkit](testkit.md) |
| `go/api/coreapi` | stable | [coreapi](coreapi.md) |

Experimental symbols (such as `module.Human`, `module.Machines`, `module.CoreStats`) are listed in [public-api.md](../../guides/public-api.md#experimental). They may change in a MINOR release.

## The path of a write request

For example, a `PATCH` of one object, in order:

1. Shared middleware (request id, log, authentication, CSRF, rate limit).
2. The router checks the route's permission ([module](module.md#routes-and-permissions)): 401 or 403.
3. The route's preconditions: 415 (`MergePatch`), 428 (`RequireIfMatch`); then the request is validated against OpenAPI.
4. The handler: [validate](validate.md) reads the body, [module.Write](module.md#writes-audit-events) opens a transaction, [crud](crud.md) locks the row and compares [If-Match](etag.md).
5. Errors are returned as [problem+json](errors.md).

Many examples on these pages are runnable `Example...` functions in the `example_test.go` next to the source. The most complete sample is the [inventory](../../../../plugins/inventory/backend/module.go) plugin.
