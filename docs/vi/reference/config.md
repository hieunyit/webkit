<!-- Code generated from go/platform/config/keys.go by "make gen-config-docs". DO NOT EDIT. -->

# Tham chiếu cấu hình

Các key mà framework đọc từ `webkit.yaml` và từ biến môi trường. Thứ tự ưu tiên: mặc định, rồi `webkit.yaml`, rồi env.

- Env của một key là `WEBKIT_<KEY>`, viết hoa, dấu chấm đổi thành `_`.
- Key ghi "chỉ env" là bí mật: đặt nó trong `webkit.yaml` làm app từ chối khởi động.
- Kiểu `list` là danh sách YAML, hoặc chuỗi phân cách bằng dấu phẩy trong env. Kiểu `duration` viết như `30s`, `5m`, `12h`.
- Cột "Bắt buộc" để trống nghĩa là key có thể bỏ qua.
- Key lạ, key chết, giá trị sai kiểu và `WEBKIT_KEYS_PAGE_TOKEN` ngắn làm app từ chối khởi động vì `config.strict` mặc định `true`. Phạm vi: không kiểm key lạ và biến lạ dưới `modules.`, `features.`, `plugins.integrations.`, `sso.providers.` (cùng các tiền tố env tương ứng), và tắt hẳn phần này khi `config.warn_unknown: false`; key chết chỉ bị báo khi có giá trị khác rỗng hoặc 0. `config.strict: false` chỉ ghi cảnh báo, dùng tạm trong giai đoạn chuyển ([runbook](../runbook.md)); riêng ở production, khoá page token ngắn vẫn làm app từ chối khởi động.

## Key

### chung

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `default_locale` | `WEBKIT_DEFAULT_LOCALE` | string | `vi` |  | ngôn ngữ dùng khi người dùng chưa chọn |
| `locales` | `WEBKIT_LOCALES` | list | `vi,en` |  | các ngôn ngữ được hỗ trợ |

### api

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `api.validate_requests` | `WEBKIT_API_VALIDATE_REQUESTS` | string | `log` ở production, `enforce` ở nơi khác |  | off, log hoặc enforce |

### app

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `app.base_url` | `WEBKIT_APP_BASE_URL` | string |  | luôn | URL gốc công khai (bắt buộc) |
| `app.deploy_env` | `WEBKIT_APP_DEPLOY_ENV` | string | `production` |  | production, staging, test, ci, local, development hoặc dev |
| `app.name` | `WEBKIT_APP_NAME` | string |  | luôn | tên ứng dụng (bắt buộc) |
| `app.security_contact` | `WEBKIT_APP_SECURITY_CONTACT` | string |  |  | địa chỉ liên hệ ghi trong /.well-known/security.txt |
| `app.token_prefix` | `WEBKIT_APP_TOKEN_PREFIX` | string | 3 chữ cái đầu của `app.name` |  | tiền tố của API token; mặc định là 3 chữ cái đầu của app.name |

### audit

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `audit.forward` | `WEBKIT_AUDIT_FORWARD` | string |  |  | stdout hoặc một đích http(s) |
| `audit.forward_auth_env` | `WEBKIT_AUDIT_FORWARD_AUTH_ENV` | string | `WEBKIT_AUDIT_FORWARD_AUTH` |  | biến env chứa thông tin xác thực |
| `audit.forward_auth_header` | `WEBKIT_AUDIT_FORWARD_AUTH_HEADER` | string | `Authorization` |  | header mang thông tin xác thực |
| `audit.forward_batch_size` | `WEBKIT_AUDIT_FORWARD_BATCH_SIZE` | int | `100` |  | số sự kiện mỗi request |
| `audit.forward_ca_file` | `WEBKIT_AUDIT_FORWARD_CA_FILE` | string |  |  | bộ CA bổ sung |
| `audit.forward_include_pii` | `WEBKIT_AUDIT_FORWARD_INCLUDE_PII` | bool | `false` |  | kèm dữ liệu cá nhân trong sự kiện chuyển đi |
| `audit.forward_max_attempts` | `WEBKIT_AUDIT_FORWARD_MAX_ATTEMPTS` | int | `10` |  | số lần thử trước khi đưa vào dead letter |
| `audit.forward_timeout` | `WEBKIT_AUDIT_FORWARD_TIMEOUT` | duration | `10s` |  | thời hạn mỗi lần thử |
| `audit.forward_tls_verify` | `WEBKIT_AUDIT_FORWARD_TLS_VERIFY` | bool | `true` |  | kiểm chứng chỉ của đích |
| `audit.retention_months` | `WEBKIT_AUDIT_RETENTION_MONTHS` | int | `12` |  | thời gian lưu audit (tháng) |
| `audit.tamper_evidence` | `WEBKIT_AUDIT_TAMPER_EVIDENCE` | string | `none` |  | none hoặc hash_chain (chuỗi hash audit); nếu không đặt ở production, app cảnh báo lúc khởi động rằng chuỗi đang tắt |

