# Plugin `dxfix` (CRUD sample, DX fixture)

Generated with `webkit-plugin new dxfix --crud`. It passes the repo gates as generated:
`make plugin-check`, gofmt/golangci-lint, Spectral, and its own tests (`backend/crud_test.go` runs on `WEBKIT_TEST_DB`
and checks every response against `api/dxfix.openapi.yaml`).

| Path | What |
|---|---|
| `api/dxfix.openapi.yaml` | the API: list (page_size/page_token, q, order_by, filters), create, get, JSON Merge Patch and delete with If-Match |
| `backend/handlers.go` | the handlers; every write goes through `module.Write` (one transaction with its audit record) |
| `backend/fields.go` | checks of the custom fields, stored in the jsonb column `attributes` |
| `backend/migrations/` | schema `dxfix` only (the server refuses anything else) |
| `frontend/pages/ListPage.tsx` | list with search, filters, sort and pages in the URL; a row opens the record (`?item=<id>`) |
| `frontend/pages/ItemDialogs.tsx` | create, edit (412 compare dialog) and delete |
| `frontend/fields.ts` | the custom fields on the web side: form rules and display |
| `backend/directory.go` | owner of each record and its name through the Directory SDK (`capabilities.use: [iam.directory]`, `module.UserNames`: one batched read per page); tested with `moduletest.NewDirectory` |

A custom field is declared in three places that must agree: `backend/fields.go`, `DxfixAttributes` in the spec, and
`frontend/fields.ts` (+ its labels in `frontend/i18n`). Review permissions, scopes and business rules before production use.
Run `make plugin-sync` after changing the manifest or the spec.

## DX verification additions (PR-16C)

`backend/sdk.go` + `backend/sdk_test.go` exercise the v2 SDK end to end with `go/module/moduletest` and no database:
Directory search with limit+1 paging, `Capabilities.Has/Require` (`permission_denied`), an actor-scoped core dataset
(`reporting.iam`), an integration client (`capabilities.integrations: [dx_echo]`, policy approval modelled by
`moduletest.Integrations`) and `Deps.Workspace` (quota, TTL). The fixture is test-only: this directory starts with `_`,
so `webkit-plugin sync`, the server and the web build ignore it. See [plugin-dx-verification.md](../../docs/en/guides/plugin-dx-verification.md).
