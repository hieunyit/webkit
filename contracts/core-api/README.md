# core_api contract catalog

`catalog.yaml` is the single list of what a plugin database role can reach in schema `core_api`: 11 views and
13 functions today (plan v2 §3, PR-03). It describes the migrations; it never generates or runs SQL. Migrations stay
hand-written and reviewed.

| File | What | Edited by |
|---|---|---|
| `catalog.yaml` | every object: kind, columns or signature, capability, grant, guard, risk (L0-L4, plan §3.3), personal data, data obligation, `requires_active`, lifecycle, migrations | hand |
| `catalog.schema.json` | JSON Schema of `catalog.yaml` (IDE, `node --test tools/webkit-plugin/test`) | hand |
| `catalog.go` | package `corecatalog`: `go:embed` of `catalog.yaml`, strict typed loader | hand |
| `compatibility.yaml` | snapshot of the shape of every object, for breaking-change detection | `make core-api-gen` |
| `profiles.yaml` | capability profiles `standard@1`, `internal@1` (PR-06): versioned bundles of `core_read` views and `notify`, max risk L2; `profiles.go` loads and checks them against the catalog | hand (new versions only) |
| `tools/webkit-plugin/capability-catalog.json` | expansion of every profile version (also the freeze record) and the risk of every `core_read` view, for the CLI | `make core-api-gen` |
| `web/packages/webkit-app/src/pages/admin/plugins/coreApiCatalog.gen.ts` | risk and personal data per `core_read` view and per function-checked capability, for the approval UI | `make core-api-gen` |

Derived from the catalog:

- Go: `pluginiso.CoreViews` (provisioning check of `core_read`, external-mode verification), the `GRANT EXECUTE` of
  `pluginiso.Provision` (functions with `grant: capability`, granted per manifest capability; PR-04),
  `module.PluginManifest.Validate` (an unknown `core_read` name is refused when the manifest is parsed).
- Generated (`make core-api-gen`): `compatibility.yaml`, `$defs.coreApiView` in
  `tools/webkit-plugin/plugin.schema.json` (enum of `capabilities.core_read`, so `webkit-plugin check` and IDEs know
  the views), the table between the `core-api-catalog` markers in `docs/en/guides/plugin-isolation.md` and `docs/vi/guides/plugin-isolation.md`.

## Checks

- `go test ./contracts/core-api` (part of `go test ./...`, so of the CI job `test-go`; alone: `make core-api-check`):
  the catalog parses, every migration it names exists and mentions the object, the generated files are not stale, the
  catalog is compatible with the committed `compatibility.yaml`.
- `TestCoreAPICatalogMatchesDatabase` (`go/internal/platform/pluginiso`, needs `WEBKIT_TEST_DB`): after all core
  migrations, schema `core_api` holds exactly the catalog's objects, with the same columns and signatures;
  every view is `security_barrier`, not readable by PUBLIC and gates rows with `core.plugin_may_read('<its id>')`;
  every function is `SECURITY DEFINER` with `search_path = pg_catalog, pg_temp`, not executable by PUBLIC and resolves
  its caller with `core.plugin_caller()`. `TestCoreAPICatalogObligationsMatchPluginMayRead` checks the
  `obligation` / `requires_active` flags against the behaviour of `core.plugin_may_read` for every plugin state.
- `node --test tools/webkit-plugin/test/*.test.mjs`: the schema enum equals the catalog views, the catalog is valid
  against `catalog.schema.json`, an unknown `core_read` is refused.
- `make core-api-compat BASE=origin/master`: the catalog against the snapshot of another revision. CI (job `core-api-compat`, pull requests only) runs it with `BASE=$(git merge-base HEAD origin/<base branch>)` and fails on a breaking change; an intended break needs the deprecate-and-replace route above.
- `personal_data` values are a closed set (`name`, `email`, `membership`) with no duplicates, enforced by `catalog.schema.json` and by the Go loader (`corecatalog.PersonalDataKinds`); adding a value means changing both (a test compares them).

## Changing the contract

1. Write the migration.
2. Add or edit the entry in `catalog.yaml`, then `make core-api-gen` and commit the regenerated files.
3. Compatibility (plan §10): adding an object is compatible. Removing an object that is not `deprecated`, changing its
   kind or version, or changing or widening its columns / signature is breaking: `make core-api-gen` refuses to record
   it unless `WEBKIT_CORE_API_ALLOW_BREAKING=1`. Prefer a new object (`users_public_v2`) and deprecate the old one
   (`lifecycle: {status: deprecated, replacement: users_public_v2}`). There is no `revoked` status: withdrawing a
   capability from a plugin is an approval matter, not a catalog state.

Field notes: `grant: capability` (PR-04): `EXECUTE` only for a plugin role whose manifest and approval give the
   function's `capability` a non-empty value (`audit_actions`, `events_publish`, `jobs`, `notify`, `human_tx`, `machine_tx`, the list
`corecatalog.FunctionCapabilities`), or `core_read:<view>` for a read function (PR-07: `EXECUTE` with the approved
view, `guard: core.plugin_may_read`, `returns: table` with `signature.columns` = the view's columns; PR-09: `stats_audit_range` / `stats_logins_range`, granted with the view they
replace); the migrations `202612261000_core_api_grants.sql`, `202612271000_core_api_directory.sql` and
`202612271100_core_api_reporting_range.sql` mapped them by name; since PR-15E
(`202612281400_core_api_function_signatures.sql`) `core.core_api_function_grants` declares each one by its full
signature (`SQLSignature`: schema, name, argument types) and grants follow the `pg_proc` row it resolves to, and
`TestCoreAPICatalogGrantsMatchSQL` checks both agree signature by signature. A function the SQL does not declare (a
new name, or an overload of a declared name) is never granted; an overload also fails the migrate job's verification. `grant: all_plugins` (PR-03 snapshot: every plugin role) is no longer accepted; moving from
it to `capability` is recorded as a compatible tightening, moving back is refused by `Compatible`. Views keep
`grant: core_read`: `SELECT` per the manifest, rows per the approval and state (`core.plugin_may_read`).
`personal_data` lists what a row reveals about people; `users_contact` (e-mail) is the only L3 object.