### brand

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `brand.logo` | `WEBKIT_BRAND_LOGO` | string |  |  | đường dẫn hoặc URL của logo |
| `brand.primary` | `WEBKIT_BRAND_PRIMARY` | string |  |  | màu chính, dạng hex |

### config

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `config.strict` | `WEBKIT_CONFIG_STRICT` | bool | `true` |  | mọi cảnh báo cấu hình đều làm app không khởi động; false chỉ ghi log (lối thoát tạm khi chuyển đổi; keys.page_token ngắn vẫn làm app từ chối khởi động ở production) |
| `config.warn_unknown` | `WEBKIT_CONFIG_WARN_UNKNOWN` | bool | `true` |  | cảnh báo key lạ và biến WEBKIT_\* lạ |

### db

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `db.allow_overcommit` | `WEBKIT_DB_ALLOW_OVERCOMMIT` | bool | `false` |  | vẫn khởi động khi ngân sách kết nối vượt max_connections |
| `db.expected_replicas` | `WEBKIT_DB_EXPECTED_REPLICAS` | int | `1` |  | số pod giả định khi tính ngân sách kết nối |
| `db.health_check_period` | `WEBKIT_DB_HEALTH_CHECK_PERIOD` | duration | `1m` |  | chu kỳ kiểm tra sức khoẻ của pool |
| `db.listen_url` | `WEBKIT_DB_LISTEN_URL` | string |  |  | DSN trực tiếp cho LISTEN (chỉ env) |
| `db.max_conn_idle_time` | `WEBKIT_DB_MAX_CONN_IDLE_TIME` | duration | `5m` |  | thời gian giữ kết nối rảnh |
| `db.max_conn_lifetime` | `WEBKIT_DB_MAX_CONN_LIFETIME` | duration | `30m` |  | tuổi thọ của kết nối |
| `db.max_conns` | `WEBKIT_DB_MAX_CONNS` | int | `10` |  | cỡ pool mỗi pod |
| `db.migrate_lock_timeout` | `WEBKIT_DB_MIGRATE_LOCK_TIMEOUT` | duration | `5s` |  | thời gian chờ khoá của migration |
| `db.migrate_url` | `WEBKIT_DB_MIGRATE_URL` | string |  |  | DSN của role migrate (chỉ env) |
| `db.min_conns` | `WEBKIT_DB_MIN_CONNS` | int | `0` |  | số kết nối rảnh luôn giữ |
| `db.privacy_url` | `WEBKIT_DB_PRIVACY_URL` | string |  |  | DSN của role privacy (chỉ env) |
| `db.query_exec_mode` | `WEBKIT_DB_QUERY_EXEC_MODE` | string | `cache_statement` |  | chế độ thực thi truy vấn của pgx |
| `db.reserved_conns` | `WEBKIT_DB_RESERVED_CONNS` | int | `3` |  | số kết nối chừa ngoài ngân sách |
| `db.statement_timeout` | `WEBKIT_DB_STATEMENT_TIMEOUT` | duration | `10s` |  | thời hạn của câu lệnh |
| `db.url` | `WEBKIT_DB_URL` | string |  | luôn (`migrate` và `partitions` nhận `db.migrate_url` thay thế; `migrate --plugin-sql` không cần) | DSN PostgreSQL (chỉ env) |

