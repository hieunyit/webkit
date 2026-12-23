# Plugin isolation: database, egress, secrets (P2)

Design: PLATFORM-EXT-PLAN §1.9.2 and §1.9.4. Contract: docs/plans/plugin-contract.md §4 and §8. Code: `go/internal/platform/pluginiso`. Migrations: `202612201100_core_api.sql`, `202612221000_p7_plugin_hardening.sql` (P7), `202612261000_core_api_grants.sql` (PR-04: privileges per capability). Operations: docs/runbook.md §2.1b. The `core_api` objects (views, functions, columns, gating, risk): `contracts/core-api/catalog.yaml`, table under "`core_api`" below.

## Trust model (read this first, P7)

A plugin is **Go code compiled into the server process**. Everything below protects the **data paths**: what the
plugin's database role, its `core_api` calls, its egress client and its secrets can reach. It does **not** isolate the
process. An in-process plugin that gets past static analysis (`unsafe`, `//go:linkname`, cgo, a malicious or
compromised third-party dependency, an analyzer bug) can read and write the memory of the whole server: the core pool,
the audit HMAC key, the session keys, every other plugin. The database checks then do not help, because such code can
use the core's own connections.

So:
- **In-process plugins are trusted code.** Review them like core code (CODEOWNERS on `plugins.lock`,
  `plugins.capabilities.json`, `go.mod`/`go.sum`, `go/platform/**`, `go/module/**`; `webkit-plugin check` with
  pluginlint, govulncheck and the dependency diff). The isolation here limits the damage of a **buggy** plugin (model
  (a) of the review) and raises the cost of a malicious one; it is not a sandbox.
- **Untrusted code needs an out-of-process boundary** (a separate process or container talking to the core over an
  authenticated API, with its own DB role). That mode is approved and planned after P7 (DECISIONS 2026-12-12,
  PLATFORM-EXT-PLAN §10); until it exists, run only reviewed, internal plugins.

What P7 changed so that a plugin that stays inside pluginlint's rules finds nothing to escalate with:
- the `Deps` a plugin receives hold only closures (`plugins.Manager.Seal`): no field points at a core service, the
  core pool, a key or the configuration (`config.RootOf` returns nil), so reflection (banned anyway) finds nothing;
- pluginlint allows only an explicit list of webkit packages (`go/module`, `go/platform/{errors,httpx,validate,crud,
  pagination,query,batch,etag,idempotency}` and the pure helpers of `go/platform/db`), and bans `reflect`, `unsafe`,
  `go/platform/config`, `go/webkit`, `net/http/httputil`, `net/http/httptest`, `net.File*`, `os.NewFile`,
  `runtime/debug`, `debug/*`, `encoding/gob`, bare `go` statements;
- plugin migrations run logged in as the plugin role;
- the audit HMAC key is used only inside the core audit service; plugin entries are chained by the core.

## Isolation levels (R1)

Three levels (contract §R, DECISIONS 2026-12-12 "Ba mức cách ly plugin"). This guide describes `isolated`, the
default. `trusted` plugins get the **core** `Deps` (core role, on their own pool capped at `db_pool`; migrations as the
migrate role like a core module; no `webkit_plugin_<id>` role) and keep everything else: gate, breaker, limits, recover, Init deadline,
obligations, sealed Deps, egress allowlist and secrets. Trusted is refused unless `approval_mode: git` and a
CODEOWNERS rule covers `plugins/<id>/` (`webkit-plugin check`), and it can never be `remote`. A compiled plugin with
`isolation: remote` is `failed` (`incompatible`, violation `isolation`): the out-of-process runtime is not in this build.

**Who decides that a plugin is trusted (R-H1).** `isolation: trusted` in the compiled `plugin.yaml` is a request. The app
runs the plugin as trusted (migrations as the migrate role, core role for its pool) only when that exact manifest is
approved: its approval hash, which covers `isolation`, equals its entry in the committed `plugins.capabilities.json`
embedded in `cmd/server/plugins_gen.go`, or the approved hash recorded in `core.plugins` by an earlier such deploy.
Otherwise, also when the record cannot be read, the plugin runs **isolated**: own role, plugin migration guard,
`pending_approval`, and a warning in the log. A migration that needs the core then fails the migrate job without
touching `core` (`TestR_1_TrustedOnlyWhenApproved`, `TestR_1_UnapprovedTrustedMigrationCannotTouchCore`).

The approval is the review of a pull request, so it is worth what the repository settings enforce. `webkit-plugin check`
and CODEOWNERS block nothing by themselves. **Branch protection of the default branch must:**
1. require the `plugins` CI job ("Plugins (webkit-plugin check)"), which refuses a stale `plugins_gen.go` and a trusted
   plugin with any file outside CODEOWNERS;
2. require a pull request with "Require review from Code Owners" (and dismiss stale approvals), without a bypass.

CODEOWNERS must cover `cmd/server/plugins_gen.go` (this repository covers all of `cmd/server/`), `plugins.capabilities.json`, `plugins/*/plugin.yaml` and the whole
`plugins/<id>/` tree of every trusted plugin. The workflow file that defines the job (`.github/workflows/`) is worth
an owner too; this repository gives it one.

**A trusted plugin has its own connections (R-M1).** Its `Deps.DB`/`Deps.Tx` are a separate pool on the core role with
`max_conns` = the tier's `db_pool` (after `plugins.max_db_pool`), so it waits on itself and cannot take the core pool's
connections. The pool counts in the connection budget, and in the `CONNECTION LIMIT` of the app role. JOIN, foreign
keys and one transaction with `core.*` work as before. It still shares the server's CPU, I/O and row locks.

**Accepted limits of the in-process model:**
- **Egress through a third-party library is only a warning (R-M2).** The allowlist, the SSRF block and the metadata
  block live in `Deps.HTTP`. A library that opens its own connections (an OTLP exporter, a Prometheus pusher, an SDK
  with its own client) bypasses them, to `169.254.169.254` too. pluginlint warns about a module missing from
  `dependencies:` and says nothing once it is declared. This is accepted because plugins of these levels are reviewed,
  trusted code: the control is the CODEOWNERS review of `go.mod`/`go.sum` and the dependency diff of `check`. Block
  metadata and internal ranges for the whole pod as well (NetworkPolicy or an egress proxy, IMDSv2 with hop limit 1).
  Code you would not trust with this belongs out of process.
- **pluginlint and ESLint are not a boundary (T4).** They refuse the bypasses found in review (fixtures `t4poc`,
  `t4.test.mjs`), but static analysis cannot follow every value: code inside a third-party module, or data flow through
  interfaces and generics the analyzer does not model, is not seen. The controls that hold at run time are the database role,
  the `core_api` functions, `Deps.HTTP` for traffic that goes through it, the gate and the CSP.
- **Plugin frontends share the page (T4).** The route, slots and search results of a plugin get their own `QueryClient`,
  and `useAuth().api` without `setHooks`, `setCsrfToken`, `getCsrfToken` and `clearEtagCache`. That stops accidents and
  the direct route to the core cache. It is the same JavaScript realm, so hostile code can still reach the DOM, React
  internals and the API as the user; the CSRF token cannot be kept secret from it. `useAuth()` still returns the current
  user, the session and actions such as `logout`. Only a separate origin (iframe, level `remote`) would isolate it.
