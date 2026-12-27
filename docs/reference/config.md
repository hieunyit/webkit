<!-- Code generated from go/platform/config/keys.go by "make gen-config-docs". DO NOT EDIT. -->

# Tham chiếu cấu hình

Các key mà framework đọc từ `webkit.yaml` và từ biến môi trường. Thứ tự ưu tiên: mặc định, rồi `webkit.yaml`, rồi env.

- Env của một key là `WEBKIT_<KEY>`, viết hoa, dấu chấm đổi thành `_`.
- Key ghi "env only" là bí mật: đặt nó trong `webkit.yaml` làm app từ chối khởi động.
- Kiểu `list` là danh sách YAML, hoặc chuỗi phân cách bằng dấu phẩy trong env. Kiểu `duration` viết như `30s`, `5m`, `12h`.
- Cột "Bắt buộc" để trống nghĩa là key có thể bỏ qua.
- Key lạ, key chết, giá trị sai kiểu và `WEBKIT_KEYS_PAGE_TOKEN` ngắn làm app từ chối khởi động vì `config.strict` mặc định `true`. Phạm vi: không kiểm key lạ và biến lạ dưới `modules.`, `features.`, `plugins.integrations.`, `sso.providers.` (cùng các tiền tố env tương ứng), và tắt hẳn phần này khi `config.warn_unknown: false`; key chết chỉ bị báo khi có giá trị khác rỗng hoặc 0. `config.strict: false` chỉ ghi cảnh báo, dùng tạm trong giai đoạn chuyển ([runbook](../runbook.md)); riêng ở production, khoá page token ngắn vẫn làm app từ chối khởi động.

## Key

### chung

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `default_locale` | `WEBKIT_DEFAULT_LOCALE` | string | `vi` |  | locale used when the user has none |
| `locales` | `WEBKIT_LOCALES` | list | `vi,en` |  | supported locales |

### api

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `api.validate_requests` | `WEBKIT_API_VALIDATE_REQUESTS` | string | `log` ở production, `enforce` ở nơi khác |  | off, log or enforce |

### app

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `app.base_url` | `WEBKIT_APP_BASE_URL` | string |  | luôn | public base URL (required) |
| `app.deploy_env` | `WEBKIT_APP_DEPLOY_ENV` | string | `production` |  | production, staging, test, ci, local, development or dev |
| `app.name` | `WEBKIT_APP_NAME` | string |  | luôn | application name (required) |
| `app.security_contact` | `WEBKIT_APP_SECURITY_CONTACT` | string |  |  | contact published in /.well-known/security.txt |
| `app.token_prefix` | `WEBKIT_APP_TOKEN_PREFIX` | string | 3 chữ cái đầu của `app.name` |  | prefix of API tokens; default the first 3 letters of app.name |

### audit

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `audit.forward` | `WEBKIT_AUDIT_FORWARD` | string |  |  | stdout or an http(s) destination |
| `audit.forward_auth_env` | `WEBKIT_AUDIT_FORWARD_AUTH_ENV` | string | `WEBKIT_AUDIT_FORWARD_AUTH` |  | env var holding the credential |
| `audit.forward_auth_header` | `WEBKIT_AUDIT_FORWARD_AUTH_HEADER` | string | `Authorization` |  | header of the credential |
| `audit.forward_batch_size` | `WEBKIT_AUDIT_FORWARD_BATCH_SIZE` | int | `100` |  | events per request |
| `audit.forward_ca_file` | `WEBKIT_AUDIT_FORWARD_CA_FILE` | string |  |  | extra CA bundle |
| `audit.forward_include_pii` | `WEBKIT_AUDIT_FORWARD_INCLUDE_PII` | bool | `false` |  | add PII to forwarded events |
| `audit.forward_max_attempts` | `WEBKIT_AUDIT_FORWARD_MAX_ATTEMPTS` | int | `10` |  | attempts before dead letter |
| `audit.forward_timeout` | `WEBKIT_AUDIT_FORWARD_TIMEOUT` | duration | `10s` |  | timeout per attempt |
| `audit.forward_tls_verify` | `WEBKIT_AUDIT_FORWARD_TLS_VERIFY` | bool | `true` |  | verify the destination certificate |
| `audit.retention_months` | `WEBKIT_AUDIT_RETENTION_MONTHS` | int | `12` |  | audit retention |
| `audit.tamper_evidence` | `WEBKIT_AUDIT_TAMPER_EVIDENCE` | string | `none` |  | none or hash_chain (audit hash chain); left unset in production, a startup warning says the chain is off |

