# Upgrading webkit

This document is for people who run webkit from an older `master` commit, or who maintain an application, plugins and scripts based on it. After following it you know what to fix before you deploy the new version, in which order to proceed, and how to go back.

- The sections below are changes from the `master` commits before the first release up to 1.0.0 (section `[1.0.0]` of [CHANGELOG.md](../../../CHANGELOG.md)). After 1.0.0, each section names the version that introduced it.
- If the commit you run already has a change, skip that section. See what your commit has with `git log <running commit>..<new commit> -- CHANGELOG.md`.
- The version policy and the upgrade range tested in CI: [COMPATIBILITY.md](../COMPATIBILITY.md#upgrade-and-rollback). Detailed operations: [runbook.md](../runbook.md).

## Checklist before upgrading

- [ ] The database is backed up and you know how to restore to a point in time ([runbook section 4](../runbook.md#4-backup-and-restore)).
- [ ] Redis is available, `WEBKIT_REDIS_URL` is in the app's Secret, and there is a network path to Redis ([section 1](#1-redis-is-required)).
- [ ] Helm: a separate migrate Secret exists, and `pluginDB.existingSecret` is set if you render with `helm template` or Argo CD ([section 2](#2-helm-secrets-and-configmaps)).
- [ ] `app.deploy_env` has a valid value; `policies.inactive_lock_days` is `0` or at least `8` ([section 3](#3-appdeploy_env-accepts-only-listed-values), [section 4](#4-policiesinactive_lock_days-is-0-or-at-least-8)).
- [ ] You ran `webkit-plugin sync`, committed the result, and know which plugins need approval ([section 5](#5-plugins-the-first-install-needs-approval), [section 6](#6-plugins-roles-migrations-and-default-limits)).
- [ ] Scripts that call `anonymize-copy`, `rotate-keys` and `create-webkit-app` are updated ([section 7](#7-anonymize-copy-requires---confirm-database), [section 8](#8-rotate-keys-exits-with-an-error-while-rows-cannot-be-decrypted), [section 9](#9-create-webkit-app-refuses-while-there-is-no-release)).
- [ ] Plugin code, API clients and UI code that use changed APIs are updated ([section 10](#10-plugin-code-api-clients-and-ui), [section 16](#16-go-api-platformconfig-two-fields-removed-the-observability-struct-is-named), [section 17](#17-the-zod-settingspatchschema-schemas-accept-null), [section 18](#18-go-api-coreapi-nested-objects-have-named-types)).
- [ ] The privileges of the audit anonymization job are checked ([Behavior changes](#behavior-changes-to-check)).
- [ ] The running version prints no `config <key>:` warnings any more (try it with `WEBKIT_CONFIG_STRICT=true`), because `config.strict` now defaults to `true` ([section 13](#13-configstrict-defaults-to-true)).
- [ ] The project's Go code does not use `webkit.RotateKeys`, `webkit.RotateReport` or `pagination.Codec` ([section 15](#15-key-rotation-api-and-paginationcodec-removed)).

## Upgrade order

1. Prepare Secrets, configuration and code from the checklist. Do not deploy yet.
2. **Run the migrations first, then deploy the new binary.** With Helm, the hook `pre-install,pre-upgrade` runs the `migrate` Job before the Deployment. Outside Helm, run `webkit migrate` with the migrate role (`WEBKIT_DB_MIGRATE_URL`); `migrate.on_start` defaults to `false`.
3. Do a normal rolling deploy. Read the exception about plugin audit in [section 6](#6-plugins-roles-migrations-and-default-limits).
4. Check: `/readyz` returns 200, the migrate Job succeeded, the log has no `invalid config`, and plugins are `active` in System › Plugins.

### Migrations that need attention

| Migration | What to know |
|---|---|
| `202612281300`, `202612290300` | Lock the directory tables while building indexes. Choose a quiet hour. |
| `202612281310` | Audit index: holds a `SHARE` lock on the partitions for about 20 seconds at 10 million events. The header of the file explains how to build it beforehand without a lock. |
| `202612281400` | The migrate job fails if there is an undeclared overload of a `core_api` function. |
| `202612290505` (`machine_tx`, experimental) | Must run before the new binary. This file was edited in place before any release, and goose does not rerun an applied migration: recreate a dev or staging database that ran the old version of the file. |
| `202612290506` | Replaces the body of `core_api.machine_require`; signature, locks and errors stay the same. Runs after `202612290505` in the same `migrate`; nothing else to do. |
| `202612290601` | Adds the columns `tripped_until`, `trip_streak`, `recovered_at` for the plugin circuit breaker. |
| `202612290701` | Only replaces the body of `core_api.human_require` (same signature and privileges); safe during a rolling deploy. |
| `202612290702` | Only replaces the body of `core.plugin_approved_list` with plpgsql (same signature, results, privileges). |
| `202612290703` | `core.machine_tx_proofs` becomes UNLOGGED: needs a short ACCESS EXCLUSIVE lock on a small table. The wait is limited by `db.migrate_lock_timeout` (5s by default); keep that timeout. On error `55P03`, run it again. After a crash or failover the table is empty: machine requests running at that moment are refused. |
| `202612290800` | `ALTER FUNCTION ... SET plan_cache_mode` for `core_api.stats_logins_range` and `stats_audit_range`; no table locks. |
| `202612290930` | `core_api.machine_require` (action `require`) locks only the credential row; adds the triggers `fence_machine_*` on `core.plugins`, `core.plugin_grants`, `core.permissions`, `core.role_permissions`, `core.role_bindings`, so that every change that invalidates a credential locks that credential's row. Signature and errors stay the same. Changes to a plugin's state, a service account's bindings or the permission `<plugin>:runner` wait for open machine transactions, as before. |
| `202612290931` | `core_api.audit_append` no longer sends the NOTIFY `webkit_audit_pending`. An old host still works: plugin audit rows are chained after a `Deps.Tx` commit or within one second. |
| `202612291000` | `core.machine_tx_proofs.transaction_id` may be NULL (only for a `require` request ticket, with a new `CHECK`), and the body of `core_api.machine_require` is replaced: it also accepts the request ticket that the host writes in the authentication statement, and refuses transactions that are not `READ COMMITTED`. Signature, privileges and errors stay the same; an old binary still works (it still writes proofs bound to a transaction id). `ADD CONSTRAINT` needs a short ACCESS EXCLUSIVE lock on a small table, with the wait limited by `db.migrate_lock_timeout`. A downgrade deletes live tickets: machine requests running at that moment are refused. |
| `202612291600` | Widens the `CHECK` of `core.audit_events.actor_type` to accept `machine`. Drops and adds the constraint: a short ACCESS EXCLUSIVE lock and one validation scan of `audit_events`, with the wait limited by `db.migrate_lock_timeout`. |
| `202612291601` | Runner identity managed by the core: `core.machine_credentials.service_account_id` and `owner_user_id` and `core.machine_tx_proofs.service_account_id` become nullable and are no longer written, `enrolled_by` is added, the retirement and fence triggers on service accounts, users, role bindings and role permissions are dropped, and `core_api.machine_require` no longer reads service accounts or role bindings. Plugins built against the previous `module.EnrollmentIntent` no longer compile (experimental API): remove `ServiceAccountID`. |
| `202612311000` | Adds `core.machine_group_scopes` and the trigger `revoke_machine_group` on `core.groups` (deleting a group revokes the `machine_tx` credentials of group-backed scope kinds on it), and replaces the body of `core_api.machine_require` (refuses a credential whose group is gone; enrolling on a group-backed kind needs the group). Signature and errors stay the same. |

Behind PgBouncer: if you configured the app role from an older version of [pgbouncer.md](pgbouncer.md), run `ALTER ROLE <app role> RESET plan_cache_mode;` to drop `force_custom_plan` from it.

For long migrations, raise `helm upgrade --timeout` (5 minutes by default) and look at `migrate.activeDeadlineSeconds` ([runbook section 2](../runbook.md#2-deployment-and-rollback)).

### `machine_tx` (experimental): `202612290505` and `202612290506`

These two migrations run with the others, even when you do not use `machine_tx`.

- `202612290505` adds the tables `core.machine_credentials` and `core.machine_tx_proofs`, the function `core_api.machine_require`, and the triggers that revoke credentials. It also updates `core_api.human_require`: an idle timeout check and SQLSTATE `WK401` when step-up is missing.
- A binary older than this migration creates no machine credentials.
- **Not using `machine_tx`:** leave the keys `tls.*` and `machine_ca.*` unset; the app keeps its HTTP listener as before.
- **Using `machine_tx`:** set all four keys `tls.cert_file`, `tls.key_file`, `machine_ca.file`, `machine_ca.key_file` ([configuration reference](../reference/config.md#direct-tls-and-the-machine-ca-experimental)), use the same signing CA on every replica, and approve the capability `machine_tx` for the plugin. See [human-transaction-authorization.md](../../architecture/human-transaction-authorization.md#machine-enrollment-and-authorization).
- **Downgrading the schema** past `202612290505` deletes every machine credential; after upgrading again, runners must be enrolled from scratch.

## Rollback

**Using `machine_tx` with a possible return to v1.0.0?** Before migration `202612291601`, pause runner enrollment and re-enrollment as described in [runbook section 2.0b](../runbook.md#20b-upgrades-rollback-and-multiple-replicas). A v1.0.0 pod rejects fresh runner IDs enrolled under the new model. If issued, stay on a compatible version and roll forward.

- **Supported:** rolling back the **image** only (`helm rollback` or setting `image.tag` back), with the schema left at the new version. The tested range: [runbook section 2.0b](../runbook.md#20b-upgrades-rollback-and-multiple-replicas).
- **Not supported:** `goose down` on a real database. The Down part of `202612290505` drops the machine credential table. To return to an earlier state, restore from a backup or PITR.
- Keep the new keys in the Secret and the configuration when you roll the image back, unless a section below says otherwise.
- When you upgrade from a commit older than the plugin changes in [section 6](#6-plugins-roles-migrations-and-default-limits), an image rollback is not enough: plan for a data restore.

## Breaking changes

Each section corresponds to a bullet under `### Breaking` in the CHANGELOG.

### 1. Redis is required

- **Before:** Redis was optional.
- **After:** `serve` does not start without `WEBKIT_REDIS_URL`; `limits.rate_limit_store` defaults to `redis`. Production uses `rediss://`.
- **What to do:** add `WEBKIT_REDIS_URL` to the app's Secret, adjust `networkPolicy.egress.redis`, and give the Redis user the ACL in [redis.md](redis.md) (the background queue also needs the `x*` commands).
- **Rollback:** keep the key in the Secret; the old version does not require it.

### 2. Helm: Secrets and ConfigMaps

- **Before:** `WEBKIT_DB_MIGRATE_URL` could be in the app's Secret; the chart generated plugin passwords even when it could not read the cluster.
- **After:** the migrate URL is in its own Secret (`secrets.migrateSecret`, `webkit-migrate-secrets` by default). With `helm template` and Argo CD, the chart refuses to render unless `pluginDB.existingSecret` is set. App pods and CronJobs mount the ConfigMap `<fullname>-app-config`; `<fullname>-config` is now only for the migrate Job.
- **What to do:**
  1. Create the migrate Secret **before** `helm upgrade` ([runbook section 2.1](../runbook.md#21-upgrading-to-a-version-with-a-separate-migrate-secret)), and delete the old key only after the rollout.
  2. With `helm template`, set `pluginDB.existingSecret` to the name of the plugin password Secret in use ([runbook section 2.1b](../runbook.md#21b-plugins-a-login-role-for-each-plugin)). Do not create new passwords.
  3. Fix tools or policies that refer to `<fullname>-config` for app pods.
- **Rollback:** `helm rollback` restores the old chart and values. If you removed `WEBKIT_DB_MIGRATE_URL` from the old Secret and the old chart reads it there, add it back first.

### 3. `app.deploy_env` accepts only listed values

- **Before:** any value; some production checks matched only the exact word `production`.
- **After:** accepts `production` (the default, also when empty), `staging`, `test`, `ci`, `local`, `development`, `dev`; `prod` is an alias of `production`. Case does not matter. Any other value stops the app from starting; Helm's `values.schema.json` refuses it too.
- **What to do:** fix unknown values. If you use `prod` or `Production`, check that the configuration meets every production requirement (`sslmode=verify-full`, `WEBKIT_KEYS_PAGE_TOKEN`, `rediss://`, Secure cookies). The default Redis prefix changes from `wk:<app>:prod:` to `wk:<app>:production:`, so the cache and rate limit counters start over; update the key pattern in the Redis ACL. To keep the old prefix, set `redis.prefix`.
- **Rollback:** no data change needed; the cache starts over once more.

### 4. `policies.inactive_lock_days` is `0` or at least `8`

- **Before:** any non-negative number.
- **After:** `0` turns automatic locking off. A value of `1`–`7` in the configuration stops the app from starting; `1`–`7` already saved in the settings is used as `8` at runtime (with a log warning). A user is locked only after being warned at least 7 days earlier.
- **What to do:** change it to `0`, or `8` and above, both in `webkit.yaml`/values and on the Settings page.
- **Rollback:** the new value is also valid for the old version.

### 5. Plugins: the first install needs approval

- **Before:** the deploy approved the permissions of a new `isolated` plugin by itself.
- **After:** only a matching entry in `plugins.capabilities.json` (`approval_mode: git`) is approved at startup. Without a matching entry, or with `approval_mode: ui`, the plugin stays `pending_approval` and has no permissions until a super admin approves it. Existing approvals are kept; `trusted` plugins do not change.
- **What to do:** commit a `plugins.capabilities.json` that matches the manifest, or approve in System › Plugins after the deploy. Dev can set `plugins.approval.dev_auto_approve: true`; production refuses to start with this switch.
- **Rollback:** approvals are kept in the database.

### 6. Plugins: roles, migrations and default limits

- **Before:** lower default limits (50 req/s, pool 2, 32 concurrent); plugin migrations could contain more kinds of SQL.
- **After:**
  - Every `isolated` plugin (by effective level) signs in with the role `webkit_plugin_<id>`, also while its migrations run; a `trusted` plugin still migrates with the migrate role, like a core module. A migration of an `isolated` plugin is refused when it contains `DO`, `EXECUTE`, `$$`, `SECURITY DEFINER`, `GRANT`/`REVOKE`, `SET`/`RESET ROLE`, a reference to `core.*`, or a goose annotation other than `Up`, `Down`, `StatementBegin`, `StatementEnd`, `NO TRANSACTION`.
  - `core_api.audit_append` has a new signature and `core_api.audit_chain_head` is gone. The approval hash moves to `sha256v2:` (approvals with the same capabilities are converted).
  - `pluginlint` forbids `reflect`, `go/platform/config`, `go/webkit`, `httputil`, `httptest` and bare `go`, and allows only webkit packages in the safe list. In an `isolated` plugin, `os.Exit`, `log.Fatal*`, bare `go` and `os/signal` are errors in `check`.
  - Default limits depend on `tier`; `standard` (the default) is pool 4, 64 concurrent, 500 req/s, burst 1000; `light` is pool 2, 16 concurrent, 200 req/s, burst 400. The ceiling `plugins.max_rate_limit` is 5000.
  - A plugin id may not end with `_api`.
- **What to do:**
  1. The migrate role has `CREATEROLE` and owns the database; `pg_hba` lets plugin roles sign in from the migrate Job.
  2. Set `WEBKIT_PLUGIN_<ID>_DB_PASSWORD` (at least 16 characters) for both the migrate Job and the app pods. Helm generates it, except in the case in [section 2](#2-helm-secrets-and-configmaps).
  3. Fix plugin code and migrations until `webkit-plugin check` passes, then run `webkit-plugin sync`.
  4. For a plugin that needs the old limits, set `limits.db_pool: 2`, `limits.concurrency: 32`, `limits.rate_limit: 50`, `limits.burst: 100` explicitly (`tier: light` does not bring the old limits back). Recompute the Postgres connection budget.
- **During the rolling upgrade:** pods of the old version fail to write plugin audit until they are replaced. Keep the rollout short.
- **Rollback:** the old image uses functions that are gone, so an image rollback across this change is not supported.

### 7. `anonymize-copy` requires `--confirm-database`

- **Before:** `webkit anonymize-copy`.
- **After:**

  ```sh
  webkit anonymize-copy --confirm-database=webkit_staging
  ```

  The name must equal `current_database()`; when it is missing or wrong, the command exits with an error and changes nothing. The command also fails when the login cannot delete `core.audit_plugin_quarantine`, unless `--allow-quarantine-left` is given. When a plugin hook fails, the copy is left in the state `partial` and the command exits with an error.
- **What to do:** update scripts; open the copy to users only after the command exits 0 ([runbook section 4](../runbook.md#4-backup-and-restore)).
- **Rollback:** anonymized data cannot be recovered; create the copy again.

### 8. `rotate-keys` exits with an error while rows cannot be decrypted

The CHANGELOG lists this under `### Changed`, but it breaks old scripts.

- **Before:** always exited 0 after printing the report.
- **After:** exits non-zero when some rows cannot be decrypted, also with `--dry-run`.
- **What to do:** let the script stop before the step that removes the old key. The usual cause is a keyring that lacks a version. Use `--allow-failures` only when you have read the report and accept losing those rows. Also read the warning about MFA recovery codes in [runbook section 2.2](../runbook.md#22-key-rotation).
- **Rollback:** the old version has no `--allow-failures`; remove the flag from scripts.

### 9. `create-webkit-app` refuses while there is no release

The CHANGELOG lists this under `### Changed`.

- **Before:** generated a project that pointed at a version that did not exist.
- **After:** exits with code 2 when there is no tag and neither `--webkit-path` nor `--webkit-ref` is given. `--webkit-path` is written as a relative path.
- **What to do:** run it from the root of the webkit checkout:

  ```sh
  node tools/create-webkit-app/index.mjs my-app --webkit-path .
  ```

  While the npm packages are unreleased, `--webkit-ref <commit>` works only together with `--allow-unpublished` (see below); use `--allow-unpublished` when you supply the release yourself. Add `--absolute-paths` when you need absolute paths.
  Even once there is a tag, as long as the npm packages are not released (publishing is paused), only `--webkit-path` or `--allow-unpublished`
  can generate a project.
  `--webkit-ref` pins only `go.mod`; `web/package.json` still needs the npm packages `@hieunyit/webkit-*` `^1.0.0`. While they are unreleased, `--webkit-ref` also exits with code 2 unless `--allow-unpublished` is given (you supply the web packages yourself).
- **Rollback:** generated projects are not affected.

### 10. Plugin code, API clients and UI

| Change | Before | After and what to do | Rollback |
|---|---|---|---|
| `Deps.HTTP` | `*http.Client` | `module.HTTPClient`. Where an `*http.Client` is needed (oauth2, SDKs), use `Deps.HTTP.StdClient()`. | Revert the code together with the webkit version |
| A plugin's QueryClient | Shared the cache with the core | A plugin has its own QueryClient; `setHooks`, `setCsrfToken`, `getCsrfToken`, `setCachedEtag` and `clearEtagCache` of `useAuth().api` are still in the type but throw an `Error` when called (at run time, not at compile time). Remove the calls. | Revert the code |
| Bulk operations | `ids` or `filter` | An action that changes versioned objects takes `items: [{id, version}]`; sending `ids`/`filter` gets a 428. An action that does not depend on versions still takes `ids` (for example `members:batchAdd`) and refuses `items`. In `webkit-core`, `batchTarget` is now `batchItems`. | Client and server must have the same version |
| `Alert` component | One `role` for all variants | `role="alert"` only for `danger` and `warning`, otherwise `role="status"`. Fix tests that query by `role`, or pass `role`. | Revert the code |
| npm scope | `@hieuny` | `@hieunyit`. Fix `package.json`, imports and the registry configuration, then reinstall to update the lockfile. | Revert `package.json` and the lockfile |

### 11. `migrate.on_start` defaults to `false`

- **Before:** the app ran migrations at startup.
- **After:** run `webkit migrate`, or set `WEBKIT_MIGRATE_ON_START=true`. Helm still migrates through a Job.
- **What to do:** add a migrate step to deployment pipelines outside Helm.
- **Rollback:** not needed.

### 12. The inventory plugin moved to `plugins/inventory`

- **Before:** `examples/inventory`.
- **After:** the Go package `.../plugins/inventory/backend`, the frontend `@webkit-plugin/inventory`. `inventory.resources` has no FK to `core.users` any more (migration `202612201201`). Production needs `WEBKIT_PLUGIN_INVENTORY_DB_PASSWORD`.
- **What to do:** fix imports and set the password (Helm generates it, except in the case in [section 2](#2-helm-secrets-and-configmaps)).
- **Rollback:** keep the password in the Secret; the schema stays.

### 13. `config.strict` defaults to `true`

An earlier notice planned this change for the next major version; it takes effect in this one.

- **Before:** configuration warnings were only logged (`config <key>: ...`) and the app started.
- **After:** every warning is a startup error `invalid config: ...` that lists all the keys: unknown keys in `webkit.yaml`, unknown `WEBKIT_*` variables, values of the wrong type, keys that no longer do anything (`http.max_body_bytes`, `seed.roles`, `observability.tracing.enabled`, `observability.tracing.endpoint`), and a `WEBKIT_KEYS_PAGE_TOKEN` shorter than 32 bytes, in every environment including `dev`. Not counted: keys and variables under `modules.`, `features.`, `plugins.integrations.`, `sso.providers.`; dead keys left empty or 0; unknown keys and variables when `config.warn_unknown: false`. The message names the key and the `webkit.yaml` line or env name, and never prints the value.
- **What to do:** before upgrading, run the current version with `WEBKIT_CONFIG_STRICT=true` (or read the `WARN config ...` log lines), then fix each key. Put project-specific keys under `modules.<name>`. Replace a short `WEBKIT_KEYS_PAGE_TOKEN` with the output of `openssl rand -base64 32`, with the consequences in [runbook section 2.2](../runbook.md#22-key-rotation). For a project generated by `create-webkit-app` before this version, remove the block `seed: {roles: ...}` from `webkit.yaml` (the key does nothing).
- **Temporary way back:** `config.strict: false` (env `WEBKIT_CONFIG_STRICT=false`) returns to the old behavior and only logs warnings. It is an escape for the transition, not a permanent setting. Exception: with `deploy_env=production`, a `WEBKIT_KEYS_PAGE_TOKEN` shorter than 32 bytes still stops the app even when `config.strict` is `false`; replace the key before upgrading.
- **Rollback:** set `WEBKIT_CONFIG_STRICT=false` (does not apply to a short page token key in production), or go back to the old binary. No data is affected.

### 14. `Idempotency-Key` no longer guesses secret-issuing routes from the path

- **Before:** the response of a POST whose path ended in `/tokens`, `/api-tokens`, `/scim-tokens`, `/mfa-factors` or `/recovery-codes:regenerate` was never stored; the same key made the handler run again.
- **After:** only `module.NoReplayStore()` decides. Any other route with such a path is now stored and replayed like every route. The core routes that issue secrets already have the option.
- **What to do:** before upgrading, review the POST routes of your modules and plugins with such paths. Add `module.NoReplayStore()` to those that return a one-time secret. If you wrap handlers with `idempotency.Middleware` yourself, do not wrap routes that issue secrets.
- **Rollback:** go back to the old binary.

### 15. Key rotation API and `pagination.Codec` removed

- **Before:** `webkit.RotateKeys`, `webkit.RotateKeysInput` and `pagination.NewCodec` were exported, but their signatures required types in `go/internal`, so code outside the webkit module could not build the values to pass. `webkit.RotateReport`, `pagination.Codec` and `pagination.Cursor` were useful only with those functions.
- **After:** all six are gone from the public API.
- **What to do:** rotate keys with the app's command `rotate-keys [--dry-run]` (unchanged, [runbook section 2.2](../runbook.md#22-key-rotation)). Sign page tokens with `Deps.Pages` in a module, and with `pagination.NewKeysetCodec` elsewhere. Tokens of `NewKeysetCodec` have another format than the old `Codec`.
- **Rollback:** go back to the old code; no data is affected.

### 16. Go API `platform/config`: two fields removed, the observability struct is named

- **Before:** `config.Config` had `HTTP.MaxBodyBytes` and `Seed.Roles`; `Config.Observability` was an anonymous struct.
- **After:** the two fields are gone (their keys had no effect; the JSON body limit is fixed at 1 MiB, and roles are not seeded from the configuration). `Config.Observability` has the named type `config.ObservabilityConfig` with the same fields.
- **What to do:** remove reads of the two fields. Code that uses reflection, type assertions or type switches on the anonymous observability struct must change to `config.ObservabilityConfig`; field access and literals do not change.
- **Rollback:** revert the code together with the webkit version.

### 17. The zod `Settings*PatchSchema` schemas accept `null`

- **Before:** every `Settings*PatchSchema` in `@hieunyit/webkit-core` was a `ZodObject`.
- **After:** the schemas of single values (`Brand`, `PasswordPolicy`, `Session`, `Smtp`, `Banner`, `Maintenance`, `Audit`, `Privacy`, `Mcp`) are `ZodNullable<ZodObject>`; `SettingsMessagePatchSchema`, `SettingsCorePatchSchema`, `SettingsPoliciesPatchSchema` and `SettingsPatchSchema` are still `ZodObject`. Sending `null` for a key of `PATCH /settings` clears the saved value. The HTTP API is only widened.
- **What to do:** TypeScript code that reads `.shape` of the nullable schemas above changes to `.unwrap().shape`; the other four keep `.shape`.
- **Rollback:** go back to the old package. No data is affected.

### 18. Go API `coreapi`: nested objects have named types

- **Before:** the models in `go/api/coreapi` used anonymous structs for nested objects, for example `User.Groups` was `*[]struct{Id Id; Name string}`. Adding an optional field to such an object in the spec broke the build of Go code that used the anonymous struct.
- **After:** every nested object is a named schema and the field has a named Go type (`User.Groups` is `*[]coreapi.UserGroupRef`, `Job.Progress` is `coreapi.JobProgress`, `Plugin.Routes` is `[]coreapi.PluginRoute`...). Some enum types are renamed accordingly, for example `DatasetMetricsAggregation` is now `DatasetMetricAggregation`, and three column role types are merged into `DatasetColumnRole`. Enum constants always carry the type name as a prefix, for example `Pending` is now `IntegrationPolicyStatusStatusPending`, `Bar` is `ChartTypeBar`. The full list is in the CHANGELOG. The HTTP API and the TypeScript types of these fields do not change.
- **What to do:** replace literals and declarations of anonymous structs with the named types, and rename enum types and constants as the CHANGELOG says. The compiler points at every place.
- **Rollback:** revert the code together with the webkit version. No data is affected.

## Behavior changes to check

These changes are not under `### Breaking`, but they can affect a running installation.

| Change | What to do |
|---|---|
| The audit anonymization job runs only with the privileges of the role `webkit_privacy`. Without `WEBKIT_DB_PRIVACY_URL`, the app's login must be a member of that role, or the job fails. `deploy/db-roles.sql` now grants this to `webkit_login`; databases installed earlier do not have it. | Set `WEBKIT_DB_PRIVACY_URL`, or have a DBA run `GRANT webkit_privacy TO webkit_login WITH INHERIT FALSE, SET TRUE;` (use your app's login name). |
| The production TLS check reads the TLS configuration that the driver really uses, on `db.url`, `db.migrate_url`, `db.listen_url`. | Every DSN has exactly one `sslmode=verify-full`, without `ssl=true`. |
| Outside `deploy_env=dev`, the OIDC issuer must be `https`. | Fix the SSO configuration. |
| The app checks the connection budget at startup and refuses to run above `max_connections`. The default plugin pool depends on `tier` (`standard` 4, `light` 2), with a ceiling of 8. | Reduce pools or replicas, use [PgBouncer](pgbouncer.md), or set `db.allow_overcommit: true`. |
| The metrics `webkit_db_pool_*` have an extra label `plugin`. | Filter `{plugin=""}` in queries that want only the core pool. |
| A `plugins.workspace.dir` that holds data webkit did not create stops the app from starting. | Point it at a directory of its own. |
| Helm sets `GOMEMLIMIT` to 80% of `resources.limits.memory` (409MiB for 512Mi). The ratio has not been measured under load. | Watch the CPU spent on GC. Change it with `runtime.goMemLimit`, turn it off with `off`; a `GOMEMLIMIT` in `extraEnv` is kept. Rolling the chart back removes the variable. |
| Job handlers and event subscribers can have a timeout. There is still none by default. `jobs.handler_timeout` applies to every handler that declares none, including the core's long jobs (export, import, data cleanup); a handler over the limit gets its context cancelled. | Before setting it, check how long your jobs really run ([how to choose](module-authoring.md#timeouts-for-jobs-and-subscribers)). Remove the setting to return to the old behavior. |
| Routes that issue secrets (`POST /me/api-tokens`, `/me/mfa-factors`, `/me/recovery-codes:regenerate`, `/scim-tokens`, `/service-accounts/{service_account_id}/tokens`): the same `Idempotency-Key` after a success returns 422 `idempotency_key_reused` and issues no new secret. | Retrying clients handle this code; send a new key to get another secret. |
| `GET /me/personal-data` returns 500, and turning on or adding MFA fails, when audit cannot be written. | Monitor the audit write path. |
| `Build` stops when the app has the core audit component but `Deps.Audit` is wrapped by a layer that does not forward every method. | An audit wrapper must forward `RecordOutcome` and `RecordDenied`. |
| During maintenance, a super admin can still sign in; there is a new command `webkit maintenance on\|off\|status` ([runbook](../runbook.md)). | Nothing. |
| `human_tx`, `machine_tx` and `CoreStats` are Experimental. | Do not rely on them staying the same across MINOR versions ([public-api.md](public-api.md)). |
| The audit hash uses numbers in `changes` in the form PostgreSQL returns from `jsonb` ([DECISIONS](../../DECISIONS.md)). Old rows still verify. During a rolling upgrade, a chain check on a pod of the old version can report a false `event_hash_mismatch` for new rows with a float of 1e21 and above or below 1e-6. A number in `changes` whose large exponent expands it beyond 1024 digits is refused on write. | Check the chain ([`audit-verify`](audit-hash-chain.md#checking-the-chain), or your own tool) only when every pod has the new version. |
| Integration tests refuse to drop the schema `core`, and `testkit` (`ResetModuleSchema`, `NewWithDB`) refuses to drop a module schema, on a database whose name does not look like a test DB. | Rename the test DB, or set `WEBKIT_TEST_ALLOW_DROP=1`. Use `WEBKIT_TEST_DB`. |

## Key and page token configuration

The current version does not change the key format. Production requires `WEBKIT_KEYS_PAGE_TOKEN`; in every environment, a value shorter than 32 bytes stops the app from starting ([section 13](#13-configstrict-defaults-to-true)); in production this does not depend on `config.strict`. This key is not part of a keyring: changing it invalidates pagination cursors and signed download links. How to rotate it: [runbook section 2.2](../runbook.md#22-key-rotation).