- **A foreign key tells whether a UUID exists.** With `core_references`, inserting an unknown id fails with `23503` and
  a known one works, so the plugin learns whether a user or group has that id. Accepted for both levels: ids are random
  UUIDs (no enumeration), nothing else about the row is revealed, and a plugin with `core_read` reads more anyway. Do
  not return the difference to callers: answer an unknown id like any other invalid input.
- **A trusted plugin's foreign keys are not checked.** The rules below (a plugin never blocks a core delete) are
  enforced for `isolated` only; for a trusted plugin they are part of the review, as for a core module.

What `isolated` gained in R1, without reopening a PLUGIN-SECURITY-REVIEW fix (no table privilege on `core.*` beyond
the column grants below, migrations still logged in as the plugin role, the same SQL guard, sealed Deps, approval
narrowing in Go and in the database):

- **`plugin_read`.** Schema `<id>_api` (created and owned by the migrate role; the plugin role has `CREATE` there only
  while its migrations run) holds the views a plugin exports (`capabilities.exports`). The views belong to the
  exporter's role, so they read its tables with its rights; nothing in `<id>` itself is ever granted. A reader with
  `plugin_read: [<target>.<object>]` (and `<target>` in `requires`) is recorded in `core.plugin_read_grants` by the
  migrate job; `core.plugin_read_apply()` (SECURITY DEFINER, owned by the migrate role, EXECUTE for `webkit_app`)
  grants `USAGE` on `<target>_api` and `SELECT` on the object only while both plugins are enabled and `active` (not
  tripped, failed, pending approval or missing) and
  the pair is approved (reader `approved_capabilities.plugin_read`, target `approved_capabilities.exports`), and
  revokes otherwise. The core runs it after `:enable`, `:disable`, `:approveCapabilities` (same transaction), when the
  circuit breaker trips a plugin and at startup; the migrate job after provisioning. Tests: `TestR_1_IsolationLevels`,
  `TestR_1_PluginReadFollowsState`.
- **Foreign keys to the core.** `core_references: [users, groups]` grants `REFERENCES (id)` on `core.users` /
  `core.groups` (column privilege, nothing else). The migration guard allows exactly `REFERENCES core.users(id)` /
  `core.groups(id)` followed by `ON DELETE CASCADE` or `ON DELETE SET NULL`. `USAGE` on schema `core` is granted only while the plugin's migrations run (the DDL must resolve the name);
  at run time the FK check uses the referenced table owner's rights. `verifyIsolation` accepts exactly these column
  grants. Residual: an FK insert takes `FOR KEY SHARE` on the user/group row, so a plugin transaction can delay a core
  delete of that row; the watchdog's blocking ceiling (`plugins.max_lock_timeout`) covers it. A core migration that dropped and recreated `core.users` / `core.groups` (`DROP ... CASCADE`) would drop the plugin FKs with it: core migrations never do that (append-only), and a plugin that needs the FK re-creates it in a new migration if it is ever lost.
- **A plugin never blocks a core delete (R-H2).** An admin or SCIM removing a group must not fail because of a plugin
  table. The migration guard refuses, before anything runs, `SET NULL` on a column with `NOT NULL`, `PRIMARY KEY` or
  `CHECK`, and any plugin foreign key onto a table such a cascade empties that is not itself `CASCADE` (or `SET NULL` on a
  nullable column). The migrate job then checks the real catalog (`pg_constraint`, `pluginiso.verifyCoreDeletes`) along
  every cascade, including domains, generated columns, partition keys, indexes a NULL could violate, triggers and
  rules; a finding fails the job with the `ALTER TABLE … DROP CONSTRAINT` that fixes it. That second check runs after
  the plugin's migrations committed: if only it catches the problem, the constraint exists until the statement is run.
  Both run at migrate time; the plugin role owns its tables, so code that alters them at run time is outside this
  check until the next migrate. Tests: `TestR_1_PluginGuardForeignKeysNeverBlockCore`,
  `TestR_1_ProvisionRefusesBlockingConstraints`.
- **Plugin rows stay out of the core logs.** PostgreSQL puts the failing row in the `DETAIL` of a constraint error. The
  core logs and returns the message and SQLSTATE only (`TestR_1_PluginRowDataStaysOutOfCoreLogs`). The PostgreSQL server
  log does contain `DETAIL` by default: set `log_error_verbosity = terse` if plugin rows must not reach it.
- **More `core_api` views** (each its own `core_read` entry, granted only when declared, filtered by the approved set):
  `users_directory(id, name, status, created_at)` (no e-mail, phone or login; for pickers and "created by") and
  `group_member_counts(group_id, n)` (non-expired memberships, no member identities). R2 adds the PII-free stats views
  `stats_users_by_status`, `stats_logins_daily`, `stats_audit_daily`, `stats_jobs`, `stats_plugins`.
  `users_contact` stays the only view with an e-mail. A plugin that did not declare a view gets `42501`
  (`TestR_1_IsolationLevels` checks `users_directory`).
- **`core_api` follows the approval, and for most of it the plugin's state.** An entry missing from
  `core.plugins.approved_capabilities` approves nothing (`{}` withholds everything), and so does a missing
  `core.plugins` row (plan v2 A2, migration `202612281000`; see "Startup order" below). The statistics views,
  `group_member_counts`, `notify_send` and any view added later need the plugin enabled and `active`. The views about
  people and groups (`users_public`, `users_contact`, `users_directory`, `groups_public`, `group_members_public`),
  `audit_append`, `publish_event` and `enqueue_job` stay open to a disabled, tripped, failed or pending plugin, within
  its approval, because its personal data export, anonymization and retention jobs still run. Tests:
  `TestR_1_InactivePluginKeepsObligationsOnly`, `TestR_1_EmptyApprovalWithholdsEverything`.
