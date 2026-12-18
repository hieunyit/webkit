# Plugin security rules: inventory, severities, exceptions

Every rule that `webkit-plugin check` (CI) and the plugin runtime apply to a plugin, with its severity, what it
protects and the false positives known so far. Plan v2 §6.1 (PR-13). Related: [plugins.md](plugins.md) (CLI, analyzer
list), [plugin-isolation.md](plugin-isolation.md) (runtime), [core-api/directory.md](core-api/directory.md) (SDK).

The lint is not a sandbox: an in-process Go plugin can still do harm a static check does not see. The rules catch
mistakes and the obvious ways out; the database role, the egress transport and the approval are the controls that hold
against a plugin that tries (plan §6.3).

## Severity model

| Severity | Meaning | Who |
|---|---|---|
| **Error** | Fails `check` (CI) or refuses at run time. Data protection: core data, privileges, secrets, egress, process integrity. | isolated plugins (the default) |
| **Warning** | Printed, never fails. Performance and convention hints, and every finding of a `trusted` plugin (R1: it runs on the core role and is CODEOWNERS-reviewed like core code). | everyone |
| **Not blocked** | No rule. Using raw SQL on `core_api` instead of the SDK, not using the CRUD template, a different directory layout. | everyone |

**Exceptions.** Only Warning rules can be silenced, one rule on one line, with a reason, and the silenced finding is
still printed (`suppressed: <file>:<line>: [<rule>] <reason>`, counted in the step note):

```sql
-- webkit:allow perf/offset-pagination admin export, at most 3 pages
SELECT id FROM crm.items ORDER BY id OFFSET $1;
```

```go
for _, id := range ids[:3] {
	//webkit:allow perf/n-plus-one at most three ids
	u, err := deps.Directory.Users.Get(ctx, id)
```

The comment covers its own line and the next one. A `webkit:allow` naming an Error rule, an unknown rule, or no reason
is itself an **Error**, and the finding stays. A `webkit:allow` that silences nothing is a Warning. There is no global
switch: ESLint inline directives stay off (`noInlineConfig`), the analyzer has no "ignore" flag, and the `sql` step
has no exception list. `check --skip <step>` exists for local runs (offline `audit,go`); CI runs every step and the
result line of a skipped step reads `skipped`.

## Inventory

"Before" is the severity for an isolated plugin before PR-13; "After" is the current one. Unchanged rows say so.
Evidence = the test that pins the behaviour.

### `sql` step (`tools/webkit-plugin/lib/check.mjs`: `scanSql`, `lintSql`)

Every `.sql` file of the plugin. Kind: `backend/sqlc/**` = prelude (read by sqlc only), `backend/queries/**` and the
`queries:` paths of `backend/sqlc.yaml` (unless also a `schema:` path) = query, anything else = migration (T4:
`Module.Migrations` may embed from any directory).