### brand

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `brand.logo` | `WEBKIT_BRAND_LOGO` | string |  |  | logo path or URL |
| `brand.primary` | `WEBKIT_BRAND_PRIMARY` | string |  |  | primary colour, hex |

### config

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `config.strict` | `WEBKIT_CONFIG_STRICT` | bool | `true` |  | fail the start on every configuration warning; false only logs them (transition opt-out; a short keys.page_token still refuses the start in production) |
| `config.warn_unknown` | `WEBKIT_CONFIG_WARN_UNKNOWN` | bool | `true` |  | warn about unknown keys and WEBKIT_\* variables |

### db

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `db.allow_overcommit` | `WEBKIT_DB_ALLOW_OVERCOMMIT` | bool | `false` |  | start although the budget exceeds max_connections |
| `db.expected_replicas` | `WEBKIT_DB_EXPECTED_REPLICAS` | int | `1` |  | pods assumed by the connection budget |
| `db.health_check_period` | `WEBKIT_DB_HEALTH_CHECK_PERIOD` | duration | `1m` |  | pool health check interval |
| `db.listen_url` | `WEBKIT_DB_LISTEN_URL` | string |  |  | direct DSN for LISTEN (env only) |
| `db.max_conn_idle_time` | `WEBKIT_DB_MAX_CONN_IDLE_TIME` | duration | `5m` |  | idle connection timeout |
| `db.max_conn_lifetime` | `WEBKIT_DB_MAX_CONN_LIFETIME` | duration | `30m` |  | connection lifetime |
| `db.max_conns` | `WEBKIT_DB_MAX_CONNS` | int | `10` |  | pool size per pod |
| `db.migrate_lock_timeout` | `WEBKIT_DB_MIGRATE_LOCK_TIMEOUT` | duration | `5s` |  | lock timeout of migrations |
| `db.migrate_url` | `WEBKIT_DB_MIGRATE_URL` | string |  |  | DSN of the migrate role (env only) |
| `db.min_conns` | `WEBKIT_DB_MIN_CONNS` | int | `0` |  | idle connections kept |
| `db.privacy_url` | `WEBKIT_DB_PRIVACY_URL` | string |  |  | DSN of the privacy role (env only) |
| `db.query_exec_mode` | `WEBKIT_DB_QUERY_EXEC_MODE` | string | `cache_statement` |  | pgx query exec mode |
| `db.reserved_conns` | `WEBKIT_DB_RESERVED_CONNS` | int | `3` |  | connections left out of the budget |
| `db.statement_timeout` | `WEBKIT_DB_STATEMENT_TIMEOUT` | duration | `10s` |  | statement timeout |
| `db.url` | `WEBKIT_DB_URL` | string |  | luôn (`migrate` và `partitions` nhận `db.migrate_url` thay thế; `migrate --plugin-sql` không cần) | PostgreSQL DSN (env only) |

### events

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `events.concurrency` | `WEBKIT_EVENTS_CONCURRENCY` | int | `1` |  | event dispatchers per pod; only unordered subscriptions run in parallel with each other |

### features

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `features.api_tokens` | `WEBKIT_FEATURES_API_TOKENS` | bool | `true` |  | feature flag |
| `features.csv_import` | `WEBKIT_FEATURES_CSV_IMPORT` | bool | `true` |  | feature flag |
| `features.custom_roles` | `WEBKIT_FEATURES_CUSTOM_ROLES` | bool | `true` |  | feature flag |
| `features.inbox` | `WEBKIT_FEATURES_INBOX` | bool | `true` |  | feature flag |
| `features.saved_filters` | `WEBKIT_FEATURES_SAVED_FILTERS` | bool | `true` |  | feature flag |
| `features.scim` | `WEBKIT_FEATURES_SCIM` | bool | `false` |  | feature flag |
| `features.service_accounts` | `WEBKIT_FEATURES_SERVICE_ACCOUNTS` | bool | `true` |  | feature flag |
| `features.sso_group_mapping` | `WEBKIT_FEATURES_SSO_GROUP_MAPPING` | bool | `false` |  | feature flag |
| `features.webauthn` | `WEBKIT_FEATURES_WEBAUTHN` | bool | `true` |  | feature flag |