- **`core_api` privileges per capability (PR-04, migration `202612261000_core_api_grants.sql`).** A plugin role holds
  in `core_api` exactly what its provisioned grants (`core.plugin_grants`, from the manifest) and its approval give it,
  and nothing is granted to every plugin role or to PUBLIC:

  | Object | Privilege held when | Gate inside (unchanged) |
  |---|---|---|
  | view `<v>` | `SELECT` while `<v>` is in the manifest's `core_read` | `core.plugin_may_read('<v>')`: rows only when approved, per state (above) |
  | `publish_event` | `EXECUTE` while the approved `events_publish` is not empty | name and allowlist |
  | `enqueue_job` | `EXECUTE` while the approved `jobs` is not empty | name and allowlist |
  | `audit_append` | `EXECUTE` while the approved `audit_actions` is not empty | name, allowlist, AUD-04, MAC |
  | `notify_send` | `EXECUTE` while `notify: true` is declared and approved | enabled + `active`, type prefix, link, rate |
  | anything else in `core_api` (a function added later, a table) | never, until the catalog and `core.core_api_function_grants` map it | |

  The plugin state (disabled, tripped...) does not change privileges; it stays enforced row by row, so the data
  obligations of a disabled plugin keep working. The approval of a *view* is a row gate, not a privilege, on purpose: a
  plugin waiting for the approval of a new view (`pending_approval`, or a trusted plugin without approval) reads zero
  rows instead of failing its `Init` or a data obligation on `42501` (`TestR_1_UnapprovedTrustedInitHasNoCapability`);
  a view removed from the manifest loses its `SELECT` at the next migrate job. For a function both answers are `42501`,
  so its approval is a privilege. `core.plugin_core_api_apply()` (SECURITY DEFINER, owned by the
  migrate role, EXECUTE for `webkit_app`) reconciles the privileges: it revokes what the rule does not give (also from
  PUBLIC and from a `webkit_plugin_*` role whose `core.plugin_grants` row is gone) and grants back what an approval
  gives, never more than `core.plugin_grants`. It is idempotent (it runs a statement only for a difference). The
  migrate job runs it after provisioning each plugin (both provisioning modes) and for every role at the end; the core
  runs it with `core.plugin_read_apply()` at startup (`plugins.Manager.Prepare` before the first plugin `Init`, and
  `plugins.Sync` after the last), after `:enable`, `:disable`,
  `:approveCapabilities` and when the breaker trips. So a narrowed approval removes the `EXECUTE` at once and reads no
  row of the view at the next statement; a narrowed manifest removes the `SELECT` at the migrate job (G15/G16); an
  approval in the admin UI gives the `EXECUTE` of the approved capabilities without a new migrate job (G17). Effect on
  an open plugin connection (`TestPR05_RevocationOnOpenConnection`): the next statement outside a transaction is
  refused (`42501`) once the privilege is gone, also for a prepared statement; inside an open `READ COMMITTED`
  transaction PostgreSQL may still pass the privilege check until the transaction takes a new lock (observed on
  PostgreSQL 16: the statement ran and read no row), the `42501` comes with the next transaction.
- **A plugin role without `core.plugin_grants` reads nothing (G3).** `core.plugin_may_read` treated "no
  `core.plugin_grants` row" as a core role and returned `true`. A `webkit_plugin_*` role without its row (a half-removed
  plugin, docs/runbook.md) now reads no row, and `core.plugin_core_api_apply()` revokes its privileges; core roles
  (`webkit_app`, the migrate role, trusted plugins on the core role) are unchanged. Tests: `TestPR05_LifecycleMatrix`,
  `TestPR05_G3_OrphanRole`.
- **Startup order (plan v2 A2).** No plugin code runs on an approval the database does not hold. Before the first
  plugin `Init` (after the core components' `Init`, so the audit of a deploy approval is wired, and before any plugin
  pool exists), `plugins.Manager.Prepare` runs in one transaction under the `core.locks` row `plugins.sync` (replicas
  starting together prepare one after the other): it inserts the `core.plugins` row of a new plugin with the deploy's
  approval (R-04: only a matching committed entry approves a first install, or `plugins.approval.dev_auto_approve` for
  an isolated plugin outside production; otherwise `pending_approval`, nothing approved), applies
  a matching committed snapshot (`approval_mode: git`) to an upgraded plugin with its `plugin.capabilities_approved`
  audit, puts a plugin whose approval hash differs in `pending_approval` (effective capabilities: the intersection of
  the manifest and the last approval), reconciles `plugin_read` and `core_api` privileges and reloads the cache. A
  failure stops the start. `plugins.Sync` (finalize) runs after every `Init` and records `Init` failures, versions and
  `missing`. A missing `core.plugins` row now approves nothing, in SQL (`core.plugin_caller`,
  `core.plugin_may_read`, `core.plugin_core_api_allowed`) and in Go (`Manager.Capabilities` with a database). Tests:
  `TestA2_BootstrapLifecycle` (first install, restart, upgrade with and without the snapshot, rollback),
  `TestA2_ConcurrentPrepare`, `TestA2_UnapprovedTrustedPendingBeforeInit`, `TestA2_GitApprovedFirstInstallAndMissingRow`.
- **Dependencies.** `dependencies:` is no longer required: an undeclared third-party module is an analyzer warning;
  `go.mod`/`go.sum` stay CODEOWNERS-reviewed and `check` still lists new modules (dependency diff, govulncheck).

## Managed Postgres (`plugins.provisioning`)

`managed` (default): the migrate role creates and updates the plugin roles (needs `CREATEROLE`, see "The database
role"). `external`: the migrate job never runs `CREATE/ALTER ROLE` or grants on `core`; it runs the plugin
migrations (as the plugin role), creates the schemas, hands objects over, writes `core.plugin_grants`, and verifies the
role (`CONNECTION LIMIT ≥ pool × plugins.max_pods + 2`, `search_path`, the three guards, `CONNECT`, `core_api` usage,
`REFERENCES`); any gap fails the job with the statement that fixes it. The privileges on `core_api` objects follow the
same rule in both modes (PR-04): the migrate job runs `core.plugin_core_api_apply('<id>')` (it owns `core_api`, no
`CREATEROLE` needed; the core runs the same function at startup and after approvals in every mode), then checks that
the role holds exactly the declared views and the functions of its approved capabilities, and that PUBLIC holds
nothing in `core_api`. A privilege the function cannot revoke (granted by another grantor) fails the job with the
`REVOKE` to run. The DBA script grants the manifest's views and functions (`GRANT EXECUTE` only for the capabilities
the manifest declares) and revokes everything else in `core_api` from the role and from PUBLIC.
The DBA script: `server migrate --plugin-sql plugins.sql` (or `webkit-plugin sync --dba-sql plugins.sql`), then
`psql -v webkit_plugin_<id>_password='…' -f plugins.sql` (passwords are psql variables, never in the file). It is
idempotent; rerun it after a manifest change (new `core_read`, tier, limits).

| | Amazon RDS / Aurora PostgreSQL | Google Cloud SQL | Azure Database for PostgreSQL Flexible Server |
|---|---|---|---|
| Superuser | none; `rds_superuser` is the admin group | none; `cloudsqlsuperuser` | none; `azure_pg_admin` |
| Role that runs the DBA script | the master user (member of `rds_superuser`, has `CREATEROLE`) | the default `postgres` user (`cloudsqlsuperuser`, `CREATEROLE`) | the server admin (member of `azure_pg_admin`, `CREATEROLE`) |
| `managed` mode possible? | yes: give the migrate role `CREATEROLE` (`ALTER ROLE webkit_migrate CREATEROLE`) and DB ownership; PG16 ADMIN OPTION rule applies | yes, same | yes, same |
| Revoke advisory-lock / `lo_*` functions from PUBLIC | allowed for `rds_superuser` on PG16 (functions in `pg_catalog` owned by `rdsadmin`: if refused, skip, the watchdog covers advisory locks) | usually refused (owned by `cloudsqladmin`): skip those lines, watchdog | usually refused: skip those lines, watchdog |
| `REVOKE TEMPORARY ON DATABASE … FROM PUBLIC` | database owner | database owner | database owner |
| Membership `GRANT webkit_plugin_<id> TO <migrate> WITH INHERIT TRUE, SET TRUE` | needed (object hand-over, `plugin_read` grants) | needed | needed |
| Notes | `rds_superuser` cannot grant `SUPERUSER`/`REPLICATION`/`BYPASSRLS`, which the plugin role never needs; `rds.force_ssl` does not affect the plugin DSN (`sslmode` comes from `db.url`) | IAM database users are not supported for plugin roles (password login, SCRAM) | Entra ID roles are not supported for plugin roles (password login); `azure.extensions` is irrelevant (plugins create no extension) |

