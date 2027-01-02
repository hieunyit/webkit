# webkit operations runbook

Reference: spec sections 3.11, 9.4, 9.5. Every command below uses the binary in the image (`/webkit <command>`).

## 1. Components and ports
| Port | Used for | Who can reach it |
|---|---|---|
| 8080 (`http`) | `/api/v1`, SPA, `/healthz`, `/api/docs` | Ingress |
| 9090 (`ops`) | `/metrics`, `/readyz`, `/healthz` | Only Prometheus + kubelet (NetworkPolicy); the Ingress does not route to it |

CLI commands: `serve` (default), `migrate`, `partitions [--drop]`, `create-admin EMAIL [NAME]` (or `--name NAME`), `reset-mfa EMAIL`, `anonymize-copy --confirm-database=DB_NAME [--allow-quarantine-left]`, `maintenance on|off|status`, `audit-verify [--json] [--anchor SEQ:HASH] [--legacy-before SEQ] [--first-seq SEQ] [--accept-gap PREV:NEXT] [--accept-unchained N]` ([checking the audit hash chain](guides/audit-hash-chain.md#checking-the-chain), read-only), `budget [--offline] [--json]` (the connection plan, [section 10.1](#checking-the-connection-budget-before-a-deploy)), `routes`.
Change the ops port with `WEBKIT_SERVER_OPS_ADDR` (`-` = merge it into the main port, for dev only).

**Maintenance mode (`core.maintenance`):** while it is on, every write request returns 503 `is_maintenance: true`, except for a signed-in super admin. Read requests (GET, HEAD, dataset query) are **not** blocked, even for normal users with a session. Only super admins can sign in during maintenance. The middleware lets the sign-in and sign-out steps through so that a super admin without a session can sign in: `POST /auth/sessions`, `POST /auth/sessions/current:verifyMfa|enrollMfa|confirmMfa|webauthnChallenge`, `DELETE /auth/sessions/current`, `POST /auth/sso/{id}/backchannel-logout`. The list matches the exact method and escaped path, case-sensitively. Other spellings (`%xx` encoding, upper case, `//`) are not exempt. After a correct password, a user who is not a super admin gets 503 `is_maintenance`. A wrong password still returns 401 as usual, so the answer does not reveal who is a super admin. A refused user gets no session, and no `login_events`, `last_login_at` or MFA factor is written. The MFA steps apply the same rule. The SSO callback (`GET /auth/sso/{id}/callback`) is also for super admins only: other users go to `/login?error=unavailable`, and no JIT account, session or identity link is created. Every other `/auth` path stays blocked: password reset, invitations, email change, reauthenticate, SSO link confirmation, machine enrollment/renewal.
- Turn it on or off, or show its state, without the API: `webkit maintenance on|off|status`. The command writes to the DB through `WEBKIT_DB_URL`, bumps the settings version and audits `settings.update` (actor system, reason `cli: maintenance on|off (os_user=… host=…)`, which records the OS user and the host). Without audit the command stops and changes nothing. It keeps the maintenance message. Running instances see the change within 5 seconds (the settings cache TTL). The command exits non-zero on a wrong argument, when the DB is unreachable, or when the DB login lacks write privileges.

## 2. Deployment and rollback
1. Argo CD applies the values; the Helm hook `pre-install,pre-upgrade` runs the `migrate` Job (DDL role, `WEBKIT_DB_MIGRATE_URL`). A minor version contains only expanding migrations (spec 7).
2. The Deployment rolls with `maxUnavailable: 0`, at least 2 replicas, PDB `minAvailable: 1`.
3. Rollback: set `image.tag` back to the previous version (`helm rollback` or change the tag); the schema stays. Do not run `goose down` in production. Supported range and limits: section 2.0b.
4. Graceful shutdown: after SIGTERM, `/readyz` returns 503 but the pod keeps serving for `server.shutdown_delay` (Helm `shutdownDelaySeconds`, 5 s) so that the Service and ingress can drop it. Then: wait for requests at most 15 s (cut off after that), workers and plugin pool drain share 15 s (if the workers leave less than 5 s, the plugin pools close together with the main pool instead), then flush counters, close the pool, close tracing (at most 5 s each). `terminationGracePeriodSeconds` (60) must be >= `shutdownDelaySeconds` + 45; the chart checks this.
5. Migrations run without a `statement_timeout`; DDL waits for a lock at most `db.migrate_lock_timeout` (5 s) and then fails, and the Job retries (`backoffLimit` 3). The only limit is `migrate.activeDeadlineSeconds` (1800). For a version with a long migration, also raise `helm upgrade --timeout` (5 minutes by default). A Job killed during `CREATE INDEX CONCURRENTLY` leaves an INVALID index: run `DROP INDEX CONCURRENTLY` and start again.
6. `/tmp` of the app pod holds upload spool files; above `sizeLimit` the kubelet **evicts the pod**. The chart computes it from the configuration (MiB):
   - `storage.backend: db`: `16 + tmp.concurrentUploads × (upload_max_mb + 1)`. Default 16 + 16 × 11 = 192.
   - `storage.backend: s3`: adds `tmp.concurrentUploads × (upload_max_mb + 1)` (each upload's second spool file) and `jobs.concurrency × storage.max_object_mb` (jobs that write objects). Default 768.
   - `tmp.concurrentUploads` is the number of simultaneous uploads on **one** pod (16). The app does not enforce it: raise it for higher load, or set `tmp.sizeLimit` directly.

### 2.0b Upgrades, rollback and multiple replicas
What follows is checked by tests that run in CI (the test is named next to each point); anything not tested is marked as such.

**Upgrade.** The committed path is from the schema at tag `v1.0.0` to the current version. The upgrade test (`go/internal/platform/pluginiso/schema_upgrade_test.go`) starts from a schema older than that tag, without plugins (every migration before `202612201000_plugins.sql`; never released): it builds that schema, writes users, groups, members and system configuration, then adds plugins in three approval situations (full, partial, pending), upgrades to the current version and checks: the data, the `core.plugins` rows (approval, state, hash), `core.plugin_grants` and the plugin roles' privileges on `core_api` are unchanged; a second run changes nothing. Plugin approvals are not lost in an upgrade. Not tested: production-sized data, and the plugins' own schemas (plugin migrations run with the plugin role and are covered by the `pluginiso` tests).

**Supported rollback.** Only an **image** rollback (`helm rollback`, or setting `image.tag` back), when the new version has only expanding migrations (`docs/en/COMPATIBILITY.md`, "What counts as a breaking change"). The schema stays at the new version. The `migrate` Job of the old version (the `pre-upgrade` hook of `helm rollback`) sees that the database is ahead of it and does nothing: no error, no change to data, approvals or privileges (upgrade test, last step).

**Returning to v1.0.0 with experimental `machine_tx`.** Migration `202612291601` keeps the old columns, but enrollment on the new version for a previously unused runner ID omits the service account and owner required by v1.0.0. An image rollback leaves that data in place. The table gives rehearsal expectations for valid, authorized credentials on an active plugin. The rolling-upgrade script checks both rows and runs a second pass in a separate test database with the fixture's own enrollment switch off. That switch belongs to the test fixture: it does not check how your application pauses enrollment.

| Enrollment | Before migration | Mixed versions after migration | Only v1.0.0 after rollback |
|---|---|---|---|
| On v1.0.0 with valid legacy bindings | Old accepts | Both accept | Old accepts |
| Fresh ID on the new version, isolated test only | Absent | New accepts, old rejects | Old rejects |

1. **Before migration**, the plugin owner pauses all enrollment and re-enrollment paths that call `Machines.CreateEnrollmentInTx` on every replica, including background tasks. Use application controls, drain in-flight transactions and keep revocation available. Disabling the plugin or withdrawing its grant can revoke credentials. Stop the rollout if you cannot control issuance.
2. **During the rollback window**, the operator compares runner IDs per plugin against the pre-migration baseline and reviews successful enrollment records, including re-enrollment. Repeat before moving traffic or rolling back. Counts alone are insufficient. Keep tokens out of the record. If any enrollment succeeded or evidence is incomplete, do not return to the tag. Keep runner traffic on a compatible version and roll forward with a fix.
3. **At the decision point**, if rolling back, keep enrollment paused until existing runners work across the old fleet and the old enrollment path has been verified against the new schema in isolation. If continuing, remove all old pods and close the v1.0.0 rollback window. The release lead and plugin owner jointly authorize reopening after recording the versions, checks and decision.

**Checking the old binary on the new schema.** Run `tools/contract/rolling-upgrade.sh` from the repo root with full Git history, the Go version in go.mod, Docker, Bash, jq, curl, OpenSSL and the two free ports 18081 and 18082. The CI job `rolling-upgrade` uses the same command.

The baseline is the latest release tag, currently `v1.1.0`; when a new tag is created, change `baseline` to it. `ROLLING_BASELINE` overrides it temporarily. The script compares the latest core migration of the baseline with that of the source tree: the old `migrate` must reach the baseline's version, the new `migrate` must reach the source tree's version, and a rollback must not change the schema. When there is no new core migration, both pods run on the baseline's schema. When you change the baseline, make sure `tools/contract/testdata/rolling-server` (the core, inventory and a fixture plugin with one machine route and one job) compiles on it: the script copies this directory into the old source tree.

The script creates a temporary PostgreSQL 16 and Redis 7.2, separates the migrate and app roles with `deploy/db-roles.sql`, runs both servers with direct TLS and a machine CA, and checks:

- Groups: each version can read groups created by the other.
- Machine requests with a credential issued before migration (mTLS and a runner token): the old version before and after the migration, the new version, and the old version after the rollback.
- Jobs: when the old pod is killed midway, the new pod takes over the lease; another pod does not steal a live lease; 40 jobs with two pods each run exactly once.
- `Idempotency-Key` on a route that returns a secret (creating a service account token): a key first used on the new pod never creates a second token, whichever pod gets the retry. A key first used on the old pod (the baseline has no `NoReplayStore`) can run again and create a new token on a retry, but never returns the first token again.
- Image rollback: only the old server is started again on the new schema.

The result applies only to this pair of versions and these flows. Traffic during DDL, other APIs and the plugins' own data are not tested.

**Expand-only lint.** `go test ./go/internal/migrations` refuses the Up part of a new `core` migration when it: drops a table, schema, column or constraint; renames; changes a column type; uses `SET NOT NULL` without a backfill; uses `ADD COLUMN NOT NULL` without a `DEFAULT`; `TRUNCATE`s; `DELETE`s without a `WHERE`; or `DROP`s a function or view of `core_api`. The files in `expand_baseline.txt` are exempt, and nothing can be added to that list. For a deliberate exception, the first line of the file is `-- expand-exception: <reason>`; it needs the repo owner's approval (CODEOWNERS), and a version with such a migration cannot be rolled back by image. The lint does not see new constraints or unique indexes that the old binary could violate: check those yourself.

**Not supported.**
- `goose down` (or the `-- +goose Down` part of a file) on a released database: Down parts are for dev only; they are not tested, carry no commitment, and webkit does not write new Down parts for released migrations. To return to an earlier state, restore from a backup or PITR (section 8).
- An image rollback across a version with a migration that does **not** only expand (drops/changes tables or columns in `core`): restore data instead. A MINOR version may not contain such a migration.
- Other pairs of versions need their own check. The migrations from 1.0 until now only add tables, columns, functions and views and change indexes (some are dropped, for example `users_name_last_idx` in `202612281300`: the old version still works, but its directory queries are slower), and `202612251200_reports_core` copies dashboards into the core: dashboards edited after the upgrade do not flow back to the old `reports` plugin (section 2.1d). Read the list of migrations between two versions before you roll back.

**Several replicas on one database** (every point below has a test, in `go/webkit/replicas_test.go` and `go/internal/platform/workspace/shared_volume_test.go`):
- *Concurrent migrations*: two migrators (a Job and a pod with `migrate.on_start`, or a retried Job) take the same row lock in `core.locks`; only one runs, the other waits and then finds everything applied. A bug fixed here: the waiting migrator held a statement with a snapshot, while the `CREATE INDEX CONCURRENTLY` of the migrator with the lock waits for every old snapshot to end, so both hung until the Job deadline (Postgres sees no cycle because these are two sessions). The waiter now tries the lock in short attempts (`lock_timeout` 200 ms) and holds no old snapshot.
- *Plugin state between pods*: a state change on one pod reaches the others through `LISTEN webkit_plugins` (not the 30 s TTL; the test sets the TTL to one hour). Concurrent startups write and audit an approval only once.
- *A plugin missing on one pod* (a rolling update, or a rollback to a version without the plugin): the pod without the plugin marks its `core.plugins` row `missing` for the whole cluster, keeping the row and the approval. Pods that have the plugin still treat it as running (the state comes from each pod's own check at startup); the pod without it reports `missing`. When a pod of the new version restarts, the row returns to `active`. Note: while the row is `missing`, the DB function `core.plugin_may_read` (defined in `202612281000`) allows only the directory views for a row that is not `active`, so a plugin that reads statistics views through `core_api` is refused by the DB until a pod of the new version restarts. This ends with the rolling update; after a rollback to a version without the plugin, the row stays `missing` until you upgrade again.
- *Jobs and events that a pod has not registered* (a rolling update that adds a job type or subscription, a plugin missing on one pod, an image rollback): a pod that gets a job or delivery for which its build has no handler returns it to the queue (a bounce) without using up an attempt. The work is due again after 30 s, and the interval grows the longer it bounces (at most 5 minutes, with jitter), so that a pod with the handler picks it up in a later poll. FIFO order between pods is not kept for bounced work. Each bounce returns the claimed row together with at most 500 other due rows of the same job name (or subscription) in one transaction, and a bounced row sends no `webkit_jobs`/`webkit_events` wake-up (it is not due for 30 s), so a large backlog costs only a few transactions and does not wake idle workers. The bouncing pod logs the warning `queued jobs left for another replica` (keys `job`, `count`) or `event deliveries left for another replica` (keys `subscription`, `count`), at most once every 10 minutes per name. Every bounce updates the job row, so its `ETag` changes: `:cancel` with `If-Match` on a bouncing job may get `etag_mismatch`; `GET` it again and retry. The column `unregistered_since` records the first bounce and is cleared when a pod starts the work. Work that keeps bouncing for longer than `jobs.unregistered_fail_after` (24h by default, 1h at least) without any pod running it (a job type dropped in a later version, a subscription of a removed plugin that still has a row in `core.event_subscriptions`, a misspelled name in `Enqueue`, which does not check names) moves to `failed` with the code `unregistered_job` (jobs, log `job failed: no worker registered its handler`) or `unregistered_subscription` (deliveries). Exception: work of a plugin that still has a row in `core.plugins` (installed, only disabled or missing on some pods; jobs by the column `module`, deliveries by the part of the subscription name before the first dot) keeps bouncing and does not fail. Until then it raises `webkit_job_queue_oldest_seconds`. Raise the value beforehand for a rolling update or rollback that lasts longer. To clean up earlier: cancel the job through the API. For stuck deliveries of a plugin that is removed for good, run `UPDATE core.event_deliveries SET status='failed', last_error='unregistered_subscription' WHERE subscription='<name>' AND status='pending';` and then `DELETE FROM core.event_subscriptions WHERE subscription='<name>';` so that new events create no more deliveries. Retention deletes an event once it has no `pending`/`running` delivery. Test: `go/internal/core/jobs/unknown_work_test.go`.
- *Workspace on a shared volume*: `plugins.workspace.dir` is in each pod's `/tmp` by default, so nothing is shared. If you mount one shared (RWX) volume into several pods with the same `plugins.workspace.deployment`, the pods accept each other's marker file and **share the plugin directories**: a cleanup or deletion by one pod (the plugin is disabled there, or its build lacks the plugin) removes files another pod is using. Recommendation: **one volume per pod** (emptyDir, or a PVC per StatefulSet pod). The quota is per pod, not for the whole volume.

### 2.0 First install
1. Create an empty database `webkit`, then create two low-privilege logins with `deploy/db-roles.sql` (run once as superuser). `WEBKIT_DB_MIGRATE_URL` uses `webkit_migrate` (DDL), `WEBKIT_DB_URL` uses `webkit_login` (reads and writes data only; it cannot change or delete audit). The script also lets `webkit_login` switch to the role `webkit_privacy` (without inheriting its privileges) to run the audit anonymization job when `WEBKIT_DB_PRIVACY_URL` is not set; on a database installed with an older script, a DBA runs `GRANT webkit_privacy TO webkit_login WITH INHERIT FALSE, SET TRUE;`. Do not run the app as a superuser.
2. Production requires `sslmode=verify-full`. When Postgres uses its own CA (CloudNativePG: Secret `<cluster>-ca`, key `ca.crt`; RDS: the AWS bundle), mount the CA with `extraVolumes`/`extraVolumeMounts` and add `&sslrootcert=/etc/webkit-db-ca/ca.crt` to both URLs (sample in `values.yaml`). The CA Secret must exist before `helm install`, because the migrate Job is a hook.
3. Redis is required: set `WEBKIT_REDIS_URL` (`rediss://`) in `webkit-secrets` and point `networkPolicy.egress.redis` at the right server (docs/en/guides/redis.md).
4. Create `webkit-secrets` and `webkit-migrate-secrets`, run `helm install ... --wait`, then create an administrator: `kubectl exec deploy/<release> -- /webkit create-admin EMAIL`.

### 2.0c Configuration warnings at startup
`config.strict` defaults to `true`: the app refuses to start with `invalid config: ...` when the configuration has something it would ignore: an unknown key in `webkit.yaml` or an unknown `WEBKIT_*` variable (usually a typo, see the `did you mean` hint), a value of the wrong type, a key that has no effect, or a page token key that is too short (section 2.2). The error lists every key with its `webkit.yaml` line or env name, marks it `(config.strict)`, and does not print values. Put project-specific keys under `modules.<name>` so that they are not treated as unknown; if it is still noisy, set `config.warn_unknown: false` (unknown keys are then not checked, not even in strict mode).

A temporary way back during a transition: `config.strict: false` (env `WEBKIT_CONFIG_STRICT=false`) only logs `WARN` lines that start with `config <key>:`, and the app starts (except with a short page token key in production, section 2.2). Use it to deploy while you fix the configuration, then remove it; after each deploy with `false`, go through these lines.

The line `config audit.tamper_evidence: ...` is a reminder: production runs without the audit hash chain because nobody has chosen yet. `config.strict` never turns it into an error. How to choose: [the audit hash chain](guides/audit-hash-chain.md).

### 2.1 Upgrading to a version with a separate migrate Secret
1. Before `helm upgrade`, create the Secret `webkit-migrate-secrets` (rename with `secrets.migrateSecret`) with only the key `WEBKIT_DB_MIGRATE_URL` (the DDL role's URL): `kubectl -n <ns> create secret generic webkit-migrate-secrets --from-literal=WEBKIT_DB_MIGRATE_URL='postgres://...'`. Without this Secret the migrate Job cannot run.
2. Run `helm upgrade`. Only the migrate Job and the partitions CronJob mount this Secret; app pods do not use `envFrom` and do not see the migrate URL.
3. After the rollout, delete the key `WEBKIT_DB_MIGRATE_URL` from the old Secret `webkit-secrets`.
4. The job payload encryption key: set `WEBKIT_KEYS_JOB_SEAL` (form `1:<base64 32 bytes>`; add it to `secrets.appKeys` when you use a custom list). Without it, the app derives one with HKDF from `WEBKIT_KEYS_TOTP` with the label `job-seal`: the TOTP key never encrypts job payloads directly, but rotating TOTP also rotates the job key. Email jobs queued before the upgrade (encrypted with TOTP directly) can still be opened.
5. Production requires `WEBKIT_KEYS_PAGE_TOKEN` (the app refuses to start without it).
6. Audit hash chain (with `audit.tamper_evidence: hash_chain`): since migration `202612111300`, every new event in the chain has an `event_hash` that is an HMAC with `WEBKIT_KEYS_AUDIT_HMAC` over the event's columns except `id`; events that joined the chain earlier are still checked with the old SHA-256. Do not replace this key on its own: when you rotate it, keep the old key in `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` ([rotating the key](guides/audit-hash-chain.md#rotating-the-key)). Check the chain with `webkit audit-verify` or the CronJob `auditVerify` ([checking the chain](guides/audit-hash-chain.md#checking-the-chain)). Store the `next_anchor` of every check in the SIEM or an object-lock store and pass it back with `--anchor`, to detect changes to both the end of the chain and the chain head table.
7. SMTP: the password is only in `WEBKIT_SMTP_URL`. When `core.smtp` (host, port or username) differs from this URL, the app sends without authentication and does not use the env password. To change an authenticated SMTP server, change `WEBKIT_SMTP_URL` and leave `core.smtp.host` empty or equal.

### 2.1b Plugins: a login role for each plugin
Every plugin compiled into the image signs in to Postgres with its own role `webkit_plugin_<id>`, has its own pool, and has no privileges on `core.*`. The model is described in docs/en/guides/plugin-isolation.md.
1. **The migrate role needs `CREATEROLE`** and must own the database; **a superuser is not needed** (tested on PG16). Reason: the migrate Job creates and updates roles, sets passwords, grants privileges on `core_api`, and gives the plugin role ownership of objects in the schema `<id>`. For example: `ALTER ROLE webkit_migrate CREATEROLE; ALTER DATABASE webkit OWNER TO webkit_migrate;`. App pods still have no DDL and never create roles. On PG16+, the migrate role becomes a member (INHERIT, SET) of the plugin role, so later migrations can still ALTER the plugin's tables. The reverse does not hold: a plugin role is a member of no role.
   - **The plugin role already exists** (created by a DBA or an older migrate role): on PG16+, `CREATEROLE` can manage only roles for which it has ADMIN OPTION. The migrate Job stops and prints the exact command to run once as superuser: `GRANT webkit_plugin_<id> TO <migrate role> WITH ADMIN OPTION;`.
   - A migrate role that is not a superuser does not reset `SUPERUSER/REPLICATION/BYPASSRLS/CREATEDB` (PG refuses even to remove them); the self-check (item 5) still fails the Job when the plugin role has one of these attributes.
   - While giving objects to the plugin role, the Job temporarily grants `CREATE` on the schema `<id>` and revokes it before the commit (same transaction), so the plugin role never holds this privilege.
2. **Password:** set it in `WEBKIT_PLUGIN_<ID>_DB_PASSWORD`, at least 16 printable ASCII characters. Both the migrate Job and the app pods read this variable.
   - Helm: declare `pluginDB.ids: [inventory, ...]` (the chart default is `[inventory]`, because the reference image `cmd/server` contains the inventory plugin). By default the chart generates the Secret `<release>-plugin-db` with a random password per plugin. Later upgrades do not touch this Secret; it is recreated only when an id is added, keeping the old passwords.
   - To manage it yourself, set `pluginDB.existingSecret`; the Secret must have every key `WEBKIT_PLUGIN_<ID>_DB_PASSWORD`.
   - **Argo CD (and any tool that uses `helm template`): `pluginDB.existingSecret` is required.** There the chart cannot read the cluster and does not know whether a password already exists; the old chart generated a new one on every sync and cut off running pods, and the new chart refuses to render. For a running release, set `pluginDB.existingSecret` to the name of the existing Secret (`<release>-webkit-plugin-db`, see `kubectl get secret -l app.kubernetes.io/component=plugin-db`). For a new install, create the Secret first. Flux (helm-controller) and direct `helm upgrade` do not need this. To preview, use `--dry-run=server`.
   - It can be replaced by a full DSN `WEBKIT_PLUGIN_<ID>_DB_URL` through `extraEnv`. The DSN must sign in as `webkit_plugin_<id>`. In production, `WEBKIT_PLUGIN_<ID>_DB_URL` and `WEBKIT_DB_PRIVACY_URL` must use `sslmode=verify-full`.
   - Dev (`app.deploy_env` is dev, development, local, test or ci): without the variable, the password is derived from the plugin id. It is not a secret and is only for a local DB.
   - Production (also when deploy_env is empty): without the variable, migrate fails. In an app pod the plugin becomes `failed` (deps_failed) while the core keeps running.
3. **Rotating the password:** change the value in the Secret, run the migrate Job again (`helm upgrade`; the Job runs ALTER ROLE ... PASSWORD), then roll out the pods. Old connections live until the pool recreates them (`max_conn_lifetime`).
4. **Connections:** each pod opens at most `min(limits.db_pool, plugins.max_db_pool)` connections per plugin. The role has `CONNECTION LIMIT = db_pool × plugins.max_pods + 2`. Add this to the sizing table (10.1). Metrics: `webkit_plugin_db_pool_{acquired,idle,max}{plugin}` and `webkit_db_pool_*{plugin="<id>"}`. The default plugin pool depends on `tier` (`standard` 4, `light` 2), with the ceiling `plugins.max_db_pool` 8; the plugin role also gets a `statement_timeout`, `lock_timeout` and `idle_in_transaction_session_timeout`, set during migrate.
5. **Isolation check:** every provisioning run checks itself. Migrate fails when a plugin role has a privileged attribute, is a member of another role, or has privileges on `core`. The plugin pool also checks itself when it opens. By hand: `SELECT has_schema_privilege('webkit_plugin_<id>','core','USAGE')` must return `f`.
6. **Removing a plugin:** removing it from the build does not delete its role, schema or data (state `missing`). To delete it for good, after exporting or deleting data as your policy requires, run by hand: `DROP SCHEMA <id> CASCADE; DELETE FROM core.plugin_grants WHERE plugin_id='<id>'; DROP ROLE webkit_plugin_<id>;`.
7. **Data obligations through the plugin pool**: transferring ownership when a user is disabled (`iam.transfer_plugin_ownership`) and anonymization (`privacy.anonymize_plugin`) are obligation jobs that run on the plugin's pool, even when the plugin is disabled or tripped; the job retries while the pool is missing. When such a job stays queued for long, check the plugin's role/password (`deps_failed`).
8. **Plugin migrations run with the plugin role**: the migrate Job creates the role and schema, temporarily grants `CREATE` on the schema `<id>` and write access to the table `goose_db_version`, then **signs in as `webkit_plugin_<id>`** (the password from item 2) to run the migrations, and revokes the grants afterwards. pg_hba must let the plugin role sign in from the migrate Job (as for app pods). A plugin migration is refused when it contains `DO`, `EXECUTE`, `$$`, `SECURITY DEFINER`, `GRANT/REVOKE`, `SET/RESET ROLE`, or a reference to `core.*`.
9. **Plugin secrets** (`Deps.Secrets`): add `WEBKIT_PLUGIN_<ID>_<NAME>` through `extraEnv` or `secrets.appKeys`, and declare the name in `capabilities.secrets`. A plugin cannot read its own `_DB_PASSWORD`/`_DB_URL`.

### 2.1d Upgrading to a version with Reports in the core
Migration `202612251200_reports_core` copies dashboards from `reports.reports` to `core.reports`, removes the plugin `reports` from the list and disables the login of the role `webkit_plugin_reports`. The schema `reports` is kept for a rollback.
- When the migrate role has no ADMIN OPTION on `webkit_plugin_reports` (a role created by a DBA), the migration still completes and logs the warning `cannot disable the login of the retired role`. A DBA then runs as superuser: `ALTER ROLE webkit_plugin_reports NOLOGIN;`
- Delete the schema and role once you are sure there will be no rollback: `DROP SCHEMA reports CASCADE; DROP ROLE webkit_plugin_reports;`

### 2.1c Plugins: default PUBLIC privileges and the watchdog
- The migrate role is a **superuser**: provisioning revokes from PUBLIC the privilege `TEMPORARY` on the database, the advisory lock functions (`pg_advisory_*`, `pg_try_advisory_*`) and large object creation (`lo_create`, `lo_creat`, `lo_from_bytea`), then grants them back to `webkit_app`, `webkit_privacy` and the migrate role. Grant them by hand to other login roles that need them.
- The migrate role is **not a superuser** but owns the database: only `TEMPORARY` can be revoked. To revoke the functions too, a DBA runs once as superuser: `REVOKE EXECUTE ON FUNCTION pg_advisory_lock(bigint), pg_try_advisory_lock(bigint), lo_create(oid), lo_from_bytea(oid, bytea) /* ... the list in pluginiso.publicFuncs */ FROM PUBLIC;` and then `GRANT EXECUTE ... TO webkit_app, <migrate role>;`. Without this, the watchdog still terminates a plugin session that holds an advisory lock longer than `plugins.watchdog.advisory_hold` (30s by default).
- **Watchdog** (`plugins.watchdog.enabled`, on by default; `interval` 5s): each pod calls `core.plugin_backends()` and `pg_terminate_backend` for a session of a `webkit_plugin_*` role that is idle in a transaction longer than `plugins.max_idle_in_transaction_timeout`, runs one statement longer than `max(2 × db.statement_timeout, 30s)`, blocks a core session longer than `plugins.max_lock_timeout`, or holds an advisory lock longer than `plugins.watchdog.advisory_hold`. These two functions belong to the migrate role (a member of every plugin role), and EXECUTE is granted only to `webkit_app`.
- **Plugin audit** is queued in `core.audit_plugin_pending` and then chained by the core (`webkit_audit_plugin_pending` should be near 0). If the queue keeps growing, look for the log `plugin audit entries not chained yet`.
- The audit queue never gets stuck on one row: a row with a wrong MAC, a duplicate id (replay) or a write error is moved to `core.audit_plugin_quarantine` (column `quarantine_reason`) and not deleted. When you rotate the audit key, put the old key in `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (comma separated), so that nothing is quarantined by mistake. For the queue, the old key is only needed until every pod has the new one; to check the chain, keep it as long as you keep events signed with it ([rotating the key](guides/audit-hash-chain.md#rotating-the-key)). Each plugin queues at most `plugins.audit_max_pending` (10000) rows.
- The watchdog also terminates plugin transactions open longer than `plugins.watchdog.max_transaction_age` (5m), and measures the time an advisory lock is held or the core is blocked per plugin **role** (two connections that take turns cannot get around it).
- Core and module migrations lock through rows in `core.locks` (`migrate.<schema>`), not goose's advisory lock, so a plugin cannot block a migration even when the migrate role is not a superuser.
- `plugins.init_timeout` (30s by default): a plugin whose Init takes longer becomes `failed` (`init_failed`), and the core still starts.
- `plugins.approval.dev_auto_approve` (false by default): for dev/test only; when on, the first install of an `isolated` plugin without an entry in `plugins.capabilities.json` is approved from its manifest. Production refuses to start with it on. When it is off, a new plugin without a matching entry stays `pending_approval` until a super admin approves it (System › Plugins).
- **Direct TLS and the machine CA (`machine_tx`, experimental):** `tls.cert_file`, `tls.key_file`, `machine_ca.file` (the CA that verifies client certificates) and `machine_ca.key_file` (the signing key of the CA for runners), env `WEBKIT_TLS_CERT_FILE`, `WEBKIT_TLS_KEY_FILE`, `WEBKIT_MACHINE_CA_FILE`, `WEBKIT_MACHINE_CA_KEY_FILE`; these are file paths only, never key contents. Leave all four empty to keep the HTTP listener as before. If only some are set, or a file cannot be read, the app refuses to start (`config.Validate`) instead of falling back to HTTP. TLS 1.3 is the minimum, and client authentication is optional (`VerifyClientCertIfGiven`). Use the same signing CA on every replica. See `docs/architecture/human-transaction-authorization.md`.

### 2.2 Key rotation
Keys are env values of the form `<version>:<base64 32 bytes>[,...]`; the highest version encrypts/signs, and older versions can still decrypt/verify. This section is about keyring keys; `WEBKIT_KEYS_PAGE_TOKEN` is an exception (step 6). It applies to `WEBKIT_KEYS_TOTP` (TOTP secrets in `core.mfa_factors`, and the derived key for job payloads when `WEBKIT_KEYS_JOB_SEAL` is not set) and `WEBKIT_KEYS_JOB_SEAL` (sealed email job payloads in `core.jobs`).
1. Generate a new key (`openssl rand -base64 32`), add it to the Secret as the next version and KEEP the old one: `1:<old>,2:<new>`. Roll out the pods: new pods encrypt with v2 and can still open v1 data.
2. Do a dry run: `webkit rotate-keys --dry-run` (with the same env as the pods, for example `kubectl exec` or a Job with the same Secret). It prints the number of records per key, for example `totp:v1 found=120 rotated=0`.
3. Run it: `webkit rotate-keys [--batch 500]`. It works in keyset batches, and every UPDATE is conditional on the old value, so it is safe while the app is running; it can be run again (idempotent), and then reports `rotated=0`. `failed>0` means some records cannot be opened with any key in the keyring (check for a missing old key).
4. Check that `rotate-keys --dry-run` finds nothing under the old key any more (except `job_seal:v<old>` of finished jobs waiting for retention).
5. Remove the old key from the Secret and roll out again only after old sessions have expired. Do not remove it before step 4.

   > **Warning, MFA recovery codes:** `rotate-keys` does NOT process recovery codes, and `--dry-run` does not count them. Each code is stored as an HMAC derived from the version of `WEBKIT_KEYS_TOTP` at the time it was created, and the server only tries the versions still in the keyring. Removing an old TOTP version loses the recovery codes (and any TOTP secrets not yet rotated) created with it. This is by design ([DECISIONS: MFA recovery codes are stored as a keyed HMAC](../DECISIONS.md#2026-12-22-review-4-mã-khôi-phục-mfa-lưu-bằng-hmac-có-khoá)). Remove an old version only after users have regenerated their recovery codes, or when you accept that they lose them.

6. `WEBKIT_KEYS_PAGE_TOKEN` is **not** a keyring: its value is a single raw string (no version prefix, no list), used as the secret that signs pagination cursors, after a module name prefix (`module:<value>`, for example `iam:` and `rbac:`; `go/platform/pagination/offset.go`, `go/internal/core/{rbac,iam}/component.go`), for `Deps.Pages` of modules/plugins (`go/module/deps.go`) and, through an HMAC derivation, as the key that signs storage download links (`go/webkit/storage.go`). The value must be at least 32 bytes; create it with `openssl rand -base64 32`. With a shorter one the app refuses to start in every environment (`invalid config: keys.page_token: WEBKIT_KEYS_PAGE_TOKEN is <n> bytes, use at least 32 ...`, which states only the length, never the value), because `config.strict` defaults to `true` (section 2.0c). If you are running with a short key: create a new one, put it in the Secret and deploy, with exactly the consequences below. In production, `WEBKIT_CONFIG_STRICT=false` does not lower this error: you must change the key. Outside production, it temporarily lowers this error (and every other strict error) to a warning. There is no overlap period when you change this value:
   - every `page_token` already issued is refused with `400 invalid_request`; clients must go back to the first page;
   - every download link signed earlier stops being valid;
   - during a rolling rollout, old and new pods cannot verify each other's tokens. Change it in a quiet hour or accept temporary errors.
   - **If you suspect the key has leaked, rotate it NOW and accept temporary errors; do not wait for a quiet hour.** With a leaked key, someone can forge download links to any object in storage (`go/webkit/storage.go`) and forge pagination cursors.

   No data in the DB is affected, so `rotate-keys` is not needed. `WEBKIT_KEYS_CSRF` and `WEBKIT_KEYS_SSO_COOKIE` do follow the keyring form `<version>:<base64>`: just add a new version and roll out; the old key is only used for verification until tokens/cookies expire. `WEBKIT_KEYS_AUDIT_HMAC` does not follow this keyring: rotate it as described in [the audit hash chain](guides/audit-hash-chain.md#rotating-the-key).

### 2.3 Response compression and ingress
The app does not compress API responses (no on-the-fly gzip; the reasons, BREACH, streaming exports and CPU/RSS, are in `docs/adr/ADR-response-compression.md`). The ingress/CDN must do it:
1. Compress static assets only: `text/html`, `text/css`, `application/javascript`, `image/svg+xml`. Do NOT add `application/json` to the `gzip-types` of ingress-nginx (it compresses by MIME type globally and cannot exclude a path without a snippet, which is off by default, CVE-2021-25742); compress the API only in a CDN/proxy with an allow-list by path. Sample for ingress-nginx (the controller's ConfigMap): `use-gzip: "true"`, `gzip-types`, `enable-brotli: "true"`. A commented sample is in `ingress.annotations` in `values.yaml`; it is off by default.
2. Do NOT compress routes that return a one-time secret or a `csrf_token`: `/api/v1/auth/*`, `POST /api/v1/me/api-tokens`, `/api/v1/me/mfa-factors`, `/api/v1/me/recovery-codes:regenerate`, `POST /api/v1/service-accounts/*/tokens`, `POST /api/v1/scim-tokens`. The full list and the command to regenerate it are in the ADR.
3. When the app terminates TLS itself or there is no ingress: the web build creates `.br`/`.gz` variants of `index.html` and `/assets/*` (`web/scripts/precompress.mjs`), and the app picks one by `Accept-Encoding`; without a variant it returns the original file. The API is still not compressed. Every file with variants has a `.sha256`; when a file is edited or replaced after the build, its variants are ignored (the original is returned). A path ending in `.br`/`.gz` returns 404.
4. Caching proxies: compressed assets must have `Vary: Accept-Encoding`.

Verification checklist (replace `<host>` and `<file>`):
```
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip,br' https://<host>/assets/<file>.js | grep -iE 'content-encoding|vary'   # must show content-encoding
# A real GET with a session (HEAD does not represent the real response). Take the session cookie after signing in:
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip,br' -b '<session cookie>' https://<host>/api/v1/auth/sessions/current | grep -i content-encoding   # a route in the list: there must be NO line
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip,br' -b '<session cookie>' https://<host>/api/v1/users | grep -i content-encoding               # ingress-nginx default: none (JSON is not compressed)
```
Not yet run on a real environment (part of the verification step of the compression work).

## 3. SLO
- Default availability 99.5%/month (an error budget of ~3 hours 36 minutes/month); adjust with `metrics.prometheusRule.slo.availability`.
- p95 latency: reading one object <= 100 ms, lists and writes <= 300 ms (spec 9.2).
- Alerts (PrometheusRule): `WebkitSLOErrorBudgetFastBurn` (burning 14.4x over 1 hour and 5 minutes, page now), `WebkitSLOErrorBudgetSlowBurn` (6x over 6 hours), plus 5xx, p95, job backlog, and a spike of failed sign-ins. The three alerts based on the 5xx ratio also need at least `thresholds.error5xxMinCount` (5 by default) failed requests in the window (1 hour for FastBurn, 6 hours for SlowBurn), so that a single error in a quiet period does not page anyone.
- When the error budget is used up: freeze feature releases and accept only fixes.

## 4. Backup and restore
- Targets: RPO <= 15 minutes, RTO <= 4 hours. Backups are encrypted and stored outside the cluster.
- Postgres has `archive_mode=on`, and `archive_command` pushes WAL to an object store outside the cluster (pgBackRest or WAL-G; `archive_timeout=300`).
- Daily base backup (CronJob/Operator): `pgbackrest --stanza=webkit --type=full backup` (or incr).
- Point-in-time recovery (PITR):
  1. Scale the Deployment to 0 (or turn on maintenance: `webkit maintenance on`).
  2. Build a new instance: `pgbackrest --stanza=webkit --type=time "--target=2026-01-01 10:00:00+07" --target-action=promote restore`.
  3. Point `WEBKIT_DB_URL` and `WEBKIT_DB_MIGRATE_URL` at the new instance, run `migrate`, scale up, check `/readyz`.
  4. Check the audit chain and the number of important records; record the actual RPO/RTO.
  5. **Before opening it to users again:** every change after the recovery point is lost, including locked users, revoked tokens, removed permissions and anonymizations. Compare with the audit forwarded outside (`audit.forward`) to redo them, and delete old sessions: `DELETE FROM core.sessions;`.
- Drill records: `docs/en/drills.md`.
- Run a restore drill every quarter in the staging environment and keep the record. A staging copy uses `anonymize-copy` (which refuses to run when `app.deploy_env=production`). How to run it is described next.
- **Anonymizing a staging copy (`anonymize-copy`):**
  1. Run it only on a copy detached from production, with `app.deploy_env` other than production. The DB name is required: `anonymize-copy --confirm-database=<name of the copy>`. The command compares it with `current_database()` before writing anything; with a wrong name or without the flag it stops, exits non-zero and changes nothing.
  2. The command builds the app like `serve` (`Start`, without migrating) to have the modules' anonymization hooks and the plugin pools. As a result, plugin sync writes to `core.plugins`, and the `Init` of modules and plugins runs on real data **before** the anonymization. Do not point SMTP, webhooks or real external services at the environment that runs the command.
  3. The command invalidates passwords (user states stay the same), deletes MFA, recovery codes, one-time links, API/SCIM/machine tokens, human_tx/machine_tx proofs, imports/exports and the job/event/notification queues, then anonymizes emails, names, SSO links and PII in audit. Afterwards, create a staging admin with `create-admin`.
  4. A login without the DELETE privilege on `core.audit_plugin_quarantine` (the role `webkit_app`) makes the command stop and roll back. Run it with the login that owns the DB, or add `--allow-quarantine-left` if you accept leaving those rows (they contain names and emails of the people who acted).
  5. The state is recorded in `core.system_settings`, key `anonymize_copy.state`: `partial` when the core part has committed but a plugin hook failed (the message names the plugin), `complete` when every step is done. **Run it again until the command exits 0** and `SELECT value FROM core.system_settings WHERE key = 'anonymize_copy.state'` returns `complete`; do not open the copy to users before that. Running it again does no harm.
  6. Not deleted, and **to be checked by hand** before you open the copy:
     - Objects in storage outside the DB.
     - Append-only audit columns (hash chain): `audit_events.changes` and `audit_events.reason`. `changes` can contain old and new emails (email changes, user edits) and other before/after values.
     - Reasons typed by admins when locking or disabling: `users.lock_reason`, `users.disable_reason`, `service_accounts.disable_reason`, `anonymization_requests.reason`.
     - Names and contents of saved filters and reports: `saved_filters`, `reports`.
     The test `go/internal/platform/ops` maintains this list (the note `manual-review`). A new sensitive table or column that is not classified fails the test.
- Audit partitions: the daily CronJob `<release>-partitions` runs `partitions` with the migrate role (creates next month's partition, detaches partitions past retention). Watch for failed Jobs; if one was missed, run it by hand with `kubectl create job --from=cronjob/<release>-partitions p-manual`.

## 5. Security incidents
1. Contain: turn on maintenance mode (`webkit maintenance on`) and block the source of the attack at the ingress/WAF. Maintenance blocks only writes, not reads: a user with a session can still read data. To cut off reads too, revoke sessions and tokens (step 2) or block at the ingress.
2. Revoke: lock the user (IAM), revoke sessions and tokens; use `reset-mfa EMAIL` to reissue MFA when needed.
3. Change keys: rotate signing/encryption keys (section 2.2, versioned keys; old keys only verify), change the DB password, `WEBKIT_SMTP_URL` and the SSO secret.
4. Preserve evidence: export audit for the period (AUD export), without editing or deleting it; snapshot the DB.
5. Report as regulations require (72 hours for personal data) and hold a review within 5 working days.
6. Patch deadlines: critical 48 hours, high 7 days, medium 30 days.
- Vulnerability contact: `/.well-known/security.txt` (`app.security_contact`).

## 6. Common incidents
| Symptom | Check |
|---|---|
| Pod is not Ready | `kubectl logs`, `/readyz` on port 9090 (DB, migrations), whether the migrate Job succeeded |
| 503 `unavailable` from write APIs | Maintenance mode is on (a super admin can still get in) |
| Suspected goroutine/memory leak, high CPU without a clear cause | Take a profile, see "Taking a profile (pprof)" below |
| Pod is `OOMKilled`, or high CPU from GC when the heap is close to the limit | The pod's `GOMEMLIMIT` env. Helm sets 80% of `resources.limits.memory` by default (not measured under load); override with `runtime.goMemLimit`, `off` to disable. It is a soft limit: when GC runs constantly, raise the memory limit |
| Job backlog | `webkit_job_queue_depth`, `webkit_jobs_running`; check the worker log and the SMTP connection |
| Slow requests, full DB pool | `webkit_db_pool_wait_*`, alert WebkitDBPoolWaiting; see section 10.1 |
| Cannot create the first admin | `kubectl exec deploy/<release> -- /webkit create-admin EMAIL`; it prints a one-time activation link |
| Audit does not delete old data | The CronJob `partitions` has not run / the migrate role lacks privileges |

### Taking a profile (pprof)

Off by default ([ADR](../adr/ADR-pprof-ops.md)). A profile contains no memory contents, but it has stacks, allocation sizes and function arguments in hex; information can leak through pprof labels, `trace.Log` (never put PII there) and code path/plugin names in stacks. Turn it on only while diagnosing, store the files as internal data, and delete them. Helm allows it only with `service.type: ClusterIP` and `networkPolicy.enabled: true`; narrow `networkPolicy.prometheus.podSelector` to Prometheus alone before you turn it on.

1. Turn on: Helm `config.observability.pprof=true` (or env `WEBKIT_OBSERVABILITY_PPROF=true`). The pod restarts, so a bad state held in memory is lost.
2. Open a path to the right pod: `kubectl port-forward pod/<pod> 9090:9090`.
3. Collect data:
   - `go tool pprof http://127.0.0.1:9090/debug/pprof/heap`
   - `curl -s 'http://127.0.0.1:9090/debug/pprof/goroutine?debug=2' > goroutines.txt`
   - `go tool pprof 'http://127.0.0.1:9090/debug/pprof/profile?seconds=30'` (CPU; costs extra CPU while it runs, at most 300 seconds; `trace` at most 30 seconds)
   - One pprof request at a time; another gets 429.
4. Turn it off and deploy.

It is available only on the separate ops port (`server.ops_addr`). When ops shares the main port, production refuses to start with `pprof=true`, and other environments ignore it and log `pprof_ignored_no_ops_listener`.

## 7. Observability and SIEM
- JSON logs on stdout have `request_id`, `user_id`, `module`; collect them with the cluster's agent. Audit is forwarded through `audit.forward`.
- Alerts that must go to the SIEM: granting super admin, use of an emergency account (break-glass), disabling MFA, unusual data exports, a spike of failed sign-ins. They are available as PrometheusRules (section 10.2) and as sample SIEM rules (docs/en/guides/siem.md).
- A presigned file link (`/api/v1/files/<token>`) is a credential until it expires (1 hour at most). The app's logs, OTel spans and problem bodies record `/api/v1/files/[redacted]`, and the file response sends `Referrer-Policy: no-referrer`. Access logs of the ingress/load balancer/CDN still record the full URI, so mask it there. Sample for ingress-nginx (the controller's ConfigMap; keep the other fields of `log-format-upstream` as in the format you use):

  ```yaml
  http-snippet: |
    map $request_uri $webkit_log_uri {
      ~^/api/v1/files/  "/api/v1/files/[redacted]";
      default           $request_uri;
    }
  log-format-upstream: '$remote_addr - $remote_user [$time_local] "$request_method $webkit_log_uri $server_protocol" $status $body_bytes_sent "$http_referer" "$http_user_agent" $request_length $request_time [$proxy_upstream_name] $upstream_addr $upstream_status $req_id'
  ```

  Check: download a file, then `kubectl logs` of the controller; the matching line has no token any more. A cloud load balancer or CDN has its own masking configuration; if it cannot mask, limit who can read that access log and how long it is kept.
- CI runs DAST (OWASP ZAP baseline) on the build, SAST/dependency/secret scans, and an SPDX SBOM attached with cosign.

## 8. Backup and PITR with CloudNativePG or a managed DB (recommended)
- Recommended: CloudNativePG (CNPG) on Kubernetes, or a managed Postgres (RDS, Cloud SQL, Azure Flexible Server) with PITR on. Both store WAL continuously in an object store outside the cluster and meet RPO <= 15 minutes (section 4). With a managed DB, set PITR retention to >= 7 days and turn on encryption and cross-region backup.
- Sample CNPG configuration (replace the bucket and secret for your environment):

```yaml
apiVersion: postgresql.cnpg.io/v1
kind: Cluster
metadata:
  name: webkit-db
spec:
  instances: 3
  storage: { size: 50Gi }
  backup:
    retentionPolicy: "14d"
    barmanObjectStore:
      destinationPath: s3://webkit-backups/webkit-db
      s3Credentials:
        accessKeyId: { name: backup-s3, key: ACCESS_KEY_ID }
        secretAccessKey: { name: backup-s3, key: SECRET_ACCESS_KEY }
      wal: { compression: gzip, encryption: AES256 }
      data: { compression: gzip, encryption: AES256 }
---
apiVersion: postgresql.cnpg.io/v1
kind: ScheduledBackup
metadata:
  name: webkit-db-daily
spec:
  schedule: "0 0 2 * * *"   # 6 fields (with seconds): 02:00 every day
  backupOwnerReference: self
  cluster: { name: webkit-db }
```

- Restore with PITR by creating a new Cluster from the backup:

```yaml
apiVersion: postgresql.cnpg.io/v1
kind: Cluster
metadata:
  name: webkit-db-restored
spec:
  instances: 3
  storage: { size: 50Gi }
  bootstrap:
    recovery:
      source: webkit-db
      recoveryTarget:
        targetTime: "2026-01-01 10:00:00+07"
  externalClusters:
    - name: webkit-db
      barmanObjectStore:
        destinationPath: s3://webkit-backups/webkit-db
        s3Credentials:
          accessKeyId: { name: backup-s3, key: ACCESS_KEY_ID }
          secretAccessKey: { name: backup-s3, key: SECRET_ACCESS_KEY }
```

  Then follow steps 1, 3 and 4 of section 4 (scale the app to 0, point `WEBKIT_DB_URL`/`WEBKIT_DB_MIGRATE_URL` at the service `webkit-db-restored-rw`, run `migrate`, check `/readyz` and the audit chain).
- Monitoring: alert when a `ScheduledBackup` fails or WAL archiving is slow (CNPG has a PodMonitor and the metrics `cnpg_pg_stat_archiver_*`). Run a restore drill every quarter.

## 9. Grafana dashboard
- The chart includes the dashboard "webkit - Tổng quan vận hành" (operations overview, uid `webkit-overview`) in `deploy/helm/webkit/files/dashboard.json`.
- Option 1, the Grafana sidecar (kube-prometheus-stack, `sidecar.dashboards.enabled=true`, `label: grafana_dashboard`): `helm upgrade ... --set monitoring.grafanaDashboard.enabled=true` (optionally `monitoring.grafanaDashboard.folder`). The sidecar must scan the release's namespace (`sidecar.dashboards.searchNamespace=ALL`).
- Option 2, by hand: Grafana > Dashboards > New > Import > upload `dashboard.json` and choose the Prometheus datasource.
- Variables: `datasource` (Prometheus) and `namespace` (from `label_values(webkit_up, namespace)`; the ServiceMonitor must attach the namespace label, which it does by default).
- Panels: uptime, pods up, requests in flight, Go version; request rate; 5xx/4xx error rate; p50/p95/p99 latency by route; jobs queued/running/failed, age of the oldest waiting job and p95 handler duration; DB pool; failed sign-ins and 429; audit events.
- Metrics exported by the app: `webkit_http_*`, `webkit_db_pool_*`, `webkit_up`, `webkit_uptime_seconds`, `webkit_build_info`, `webkit_client_errors_total`, `webkit_job_queue_depth`, `webkit_job_queue_oldest_seconds`, `webkit_job_handler_duration_seconds`, `webkit_handler_timeouts_total`, `webkit_jobs_running`, `webkit_jobs_failed_total`, `webkit_audit_events_total`, `webkit_auth_login_failures_total`. Audit is written in the same transaction, so there is no outbox for it.

## 10. What the alerts mean (PrometheusRule)
Turn on with `metrics.prometheusRule.enabled=true`.
| Alert | Severity | Meaning and action |
|---|---|---|
| WebkitHigh5xxRate | critical | The 5xx ratio is above the threshold for 5 minutes. Look up logs by `request_id`, check the DB and the latest release, consider a rollback. |
| WebkitHighP95Latency | warning | p95 above the threshold for 10 minutes. Check the DB pool, slow queries, CPU/throttling. |
| WebkitJobQueueBacklog | warning | The job queue is piling up. Check workers and failed jobs, add replicas. |
| WebkitJobQueueDelayed | warning | A due job has been waiting more than 15 minutes. Check worker health/concurrency, Redis errors, the PostgreSQL pool and failed jobs; see the queue metrics in Grafana. Adjust the threshold with `metrics.prometheusRule.thresholds.jobQueueAgeSeconds`. |
| WebkitFailedLoginSpike | critical | A spike of failed sign-ins, possibly brute force. See section 5, block the IP/account, check the rate limit. |
| WebkitSLOErrorBudgetFastBurn | critical | Burning the error budget at 14.4x (1 hour and 5 minutes). Act now. |
| WebkitSLOErrorBudgetSlowBurn | warning | Burning at 6x over 6 hours. Handle it in working hours, consider a release freeze. |
| WebkitDBPoolWaiting | warning | A pod has requests waiting for a DB connection (full pool) for 10 minutes; an empty `plugin` label is the core pool, a value is that plugin's pool. See section 10.1. |
| WebkitDBConnectionBudgetHigh | warning | The planned connections (replicas × (max_conns + LISTEN + privacy pool + Σ plugin pools) + reserve) exceed 80% of `max_connections` or the app role's CONNECTION LIMIT. Above 100% pods do not start (log "db connection budget exceeded"). See section 10.1. |
| WebkitRedisFailing | warning | Redis has been failing for 10 minutes. The app keeps running on PostgreSQL but slower; a locked account or a revoked permission can take up to 5 seconds to affect read requests. See docs/en/guides/redis.md. |
| WebkitPluginTripped (warning) / WebkitPluginTrippedRepeatedly, WebkitPluginBreakerExhausted (critical) / WebkitPluginFailed / WebkitPluginBacklog | critical / warning / warning | A plugin's circuit breaker tripped, it failed at startup, or it has an event/job backlog while disabled. See "A plugin is tripped or failed". |
| WebkitPluginPendingApproval | warning | For 5 minutes a compiled plugin has waited for approval and is gated (no routes, jobs or events). See "A plugin is tripped or failed". |
| WebkitPluginWatchdogTerminations / WebkitAuditPluginForged / WebkitAuditPluginPending | warning / critical / warning | The watchdog terminated a plugin's DB session; plugin audit with a wrong MAC; the plugin audit queue is piling up. See "A plugin is tripped or failed". |
| WebkitBreakGlassUsed | critical | Someone used an emergency account. See section 10.3. |
| WebkitSuperAdminGranted | warning | The super_admin role was just granted. See section 10.4. |
| WebkitMFADisabled | warning | MFA of an account was disabled or reset. See section 10.5. |
| WebkitBulkRead | warning | One account read more than 20,000 records in 1 hour. See section 10.6. |
| WebkitExportRateHigh | warning | The number of exports created/downloaded in 1 hour is above the threshold. See section 10.7. |
| WebkitIDTokenInvalidSignature | critical | SSO ID tokens that are invalid or have a wrong signature exceed the threshold in 10 minutes. See section 10.8. |
| WebkitAuditForwardBacklog / WebkitAuditForwardFailing / WebkitAuditForwardDeadLetter | warning / warning / critical | Audit does not reach the SIEM. See section 10.9. |

### The job queue is delayed
`webkit_job_queue_oldest_seconds{module}` is the age of the oldest due job per module; every pod reads the same PostgreSQL, so dashboards/alerts use `max` and do not add pods up. The metric is cached for 10 seconds. `WebkitJobQueueDelayed` fires by default when the age exceeds 900 seconds for 5 minutes; adjust with `metrics.prometheusRule.thresholds.jobQueueAgeSeconds`.

1. Compare `queued`, `running`, `failed` and the job age per module in Grafana.
2. Check the logs `job Redis dispatcher` / `job Redis worker`, `webkit_redis_errors_total`, and the state of the Redis consumer group.
3. Check `webkit_db_pool_wait_duration_seconds_total`, the PostgreSQL connections and the number of workers `core.jobs.concurrency`; raise concurrency only when the DB pool has room.
4. Pending jobs can be processed after the workers start again. For failed jobs, read `last_error` and retry in the admin UI once the cause is fixed.

### 10.1 The DB pool is waiting for connections
Metrics (from pgxpool Stat, accumulated since the pod started):
- `webkit_db_pool_wait_count_total`: how often acquiring a connection had to wait for an empty pool (successful after waiting, plus cancelled while waiting).
- `webkit_db_pool_wait_duration_seconds_total`: total waiting time. `rate(...)` is the average number of waiting requests.
- `webkit_db_pool_canceled_acquire_total`: requests that timed out or whose client disconnected while waiting. A steady increase means users have already seen errors.
- `webkit_db_pool_empty_acquire_total`: successful waits (pgx's EmptyAcquireCount).

Handling `WebkitDBPoolWaiting`:
1. Look at the "Pool DB" panel on the dashboard. In-use near 100% and wait > 0 means the pool is a bottleneck.
2. Find out what holds connections for long before you enlarge the pool:
   - slow queries or locks: `pg_stat_activity` (`state`, `wait_event`, `now()-xact_start`);
   - background jobs: `jobs.concurrency` takes at most that many connections per pod;
   - a large export/import;
   - a running migration or ANALYZE (see docs/PERF.md).
3. When the load really has grown: raise `config.db.max_conns` or `replicaCount`. The total is `(replicaCount + 1) x (max_conns + LISTEN + privacy pool + Σ plugin pools) + db.reserved_conns`, and must stay below Postgres's `max_connections` (or the PgBouncer pool), with about 20% to spare. The server computes this at startup (`webkit_db_connection_budget_ratio`, alert WebkitDBConnectionBudgetHigh) and refuses to run above 100% unless `db.allow_overcommit` is set. See "Sizing" in docs/PERF.md; past the ceiling, use PgBouncer (docs/en/guides/pgbouncer.md).
4. When only one plugin's pool is waiting (`webkit_db_pool_wait_*{plugin="<id>"}`): raise `limits.db_pool` in plugin.yaml (up to `plugins.max_db_pool`) or optimize the plugin's queries; see the DB load per role in `pg_stat_statements` (docs/en/guides/pgbouncer.md, Observability).
5. When `canceled_acquire` rises while the DB is idle: check `statement_timeout` and the network to the DB (health check `db.health_check_period`).

#### Checking the connection budget before a deploy
`webkit budget` prints the same plan that `serve` checks at start, with the configuration of the new release (its
`webkit.yaml`, env and compiled plugins), so a deploy that would not start can be caught before it is rolled out:

```sh
webkit budget            # reads max_connections and the app role's CONNECTION LIMIT, read-only
webkit budget --offline  # no connection: only the planned total
webkit budget --json     # one JSON object: per_pod, total, server_limit, role_total, ratio, result
```

It exits with an error when the plan is above 100% and `db.allow_overcommit` is off, like `serve`; above 80% it prints a
warning and exits 0. Set `db.expected_replicas` (env `WEBKIT_DB_EXPECTED_REPLICAS`) to the largest number of pods that
can run at once. The Helm chart sets it to `replicaCount + 1` (the rolling-update surge) unless
`config.db.expected_replicas` is given; with autoscaling, give `maxReplicas + 1` there.

Default pool per plugin by `tier` (`limits.db_pool` in `plugin.yaml` overrides it; both are capped by
`plugins.max_db_pool`, default 8). A `remote` plugin opens no pool in the app:

| `tier` | Default `db_pool` |
|---|---|
| `light` | 2 |
| `standard` (default) | 4 |
| `heavy` | `plugins.max_db_pool` (8) |

Per pod: `db.max_conns` (10) + LISTEN (1, or 2 with plugins) + privacy pool (when `db.privacy_url` is set) + the plugin
pools. Example: 3 pods, the default core pool and two `standard` plugins give 3 × (10 + 2 + 4 + 4) + `db.reserved_conns`
(3) = 63 connections, 65% of a Postgres with `max_connections` 100 and 3 superuser connections reserved.

### A plugin is tripped or failed
See a plugin's state on the page Administration › System › Plugins, or call `GET /api/v1/plugins`. The metrics are in the "Plugin" row of the dashboard. The core always keeps running; only the plugin is blocked (its routes return 404 `plugin_disabled`, jobs and events are kept).

- **WebkitPluginTripped / WebkitPluginTrippedRepeatedly / WebkitPluginBreakerExhausted:** (fires again on every new trip after a recovery) more than `plugins.breaker.threshold` (20 by default) panics or 5xx within `plugins.breaker.window` (1 minute by default). The audit entry `plugin.tripped` records the cause.
  1. Find the logs with `plugin=<id>` (panics include the stack).
  2. Fix the bug or roll back the release.
  3. The breaker closes by itself after a wait (`GET /plugins/{id}` returns `tripped_until`; 5 minutes by default, doubled on each consecutive trip up to 1 hour, audit `plugin.recovered`). To use the plugin now: `POST /plugins/{id}:enable` (needs a stepped-up session). To keep it off: `POST /plugins/{id}:disable` (it never turns on again by itself).
  4. After `plugins.breaker.max_recoveries` (5 by default) consecutive trips, each within `plugins.breaker.reset_after` (30 minutes) of the previous recovery, `state_reason` is `breaker_exhausted`, `tripped_until` is null, and only `:enable` clears it. Set `plugins.breaker.auto_recover: false` to return to manual enabling only. Alerts: `WebkitPluginTripped` (warning) on each trip; `WebkitPluginTrippedRepeatedly` (critical) from 3 trips in 30 minutes; `WebkitPluginBreakerExhausted` (critical) when a plugin is tripped without a recovery time; `WebkitPluginGrantApplyFailed` (critical) when `plugin_read`/`core_api` could not be re-applied after a trip or recovery (the pod retries every 5 seconds; see the log `grants were not re-applied`, usually because the DB refuses the function `core.plugin_read_apply()`).
  5. Two kinds of routes behave differently during a trip: admin/UI routes return 404 `plugin_disabled` (with `state: tripped`). A `machine_tx` runner gets 401: `authenticateMachine` (and `core_api.machine_require`) accepts only credentials of an `active` plugin. The credential is not revoked (only `:disable` or losing the approval revokes it), so it works again as soon as the plugin recovers; the runner's client should retry with backoff while the plugin is `tripped` and not enroll again.
- **WebkitPluginPendingApproval:** the plugin's approval hash differs from the approved one: a first install without a matching entry in `plugins.capabilities.json`, or an upgrade whose manifest changed a field the hash covers (capabilities such as egress, secrets, core_read, notify or audit, and also limits, `requires`, services, `csv_lists`, `webkit_compat`). `pending_approval` is gated like `disabled`: the plugin's routes answer 404 `plugin_disabled` (with `state: pending_approval`), its jobs (except obligation jobs) and event handlers wait, and `machine_tx` runners get 401. An upgraded plugin is unavailable until the approval, not running on its old approval. Read the difference in System › Plugins and approve it there (super admin), or deploy a build whose committed snapshot matches; the approval takes effect without a restart. To avoid the outage, commit the refreshed snapshot (`webkit-plugin sync`, code owner review) in the same change as the manifest. This is a warning, not a readiness failure: with one replica, a not-ready pod would leave no one able to approve. The build gate is `webkit-plugin check`, which fails on a stale snapshot.
- **WebkitPluginFailed:** an error at startup. `GET /plugins/{id}` returns `state_reason`:
  - `init_failed`, `deps_failed`: the DB or the plugin role's password (section 2.1b), or a wrong configuration;
  - `capability_violation`: the plugin registers more than it declares, listed in `violations[]`;
  - `incompatible`: `webkit_compat` does not match;
  - `dependency_missing`: a plugin in `requires` is missing.
  
  Fix it and deploy again; the state is computed at every startup. With a plugin that has `critical: true`, the server stops instead of marking it `failed`.
- **WebkitPluginWatchdogTerminations**: the watchdog terminated a plugin's DB session; the label `reason` is `idle_in_transaction`, `statement_timeout`, `advisory_lock` or `blocking_core`. Each termination also counts towards the breaker. Find the log `plugin watchdog terminated a DB backend` with `plugin=<id>`; if it repeats, disable the plugin and tell its author (a transaction left open, a guard removed with `SET`).
- **WebkitAuditPluginQuarantined**: a plugin audit row was quarantined for a duplicate id (replay/sent twice) or a write error. Run `SELECT quarantine_reason, count(*) FROM core.audit_plugin_quarantine GROUP BY 1`; a replay is a sign of a malicious plugin and is handled as a security incident.
- **WebkitAuditPluginForged** (critical): a plugin audit row was queued with raw SQL and a wrong MAC (not through `Deps.Audit`). The row is quarantined in `core.audit_plugin_quarantine` and does not enter the chain. If you are rotating the key and a pod lacks `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS`, this is a false alarm: add the old key. Otherwise treat it as a security incident (section 5): disable the plugin and review its code and dependencies.
- **WebkitAuditPluginPending:** `webkit_audit_plugin_pending` (rows in `core.audit_plugin_pending` not chained yet, over all plugins; the drain loop measures it at least every 15 seconds) is above `thresholds.auditPluginPending` (2000 by default) for 10 minutes. When one plugin reaches `core.plugin_grants.audit_max_pending` (10000 by default), every audited write of that plugin is refused until the queue shrinks. No data is lost: queued rows are chained in a later pass.
  1. See which plugin is piling up: `SELECT plugin_id, count(*), min(queued_at) FROM core.audit_plugin_pending GROUP BY 1 ORDER BY 2 DESC`.
  2. Find the log `plugin audit entries not chained yet` (an error in the drain pass: the chain head lock is held, a slow DB, an exhausted core pool). Check `pg_stat_activity` for long core transactions, and `WebkitDBPoolWaiting`.
  3. When there is no error but the queue still grows, the plugin writes audit faster than it is chained (one pass chains at most 200 rows per plugin). That plugin's runner requests already slow down above 200 pending rows; reduce the plugin's load (number of runners, frequency) or add replicas.
  4. Quarantined rows are not part of this number; see `WebkitAuditPluginQuarantined`.
- **WebkitPluginBacklog:** events and jobs of a disabled plugin exceed `thresholds.pluginBacklog`. Enable the plugin again to process them. If the plugin is gone for good, clean up the `pending` deliveries of its subscriptions.
- **pending_approval:** the capabilities in the manifest differ from the last approval. A super admin reviews the diff on the Plugins page and approves it (`:approveCapabilities`).

### The audit hash chain check failed
Three alerts, only with `auditVerify.enabled`, all need kube-state-metrics: `WebkitAuditChainInvalid` (critical: a Job of the CronJob that checks the chain exited with status 3), `WebkitAuditVerifyFailed` (warning: a Job failed for another reason) and `WebkitAuditVerifyStale` (warning: no successful run for `auditVerify.staleAfterSeconds`).
1. `kubectl logs job/<job name>`: the JSON line has `result`. `invalid` (exit status 3) means evidence of tampering; `empty`, `prefix_missing`, `unexplained_gap`, `legacy_unconfirmed`, `anchor_retired` and `error` (exit status 1) mean not verified or not proven. If the pod is gone, run `kubectl exec deploy/<release> -- /webkit audit-verify`. For `WebkitAuditVerifyStale` also check that the CronJob is not suspended and creates Jobs.
2. Follow the table of [results](guides/audit-hash-chain.md#results), and [when a check fails](guides/audit-hash-chain.md#when-a-check-fails) for an invalid chain: preserve the evidence first, then go to section 5.
3. `WebkitAuditChainInvalid` stays until the failed Job is deleted (`kubectl delete job <job name>`) or the CronJob removes it when more Jobs fail (it keeps 3); later successful runs do not clear it. `WebkitAuditVerifyFailed` also clears when the CronJob's last success is newer than the start of the failed Job. The stale alert clears with the next successful run.
4. A `prefix_missing`, `unexplained_gap` or `unchained_unconfirmed` that you have explained is confirmed with `--first-seq`, `--accept-gap` or `--accept-unchained` in `auditVerify.args` ([a missing start](guides/audit-hash-chain.md#a-missing-start), [accepting a hole](guides/audit-hash-chain.md#accepting-a-hole), [events outside the chain](guides/audit-hash-chain.md#events-outside-the-chain)). When you turn the chain off, set `auditVerify.enabled=false`.

### 10.2 Security alerts
The group `webkit.security` is based on the counter `webkit_security_events_total{action}`. The counter increases together with the audit write, so every alert has a matching audit record (Audit page, filtered by action and time).
- Turn on or off with `metrics.prometheusRule.securityAlerts.enabled`, on by default when the PrometheusRule is on.
- Event alerts have `for: 0m`: a single event is enough. They keep firing during `eventWindow` (10m by default) and then clear by themselves.
- Every alert has the label `category: security`. Alertmanager should route this label to the security on-call channel.
- Equivalent SIEM rules that run on forwarded audit: docs/en/guides/siem.md.

| `action` value | Alert | Threshold (values.yaml) |
|---|---|---|
| `sso.break_glass` | WebkitBreakGlassUsed (critical) | 1 event |
| `rbac.super_admin_granted` | WebkitSuperAdminGranted (warning) | 1 event |
| `mfa.disabled`, `mfa.reset` | WebkitMFADisabled (warning) | 1 event |
| `security.bulk_read` | WebkitBulkRead (warning) | 1 event. The app raises it when an actor receives > 20,000 rows/hour; it counts the rows really returned, not page_size |
| `export.created`, `export.downloaded` | WebkitExportRateHigh (warning) | `exportsPerHour` (20) over the whole system in 1 hour |
| `sso.id_token_invalid` | WebkitIDTokenInvalidSignature (critical) | `idTokenInvalidPer10m` (5) |

Common steps for every alert:
1. Open Audit, filter by `action` and time range. Note the actor, IP, User-Agent and `request_id`.
2. Contact the person who acted through an independent channel (phone, company chat); do not reply to an email in the alert.
3. If you cannot confirm who acted, follow section 5 (contain, revoke, preserve evidence).

### 10.3 Break-glass
`sso.break_glass` means someone signed in with a local password while SSO is mandatory (`sso.break_glass_users`).
1. Check whether there really is an IdP incident. If not, treat the account as compromised.
2. If it is the right person for the right reason: write the reason in the incident ticket. Once the IdP works again, change the break-glass password and seal it again.
3. If not: lock the user, revoke sessions and tokens (section 5), change the password, then review all audit of that actor since the sign-in.

### 10.4 Super admin granted
1. Find who granted it and to whom: audit `role_binding.created` with `changes.role_code="super_admin"`.
2. Compare it with an approved request. Without one, revoke the binding at once (RBAC page) and handle it as an incident.
3. A super_admin binding should have an `expires_at`.

### 10.5 MFA disabled or reset
- `mfa.reset` (audit `user.mfa_reset` or `auth.mfa_reset`): an admin reset MFA on the IAM page, or with the CLI command `reset-mfa`. Check that there is a support ticket and that the user has enrolled again.
- `mfa.disabled` (audit `auth.mfa_factor_removed`): a user removed one of their own MFA factors. If it was the last one while `policies.mfa_required=true`, that is unusual.
- If you cannot confirm it: lock the account and revoke its sessions (section 5).

### 10.6 Bulk reads
`security.bulk_read` records the actor and the number of records (`changes.records`). The app counts the rows really returned by list APIs, including direct CSV export (`Accept: text/csv`); each actor raises the alert at most once per hour per pod.
1. A data sync service account can legitimately read a lot. If it is a known service account, record this as its baseline.
2. For a user: see which paths were read (access log by `user_id`, `request_id`). If it looks like data collection, revoke tokens and sessions.

### 10.7 Unusual data exports
Counted over the whole system in 1 hour: exports created (`export.created`, covering audit `dataio.export.create` and direct CSV `dataio.export.sync`) and export files downloaded (`export.downloaded`, audit `dataio.export.download` at `GET /exports/{id}/file`).
1. See who created or downloaded them, the kind of data (`changes.kind`), and whether downloads come from an unknown IP.
2. If this is normal use in your project (for example periodic reports), raise `securityAlerts.exportsPerHour`.
3. If it is unusual: revoke the actor's tokens and sessions. Download links already issued expire as the export configuration says.

### 10.8 ID token with a wrong signature
`sso.id_token_invalid` increases when an ID token (callback) or logout token (back-channel) has a wrong signature, a wrong `iss`/`aud`, is expired, or has a wrong nonce. The audit records the actor `system`, `result=failure`, `changes{provider, stage, reason}`. The counter counts every failure, while audit is limited to 10 records/minute per provider per pod, so take exact numbers from the metric.
1. Many errors at once right after the IdP rotated its keys: usually an old JWKS cache. Check the `issuer` configuration; pods reload the JWKS when they meet an unknown `kid`.
2. Errors from a few IPs without any change at the IdP: possibly forged tokens. Block the IPs at the ingress/WAF and tell the security team.
3. Clock skew: check NTP on the nodes.

### 10.9 Forwarding audit to the SIEM
Metrics of the forwarder. Every pod reads the same outbox table, so gauges use `max`, not `sum`:
- `webkit_audit_outbox_pending` (gauge): audit events waiting to be forwarded.
- `webkit_audit_outbox_oldest_pending_seconds` (gauge): age of the oldest event not forwarded yet, i.e. the SIEM's delay.
- `webkit_audit_outbox_dead_letter` (gauge): events given up after the last retry.
- `webkit_audit_forward_failures_total{reason}` (counter): failed sends that will be retried. `reason` is `network`, `timeout`, `http_4xx`, `http_5xx`, `disabled` or `load`.
- `webkit_audit_forwarded_total` (counter): events forwarded.

| Alert | Condition (values.yaml `securityAlerts`) |
|---|---|
| WebkitAuditForwardBacklog | `max(oldest_pending_seconds) > auditOutboxLagSeconds` (900) or `max(pending) > auditOutboxPending` (1000), for `auditOutboxBacklogFor` (10m) |
| WebkitAuditForwardFailing | `rate(failures_total{reason!="disabled"}[10m]) > 0` for `auditForwardFailingFor` (15m) |
| WebkitAuditForwardDeadLetter | `max(dead_letter) > 0`, `for: 0m` (critical) |

What to do:
1. Look at the `reason` of `webkit_audit_forward_failures_total` and the pod logs. `network`/`timeout`: check DNS, TLS and the NetworkPolicy egress to the `audit.forward` target. `http_4xx`: the target refuses the token or format. `http_5xx`: the SIEM is failing. `load`: reading events from the DB failed.
2. The backlog grows without errors: the job worker has stopped or is overloaded. See `webkit_job_queue_depth` and section 10.1.
3. There are dead letters: the audit is still complete in the DB (`core.audit_events`); only the SIEM lacks it. After fixing the target, export the missing period (Audit, export) and load it into the SIEM by hand. Record it in the incident ticket, because the SIEM was blind during that time.

Rate limits: `limits.rate_limit_store` defaults to `redis`. The limits for search, import/export, client-errors and SSO are shared between pods. When Redis fails, counting moves to `core.rate_limits` (log `redis rate limiter failed`); when the DB fails too, counting is per pod (log `pg rate limiter failed`) instead of blocking requests. Use `memory` only with a single pod.

TLS certificate alerts (need cert-manager; turn on `metrics.prometheusRule.enabled=true` and `monitoring.certManagerAlerts.enabled=true`; thresholds `warnDays` 21, `criticalDays` 7):
| Alert | Severity | Meaning and action |
|---|---|---|
| WebkitCertificateExpiringSoon | warning | The certificate expires in < `warnDays` days and has not been renewed. Check `kubectl describe certificate`, the Issuer/ACME, rate limits. |
| WebkitCertificateExpiryCritical | critical | Expires in < `criticalDays` days. Renew now (`cmctl renew <name>`) or issue it by hand. |
| WebkitCertificateNotReady | warning | The Certificate has been not Ready for 15 minutes; usually a failing challenge/issuer. |