### http

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `http.addr` | `WEBKIT_HTTP_ADDR` | string | `:8080` |  | listen address |
| `http.read_header_timeout` | `WEBKIT_HTTP_READ_HEADER_TIMEOUT` | duration | `10s` |  | HTTP read header timeout |
| `http.read_timeout` | `WEBKIT_HTTP_READ_TIMEOUT` | duration | `30s` |  | HTTP read timeout |
| `http.write_timeout` | `WEBKIT_HTTP_WRITE_TIMEOUT` | duration | `30s` |  | HTTP write timeout |

### jobs

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `jobs.concurrency` | `WEBKIT_JOBS_CONCURRENCY` | int | `4` |  | job workers per pod |
| `jobs.handler_timeout` | `WEBKIT_JOBS_HANDLER_TIMEOUT` | duration | `0` |  | default timeout of job and event handlers; 0 = none (handlers may set their own) |
| `jobs.lease_duration` | `WEBKIT_JOBS_LEASE_DURATION` | duration | `5m` |  | how long a running job stays claimed without a renewal (renewed every third of it while the handler runs); a job whose worker stopped is taken over after it; a JobHandler.Lease overrides it |
| `jobs.redis_dispatch_claim_timeout` | `WEBKIT_JOBS_REDIS_DISPATCH_CLAIM_TIMEOUT` | duration | `5s` |  | Redis transport: a publish claim not confirmed within this long (dispatcher stopped) is taken over by another pod; capped to jobs.redis_redispatch_after; pod clocks must agree within it, otherwise a job may be published twice (it still runs once) |
| `jobs.redis_redispatch_after` | `WEBKIT_JOBS_REDIS_REDISPATCH_AFTER` | duration | `1m` |  | Redis transport: a job published to the stream and still queued after this long is published again |
| `jobs.unregistered_fail_after` | `WEBKIT_JOBS_UNREGISTERED_FAIL_AFTER` | duration | `24h` |  | a worker that claims a job or event delivery whose job or subscription its build does not register puts it back without using an attempt, for a replica that runs it (rolling update, plugin missing on a pod); work that has been put back for this long, so that no replica ran it, is failed (code unregistered_job or unregistered_subscription) unless its plugin is still installed; values under 1h are raised to 1h |

### keys

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `keys.audit_hmac` | `WEBKIT_KEYS_AUDIT_HMAC` | string |  | khi `audit.tamper_evidence` khác `none` | audit HMAC key (env only) |
| `keys.audit_hmac_previous` | `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` | string |  |  | previous audit HMAC keys (env only) |
| `keys.csrf` | `WEBKIT_KEYS_CSRF` | string |  | khi `serve` | keyring of CSRF tokens (env only) |
| `keys.job_seal` | `WEBKIT_KEYS_JOB_SEAL` | string |  |  | keyring of job payloads (env only) |
| `keys.page_token` | `WEBKIT_KEYS_PAGE_TOKEN` | string |  | production | page token and download signing secret (env only) |
| `keys.sso_cookie` | `WEBKIT_KEYS_SSO_COOKIE` | string |  | khi bật SSO | keyring of SSO cookies (env only) |
| `keys.totp` | `WEBKIT_KEYS_TOTP` | string |  | khi `serve` | keyring of TOTP secrets (env only) |

