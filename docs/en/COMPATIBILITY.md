# Compatibility matrix (webkit 1.0.0)

Every value below comes from a file in the repository (the "Source" column). When you change one of those files, update this table in the same commit.
"Tested" is the version CI/dev actually runs; "Supported" is the range we commit to.

## Backend

| Component | Supported | Tested | Source |
|---|---|---|---|
| Go | ≥ 1.26.0 | 1.26.0 (server build in CI), 1.27 (`golang:1.27`, `golang:1.27-alpine`) | `go.mod` (`go 1.26.0`, `toolchain go1.27.5`), `Makefile` (`GO_IMG`), `deploy/Dockerfile`, CI `GO_VERSION` |
| golangci-lint | v2.16.0 | v2.16.0 | `Makefile` (`GOLANGCI_VERSION`), CI |
| PostgreSQL | 16 or later | 16 (`postgres:16`, `postgres:16-alpine`) | `docker-compose.yml`, CI service, `docs/spec.md` ("PostgreSQL 16+") |
| Postgres extensions | `ltree`, `pg_trgm`, `citext` (contrib) | as above | `go/internal/migrations/core/202612010000_init.sql` |
| Driver / migrations | pgx v5.13, goose v3.30 | | `go.mod` |
| Image architecture | `linux/amd64`, static binary (`CGO_ENABLED=0`), runtime `distroless/static-debian12:nonroot` | | `deploy/Dockerfile` |

Postgres notes:
- The first migration (`CREATE EXTENSION IF NOT EXISTS ...`) runs as the migrate role (`WEBKIT_DB_MIGRATE_URL` on Helm), so
  that role needs permission to create extensions, or a DBA creates the three extensions before the first install. Managed databases (RDS, Cloud SQL,
  Azure, CloudNativePG) all ship these three contrib extensions.
- Production requires `sslmode=verify-full` (`app.deploy_env=production`).
- Not tested on Postgres 17/18; CI has no multi-version test matrix yet.

## Frontend (npm workspaces `web/`)