Privileges the migrate role needs in `external` mode: ownership of the database (or `CREATE` on it, for the schemas),
ownership of `core` / `core_api` (it ran the core migrations) and membership in each plugin role. It never needs
`CREATEROLE`.

## What a plugin gets in `module.Deps`

| Field | Plugin implementation |
|---|---|
| `DB`, `Tx` | Its own pgx pool, logged in as `webkit_plugin_<id>`. `search_path = <id>, core_api`. Size is `min(limits.db_pool, plugins.max_db_pool)`. After a `Tx` commit the core chains the audit entries the transaction queued (P7). |
| `Audit` | A closure over the core audit service: redaction and the entry MAC in Go, then `core_api.audit_append` queues the entry in the plugin's transaction; the core chains it (P7, see "Audit"). |
| `Events` | `core_api.publish_event` |
| `Jobs` | `core_api.enqueue_job` |
| `Notify` | `core_api.notify_send`. Needs `capabilities.notify`. |
| `Users` | Reads `core_api.users_public` (id, name, status; no e-mail). Needs `core_read: [users_public]`; otherwise returns `PermissionError`. With `core_read: [users_contact]` (P5) it reads `core_api.users_contact`, which adds the e-mail of a `UserRef`. |
| `HTTP` | Egress-allowlisted client (`capabilities.egress`) |
| `Secrets` | `WEBKIT_PLUGIN_<ID>_*` listed in `capabilities.secrets` |

Every field is a closure-backed adapter (P7, `plugins.Manager.Seal`). `Settings` reads only the plugin's own keys
(its `SettingDef`s and `capabilities.settings`), `Services` resolves only `requires_services`, `Config` is the plugin's
section without `Root()`, `Go` starts only while the plugin is active and its context is cancelled when the plugin is
gated. Every capability check uses the **approved** set (the manifest narrowed to `core.plugins.approved_capabilities`):
a capability added by an update is unusable until a super admin approves it, in Go and in the database
(`core.plugin_caller`, `core.plugin_may_read`).

Plugin code does not change. `module.Write`, `Deps.Record`, `Deps.Audit.InTx` and the other calls keep their signatures, and the plugin's rows, audit entry, event and job commit or roll back in **one** transaction on the plugin pool.

## The database role

The migrate role needs `CREATEROLE` and ownership of the database; superuser is not required (tested by `TestP_5_ProvisionNonSuperuserMigrate` on PostgreSQL 16). Details for a non-superuser migrate role:
- it never restates `SUPERUSER`/`REPLICATION`/`BYPASSRLS`/`CREATEDB` on an existing role (PostgreSQL refuses that even to remove them); the isolation check afterwards still fails the job if the role has any of them;
- `ALTER … OWNER TO` needs `CREATE` on the schema for the new owner: provisioning grants it inside its transaction and revokes it before commit, so the plugin role never holds it;
- on PostgreSQL 16+ a plugin role created by another role (a DBA, an earlier migrate role) needs `GRANT webkit_plugin_<id> TO <migrate> WITH ADMIN OPTION` once; the job fails with that statement otherwise.

**Plugin migrations run as the plugin role (P7, review C1).** `App.Migrate` calls `pluginiso.MigrateAsPlugin` for each
plugin: the migrate role creates the login role and schema `<id>`, creates the goose version table and grants the
plugin role `CREATE` on its schema and DML on the version table; then the migrations run on a connection **logged in
as `webkit_plugin_<id>`** (session_user is the plugin role, so `RESET ROLE`, `SET ROLE` and `SET SESSION AUTHORIZATION`
reach nothing else), recorded in `core.plugin_migrating` so the watchdog leaves a long `CREATE INDEX` alone; finally the
grants are revoked again. Statically, `migrations.CheckPluginSchema` and `webkit-plugin check` refuse `DO`, `EXECUTE`,
dollar-quoted text, `SECURITY DEFINER`, `GRANT`/`REVOKE`, `ALTER DEFAULT PRIVILEGES`, `SET`/`RESET ROLE`,
`SESSION AUTHORIZATION`, `RESET ALL`, `LISTEN`/`NOTIFY`, advisory locks and large objects. Decision on functions: a
plain `CREATE FUNCTION` in `LANGUAGE sql`/`plpgsql` with a `'...'` body is allowed; it is `SECURITY INVOKER` and owned
by the plugin role, so it can do nothing the plugin role cannot (DECISIONS 2026-12-22 P7).

The migrate job then provisions the role (`pluginiso.Provision`, called by `App.Migrate` after the plugin migrations):
- `LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS CONNECTION LIMIT …`;
- the password is sent as a SCRAM verifier, so the plaintext never reaches the server log;
- the role is a member of **no** role. `SET ROLE` has nothing to switch to, and `RESET ROLE` and `RESET SESSION AUTHORIZATION` return to the same role. Provisioning removes any membership someone adds.

Privileges:
- `CONNECT` on the database, `USAGE` on schema `<id>` (no `CREATE`), and `USAGE` on `core_api`;
- `SELECT` on the declared `core_api` views only (rows only when approved);
- `EXECUTE` on a `core_api` function only when the declared and approved capability it checks is not empty
  (`events_publish`, `jobs`, `audit_actions`, `notify`; PR-04, see "`core_api` privileges per capability" above). The
  function still checks the caller's capabilities itself.

Every object in schema `<id>` except `goose_db_version` is handed to the plugin role: tables, views, sequences, functions and types.

**Why hand over the objects instead of the schema (deviation, see DECISIONS).** Before P7 plugin migrations ran as the migrate role; installs migrated then still have objects the hand-over fixes. A view or `SECURITY DEFINER` function a plugin migration creates over `core.users` would otherwise run with the migrate role's privileges (test: `p2iso.leak`). Once it belongs to the plugin role, it runs with the plugin's privileges and is denied. The plugin role does **not** own the schema itself, so a pod still cannot create objects (SEC-14) or drop the goose version table.

Other effects:
- `REVOKE ALL … FROM PUBLIC` on the plugin's schema and its objects, so another plugin cannot read them.
- After every provisioning the role is checked: no privileged attributes, no membership, no usage on `core`, no privilege on any `core` relation, exactly the `core_api` privileges of its approved manifest and none for PUBLIC there. Any failure makes the migrate job fail.
- The pool checks the same things when it opens. A DSN that points at another role fails the plugin (`deps_failed`); the core keeps running.