### limits

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `limits.api_per_minute` | `WEBKIT_LIMITS_API_PER_MINUTE` | int | `600` |  | API rate limit per actor |
| `limits.bulk_read_flush_interval` | `WEBKIT_LIMITS_BULK_READ_FLUSH_INTERVAL` | duration | `5s` |  | flush interval of the bulk read counter |
| `limits.bulk_read_flush_keys` | `WEBKIT_LIMITS_BULK_READ_FLUSH_KEYS` | int | `500` |  | actors per bulk read flush |
| `limits.import_max_mb` | `WEBKIT_LIMITS_IMPORT_MAX_MB` | int | `10` |  | largest import file |
| `limits.import_max_rows` | `WEBKIT_LIMITS_IMPORT_MAX_ROWS` | int | `5000` |  | rows per import |
| `limits.page_size_max` | `WEBKIT_LIMITS_PAGE_SIZE_MAX` | int | `200` |  | largest page size |
| `limits.rate_limit_store` | `WEBKIT_LIMITS_RATE_LIMIT_STORE` | string | `redis` |  | redis, postgres or memory |
| `limits.upload_max_mb` | `WEBKIT_LIMITS_UPLOAD_MAX_MB` | int | max(10, `limits.import_max_mb`) |  | multipart body ceiling; default max(10, limits.import_max_mb) |

### machine_ca

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `machine_ca.file` | `WEBKIT_MACHINE_CA_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | client CA bundle of machine_tx (thử nghiệm) |
| `machine_ca.key_file` | `WEBKIT_MACHINE_CA_KEY_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | signing CA key of machine_tx (thử nghiệm) |

### migrate

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `migrate.on_start` | `WEBKIT_MIGRATE_ON_START` | bool | `false` |  | migrate at start |

### observability

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `observability.log_allowlist_extra` | `WEBKIT_OBSERVABILITY_LOG_ALLOWLIST_EXTRA` | list |  |  | extra log attribute keys kept in production |
| `observability.log_level` | `WEBKIT_OBSERVABILITY_LOG_LEVEL` | string | `info` |  | debug, info, warn or error |
| `observability.otlp_endpoint` | `WEBKIT_OBSERVABILITY_OTLP_ENDPOINT` | string |  |  | OTLP endpoint |
| `observability.pprof` | `WEBKIT_OBSERVABILITY_PPROF` | bool | `false` |  | serve CPU/heap/goroutine/trace profiles on the ops listener (server.ops_addr) only |
| `observability.tracing` | `WEBKIT_OBSERVABILITY_TRACING` | string | `false` |  | bool, or an OTLP endpoint |