### events

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `events.concurrency` | `WEBKIT_EVENTS_CONCURRENCY` | int | `1` |  | số dispatcher event mỗi pod; chỉ subscription unordered chạy song song với nhau |

### features

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `features.api_tokens` | `WEBKIT_FEATURES_API_TOKENS` | bool | `true` |  | cờ tính năng |
| `features.csv_import` | `WEBKIT_FEATURES_CSV_IMPORT` | bool | `true` |  | cờ tính năng |
| `features.custom_roles` | `WEBKIT_FEATURES_CUSTOM_ROLES` | bool | `true` |  | cờ tính năng |
| `features.inbox` | `WEBKIT_FEATURES_INBOX` | bool | `true` |  | cờ tính năng |
| `features.saved_filters` | `WEBKIT_FEATURES_SAVED_FILTERS` | bool | `true` |  | cờ tính năng |
| `features.scim` | `WEBKIT_FEATURES_SCIM` | bool | `false` |  | cờ tính năng |
| `features.service_accounts` | `WEBKIT_FEATURES_SERVICE_ACCOUNTS` | bool | `true` |  | cờ tính năng |
| `features.sso_group_mapping` | `WEBKIT_FEATURES_SSO_GROUP_MAPPING` | bool | `false` |  | cờ tính năng |
| `features.webauthn` | `WEBKIT_FEATURES_WEBAUTHN` | bool | `true` |  | cờ tính năng |

### http

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `http.addr` | `WEBKIT_HTTP_ADDR` | string | `:8080` |  | địa chỉ lắng nghe |
| `http.read_header_timeout` | `WEBKIT_HTTP_READ_HEADER_TIMEOUT` | duration | `10s` |  | thời hạn đọc header HTTP |
| `http.read_timeout` | `WEBKIT_HTTP_READ_TIMEOUT` | duration | `30s` |  | thời hạn đọc request HTTP |
| `http.write_timeout` | `WEBKIT_HTTP_WRITE_TIMEOUT` | duration | `30s` |  | thời hạn ghi phản hồi HTTP |

### jobs

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `jobs.concurrency` | `WEBKIT_JOBS_CONCURRENCY` | int | `4` |  | số worker job mỗi pod |
| `jobs.handler_timeout` | `WEBKIT_JOBS_HANDLER_TIMEOUT` | duration | `0` |  | thời hạn mặc định của handler job và event; 0 = không có (handler có thể tự đặt) |
| `jobs.lease_duration` | `WEBKIT_JOBS_LEASE_DURATION` | duration | `5m` |  | thời gian một job đang chạy được giữ khi chưa gia hạn (gia hạn sau mỗi một phần ba khi handler còn chạy); worker dừng thì job được worker khác nhận sau khoảng này; JobHandler.Lease ghi đè giá trị này |
| `jobs.redis_dispatch_claim_timeout` | `WEBKIT_JOBS_REDIS_DISPATCH_CLAIM_TIMEOUT` | duration | `5s` |  | đường Redis: lượt giữ để publish chưa được xác nhận trong khoảng này (dispatcher đã dừng) thì pod khác nhận lại; không vượt quá jobs.redis_redispatch_after; đồng hồ các pod phải lệch nhau ít hơn khoảng này, nếu không một job có thể được publish hai lần (vẫn chỉ chạy một lần) |
| `jobs.redis_redispatch_after` | `WEBKIT_JOBS_REDIS_REDISPATCH_AFTER` | duration | `1m` |  | đường Redis: job đã publish vào stream mà vẫn nằm trong hàng đợi sau khoảng này thì được publish lại |
| `jobs.unregistered_fail_after` | `WEBKIT_JOBS_UNREGISTERED_FAIL_AFTER` | duration | `24h` |  | worker nhận phải job hoặc event mà bản build của nó không đăng ký thì trả lại, không tốn lượt thử, để replica khác chạy (rolling update, plugin thiếu trên một pod); việc bị trả lại suốt khoảng này mà không replica nào chạy thì bị đánh dấu thất bại (mã unregistered_job hoặc unregistered_subscription), trừ khi plugin của nó vẫn được cài; giá trị dưới 1h được nâng lên 1h |

