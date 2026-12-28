# Troubleshooting during development

Look up the message you see. This page is for development machines and CI. For a running environment see the [runbook](../runbook.md#6-common-incidents).

- [The server does not start](#the-server-does-not-start)
- [HTTP errors from the API](#http-errors-from-the-api)
- [Plugins](#plugins)
- [Generated code is stale](#generated-code-is-stale)
- [Migrations](#migrations)
- [Tests](#tests)
- [The UI](#the-ui)
- [CI and the docs check](#ci-and-the-docs-check)

## The server does not start

| What you see | Cause | Fix |
|---|---|---|
| `invalid config: ...` | A missing or wrong key. `config.strict` (default `true`) turns warnings into errors: a misspelled `WEBKIT_*` variable, a page token key shorter than 32 bytes... | Fix the key that is named. See the [configuration reference](../reference/config.md). `WEBKIT_CONFIG_STRICT=false` is only for a transition; a weak page token key is still refused when `app.deploy_env=production` |
| Postgres or Redis connection errors | The infrastructure is not running, or a wrong URL | `docker compose up -d db redis mailpit`; check `WEBKIT_DB_URL`, `WEBKIT_REDIS_URL` |
| The port is in use | Another process holds `:8080` or `:9090` | Set `WEBKIT_HTTP_ADDR`, `WEBKIT_SERVER_OPS_ADDR` |
| Migrate stops and prints `GRANT webkit_plugin_<id> TO ...` | The migrate role cannot manage an existing plugin role | Run that command once as a superuser ([runbook](../runbook.md#21b-plugins-a-login-role-for-each-plugin)) |

## HTTP errors from the API

Every error is `problem+json` with a stable `code` and a `request_id`. Search for the `request_id` in the server log.

| Status, `code` | Common cause | Fix |
|---|---|---|
| 400 `invalid_request` (with both a cookie and a Bearer token) | Two authentication methods at once | Use only one |
| 401 `unauthenticated`, `session_expired`, `mfa_required` | Not signed in, session expired, MFA not passed | Sign in again; scripts use a [token](public-api.md) |
| 403 `csrf_failed` | A write request with a cookie but no `Csrf-Token`, no `Origin`, or an `Origin` other than `app.base_url`. Common after changing the UI port | Set `WEBKIT_APP_BASE_URL` to exactly the address the browser opens. In web code use the [webkit-core client](../reference/web/core-api.md) |
| 403 `permission_denied` | The caller lacks a permission. `required_permission` (or `required_role`) says which | Assign a role in the right scope. Do not loosen the route's permission to get past the error |
| 403 `reauthentication_required` | A sensitive action needs re-authentication (only with `policies.step_up: true`) | Enter the MFA code and send again; the web client does this through the `onReauthRequired` hook. The code opens a 15-minute window. Set `policies.step_up: false` (the default) to stop asking |
| 403 `privacy_notice_required` | The privacy notice has not been accepted | Accept it in the UI |
| 404 `plugin_disabled` | The plugin is not enabled, is waiting for approval, has failed or was tripped. The `state` field says which | See [Plugins](#plugins) |
| 409 `idempotency_key_in_progress` | A request with the same key is running | Wait, then send again with the same key |
| 422 `idempotency_key_reused` | The same key with a different body, or the old response cannot be replayed (read `detail`) | Generate a new key for a new operation |
| 409 `invalid_state_transition`, `in_use`, `already_exists` | The current state does not allow it | Read the object again; `conflicting_id` and `violating_count` give more information |
| 412 `etag_mismatch` | An old `If-Match`: someone else just made a change | `GET` again, merge, send the new ETag ([`useConflict412`](../reference/web/ui-forms.md#version-conflicts-412)) |
| 428 `if_match_required` | `If-Match` is missing. For a batch: `version` is missing in `items` | Send `If-Match: "v<version>"` |
| 422 `validation_failed` | Invalid data; `errors[]` has a `pointer` and a `code` | Fix each field |
| 422 `batch_failed`, `batch_too_large` | The batch was rolled back; the batch has more than 200 items | Read `errors[]` by `id`; split the batch |
| 429 `rate_limited` | Over a limit | Wait as `Retry-After` says |
| 503 `unavailable`, `plugin_unavailable` | Maintenance mode, or the plugin hit its concurrency ceiling | Wait as `Retry-After` says; check the maintenance flag |

List of codes: [errors.go](../../../go/internal/platform/errors/errors.go).

## Plugins

The CLI prints codes `WEBKIT-<GROUP>-<NUMBER>` with a `hint` and `docs`. Run this first:

```sh
node tools/webkit-plugin/bin/webkit-plugin.mjs doctor <id>
node tools/webkit-plugin/bin/webkit-plugin.mjs explain <id>
```

| Code or symptom | Fix |
|---|---|
| `WEBKIT-ENV-001` (Node too old), `WEBKIT-ENV-002` (web dependencies not installed) | The right Node version; `(cd web && npm ci)` |
| `WEBKIT-ENV-003` (no Go) | Install Go or Docker |
| `WEBKIT-ENV-005` (`go.mod` misses the plugin's dependencies) | `make tidy` |
| `WEBKIT-GEN-001`, `WEBKIT-LOCK-001` | `make plugin-sync`; if it names `package-lock.json`, `(cd web && npm install)`; commit the result |
| `WEBKIT-MANIFEST-001` | Fix `plugin.yaml` at the line it names |
| `WEBKIT-SQL-001` | The plugin's SQL touches something it may not. Read through a declared `core_api` view; see [isolation](plugin-isolation.md) |
| `WEBKIT-PERM-001`, `WEBKIT-PERM-002` | Declare the missing capability in `plugin.yaml` |
| `WEBKIT-APPROVAL-001` | The capabilities differ from the approved ones. Someone with review rights must approve the diff of `plugins.capabilities.json` |
| State `pending_approval` | A super admin approves it in **System › Plugins** |
| State `failed` | `state_reason` in `GET /api/v1/plugins/{id}` ([runbook](../runbook.md#a-plugin-is-tripped-or-failed)) |
| The route returns 404, the menu is missing | The plugin is not enabled (`default_enabled: false`), or you lack the menu's permission |

## Generated code is stale

Never edit generated code by hand. Change the source and generate again.

| Failing check | Regenerate |
|---|---|
| `make check-gen-api` (`go/api/coreapi/models.gen.go`) | `make gen-api` |
| `npm --prefix web run check:api` (`schema.d.ts`, `schema.zod.ts`) | `npm --prefix web run gen:api` |
| `npm --prefix web run check:api-surface` | `cd web && npm run build:libs && npm run update:api-surface` |
| `docs/en/reference/config.md is stale` (or `docs/vi`) | `make gen-config-docs` |
| `... is stale against contracts/core-api/catalog.yaml` | `make core-api-gen`. The tool refuses to write a breaking `core_api` change |
| Plugin files differ | `make plugin-sync` |

Read `git diff` after generating. Commit only what belongs to your change.

## Migrations

- A released migration must not be edited. Create a new file with a later timestamp.
- Core migrations may only expand the schema within a MINOR release. The tests of `go/internal/migrations` refuse `DROP`, `RENAME`, column type changes and similar changes ([expand.go](../../../go/internal/migrations/expand.go), [runbook](../runbook.md#20b-upgrades-rollback-and-multiple-replicas)).
- `CREATE INDEX CONCURRENTLY` needs `-- +goose NO TRANSACTION`; put it in its own file.
- A plugin's migrations run in its own schema and must not reference `core.*`. See the [plugin guide](plugins.md).

## Tests

| What you see | Fix |
|---|---|
| Tests that need a DB are `SKIP` (visible with `go test -v`) | Set `WEBKIT_TEST_DB`. `WEBKIT_TEST_REQUIRE_DB=1` turns a skip into an error |
| `refusing to DROP SCHEMA on database ...` | Point to a database with `test` in its name, for example `webkit_test`. Set `WEBKIT_TEST_ALLOW_DROP=1` only for a disposable database |
| In web tests every page is 403 | Pass `permissions` to [`renderModule`](../reference/web/webkit-testkit.md) |

Do not add a `sleep` or a retry to make a test pass. Find the cause.

## The UI

| What you see | Cause and fix |
|---|---|
| You are signed out right after signing in, writes return 403 | The address you opened differs from `app.base_url`, or the SPA and the API have different origins. The session cookie is `Secure`; run it as in [getting-started](../getting-started.md#5-sign-in) |
| The Vite dev server cannot reach the demo app's API | The demo's Vite configuration does not proxy `/api`. Use `node e2e/real/serve.mjs` |
| `Cross-origin URL refused` | Pass a relative path to the client |
| A component has no styles | Tailwind does not scan the package's or plugin's code ([CSS setup](../reference/web/ui-feedback.md#css-and-tokens)); for a plugin in this repository, run `make plugin-sync` |
| A raw translation key is shown (`nav.resources`) | The key is missing in the module's `i18n`, or the namespace is wrong (it is the module's `id`) |
| `Mount target "#root" not found` | The element is not in the HTML yet |

## CI and the docs check

`ci-gate` is the only required check. It fails when a job it needs is not `success` ([gate.sh](../../../tools/ci/gate.sh)). Open the log of the first failed job.

| Job or message | Fix |
|---|---|
| Changeset present | A PR that touches `web/packages/**` needs a file in `web/.changeset/` (`cd web && npm run changeset`). A change that needs no release still needs an empty changeset |
| `docs-check`: `missing file`, `missing anchor` | Fix the link. Anchors follow GitHub's rules for headings |
| `docs-check`: `internal ID` | Remove internal task codes from reader-facing docs |
| API breaking check, `core_api` compat | The change breaks a contract; make it additive |
| Security scans (gitleaks, osv, gosec, govulncheck, `npm audit`) | Fix the source or upgrade the dependency. Do not add an exception without a reviewer's agreement |

Run early on your machine: `make build && make lint`, `make docs-check`, `make check-gen-api`, `make plugin-check`, `cd web && npm run verify`. See the [dev loop](dev-loop.md).