| Component | Supported | Tested | Source |
|---|---|---|---|
| Node.js | `^22.22.2 \|\| ^24.15.0 \|\| >=26.0.0` for the `web/` workspace (the CLIs in `tools/` declare ≥ 20) | 22.22.2 and 24.15.0 (web build and typecheck in CI), 26 (CI, `node:26-alpine`) | `web/package.json` `engines` (follows the `engines` of `jsdom` and `undici` in `web/package-lock.json`), CI `NODE_VERSION`, `deploy/Dockerfile` |
| npm | ≥ 7 (workspaces, `lockfileVersion: 3`) | 10.9.7 with Node 22.22.2, 11.12.1 with Node 24.15.0 (bundled), 11.x (Node 26 CI) | `web/package-lock.json` |
| React / React DOM | `^18.3.0 \|\| ^19.0.0` (peer of every `@hieunyit/webkit-*` package) | 19.3.1 (workspace), 18.3.1 (`apps/demo`) | `web/packages/*/package.json`, `web/package-lock.json` |
| `@tanstack/react-query` | `^5.62.7` | 5.108.7 | `web/packages/webkit-app/package.json`, lockfile |
| `@tanstack/react-router` | `^1.93.2` | 1.171.0 | as above |
| `@tanstack/react-table` | `^8.20.6` | 8.21.3 | `webkit-app`, `webkit-ui` |
| zod | `^4.6.7` | 4.6.7 | `webkit-app`, `webkit-ui` |
| react-hook-form | `^7.54.2` | 7.93.0 | `webkit-app`, `webkit-ui` |
| i18next / react-i18next | `^26.7.2` / `^16.6.6` | 26.7.2 / 16.6.6 | `webkit-core` |
| TypeScript | 5.9.3 (dev, pinned) | 5.9.3 | `web/package.json`, lockfile |
| Vite | 6.4.6 (dev, pinned) | 6.4.6 | as above |
| Tailwind CSS | 3.4.19 (dev, pinned; the application's preset) | 3.4.19 | as above |
| Storybook | 10.6.9 (dev, without addon-essentials: controls/actions are in the core) | 10.6.9 | as above |
| Vitest / Playwright | 4.1.12 / 1.65.1 (dev) | 4.1.12 / 1.65.1 | as above; Playwright docker `mcr.microsoft.com/playwright:v1.65.1-noble` |

The `@hieunyit/webkit-*` packages ship as ESM (`"type": "module"`, `exports` → `dist/`) with `.d.ts` files.

## Browsers

The bundle is built with `target: 'es2022'` (`web/apps/demo/vite.config.ts`, `web/tsconfig.base.json`), without polyfills.

| Browser | Minimum (for ES2022) | Automated tests |
|---|---|---|
| Chrome / Edge | 94+ | Chromium through Playwright 1.65.1 (`npm run test:e2e`, `test:e2e:real`, Storybook axe) |
| Firefox | 93+ | none |
| Safari (macOS/iOS) | 16.4+ | none |

Passkeys (WebAuthn) need a browser with WebAuthn Level 2; without it people can still sign in with a password + TOTP.
Internet Explorer and browsers without ES2022 are not supported.

## Kubernetes / Helm

| Component | Supported | Source |
|---|---|---|
| Kubernetes | ≥ 1.26 | `deploy/helm/webkit/Chart.yaml` (`kubeVersion: ">=1.26.0-0"`) |
| Helm | 3.x (chart `apiVersion: v2`); an OCI registry needs Helm ≥ 3.8 | `Chart.yaml` |
| APIs used | `apps/v1`, `batch/v1` (Job, CronJob), `policy/v1` (PDB), `networking.k8s.io/v1` (Ingress, NetworkPolicy), `v1` | `deploy/helm/webkit/templates/` |
| Optional | `monitoring.coreos.com/v1` (ServiceMonitor, PrometheusRule): needs the Prometheus Operator, enabled with `metrics.serviceMonitor.enabled` and `metrics.prometheusRule.enabled`; the Grafana dashboard with `monitoring.grafanaDashboard.enabled` | `values.yaml` |
| Checked in CI | `helm lint --strict`, `helm template` + kubeconform `-strict` | `.github/workflows/ci.yml` |

Chart `webkit` 1.0.0, `appVersion: "1.0.0"`.

## Version policy

webkit follows [SemVer 2.0](https://semver.org/). "Version X is released" means that the git tag `vX` exists. The first release is 1.0.0 (tag `v1.0.0`); the commitments below apply from that tag. Three things are released:

| Product | Version | Tag / location |
|---|---|---|
| Go module `github.com/hieunyit/webkit` | `vMAJOR.MINOR.PATCH` | git tag `v1.0.0` at the repository root (go.mod is at the root, so there is no directory prefix) |
| npm packages `@hieunyit/webkit-core`, `-ui`, `-app`, `-testkit` | one shared version (`fixed` in `web/.changeset/config.json`) | managed with changesets |
| Helm chart `webkit` | the chart's `version`; `appVersion` = image version | `deploy/helm/webkit/Chart.yaml` |

- Within 1.x, the Go module and the npm packages **share MAJOR.MINOR**: `@hieunyit/webkit-* 1.N.x` works with the server
  `github.com/hieunyit/webkit v1.N.x`. PATCH may differ (a fix on one side only).
- The npm packages always bump together (one fixed group), unchanged packages included, so users have one number to remember.
- The chart may bump PATCH on its own for template-only fixes; it bumps MINOR when it adds values keys; `appVersion` follows the Go version.
- A MAJOR (`v2`) of the Go module changes the import path to `github.com/hieunyit/webkit/v2`, as Go modules require.

### What counts as a breaking change (needs a MAJOR)

- Changing a signature or removing an exported identifier in a public Go package of the Stable and Test-support tiers (table in `docs/en/guides/public-api.md`); the Experimental symbols and packages listed there are excluded (`docs/adr/ADR-api-stability-tiers.md`).
- Adding a method to a Go interface that downstream code implements (`impl:user`). Adding a method to an interface that only the framework implements
  (`impl:framework`) is a MINOR change; the list and the rules are in `docs/adr/ADR-interface-evolution.md`.
- Changing or removing an endpoint, field or error code in `api/core.openapi.yaml`. CI runs oasdiff `breaking` on PRs and fails on a
  breaking change; it is skipped only when the PR has the `api-break-approved` label and a new section in `docs/DECISIONS.md`.
- **Not** breaking: adding a response field or an enum value. REST API clients must ignore unknown fields and tolerate
  unknown enum values (`docs/spec.md`); a client that generates closed enums or rejects unknown fields must relax that itself. CI only warns about these
  changes (`api/oasdiff-severity.txt`).
- Changing or removing an export of `@hieunyit/webkit-*`, changing a component's required props, dropping a React major.
- A migration that is not expand-only (dropping/changing a column or table in schema `core`). A MINOR release has only expand migrations, so that
  an image rollback is safe (`docs/en/runbook.md` section 2).
- Raising the minimum version of Go, Postgres, Node or Kubernetes in the tables above.

### Upgrade and rollback

Steps for each breaking change: [upgrade guide](guides/upgrading.md).

| | Commitment | Tested |
|---|---|---|
| Upgrade | From the schema at tag `v1.0.0` to the current version, in one step, keeping data and plugin approvals | `TestR10_UpgradeFromFirstRelease` (`go/internal/platform/pluginiso/schema_upgrade_test.go`) goes from an older schema, before plugins existed (every migration before `202612201000_plugins.sql`), to the current version, stopping at the schema released as `v1.0.0`; `TestR10_ReleasedSchemasArePrefixes` fails when a migration is added at or below a released version. The CI job `rolling-upgrade` runs the server of the latest tag and then upgrades to the version under test |
| Image rollback | Only when the new version has expand migrations only; the old version's migrate Job runs on the new schema and changes nothing | the same test, last step. CI also checks group reads/writes with the old binary after the migration and on restart ([runbook section 2.0b](runbook.md#20b-upgrades-rollback-and-multiple-replicas)) |
| `goose down` | Not supported on a released database | no |
| Multiple replicas | Concurrent migration, plugin state notifications, a plugin missing on one pod; a workspace on a shared volume shares deletes (one volume per pod) | `go/webkit/replicas_test.go`, `go/internal/platform/workspace/shared_volume_test.go`; details in `docs/en/runbook.md` section 2.0b |

The schema the Go test starts from was never released: tag `v1.0.0` already contains `202612201000_plugins.sql` and the migrations after it. Each released schema is listed in `r10Releases` (newest core migration and count); add the new tag there when it is created.

### Stability of the public API

As described in `docs/en/guides/public-api.md`:
- Within a MAJOR, a public package only **adds** (new names, new fields, new optional interfaces); it does not change signatures or remove anything.
  A removal or change must be marked `// Deprecated:` at least one MINOR earlier and recorded in `docs/DECISIONS.md`.
- The error codes `apierr.Code*` / `Field*` and the problem+json format are an API contract and do not change within a MAJOR.
- `go/internal/...` carries no commitment and can change at any time.
- `go/api/coreapi` is generated from `api/core.openapi.yaml`: every nested object (an object property, an array element that is an object)
  must be a named schema in `components/schemas`, referenced with `$ref`. Adding an optional field to such an object then
  only adds a field to a named Go type and does not change the identity of an anonymous struct. The test
  `TestGeneratedModelsHaveNoAnonymousStructs` (`go/api/coreapi`) rejects anonymous structs in the generated models.
- A new public package must be declared in `go/internal/apisurface/apisurface_test.go`, `docs/en/guides/public-api.md` and
  `docs/DECISIONS.md`.
- For npm: only what each package entry exports (`src/index.ts`, `src/index.tsx` for the testkit) is public; deep imports into `dist/...` carry no commitment.