| Rule id | Before → After | Protects | False positives / evidence |
|---|---|---|---|
| `sql/forbidden`: `core.*` (except `REFERENCES core.users/groups(id) ON DELETE CASCADE/SET NULL`) | Error, unchanged | direct core access | alias named `core` (`FROM t core`) is refused here and by the migrate guard: rename the alias. `p6.test.mjs` TestP_P3_sql |
| `sql/forbidden`: SET/RESET ROLE, SESSION AUTHORIZATION, RESET ALL, `search_path`, `set_config()`, string-reading settings | Error, unchanged | role change | `t4.test.mjs`, `p7.test.mjs` |
| `sql/forbidden`: GRANT/REVOKE, ALTER DEFAULT PRIVILEGES, CREATE/ALTER ROLE/USER/SCHEMA/EXTENSION/LANGUAGE/EVENT TRIGGER, ALTER SYSTEM, role catalogs | Error, unchanged | privileges | `cli.test.mjs` TestP_P3_sql |
| `sql/forbidden`: DO, EXECUTE, dollar quoting, `U&` strings, `query_to_xml`/`ts_stat`, non-sql/plpgsql LANGUAGE, SECURITY DEFINER, ENVSUB goose annotations | Error, unchanged | SQL hidden from review, injection through dynamic SQL | `t4.test.mjs` TestT_4_sql_bypasses |
| `sql/forbidden`: COPY PROGRAM, `pg_read_file` & co., `dblink`, advisory locks, `pg_notify`, LISTEN/NOTIFY | Error, unchanged | server files, connections, core channels | `cli.test.mjs` |
| `sql/forbidden`: large objects `lo_*` | **Error on any `lo_*` identifier → Error on a `lo_*(…)` call** (like the migrate guard) | server files via large objects | a column `lo_limit` / `lo_price` was refused. `pr13-policy.test.mjs` TestPR13_loColumn (before/after + `lo_import(`, `"lo_export"(`, `pg_catalog.lo_import /**/ (`, `lo_creat` in a function body) |
| `sql/forbidden`: `CREATE SCHEMA core_api` | **Error everywhere → allowed in a sqlc prelude only** | — (a prelude never runs; a migration still may not, and the migrate guard refuses it) | sqlc needs the schema to type `core_api` reads. TestPR13_preludeCoreApi (before/after + `CREATE SCHEMA core`, `GRANT` in the prelude, `core.*` in a prelude view, the same file as a migration) |
| `core-api/in-migration` | **new, Error** | a migration that `server migrate` would refuse (gap G10: check was green, migrate failed) | TestPR13_coreApiCatalogSql, TestPR13_checkSql |
| `core-api/unknown-object` | **new, Error** | a typo / non-contract object (names from `contracts/core-api/catalog.yaml`) | TestPR13_coreApiCatalogSql |
| `core-api/not-declared` | **new, Error** | access beyond the manifest ("quyền vượt manifest"); e.g. `users_contact` (the only e-mail) without `core_read: [users_contact]`. Same rule as `pluginiso.Provision`: `core_read:<view>` for views and the directory functions, a non-empty capability for `publish_event` / `enqueue_job` / `audit_append` / `notify_send` | before, the database refused it at run time only. TestPR13_coreApiCatalogSql: every catalog view **and** function passes when declared and fails when not |
| `perf/users-name-scan` | **new, Warning** | LIKE/ILIKE/regex or ORDER BY on `name` of `core_api.users_public` / `users_directory` (scans every user) → `users_search` / `users_page` | joins are matched by alias; the plugin's own `name` columns are not flagged. TestPR13_hints |
| `perf/offset-pagination` | **new, Warning** | `OFFSET` with a parameter or ≥ 1000 → keyset | TestPR13_hints |
| `policy/suppression` / `policy/unused-suppression` | **new, Error / Warning** | see Exceptions | TestPR13_suppression |

Trusted plugins: every row is a Warning (R1, `r1.test.mjs`). The migrate guard (`go/internal/migrations/guard_plugin.go`)
runs the same construct rules at migrate time; it is not changed by PR-13.

### `analyzer` step (`tools/webkit-plugin/analyzer/pluginlint`)

Severity for an isolated plugin is `pluginlint.Severity` (R1). Nothing in this table changed severity in PR-13.