### plugins

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `plugins.approval.dev_auto_approve` | `WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE` | bool | `false` |  | approve plugins on first install (never production) |
| `plugins.audit_max_pending` | `WEBKIT_PLUGINS_AUDIT_MAX_PENDING` | int | `10000` |  | queued audit entries per plugin |
| `plugins.breaker.auto_recover` | `WEBKIT_PLUGINS_BREAKER_AUTO_RECOVER` | bool | `true` |  | recover tripped plugins automatically; false keeps them tripped until enabled |
| `plugins.breaker.cooldown` | `WEBKIT_PLUGINS_BREAKER_COOLDOWN` | duration | `5m` |  | first cooldown of a tripped plugin before it recovers |
| `plugins.breaker.max_cooldown` | `WEBKIT_PLUGINS_BREAKER_MAX_COOLDOWN` | duration | `1h` |  | ceiling of the doubling cooldown |
| `plugins.breaker.max_recoveries` | `WEBKIT_PLUGINS_BREAKER_MAX_RECOVERIES` | int | `5` |  | trips in a streak before the plugin needs an operator |
| `plugins.breaker.reset_after` | `WEBKIT_PLUGINS_BREAKER_RESET_AFTER` | duration | `30m` |  | healthy time after which the trip streak resets |
| `plugins.breaker.threshold` | `WEBKIT_PLUGINS_BREAKER_THRESHOLD` | int | `20` |  | failures that trip the breaker |
| `plugins.breaker.window` | `WEBKIT_PLUGINS_BREAKER_WINDOW` | duration | `1m` |  | breaker window |
| `plugins.cache_ttl` | `WEBKIT_PLUGINS_CACHE_TTL` | duration | `30s` |  | plugin state cache |
| `plugins.db_pool_idle_time` | `WEBKIT_PLUGINS_DB_POOL_IDLE_TIME` | duration | `2m` |  | idle time of plugin connections |
| `plugins.init_timeout` | `WEBKIT_PLUGINS_INIT_TIMEOUT` | duration | `30s` |  | deadline of a plugin Init |
| `plugins.max_concurrency` | `WEBKIT_PLUGINS_MAX_CONCURRENCY` | int | `256` |  | ceiling of plugin concurrency |
| `plugins.max_db_pool` | `WEBKIT_PLUGINS_MAX_DB_POOL` | int | `8` |  | ceiling of a plugin pool |
| `plugins.max_idle_in_transaction_timeout` | `WEBKIT_PLUGINS_MAX_IDLE_IN_TRANSACTION_TIMEOUT` | duration | `1m` |  | ceiling of plugin idle in transaction |
| `plugins.max_lock_timeout` | `WEBKIT_PLUGINS_MAX_LOCK_TIMEOUT` | duration | `10s` |  | ceiling of plugin lock_timeout |
| `plugins.max_pods` | `WEBKIT_PLUGINS_MAX_PODS` | int | `10` |  | pods that open plugin pools |
| `plugins.max_rate_limit` | `WEBKIT_PLUGINS_MAX_RATE_LIMIT` | int | `5000` |  | ceiling of a plugin rate limit |
| `plugins.provisioning` | `WEBKIT_PLUGINS_PROVISIONING` | string | `managed` |  | how plugin database roles are provisioned |
| `plugins.strict_env_namespace` | `WEBKIT_PLUGINS_STRICT_ENV_NAMESPACE` | bool | `true` |  | refuse a plugin secret in the env namespace of another plugin |
| `plugins.watchdog.advisory_hold` | `WEBKIT_PLUGINS_WATCHDOG_ADVISORY_HOLD` | duration | `30s` |  | longest advisory lock |
| `plugins.watchdog.enabled` | `WEBKIT_PLUGINS_WATCHDOG_ENABLED` | bool | `true` |  | database watchdog |
| `plugins.watchdog.interval` | `WEBKIT_PLUGINS_WATCHDOG_INTERVAL` | duration | `5s` |  | watchdog interval |
| `plugins.watchdog.max_transaction_age` | `WEBKIT_PLUGINS_WATCHDOG_MAX_TRANSACTION_AGE` | duration | `5m` |  | longest plugin transaction |
| `plugins.workspace.cleanup_interval` | `WEBKIT_PLUGINS_WORKSPACE_CLEANUP_INTERVAL` | duration | `10m` |  | cleanup interval |
| `plugins.workspace.deployment` | `WEBKIT_PLUGINS_WORKSPACE_DEPLOYMENT` | string | dẫn xuất từ `app.name` |  | deployment id of a shared workspace |
| `plugins.workspace.dir` | `WEBKIT_PLUGINS_WORKSPACE_DIR` | string | `<TMPDIR>/webkit-plugin-workspaces` |  | workspace directory |
| `plugins.workspace.max_file_mb` | `WEBKIT_PLUGINS_WORKSPACE_MAX_FILE_MB` | int | `0` |  | largest workspace file |
| `plugins.workspace.quota_mb` | `WEBKIT_PLUGINS_WORKSPACE_QUOTA_MB` | int | `256` |  | workspace quota per plugin |
| `plugins.workspace.ttl` | `WEBKIT_PLUGINS_WORKSPACE_TTL` | duration | `1h` |  | age of removed files |

### policies

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `policies.inactive_lock_days` | `WEBKIT_POLICIES_INACTIVE_LOCK_DAYS` | int | `90` |  | lock idle accounts; 0 off |
| `policies.mfa_required` | `WEBKIT_POLICIES_MFA_REQUIRED` | bool | `true` |  | require MFA |
| `policies.personal_token_max_days` | `WEBKIT_POLICIES_PERSONAL_TOKEN_MAX_DAYS` | int | `90` |  | longest personal token |
| `policies.sa_token_max_days` | `WEBKIT_POLICIES_SA_TOKEN_MAX_DAYS` | int | `365` |  | longest service account token |
| `policies.session_absolute` | `WEBKIT_POLICIES_SESSION_ABSOLUTE` | duration | `12h` |  | session absolute timeout |
| `policies.session_idle` | `WEBKIT_POLICIES_SESSION_IDLE` | duration | `30m` |  | session idle timeout |
| `policies.unused_token_days` | `WEBKIT_POLICIES_UNUSED_TOKEN_DAYS` | int | `90` |  | report idle tokens; 0 off |

