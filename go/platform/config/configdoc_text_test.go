package config

// The prose of docs/{en,vi}/reference/config.md, see configdoc_test.go.

var configDocEN = configDocLang{
	header: `<!-- Code generated from go/platform/config/keys.go by "make gen-config-docs". DO NOT EDIT. -->

# Configuration reference

The keys the framework reads from ` + "`" + `webkit.yaml` + "`" + ` and from environment variables. Precedence: the default, then ` + "`" + `webkit.yaml` + "`" + `, then the env.

- The env variable of a key is ` + "`" + `WEBKIT_<KEY>` + "`" + `, in upper case, with dots replaced by ` + "`" + `_` + "`" + `.
- A key marked "env only" is a secret: putting it in ` + "`" + `webkit.yaml` + "`" + ` makes the app refuse to start.
- The type ` + "`" + `list` + "`" + ` is a YAML list, or a comma-separated string in the env. The type ` + "`" + `duration` + "`" + ` is written like ` + "`" + `30s` + "`" + `, ` + "`" + `5m` + "`" + `, ` + "`" + `12h` + "`" + `.
- An empty "Required" cell means the key may be left out.
- Unknown keys, dead keys, values of the wrong type and a short ` + "`" + `WEBKIT_KEYS_PAGE_TOKEN` + "`" + ` make the app refuse to start, because ` + "`" + `config.strict` + "`" + ` defaults to ` + "`" + `true` + "`" + `. Scope: unknown keys and variables under ` + "`" + `modules.` + "`" + `, ` + "`" + `features.` + "`" + `, ` + "`" + `plugins.integrations.` + "`" + `, ` + "`" + `sso.providers.` + "`" + ` (and the matching env prefixes) are not checked, and ` + "`" + `config.warn_unknown: false` + "`" + ` turns that part off; a dead key is reported only when its value is not empty or 0. ` + "`" + `config.strict: false` + "`" + ` only logs warnings and is meant for a transition ([runbook](../runbook.md)); in production a short page token key still makes the app refuse to start.

## Keys
`,
	general:      "general",
	columns:      "| Key | Env | Type | Default | Required | Description |",
	yamlOnly:     "`webkit.yaml` only",
	experimental: " (experimental)",
	required: map[string]string{
		"app.name":            "always",
		"app.base_url":        "always",
		"db.url":              "always (`migrate` and `partitions` take `db.migrate_url` instead; `migrate --plugin-sql` does not need it)",
		"redis.url":           "for `serve`",
		"keys.totp":           "for `serve`",
		"keys.csrf":           "for `serve`",
		"keys.page_token":     "production",
		"keys.sso_cookie":     "when SSO is on",
		"keys.audit_hmac":     "when `audit.tamper_evidence` is not `none`",
		"tls.cert_file":       "when any of the four machine TLS keys is set",
		"tls.key_file":        "when any of the four machine TLS keys is set",
		"machine_ca.file":     "when any of the four machine TLS keys is set",
		"machine_ca.key_file": "when any of the four machine TLS keys is set",
	},
	// Defaults the code computes, so KeySpec.Default is empty.
	computed: map[string]string{
		"api.validate_requests":        "`log` in production, `enforce` elsewhere",
		"app.token_prefix":             "first 3 letters of `app.name`",
		"limits.upload_max_mb":         "max(10, `limits.import_max_mb`)",
		"plugins.workspace.deployment": "derived from `app.name`",
		"plugins.workspace.dir":        "`<TMPDIR>/webkit-plugin-workspaces`",
		"redis.prefix":                 "`wk:<app.name>:<app.deploy_env>:`",
	},
	tls: `
## Direct TLS and the machine CA (experimental)

` + "`" + `tls.cert_file` + "`" + `, ` + "`" + `tls.key_file` + "`" + `, ` + "`" + `machine_ca.file` + "`" + ` and ` + "`" + `machine_ca.key_file` + "`" + ` serve the capability ` + "`" + `machine_tx` + "`" + `.

- The values are file paths, not key contents.
- Set all four or none. With only some of them, or a file that cannot be read, the app refuses to start.
- Without them the app keeps its HTTP listener. With all four the listener is HTTPS (TLS 1.3).

How to deploy it: [human-transaction-authorization.md](../../architecture/human-transaction-authorization.md#machine-enrollment-and-authorization). Upgrading: [upgrading.md](../guides/upgrading.md#migrations-that-need-attention).
`,
	dead: `
## Keys that are accepted but have no effect

| Key | Env | Notes |
|---|---|---|
`,
	named: `
## Keys whose names you choose

These keys are not in the tables above.

| Prefix | Used for | Env |
|---|---|---|
| ` + "`" + `modules.<name>.*` + "`" + ` | Configuration of a module or the project | ` + "`" + `WEBKIT_MODULES_<NAME>_<KEY>` + "`" + ` |
| ` + "`" + `features.<name>` + "`" + ` | The project's feature flags (bool) | ` + "`" + `WEBKIT_FEATURES_<NAME>` + "`" + `, when the flag is already in ` + "`" + `webkit.yaml` + "`" + ` |
| ` + "`" + `plugins.integrations.<id>` + "`" + ` | Integration profiles that plugins may use | ` + "`" + `webkit.yaml` + "`" + ` only |
| ` + "`" + `sso.providers[]` + "`" + ` | Identity providers, with the fields %PROVIDER% | client secret: ` + "`" + `WEBKIT_SSO_<ID>_CLIENT_KEY` + "`" + ` |

The variable ` + "`" + `WEBKIT_CONFIG` + "`" + ` selects the configuration file (` + "`" + `./webkit.yaml` + "`" + ` by default).
`,
}

