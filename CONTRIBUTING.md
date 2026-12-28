# Contributing to webkit

**English** · [Tiếng Việt](CONTRIBUTING.vi.md)

This repository is released under the [MIT](LICENSE) license, and your contributions are released under the same license. Report security vulnerabilities as described in [SECURITY.md](SECURITY.md); do not open an issue for them.

## Setup

You need Docker, Node.js ^22.22.2, ^24.15.0 or ≥ 26 (CI uses 26) and `make`. The Go commands run in the `golang:1.27` image, so you do not have to install Go.
Exact versions: [docs/en/COMPATIBILITY.md](docs/en/COMPATIBILITY.md). Setting up a development environment: [README](README.md#quick-start).

Read [the hard rules people trip over](docs/ai/RULES.md#luật-cứng-hay-vấp) (Vietnamese) before you change anything; they apply to people and coding agents alike.
[docs/ai/INDEX.md](docs/ai/INDEX.md) points to documents by task; coding agents start from [AGENTS.md](AGENTS.md).

## Workflow

1. Branch from `master`. Never push to `master` directly.
2. Change the source first, then run the generators ([commands by scope](docs/ai/TASKS.md)). Do not edit generated code by hand,
   and do not edit an existing migration.
3. Run the checks closest to your change on your machine.
4. Open a pull request into `master`. Every change goes through a PR, and every discussion on it must be resolved before the merge.
5. A change counts as verified only when CI on the PR is green. Checks on your machine do not replace CI.

## Checks on your machine

| Scope | Command (from the repository root) |
|---|---|
| Go: build, lint | `make build`, `make lint` |
| Go: tests that need no database | `make test` |
| Core API (`api/core.openapi.yaml`) | `make gen-api`, `make check-gen-api`, `npm --prefix web run gen:api`, `npm --prefix web run check:api` |
| `core_api` catalog | `make core-api-gen`, `make core-api-check`, `make core-api-compat BASE=origin/master` |
| Web | `cd web && npm ci && npm run verify` |
| Plugins | `make plugin-sync`, `make plugin-preflight`, `make plugin-check` (new plugin features are on hold) |

To run the tests that need a database, create a separate database for them (its name must contain the word `test`; the tests drop the `core` schema in it).
`make` runs containers with `--network host` (the `DOCKER_NET` variable), so `localhost` reaches the Postgres and Redis of the compose file:

```sh
docker compose up -d db redis
docker compose exec -T db createdb -U webkit webkit_test   # once
WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable' \
  WEBKIT_TEST_DB_URL='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable' \
  WEBKIT_TEST_REDIS='redis://localhost:6379/0' \
  make test                          # a subset: add PKG=./go/module/...
```

On Docker Desktop (macOS/Windows), host networking works differently from Linux: add `DOCKER_NET=` to the `make` command and replace
`localhost` in the URLs above with `host.docker.internal`.

Each test run needs its own PostgreSQL cluster: plugin roles are cluster-wide objects, so two runs at the same time on two databases of one cluster can fail with `tuple concurrently updated`.
Do not point `WEBKIT_TEST_DB` at the `webkit` database (your development data). Tests that need a database are skipped when the variable is missing; add `-v`
to see them.

## Pull requests

- One PR solves one problem. Describe why, how you verified it and what you did not verify.
- Keep commit messages short and state the change (English or Vietnamese).
- For a change users can see, add a line in English to `CHANGELOG.md` under `## [Unreleased]`, in `### Added`,
  `### Changed`, `### Fixed`, `### Breaking` or `### Migration notes`.
- When you change `web/packages/**`, add a changeset (`cd web && npm run changeset`, see
  [docs/en/RELEASING.md](docs/en/RELEASING.md#2-npm-packages-with-changesets)).
- When you change the OpenAPI spec, add an `x-changelog` entry.
- Write API error messages in English, with a stable `code`.
- For a design decision or a breaking change, add a new section at the end of [docs/DECISIONS.md](docs/DECISIONS.md) (Vietnamese); do not rewrite
  older sections.
- Do not loosen a scanner or linter to get CI green (allowlists, `|| true`, `continue-on-error`). Ask the reviewer first if you need to.

## Documentation in two languages

The documentation for webkit users is two sets of the same pages: `docs/en/` in English and `docs/vi/` in Vietnamese, with the same paths,
the same order of sections and the same code blocks. README, CONTRIBUTING and SECURITY at the repository root also have a `.vi.md` version.

- When you change a page, change both versions in the same PR. `make docs-check` fails when a page is missing, when the number of headings or code blocks differs,
  when an English page contains Vietnamese sentences, or when a Vietnamese page is not translated.
- English pages link only to `docs/en/`, Vietnamese pages only to `docs/vi/`.
- Internal records (`docs/ai`, `docs/adr`, `docs/architecture`, `docs/plans`, `docs/DECISIONS.md`...) have one language per file.

## CI

Branch protection of `master` requires 13 checks of [ci.yml](.github/workflows/ci.yml) to be green. The list is kept in
[.github/branch-protection.json](.github/branch-protection.json):

- Lint (Go, Web, OpenAPI Spectral, Helm); actionlint
- OpenAPI Breaking Change Check (oasdiff); core_api catalog compatibility
- Rolling upgrade and image rollback
- Go Unit & Integration Tests
- Plugins (webkit-plugin check); Plugins (generated CRUD sample)
- Frontend Tests & Bundle Budget
- API Contract (Schemathesis) & E2E; E2E real; Contract fuzz (schemathesis)
- Security Scan (SEC-16 & SEC-24)

These checks are planned to be gathered into one check, `ci-gate`; until then the list above applies. CI also runs other
jobs on a PR (changeset, image build, DAST). They are not on the required list, but a red job still has to be dealt with.