### privacy

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `privacy.notice` | `WEBKIT_PRIVACY_NOTICE` | bool | `true` |  | privacy notice gate |

### redis

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `redis.prefix` | `WEBKIT_REDIS_PREFIX` | string | `wk:<app.name>:<app.deploy_env>:` |  | key prefix; default wk:\<app.name>:\<app.deploy_env>: |
| `redis.principal_cache` | `WEBKIT_REDIS_PRINCIPAL_CACHE` | bool | `true` |  | cache principals in Redis |
| `redis.url` | `WEBKIT_REDIS_URL` | string |  | khi `serve` | Redis URL (env only) |

### server

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `server.ops_addr` | `WEBKIT_SERVER_OPS_ADDR` | string | `:9090` |  | address of /metrics and /readyz; - shares http.addr |
| `server.request_timeout` | `WEBKIT_SERVER_REQUEST_TIMEOUT` | duration | `30s` |  | deadline of an API request |
| `server.shutdown_delay` | `WEBKIT_SERVER_SHUTDOWN_DELAY` | duration | `0s` |  | wait before closing listeners |
| `server.trusted_proxies` | `WEBKIT_SERVER_TRUSTED_PROXIES` | list |  |  | CIDRs or IPs allowed to set X-Forwarded-For |

### smtp

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `smtp.allowed_hosts` | `WEBKIT_SMTP_ALLOWED_HOSTS` | list |  |  | SMTP hosts an admin may configure |
| `smtp.from` | `WEBKIT_SMTP_FROM` | string |  |  | sender address |
| `smtp.url` | `WEBKIT_SMTP_URL` | string |  |  | SMTP URL (env only) |

### sso

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `sso.allowed_domains` | `WEBKIT_SSO_ALLOWED_DOMAINS` | list |  |  | e-mail domains of jit provisioning |
| `sso.break_glass_users` | `WEBKIT_SSO_BREAK_GLASS_USERS` | list |  |  | emergency accounts |
| `sso.mfa_amr_values` | `WEBKIT_SSO_MFA_AMR_VALUES` | list | `mfa,otp,hwk` |  | amr values counted as MFA |
| `sso.mfa_source` | `WEBKIT_SSO_MFA_SOURCE` | string | `app` |  | app or idp |
| `sso.mode` | `WEBKIT_SSO_MODE` | string | `off` |  | off, optional or enforced |
| `sso.provider_ids` | `WEBKIT_SSO_PROVIDER_IDS` | list |  |  | legacy form of sso.providers |
| `sso.providers` | chỉ `webkit.yaml` | list |  |  | identity providers |
| `sso.provisioning` | `WEBKIT_SSO_PROVISIONING` | string | `invite_only` |  | invite_only or jit |
| `sso.rp_logout` | `WEBKIT_SSO_RP_LOGOUT` | bool | `true` |  | log out at the identity provider too |
| `sso.scim_grantable_permissions` | `WEBKIT_SSO_SCIM_GRANTABLE_PERMISSIONS` | list |  |  | permissions SCIM may grant |

