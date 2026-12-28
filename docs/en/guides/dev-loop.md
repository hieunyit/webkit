# The daily dev loop

Run commands from the repository root unless there is a `cd`. You need Docker and Node.js. The Go targets in the [Makefile](../../../Makefile) run in Docker; a direct `go ...` command needs Go on the machine (version in [go.mod](../../../go.mod)). First-time setup and the required environment variables are in the [README](../../../README.md#quick-start).

## 1. Start the dependencies

```sh
docker compose up -d db redis mailpit    # Postgres :5432, Redis :6379, Mailpit SMTP :1025, UI http://localhost:8025
```

Name the services: `docker compose up -d` without names also builds the image and runs `migrate` and `webkit` (which takes port 8080).

## 2. Run the server

Set `WEBKIT_DB_URL`, `WEBKIT_REDIS_URL`, `WEBKIT_SMTP_URL` and the `WEBKIT_KEYS_*` keys as in the [README, server step](../../../README.md#3-run-the-demo-server-core--the-pluginsinventory-plugin). Keep the same keys between runs (for example in a `.env` file, which git ignores, then `set -a; . ./.env; set +a`): if they change, encrypted data such as TOTP secrets can no longer be read. `config.strict` defaults to `true`: a misspelled `WEBKIT_*` variable, an unknown key in `webkit.yaml` or a key shorter than 32 bytes stops the app with `invalid config: ...` ([runbook](../runbook.md#20c-configuration-warnings-at-startup)).

```sh
go run ./cmd/server migrate                                  # after a pull or a new migration
go run ./cmd/server create-admin admin@example.test "Admin"  # once, prints the invite link
go run ./cmd/server serve                                    # :8080 (API, /api/docs), ops :9090
go run ./cmd/server routes                                   # /api/v1 routes with their permissions; this also runs migrations
```

After a Go change, stop `serve` and start it again.

## 3. The UI

```sh
cd web
npm ci                                   # first time, or when the lockfile changes
npm run build                            # build the packages and apps/demo
npm run dev -w @hieunyit/webkit-demo     # Vite dev server
npm run storybook                        # look at components on their own
```

The Vite dev server does **not proxy `/api`**, so it is only for looking at the UI. To connect to the real server, set `WEBKIT_APP_BASE_URL=https://localhost:4174` before you run `serve`, then:

```sh
cd web
npm run build                                            # again after every UI change
E2E_API=http://127.0.0.1:8080 node e2e/real/serve.mjs    # HTTPS on one origin, proxies /api: https://localhost:4174
```

## 4. Regenerate code after changing a source

Change the source first, run the generator, and never edit a generated file by hand ([hard rules](../../ai/RULES.md#luật-cứng-hay-vấp)).

| You changed | Regenerate | Check |
|---|---|---|
| `api/core.openapi.yaml` (add an `x-changelog` entry too) | `make gen-api` and `cd web && npm run gen:api` | `make check-gen-api`, `cd web && npm run check:api` |
| A plugin's spec or `plugin.yaml` | `make plugin-sync` | `make plugin-preflight` |
| A SQL query or a migration that sqlc reads | `docker run --rm -v "$PWD":/src -w /src/<directory with sqlc.yaml> sqlc/sqlc:1.27.0 generate` | build and test that package |
| The `core_api` catalog or a profile (`contracts/core-api/`) | `make core-api-gen` | `make core-api-check`, `make core-api-compat BASE=origin/master` |
| A configuration key (`go/platform/config/keys.go`) | `make gen-config-docs` | `make check-gen-config-docs` |
| The public Go API | `make api-surface-update` | read the snapshot diff; a breaking change needs approval |
| The API of `web/packages/*` | `cd web && npm run update:api-surface`, add a changeset | `npm run check:api-surface` |

A released migration must not be edited: create a new file with a timestamp later than the last one.

## 5. Quick tests while you edit

```sh
make test                                          # every Go package; tests that need a DB are skipped
make test PKG=./go/module/...                      # only the package you are editing
npm --prefix web test -- <test file you are editing>
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight <id> --fast
```

Tests that need a database: create a separate database whose name contains `test` (the tests drop schemas in it), never the `webkit` database. `make` runs the container with `--network host` (the `DOCKER_NET` variable), so `localhost` reaches the compose Postgres and Redis.

```sh
docker compose exec -T db createdb -U webkit webkit_test   # once
WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable' \
  WEBKIT_TEST_REDIS='redis://localhost:6379/0' make test PKG=./go/module/...
```

On Docker Desktop (macOS/Windows) add `DOCKER_NET=` and use `host.docker.internal` instead of `localhost`. `-p 1` because the packages share one database. Add `-v` to see skipped tests.

## 6. The full gate before you open a PR

```sh
make build && make lint        # build, vet, gofmt, golangci-lint
make docs-check                # links and anchors in the docs
make check-gen-api
make plugin-check              # when you touch a plugin
(cd web && npm run verify)     # when you touch the web code
```

Also run the Go tests with a database (section 5) on `./...`. Local checks do not replace CI: a change is done only when CI on the PR is green ([CONTRIBUTING](../../../CONTRIBUTING.md)). Commands for each kind of change: [docs/ai/TASKS.md](../../ai/TASKS.md).

## 7. Add a plugin or a module

Choose with the [module or plugin table](module-vs-plugin.md).

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts             # once: dependencies of the plugin CLI
node tools/webkit-plugin/bin/webkit-plugin.mjs new <id> --crud   # generates plugins/<id> and runs sync
make tidy                                                        # Go dependencies
(cd web && npm install)                                          # the new workspace in the lockfile
make plugin-preflight
```

Next steps (declare, migrate, test, ship): [writing a module](module-authoring.md) and [plugins](plugins.md).