| Rule | Severity | Protects |
|---|---|---|
| imports `os/exec`, `syscall`, `x/sys/*`, `unsafe`, `plugin`, cgo/`C`, `os/signal`, `reflect`, `database/sql`, `lib/pq`, `pgx/stdlib`, `pgx/v4`, `net/smtp`, `net/rpc*`, `httputil`, `httptest`, `x/net/proxy`, `go/*`, the webkit internal tree, `go/webkit`, `go/platform/config`, `go/testkit`, dangerous modules (procfs, gopsutil, goose, migrate, sqlx, gorm, bun, go-pg, ent dialects, SQL drivers) | Error | processes, memory, own DB connections, core handles |
| `os.Getenv` & the env family | Error | secrets outside `Deps.Secrets` |
| raw network: `net.Dial*`, listeners, DNS lookups, `http.DefaultClient/Get/Post`, constructing or zero-valued `http.Client`/`Transport`/`net.Dialer`/`Resolver`/`tls.Dialer`/`http.Server`, replacing a client's Transport, `oauth2.NewClient`, non-`*http.Client` `oauth2.HTTPClient` | Error | egress allowlist |
| file access outside the temp dir (`os.Open`, `ReadFile`, `http.Dir`, templates, `tls.LoadX509KeyPair` …), reassigning a temp path | Error | host files (`/proc/self/environ`, mounted secrets) |
| `os.Exit`, `log.Fatal*`, `runtime.GOMAXPROCS`, `debug.Set*`, `os.Chdir`, bare `go` statement | Error | the whole process (a panic in a bare goroutine kills the server) |
| `//go:linkname`, non-Go sources, build constraints | Error | code the analyzer never sees |
| `http.ServerContextKey`, `LocalAddrContextKey`, `pagination.KeyFor`, `errors.Register` of a foreign code, `go/platform/db` connection helpers | Error | core server, key material, core error catalog, connections |
| undeclared third-party module | Warning (+ capability report lists new modules; go.mod/go.sum are CODEOWNERS) | dependency review ("Dependency Go mới thông thường") |
| other public webkit packages outside the plugin-safe list, import of another isolated plugin, `runtime/debug`/`pprof`/`trace`, `encoding/gob`, `expvar`, `debug/*`, `http.Handle*`, `SetMaxPageSize`, `errors.SetBaseURL` | Warning | conventions (reviewed, no data path) |
| `perf/n-plus-one`: `Directory.Users.Get`, `Directory.Groups.Get`, `Directory.Memberships.HasMember`, `Deps.Users.Get` inside a `for`/`range` body | **new, Warning** | N+1 → `module.LoadUsers` / `LoadGroups` / `GetMany` / `MembersPage`. `pr13_hints_test.go`, fixture `plugins/hints` |
| `workspace/prefer-deps-workspace`: a direct `os.MkdirTemp` / `os.CreateTemp` in non-test code | **new (PR-16C, A5), Warning** | still allowed (compatibility), never an error; new plugins use `Deps.Workspace` (quota, TTL, cleanup). Silence with `//webkit:allow workspace/prefer-deps-workspace <reason>`. `TestPR16C_WorkspaceHint`, fixture `plugins/wshint` |
| `webkit:allow` naming a non-hint rule, without a reason, or unused | **new, Error / Warning** | see Exceptions. `pr13_hints_test.go` (an allow on `os.Getenv` is an error and the `os.Getenv` finding stays) |

### `go` step

`go vet`, `gosec` (excluded: G104, G115, G304, G404; G201/G202 SQL string building are on: SQL injection), `govulncheck`.
Errors, unchanged.

### `eslint` step (`tools/webkit-plugin/eslint`)

All Error for an isolated plugin, Warning for a trusted one; `webkit-plugin/discouraged` is always a Warning. Unchanged.

| Rule | Protects |
|---|---|
| `boundaries` | imports: only `@hieunyit/webkit-*`, the plugin's own files and its declared packages; no core-internal exports |
| `storage-namespace` | `localStorage`/`sessionStorage` keys under the plugin prefix |
| `no-external-navigation`, `no-beacon-element` | navigation and elements that send data to another origin |
| `no-computed-global`, `no-global-alias`, restricted globals/properties | raw network (`fetch`, XHR, WebSocket, EventSource, WebRTC, beacons), workers, shared storage, cookies, eval/Function |
| restricted syntax | `dangerouslySetInnerHTML`, `innerHTML`, `insertAdjacentHTML`, `.constructor` |
| `discouraged` (Warning) | external links, `createPortal`/`createRoot` (reviewable patterns, `t4.test.mjs` TestT_4_eslint_legitimate) |
| `scanFrontend` (check.mjs) | symlinks, file types no rule reads, CSS from another origin, `package.json` entries outside the sources |

### Other steps

`generated` (manifest schema incl. `core_read` from the catalog, generated files, lock, CODEOWNERS for trusted plugins),
`audit` (npm high+), `licenses` (allowlist): Error, unchanged. `capabilities`: report only.