### keys

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `keys.audit_hmac` | `WEBKIT_KEYS_AUDIT_HMAC` | string |  | khi `audit.tamper_evidence` khác `none` | khoá HMAC của audit (chỉ env) |
| `keys.audit_hmac_previous` | `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` | string |  |  | các khoá HMAC cũ của audit (chỉ env) |
| `keys.csrf` | `WEBKIT_KEYS_CSRF` | string |  | khi `serve` | keyring của token CSRF (chỉ env) |
| `keys.job_seal` | `WEBKIT_KEYS_JOB_SEAL` | string |  |  | keyring của payload job (chỉ env) |
| `keys.page_token` | `WEBKIT_KEYS_PAGE_TOKEN` | string |  | production | bí mật ký page token và link tải xuống (chỉ env) |
| `keys.sso_cookie` | `WEBKIT_KEYS_SSO_COOKIE` | string |  | khi bật SSO | keyring của cookie SSO (chỉ env) |
| `keys.totp` | `WEBKIT_KEYS_TOTP` | string |  | khi `serve` | keyring của secret TOTP (chỉ env) |

### limits

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `limits.api_per_minute` | `WEBKIT_LIMITS_API_PER_MINUTE` | int | `600` |  | giới hạn tần suất API cho mỗi người gọi |
| `limits.bulk_read_flush_interval` | `WEBKIT_LIMITS_BULK_READ_FLUSH_INTERVAL` | duration | `5s` |  | chu kỳ ghi bộ đếm đọc hàng loạt |
| `limits.bulk_read_flush_keys` | `WEBKIT_LIMITS_BULK_READ_FLUSH_KEYS` | int | `500` |  | số người gọi mỗi lần ghi bộ đếm đọc hàng loạt |
| `limits.import_max_mb` | `WEBKIT_LIMITS_IMPORT_MAX_MB` | int | `10` |  | cỡ file import lớn nhất |
| `limits.import_max_rows` | `WEBKIT_LIMITS_IMPORT_MAX_ROWS` | int | `5000` |  | số dòng tối đa mỗi lần import |
| `limits.page_size_max` | `WEBKIT_LIMITS_PAGE_SIZE_MAX` | int | `200` |  | cỡ trang lớn nhất |
| `limits.rate_limit_store` | `WEBKIT_LIMITS_RATE_LIMIT_STORE` | string | `redis` |  | redis, postgres hoặc memory |
| `limits.upload_max_mb` | `WEBKIT_LIMITS_UPLOAD_MAX_MB` | int | max(10, `limits.import_max_mb`) |  | trần body multipart; mặc định max(10, limits.import_max_mb) |

### machine_ca

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `machine_ca.file` | `WEBKIT_MACHINE_CA_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | bộ CA kiểm chứng chỉ client của machine_tx (thử nghiệm) |
| `machine_ca.key_file` | `WEBKIT_MACHINE_CA_KEY_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | khoá ký của CA cho machine_tx (thử nghiệm) |

### migrate

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `migrate.on_start` | `WEBKIT_MIGRATE_ON_START` | bool | `false` |  | chạy migration lúc khởi động |

### observability

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `observability.log_allowlist_extra` | `WEBKIT_OBSERVABILITY_LOG_ALLOWLIST_EXTRA` | list |  |  | các khoá log được giữ thêm ở production |
| `observability.log_level` | `WEBKIT_OBSERVABILITY_LOG_LEVEL` | string | `info` |  | debug, info, warn hoặc error |
| `observability.otlp_endpoint` | `WEBKIT_OBSERVABILITY_OTLP_ENDPOINT` | string |  |  | địa chỉ OTLP |
| `observability.pprof` | `WEBKIT_OBSERVABILITY_PPROF` | bool | `false` |  | phục vụ profile CPU/heap/goroutine/trace, chỉ trên cổng ops (server.ops_addr) |
| `observability.tracing` | `WEBKIT_OBSERVABILITY_TRACING` | string | `false` |  | bool, hoặc một địa chỉ OTLP |

