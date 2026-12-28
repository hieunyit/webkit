# Run webkit for the first time

This page takes you from a checkout to signing in to the demo server (core + the `plugins/inventory` plugin), then to your first plugin and the tests. It is for development machines only; for a real deployment see the [runbook](runbook.md). If something fails, look in [troubleshooting](guides/troubleshooting.md).

You need: Git, Docker (with `docker compose`), Go ≥ 1.26 (CI uses 1.27), Node.js ^22.22.2, ^24.15.0 or ≥ 26, `openssl`, `curl` (versions: [COMPATIBILITY](COMPATIBILITY.md)). The `make` targets run Go in Docker; the `go run` and `go test` commands below need Go on the machine. Run the commands from the repository root, in one shell.

```sh
git clone https://github.com/hieunyit/webkit.git && cd webkit
```

## 1. Infrastructure

```sh
docker compose up -d db redis mailpit
```

You now have Postgres (`localhost:5432`), Redis (`localhost:6379`) and Mailpit (http://localhost:8025).

## 2. Build the UI

```sh
(cd web && npm ci && npm run build)
```

You should see `web/apps/demo/dist/index.html`.

## 3. Configuration through env

```sh
k() { echo "1:$(openssl rand -base64 32)"; }
export WEBKIT_DB_URL='postgres://webkit:webkit@localhost:5432/webkit?sslmode=disable'
export WEBKIT_REDIS_URL='redis://localhost:6379/0'
export WEBKIT_SMTP_URL='smtp://localhost:1025?tls=none'
export WEBKIT_KEYS_PAGE_TOKEN="$(openssl rand -base64 32)"   # a plain secret string, not versioned
export WEBKIT_KEYS_TOTP="$(k)" WEBKIT_KEYS_CSRF="$(k)" WEBKIT_KEYS_SSO_COOKIE="$(k)"
export WEBKIT_APP_BASE_URL='https://localhost:4174'   # the address the browser opens in step 5
```

Keep these keys between runs: if they change, sessions and encrypted data (such as MFA secrets) can no longer be read. The rest of the configuration comes from `webkit.yaml` ([reference](reference/config.md)). The app checks its configuration strictly (`config.strict` defaults to `true`): a misspelled `WEBKIT_*` variable or a page token key shorter than 32 bytes stops `serve` with `invalid config: ...` and the key name (prefixes that are not checked and other exceptions: [reference](reference/config.md)).

## 4. Database, admin account, server

```sh
go run ./cmd/server migrate
go run ./cmd/server create-admin admin@example.test "Admin"
go run ./cmd/server serve
```

You should see `migrations applied`, then an invite link of the form `https://localhost:4174/invite/...` (keep it), then the log lines `listening` on `:8080` and `ops listening` on `:9090`. If a port is busy, change it with `WEBKIT_HTTP_ADDR` and `WEBKIT_SERVER_OPS_ADDR` (for example `export WEBKIT_HTTP_ADDR=':8081'`), and use the new port in the `curl` commands below and in `E2E_API` in step 5.

Check from another shell:

```sh
curl -s http://localhost:9090/readyz    # HTTP 200, "status":"ok" with the result of each check
curl -s http://localhost:8080/healthz   # {"status":"ok"}
```

## 5. Sign in

The session cookie is always `Secure`, so the UI must run over HTTPS on the same origin as the API. In another shell:

```sh
cd web && E2E_API=http://127.0.0.1:8080 node e2e/real/serve.mjs
```

`E2E_API` must point to the API port of step 4 (the port in `WEBKIT_HTTP_ADDR` if you changed it).

Open the invite link from step 4, accept the self-signed certificate warning, set a password and enroll MFA (a TOTP app; the default `webkit.yaml` requires MFA). You land on the home page of the demo app.

## 6. Your first plugin

New business features live in `plugins/<id>/`. Stop the server from step 4 and run:

```sh
npm ci --prefix tools/webkit-plugin --ignore-scripts                 # once
node tools/webkit-plugin/bin/webkit-plugin.mjs new notes --crud
make tidy                                                            # add the plugin's Go dependencies to go.mod
(cd web && npm install)                                              # add the plugin's workspace to the lockfile
make plugin-preflight
```

`new` creates `plugins/notes/` (the `plugin.yaml` manifest, Go backend, migration, OpenAPI, frontend) and updates the generated files: `cmd/server/plugins_gen.go`, `web/apps/demo/src/plugins_gen.ts`, `plugins.capabilities.json`, `plugins.lock`, `web/package.json`. Do not edit these files by hand. Commit them with the plugin.

Build the UI again, then migrate and start the server:

```sh
(cd web && npm run build)
go run ./cmd/server migrate
go run ./cmd/server serve
```

Sign in as a super admin, open **System › Plugins** (`/admin/system?tab=plugins`) and enable `notes`: a new plugin has `default_enabled: false`. If its state is `pending_approval`, approve its capabilities there ([how to approve](guides/plugins.md#isolation-levels-tiers-and-approval)). The **Notes** menu then appears for people who hold `notes:read`; creating, editing and deleting need `notes:write`. The sample plugin grants both permissions to existing roles in `plugins/notes/backend/plugin.go`.

To drop the trial plugin, delete `plugins/notes/`, then run `make plugin-sync` and `(cd web && npm install)`; check `git diff` before you commit.

## 7. Run the tests

Go tests need a database whose name contains `test`, because the [testkit](../../go/testkit/testkit.go) drops and recreates schemas:

```sh
docker compose exec -T db createdb -U webkit webkit_test   # once
export WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_test?sslmode=disable'
export WEBKIT_TEST_REDIS='redis://localhost:6379/0'
go test ./plugins/notes/backend/...                        # tests close to the change
make test                                                  # all of Go
```

Without `WEBKIT_TEST_DB`, tests that need a database are **skipped**, which is not a pass. Set `WEBKIT_TEST_REQUIRE_DB=1` to turn a missing URL into an error.

```sh
(cd web && npm run typecheck && npm test)   # UI types and tests
make docs-check                             # if you changed the docs
```

Before you open a PR, see [the dev loop and its gates](guides/dev-loop.md). CI on the PR has the final say.

## Create your own project

`create-webkit-app` generates a project that uses webkit as a library, without copying framework code. The npm packages are not published yet, so point it at a checkout:

```sh
(cd web && npm run build:libs)
node tools/create-webkit-app/index.mjs my-app --webkit-path . --dir ../my-app
```

Then follow the `README.md` in the generated directory. Options: [create-webkit-app](../../tools/create-webkit-app/README.md).

## Next

- Add routes, permissions and extensions: [writing a module](guides/module-authoring.md), [plugins](guides/plugins.md), [the Inventory example](../../plugins/inventory/README.md).
- UI: [web SDK reference](reference/web/README.md).
- Call the API from outside: [public API](guides/public-api.md).
