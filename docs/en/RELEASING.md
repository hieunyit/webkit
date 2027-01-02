# Releasing webkit

> The Go module is available from the public repository. The image publish job runs after CI passes on a pushed release tag.
> The npm packages and the Helm chart are still on hold by the project owner's decision: `.github/workflows` has no publish workflow.
> Do not run the npm and Helm `publish`/`push` commands below until there is a decision to activate them.

Planned targets:

| Product | Published to | Name |
|---|---|---|
| Go module | Public GitHub repository | `github.com/hieunyit/webkit` (tag `vX.Y.Z`) |
| npm packages | GitHub Packages (`https://npm.pkg.github.com`) | `@hieunyit/webkit-core`, `@hieunyit/webkit-ui`, `@hieunyit/webkit-app`, `@hieunyit/webkit-testkit` |
| Scaffold CLI | GitHub Packages | `@hieunyit/create-webkit-app` (`tools/create-webkit-app`, outside the workspaces) |
| Image | GHCR | `ghcr.io/hieunyit/webkit` |
| Helm chart | GHCR (OCI) | `oci://ghcr.io/hieunyit/charts/webkit` |

Versions and how the products relate: [COMPATIBILITY.md](COMPATIBILITY.md#version-policy).

## 0. Before the first activation

1. **The npm scope matches the owner:** done (2026-12-12). The GitHub owner and the npm scope are both `hieunyit`, the packages are named `@hieunyit/webkit-*`.
2. **Publish metadata in every `web/packages/*/package.json`:** done (2026-12-12). Each package has:
   ```json
   "repository": { "type": "git", "url": "git+https://github.com/hieunyit/webkit.git", "directory": "web/packages/<package>" },
   "publishConfig": { "registry": "https://npm.pkg.github.com", "access": "restricted" },
   "files": ["dist", "!dist/**/*.test.*", "src", "!src/**/*.test.*", "!src/**/*.stories.*", "!src/stories"]
   ```
   Each package also has a `description` and `license: "MIT"` (the `LICENSE` file at the repository root).

   `src` must be in the package:
   - `@hieunyit/webkit-ui` exports `./styles.css` from `src/styles/tokens.css`;
   - the Tailwind setup of a project made with `create-webkit-app` scans `node_modules/@hieunyit/webkit-{ui,app}/src/**`;
   - the source maps in `dist` point back to `src`.

   After `build`, each package runs `postbuild`: `node ../../scripts/prune-dist.mjs` deletes files in `dist` that no longer have a source
   in `src`. Build output of a deleted source therefore does not end up in the package (this used to happen with `webkit-app/dist/pages/admin/groups/etag.*`).
   `dist` as a whole is not deleted before a build, so it is always usable and a parallel build of a dependent package never sees it disappear.
   For a full clean, run `npm run clean -w <package>`.

   Check with:
   ```sh
   cd web && npm run build:libs
   npm pack --dry-run -w @hieunyit/webkit-ui   # same for core/app/testkit
   ```
   Result on 2026-12-12: no `*.test.*`, `stories` or `storybook-static` in the 4 packages:

   | Package | Files |
   |---|---|
   | core | 97 |
   | ui | 117 |
   | app | 363 |
   | testkit | 6 |
3. **A separate publish workflow** (`.github/workflows/release.yml`) that runs only on a pushed `v*` tag or `workflow_dispatch`,
   `needs` every job of `ci.yml`, and has the minimum permissions `contents: write` + `packages: write`.

## 1. Go module

The repository is public, so users (developers, CI of downstream projects) need no `GOPRIVATE` and no token:

```sh
go get github.com/hieunyit/webkit@v1.0.0
```

The module goes through `proxy.golang.org` and `sum.golang.org`: a version that has been fetched is kept forever, and its tag cannot be moved to
another commit. If a version is broken, release a new one (and declare `retract` in `go.mod` if needed).

Releasing: go.mod is at the repository root, so the tag has no directory prefix.

```sh
git tag -a v1.0.0 -m "webkit 1.0.0"
git push origin v1.0.0          # done: tag v1.0.0 is on origin (commit 487f7e9); push the tags of later releases as in section 4
```

Before tagging: `make lint`, `make test` (with a DB), `make check-gen-api`, and update `CHANGELOG.md`, `deploy/helm/webkit/Chart.yaml`
(`appVersion`) and the default `webkitVersion` in `tools/create-webkit-app/index.mjs` if they change.

## 2. npm packages with changesets

Configuration: `web/.changeset/config.json` (`access: restricted`, `baseBranch: master`, a `fixed` group for `@hieunyit/webkit-*`;
private packages such as `@hieunyit/webkit-demo` are not versioned or published). CLI: `@changesets/cli` (a devDependency of `web/`).

During development, every PR that changes an npm package (`web/packages/**`) adds a changeset. CI checks this: the `changesets` job in
`ci.yml` runs `npx changeset status --since=origin/<base branch>`. If the change needs no release, use
`npx changeset add --empty`.

The workflow `.github/workflows/version-packages.yml` ("Version Packages") is **off**:
- it only runs by hand (`workflow_dispatch`), with no push trigger;
- it only opens the `changeset version` PR and publishes nothing (no `changeset publish`, no `packages: write` permission);
- comments in the file explain how to activate it.

Commands:

```sh
cd web
npm run changeset            # choose packages, patch/minor/major, write the description -> web/.changeset/<name>.md
npx changeset status         # see which packages will be bumped
```

`.npmrc` for publishing and for users (never commit a token; put it in `~/.npmrc` or generate it in CI):

```ini
@hieunyit:registry=https://npm.pkg.github.com
//npm.pkg.github.com/:_authToken=${NODE_AUTH_TOKEN}
```

Users need a `read:packages` token; the publishing CI needs `packages: write` (in Actions, `GITHUB_TOKEN` works when
the package is linked to this repository through the `repository` field). `actions/setup-node` with `registry-url: https://npm.pkg.github.com`
and `scope: '@hieunyit'` generates this `.npmrc` for you.

Releasing:

```sh
cd web
npx changeset version        # consumes the changesets, bumps versions, updates each package's CHANGELOG.md and the internal dependencies
npm install                  # updates package-lock.json for the new version
npm run verify
# commit "Version packages", then:
npm run build
npx changeset publish        # NOT ACTIVATED: npm publish of packages not yet in the registry + git tags @hieunyit/webkit-*@X.Y.Z
git push --follow-tags       # NOT ACTIVATED
```

**The first release (1.0.0) does not run `changeset version`.** The four packages are already at `1.0.0`, and until the first tag every changeset must have
an empty frontmatter (no bump): one leftover `patch`/`major` changeset would push the whole group to 1.0.1 or 2.0.0. A PR before the first
tag that changes `web/packages/**` adds an empty changeset (`npx changeset add --empty`) and writes its content there and in the CHANGELOG at the repository
root. `make release-check TAG=v1.0.0` (and the `--tag` gate in CI) fails while a changeset with a bump remains. Empty changesets are deleted by the first
`changeset version`; the 1.0.0 content is in the CHANGELOG at the repository root. To publish 1.0.0: `npm run build`, then
`npx changeset publish`.

A release that publishes the npm packages must set `WEB_PUBLISHED = true` in `tools/create-webkit-app/index.mjs` (and change the test
`R4-OPS-01` in `test.mjs`) in the "Release vX.Y.Z" commit, before `create-webkit-app` is published. Set it only when that release
really publishes to npm: while it is `false`, the scaffold only generates projects with `--webkit-path` or `--allow-unpublished`.

`changesets/action` in a workflow can replace the manual steps: it opens the "Version packages" PR and publishes when that PR is merged.

`@hieunyit/create-webkit-app` is outside the workspaces: bump `version` in `tools/create-webkit-app/package.json` with the
webkit version, then run `npm publish` in that directory (same `.npmrc`).

## 3. Helm chart (OCI)

```sh
helm lint deploy/helm/webkit --strict
helm package deploy/helm/webkit --version 1.0.0 --app-version 1.0.0 -d dist/
echo "$GITHUB_TOKEN" | helm registry login ghcr.io -u <github-user> --password-stdin
helm push dist/webkit-1.0.0.tgz oci://ghcr.io/hieunyit/charts     # NOT ACTIVATED
```

Install from OCI (Helm ≥ 3.8):

```sh
helm upgrade --install webkit oci://ghcr.io/hieunyit/charts/webkit --version 1.0.0 -n <ns> -f values.yaml
```

The chart can be signed with cosign like the image: `cosign sign ghcr.io/hieunyit/charts/webkit@<digest>`.

## 4. Order of a release

Every PR that adds a `### Breaking` section to the CHANGELOG must update [guides/upgrading.md](guides/upgrading.md) in the same PR (before, after, what to do, rollback).

1. Open the release PR: `CHANGELOG.md` turns `[Unreleased]` into `[X.Y.Z] - <date>`. The release-consistency gate
   (`make release-check`, [ADR-release-state](../adr/ADR-release-state.md)) allows exactly the target version to be dated before its
   tag exists; an older version that is dated but has no tag still fails. Check beforehand with `make release-check TAG=vX.Y.Z`.
2. **1.0.0:** do not run `changeset version` (section 2); the versions in `package.json` and `Chart.yaml` are already `1.0.0`, so only
   run `npm run verify`. **Later releases:** `cd web && npx changeset version`, `npm install`, `npm run verify`; edit `Chart.yaml`
   (`version`, `appVersion`) and `webkitVersion` in `tools/create-webkit-app/index.mjs`.
3. Commit "Release vX.Y.Z". When CI on the PR is green, merge with a merge commit. Do not tag before merging: a tag always goes on a commit
   that is already on `master`, because the Go proxy keeps a version forever and a tag cannot be moved. After the merge, run
   `Perf large (pre-release)` on `master` (required, see below) and wait until CI on `master` is green for exactly that merge commit.
4. Tag that merge commit `vX.Y.Z` and push. The `build-image` job checks the tag is on `master`, scans the local image with Trivy and creates the SPDX SBOM. After `ci-gate` succeeds, `publish` checks the build artifacts and pushes a candidate. It signs the image digest and attests the SBOM with keyless Cosign. The job verifies both before publishing the version tag, commit tag and, for stable versions, `latest`.
5. Release workflow (planned, npm and Helm are on hold, see `WEB_PUBLISHED` in section 2): run `changeset publish`, publish `create-webkit-app`, run `helm package` and `helm push`, and
   create the GitHub release with its CHANGELOG section.
6. Check: `go list -m github.com/hieunyit/webkit@vX.Y.Z`, `npm view @hieunyit/webkit-core@X.Y.Z`,
   `helm show chart oci://ghcr.io/hieunyit/charts/webkit --version X.Y.Z`, then generate a project with
   `create-webkit-app` and build it.
7. After the tag, in a PR: set the default `baseline` of `tools/contract/rolling-upgrade.sh` to the new tag, and add the
   tag's newest core migration and migration count to `r10Releases` in `go/internal/platform/pluginiso/schema_upgrade_test.go`.

### Verifying release artifacts

| Evidence | How to verify it |
|---|---|
| Git tag | Check the annotated `vX.Y.Z` tag points to the intended commit on `master`. The release commands create an annotated tag and CI checks its ancestry. |
| Go module | Fetch `github.com/hieunyit/webkit@vX.Y.Z` with Go's default checksum database enabled. The Go tool verifies the module content against `sum.golang.org`. |
| Image | Take the registry digest from the publish job summary. Cosign verifies the keyless signature for the CI workflow identity on the release tag. |
| SBOM | Cosign verifies the SPDX JSON attestation for the same image digest and workflow identity. The publish job checks that its predicate equals the SPDX JSON generated from the scanned image. |

### Large performance check (required before tagging)

The `core_api` read benchmark has three tiers (`tools/core-api-bench`, budgets in `tools/core-api-bench/budgets/`):

| Tier | When | Data | Budget |
|---|---|---|---|
| Smoke | every PR (job `perf-smoke` of `ci.yml`) | Small: 5,000 users, 100,000 audit events | `small.txt`, about 5 times the numbers measured on a dev machine; catches large regressions |
| Nightly | 20:17 UTC every day (`perf-nightly.yml`), or by hand | Standard: 50,000 users, 1 million events | `standard.txt` = the product budget (spec 8.1) |
| Large | before every release (`perf-large.yml`, `workflow_dispatch` only) | Large: 500,000 users, 10 million events, 5 million plugin records | `large.txt` = the product budget |

Before tagging `vX.Y.Z`: Actions, `Perf large (pre-release)`, Run workflow on `master` (or run the same command on the reference machine:
`tools/core-api-bench/run.sh large --check tools/core-api-bench/budgets/large.txt -- -stmt-timeout 120s`). Seeding takes about 70
minutes. Download the artifact `perf-large-<run id>` (`results.json`, `summary.md`, `budgets.txt`, `explain/`) and put the run link in
the release notes. If a budget is exceeded, do not release: fix the query or the index, never raise the budget. GitHub runners are
slower than the reference machine and may not have enough disk for Large (about 15 GB); if the job runs out of disk or narrowly exceeds a budget, run it again on
the reference machine and attach that result. This workflow does not run on tags and publishes nothing.