### plugins

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `plugins.approval.dev_auto_approve` | `WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE` | bool | `false` |  | tự duyệt plugin ở lần cài đầu (không bao giờ ở production) |
| `plugins.audit_max_pending` | `WEBKIT_PLUGINS_AUDIT_MAX_PENDING` | int | `10000` |  | số dòng audit chờ tối đa của mỗi plugin |
| `plugins.breaker.auto_recover` | `WEBKIT_PLUGINS_BREAKER_AUTO_RECOVER` | bool | `true` |  | tự phục hồi plugin bị ngắt; false giữ trạng thái ngắt tới khi được bật lại |
| `plugins.breaker.cooldown` | `WEBKIT_PLUGINS_BREAKER_COOLDOWN` | duration | `5m` |  | thời gian chờ đầu tiên trước khi plugin bị ngắt tự phục hồi |
| `plugins.breaker.max_cooldown` | `WEBKIT_PLUGINS_BREAKER_MAX_COOLDOWN` | duration | `1h` |  | trần của thời gian chờ tăng gấp đôi |
| `plugins.breaker.max_recoveries` | `WEBKIT_PLUGINS_BREAKER_MAX_RECOVERIES` | int | `5` |  | số lần ngắt liên tiếp trước khi cần người vận hành |
| `plugins.breaker.reset_after` | `WEBKIT_PLUGINS_BREAKER_RESET_AFTER` | duration | `30m` |  | thời gian chạy ổn định để xoá chuỗi lần ngắt |
| `plugins.breaker.threshold` | `WEBKIT_PLUGINS_BREAKER_THRESHOLD` | int | `20` |  | số lỗi làm cầu dao ngắt |
| `plugins.breaker.window` | `WEBKIT_PLUGINS_BREAKER_WINDOW` | duration | `1m` |  | cửa sổ đếm lỗi của cầu dao |
| `plugins.cache_ttl` | `WEBKIT_PLUGINS_CACHE_TTL` | duration | `30s` |  | thời gian cache trạng thái plugin |
| `plugins.db_pool_idle_time` | `WEBKIT_PLUGINS_DB_POOL_IDLE_TIME` | duration | `2m` |  | thời gian giữ kết nối rảnh của plugin |
| `plugins.init_timeout` | `WEBKIT_PLUGINS_INIT_TIMEOUT` | duration | `30s` |  | thời hạn Init của plugin |
| `plugins.max_concurrency` | `WEBKIT_PLUGINS_MAX_CONCURRENCY` | int | `256` |  | trần số request đồng thời của plugin |
| `plugins.max_db_pool` | `WEBKIT_PLUGINS_MAX_DB_POOL` | int | `8` |  | trần pool của một plugin |
| `plugins.max_idle_in_transaction_timeout` | `WEBKIT_PLUGINS_MAX_IDLE_IN_TRANSACTION_TIMEOUT` | duration | `1m` |  | trần thời gian plugin để rảnh trong transaction |
| `plugins.max_lock_timeout` | `WEBKIT_PLUGINS_MAX_LOCK_TIMEOUT` | duration | `10s` |  | trần lock_timeout của plugin |
| `plugins.max_pods` | `WEBKIT_PLUGINS_MAX_PODS` | int | `10` |  | số pod mở pool plugin |
| `plugins.max_rate_limit` | `WEBKIT_PLUGINS_MAX_RATE_LIMIT` | int | `5000` |  | trần giới hạn tần suất của plugin |
| `plugins.provisioning` | `WEBKIT_PLUGINS_PROVISIONING` | string | `managed` |  | cách tạo role database của plugin |
| `plugins.strict_env_namespace` | `WEBKIT_PLUGINS_STRICT_ENV_NAMESPACE` | bool | `true` |  | từ chối bí mật của plugin nằm trong namespace env của plugin khác |
| `plugins.watchdog.advisory_hold` | `WEBKIT_PLUGINS_WATCHDOG_ADVISORY_HOLD` | duration | `30s` |  | thời gian giữ advisory lock lâu nhất |
| `plugins.watchdog.enabled` | `WEBKIT_PLUGINS_WATCHDOG_ENABLED` | bool | `true` |  | bật watchdog database |
| `plugins.watchdog.interval` | `WEBKIT_PLUGINS_WATCHDOG_INTERVAL` | duration | `5s` |  | chu kỳ của watchdog |
| `plugins.watchdog.max_transaction_age` | `WEBKIT_PLUGINS_WATCHDOG_MAX_TRANSACTION_AGE` | duration | `5m` |  | transaction dài nhất của plugin |
| `plugins.workspace.cleanup_interval` | `WEBKIT_PLUGINS_WORKSPACE_CLEANUP_INTERVAL` | duration | `10m` |  | chu kỳ dọn dẹp |
| `plugins.workspace.deployment` | `WEBKIT_PLUGINS_WORKSPACE_DEPLOYMENT` | string | dẫn xuất từ `app.name` |  | id bản triển khai của workspace dùng chung |
| `plugins.workspace.dir` | `WEBKIT_PLUGINS_WORKSPACE_DIR` | string | `<TMPDIR>/webkit-plugin-workspaces` |  | thư mục workspace |
| `plugins.workspace.max_file_mb` | `WEBKIT_PLUGINS_WORKSPACE_MAX_FILE_MB` | int | `0` |  | cỡ file lớn nhất trong workspace |
| `plugins.workspace.quota_mb` | `WEBKIT_PLUGINS_WORKSPACE_QUOTA_MB` | int | `256` |  | quota workspace của mỗi plugin |
| `plugins.workspace.ttl` | `WEBKIT_PLUGINS_WORKSPACE_TTL` | duration | `1h` |  | tuổi của file bị xoá |

