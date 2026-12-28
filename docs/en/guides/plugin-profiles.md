# Plugin capability profiles

Sources: `contracts/core-api/profiles.yaml` (the bundles),
`contracts/core-api/catalog.yaml` (risk levels). Code: `go/module/plugin.go` (`ExpandProfile`, `Canonical`,
`ApprovalHash`), `tools/webkit-plugin/lib/profiles.mjs` and `capabilities.mjs`. Related:
[plugins.md](plugins.md), [plugin-isolation.md](plugin-isolation.md).

## The idea

Instead of listing every `core_read` view, a plugin can choose a **versioned profile** and declare the **bundles**
it needs:

```yaml
id: assets
isolation: isolated          # profiles are only for isolated plugins
profile: internal@1          # the version is mandatory
capabilities:
  use: [iam.directory, iam.groups, iam.membership, notify.send]
  core_read: [users_contact] # e-mail (L3): always declared on its own, in no bundle
  jobs: [assets.reindex]     # jobs, storage, datasets, events...: declared as before
```

The framework (Go at startup, the CLI on `sync`/`check`) **expands** `use` into exactly the explicit fields that already exist. After
this step nothing else sees `profile` or `use`: database grants, `plugins.capabilities.json`, the approval hash and the admin's
approval screen only see the expanded set.

You can still leave out `profile`/`use` and declare every field as before. Two ways to write the same set give **the same
snapshot and the same approval hash**.

## Current profiles

A profile grants nothing by itself: it is the vocabulary of `use`. Risk levels come from the catalog.

| Bundle (`use`) | Expands to | Risk | `standard@1` | `internal@1` |
|---|---|---|---|---|
| `iam.directory` | `core_read: [users_public, users_directory]` | L1 | yes | yes |
| `iam.groups` | `core_read: [groups_public]` | L1 | yes | yes |
| `notify.send` | `notify: true` | L2 | yes | yes |
| `iam.membership` | `core_read: [group_members_public, group_member_counts]` | L2 | no | yes |

`internal@2` = `internal@1` unchanged + three core dataset bundles (only in `internal@2`; there is no `standard@2`, because `standard` is for ordinary plugins and these datasets are L2 security/operations figures):

| Bundle (`use`) | Expands to | Risk | Permission of the current user |
|---|---|---|---|
| `reporting.iam` | `datasets_read: [core.users_by_status]` | L2 | `user:manage` |
| `reporting.security` | `datasets_read: [core.logins_daily, core.audit_daily]` | L2 | `audit:read` (`core.audit_daily` is also limited by scope) |
| `reporting.operations` | `datasets_read: [core.jobs, core.plugins]` | L2 | `system:manage` |

A bundle only lets the plugin **ask** for the dataset. Three checks apply to every query: the plugin's approved `datasets_read`, then the permission of the **current user**, then the provider's scope. A plugin can never read what that user may not read (see `TestPluginDatasetsReadNeverExceedsActor`). No bundle grants all five datasets. Every dataset has a `datasets:` entry in `contracts/core-api/catalog.yaml` (risk, permission, scope), kept in line with the provider by `TestCoreDatasetsMatchCatalog`. A hand-written `datasets_read` works as before.

## Logical capabilities (preparing the transition)

`logical_capabilities` in the catalog are names for business needs, separate from SQL object names: `reporting.audit.aggregate`, `reporting.logins.aggregate`, `reporting.users.aggregate`, `reporting.jobs.aggregate`, `reporting.plugins.aggregate`. Each alias declares `maps_to` (the current `stats_*` view, with the read function that goes with it, such as `stats_audit_range`) and a `scope` in words for the approver. Rules:

- An alias **never grants more** than what it maps to (`Catalog.ResolveLogical`); no alias maps to L3+.
- The mapping is recorded in `capability-catalog.json` and frozen like a profile version. Changing `maps_to` needs `WEBKIT_CORE_API_ALLOW_BREAKING=1`. If the new mapping is wider, the effective set changes, the approval hash changes and the plugin must be approved again; if only the implementation changes and the reach is equivalent, update `maps_to` and keep the meaning of `scope`, with no pointless re-approval.
- Not connected to `capabilities.use` (the bundles) yet; there is no `DROP VIEW` yet.
- Roadmap: V2 today keeps the two deprecated views; V2.x adds the aliases (done) and connects them to the manifest; the next V2.x makes the CLI warn and migrate automatically; after at least **two minor releases**, check the real consumers; drop the views in a breaking release once nothing depends on them.

These names are **rejected** (with a message that explains what to do), because there is nothing concrete for them to expand to yet:

| Name | Write instead |
|---|---|
| `iam.contact` | `core_read: [users_contact]` (L3, declared and approved on its own) |
| `storage.files` | `storage: {quota_mb: ..., max_object_mb: ...}` |
| `jobs.background` | `jobs: [<id>.<job>]` |
| `reporting.publish` | `datasets: [<id>.<name>]` |
| `reporting.read` | `reporting.iam`, `reporting.security`, `reporting.operations` (`internal@2`) or `datasets_read: [...]`; no bundle grants all five datasets |
| `events.publish`, `audit.write` | `events_publish`, `audit_actions` with the plugin's own names |
| `reporting.system_stats` | `datasets_read` with core datasets; or declare the `stats_*` views in `core_read` explicitly (these views scan the whole audit history and will be replaced, plan v2 §4.4) |

## Rules

- **Always name the version**: `profile: internal` is rejected, it must be `internal@1`. A released version **never
  changes** (a framework upgrade never silently adds or removes a permission). To change one, add `internal@2`. Two layers
  enforce this: the test `TestCoreAPIProfilesReleasedVersionsUnchanged` has the content of every version written by hand, and `make core-api-gen`
  refuses to overwrite the expansion stored in `tools/webkit-plugin/capability-catalog.json` (unless
  `WEBKIT_CORE_API_ALLOW_BREAKING=1` is set).
- **No sensitive permissions in bundles**: a bundle only holds objects up to risk L2. L3 and above (`users_contact`, e-mail) is always
  declared explicitly and approved on its own.
- **One bundle name, one meaning**: the same bundle name in two profiles must expand identically.
- **The trust level does not change**: profiles only work with `isolation: isolated`. There is no path from a profile to `trusted`
  and no self-approval.
- `use` without `profile`, a bundle outside the chosen profile, or an unknown name: all are errors, never ignored.

## Approval hash and snapshot

- The approval hash (`sha256v2:`) **covers exactly what it did before**: the capability set, `limits`, `tier`,
  `isolation`, `approval_mode`, dependencies, the flags... The only difference is that the capability part is computed on the expanded set. `profile`
  and `use` are not in the hash (they are only a way of writing).
- Hashes of existing plugins do not change: `plugins/inventory` is still `sha256v2:1422d4a9…cba4`.
- Extra normalization, which affects no plugin in this repository: `mcp_tools` is sorted like every other list;
  two `egress` rules with the same host, or two `public_routes` with the same method+path, are ordered by port/reason. A plugin outside this repository
  that declared `mcp_tools` out of order must be approved again once; before this it never matched the git snapshot either.
- `plugins.capabilities.json`: the `capabilities` block is normalized (sorted, duplicates removed, empty lists and `false` flags dropped,
  egress hosts in lower case, default port 443). Other fields stay as written, because Go hashes them as written.
- The CLI computes the approval hash exactly like Go (`approvalHash` in `capabilities.mjs`). The shared fixtures in
  `tools/webkit-plugin/test/fixtures/profiles/` (inventory, profile, explicit, reordered YAML, `mcp_tools`) are checked by both
  `node --test` and `go test ./go/internal/plugins`.

## Permission diff: a permission change or metadata only

`webkit-plugin sync` (when `plugins.capabilities.json` changes) and `webkit-plugin check --base <ref>` print the diff for the
approver, with the catalog risk level of each value:

```
assets: permission change, re-approval needed (approval hash sha256v2:<old>… -> sha256v2:<new>…)
    + core_read: stats_jobs  [L2]
    + core_read: users_contact  [L3; personal data: name, email] !
```

- **Permission change**: the approval hash changes. After the deploy the plugin goes to `pending_approval` (or the deploy approves it, if
  `approval_mode: git` and the snapshot matches).
- **Metadata only**: a change of `version`, `name`, `description`, declaration order or comments, or writing `use` instead of explicit
  fields: the hash stays the same and no approval is needed.

The admin's approval screen uses the same catalog: every `core_read` view and `notify` has a "Risk L2/L3" label and the kind of personal
data (`web/.../plugins/coreApiCatalog.gen.ts`, generated by `make core-api-gen`, never edited by hand).

## Adding or changing a profile

1. Edit `contracts/core-api/profiles.yaml`: add a **new version** (`internal@2`), never edit an old one.
2. `make core-api-gen` (rewrites `capability-catalog.json`, the `profile` enum in `plugin.schema.json`, and the web TS file).
3. Add the new version to `releasedProfiles` in `contracts/core-api/profiles_test.go`.
4. `go test ./contracts/core-api`, `node --test tools/webkit-plugin/test/*.test.mjs`.

## Rollback

A plugin that uses `profile`/`use` can switch to the explicit form (tables above) at any time: the hash does not change, so no
approval is needed. The feature can be removed once no plugin uses `profile`/`use`.
