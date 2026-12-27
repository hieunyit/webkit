# ADR: Release-state policy

- **Status: Accepted 2026-12-23 by the maintainer.** The owner accepted the plan defaults for ARC-Q2 (option A) and
  ARC-Q3 (docs/improvement/MASTER_PLAN.md section 6). A different answer later needs a new ADR that supersedes this one.
- Date: 2026-12-23. Author: Architecture lane, plan ARC-07. Feeds: ARC-08 (release-consistency gate), scaffold
  (Code Quality), CHANGELOG/README/COMPATIBILITY/RELEASING (Documentation), migration lint (N-12).

## Context

The repository states "1.0.0 released" in several places while no `v*` git tag exists on origin:

- `CHANGELOG.md` has a dated section `## [1.0.0] - 2026-12-12` and a link to `releases/tag/v1.0.0`, which does not exist.
- Helm `Chart.yaml` (`version`/`appVersion`) and the four `web/packages/*/package.json` carry `1.0.0`.
- `tools/create-webkit-app/index.mjs` defaults to a ref/version that resolves to a tag that does not exist.
- `docs/vi/COMPATIBILITY.md` anchors upgrade guidance on "the schema of 1.0", which is not a fixed artifact.
- Migrations have been edited in place (for example `202612290503` gained `IF NOT EXISTS`; see docs/DECISIONS.md
  2026-12-22), which is only safe while no environment has applied them.

There is no machine-readable definition of "released", so each place decides for itself and they drift (finding N-03).
The first tag also freezes the SemVer promise for the public Go API and the shipped migrations, so the line between
"unreleased" and "released" must be explicit.

## Decision

1. **Source of truth.** "Version X is released" if and only if the git tag `vX` exists on origin. No tag means state
   `unreleased`. No separate state file is added (it would be a second source); gates read `git tag -l 'v*'`.
2. **Target version while unreleased (ARC-Q2, default = option A).** Keep `1.0.0` in `Chart.yaml` and the npm packages as
   the *target* version. `CHANGELOG.md` has no dated section for a version without a tag, except the target version in the release PR and on `master` between its merge and the tag (2026-12-26 amendment: the tag goes on the merge commit, so it is on `master`): the `## [1.0.0] - <date>` content
   moves under `## [Unreleased]` (subtitle "targeting 1.0.0"), and the date is dropped. Option B (`1.0.0-rc.N` everywhere
   until tagging) is more honest to Helm/npm tooling but costs four `package.json`, changesets `pre` mode, the Chart and
   tests that read the version; it is not chosen by default. Switching A to B later is a mechanical change.
3. **Scaffold.** `create-webkit-app` never defaults to a tag that does not exist. While unreleased it requires
   `--webkit-path` or `--webkit-ref <commit>` and fails with a clear message otherwise (implemented by Code Quality).
   A git tag does not say the npm packages exist: `WEB_PUBLISHED` in the scaffold stays `false` until the release that
   publishes them, and until then only `--webkit-path` (or `--allow-unpublished`) generates an app.
4. **Migrations (ARC-Q3, default = assume applied).** Until the owner confirms that no environment has run a given
   migration, treat every migration as already applied: **in-place edits are forbidden from now on**; fix forward with a
   new migration. After the first tag, every migration contained in the tag is immutable (checksum) and only new
   migrations are added (linked to the expand-only lint, N-12, owned by another team). If the owner later confirms that
   no environment ran a specific migration, an in-place edit of that one before the first tag may be allowed by a
   DECISIONS entry.
5. **Upgrade baseline.** Until the tag exists, COMPATIBILITY calls the pre-`202612201000_plugins.sql` schema the
   "internal baseline"; once `v1.0.0` exists it becomes "the schema at tag v1.0.0" (Documentation).
6. **Tagging is the owner's decision.** This ADR only sets the minimum conditions: N-01, N-02, ARC-01..04 and ARC-08
   green. Pushing a `v*` tag publishes the image, so it is never automated from this policy.

## Consequences

- Easier: one definition for every doc, chart, package and gate; ARC-08 can fail a PR that claims a release without a tag.
- Easier: the Experimental tier (ADR-api-stability-tiers, ARC-02) is only valid before the first tag, and this ADR
  makes "before the first tag" checkable.
- Harder: CHANGELOG loses its dated 1.0.0 section until the owner tags; readers see `[Unreleased]` only.
- Harder: forbidding in-place migration edits (default of Q3) means a bad unreleased migration needs a corrective
  migration, adding history that a pre-tag squash would otherwise avoid. Reversible if the owner confirms no deployment.
- Risk (resolved on acceptance): while Status was Proposed, dependent tasks (ARC-08, CQ-07, DOCP-02) follow the defaults and may need rework if the
  owner picks option B.