### policies

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `policies.inactive_lock_days` | `WEBKIT_POLICIES_INACTIVE_LOCK_DAYS` | int | `90` |  | khoá tài khoản không hoạt động; 0 là tắt |
| `policies.mfa_required` | `WEBKIT_POLICIES_MFA_REQUIRED` | bool | `true` |  | bắt buộc MFA |
| `policies.personal_token_max_days` | `WEBKIT_POLICIES_PERSONAL_TOKEN_MAX_DAYS` | int | `90` |  | hạn dài nhất của token cá nhân |
| `policies.sa_token_max_days` | `WEBKIT_POLICIES_SA_TOKEN_MAX_DAYS` | int | `365` |  | hạn dài nhất của token service account |
| `policies.session_absolute` | `WEBKIT_POLICIES_SESSION_ABSOLUTE` | duration | `12h` |  | thời hạn tuyệt đối của phiên |
| `policies.session_idle` | `WEBKIT_POLICIES_SESSION_IDLE` | duration | `30m` |  | thời hạn phiên khi không hoạt động |
| `policies.step_up` | `WEBKIT_POLICIES_STEP_UP` | bool | `false` |  | hỏi lại mã MFA trước thao tác quản trị (hiệu lực 15 phút) |
| `policies.unused_token_days` | `WEBKIT_POLICIES_UNUSED_TOKEN_DAYS` | int | `90` |  | báo token không dùng; 0 là tắt |

### privacy

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `privacy.notice` | `WEBKIT_PRIVACY_NOTICE` | bool | `true` |  | bắt xác nhận thông báo quyền riêng tư |

### redis

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `redis.prefix` | `WEBKIT_REDIS_PREFIX` | string | `wk:<app.name>:<app.deploy_env>:` |  | tiền tố key; mặc định wk:\<app.name>:\<app.deploy_env>: |
| `redis.principal_cache` | `WEBKIT_REDIS_PRINCIPAL_CACHE` | bool | `true` |  | cache người gọi trong Redis |
| `redis.url` | `WEBKIT_REDIS_URL` | string |  | khi `serve` | URL của Redis (chỉ env) |