### storage

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `storage.backend` | `WEBKIT_STORAGE_BACKEND` | string | `db` |  | db or s3 |
| `storage.max_object_mb` | `WEBKIT_STORAGE_MAX_OBJECT_MB` | int | `100` |  | ceiling of an object |
| `storage.max_objects` | `WEBKIT_STORAGE_MAX_OBJECTS` | int | `100000` |  | ceiling of objects per namespace |
| `storage.max_quota_mb` | `WEBKIT_STORAGE_MAX_QUOTA_MB` | int | `10240` |  | ceiling of a namespace quota |
| `storage.orphan_gc.limit` | `WEBKIT_STORAGE_ORPHAN_GC_LIMIT` | int | `500` |  | objects per run |
| `storage.orphan_gc.schedule` | `WEBKIT_STORAGE_ORPHAN_GC_SCHEDULE` | string | `*/15 * * * *` |  | cron schedule |
| `storage.orphan_gc.timeout` | `WEBKIT_STORAGE_ORPHAN_GC_TIMEOUT` | duration | `2m` |  | timeout per run |
| `storage.pending_ttl` | `WEBKIT_STORAGE_PENDING_TTL` | duration | `1h` |  | age of abandoned uploads |
| `storage.s3.access_key_id` | `WEBKIT_STORAGE_S3_ACCESS_KEY_ID` | string |  |  | S3 access key (env only) |
| `storage.s3.bucket` | `WEBKIT_STORAGE_S3_BUCKET` | string |  |  | S3 bucket |
| `storage.s3.endpoint` | `WEBKIT_STORAGE_S3_ENDPOINT` | string |  |  | S3 endpoint |
| `storage.s3.prefix` | `WEBKIT_STORAGE_S3_PREFIX` | string |  |  | object name prefix |
| `storage.s3.region` | `WEBKIT_STORAGE_S3_REGION` | string | `us-east-1` |  | S3 region |
| `storage.s3.secret_access_key` | `WEBKIT_STORAGE_S3_SECRET_ACCESS_KEY` | string |  |  | S3 secret key (env only) |
| `storage.s3.virtual_host` | `WEBKIT_STORAGE_S3_VIRTUAL_HOST` | bool | `false` |  | virtual host style URLs |
| `storage.scan.clamav_addr` | `WEBKIT_STORAGE_SCAN_CLAMAV_ADDR` | string |  |  | clamd host:port |
| `storage.scan.timeout` | `WEBKIT_STORAGE_SCAN_TIMEOUT` | duration | `1m` |  | scan timeout |

### tls

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `tls.cert_file` | `WEBKIT_TLS_CERT_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | server certificate of the direct HTTPS listener (thử nghiệm) |
| `tls.key_file` | `WEBKIT_TLS_KEY_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | key of tls.cert_file (thử nghiệm) |

## TLS trực tiếp và CA máy (thử nghiệm)

`tls.cert_file`, `tls.key_file`, `machine_ca.file` và `machine_ca.key_file` phục vụ capability `machine_tx`.

- Giá trị là đường dẫn tệp, không phải nội dung khoá.
- Đặt cả bốn hoặc bỏ cả bốn. Đặt một phần, hoặc trỏ tới tệp không đọc được, thì app từ chối khởi động.
- Bỏ cả bốn thì app giữ listener HTTP. Đặt cả bốn thì listener là HTTPS (TLS 1.3).

Cách triển khai: [human-transaction-authorization.md](../architecture/human-transaction-authorization.md#machine-enrollment-and-authorization). Nâng cấp: [upgrading.md](../guides/upgrading.md#migration-cần-chú-ý).

## Key được chấp nhận nhưng không có tác dụng

| Key | Env | Ghi chú |
|---|---|---|
| `http.max_body_bytes` | `WEBKIT_HTTP_MAX_BODY_BYTES` | the JSON body limit is fixed at 1 MiB |
| `observability.tracing.enabled` | `WEBKIT_OBSERVABILITY_TRACING_ENABLED` | set observability.tracing |
| `observability.tracing.endpoint` | `WEBKIT_OBSERVABILITY_TRACING_ENDPOINT` | set observability.otlp_endpoint |
| `seed.roles` | `WEBKIT_SEED_ROLES` | roles are not seeded from the configuration |

## Key có tên do bạn đặt

Các key này không nằm trong các bảng trên.

| Tiền tố | Dùng cho | Env |
|---|---|---|
| `modules.<name>.*` | Cấu hình riêng của module và dự án | `WEBKIT_MODULES_<NAME>_<KEY>` |
| `features.<name>` | Cờ tính năng của dự án (bool) | `WEBKIT_FEATURES_<NAME>`, khi cờ đã có trong `webkit.yaml` |
| `plugins.integrations.<id>` | Hồ sơ tích hợp mà plugin được dùng | chỉ `webkit.yaml` |
| `sso.providers[]` | Nhà cung cấp danh tính, gồm các trường `id`, `name`, `issuer`, `client_id`, `client_auth`, `client_key_id`, `scopes`, `group_claim`, `accept_amr`, `accept_acr`, `ip_ranges` | khoá bí mật của client: `WEBKIT_SSO_<ID>_CLIENT_KEY` |

Biến `WEBKIT_CONFIG` chọn tệp cấu hình (mặc định `./webkit.yaml`).