### Runtime (`go/internal/platform/pluginiso`)

Not lint: these hold whatever the lint says, and PR-13 does not change them.

| Control | File | Behaviour |
|---|---|---|
| Egress | `egress.go` | only approved `capabilities.egress` host:port; DNS resolved and the IP checked at dial (no rebinding); every redirect re-checked (max 5); loopback/private only for `localhost`/`*.svc`/`*.cluster.local` rules; metadata and transition ranges never; 30 s timeout, 10 MiB body; no proxy from the environment |
| Secrets | `secrets.go` | only approved `capabilities.secrets` `WEBKIT_PLUGIN_<ID>_*`; never `_DB_PASSWORD` / `_DB_URL` |
| DB guards | `guards.go` | statement / lock / idle-in-transaction timeouts clamped to core ceilings, set on the role and the pool |
| Routes | `go/module/router.go` | every route needs `Require`, `Authenticated` or `Public`, else the app refuses to start ("route thiếu authorization") |
| Audit | `go/module/write.go` | `Deps.Write` / `Record` commit the audit entry in the write's transaction; `audit_actions` allowlist |

## Plan §6.1 mapping

| Plan check | Plan severity | Where |
|---|---|---|
| Direct `core.*` from an isolated plugin | Error | `sql/forbidden`, DB role, migrate guard |
| Unauthorized DB role change | Error | `sql/forbidden` |
| Secret outside rights | Error | analyzer env rules, `Deps.Secrets` |
| Business route without authorization | Error | router start-up check (runtime) |
| Business mutation without mandatory audit | Error | not linted (see Open) |
| SQL injection through input | Error | dynamic SQL refused (`sql/forbidden`), gosec G201/G202 |
| Rights beyond the approved manifest | Error | `core-api/not-declared` (new), schema `core_read` enum, runtime approval |
| Forbidden internal package import | Error | analyzer imports |
| Ordinary new Go dependency | Warning + review | analyzer "not declared" Warning, capability report |
| Possibly slow JOIN | Warning | not linted (needs EXPLAIN: perf CI, PR-14) |
| Large offset pagination | Warning | `perf/offset-pagination` (new) |
| No batch loader / N+1 risk | Warning | `perf/n-plus-one` (new) |
| Raw SQL on `core_api` instead of the SDK | Not blocked | TestPR13_coreApiCatalogSql |
| No CRUD template / other layout | Not blocked | no rule exists |

## Third-party libraries

- Go: list the module in `plugin.yaml` `dependencies:` (part of the approval hash; the capability report lists every new
  module; go.mod/go.sum are CODEOWNERS-reviewed). A library that opens its own database connections, reads `/proc` or
  runs migrations is refused even when listed (see the analyzer table). Pure libraries (Excel, PDF, CSV, parsing) need
  nothing else; give them temp-dir paths or `io.Reader`s.
- A library that needs an HTTP client: pass `deps.HTTP.StdClient()` (a copy over the guarded transport). Do not set its
  `Transport`. SDKs that take an `option.WithHTTPClient(c)` / `Config.HTTPClient` accept it directly.
- oauth2: `ctx = context.WithValue(ctx, oauth2.HTTPClient, deps.HTTP.StdClient())`, then `cfg.Client(ctx, tok)` /
  `cfg.TokenSource(ctx, tok)`; never `oauth2.NewClient(ctx, nil)` (falls back to `http.DefaultClient`).
- A library that dials itself (raw TCP, SMTP, gRPC, database drivers, its own DNS) cannot be used from an isolated
  plugin: the egress allowlist only covers `Deps.HTTP`. Use the service's HTTP API, `Deps.Notify` for mail, or a
  sidecar ([plugin-sidecars.md](plugin-sidecars.md)).
- Credentials: `capabilities.secrets` + `Deps.Secrets.Get`; never in `plugin.yaml`, code or logs.
- Frontend: npm packages go in the plugin workspace `package.json` (license allowlist, `npm audit`); network only through
  the `@hieunyit/webkit-core` client.