## `core_api`

The list below is generated from `contracts/core-api/catalog.yaml`, the single source of the `core_api` contract
(views, functions, columns, signatures, gating, risk level, lifecycle). `go test ./contracts/core-api` fails when this
table, `tools/webkit-plugin/plugin.schema.json` or `contracts/core-api/compatibility.yaml` is stale, and the DB
contract test (`TestCoreAPICatalogMatchesDatabase`) fails when the migrated schema differs from the catalog. A
`core_read` entry that is not a view of the catalog is refused by `webkit-plugin check` and by
`module.PluginManifest.Validate`.

<!-- core-api-catalog:begin (generated from contracts/core-api/catalog.yaml by `make core-api-gen`; do not edit) -->

11 views and 15 functions (source: `contracts/core-api/catalog.yaml`; risk levels: plan v2 §3.3).

**Views** (all `security_barrier`, revoked from PUBLIC, `SELECT` granted only when listed in `core_read`, rows
gated by `core.plugin_may_read('<view>')`):

| View | Columns | Risk | Personal data | Disabled, tripped or pending plugin | Status |
|---|---|---|---|---|---|
| `users_public` | id uuid, name text, status text | L1 | name | rows (data obligations) | stable |
| `users_contact` | id uuid, name text, email citext, status text | L3 | name, email | rows (data obligations) | stable |
| `groups_public` | id uuid, name text, source text | L1 | none | rows (data obligations) | stable |
| `group_members_public` | group_id uuid, user_id uuid | L2 | membership | rows (data obligations) | stable |
| `users_directory` | id uuid, name text, status text, created_at timestamptz | L1 | name | rows (data obligations) | stable |
| `group_member_counts` | group_id uuid, n bigint | L2 | none | no rows (needs enabled + active) | stable |
| `stats_users_by_status` | status text, n bigint | L2 | none | no rows (needs enabled + active) | stable |
| `stats_logins_daily` | day date, result text, n bigint | L2 | none | no rows (needs enabled + active) | stable |
| `stats_audit_daily` | day date, module text, action text, result text, n bigint | L2 | none | no rows (needs enabled + active) | stable |
| `stats_jobs` | state text, kind text, n bigint | L2 | none | no rows (needs enabled + active) | stable |
| `stats_plugins` | state text, n bigint | L2 | none | no rows (needs enabled + active) | stable |

**Functions** (`SECURITY DEFINER`, `search_path = pg_catalog, pg_temp`, revoked from PUBLIC; `EXECUTE` granted
only when the approved manifest gives the capability in *Checks* a non-empty value, and the function checks it again):

| Function | Returns | Checks | Risk | Disabled, tripped or pending plugin | Status |
|---|---|---|---|---|---|
| `core_api.publish_event(uuid, text, jsonb)` | uuid | `capabilities.events_publish` | L1 | allowed (within the approval) | stable |
| `core_api.enqueue_job(uuid, text, jsonb, timestamptz, text, uuid)` | uuid | `capabilities.jobs` | L1 | allowed (within the approval) | stable |
| `core_api.audit_append(uuid, timestamptz, text, uuid, bytea, text, text, uuid, text, text, uuid, text, jsonb, text, uuid, text, bytea, text, text, text, text, boolean, bytea)` | void | `capabilities.audit_actions` | L1 | allowed (within the approval) | stable |
| `core_api.notify_send(uuid, text, jsonb, jsonb, text, jsonb)` | uuid | `capabilities.notify` | L2 | refused (needs enabled + active) | stable |
| `core_api.users_search(text, text, uuid, integer)` | TABLE(id uuid, name text, status text, created_at timestamptz) | `capabilities.core_read` has `users_directory` (`core.plugin_may_read`) | L1 | allowed (data obligation of the view) | experimental |
| `core_api.users_page(text, uuid, integer)` | TABLE(id uuid, name text, status text, created_at timestamptz) | `capabilities.core_read` has `users_directory` (`core.plugin_may_read`) | L1 | allowed (data obligation of the view) | experimental |
| `core_api.groups_search(text, text, uuid, integer)` | TABLE(id uuid, name text, source text) | `capabilities.core_read` has `groups_public` (`core.plugin_may_read`) | L1 | allowed (data obligation of the view) | experimental |
| `core_api.groups_page(text, uuid, integer)` | TABLE(id uuid, name text, source text) | `capabilities.core_read` has `groups_public` (`core.plugin_may_read`) | L1 | allowed (data obligation of the view) | experimental |
| `core_api.group_members_page(uuid, uuid, integer)` | TABLE(group_id uuid, user_id uuid) | `capabilities.core_read` has `group_members_public` (`core.plugin_may_read`) | L2 | allowed (data obligation of the view) | experimental |
| `core_api.user_groups_page(uuid, uuid, integer)` | TABLE(group_id uuid, user_id uuid) | `capabilities.core_read` has `group_members_public` (`core.plugin_may_read`) | L2 | allowed (data obligation of the view) | experimental |
| `core_api.group_has_member(uuid, uuid)` | boolean | `capabilities.core_read` has `group_members_public` (`core.plugin_may_read`) | L2 | allowed (data obligation of the view) | experimental |
| `core_api.stats_audit_range(date, date)` | TABLE(day date, module text, action text, result text, n bigint) | `capabilities.core_read` has `stats_audit_daily` (`core.plugin_may_read`) | L2 | refused (needs enabled + active) | experimental |
| `core_api.stats_logins_range(date, date)` | TABLE(day date, result text, n bigint) | `capabilities.core_read` has `stats_logins_daily` (`core.plugin_may_read`) | L2 | refused (needs enabled + active) | experimental |
| `core_api.human_require(uuid)` | uuid | `capabilities.human_tx` | L3 | refused (needs enabled + active) | experimental |
| `core_api.machine_require(uuid)` | uuid | `capabilities.machine_tx` | L3 | refused (needs enabled + active) | experimental |

<!-- core-api-catalog:end -->

The experimental human-in-transaction contract and its scope limits are described in
[Human authorization inside plugin write transactions](../architecture/human-transaction-authorization.md).

Add new views; never widen an existing one silently (a new column, a changed type or a removal without deprecation
fails the compatibility check against `contracts/core-api/compatibility.yaml`; add `<view>_v2` instead).

### Reading `core_api` from plugin queries: performance rules

Measured with `tools/core-api-bench` (Standard dataset: 50,000 users, 500,000 inventory records, PostgreSQL 16, under
the real plugin roles). The views are `security_barrier`, so PostgreSQL does not push a plugin's join or filter
condition through them, and the plan falls back to a sequential scan of `core.users`:

- **Enrich a page in two steps, never JOIN a `core_api` view.** Fetch the page of your own table first (ids and the
  user ids it references), then read the users with one batch query on the primary key:
  `SELECT id, name, status FROM core_api.users_public WHERE id = ANY($1)` (or `Deps.Users.GetMany`). The same page of
  50 inventory records took **3.6 ms** (p50) in two steps and **227 ms** as `JOIN core_api.users_public`
  (seq scan of `core.users`, ~60x slower, worse under concurrency). Use the same pattern with the other
  views (they share the barrier; only `users_public` was measured for this case).