### server

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `server.ops_addr` | `WEBKIT_SERVER_OPS_ADDR` | string | `:9090` |  | địa chỉ của /metrics và /readyz; - là dùng chung http.addr |
| `server.request_timeout` | `WEBKIT_SERVER_REQUEST_TIMEOUT` | duration | `30s` |  | thời hạn của một request API |
| `server.shutdown_delay` | `WEBKIT_SERVER_SHUTDOWN_DELAY` | duration | `0s` |  | thời gian chờ trước khi đóng listener |
| `server.trusted_proxies` | `WEBKIT_SERVER_TRUSTED_PROXIES` | list |  |  | CIDR hoặc IP được phép đặt X-Forwarded-For |

### smtp

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `smtp.allowed_hosts` | `WEBKIT_SMTP_ALLOWED_HOSTS` | list |  |  | các máy chủ SMTP mà admin được cấu hình |
| `smtp.from` | `WEBKIT_SMTP_FROM` | string |  |  | địa chỉ người gửi |
| `smtp.url` | `WEBKIT_SMTP_URL` | string |  |  | URL của SMTP (chỉ env) |

### sso

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `sso.allowed_domains` | `WEBKIT_SSO_ALLOWED_DOMAINS` | list |  |  | miền email được tạo tài khoản kiểu jit |
| `sso.break_glass_users` | `WEBKIT_SSO_BREAK_GLASS_USERS` | list |  |  | tài khoản khẩn cấp |
| `sso.mfa_amr_values` | `WEBKIT_SSO_MFA_AMR_VALUES` | list | `mfa,otp,hwk` |  | các giá trị amr được tính là MFA |
| `sso.mfa_source` | `WEBKIT_SSO_MFA_SOURCE` | string | `app` |  | app hoặc idp |
| `sso.mode` | `WEBKIT_SSO_MODE` | string | `off` |  | off, optional hoặc enforced |
| `sso.provider_ids` | `WEBKIT_SSO_PROVIDER_IDS` | list |  |  | dạng cũ của sso.providers |
| `sso.providers` | chỉ `webkit.yaml` | list |  |  | các nhà cung cấp danh tính |
| `sso.provisioning` | `WEBKIT_SSO_PROVISIONING` | string | `invite_only` |  | invite_only hoặc jit |
| `sso.rp_logout` | `WEBKIT_SSO_RP_LOGOUT` | bool | `true` |  | đăng xuất cả ở nhà cung cấp danh tính |
| `sso.scim_grantable_permissions` | `WEBKIT_SSO_SCIM_GRANTABLE_PERMISSIONS` | list |  |  | các quyền SCIM được cấp |

### storage

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `storage.backend` | `WEBKIT_STORAGE_BACKEND` | string | `db` |  | db hoặc s3 |
| `storage.max_object_mb` | `WEBKIT_STORAGE_MAX_OBJECT_MB` | int | `100` |  | trần cỡ một object |
| `storage.max_objects` | `WEBKIT_STORAGE_MAX_OBJECTS` | int | `100000` |  | trần số object mỗi namespace |
| `storage.max_quota_mb` | `WEBKIT_STORAGE_MAX_QUOTA_MB` | int | `10240` |  | trần quota của một namespace |
| `storage.orphan_gc.limit` | `WEBKIT_STORAGE_ORPHAN_GC_LIMIT` | int | `500` |  | số object mỗi lần chạy |
| `storage.orphan_gc.schedule` | `WEBKIT_STORAGE_ORPHAN_GC_SCHEDULE` | string | `*/15 * * * *` |  | lịch cron |
| `storage.orphan_gc.timeout` | `WEBKIT_STORAGE_ORPHAN_GC_TIMEOUT` | duration | `2m` |  | thời hạn mỗi lần chạy |
| `storage.pending_ttl` | `WEBKIT_STORAGE_PENDING_TTL` | duration | `1h` |  | tuổi của upload bị bỏ dở |
| `storage.s3.access_key_id` | `WEBKIT_STORAGE_S3_ACCESS_KEY_ID` | string |  |  | access key của S3 (chỉ env) |
| `storage.s3.bucket` | `WEBKIT_STORAGE_S3_BUCKET` | string |  |  | bucket S3 |
| `storage.s3.endpoint` | `WEBKIT_STORAGE_S3_ENDPOINT` | string |  |  | địa chỉ S3 |
| `storage.s3.prefix` | `WEBKIT_STORAGE_S3_PREFIX` | string |  |  | tiền tố tên object |
| `storage.s3.region` | `WEBKIT_STORAGE_S3_REGION` | string | `us-east-1` |  | vùng S3 |
| `storage.s3.secret_access_key` | `WEBKIT_STORAGE_S3_SECRET_ACCESS_KEY` | string |  |  | secret key của S3 (chỉ env) |
| `storage.s3.virtual_host` | `WEBKIT_STORAGE_S3_VIRTUAL_HOST` | bool | `false` |  | URL kiểu virtual host |
| `storage.scan.clamav_addr` | `WEBKIT_STORAGE_SCAN_CLAMAV_ADDR` | string |  |  | host:port của clamd |
| `storage.scan.timeout` | `WEBKIT_STORAGE_SCAN_TIMEOUT` | duration | `1m` |  | thời hạn quét |