var configDocVI = configDocLang{
	header: `<!-- Code generated from go/platform/config/keys.go by "make gen-config-docs". DO NOT EDIT. -->

# Tham chiếu cấu hình

Các key mà framework đọc từ ` + "`" + `webkit.yaml` + "`" + ` và từ biến môi trường. Thứ tự ưu tiên: mặc định, rồi ` + "`" + `webkit.yaml` + "`" + `, rồi env.

- Env của một key là ` + "`" + `WEBKIT_<KEY>` + "`" + `, viết hoa, dấu chấm đổi thành ` + "`" + `_` + "`" + `.
- Key ghi "chỉ env" là bí mật: đặt nó trong ` + "`" + `webkit.yaml` + "`" + ` làm app từ chối khởi động.
- Kiểu ` + "`" + `list` + "`" + ` là danh sách YAML, hoặc chuỗi phân cách bằng dấu phẩy trong env. Kiểu ` + "`" + `duration` + "`" + ` viết như ` + "`" + `30s` + "`" + `, ` + "`" + `5m` + "`" + `, ` + "`" + `12h` + "`" + `.
- Cột "Bắt buộc" để trống nghĩa là key có thể bỏ qua.
- Key lạ, key chết, giá trị sai kiểu và ` + "`" + `WEBKIT_KEYS_PAGE_TOKEN` + "`" + ` ngắn làm app từ chối khởi động vì ` + "`" + `config.strict` + "`" + ` mặc định ` + "`" + `true` + "`" + `. Phạm vi: không kiểm key lạ và biến lạ dưới ` + "`" + `modules.` + "`" + `, ` + "`" + `features.` + "`" + `, ` + "`" + `plugins.integrations.` + "`" + `, ` + "`" + `sso.providers.` + "`" + ` (cùng các tiền tố env tương ứng), và tắt hẳn phần này khi ` + "`" + `config.warn_unknown: false` + "`" + `; key chết chỉ bị báo khi có giá trị khác rỗng hoặc 0. ` + "`" + `config.strict: false` + "`" + ` chỉ ghi cảnh báo, dùng tạm trong giai đoạn chuyển ([runbook](../runbook.md)); riêng ở production, khoá page token ngắn vẫn làm app từ chối khởi động.

## Key
`,
	general:      "chung",
	columns:      "| Key | Env | Kiểu | Mặc định | Bắt buộc | Mô tả |",
	yamlOnly:     "chỉ `webkit.yaml`",
	experimental: " (thử nghiệm)",
	required: map[string]string{
		"app.name":            "luôn",
		"app.base_url":        "luôn",
		"db.url":              "luôn (`migrate` và `partitions` nhận `db.migrate_url` thay thế; `migrate --plugin-sql` không cần)",
		"redis.url":           "khi `serve`",
		"keys.totp":           "khi `serve`",
		"keys.csrf":           "khi `serve`",
		"keys.page_token":     "production",
		"keys.sso_cookie":     "khi bật SSO",
		"keys.audit_hmac":     "khi `audit.tamper_evidence` khác `none`",
		"tls.cert_file":       "khi đặt một trong bốn khoá TLS máy",
		"tls.key_file":        "khi đặt một trong bốn khoá TLS máy",
		"machine_ca.file":     "khi đặt một trong bốn khoá TLS máy",
		"machine_ca.key_file": "khi đặt một trong bốn khoá TLS máy",
	},
	// Defaults the code computes, so KeySpec.Default is empty.
	computed: map[string]string{
		"api.validate_requests":        "`log` ở production, `enforce` ở nơi khác",
		"app.token_prefix":             "3 chữ cái đầu của `app.name`",
		"limits.upload_max_mb":         "max(10, `limits.import_max_mb`)",
		"plugins.workspace.deployment": "dẫn xuất từ `app.name`",
		"plugins.workspace.dir":        "`<TMPDIR>/webkit-plugin-workspaces`",
		"redis.prefix":                 "`wk:<app.name>:<app.deploy_env>:`",
	},
	desc: configDocVIDesc,
	tls: `
## TLS trực tiếp và CA máy (thử nghiệm)

` + "`" + `tls.cert_file` + "`" + `, ` + "`" + `tls.key_file` + "`" + `, ` + "`" + `machine_ca.file` + "`" + ` và ` + "`" + `machine_ca.key_file` + "`" + ` phục vụ capability ` + "`" + `machine_tx` + "`" + `.

- Giá trị là đường dẫn tệp, không phải nội dung khoá.
- Đặt cả bốn hoặc bỏ cả bốn. Đặt một phần, hoặc trỏ tới tệp không đọc được, thì app từ chối khởi động.
- Bỏ cả bốn thì app giữ listener HTTP. Đặt cả bốn thì listener là HTTPS (TLS 1.3).

Cách triển khai: [human-transaction-authorization.md](../../architecture/human-transaction-authorization.md#machine-enrollment-and-authorization). Nâng cấp: [upgrading.md](../guides/upgrading.md#migration-cần-chú-ý).
`,
	dead: `
## Key được chấp nhận nhưng không có tác dụng

| Key | Env | Ghi chú |
|---|---|---|
`,
	named: `
## Key có tên do bạn đặt

Các key này không nằm trong các bảng trên.

| Tiền tố | Dùng cho | Env |
|---|---|---|
| ` + "`" + `modules.<name>.*` + "`" + ` | Cấu hình riêng của module và dự án | ` + "`" + `WEBKIT_MODULES_<NAME>_<KEY>` + "`" + ` |
| ` + "`" + `features.<name>` + "`" + ` | Cờ tính năng của dự án (bool) | ` + "`" + `WEBKIT_FEATURES_<NAME>` + "`" + `, khi cờ đã có trong ` + "`" + `webkit.yaml` + "`" + ` |
| ` + "`" + `plugins.integrations.<id>` + "`" + ` | Hồ sơ tích hợp mà plugin được dùng | chỉ ` + "`" + `webkit.yaml` + "`" + ` |
| ` + "`" + `sso.providers[]` + "`" + ` | Nhà cung cấp danh tính, gồm các trường %PROVIDER% | khoá bí mật của client: ` + "`" + `WEBKIT_SSO_<ID>_CLIENT_KEY` + "`" + ` |

Biến ` + "`" + `WEBKIT_CONFIG` + "`" + ` chọn tệp cấu hình (mặc định ` + "`" + `./webkit.yaml` + "`" + `).
`,
}