- **Do not filter or sort by name through the views** (`WHERE name ILIKE …`, `ORDER BY name`, keyset pagination on
  `users_directory`, filtering your records by owner name): each is a seq scan of `core.users` (30-105 ms p50 at 50,000
  users against 0.7-4 ms on the base table; filtering inventory records by owner name: 184 ms) because the trigram
  and sort indexes cannot be used below the barrier.
  Search and paginate users and groups with the `core_api` directory functions (`users_search`, `users_page`,
  `groups_search`, `groups_page`, `group_members_page`, `user_groups_page`, `group_has_member`; index-only, 2-7 ms p50
  at 50,000 users: [core-api/directory.md](core-api/directory.md)); do not copy names into your tables to work around it.
- Lookups by id and batches by `id = ANY($1)` use `users_pkey` and are cheap (1.7 ms and 3.6 ms p50).
- `stats_audit_daily` and `stats_logins_daily` aggregate the whole audit log on every call, whatever `day` filter you
  add (0.46-0.65 s p50 for 30 days at 1M audit events, every partition scanned): do not call them per request.

### `users_contact`: e-mail is personal data (P6)

`users_public` deliberately has no e-mail (P2). `users_contact` is the only core_api view with one, so it is its own
capability and is never implied:

- **Declared explicitly.** Only `core_read: [users_contact]` grants `SELECT` on the view (provisioning grants exactly the
  declared views and revokes the rest); `Deps.Users` returns an e-mail only then. A plugin with `users_public` alone
  gets `42501` on the view (`TestP_6_UsersContactNeedsItsOwnCapability`).
- **Reviewed and approved.** The capability shows up in `plugins.capabilities.json` (CODEOWNERS review), and in
  Admin › System › Plugins as its own `core_read` value labelled *personal data: user e-mail*, in the capability list
  and in the approval diff. Adding it to an installed plugin changes the capability hash, so the plugin is
  `pending_approval` until a **super admin** approves it in an elevated session; the approval is audited
  (`plugin.capabilities_approved`, with the previous and new hash).
- **Audit.** Reads through the view are not audited row by row, like core reads of user lists. What is audited: the
  approval above, and every write the plugin makes about a user through `Deps.Audit` (for inventory, `resource.*`
  with `owner_user_id`). Audit fields are the action's declared allowlist (AUD-04); inventory's do not include the
  e-mail, so it never reaches the audit log through the plugin.
- **DSAR and anonymization.** The view is read live, so the e-mail stays in `core.users`: the core's DSAR export
  already contains it, and anonymizing the user changes what the view returns at once. A plugin that **copies** the
  e-mail into its own tables must declare `personal_data: true` and return the copy from its `PersonalData`
  provider and clear it in `Anonymize` (see "Data obligations" below). Inventory stores only `owner_user_id` and
  resolves the e-mail per request, so it has nothing extra to export or anonymize.
- **Retention.** No copy, nothing to retain. A plugin that caches e-mails must document and enforce its retention.

**Functions.** All of them are `SECURITY DEFINER`, use `SET search_path = pg_catalog, pg_temp`, and have EXECUTE revoked from PUBLIC. They identify the caller by `session_user`, which `SET ROLE` cannot change, and look it up in `core.plugin_grants`. Only the migrate job writes that table, from the compiled manifests; the app role can only read it.

| Function | Checks |
|---|---|
| `audit_append(...)` | Queues one entry in `core.audit_plugin_pending` (no chain-head lock). See the audit section below. `audit_chain_head()` was removed in P7. |
| `publish_event(id, type, data)` | Name checks (below). `source` is set to the plugin. Deliveries go to the subscriptions this build registered (`core.event_subscriptions`, synced from the jobs registry at startup), never to subscriptions the plugin names. |
| `enqueue_job(...)` | Name checks (below). `module` is forced to the plugin. Dedupe works as in the core. |
| `notify_send(user, type, title, body, link, data)` | `capabilities.notify`. The type starts with `<id>.`. The recipient is an existing, active, non-anonymized **user** (not a group, not an address). The link is empty or a same-origin relative path (`/…`, not `//`, no backslash or whitespace). Sizes are bounded. Rate limit per plugin per minute (default 120): SQLSTATE 54000. It queues the core job `notify.plugin_send`, so the core notify path then applies preferences, the inbox, e-mail and the SEC-26 base_url link. Counted in `webkit_plugin_notifications_total{plugin,outcome}`. |

Name checks: the first segment of an audit action, event type or job name must be the plugin id or one of its declared `resources`. Reserved core names are refused by `module.IsReservedPluginName`. The full name must also match a manifest entry, exactly or as `<prefix>.*`. Go wrappers (`plugins.SharedDeps`) check the same thing first and report `Spec.Violate`, which counts toward the circuit breaker.

### Audit: queued by the plugin, chained by the core (P7)

The chain uses HMAC with `WEBKIT_KEYS_AUDIT_HMAC` (SECREV-M5). That key must never be in the database, and since P7 it
is used only inside the core audit service. Before P7 the plugin transaction locked the chain head
(`core_api.audit_chain_head`) until it ended, so a plugin that kept a transaction open (after `SET
idle_in_transaction_session_timeout = 0`) blocked every audit write of the core (review H1).