### tls

| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |
|---|---|---|---|---|---|
| `tls.cert_file` | `WEBKIT_TLS_CERT_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | chứng chỉ server của listener HTTPS trực tiếp (thử nghiệm) |
| `tls.key_file` | `WEBKIT_TLS_KEY_FILE` | string |  | khi đặt một trong bốn khoá TLS máy | khoá của tls.cert_file (thử nghiệm) |

## TLS trực tiếp và CA máy (thử nghiệm)

`tls.cert_file`, `tls.key_file`, `machine_ca.file` và `machine_ca.key_file` phục vụ capability `machine_tx`.

- Giá trị là đường dẫn tệp, không phải nội dung khoá.
- Đặt cả bốn hoặc bỏ cả bốn. Đặt một phần, hoặc trỏ tới tệp không đọc được, thì app từ chối khởi động.
- Bỏ cả bốn thì app giữ listener HTTP. Đặt cả bốn thì listener là HTTPS (TLS 1.3).

Cách triển khai: [human-transaction-authorization.md](../../architecture/human-transaction-authorization.md#machine-enrollment-and-authorization). Nâng cấp: [upgrading.md](../guides/upgrading.md#migration-cần-chú-ý).

## Key được chấp nhận nhưng không có tác dụng

| Key | Env | Ghi chú |
|---|---|---|
| `http.max_body_bytes` | `WEBKIT_HTTP_MAX_BODY_BYTES` | giới hạn body JSON cố định ở 1 MiB |
| `observability.tracing.enabled` | `WEBKIT_OBSERVABILITY_TRACING_ENABLED` | dùng observability.tracing |
| `observability.tracing.endpoint` | `WEBKIT_OBSERVABILITY_TRACING_ENDPOINT` | dùng observability.otlp_endpoint |
| `seed.roles` | `WEBKIT_SEED_ROLES` | role không được seed từ cấu hình |

## Key có tên do bạn đặt

Các key này không nằm trong các bảng trên.

| Tiền tố | Dùng cho | Env |
|---|---|---|
| `modules.<name>.*` | Cấu hình riêng của module và dự án | `WEBKIT_MODULES_<NAME>_<KEY>` |
| `features.<name>` | Cờ tính năng của dự án (bool) | `WEBKIT_FEATURES_<NAME>`, khi cờ đã có trong `webkit.yaml` |
| `plugins.integrations.<id>` | Hồ sơ tích hợp mà plugin được dùng | chỉ `webkit.yaml` |
| `sso.providers[]` | Nhà cung cấp danh tính, gồm các trường `id`, `name`, `issuer`, `client_id`, `client_auth`, `client_key_id`, `scopes`, `group_claim`, `accept_amr`, `accept_acr`, `ip_ranges` | khoá bí mật của client: `WEBKIT_SSO_<ID>_CLIENT_KEY` |

Biến `WEBKIT_CONFIG` chọn tệp cấu hình (mặc định `./webkit.yaml`).
