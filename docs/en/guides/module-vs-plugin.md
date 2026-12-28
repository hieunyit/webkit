# Module or plugin

**New business features use a plugin** (`plugins/<id>/`, `app.UsePlugin`). The plugin system is not taking new features for now (the web foundation and the core come first); existing plugins are still checked in CI. A plain module (`app.Use`) fits small examples, tests, and the application's own code when it needs the same access as the core and no enable/disable gate (a project made with `create-webkit-app` comes with one module of this kind).

Both implement [`module.Module`](../../../go/module/module.go). A plugin is a module that also has `Manifest()` ([`module.Plugin`](../../../go/module/plugin.go)). Both are compiled into the same binary and run in the same process: **plugin isolation is not a sandbox** ([trust model](plugin-isolation.md#trust-model-read-this-first)). Neither option is suitable for untrusted code.

## Decision table

The plugin column describes the default level, `isolation: isolated`. A `trusted` plugin uses the core role on its own pool and keeps the gate, breaker and limits ([the three isolation levels](plugins.md#isolation-levels-tiers-and-approval)); the `remote` level is not in this version.

| Criterion | Plain module | Plugin |
|---|---|---|
| Registration | `app.Use(mod)`, a Go package anywhere | `plugins/<id>/` with `plugin.yaml`; `webkit-plugin sync` generates `plugins_gen.go` and `plugins_gen.ts` |
| Database | The core pool and the app role; migrations run as the migrate role in a schema named after the module | Its own pool and role `webkit_plugin_<id>`; migrations run as that role; reads the core through declared `core_api` views |
| JOIN, FK and transactions with `core.*` | The role allows it, but the contract is to use only the module's schema and go through `Deps` | No. Only FKs to `core.users`/`core.groups` when `core_references` is declared; the plugin's write and the core's bookkeeping are two transactions |
| Database operations | No extra role | The migrate role needs `CREATEROLE` (or a DBA runs the script, `plugins.provisioning: external`); every plugin uses more connections ([deploying](plugins.md#deploying)) |
| Permissions | `Permissions()` for users | Same as a module, and every route, permission, event, job, egress host, secret... must be declared in `capabilities`; a capability change needs approval |
| Lifecycle | Always on; if `Init` fails the app does not start | Enabled, disabled, `pending_approval`; if `Init` fails the plugin is `failed` and the core keeps running (unless `critical: true`) |
| Runtime fault isolation | No breaker and no limits of its own | Concurrency limit, rate limit, timeout, circuit breaker |
| External dependencies | Your decision | `Deps.HTTP` with an egress allowlist, `Deps.Secrets` as declared; `webkit-plugin check` blocks direct network calls and env reads |
| SDK in `Deps` | `Directory`, `CoreStats` and `Workspace` are not available | Available (`CoreStats` only for `isolated` plugins) |
| Frontend | `defineModule`, passed in `modules` of `createApp` | `frontend/` is its own workspace, loaded lazily through `plugins` |
| CI gate | Tests and review like application code | Plus `webkit-plugin check` and CODEOWNERS review |

## Quick choice

1. The feature must be switchable at run time, or its failures must not take the core down: plugin.
2. You need to limit what the code reads, writes and calls outside (to reduce the damage of a bug): an `isolated` plugin.
3. You need a JOIN or a shared transaction with `core.*`: first check whether [`core_api`](plugin-isolation.md#core_api) is enough. If not, use a `trusted` plugin (it needs `approval_mode: git` and CODEOWNERS), or a plain module if you do not need the gate.
4. Anything else, for a new business feature: plugin.

Core components (`UseCore`) are not a third option for business features: they share the `core` schema and live in `go/internal/core`.

Business code is written the same way in both (`module.Write`, `Deps.Audit`, routes, `Extensions`), so turning a module into a plugin is mostly adding a manifest, declaring capabilities and removing direct access to the core. Next: [writing a module](module-authoring.md), [plugins](plugins.md).