Now:
1. `audit.Service.InTxPlugin` (inside the plugin's `Deps.Audit` closure) does the core path in Go: actor (the one the
   core authenticated, `actorctx`; never one the plugin put in `ctx` with `module.WithActor`), allowlist redaction then
   the denylist (AUD-04; `AuditEntry.Fields` can only narrow the action's fields), PII digest, and an **entry MAC**
   (HMAC-SHA256 over every field with a key derived from the audit key).
2. `core_api.audit_append` re-checks what raw SQL could fake (name and allowlist, `module` forced, own `scope_module`,
   `occurred_at` within ±5 min, AUD-04 in SQL) and inserts the entry into `core.audit_plugin_pending` in the plugin's
   transaction. No lock on the head. It NOTIFYs `webkit_audit_pending`.
3. The core chains queued entries on **its own pool** (`audit.Service.DrainPlugin`): after each committed plugin
   `Deps.Tx` transaction (read-your-writes), on the notification, and every second. It verifies the entry MAC, locks the
   head, computes the chain hash, appends, publishes `core.audit.recorded` when asked, and deletes the queue row.
4. The queue never blocks on one row (re-review): an entry whose MAC does not verify with the current key or a previous
   one (`WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`, comma-separated, during a key rotation), whose id is already recorded
   (replay, double submit), or whose append fails is **moved to `core.audit_plugin_quarantine`** with the reason
   (`mac`, `duplicate`, `append`), not deleted; counted in `webkit_audit_plugin_quarantined_total{plugin,reason}`
   (`webkit_audit_plugin_forged_total` and the plugin's breaker for `mac`, `webkit_audit_plugin_duplicates_total` for
   duplicates; alerts `WebkitAuditPluginForged`, `WebkitAuditPluginQuarantined`). A transient error (lock, connection)
   leaves the row queued for the next pass.
5. Replays are refused at append time: an id is single-use (`23505` when it is queued, chained or quarantined).
6. Flood guard: a plugin queues at most `plugins.audit_max_pending` entries (default 10000, `54000` beyond); the core
   chains at most 500 entries per transaction and 200 per plugin per batch, so the chain-head lock is held for one
   bounded batch and one plugin cannot delay the others.

Guarantees: one linear chain whose head only the core locks; `VerifyChain` covers plugin rows; a plugin cannot record
another actor, another prefix, or a row the core did not sign. The entry commits or rolls back with the plugin's data;
it reaches `core.audit_events` right after the commit (a crash in between leaves it queued, chained at the next drain).

Residual: `p_forward` of its **own** rows is set in Go (inside the MAC), so raw SQL cannot change it without being
dropped. `webkit_audit_plugin_pending` shows the queue length; it stays near 0.

## DB watchdog and core locks (P7, review H1/H2)

Postgres lets any session `SET statement_timeout = 0` (and the other guards set with `ALTER ROLE`). The core enforces
the ceilings from outside: `plugins.Manager` runs a watchdog (`plugins.watchdog.interval`, default 5s) over
`core.plugin_backends()` and terminates (`core.plugin_terminate`, plugin backends only) a plugin backend that is
- idle in transaction longer than `plugins.max_idle_in_transaction_timeout` (60s);
- running one statement longer than `max(2 × db.statement_timeout, 30s)`;
- blocking a non-plugin (core) session longer than `plugins.max_lock_timeout` (10s);
- holding an advisory lock longer than `plugins.watchdog.advisory_hold` (30s), counted **per plugin role** (a lock
  passed between two connections of the same plugin is one continuous hold; the same for blocking a core session);
- with a transaction open longer than `plugins.watchdog.max_transaction_age` (5m), whatever it does (re-review: a
  `pg_sleep` loop is never idle and never one long statement, but holds `xmin`).

Each termination is logged, counted in `webkit_plugin_watchdog_terminations_total{plugin,reason}` (alert
`WebkitPluginWatchdogTerminations`) and counts toward the plugin's breaker. `plugins.watchdog.enabled: false` turns it
off. Backends running a plugin migration (`core.plugin_migrating`, keyed on pid **and** backend_start, rows of gone
backends removed) are exempt.

Migrations of the core and of modules take a row of `core.locks` (`migrate.<schema>`) instead of goose's advisory
session lock, so a plugin role cannot block them even when a non-superuser migrate role could not revoke
`pg_advisory_lock` from PUBLIC (re-review).

Core critical sections no longer use advisory locks a plugin role could take (`pg_advisory_lock` is EXECUTE-able by
PUBLIC): `:enable`/`:disable`/`:approveCapabilities`, the startup sync, RBAC permission sync, the privacy-notice
publish and the plugin migration run lock a row of `core.locks`, which plugin roles cannot read. With a superuser
migrate role, provisioning also revokes the advisory-lock and large-object functions and `TEMPORARY` on the database
from PUBLIC and grants them back to `webkit_app`, `webkit_privacy` and the migrate role; with a non-superuser migrate
role only `TEMPORARY` is revoked (database owner), the watchdog covers advisory locks, and runbook §2.1c has the
statements for a DBA.

Not enforceable in Postgres, documented: a plugin role can read `pg_settings` (non-secret settings), `pg_roles`
(including `rolconfig`, i.e. the guard values) and the rows of `pg_stat_activity` (other roles' query text is hidden),
and can `LISTEN`/`NOTIFY` on any channel. The core's channels carry no data it trusts: `webkit_plugins` and
`webkit_audit_pending` only trigger a refresh or a drain.

## Data obligations while a plugin is disabled or tripped

The plugin pool stays open while the plugin is gated, and is closed only at shutdown.

| Obligation | Behaviour |
|---|---|
| `PersonalData` (DSAR export) | Calls the plugin provider, which uses its own `Deps.DB`. |
| `Anonymize` | A plugin's provider is **not** run in the core transaction, because its tables belong to its role. `POST /users/{id}:anonymize` queues `privacy.anonymize_plugin` (a core obligation job, never gated) in the same transaction. The job runs the provider in a transaction on the plugin pool and retries until it succeeds, even while the plugin is failed or has no pool. Providers must be idempotent. |
| Retention jobs (`JobHandler.Obligation`) | Claimed while gated (P1). They run with the plugin's Deps. |
| Audit forward | Core-side. It reads `core.audit_events` through the core pool, plugin rows included. |
| Ownership transfer (`OwnershipProvider`, P5) | `POST /users/{id}:disable` with `transfer_to_user_id` counts the plugin's rows (`CountOwned`, plugin pool) and queues `iam.transfer_plugin_ownership` (core obligation job, never gated) in the core transaction. The job runs `Transfer` in a transaction on the plugin pool and retries until it succeeds. Providers must be idempotent. |

Other cross-pool paths (P5):
- **CSV import commit** of a plugin kind: the rows (and their audit entries, queued through `core_api`) are committed in one transaction on the plugin pool and chained right after the commit, then the core records the summary audit and the import status.
- **Batch event subscriptions**: `Deps.Events` of a plugin accepts `SetBatchHandler` only for the plugin's own subscriptions (anything else is a capability violation and is ignored). The dispatcher wraps the handler like a single subscription (recover, `job_workers`, breaker); it runs the plugin's code, so its own pool.

## Egress (`Deps.HTTP`)

- Only `capabilities.egress` host and port pairs are allowed (default port 443; `*.example.com` covers subdomains). The URL is checked before dialing, and every redirect hop is checked again.
- The client resolves DNS itself and dials only the IP it checked (no rebinding window). The socket's `Control` hook re-checks the final address.
- `Deps.HTTP` is a `module.HTTPClient`, not an `*http.Client` (T4): the plugin has no field through which to change the shared transport. `Deps.HTTP.StdClient()` returns a new `*http.Client` over the same guarded transport for libraries that need one (oauth2, SDKs). Replacing the transport of that copy affects only the copy, and pluginlint refuses it.
- The `Host` header must name the URL's host or another allowlisted host (T4).
- Blocked: loopback, RFC1918, CGNAT, unspecified and multicast. They are allowed only for a rule whose host is `localhost`, `*.svc`, `*.svc.cluster.local` or `*.cluster.local`, which counts as an explicit declaration.
- **Never allowed, whatever the rule** (P7, review M4): all of `169.254.0.0/16` (cloud metadata, ECS/EKS Pod Identity 169.254.170.23), `fe80::/10`, `fd00:ec2::/64`, Azure `168.63.129.16`, Alibaba `100.100.100.200`, Oracle `192.0.0.192`, `100.100.100.100`.
- Also never allowed (T4): transition addresses that can carry an IPv4 address inside (NAT64, 6to4, Teredo, SIIT). IPv6 zones (`%eth0`) are dropped before the check. A NAT64 prefix chosen by your own network cannot be recognised: block metadata on the network too.
- The host must also be in the **approved** egress set (P7, review H3).
- No proxy from the environment. Timeout 30 s, response body capped at 10 MiB (`ErrResponseTooLarge`).
- Metrics: `webkit_plugin_egress_denied_total{plugin,reason}`, `webkit_plugin_egress_requests_total{plugin,outcome}`.

## Secrets (`Deps.Secrets`)

`Get("API_KEY")` or `Get("WEBKIT_PLUGIN_<ID>_API_KEY")` returns the variable only when it is listed in `capabilities.secrets`. `_DB_PASSWORD` and `_DB_URL` are never returned.

A plugin id may contain `_`, so the prefix `WEBKIT_PLUGIN_INV_` of plugin `inv` also covers `WEBKIT_PLUGIN_INV_X_*` of plugin `inv_x` (COR-06). A manifest may not declare any name ending in `_DB_PASSWORD` or `_DB_URL`. When both plugins are installed, a secret of `inv` inside `WEBKIT_PLUGIN_INV_X_` stops the start, naming both ids; `Get` refuses to read a variable that belongs to a longer plugin id. `plugins.strict_env_namespace: false` (env `WEBKIT_PLUGINS_STRICT_ENV_NAMESPACE`) only logs the conflict and starts, and reads stay refused.

Names are upper case only (`^WEBKIT_PLUGIN_[A-Z0-9_]+$`): `os.Getenv` ignores case on Windows, so a lower-case spelling could otherwise read another plugin's variable.

Residual risks of this check:

- It knows only the plugins of the current build. When plugin `inv_x` is removed but its variables stay in the deployment (Secret, Helm values), a plugin `inv` may declare and read `WEBKIT_PLUGIN_INV_X_<NAME>` for any name other than `*_DB_PASSWORD`/`*_DB_URL`. Delete the variables of a plugin together with the plugin.
- `SecretReader` only limits what a well-behaved plugin can ask for. Plugins run in the same process as the core and could read the whole environment directly; the boundary that stops that is `webkit-plugin check`, which refuses `os.Getenv`, `os.LookupEnv`, `os.Environ`, `os.ExpandEnv` and file access such as `/proc/self/environ` in plugin code (`tools/webkit-plugin/analyzer/pluginlint`). A plugin that skips the check is trusted with every variable of the process.

## Tests (real Postgres, `go/internal/platform/pluginiso`)

| Test | What it covers |
|---|---|
| `TestP_P2_PluginRoleCannotReachCore` | SELECT/INSERT/UPDATE/DELETE on `core.*` fail. So do the leaky view, undeclared views, DDL, and `SET ROLE` / `RESET ROLE` / `SET SESSION AUTHORIZATION`. |
| `TestP_P2_AuditAppendChecks` | Other prefix, core prefix, undeclared action, forbidden keys, field outside the allowlist, free-form object; `audit_chain_head` gone; a raw-SQL entry with a forged MAC is dropped and reported. Also redaction semantics, the forward outbox, and that `VerifyChain` stays valid. |
| `TestP_P2_EventsAndJobsPrefixChecked` | Prefix and allowlist checks on events and jobs. |
| `TestP_P2_DataAndAuditAtomic` | Commit, handler rollback, and audit refusal rolling back the row. |
| `TestP_P2_ProvisionIdempotentAndIsolated` | Re-provisioning is idempotent and narrows grants, removes an added membership, and refuses reserved resources and short passwords. |
| `TestP_P2_NotifySend` | Capability, prefix, non-user recipient, absolute link, rate limit, and core delivery. |
| `TestP_P2_ObligationsRunOnPluginPoolWhileGated` | DSAR export and anonymize run on the plugin pool, and the job retries when there is no pool. |
| `TestP_P2_EgressBlocked` | Metadata over IPv4 and IPv6, rebinding, undeclared hosts and ports, redirects, private ranges, the response cap, and proxy env vars. |
| `TestP_P2_PasswordAndURL`, `TestP_P2_Secrets` | Password and DSN resolution, and secret reads. |
| `TestP_5_InventoryPluginIsolated` (go/webkit) | The inventory plugin on its own role and pool: CRUD, owner through core_api, audit/events, CSV list/import, DSAR, ownership transfer, disable/enable. |
| `TestP_5_ProvisionNonSuperuserMigrate` | Production roles: CREATEROLE-only migrate role, app role in `webkit_app`, pre-existing plugin role hint. |
| `TestP_5_BatchSubscriptionIsolated` | Batch subscription on the plugin pool, foreign subscription refused, panic → breaker. |
| `TestP_7_ReflectEscape` | The review's PoC: the sealed Deps have no `Core`/`DB`/`HMACKey`; a full reflective walk finds no core pool, service, key or config. |
| `TestP_7_MigrationsRunAsPluginRole` | The C1 PoC (`DO`/`EXECUTE` grants, core inserts, triggers on core, `CREATE ROLE`, `SET ROLE`) fails as the plugin role and is refused statically; `RESET ROLE` stays the plugin role; no `CREATE` left on the schema. |
| `TestP_7_PluginNeverHoldsChainHead`, `TestP_7_WatchdogTerminatesIdleTransaction`, `TestP_7_AdvisoryLocksAreNotAPluginTool` | H1/H2: no head lock in a plugin transaction; the watchdog terminates an idle-in-transaction plugin that lifted its guards; advisory locks are revoked or terminated. |
| `TestP_7_ApprovedCapabilitiesBindTheDatabase`, `TestP_7_PrefixesBelongToOnePlugin`, `TestP_7_PluginCannotForgeActor` | H3 at the database, H4 prefix ownership, actor taken from the core context. |
| `TestP_6_UsersContactNeedsItsOwnCapability` | `users_contact` is refused without its own `core_read` entry, granted with it, revoked when the entry is removed. |
| `TestP_5_EvilPluginBlocked` | The anti-exploit suite of PLATFORM-EXT-PLAN §1.9.7 (docs/guides/plugins.md › Testing). |
| `TestPR05_LifecycleMatrix` | Generated from the catalog: every `core_api` view and function × plugin states active, disabled, tripped, pending_approval (older, narrower approval), failed, missing, no `core.plugins` row, no `core.plugin_grants` row, narrowed manifest, narrowed and revoked approval: `42501` from the missing privilege, `42501` from the function, rows or zero rows, as the catalog flags say; `core.plugin_core_api_allowed` agrees; a second apply changes nothing; plugin B cannot use what only A holds, nor A's names. |
| `TestPR05_G3_OrphanRole`, `TestPR05_RevocationOnOpenConnection` | G3 (orphan plugin role: no row, `42501` from `plugin_caller`); revocation seen by an open connection (see above). |
| `TestPR04_InventoryKeepsItsGrants`, `TestCoreAPICatalogGrantsMatchSQL`, `TestR_1_ExternalProvisioning` | Inventory is still granted its four functions and two views; catalog capability = SQL mapping, an unmapped core_api function is never granted; external mode reconciles and verifies the same rule, and reports a grant by another grantor. |