## Designs that need a decision (not implemented)

Both change a trust boundary (new egress / filesystem capability), so PR-13 stopped at the design; integration profiles
are implemented since PR-16A (A4).

### Integration profiles (plan §6.2, implemented in PR-16A, decision A4)

```yaml
# plugin.yaml
capabilities:
  integrations: [company_erp]

# webkit.yaml (operator)
plugins:
  integrations:
    company_erp:
      hosts:
        - host: erp.company.internal   # exact DNS name, no wildcard or IP
          ports: [443]                 # default [443]
      allow_private: true              # default false; needs allowed_cidrs
      allowed_cidrs: [10.20.30.0/24]   # the only private ranges reachable (metadata stays blocked)
      allow_http: false                # default: HTTPS only
      auth:
        type: bearer                   # bearer | basic (+ username) | header (+ header)
        secret_ref: ERP_API_TOKEN      # env variable name; WEBKIT_* refused except WEBKIT_INTEGRATION_*
      timeout: 10s                     # default 30s, max 10m
      max_response_mb: 10              # default 10, max 1024
```

- The plugin calls `deps.Integrations.Client("company_erp")` and sends full URLs to the profile's hosts. The transport
  adds the credential only to a request inside the policy; the plugin never reads the secret (`resp.Request` is its own
  request). `capabilities.integrations` is part of the approval hash (absent when empty: existing hashes unchanged).
- Two approvals: the plugin approval covers the id; the profile's policy is approved separately by a super admin
  (System › Plugin › Integration policies, `POST /integration-policies/{id}:approve`, audit
  `plugin.integration_policy_approved`). A profile never approved is unusable.
- Effective policy = approved ∩ current configuration, read on every request. Widening (new host, hostname, port,
  `allow_private`, wider CIDR, `allow_http`, another `auth` type/secret_ref/header/username, longer timeout, larger
  response cap) is pending until approved, and plugins keep the approved part; narrowing (host or port removed, narrower
  CIDR, private off, auth removed, shorter timeout) and secret rotation behind the same `secret_ref` apply at once.
  While an auth change is pending no credential is sent.
- Transport (the egress transport of `Deps.HTTP`, `pluginiso.NewIntegrationClient`): resolves and checks every IP at
  dial time and again on the socket (DNS rebinding), private addresses only with `allow_private` inside
  `allowed_cidrs`, metadata and special ranges always blocked, every redirect re-checked against the policy (a redirect
  outside it is refused, so the credential never follows), Host-header fronting refused, no proxy, pooled connections
  dropped when the effective policy changes.
- The CLI validates the id format only (profiles are infrastructure-defined).

### Plugin workspace (plan §6.3)

- `capabilities.workspace: {quota_mb: 256, ttl: 1h}` → `Deps.Workspace` = an `*os.Root` on
  `<data>/plugin-workspace/<id>/<random>` (created by the core, mode 0700), with `Create`/`Open`/`Remove` counting bytes
  against the quota and a janitor removing directories older than the TTL and everything at start-up.
- The analyzer would accept `Deps.Workspace` paths the way it accepts `os.MkdirTemp` today (no new host-path rule).
- Not a sandbox (plan §6.3): any in-process plugin can already write under the temp dir; the workspace adds quota,
  cleanup and per-plugin separation. **Decision needed**: whether to keep the temp-dir allowance once the workspace
  exists (tightening that would break plugins that use `os.MkdirTemp` today).

## Open

- Mutations without audit are not linted: a static rule (a `Deps.DB` write outside `Deps.Write`/`Record`) would flag
  every own-table write that is legitimately unaudited; needs a design with the audit owners.
- SQL inside Go strings (`Deps.DB.Query("…")`) is not scanned by `check`; the database role is the control. A lint over
  constant query strings is possible later with the same `lintSql`.
- "Possibly slow JOIN" needs EXPLAIN on a seeded database (PR-14 performance CI), not a static rule.