var configDocVIDesc = map[string]string{
	"api.validate_requests":                   "off, log hoặc enforce",
	"app.base_url":                            "URL gốc công khai (bắt buộc)",
	"app.deploy_env":                          "production, staging, test, ci, local, development hoặc dev",
	"app.name":                                "tên ứng dụng (bắt buộc)",
	"app.security_contact":                    "địa chỉ liên hệ ghi trong /.well-known/security.txt",
	"app.token_prefix":                        "tiền tố của API token; mặc định là 3 chữ cái đầu của app.name",
	"audit.forward":                           "stdout hoặc một đích http(s)",
	"audit.forward_auth_env":                  "biến env chứa thông tin xác thực",
	"audit.forward_auth_header":               "header mang thông tin xác thực",
	"audit.forward_batch_size":                "số sự kiện mỗi request",
	"audit.forward_ca_file":                   "bộ CA bổ sung",
	"audit.forward_include_pii":               "kèm dữ liệu cá nhân trong sự kiện chuyển đi",
	"audit.forward_max_attempts":              "số lần thử trước khi đưa vào dead letter",
	"audit.forward_timeout":                   "thời hạn mỗi lần thử",
	"audit.forward_tls_verify":                "kiểm chứng chỉ của đích",
	"audit.retention_months":                  "thời gian lưu audit (tháng)",
	"audit.tamper_evidence":                   "none hoặc hash_chain (chuỗi hash audit); nếu không đặt ở production, app cảnh báo lúc khởi động rằng chuỗi đang tắt",
	"brand.logo":                              "đường dẫn hoặc URL của logo",
	"brand.primary":                           "màu chính, dạng hex",
	"config.strict":                           "mọi cảnh báo cấu hình đều làm app không khởi động; false chỉ ghi log (lối thoát tạm khi chuyển đổi; keys.page_token ngắn vẫn làm app từ chối khởi động ở production)",
	"config.warn_unknown":                     "cảnh báo key lạ và biến WEBKIT_* lạ",
	"db.allow_overcommit":                     "vẫn khởi động khi ngân sách kết nối vượt max_connections",
	"db.expected_replicas":                    "số pod giả định khi tính ngân sách kết nối",
	"db.health_check_period":                  "chu kỳ kiểm tra sức khoẻ của pool",
	"db.listen_url":                           "DSN trực tiếp cho LISTEN (chỉ env)",
	"db.max_conn_idle_time":                   "thời gian giữ kết nối rảnh",
	"db.max_conn_lifetime":                    "tuổi thọ của kết nối",
	"db.max_conns":                            "cỡ pool mỗi pod",
	"db.migrate_lock_timeout":                 "thời gian chờ khoá của migration",
	"db.migrate_url":                          "DSN của role migrate (chỉ env)",
	"db.min_conns":                            "số kết nối rảnh luôn giữ",
	"db.privacy_url":                          "DSN của role privacy (chỉ env)",
	"db.query_exec_mode":                      "chế độ thực thi truy vấn của pgx",
	"db.reserved_conns":                       "số kết nối chừa ngoài ngân sách",
	"db.statement_timeout":                    "thời hạn của câu lệnh",
	"db.url":                                  "DSN PostgreSQL (chỉ env)",
	"default_locale":                          "ngôn ngữ dùng khi người dùng chưa chọn",
	"events.concurrency":                      "số dispatcher event mỗi pod; chỉ subscription unordered chạy song song với nhau",
	"features.api_tokens":                     "cờ tính năng",
	"features.csv_import":                     "cờ tính năng",
	"features.custom_roles":                   "cờ tính năng",
	"features.inbox":                          "cờ tính năng",
	"features.saved_filters":                  "cờ tính năng",
	"features.scim":                           "cờ tính năng",
	"features.service_accounts":               "cờ tính năng",
	"features.sso_group_mapping":              "cờ tính năng",
	"features.webauthn":                       "cờ tính năng",
	"http.addr":                               "địa chỉ lắng nghe",
	"http.max_body_bytes":                     "giới hạn body JSON cố định ở 1 MiB",
	"http.read_header_timeout":                "thời hạn đọc header HTTP",
	"http.read_timeout":                       "thời hạn đọc request HTTP",
	"http.write_timeout":                      "thời hạn ghi phản hồi HTTP",
	"jobs.concurrency":                        "số worker job mỗi pod",
	"jobs.handler_timeout":                    "thời hạn mặc định của handler job và event; 0 = không có (handler có thể tự đặt)",
	"jobs.lease_duration":                     "thời gian một job đang chạy được giữ khi chưa gia hạn (gia hạn sau mỗi một phần ba khi handler còn chạy); worker dừng thì job được worker khác nhận sau khoảng này; JobHandler.Lease ghi đè giá trị này",
	"jobs.redis_dispatch_claim_timeout":       "đường Redis: lượt giữ để publish chưa được xác nhận trong khoảng này (dispatcher đã dừng) thì pod khác nhận lại; không vượt quá jobs.redis_redispatch_after; đồng hồ các pod phải lệch nhau ít hơn khoảng này, nếu không một job có thể được publish hai lần (vẫn chỉ chạy một lần)",
	"jobs.redis_redispatch_after":             "đường Redis: job đã publish vào stream mà vẫn nằm trong hàng đợi sau khoảng này thì được publish lại",
	"jobs.unregistered_fail_after":            "worker nhận phải job hoặc event mà bản build của nó không đăng ký thì trả lại, không tốn lượt thử, để replica khác chạy (rolling update, plugin thiếu trên một pod); việc bị trả lại suốt khoảng này mà không replica nào chạy thì bị đánh dấu thất bại (mã unregistered_job hoặc unregistered_subscription), trừ khi plugin của nó vẫn được cài; giá trị dưới 1h được nâng lên 1h",
	"keys.audit_hmac":                         "khoá HMAC của audit (chỉ env)",
	"keys.audit_hmac_previous":                "các khoá HMAC cũ của audit (chỉ env)",
	"keys.csrf":                               "keyring của token CSRF (chỉ env)",
	"keys.job_seal":                           "keyring của payload job (chỉ env)",
	"keys.page_token":                         "bí mật ký page token và link tải xuống (chỉ env)",
	"keys.sso_cookie":                         "keyring của cookie SSO (chỉ env)",
	"keys.totp":                               "keyring của secret TOTP (chỉ env)",
	"limits.api_per_minute":                   "giới hạn tần suất API cho mỗi người gọi",
	"limits.bulk_read_flush_interval":         "chu kỳ ghi bộ đếm đọc hàng loạt",
	"limits.bulk_read_flush_keys":             "số người gọi mỗi lần ghi bộ đếm đọc hàng loạt",
	"limits.import_max_mb":                    "cỡ file import lớn nhất",
	"limits.import_max_rows":                  "số dòng tối đa mỗi lần import",
	"limits.page_size_max":                    "cỡ trang lớn nhất",
	"limits.rate_limit_store":                 "redis, postgres hoặc memory",
	"limits.upload_max_mb":                    "trần body multipart; mặc định max(10, limits.import_max_mb)",
	"locales":                                 "các ngôn ngữ được hỗ trợ",
	"machine_ca.file":                         "bộ CA kiểm chứng chỉ client của machine_tx",
	"machine_ca.key_file":                     "khoá ký của CA cho machine_tx",
	"migrate.on_start":                        "chạy migration lúc khởi động",
	"observability.log_allowlist_extra":       "các khoá log được giữ thêm ở production",
	"observability.log_level":                 "debug, info, warn hoặc error",
	"observability.otlp_endpoint":             "địa chỉ OTLP",
	"observability.pprof":                     "phục vụ profile CPU/heap/goroutine/trace, chỉ trên cổng ops (server.ops_addr)",
	"observability.tracing":                   "bool, hoặc một địa chỉ OTLP",
	"observability.tracing.enabled":           "dùng observability.tracing",
	"observability.tracing.endpoint":          "dùng observability.otlp_endpoint",
	"plugins.approval.dev_auto_approve":       "tự duyệt plugin ở lần cài đầu (không bao giờ ở production)",
	"plugins.audit_max_pending":               "số dòng audit chờ tối đa của mỗi plugin",
	"plugins.breaker.auto_recover":            "tự phục hồi plugin bị ngắt; false giữ trạng thái ngắt tới khi được bật lại",
	"plugins.breaker.cooldown":                "thời gian chờ đầu tiên trước khi plugin bị ngắt tự phục hồi",
	"plugins.breaker.max_cooldown":            "trần của thời gian chờ tăng gấp đôi",
	"plugins.breaker.max_recoveries":          "số lần ngắt liên tiếp trước khi cần người vận hành",
	"plugins.breaker.reset_after":             "thời gian chạy ổn định để xoá chuỗi lần ngắt",
	"plugins.breaker.threshold":               "số lỗi làm cầu dao ngắt",
	"plugins.breaker.window":                  "cửa sổ đếm lỗi của cầu dao",
	"plugins.cache_ttl":                       "thời gian cache trạng thái plugin",
	"plugins.db_pool_idle_time":               "thời gian giữ kết nối rảnh của plugin",
	"plugins.init_timeout":                    "thời hạn Init của plugin",
	"plugins.max_concurrency":                 "trần số request đồng thời của plugin",
	"plugins.max_db_pool":                     "trần pool của một plugin",
	"plugins.max_idle_in_transaction_timeout": "trần thời gian plugin để rảnh trong transaction",
	"plugins.max_lock_timeout":                "trần lock_timeout của plugin",
	"plugins.max_pods":                        "số pod mở pool plugin",
	"plugins.max_rate_limit":                  "trần giới hạn tần suất của plugin",
	"plugins.provisioning":                    "cách tạo role database của plugin",
	"plugins.strict_env_namespace":            "từ chối bí mật của plugin nằm trong namespace env của plugin khác",
	"plugins.watchdog.advisory_hold":          "thời gian giữ advisory lock lâu nhất",
	"plugins.watchdog.enabled":                "bật watchdog database",
	"plugins.watchdog.interval":               "chu kỳ của watchdog",
	"plugins.watchdog.max_transaction_age":    "transaction dài nhất của plugin",
	"plugins.workspace.cleanup_interval":      "chu kỳ dọn dẹp",
	"plugins.workspace.deployment":            "id bản triển khai của workspace dùng chung",
	"plugins.workspace.dir":                   "thư mục workspace",
	"plugins.workspace.max_file_mb":           "cỡ file lớn nhất trong workspace",
	"plugins.workspace.quota_mb":              "quota workspace của mỗi plugin",
	"plugins.workspace.ttl":                   "tuổi của file bị xoá",
	"policies.inactive_lock_days":             "khoá tài khoản không hoạt động; 0 là tắt",
	"policies.mfa_required":                   "bắt buộc MFA",
	"policies.step_up":                        "hỏi lại mã MFA trước thao tác quản trị (hiệu lực 15 phút)",
	"policies.personal_token_max_days":        "hạn dài nhất của token cá nhân",
	"policies.sa_token_max_days":              "hạn dài nhất của token service account",
	"policies.session_absolute":               "thời hạn tuyệt đối của phiên",
	"policies.session_idle":                   "thời hạn phiên khi không hoạt động",
	"policies.unused_token_days":              "báo token không dùng; 0 là tắt",
	"privacy.notice":                          "bắt xác nhận thông báo quyền riêng tư",
	"redis.prefix":                            "tiền tố key; mặc định wk:<app.name>:<app.deploy_env>:",
	"redis.principal_cache":                   "cache người gọi trong Redis",
	"redis.url":                               "URL của Redis (chỉ env)",
	"seed.roles":                              "role không được seed từ cấu hình",
	"server.ops_addr":                         "địa chỉ của /metrics và /readyz; - là dùng chung http.addr",
	"server.request_timeout":                  "thời hạn của một request API",
	"server.shutdown_delay":                   "thời gian chờ trước khi đóng listener",
	"server.trusted_proxies":                  "CIDR hoặc IP được phép đặt X-Forwarded-For",
	"smtp.allowed_hosts":                      "các máy chủ SMTP mà admin được cấu hình",
	"smtp.from":                               "địa chỉ người gửi",
	"smtp.url":                                "URL của SMTP (chỉ env)",
	"sso.allowed_domains":                     "miền email được tạo tài khoản kiểu jit",
	"sso.break_glass_users":                   "tài khoản khẩn cấp",
	"sso.mfa_amr_values":                      "các giá trị amr được tính là MFA",
	"sso.mfa_source":                          "app hoặc idp",
	"sso.mode":                                "off, optional hoặc enforced",
	"sso.provider_ids":                        "dạng cũ của sso.providers",
	"sso.providers":                           "các nhà cung cấp danh tính",
	"sso.provisioning":                        "invite_only hoặc jit",
	"sso.rp_logout":                           "đăng xuất cả ở nhà cung cấp danh tính",
	"sso.scim_grantable_permissions":          "các quyền SCIM được cấp",
	"storage.backend":                         "db hoặc s3",
	"storage.max_object_mb":                   "trần cỡ một object",
	"storage.max_objects":                     "trần số object mỗi namespace",
	"storage.max_quota_mb":                    "trần quota của một namespace",
	"storage.orphan_gc.limit":                 "số object mỗi lần chạy",
	"storage.orphan_gc.schedule":              "lịch cron",
	"storage.orphan_gc.timeout":               "thời hạn mỗi lần chạy",
	"storage.pending_ttl":                     "tuổi của upload bị bỏ dở",
	"storage.s3.access_key_id":                "access key của S3 (chỉ env)",
	"storage.s3.bucket":                       "bucket S3",
	"storage.s3.endpoint":                     "địa chỉ S3",
	"storage.s3.prefix":                       "tiền tố tên object",
	"storage.s3.region":                       "vùng S3",
	"storage.s3.secret_access_key":            "secret key của S3 (chỉ env)",
	"storage.s3.virtual_host":                 "URL kiểu virtual host",
	"storage.scan.clamav_addr":                "host:port của clamd",
	"storage.scan.timeout":                    "thời hạn quét",
	"tls.cert_file":                           "chứng chỉ server của listener HTTPS trực tiếp",
	"tls.key_file":                            "khoá của tls.cert_file",
}
