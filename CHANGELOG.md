# Changelog

Mọi thay đổi đáng chú ý của webkit được ghi ở đây. Định dạng theo [Keep a Changelog](https://keepachangelog.com/),
version theo [SemVer](https://semver.org/) (chính sách: [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md)).
Go module `github.com/hieunyit/webkit` và các gói npm `@hieunyit/webkit-*` cùng version trong 1.x. **Trạng thái: chưa phát
hành bản nào** (chưa có git tag); 1.0.0 là version mục tiêu. Từ sau 1.0.0, changelog của gói npm sinh bằng changesets
(`web/.changeset`); file này tổng hợp cho cả repo.
Cách nâng cấp và rollback cho từng thay đổi phá vỡ: [docs/guides/upgrading.md](docs/guides/upgrading.md).

## [Unreleased]

### Added

- Alert `WebkitAuditPluginPending` (warning): plugin audit entries queued and not chained for 10 minutes above `metrics.prometheusRule.thresholds.auditPluginPending` (default 2000; a plugin's audited writes are refused at 10000). The gauge `webkit_audit_plugin_pending` is now updated by the plugin audit drain loop at least every 15 seconds; before, nothing in the server set it. Runbook: "Plugin bị ngắt hoặc lỗi".
- CI: the OpenAPI breaking-change check now fails on a breaking change of `api/core.openapi.yaml` (it never did before). Added response fields and enum values only warn; an intended break needs the label `api-break-approved` and a `docs/DECISIONS.md` section.

- Jobs: the claim lease of a run is configurable. `JobHandler.Lease` sets it per job kind, and `jobs.lease_duration` sets the default (5m, unchanged). The lease is renewed every third of it while the handler runs, so a short lease (e.g. 20s) lets another worker take over a job whose replica stopped within seconds instead of minutes. Values under 5s are raised to 5s.
- Config `jobs.redis_redispatch_after` (default `1m`) and `jobs.redis_dispatch_claim_timeout` (default `5s`) for the Redis job transport: how long a published job may stay queued before it is published again, and how soon another pod takes over a publish that was claimed but never completed.
- Guide `docs/guides/dev-loop.md`: the daily development loop (dependencies, server, web, code generation, tests, gates, new plugin).
- `docs/getting-started.md`: first run from a checkout to signing in, with the expected result of each step.
- README files for the npm packages, the Helm chart and the tools under `tools/`.
- Route option `module.NoReplayStore()` (and field `module.RouteSpec.NoReplayStore`): the `Idempotency-Key` store keeps the key of the route but never its response. A concurrent duplicate still answers 409 `idempotency_key_in_progress`; a retry with the same key after a 2xx answers 422 `idempotency_key_reused` without running the handler again or replaying the response; a retry after a non-2xx runs again. Default unchanged for routes without the option. See `docs/guides/module-authoring.md`.
- Guide `docs/guides/module-vs-plugin.md`: when to write a plain module and when a plugin.
- `make docs-check` (CI) now fails when reader-facing docs (README, SECURITY, ARCHITECTURE, runbook, `docs/guides`, `docs/ai`, `docs/reference`) carry internal task, batch or review IDs; the remaining ones were removed.
- `batch.Spec.Reapplicable` (opt-in): past 48 objects, the batch shares at most 12 group savepoints so its transaction keeps under PostgreSQL's 64 cached subtransactions; when an object of a group fails, the group's successful objects are applied again, so `Apply` must change state only through `tx` (or `batch.AfterCommit`) and be deterministic under `Spec.Lock`. Set on the core user, role binding and job batches and on the inventory plugin (B7-L).
- MIT license (`LICENSE`); the npm packages and the two CLIs declare `"license": "MIT"`.
- `PATCH /settings` accepts `null` for a `core` or `policies` key: the stored value is removed and the key returns to its default.
- The SPA build writes Brotli and gzip variants of `index.html` and `assets/*`, and the server picks one by `Accept-Encoding` (PRF-04). API responses are still never compressed.
- Nightly k6 HTTP measurement (`perf-http-nightly.yml`), recording only, with no latency gate (PRF-10).
- Benchmark đường ghi có audit qua toàn server, hash chain tắt và bật (PRF-09), và gate hằng đêm cho allocs/op, B/op, SQL/request (`BENCH_SET=write tools/perf/benchcmp.sh`).
- `db.CustomPlans(q)`: chạy câu lệnh của `q` (pool, connection hoặc transaction) với plan tạo theo giá trị bind mỗi lần chạy, dùng cho truy vấn có bộ lọc catch-all kiểu `($1 = '' OR col = $1)` và cursor keyset. Với exec mode mặc định `cache_statement` các câu chạy bằng `cache_describe` (statement không tên, không thêm round trip), hoặc `describe_exec` khi `db.url` tắt description cache (`description_cache_capacity=0`); mode khác và kiểu bọc của người dùng (ví dụ pool có tracing) giữ nguyên, không có custom plan. Plugin được dùng `db.CustomPlans` (pluginlint cho phép).
- Nhiều dispatcher event mỗi pod (N-08, COR-11): cấu hình `events.concurrency` (env `WEBKIT_EVENTS_CONCURRENCY`, mặc định `1`) và field mới `module.Subscription.Unordered`. Chỉ subscription `Unordered` chạy song song; các subscription còn lại vẫn chạy lần lượt trong mỗi process. Dispatcher nay gia hạn lease của delivery mỗi lease/3 khi handler còn chạy, và việc thu hồi delivery mất lease chạy trên goroutine riêng: chỉ delivery của process đã dừng hoặc mất kết nối DB mới bị giao lại. Khác trước: handler event chạy quá 10 phút không còn bị replica khác nhận lại và chạy trùng, và handler treo trong process còn sống giữ delivery đến khi trả về hoặc process khởi động lại (giới hạn bằng `jobs.handler_timeout` hoặc `Subscription.Timeout`, handler phải tôn trọng `ctx`).
- Tham chiếu cấu hình `docs/reference/config.md` sinh từ registry key (`make gen-config-docs`); `go test` thất bại khi file lệch mã (DOCP-04).
- CI: web test coverage (`@vitest/coverage-v8`) with minimum thresholds in `web/vitest.config.ts`; job `test-web` fails when coverage drops below them (TST-08).
- Gate chữ ký API Go public (ARC-03, PR #115): snapshot mọi khai báo export của các gói public; job `api-breaking` từ chối xoá, đổi chữ ký và thêm method vào interface do người dùng cài đặt, trừ khi PR được duyệt bằng nhãn `api-break-approved`. Cập nhật snapshot: `make api-surface-update`. Mỗi interface public được phân loại `impl:framework` hoặc người dùng cài đặt (ARC-05); thêm method chỉ là additive với `impl:framework`.
- Bảng gói public có cột Tier (`stable`, `experimental`, `test-support`) trong `docs/guides/public-api.md`, khớp bằng test với `go/internal/apisurface` (ARC-01/DOCP-05, PR #107); tài liệu khác trỏ về bảng thay vì ghi số gói.
- Metric `webkit_best_effort_failures_total` và helper nội bộ ghi log + đếm lỗi xảy ra sau một side effect đã commit (CQ-01, PR #98).
- CI: một check gom `ci-gate` cho các job bắt buộc và cấu hình branch protection trong repo, chưa áp dụng (TST-01, TST-05, PR #100, #114); lint migration lõi mới chỉ cho thay đổi mở rộng, ngoại lệ ghi `-- expand-exception: <lý do>` (TST-04, PR #111).
- ADR: trạng thái phát hành (ARC-07), tầng ổn định API (ARC-02), nén response (PRF-03); kế hoạch cải tiến trong `docs/improvement/` (PR #90, #95, #105, #106).
- `observability.pprof` (env `WEBKIT_OBSERVABILITY_PPROF`, Helm `config.observability.pprof`), mặc định tắt: phục vụ `/debug/pprof/` (heap, goroutine, CPU, trace) chỉ trên cổng ops riêng, mỗi lúc một request. Production từ chối khởi động khi bật mà ops dùng chung cổng chính; chart từ chối khi `service.type` khác `ClusterIP` hoặc `networkPolicy.enabled=false` (PRF-01).
- `machine_tx` (thử nghiệm, plugin isolated): `Deps.Machines` (`RequireInTx`, `CreateEnrollmentInTx`, `RevokeInTx`), `module.MachineOnly`, `module.TransactionalReplay`, `module.ErrReauthenticationRequired`; endpoint `POST /api/v1/auth/machine-enrollments` và `/machine-renewals` (mTLS trực tiếp, `WEBKIT_TLS_*`, `WEBKIT_MACHINE_CA_*`). Migration `202612290505` (bảng `core.machine_credentials`, `core.machine_tx_proofs`, `core_api.machine_require`, trigger thu hồi; `core_api.human_require` giữ khoá của `202612290504`, thêm kiểm idle timeout và SQLSTATE `WK401`). `HumanForPlugin`/`MachinesForPlugin` nhận `Authz` của host.
- Capability thử nghiệm `human_tx` cho plugin: gắn người dùng của phiên cookie đang sống vào transaction ghi của plugin, cơ sở dữ liệu kiểm lại quyền và phiên trên chính transaction đó (`Deps.Human.RequireInTx`, `core_api.human_require`). Xem `docs/architecture/human-transaction-authorization.md`.
- Đo hiệu năng ba tầng (R-09): job `perf-smoke` trong `ci.yml` (dataset Small, ngân sách `tools/core-api-bench/budgets/small.txt`, hỏng PR khi vượt), workflow `perf-nightly.yml` (Standard, hằng đêm, tải artifact) và `perf-large.yml` (Large, chỉ `workflow_dispatch`, bắt buộc trước khi tag: `docs/RELEASING.md`). `corebench check` so `results.json` với file ngân sách; `run.sh --check <file>`; `corebench run -budgets <file>` chỉ chạy các truy vấn có ngân sách.
- Test nâng cấp từ schema 1.0 lên bản hiện tại (dữ liệu, bản duyệt và quyền plugin giữ nguyên), test Job migrate của bản cũ trên schema mới, test hai replica (migrate đồng thời, LISTEN giữa các pod, plugin `missing` trên một pod, workspace dùng chung volume). `docs/runbook.md` mục 2.0b ghi rõ rollback được hỗ trợ (chỉ image, migration mở rộng), không hỗ trợ (`goose down`) và giới hạn volume workspace dùng chung (một volume mỗi pod); `docs/COMPATIBILITY.md` có bảng nâng cấp/rollback.
- `docs/ai/`: bổ sung `backend/plugin-lifecycle.md` (duyệt lần cài đầu, plugin `missing` giữa các replica, bố cục workspace `<dir>/webkit-workspaces/<deployment>/<plugin>`), dataset/logical capability của core_api và `occurred_until` trong `backend/datasets.md`, Directory cho plugin trusted và `Deps.Capabilities` trong `backend/directory.md`.
- PR-16C (DX): fixture test-only `plugins/_dxfix` (profile `internal@2`, Directory, Capabilities, Datasets, Integrations, Workspace, test bằng `moduletest`), bài `dx-verification.test.mjs` chạy sync/doctor/check trên bản sao, hướng dẫn `docs/guides/plugin-dx-verification.md` (bảng điểm vướng). `moduletest.Integrations` và `moduletest.Config` (Kit có `Integrations`, `Config`); `webkit-plugin add capability integrations:<id>`; analyzer gợi ý `workspace/prefer-deps-workspace` (cảnh báo, tắt bằng `//webkit:allow` kèm lý do).
- `Deps.Workspace` (`module.Workspace`): thư mục tạm riêng cho plugin, mode 0700, quota 256 MB (đếm mọi đường ghi), TTL 1 giờ, dọn mỗi 10 phút, từ chối `..` và symlink thoát khỏi thư mục, xoá khi plugin bị disable/uninstall. Cấu hình `plugins.workspace.{dir,quota_mb,max_file_mb,ttl,cleanup_interval}`. `os.MkdirTemp` vẫn dùng được.
- `go/module/moduletest`: fake nhẹ để unit test plugin không cần DB (`New(t)`, `NewDirectory`, `NewCapabilities`, `NewDatasets`, `NewWorkspace`, `NewClock`, `CoreStats`). `testkit.NewDirectory`, `testkit.CoreStats`, `testkit.FoldName` còn là wrapper; `webkit-plugin new --crud` sinh test dùng moduletest.
- Plugin trusted có `Deps.Directory` (người dùng, nhóm, thành viên) cùng interface, phân trang, tìm kiếm và lỗi với plugin isolated, đọc `core.*` trên role core bằng đúng các câu truy vấn của hàm `core_api`; không thêm quyền SQL nào cho role ứng dụng. `Deps.CoreStats` vẫn chỉ cho plugin isolated.
- `Deps.Capabilities.Has(cap)` / `Require(cap) error` (`module.CapabilitySet`): hỏi quyền đã được duyệt (`core_read:users_directory`, ...) trước khi đồng bộ dữ liệu; thiếu quyền là `*module.PermissionError` (`errors.Is(err, module.ErrPermissionDenied)`), không bao giờ là danh sách rỗng. Không đổi manifest hay hash duyệt.
- Integration profile cho plugin (A4, `docs/guides/plugin-security-rules.md "Integration profiles"`): vận hành khai `plugins.integrations.<id>`
  trong `webkit.yaml` (host + port, `allow_private` mặc định false kèm `allowed_cidrs`, `allow_http` mặc định false,
  `auth {type, secret_ref}`, `timeout`, `max_response_mb`); plugin khai `capabilities.integrations` (nằm trong hash duyệt;
  plugin không khai giữ nguyên hash) và gọi qua `Deps.Integrations.Client(id)`. Chính sách của từng integration được duyệt
  riêng (System › Plugin, `POST /integration-policies/{id}:approve`, audit `plugin.integration_policy_approved`); plugin
  chỉ dùng phần giao của chính sách đã duyệt và cấu hình hiện tại: thêm host/port, bật `allow_private`, HTTP, đổi
  credential hay tăng giới hạn chờ duyệt, còn bớt host, xoay secret, giảm timeout áp dụng ngay. Transport kiểm IP thực tế
  lúc kết nối (CIDR, private, metadata), kiểm lại mọi redirect, tự thêm credential chỉ cho đích trong chính sách.
- Duyệt năng lực plugin: mỗi view `core_read` và `notify` hiện mức rủi ro (L2 vàng, L3 đỏ) và loại dữ liệu cá nhân lấy
  từ catalog `contracts/core-api/catalog.yaml` (sinh bằng `make core-api-gen`), thay cho nhãn gõ tay chỉ có
  `users_contact`; `group_members_public` và các view thống kê giờ cũng được gắn nhãn. Manifest plugin có thể khai
  `profile: standard@1 | internal@1` và `capabilities.use` (gói quyền có phiên bản, xem `docs/guides/plugin-profiles.md`);
  `webkit-plugin sync`/`check` in khác biệt quyền theo rủi ro và tách thay đổi quyền (cần duyệt lại) khỏi thay đổi chỉ
  metadata. Hash duyệt của plugin hiện có không đổi.
- Dashboard: bấm vào cột, lát biểu đồ tròn, mục danh sách hoặc dòng bảng mở đúng danh sách bản ghi gốc (giữ bộ lọc của
  thẻ, của dashboard và khoảng thời gian). Dataset khai `drill_down` (API: `Dataset.drill_down`); dataset lõi trỏ tới
  danh sách người dùng, nhật ký audit, job và plugin. Dòng chỉ bấm được khi trang đích lọc được đúng như dòng đó. Trang
  audit nhận thêm bộ lọc `module` trên URL. Dataset `core.plugins` tách trạng thái lỗi khởi động khỏi bật/tắt.
- Dashboard: thẻ có dữ liệu theo thời gian bật được "So sánh với kỳ trước" (API: `has_previous_period`, kết quả có
  `previous`, `start_at`, `end_at`); thẻ KPI và biểu đồ hiện mức tăng/giảm so với khoảng liền trước. Thanh bộ lọc chung
  của dashboard (API: tham số `filter` của `GET /reports/{id}/results`, `filters` của `POST /reports:preview`) áp cho
  các thẻ có dataset hỗ trợ trường đó; thẻ không hỗ trợ có biểu tượng báo (`ignored_filters`).
- Dashboard có thêm tự làm mới (tắt, mỗi 1, 5 hoặc 15 phút; trình duyệt nhớ lựa chọn; tạm dừng khi sửa bố cục hoặc
  tab không hiển thị) và chế độ màn hình lớn: toàn màn hình chỉ phần dashboard, ẩn các nút sửa, Esc để thoát.
- Đợt R1, ba mức cách ly plugin (`isolation: trusted | isolated | remote`, contract §R):
  - **trusted**: dùng role của lõi (JOIN, FK, transaction chung với lõi) trên pool riêng, tối đa `db_pool` kết nối.
    pluginlint, ESLint và quét SQL chỉ cảnh báo. Bắt buộc `approval_mode: git` và có CODEOWNERS phủ toàn bộ
    `plugins/<id>/`. Chỉ có hiệu lực khi đúng manifest đó đã được duyệt; chưa duyệt thì plugin chạy `isolated`.
  - **isolated** (mặc định): thêm `plugin_read` (đọc view mà plugin khác xuất ở `<id>_api`; quyền theo trạng thái bật
    và bản duyệt, qua `core.plugin_read_apply()`), `core_references` (FK tới `core.users(id)` hoặc `core.groups(id)`,
    chỉ với ON DELETE CASCADE hoặc SET NULL; ràng buộc nào có thể chặn việc xoá user/group của lõi đều bị từ chối
    trước khi migrate và khi provision), và view `core_api.users_directory`, `group_member_counts`.
    pluginlint chỉ báo lỗi với nhóm nguy hiểm thật. Không cần khai `dependencies:`.
  - **remote**: placeholder; plugin biên dịch vào bản build sẽ `failed`.
  - `approval_mode: git`: bản manifest khớp `plugins.capabilities.json` đã commit thì được duyệt lúc khởi động (audit
    `approved_by: deploy`). `webkit-plugin sync` nhúng file này vào `plugins_gen.go`.
  - `tier` (light, standard, heavy) đặt giới hạn mặc định.
  - `plugins.provisioning: external`: `server migrate --plugin-sql` (hoặc `webkit-plugin sync --dba-sql`) sinh script
    cho DBA; migrate chỉ kiểm tra. Bảng cho RDS, Cloud SQL và Azure nằm trong docs/guides/plugin-isolation.md.
  - CLI: `webkit-plugin new --isolation --tier`.
- Đợt P (plugin, cách ly chặt): manifest `plugin.yaml` khai năng lực, registry/gate/API `/plugins` và trang quản trị
  Plugin, role DB + pool riêng cho từng plugin (`core_api`), egress/secrets, CLI `webkit-plugin` (new/sync/add/check),
  ErrorBoundary riêng cho plugin. **P5:** `examples/inventory` chuyển thành plugin mẫu `plugins/inventory` (hợp đồng
  HTTP giữ nguyên; `cmd/server` đăng ký qua `plugins_gen.go`; web demo lấy qua `plugins_gen.ts`); batch subscription
  của plugin được cách ly như subscription thường; bộ test chống khai thác `plugins/_evil` (PLATFORM-EXT-PLAN §1.9.7);
  view `core_api.users_contact`; chuyển người phụ trách và import CSV của plugin chạy trên pool plugin; provisioning
  chạy được với role migrate không phải superuser (chỉ `CREATEROLE` + chủ DB); Helm `pluginDB.ids` mặc định `[inventory]`.
  Tài liệu: `docs/guides/plugins.md`, `docs/guides/plugin-isolation.md`.
- Đợt Q2 (DB/vận hành): `db.query_exec_mode` (pgx exec mode, PgBouncer), `db.listen_url` (env `WEBKIT_DB_LISTEN_URL`,
  kết nối LISTEN đi thẳng Postgres), ngân sách kết nối lúc khởi động (`db.expected_replicas`, `db.reserved_conns`,
  `db.allow_overcommit`; cảnh báo > 80%, từ chối chạy > 100% `max_connections`; metric `webkit_db_connection_budget_*`,
  alert `WebkitDBConnectionBudgetHigh`), job `jobs.rate_limits_cleanup` (5 phút), bộ đếm bulk-read gộp theo lô
  (`limits.bulk_read_flush_interval`/`_keys`, metric `webkit_bulk_read_*`), timeout phiên cho role plugin
  (manifest `limits.statement_timeout`/`lock_timeout`/`idle_in_transaction_timeout`, trần `plugins.max_lock_timeout`/
  `plugins.max_idle_in_transaction_timeout`), `webkit_db_pool_*{plugin}` và hàng dashboard theo pool/role. Tài liệu:
  `docs/guides/pgbouncer.md`, `docs/adr/ADR-redis.md` (đề xuất, chưa duyệt), docs/PERF.md "Q — DBA: Q2".
- Đợt M (`d600c7c`, `d768b35`): audit lệnh ghi bị từ chối trong handler, forwarder audit (NDJSON `webkit.audit.v1`),
  allowlist trường audit, cảnh báo bảo mật + `docs/guides/siem.md`, limiter Postgres mặc định ở production,
  If-Match theo từng mục cho thao tác lô, `hidden_count`, kiểm request theo OpenAPI lúc chạy
  (`api.validate_requests`), zod sinh từ OpenAPI, `info.x-changelog`.
- README gốc, `CHANGELOG.md`, `docs/COMPATIBILITY.md`, `docs/RELEASING.md` (quy trình phát hành, chưa kích hoạt).
- Đợt N2: access log có `user_id`/`module`; `GET /unused-api-tokens` + job `iam.unused_tokens` (IAM-11, `policies.unused_token_days`);
  dữ liệu nhập xoá ngay khi hết hạn; dashboard Helm có panel SLO và tốc độ cháy ngân sách lỗi; export `core.users` lọc theo
  `group_id` và từ chối khoá lọc lạ; delivery outbox bị panic/kẹt `running` được thử lại (lease 10 phút).
- Cấu hình changesets cho npm workspaces (`web/.changeset`, script `npm run changeset`).

### Changed

- `web/package.json` `engines` now states the Node.js range the locked web dependencies need: `^22.22.2 || ^24.15.0 || >=26.0.0` (was `>=20`, which `npm ci` in `web/` could not actually satisfy on Node 20). The CLIs in `tools/` keep `>=20`.
- Docs: `Machines.RequireInTx` (experimental) must be called on the transaction `Deps.Tx.WithTx` passed in, not inside a savepoint that may be rolled back; rolling back that savepoint undoes the check and releases the credential lock before the commit. The architecture document no longer says the lock is held through commit in every case.
- Tests and CI: the rolling-upgrade check compares with a recent baseline and also covers a machine credential request, job lease takeover and an idempotent retry of a secret-returning route across old and new pods; the mock e2e suite keeps a trace and a screenshot on failure.
- CI: on a release tag the image is pushed to `ghcr.io` only after the Trivy scan passed (it was pushed first).
- Web packages: Radix UI primitives (dialog, dropdown-menu, tabs, toast, tooltip) are on their latest minor releases, and the plugin client has a read-only accessor for the configured API base URL.
- Go test files are now named by the behavior they cover instead of audit or wave codes. Test functions and contents are unchanged; use `git log --follow` for a file's history.
- The remaining Vietnamese descriptions, summaries and changelog entries of the core OpenAPI spec are now in English, including the comments of the generated Go and TypeScript clients. No paths, schemas or values changed.
- The cron loop ticks just after each minute boundary (plus 250 ms) instead of every 15 s from process start: a scheduled slot is queued about 0.25 s after it is due instead of 0–15 s, and each replica runs one schedule query per minute instead of four. A failed tick is retried after 5 s; the first tick runs at start.
- Missed cron slots are still not replayed: after downtime each schedule queues one job, then follows its next slot, as before.
- Machine authorization (`machine_tx`, experimental): a runner request now costs two database transactions instead of five, and four round trips instead of eight, with the same guarantees. The authentication query also writes a single-use request ticket (migration `202612291000`), which `core_api.machine_require` consumes in the plugin transaction the host opened; the host no longer writes a proof on its own connection, and on any other transaction value it still writes a transaction-bound proof as before. The router guard of a machine route no longer repeats the binding lookup (nor calls the scope provider) on the credential scope, which the authentication of the same request matched exactly. Plugin audit entries of a runner request are chained by the drain loop, woken at commit, instead of on the request path; when the loop falls behind by more than 200 entries, runner requests wait for a shared drain, so the queue stays bounded. The drain loop now runs passes back to back while entries remain (a pass chains at most 200 entries per plugin). Measured on a shared dev database, before -> after: 16 clients 382-513 -> 912-984 req/s, 64 clients 486-527 -> 827-900 req/s; with one audit entry per request 163-172 -> 393-411 and 132-147 -> 408-432 req/s, with a higher p99 at 16 clients (176-231 -> 281-299 ms) when requests wait for the drain (docs/PERF.md "Gộp transaction của request máy").
- Machine authorization (`machine_tx`, experimental) is cheaper per runner request, with the same guarantees: `core_api.machine_require` locks only the credential row (it locked eight rows FOR SHARE, eight WAL records and, under load, a new multixact on the rows every runner of a plugin shares), and triggers make every change that would refuse a credential lock that row, so it still waits for an open machine transaction (migration `202612290930`). WAL per machine transaction 466 -> 88 bytes. A token-scoped authorization check asks the scope provider once per request instead of twice. The host chains plugin audit entries after a `Deps.Tx` commit only when that transaction queued one, and `core_api.audit_append` no longer sends NOTIFY (migration `202612290931`), which made every plugin commit that queued an audit entry wait for a cluster-wide lock (docs/PERF.md "Xác thực máy: khoá, WAL và commit").
- `make test`, `make build`, `make lint` and `make core-api-gen` run their containers with `--network host` (`DOCKER_NET`, override with `DOCKER_NET=` on Docker Desktop), so tests reach a Postgres published on localhost; `make test` accepts `PKG=` to run a subset.
- `testkit.ResetModuleSchema` (and so `NewWithDB`/`NewWithDBContract`) now applies the same guard as the other destructive test resets: it drops a module schema only on a database whose name contains `test` as a whole word, or with `WEBKIT_TEST_ALLOW_DROP=1`.
- Internal history (`docs/progress`, `docs/review-ext`) moved to `docs/internal/`. OpenAPI descriptions of the auth, me, users, audit and batch operations and the shared problem responses are in English, with examples; no contract change.
- `POST /me/api-tokens`, `POST /me/mfa-factors`, `POST /me/recovery-codes:regenerate`, `POST /scim-tokens` and `POST /service-accounts/{service_account_id}/tokens` use `module.NoReplayStore()`. A retry with the same `Idempotency-Key` after a successful response now answers 422 `idempotency_key_reused` instead of running again and issuing a second secret; send a new key to issue another one. A concurrent duplicate answers 409 `idempotency_key_in_progress`. Their responses are still never stored.
- Web: `createApp` loads the signed-in shell (`AppShell`) as a separate chunk, about 5 KB less gzip JavaScript on the sign-in pages (PRF-06).
- `POST /groups/{group_id}/members:batchAdd` sets `batch.Spec.Reapplicable`, so a batch of up to 200 members, its manager notifications included, no longer overflows PostgreSQL's subtransaction cache. Its `Spec.Lock` now locks the group, the users (`FOR SHARE`) and their existing memberships in id order, and the per-user checks (active user, anti-escalation, term cap) read through the batch transaction under those locks: a user disabled concurrently is either refused or disabled after the batch, never left as a member. A group deleted after the request started now answers 404 before any member is added. The summary notification to member managers is sent under one savepoint (one per manager only when a send fails). `POST /groups/{group_id}/members` runs the same checks in its insert transaction after locking the group and the user. Results, audit entries and denials are unchanged.
- Page-token signing keys of core lists (pagination, roles, users, groups) and storage download links now read one source, `keys.page_token` of the loaded configuration (set from env `WEBKIT_KEYS_PAGE_TOKEN`), so its startup validation and length warning cover all of them; no behaviour change (B7-P).
- `testkit.ConnectDB` also accepts the deprecated `WEBKIT_TEST_DB_URL` alias, and fails instead of skipping when `WEBKIT_TEST_REQUIRE_DB=1` and no database URL is set.
- `docs/guides/module-authoring.md` is reorganised by task (create, declare, migrate, test, ship), followed by per-API reference sections.
- Guides, the runbook and the architecture overview no longer carry internal batch, task or test IDs; some headings (and therefore their anchors) changed accordingly.
- `create-webkit-app --webkit-ref` exits with code 2 while the `@hieunyit/webkit-*` npm packages are not published (the flag pins `go.mod` only; `web/package.json` would ask npm for `^1.0.0`). `--allow-unpublished` keeps the old behaviour with a warning.
- `anonymize-copy` refuses to run when the app has no core privacy module (custom core set), instead of anonymizing without the module and plugin `AnonymizeProvider` hooks and reporting success.
- Hiệu năng: pool pgx không còn gửi `plan_cache_mode=force_custom_plan` (G6); mặc định server (`auto`) áp dụng, `jit=off` giữ nguyên, `plan_cache_mode` trong `db.url` vẫn ghi đè cho mọi pool. Truy vấn catch-all của core (jobs, notifications, imports/exports, saved filters, SCIM) xin custom plan qua `db.CustomPlans`. Pool của plugin cũng không còn `force_custom_plan`: plugin có truy vấn catch-all `(@x IS NULL OR …)` kèm cursor keyset nên bọc pool bằng `store.New(db.CustomPlans(pool))` (docs/guides/plugins.md). Cảnh báo khởi động về tham số phiên chỉ còn kiểm `statement_timeout` và `jit`. Cùng hai migration bên dưới, request máy của `machine_tx` nhanh hơn khoảng một nửa trên máy dev (16 -> 8 ms); danh sách trang sâu không hồi quy (docs/PERF.md "plan_cache_mode và xác thực máy").
- Hiệu năng: `core.plugin_approved_list` viết lại bằng plpgsql (migration `202612290702`, cùng chữ ký, kết quả và quyền), không còn bị plan lại ở mỗi lần gọi trong `core.plugin_caller()`; `core.machine_tx_proofs` thành bảng UNLOGGED (migration `202612290703`), bằng chứng máy không còn ghi WAL và chờ flush. Ai được ghi bảng không đổi.
- Cầu dao plugin tự phục hồi (CronHub CH14 F4, docs/DECISIONS.md "2026-12-23: cầu dao plugin tự phục hồi"): plugin bị ngắt (`tripped`) tự quay lại phục vụ sau thời gian chờ thay vì ở lại cho tới khi quản trị viên `:enable`. Chờ `plugins.breaker.cooldown` (mặc định 5 phút, giới hạn 30 giây..1 giờ), gấp đôi mỗi lần ngắt lại liên tiếp (trong `plugins.breaker.reset_after`, 30 phút) tới `plugins.breaker.max_cooldown` (1 giờ); sau `plugins.breaker.max_recoveries` (5) lần liên tiếp chỉ `:enable` gỡ (`state_reason: breaker_exhausted`). `plugins.breaker.auto_recover: false` giữ hành vi cũ. Đúng một pod chuyển trạng thái (một `UPDATE` có điều kiện trên `core.plugins`), mọi pod thấy qua NOTIFY. `:enable` vẫn phục hồi ngay; `:disable` gỡ trạng thái ngắt và không bao giờ tự bật lại. API: `Plugin.tripped_until`, `state_reason` thêm `breaker_exhausted` (cộng thêm); audit mới `plugin.recovered`, cảnh báo `WebkitPluginTripped` hạ xuống warning kèm `WebkitPluginTrippedRepeatedly` và `WebkitPluginBreakerExhausted` (critical), `webkit_plugin_grant_apply_failures_total` và cảnh báo `WebkitPluginGrantApplyFailed`, `plugin.disabled` thêm `previous_state`, `plugin.tripped` thêm `trip_streak`, `cooldown_seconds`, `auto_recover`; metric `webkit_plugin_breaker_events_total`, `webkit_plugin_tripped_until_timestamp_seconds`. Migration `202612290601` (thêm cột `tripped_until`, `trip_streak`, `recovered_at`). Mã lỗi route plugin lúc ngắt không đổi (404 `plugin_disabled`).
- Defence in depth: `core_api.human_require` also checks that the proof scope belongs to the calling plugin (migration `202612290701`, same signature, errors and grants; the host already enforced this).
- **Thay đổi hành vi:** `GET /me/personal-data` trả 500 `internal` và không gửi dữ liệu khi không ghi được audit hoặc không có nơi ghi audit (trước đây vẫn trả bundle). Bật MFA lúc đăng nhập và thêm yếu tố MFA trong `/me` chỉ xác nhận factor khi audit ghi được trong cùng transaction; trong `/me`, thông báo bảo mật lỗi cũng làm thao tác thất bại (CQ-03).
- **Thay đổi hành vi:** app có component audit lõi mà `Deps.Audit` bị bọc bởi lớp không chuyển tiếp `RecordOutcome`/`RecordDenied` nay dừng ở `Build` với lỗi nêu tên method thiếu, thay vì chạy và âm thầm không ghi audit cho thao tác bị từ chối hay đăng nhập sai (ARC-06). App tự lắp không có component audit chỉ ghi một cảnh báo.
- `webkit-plugin check`: plugin isolated dùng `http.Handle`, `http.HandleFunc` hoặc `http.DefaultServeMux` giờ là **lỗi** (trước là cảnh báo), vì mux mặc định mang route `/debug` của `expvar` và `x/net/trace`. Đăng ký route qua `module.Router`.
- Handler job và subscriber event có thể có timeout (N-08, COR-10): field mới `module.JobHandler.Timeout`, `module.Subscription.Timeout` và cấu hình `jobs.handler_timeout` (env `WEBKIT_JOBS_HANDLER_TIMEOUT`). **Mặc định không đổi: không timeout.** Khi bật, handler quá hạn bị huỷ context; nếu trả lỗi thì tính một lần thử thất bại với mã `handler_timeout`. Metric `webkit_handler_timeouts_total{module,kind}`. Trước khi đặt cấu hình chung khi nâng cấp, kiểm thời gian chạy của các job dài (export, import, dọn dữ liệu), xem `docs/guides/module-authoring.md`.
- Access log, log panic (cả của plugin), span OTel (`url.path`) và `instance` của problem không còn ghi token presigned của `GET /api/v1/files/{token}`: path ghi là `/api/v1/files/[redacted]`, trường `route` vẫn là `/api/v1/files/{token}`. Response tải file (cả khi lỗi) gửi `Referrer-Policy: no-referrer`. Access log của ingress vẫn ghi đủ URI: xem mẫu che ở `docs/runbook.md` mục 7. Dashboard hay alert lọc theo `path` của route này cần đổi sang `route` (COR-13).
- Plugin (COR-06, N-11): id plugin được chứa `_`, nên prefix env của `inv` trùm biến của `inv_x`. Manifest khai tên kết thúc bằng `_DB_PASSWORD`/`_DB_URL` (mật khẩu, DSN DB của plugin khác hoặc của chính nó) nay bị từ chối, cả ở `webkit-plugin`; tên secret phải khớp `^WEBKIT_PLUGIN_[A-Z0-9_]+$` (chữ thường bị từ chối như schema của CLI). Khi cài cả `inv` và `inv_x`, secret của `inv` nằm trong `WEBKIT_PLUGIN_INV_X_` làm app dừng khởi động với thông điệp nêu cả hai id, và `Deps.Secrets.Get` từ chối đọc biến thuộc id dài hơn. Hạ thành log lỗi bằng `plugins.strict_env_namespace: false`, việc đọc vẫn bị chặn. Plugin trong repo không bị ảnh hưởng. API mới: `module.IsPluginDBCredentialEnv`.
- Lúc khởi động app kiểm cấu hình: key lạ trong `webkit.yaml`, biến `WEBKIT_*` lạ (kèm gợi ý tên gần đúng), giá trị không đúng kiểu, key không có tác dụng (`http.max_body_bytes`, `seed.roles`, `observability.tracing.enabled`/`.endpoint`) và `WEBKIT_KEYS_PAGE_TOKEN` ngắn hơn 32 byte (mọi `deploy_env`), không in giá trị (COR-05, COR-07). Mặc định mỗi mục là lỗi khởi động (xem Breaking); với `config.strict: false` chúng chỉ được ghi log `config <key>: ...` và app vẫn chạy. Tắt báo key lạ bằng `config.warn_unknown: false` (env `WEBKIT_CONFIG_WARN_UNKNOWN`). Đổi khoá page token theo `docs/runbook.md` mục 2.2. API mới: `config.Registry()`, `(*config.Config).Warnings()`.
- `config.strict` (env `WEBKIT_CONFIG_STRICT`, mặc định `true`, xem Breaking): lỗi khởi động liệt kê đủ các key. API mới: field `Config.Strict` (COR-08).
- Lỗi cấu hình (CQ-10): thông điệp không còn mã ticket (`SEC-18`, `SECREV L1`, `SEC-06`, `SSO-11`), vẫn bắt đầu bằng tên key và nói cách sửa (khoá `openssl rand -base64 32`, local dev đặt `WEBKIT_APP_DEPLOY_ENV=dev`). Ai grep log theo `SEC-18` cần đổi sang tên key. `serve` thiếu `WEBKIT_REDIS_URL` liệt kê luôn các lỗi cấu hình còn lại; lỗi cấu hình in một lần ra stderr, mỗi lỗi một dòng, còn log JSON chỉ ghi `webkit stopped: invalid config` với `kind=config`. Mã thoát giữ là 1. Cảnh báo `server.trusted_proxies` rỗng không còn hiện khi `deploy_env=dev`. Problem `forbidden` tại `/core/smtp/tls_mode` giữ code và pointer, chỉ bỏ mã ticket khỏi message. API mới: `config.ValidationError`.
- Helm: pod app nhận `GOMEMLIMIT` bằng 80% `resources.limits.memory` (409MiB với mặc định 512Mi) để GC biết giới hạn của container. Ghi đè hoặc tắt (`off`) bằng `runtime.goMemLimit`; `GOMEMLIMIT` đặt trong `extraEnv` được giữ. Tỷ lệ 80% chưa đo dưới tải (PRF-02).
- Experimental: các symbol `human_tx`, `machine_tx` và `CoreStats` được đánh dấu `// Experimental:`, không nằm trong cam kết SemVer và có thể đổi hoặc xoá ở bản MINOR (ARC-02, PR #106; danh sách trong `docs/guides/public-api.md`). Chỉ đổi comment và tài liệu.
- `rotate-keys` (cả `--dry-run`) thoát khác 0 sau khi in báo cáo nếu còn dòng không giải mã được, để runbook dừng trước khi gỡ khoá cũ; `--allow-failures` giữ hành vi thoát 0 như trước (COR-09, PR #103).
- `create-webkit-app` từ chối (mã thoát 2) khi bản phát hành chưa có tag và không có `--webkit-path` hay `--webkit-ref`, trừ khi truyền `--allow-unpublished`. `--webkit-path` được ghi dạng đường dẫn tương đối; `--absolute-paths` giữ cách cũ (CQ-07/CQ-08, PR #99).
- `webkit-plugin new`, `sync` và `add` nhắc chạy `go mod tidy`; `doctor` cảnh báo khi `go.mod` thiếu `require` cho `dependencies` của plugin (CQ-09, PR #110).
- Test tích hợp từ chối xoá schema `core` trên database có tên không giống DB test (`WEBKIT_TEST_ALLOW_DROP=1` để cho phép); `WEBKIT_TEST_DB` là biến chuẩn, `WEBKIT_TEST_DB_URL` là bí danh cũ (TST-02, PR #101). Job test Go của CI thất bại khi test bị skip do thiếu hạ tầng ngoài danh sách cho phép (TST-03, PR #102, #113).
- Ngân sách JS ban đầu chỉ còn một nguồn, 152 KB, có bảng chunk trong job summary (PRF-05, PR #96). Script đo hiệu năng từ chối chạy trên database không phải DB perf (PRF-07, PR #97, #108).
- Hướng dẫn nén ở ingress (Helm `values.yaml`, `NOTES.txt`, runbook): chỉ nén tài nguyên tĩnh, không nén `application/json` trên toàn ingress (PRF-03, PR #95).
- Tài liệu: trạng thái 1.0.0 là chưa phát hành (DOCP-02), `docs/ARCHITECTURE.md` liệt kê đúng component lõi (DOCP-03), runbook mô tả đúng `PAGE_TOKEN` và mã khôi phục MFA (DOCP-06), `docs/spec.txt` chuyển vào `docs/archive` và `docs/spec.md` là nguồn chuẩn (DOCP-01) (PR #91–#94).
- Xoá khỏi repo hai file tham khảo ở thư mục gốc: `Mockup giao diện chuẩn webkit.html` (khoảng 8 MB, bản đóng gói không đọc được dạng văn bản) và `Bộ chuẩn khung web webkit 1.docx` (nội dung đã có ở `docs/spec.md`). Ghi chú đối chiếu mockup vẫn ở `docs/ui-mockup-notes.md`, `docs/ui-mockup-gap.md`. Lấy lại bản gốc từ lịch sử git: `git show d9ae689:"<tên file>" > "<tên file>"`.
- Tìm kiếm danh bạ (`users_search`, `groups_search`, SDK `Directory.Users.Search` / `Groups.Search`) tìm được theo từ giữa tên: `van`, `van an` tìm `Nguyễn Văn An` (trước đó chỉ tiền tố tên và từ cuối). Thứ tự, phân trang, gấp dấu và giới hạn không đổi. Migration `202612281300` thêm bảng `core.user_name_words` / `core.group_name_words` (trigger giữ đồng bộ, backfill khi migrate) và bỏ `users_name_last_idx`; tạo/đổi tên người dùng chậm thêm khoảng 0,25 ms mỗi lần.
- Thống kê audit theo khoảng (`stats_audit_range`) đạt ngân sách 7/30/90 ngày ở 10 triệu sự kiện (p95 89 / 278 / 560 ms): migration `202612281310` thêm index phủ `audit_events_range_idx` (547 MB ở 10 triệu sự kiện). `CREATE INDEX` giữ SHARE lock các partition audit khoảng 20 giây; công thức dựng trước không khoá có trong header migration.
- CI và Docker Compose gọn lại: `@stoplight/spectral-cli` (6.17.1), `schemathesis` (4.4.1, cùng bản với job DAST), `govulncheck` (v1.1.4) và `go-licenses` (v1.6.0) ghim phiên bản thay cho `latest`; bỏ biến `WEBKIT_PLUGIN_REPORTS_DB_PASSWORD` không còn ai đọc (reports đã chuyển vào core); `docker-compose.yml` chỉ publish cổng Postgres và Mailpit trên `127.0.0.1` (Redis đã vậy), cổng webkit 8080 giữ nguyên; bỏ dòng trùng trong `.gitignore`, `/ls` và `/sh` trong `.dockerignore`.
- Phân trang Directory SDK đọc trước một dòng (không COUNT): `Page.Next` chỉ có khi còn dòng phía sau, nên trang cuối không còn rỗng (infinite scroll, autocomplete). Trước đây một trang đầy luôn có `Next`. `testkit.Directory` theo cùng quy tắc.
- Bảo mật plugin (PR-15E): quyền EXECUTE trên hàm `core_api` giờ cấp, thu và kiểm theo chữ ký đầy đủ (schema, tên, kiểu
  tham số) thay vì theo tên. Một overload thêm sau không còn thừa hưởng quyền của hàm trùng tên; overload chưa khai báo làm
  migrate job báo lỗi. Quyền của plugin hiện có không đổi (migration `202612281400_core_api_function_signatures.sql`).
- Duyệt năng lực plugin: giá trị `datasets_read` là dataset lõi giờ hiện mức rủi ro lấy từ catalog core_api.
- Trình tạo dashboard dễ dùng hơn: chia khối "Thông tin chung" và "Nguồn dữ liệu"; mỗi nguồn là một thẻ đánh số, xoá
  bằng nút biểu tượng; chỉ số chọn dạng chip, bộ lọc gọn một dòng có nút bỏ; chia sẻ dùng công tắc. Bản xem trước tự
  cập nhật sau mỗi lần chỉnh (giữ kết quả cũ mờ đi khi đang tải), nằm cố định ở cột phải trên màn hình rộng.
- Dashboard gọn và mượt hơn: tab gạch chân thay cho thẻ lồng thẻ; một thanh công cụ (làm mới, sắp xếp bố cục, menu
  "Thao tác khác" gồm sửa, nhân bản, ẩn, xoá) và giờ cập nhật dữ liệu. Widget bỏ dòng "n dòng · n chiều · n chỉ số", nút
  chuyển biểu đồ/bảng/danh sách thành biểu tượng trên tiêu đề, trạng thái không có dữ liệu có biểu tượng. Đổi khoảng
  thời gian hoặc làm mới giữ số liệu cũ (mờ đi) tới khi có số mới thay vì trang trắng; lần tải đầu hiện khung xương.
- Gói JS ban đầu nhẹ hơn khoảng 5 KB gzip (152,00 xuống 146,8 KB): bộ chữ lõi tiếng Anh chỉ tải khi người dùng dùng tiếng
  Anh; tiếng Việt (mặc định, dự phòng) vẫn nạp sẵn.
- Nhật ký kiểm toán: chọn nhanh khoảng ngày là một danh sách (Tất cả thời gian, 7/30/90 ngày qua) giống bộ chọn thời
  gian của dashboard; ngày chọn tay hiện "Khoảng tuỳ chọn".
- Giao diện: dashboard có sẵn hiện tên và mô tả theo ngôn ngữ người dùng (không còn tiêu đề tiếng Anh). Giá trị trong
  biểu đồ dùng nhãn của dataset (`value_labels`, ví dụ "Hoạt động" thay cho `active`). Nút chuyển kiểu hiển thị là một
  nhóm nút rõ ràng (Biểu đồ / Bảng / Danh sách). Trục biểu đồ co theo bề rộng thẻ nên chữ không còn bé trên điện thoại.
  Đường dẫn không tồn tại hiện trang 404 bên trong khung app (còn menu và thanh trên). Nhật ký kiểm toán hiện tên đối
  tượng (`target.name`) thay cho id với người dùng, nhóm, vai trò, tài khoản dịch vụ, token và báo cáo.
- Q2: pool DB của plugin mặc định 2 (trước 4), trần `plugins.max_db_pool` mặc định 8 (trước 16); pool plugin không giữ
  kết nối rảnh (`plugins.db_pool_idle_time` 2 phút, lifetime jitter 20%). `webkit_db_pool_*` nay có nhãn `plugin`
  (`""` = pool core): truy vấn cộng gộp cũ nay tính cả pool plugin, lọc `{plugin=""}` để chỉ lấy pool core.
  Pod cũ chạy với tổng kết nối vượt `max_connections` sẽ không khởi động được: giảm pool/replica, dùng PgBouncer hoặc
  đặt `db.allow_overcommit: true`.

### Fixed

- Audit chain verification: an unchanged event no longer verifies as tampered (`event_hash_mismatch`) when its changes hold an integer above 2^53, a `json.Number` such as `"1.10"` or `"1e3"`, or a `json.RawMessage` number. A plugin audit entry holding a float of 1e21 or more, or below 1e-6, is no longer quarantined as forged (`webkit_audit_plugin_forged_total`, breaker). The writer, the plugin drain and `VerifyChain` now hash every number in the form PostgreSQL gives back from `jsonb`. Events and queued entries written before this change keep verifying (see `docs/DECISIONS.md`); run chain verification only once every pod runs this release. A number whose exponent would expand it by more than 1024 digits (or 1 MiB per entry) is refused when written.
- `webkit_audit_events_total` counts a plugin audit entry once, after the drain that chains it commits (it was counted when queued and again when chained). The quarantine, forged and duplicate counters of the drain are counted after its commit, so a drain that rolls back and runs again does not count its rows twice.
- Plugin audit read-your-writes: the drain after a plugin request no longer stops after 200 entries when one plugin has more queued; it goes on, within its time bound, while a plugin fills its share of a batch.

- Idempotency: a `415 Unsupported Media Type` refusal is no longer stored, so a retry with the same `Idempotency-Key` and the corrected `Content-Type` runs. `MemoryStore` can no longer overwrite the record of a request that took over an expired key.
- Pagination: list `page_token`s are bound to their collection and filters (search, saved filters, per-user and per-account lists, and other lists that shared a signing namespace); a token used with another query or list is `400 invalid_request`. Tokens issued before the upgrade for these lists are rejected once: restart from the first page.
- Pagination: a request without `page_size` now respects `limits.page_size_max` when it is below 50.
- CI: the public API gate reports a new required member on a stable TypeScript type even when the member is marked experimental, and no longer counts a renamed `docs/DECISIONS.md` heading as the new section an approval needs.
- `create-webkit-app`: the generated README explains every file to edit when a dev port changes (including `compose.yaml`), and `--help` states that `--allow-unpublished` lifts the refusal. First-run, plugin walkthrough, upgrade and configuration docs corrected to match the code.
- Plugin audit backpressure: a runner request that finds the drain loop more than 200 entries behind now waits for the drain pass in flight on its pod, and retries for up to one second while another pod's drain holds the oldest entries. Before, its own drain skipped the rows that drain held and returned at once, so the request was not slowed down.
- Plugin audit read-your-writes: the audit entries of an isolated plugin's batch (`platform/batch`, e.g. `resources:batchUpdate`), and entries a plugin writes on a savepoint of the host transaction, are again chained into `core.audit_events` before the response, instead of up to a second later by the drain loop.
- Plugin audit backpressure: the host's estimate of the plugin audit backlog now counts queued entries instead of transactions, so runner requests that write two or more audit entries per transaction wait for a drain once 200 entries are behind, as documented.
- Jobs: the claim lease of a running job is now set and checked with the database clock, so clock differences between replicas no longer make one take over a job that another is still running.
- `Idempotency-Key`: a failure to record how a request ended (complete or release of the key) is logged at Warn and counted in `webkit_best_effort_failures_total{op="idempotency.complete"|"idempotency.abort"}` instead of being dropped.
- `Idempotency-Key`: a 412 or 428 (precondition) response is no longer stored, so a retry with the same key and the current `If-Match` runs instead of replaying the old error for 24 hours.
- Web: reordering a table keeps the selection column first, switch descriptions are linked to their controls, plugin settings tabs are restored from the URL, plugin tab titles and report filter values are translated, and removing a report row keeps the others.
- Web: audit filters and pagination survive opening an event, focus returns after choosing a date, and dashboard editing controls and profile actions stay usable on compact layouts.
- `create-webkit-app` no longer treats a git tag as proof that the npm packages are published: while npm publishing is on hold it refuses (exit code 2) to generate an app that asks npm for `@hieunyit/webkit-*`. Use `--webkit-path <checkout>`, or `--allow-unpublished` if you provide the packages.
- `create-webkit-app --webkit-path`: the generated README lists the setup the checkout needs (`npm ci && npm run build:libs`, the plugin CLI dependencies) instead of asking for a registry token, and states the current limits. New projects include a sample module test.
- `webkit-plugin new` checks its dependencies before writing files and says to run `sync` when sync fails; its output and the generated plugin README say that the plugin must be enabled after the first deploy.
- Redis job transport: a due job could start one redispatch window late (60 s, sometimes 120 s or more). A worker that received the job's stream entry while the row was briefly locked, or while its replica could not take the job (plugin at its worker cap), acknowledged the entry and the job stayed marked as published. A worker given a job id now waits for the short row lock, and a job it cannot take can be published again after one second. A job still runs at most once.
- Redis job transport: when a pod stopped after it claimed a due job for publishing and before it published it, the job waited a full minute before another pod published it. The claim is now confirmed after the publish, and an unconfirmed claim is taken over after `jobs.redis_dispatch_claim_timeout` (5 s). A job still runs at most once; a second stream entry is acknowledged without running it.
- `core_api.stats_logins_range` and `core_api.stats_audit_range` always plan their audit query with the call's date range (`plan_cache_mode = force_custom_plan` on the function, migration `202612290800`). Since the pools stopped forcing custom plans, `stats_logins_range` switched to a generic plan after 5 calls in a session that scanned every audit event of the range: 2-3x slower from a 5-day range up. The other `core_api` functions were measured faster with generic plans and are unchanged (docs/PERF.md, B8).
- Objects of a batch refused for lack of right by an in-process isolated (sealed) plugin are now audited (`authz.permission_denied`) with the core recorder; the target type comes from the route and only a permission the batch itself checked is recorded. Out-of-process plugins still only count the lost entry (`webkit_best_effort_failures_total{op="audit.permission_denied"}`) (B7-K).
- A stored passkey that no longer decodes is logged and counted (`webkit_best_effort_failures_total{op="stored.decode"}`) instead of being skipped silently; it still cannot be used to sign in (B7-N10).
- Expired job leases are also reclaimed by the background reclaim loop, so a process whose job workers are all busy in long or stuck handlers still requeues or fails jobs abandoned by a dead worker (B7-N08).
- `GET /imports/{import_id}/rows` always returns `changes` and `errors` (empty arrays when none), as the OpenAPI contract requires (B7-I).
- `go/platform/batch`: a failed object no longer leaves its savepoint open (each later write used to add one more subtransaction), and with `Spec.Versioned` a refusal that `Apply` audited itself is no longer audited a second time (B7-L).
- Helm `config.observability.tracing.enabled`/`endpoint` had no effect; they are now written to `webkit.yaml` as `observability.tracing` and `observability.otlp_endpoint`. The default `networkPolicy.egress.otel.port` is now 4318 (the app exports OTLP over HTTP only).
- Helm alerts `WebkitSLOErrorBudgetFastBurn`/`SlowBurn` now fire on low-traffic services: the 5xx ratio is no longer divided by at least 1 request/s. The ratio alerts require `metrics.prometheusRule.thresholds.error5xxMinCount` (default 5) failed requests in their window.
- `deploy/db-roles.sql` lets the app login switch to `webkit_privacy` (without inheriting it), so the audit anonymisation job works when `WEBKIT_DB_PRIVACY_URL` is unset. Existing databases: run `GRANT webkit_privacy TO webkit_login WITH INHERIT FALSE, SET TRUE;`.
- Stored data that cannot be read is no longer ignored (CQ-04). A session with unreadable pending data is treated as invalid; confirming an SSO link with an unreadable pending record returns `invalid_state_transition`; an unreadable setting is shown as the value in force (the secure side for the session and password policies, the default otherwise) and user preferences as defaults, logged and counted (`op="stored.decode"`). An IdP groups claim that is not a list of strings now grants no group.
- An unreadable stored `core.session` or `core.password_policy` no longer falls back to a looser `webkit.yaml` value: MFA is required and the stricter of the configured and built-in limits applies. A session with unreadable pending data is also deleted.
- `PATCH /settings` repairs an unreadable stored setting: the patch is merged onto the value `GET` shows for the key, so it never stores a looser session or password policy than the one in force (`null` removes the stored value).
- Errors that were discarded in the core packages are now returned or recorded (CQ-06), including failed lookups of the token restriction of an import, of a role code on invite and of the group tables on SCIM deprovisioning. Failed cleanup steps are counted as `op="housekeeping"`. Sending mail now fails (and is retried) when the SMTP setting cannot be read, instead of falling back to the default server.
- Import/export không còn chạy với tham số rỗng khi JSONB đã lưu bị hỏng (CQ-04). Trước đây lỗi giải mã bị bỏ qua: export với `filter` hỏng xuất **toàn bộ** dòng, import với `params` hoặc `raw_data` hỏng vẫn validate/commit. Nay job chuyển sang `failed` (`last_error.code` = `internal`, `detail` như `stored export filter is unreadable`), nguyên nhân giải mã ghi vào log; `:commit` của kind có snapshot trả 500 `internal` và không xếp job. Danh sách dòng import vẫn trả 200, bỏ trường hỏng, log Warn và tăng `webkit_best_effort_failures_total{op="dataio.import_row_decode"}`.
- Dữ liệu JSON đã lưu bị hỏng không còn bị bỏ qua im lặng (CQ-05): kiểm chuỗi audit báo `event_hash_mismatch` khi `changes` không đọc được; các chỗ chỉ hiển thị (thông báo, mô tả quyền, cài đặt và vi phạm của plugin, lỗi job, `changes` của audit, header phát lại idempotency) giữ giá trị rỗng, ghi log và tăng `webkit_best_effort_failures_total{op="stored.decode"}`. Gói dữ liệu cá nhân xuất nguyên `query` của bộ lọc đã lưu.
- Chi phí DB của xác thực máy (CronHub CH14, F3): mỗi request của runner lập kế hoạch (planning) cho join 8 bảng của truy vấn xác thực credential (80-140 ms mỗi lần, đo trên 1000 máy) và join 6 bảng trong `core_api.machine_require`. `authenticateMachine` nay dùng cùng các điều kiện dưới dạng ba `EXISTS ... OFFSET 0` quanh một lần tra khoá `token_hash` (planning còn ~2 ms), migration mới `202612290506` thay nhánh `require` của `machine_require` bằng các tra cứu theo khoá (cùng khoá `FOR SHARE`, cùng lỗi `insufficient_privilege`, cùng chữ ký). Không cache: thu hồi, đổi trạng thái SA/owner/binding/quyền vẫn có hiệu lực ở request kế tiếp (test `TestMachineAuthorizationConditionsAreRevalidatedPerRequest`, `TestMachineRequireRevalidatesBindingInTransaction`). Truy vấn trao đổi/gia hạn credential giữ nguyên (hiếm, và khoá hàng).
- `TickSchedules` không còn dừng ở dòng `core.job_schedules` của job mà bản đang chạy không đăng ký (F5): sau khi rollback plugin, dòng của job bản mới (vd `cronhub.incidents`) là dòng đến hạn sớm nhất, bị claim trước ở mọi tick rồi bỏ cuộc nên MỌI cron job nền tảng đứng cho tới khi gỡ tay. `ClaimDueSchedule` chỉ claim các tên đã đăng ký, dòng lạ được giữ nguyên (không xoá, không đẩy `next_run_at`, bản mới quay lại vẫn thấy) và được log cảnh báo (`job`, `reason=unregistered_job`) tối đa một lần mỗi 10 phút cho mỗi tên. Test `TestTickSchedulesSkipsUnregisteredJobRows`.

- Lỗi ghi audit không còn bị nuốt (CSV đồng bộ, từ chối quyền, đăng nhập sai, đăng xuất, đọc hàng loạt, ID token không hợp lệ, forward `core.audit.recorded`): ghi log và tăng `webkit_best_effort_failures_total{op}`. Forward lỗi không còn làm hỏng transaction của thao tác; khi đó SIEM có thể thiếu sự kiện, theo dõi `op="audit.publish_recorded"` (CQ-03).
- Khoá tài khoản do không hoạt động chỉ áp dụng cho người đã được cảnh báo ít nhất 7 ngày trước trong đợt không hoạt động hiện tại; người quá hạn chưa được cảnh báo sẽ được cảnh báo trước. Gửi cảnh báo lỗi thì không đánh dấu đã cảnh báo và được thử lại ở lần chạy sau (COR-04, PR #112).
- Log ghi từ context không có logger nay cũng đi qua bộ che dữ liệu: `webkit.New` đặt logger của app làm `slog` mặc định (PR #109).
- Lỗi gửi thư sau khi thay đổi đã commit (lời mời, reset MFA, đặt lại mật khẩu, thông báo đổi email, thông báo đăng nhập) được ghi log và đếm thay vì bị nuốt (CQ-02, PR #116).
- `anonymize-copy` xoá thêm thông tin đăng nhập, token và các hàng đợi còn chứa dữ liệu cá nhân, chạy `AnonymizeProvider` của module và plugin; khi một provider plugin lỗi, bản sao được đánh dấu `partial` và lệnh thoát khác 0 (chạy lại tới khi thoát 0) (COR-01, PR #104).
- `machine_tx` (review 0dd9b33): ghi danh runner chỉ gắn được vào service account do chính người ghi danh sở hữu (trước đây gắn được vào SA của người khác và chiếm slot `machine_sa`); `core_api.machine_require` kiểm proof người dùng (quyền `<plugin>:manage`, đúng scope, có nâng quyền) và tiêu thụ nó trước mọi INSERT/UPDATE, nên 409 không lộ trước khi xác thực người. Proof máy bị từ chối bị xoá ngay (SKIP LOCKED), `RequireInTx` kiểm mức cô lập giao dịch (`auth.ErrMachineTxIsolation`), job dọn proof chạy độc lập cho người và máy, từ chối ở cổng và trao đổi credential được log cảnh báo. Migration `202612290505` sửa tại chỗ vì chưa phát hành. Test `TestMachine*` trên PostgreSQL thật (đua gia hạn/thu hồi, trạng thái plugin, SA trùng 409).
- Web client (review 4): `api.downloadBlob` dùng chung xử lý lỗi với `requestRaw` (tự gửi lại 429, hook xác thực lại, thông báo dữ liệu cá nhân và bảo trì, `requestId` trong lỗi 401) và nhận thêm `AbortSignal`; trường `null` trong thân lỗi (`requestRaw`, `upload`) không còn xoá `title`/`status`/`code`/`request_id` mặc định, thân JSON thiếu `code` nhận mã theo status; `setCachedEtag` trong `api` của plugin nay ném lỗi. `check:i18n` báo lỗi khi chỉ có một trong hai file vi/en và nhận `useTranslation("ns")` dùng nháy kép.
- Web: sau khi đổi tài khoản (tab khác đăng nhập người khác), lần chọn scope đầu tiên của người mới không còn bị `useScopeUrlSync` xoá. Bật `react-hooks/rules-of-hooks` và `react-hooks/exhaustive-deps` (mức `error`) cho `web/`; `webkit-plugin check` thêm `rules-of-hooks` cho frontend plugin (plugin `trusted`: cảnh báo).
- Trợ năng web (review 4): viền ô nhập (`Input`/`Select`/`Textarea`/`Checkbox`/`OtpInput`, `Switch` tắt) dùng token mới `--wk-control-border` đạt >= 3:1 ở cả hai theme (WCAG 1.4.11, `check:contrast` kiểm cặp này; thẻ và đường kẻ giữ `--wk-border`); shell có liên kết "Bỏ qua tới nội dung chính", khoá cuộn nền khi mở ngăn kéo di động, thanh trên không giữ độ rộng sidebar khi đã thu gọn; `DataTable` đổi độ rộng cột được bằng phím mũi tên, nút trong menu Cột đủ 24px và đọc tên tiêu đề cột; `DropdownMenuCheckboxItem` hiện lại dấu chọn; `ConfirmDialog` không còn id cố định; `Switch` chuyển tiếp ref; vòng focus của biểu đồ báo cáo dùng `--wk-focus` (trước đó là `--wk-ring` không tồn tại).
- Review 4 backend (mức thấp): authorizer lười của middleware export CSV từ chối (`internal`) khi chưa có `Authz` thay vì cho qua, và `ScopeFilter` không còn panic; limiter Postgres không còn giữ mãi pool `nil` nếu bị gọi trước khi pool sẵn sàng (dùng limiter theo pod tới lúc đó); `mcp_tools` đã duyệt không còn bị mất khi plugin ở `pending_approval`; `/api` trả 404 problem+json như `/api/...`; `security.txt` mặc định lấy đúng tên máy của `app.base_url` (bỏ cổng và đường dẫn); hash Argon2 giả được tính khi tạo auth service thay vì lúc nạp package; các lỗi của `POST /mcp` trả RFC 9457 `application/problem+json` với mã lỗi ổn định (mã HTTP giữ nguyên) thay vì văn bản thuần; xác nhận passkey vào factor không còn hay không thuộc người dùng trả `not_found` và không lưu credential; OIDC: ngoài `deploy_env=dev`, issuer không phải `https` bị từ chối trước khi discovery (địa chỉ IP nội bộ vẫn được phép).
- Mã khôi phục MFA (review 4): mã mới được lưu bằng HMAC-SHA256 với khoá con của keyring `WEBKIT_KEYS_TOTP` (khoá phiên bản hiện tại), gắn user id, thay vì sha256 không muối/không khoá (~49,5 bit, brute-force offline được từ bản dump DB cho mọi người dùng). Ký tự của mã được lấy mẫu loại bỏ (byte >= 248) thay vì `% 31` bị lệch. Mã cũ (sha256) vẫn dùng được một lần tới khi dùng hoặc tạo lại; mã tạo dưới phiên bản khoá cũ vẫn khớp khi keyring xoay vòng (thử mọi phiên bản còn trong keyring). Không đổi schema; query `RecoveryUseAny` tiêu thụ đúng một dòng. Test `TestRecovery*`.
- `human_tx` (review 6731ddc/c4076cc): người gọi không có quyền không còn tạo được dòng `core.human_tx_proofs` không giới hạn. `RequireInTx` kiểm quyền (qua `Authz` của host) và cửa sổ nâng quyền trong Go trước khi ghi proof; hàm SQL vẫn là nơi quyết định, proof bị DB từ chối được xoá ngay. Job `auth.human_tx_proof_cleanup` xoá theo lô 1000 dòng tới khi hết proof hết hạn (ngân sách 30 giây mỗi lần chạy) thay vì 1000 dòng mỗi 15 phút. Migration mới `202612290504` cho `core_api.human_require` khoá nhẹ nhất mà vẫn chặn thu hồi: phiên `FOR KEY SHARE` (thu hồi là `DELETE`), người dùng, thành viên nhóm, role binding `FOR SHARE` (trước là `FOR UPDATE`, chặn cả insert có FK tới người dùng và cập nhật `last_seen_at`); proof chỉ bị khoá lúc tiêu thụ. Giao dịch plugin `REPEATABLE READ`/`SERIALIZABLE` (không bao giờ thấy proof) bị từ chối bằng `auth.ErrHumanTxIsolation` trước khi ghi gì. Từ chối của DB (SQLSTATE 42501) trả `module.ErrPermissionDenied` thay vì `*pgconn.PgError`. Audit mới `auth.human_tx_authorized` / `auth.human_tx_denied` (ghi sau request, không bao giờ trong giao dịch plugin đang mở) và log cấp/từ chối với khoá trong allowlist. Migration `202612290503` thêm `IF NOT EXISTS` (an toàn với DB đã chạy: goose không chạy lại). Test `TestHumanTxReview_*`.
- Storage seal (review 6043815): dòng `sealed` vĩnh viễn nay bị giới hạn: mỗi namespace tối đa `max_objects` khoá niêm phong (cột mới `core.storage_namespaces.sealed`, backfill trong `202612290504`), vượt thì `ErrStorageQuota` và không ghi gì. Seal mới ghi audit `storage.object.seal` (namespace, key), kể cả khi khoá chưa từng tồn tại; seal lặp lại không đếm, không audit. Test `TestR_3_SealsAreBoundedAndAudited`.
- Review3 backend (mức thấp): pool `WEBKIT_DB_PRIVACY_URL` nay cũng `SET LOCAL ROLE webkit_privacy` và báo lỗi rõ ràng, đóng khi login không phải (hay không là thành viên của) role này, thay vì ẩn danh `audit_pii` bằng quyền của login app; `pluginiso.URL` coi `deploy_env` không hợp lệ là production (bắt buộc `verify-full` cho `WEBKIT_PLUGIN_<ID>_DB_URL`); `runCached` của reporting chia sẻ kết quả/lỗi của leader cho mọi caller đang chờ cùng lần điền cache, không thử lại tuần tự rồi trả `unavailable` chung chung; `notifyutil.SendBestEffort` ghi log và trả về khi `tx` nil thay vì panic; `tools/contract/rolling-upgrade.sh` chờ từng server sau SIGTERM, chấp nhận thoát 0 (hoặc 143) và vẫn hỏng khi mã thoát khác.
- Web (review 3, mức thấp): dashboard đang sửa nháp không còn ghép kết quả của bản đã lưu với widget nháp theo vị trí (ghép theo nguồn, widget chưa khớp hiện trạng thái đang tải, `aria-busy`); hộp duyệt chính sách integration chỉ gửi `policy_hash` lúc mở và báo phải mở lại nếu dữ liệu đã đổi; sửa nhanh trong `DataTable` không gửi lại giá trị đã bị từ chối khi blur; wildcard `datasets_read` không khớp dataset nào hiện nhãn rủi ro không xác định (vi + en).
- `webkit-plugin check`, gợi ý `perf/n-plus-one`: nhận helper truy vấn bắc cầu (helper gọi helper gọi query, tới điểm cố định), helper nằm trong function literal (gọi ngay hoặc gán vào biến) và helper ở package khác của cùng plugin (analysis fact); nhận thêm `Exec`, `QueryFunc`, `SendBatch`, `CopyFrom` của pgx trong vòng lặp. Testdata `plugins/hints/backend/loops.go`. Test frontend của plugin đã được vitest thu thập (đã kiểm chứng), không đổi cấu hình.
- Kiểm tra TLS production của `db.url`, `db.migrate_url` và `db.listen_url` đọc `sslmode` đầu tiên trong DSN, còn pgx dùng giá trị cuối (và hiểu `ssl=true` ở cuối là `sslmode=require`). DSN như `?sslmode=verify-full&sslmode=disable` qua được kiểm tra nhưng kết nối không TLS. Giờ cả ba key được kiểm theo cấu hình TLS mà pgx thực sự dùng, trên mọi host, giống `db.privacy_url`.
- Nâng `jsdom` (chỉ dùng cho test) từ 25.0.1 lên 31.3.0 để có `parse5` 8.1.1, vá GHSA-wp8c-jm64-5g84 (DoS do ghép low-surrogate sai), lỗ hổng làm bước `npm audit` của CI fail.
- Migrate đồng thời không còn treo (review R-10): migrator chờ khoá `core.locks` giữ một câu lệnh có snapshot, còn `CREATE INDEX CONCURRENTLY` của migrator đang giữ khoá chờ mọi snapshot cũ, nên hai bên chờ nhau tới hạn Job khi có hai migrator (Job và `migrate.on_start`, hay Job chạy lại) trên database mới hoặc bản có migration tạo index CONCURRENTLY. Bên chờ nay thử khoá theo từng lần ngắn (`lock_timeout` 200 ms). Test `TestR10_WaitingMigratorDoesNotBlockConcurrentIndex`.
- Privacy đóng khi lỗi (review B2.1-B2.3): middleware thông báo dữ liệu cá nhân trả 503 `unavailable` (kèm `Retry-After`)
  khi không đọc được phiên bản thông báo hay xác nhận của người dùng, thay vì cho request đi qua. Job ẩn danh `audit_pii`
  chạy trong một giao dịch: không có `WEBKIT_DB_PRIVACY_URL` thì dùng pool của app nhưng `SET LOCAL ROLE webkit_privacy`
  (login app phải là thành viên role này, nếu không job báo lỗi rõ ràng), không bao giờ cập nhật bằng quyền của app; lỗi
  một dòng rollback cả lô, lỗi đánh dấu hoàn tất được trả về để job thử lại. `POST /users/{id}:anonymize` không còn bỏ qua
  lỗi khi huỷ khoá, xoá phiên, identity, PII đăng nhập hay ghi yêu cầu: mọi bước rollback cùng nhau và lần thất bại được
  ghi audit `privacy.anonymize` với `result=failure`. `webkit anonymize-copy` chạy trong một giao dịch và báo lỗi thay vì
  báo thành công khi còn sót PII.
- Lỗi bị nuốt (review 2, A2/A3): `PATCH /roles/{id}?dry_run=true` trả lỗi khi đếm binding/người dùng thất bại (trước đó trả 0); xoá role binding báo lỗi khi đọc role thất bại thay vì coi là role thường (bỏ qua thu hồi phiên admin); thông báo gửi sau khi gán binding (`core.access_changed`) và thêm thành viên nhóm (`core.group_member_added`) chạy trong savepoint, lỗi chỉ được ghi log (`notification not delivered`) và thay đổi đã lưu được giữ. `PATCH /me/notification-preferences` đọc một lần, ghi một lần trong một transaction: lỗi giữa chừng không lưu mục nào; hợp đồng API không đổi.
- Plugin (R-02/R-03, review L1–L3): plugin không còn nhận các hook chỉ dành cho core (`Provide` của `module.ServiceProvider` với Deps dùng chung của core, `SetRegistry`, `SetPluginGate`); plugin cài một hook đó bị đánh `failed` (`capability_violation`, kind `core_hook`), plugin `critical` dừng Build. Khi có DB, plugin mất dòng `core.plugins` sau khi khởi động là `disabled` ở mọi nơi (gate HTTP, job, service, `enabled_plugins`, capabilities rỗng) thay vì `enabled` không có quyền nào. Deploy bỏ hết plugin (1 → 0) vẫn đồng bộ `core.plugins`: dòng của plugin vắng mặt chuyển `missing` (không xoá, giữ bản duyệt), deploy lại (0 → 1) chạy lại trên bản duyệt cũ.
- Luật chống tự cấp quyền cho service account (review2 B3): "người tạo SA" và "người đã mint token cho SA" giờ lưu trong bảng `core.service_account_controllers` (migration `202612290400`, backfill từ audit) ngoài điều kiện suy ra từ `core.audit_events` (hai nguồn hợp lại), nên retention/tách partition audit không còn cho phép họ tự gán role cho SA đó. Không hẹp hơn trước; chi tiết trong `docs/DECISIONS.md`.
- Plugin workspace (R-01): dọn dẹp không còn xoá file/thư mục lạ trong `plugins.workspace.dir`. Dữ liệu nằm ở
  `<dir>/webkit-workspaces/<deployment>/<plugin>` (`plugins.workspace.deployment`, mặc định suy từ `app.name`) với file
  đánh dấu `.webkit-workspace`; chỉ thư mục plugin thật (không theo symlink) trong thư mục có đánh dấu mới bị xoá; app
  từ chối khởi động khi `dir` chứa dữ liệu không do webkit tạo. Quota đếm đúng khi nhiều writer cùng file (truncate,
  append đồng thời, sweep giữa lúc ghi); `Close` đóng mọi thư mục plugin đang mở.
- Frontend (review vòng 2, P1): trang Báo cáo hiện đúng trạng thái tải/lỗi của bản xem trước nháp (trước đây dùng kết quả đã lưu); chính sách integration có trạng thái tải/lỗi, gặp 409 thì đóng hộp duyệt để duyệt lại đúng `policy_hash` mới và không còn hiện lỗi cũ khi mở lại; bulk action của plugin nhận `api` đã thu hẹp (pluginApi); `datasets_read` dạng `*` / `<module>.*` hiện nhãn rủi ro của các dataset nó phủ; sửa tại chỗ trong DataTable không gửi hai lần (Enter rồi blur) và giữ ô sửa khi lưu lỗi. Giới hạn 92 ngày của audit khi drill-down vốn đã được báo trước ở trang audit; thêm test.
- Drill-down từ báo cáo sang nhật ký audit lấy giao của bucket ngày UTC với khoảng lọc của chính báo cáo (báo cáo lọc 12:00-15:00 không còn mở cả ngày). Khoảng nửa mở `[from, to)` đi suốt UI, API và SQL: `GET /audit-events` (và xuất audit) nhận thêm `occurred_until` (cận trên loại trừ, không dùng chung với `occurred_before`); ngày chọn ở trang audit gửi 00:00 ngày kế thay cho 23:59:59 nên không mất sự kiện ở giây cuối. `occurred_before` và link cũ giữ nguyên nghĩa.
- Tìm kiếm danh bạ với tên chứa nhiều khoảng trắng/tab/xuống dòng (review D3): `core.name_fold` giờ gộp mọi chuỗi ` \t\n\r\f\v` thành một dấu cách cho cả tên lưu trữ và câu truy vấn, nên `Nguyễn  Văn` tìm được bằng `van`/`nguyen van`; adapter trusted, SDK isolated và `moduletest` (`FoldName`) cho cùng kết quả. Migration `202612290300` dựng lại `users_name_fold_idx`, `groups_name_fold_idx` và hai bảng `*_name_words` (khoá bảng trong lúc dựng).
- `webkit-plugin` kiểm tra core_api bị thiếu đối tượng (review G1): view hoặc hàm `core_api` mà grants của plugin cần nhưng đã bị DROP làm `verifyCoreAPI` (migrate job, provision ngoài) thất bại với `dropped view ...` / `dropped function ...` thay vì im lặng bỏ qua.
- MCP (`POST /mcp`, review B4): token cá nhân khoá theo scope có `mcp:connect` không còn luôn bị 403; quyền kết nối được kiểm tại chính scope của token (như lúc tạo token ở `POST /me/api-tokens`). `webkit_search` đi qua đúng dịch vụ của `GET /search`: token khoá scope tìm như `GET /search?scope=<scope của token>` (chỉ provider hỗ trợ scope trả kết quả, không còn hit ngoài scope); kết quả có dạng `SearchResult` (`type`, `module`, `id`, `title`, `subtitle`, `link_path`). Công cụ của plugin vẫn kiểm quyền toàn hệ thống nên không hiện với token khoá scope. Một công cụ panic chỉ trả kết quả lỗi cho lần gọi đó, được log (plugin: `webkit_plugin_panics_total{kind="mcp"}`) và audit `mcp.tool_call` thất bại với `panic: true`.
- `webkit-plugin context capabilities` và Developer MCP `webkit_capability_lookup` tra được dataset (`core.jobs`, ...) và logical capability (`reporting.audit.aggregate`, ...) của `catalog.yaml` (review DX2).
- Dashboard → nhật ký audit: dataset gom theo ngày UTC nhưng drill-down truyền ngày rồi trang audit lọc theo ngày địa phương
  nên số sự kiện có thể lệch (vd Asia/Ho_Chi_Minh, ngày 18 UTC+7 là 17/12 17:00 UTC đến 18/12 17:00 UTC). Nay drill-down
  truyền đúng khoảng UTC `[from, to)` của bucket dưới dạng timestamp RFC 3339; trang audit nhận timestamp này (link cũ
  dạng ngày vẫn nghĩa như trước) và thẻ dashboard có cột ngày hiện nhãn "UTC". Ý nghĩa dataset không đổi.
- Lọc nhật ký kiểm toán theo kết quả "Thất bại" không ra sự kiện nào: giao diện và spec dùng `failed` trong khi server lưu
  và trả `failure` (lọc `failure` còn bị 422). Nay `AuditEvent.result` và tham số `result` dùng `failure`; `failed` vẫn
  được nhận và hiểu là `failure`, link cũ `?result=failed` vẫn mở đúng.
- Sửa nhãn nút xoá thẻ ở chế độ sắp xếp bố cục hiện nguyên "Bỏ nguồn {{n}}", và lựa chọn bỏ bộ lọc trong hộp cấu hình thẻ.
- Nhật ký kiểm toán: ô "Đến ngày" không còn bị cắt chữ ("2026-12..."); hai ô ngày rộng theo nội dung.
- Đổi ngôn ngữ (menu người dùng hoặc Cài đặt) áp ngay và giữ khi chuyển trang. Trước đây hồ sơ trong app vẫn mang ngôn
  ngữ cũ nên giao diện bị đổi ngược lại cho tới khi tải lại trang.
- Plugin inventory: ô chọn khách hàng trên thanh trên chỉ liệt kê các khách hàng người dùng có vai trò (lấy từ
  `GET /me/permissions`), và ẩn khi không có. Trước đây nó cố định hai khách hàng mẫu mà API không nhận.
- `create-admin EMAIL --name TÊN` không còn lấy chữ `--name` làm một phần tên; cờ lạ bị từ chối.
- Hàng đợi qua Redis: worker đọc stream với `BLOCK 0` (chờ vô hạn) nên mỗi lần hàng đợi trống bị coi là Redis sập, làm cả
  client Redis tạm ngưng (rate limit và cache phiên chuyển về PostgreSQL). Lỗi trả lời của Redis như `NOPERM` không còn bị
  coi là sập. Bộ điều phối không còn quay vòng liên tục khi Redis sập, và không ghi log mỗi lần poll trong lúc sập.
- Migration chuyển Báo cáo vào lõi không còn dừng nâng cấp khi role migrate thiếu ADMIN OPTION trên `webkit_plugin_reports`.
- `webkit-plugin new --crud` sinh plugin chạy và qua CI được ngay. Trước đây plugin sinh ra không khởi động được: migration
  `DROP INDEX` không kèm schema nên bị guard từ chối. Ngoài ra:
  - route chi tiết `:item_id` trả 404;
  - Go chưa gofmt, spec lỗi 7 luật Spectral;
  - test chỉ kiểm manifest;
  - danh sách hiện giá trị thô (`true`, `high`), cố định 50 dòng, không tìm kiếm hay phân trang.

  Bản mới dùng `pagination.ServeList` và bộ lọc `attrs.<trường>`, lưu trạng thái trên URL, mở bản ghi bằng `?item=<id>`
  trong hộp sửa có xử lý 412, và hiển thị giá trị đã dịch. Test DB đầy đủ được đối chiếu với spec của plugin. Job CI
  `plugin-scaffold` sinh một plugin mẫu rồi chạy các cổng kiểm tra trên nó.
  - `--fields`: giá trị enum nhận nhãn `{value, label: {vi, en}}`; trường boolean phải đặt tên `is_*`/`has_*`.
  - `testkit`: thêm `NewWithDBContract` (kiểm phản hồi theo spec của module) và `CheckPluginMigrations` (chạy guard
    migration không cần DB).
- T2 (EXTERNAL-7 mục 4): hai lượt migrate chồng nhau nay chờ nhau thay vì lỗi. `migrate` và `partitions` không còn chịu `db.statement_timeout`; DDL chờ khoá tối đa
  `db.migrate_lock_timeout` (mới, 5 s). DETACH partition audit giữ khoá ngắn hơn khoảng 10 lần. Job làm chết tiến trình dừng ở
  `max_attempts`; worker mất lease không ghi đè kết quả; job đã huỷ không còn báo thành công; delivery được đánh dấu cả
  khi đang tắt pod. SMTP treo không giữ worker quá 30 s. Kết nối LISTEN chết được phát hiện trong khoảng 35 s. Forwarder đọc cả lô
  bằng một câu. Digest tuần: mỗi user một transaction, tối đa 100 dòng mỗi email. Người đọc audit theo scope không thấy sự kiện
  của module khác trùng tên kind. Tắt êm: `server.shutdown_delay` (mới). Helm: `/tmp` tính từ config (`tmp.*`).
  `make lint` và `make check-gen-api` nay lỗi thật khi có file chưa gofmt hoặc model cũ.
- T1 (EXTERNAL-7 mục 2): lời mời, link đặt lại mật khẩu và phiên chỉ dùng được với user đúng trạng thái; SSO không tự liên kết
  tài khoản active theo email (trừ tài khoản SCIM); chỉ super admin gán được `super_admin`; token service account không dài hơn
  quyền của người tạo; export/import kiểm lại quyền khi chạy và khi tải. Băm mật khẩu có giới hạn đồng thời (503 khi quá tải).
- T1: `Idempotency-Key` xử lý sau khi kiểm quyền và tách theo token; khoá của process chết hết hạn sau 90 giây; phản hồi trên
  1 MiB không được phát lại (gửi lại nhận 422 `idempotency_key_reused`).
- Q2: `core.rate_limits` không còn phình mãi (`PGLimiter.Cleanup` trước đây không được gọi).
- `Idempotency-Key`: phản hồi 401/403/429 không còn được lưu và phát lại; lần gửi lại sau khi xác thực lại (403
  `reauth_required`) chạy thật thay vì nhận lại 403.
- Plugin đăng ký trùng tên của lõi (quyền, route, job…) bị đánh dấu `failed` thay vì làm server không khởi động được.
- Review EXTERNAL-6 (P0): Dockerfile build được plugin; search provider panic không còn làm sập process; ESLint plugin
  bỏ qua comment `eslint-disable`; gate phủ Runner, import `:commit`/job, thông báo, `/settings`, service và
  `requires` bắc cầu; plugin lỗi không làm `/users/{id}/ownerships` trả 500; `plugins_gen.ts` nạp plugin lười.

### Breaking

- Production (`app.deploy_env=production`) now refuses to start with a `WEBKIT_KEYS_PAGE_TOKEN` shorter than 32 bytes even when `config.strict` is `false`. Outside production the opt-out still only logs a warning.
- `Idempotency-Key`: the middleware no longer guesses from the path (`/tokens`, `/api-tokens`, `/scim-tokens`, `/mfa-factors`, `/recovery-codes:regenerate`) that a POST returns a secret. A module or plugin route with such a path now stores and replays its response like any other. If its response carries a one-time secret, register it with `module.NoReplayStore()`; if you wrap handlers in `idempotency.Middleware` yourself, do not wrap those routes. The core secret routes already set the option. At startup, a POST route with such a path that declares neither `NoReplayStore` nor `TransactionalReplay` is logged at Warn.
- Go API: `webkit.RotateKeys`, `webkit.RotateKeysInput`, `webkit.RotateReport`, `pagination.NewCodec`, `pagination.Codec` and `pagination.Cursor` are removed. The signatures of `RotateKeys*` and `NewCodec` took types of `go/internal`, which code outside the webkit module cannot build; the other three had no use without them. Rotate keys with the `rotate-keys` command of your app (unchanged); sign page tokens with `Deps.Pages` in a module, or `pagination.NewKeysetCodec` elsewhere.
- TypeScript (`@hieunyit/webkit-core`): the per-value settings patch schemas (`SettingsBrand`, `PasswordPolicy`, `Session`, `Smtp`, `Banner`, `Maintenance`, `Audit`, `Privacy`, `Mcp` + `PatchSchema`) accept `null` (remove the stored value) and are now `ZodNullable`, so code that reads their `.shape` needs `.unwrap().shape`. `SettingsMessagePatchSchema`, `SettingsCorePatchSchema`, `SettingsPoliciesPatchSchema` and `SettingsPatchSchema` are still plain objects.
- Go API (`platform/config`): the fields `Config.HTTP.MaxBodyBytes` and `Config.Seed.Roles` are removed. Their keys (`http.max_body_bytes`, `seed.roles`) had no effect; setting them is still reported as a dead key (a start error under the default `config.strict`). Code that read the fields: drop the reads (the JSON body limit is fixed at 1 MiB; roles are not seeded from the configuration).
- `config.strict` defaults to `true`: every configuration warning refuses the start with one `invalid config: ...` error that lists all of them (each marked `(config.strict)`, naming the `webkit.yaml` line or env variable, never the value): unknown keys in `webkit.yaml`, unknown `WEBKIT_*` variables, values that do not parse, dead keys (`http.max_body_bytes`, `seed.roles`, `observability.tracing.enabled`, `observability.tracing.endpoint`) and a `WEBKIT_KEYS_PAGE_TOKEN` shorter than 32 bytes, in every `app.deploy_env` including `dev`. Not checked: keys and variables under `modules.`, `features.`, `plugins.integrations.` and `sso.providers.`; dead keys left empty or zero; unknown keys and variables when `config.warn_unknown: false`. `config.strict: false` (env `WEBKIT_CONFIG_STRICT=false`) restores the old warn-only behaviour as a temporary transition opt-out. `create-webkit-app` no longer writes the dead `seed.roles` key (nor the unused `seed/roles.yaml`) into new projects.
- `config.Config.Observability` has the named type `config.ObservabilityConfig` (same fields). Source compatible: values of the old anonymous struct are still assignable, and literals and field access are unchanged. Only reflection (`Type().Name()`), type assertions or switches to the anonymous struct, and generic type inference see a different type (B7-OBS).
- `anonymize-copy` bắt buộc `--confirm-database=<tên DB>` và tên phải trùng `current_database()`; thiếu hoặc sai thì thoát khác 0 và không đổi gì. Script vận hành đang gọi lệnh không có cờ này sẽ hỏng. Lệnh cũng thất bại khi login không xoá được `core.audit_plugin_quarantine`, trừ khi có `--allow-quarantine-left` (COR-01, PR #104).
- `policies.inactive_lock_days` chỉ nhận `0` (tắt) hoặc từ `8` trở lên. Giá trị 1–7 trong cấu hình làm app từ chối khởi động; giá trị 1–7 đã lưu trong settings được nâng lên mức tối thiểu khi chạy (COR-04, PR #112).
- **Thay đổi hành vi:** `Alert` chỉ còn `role="alert"` với `danger`/`warning`; các biến thể khác là `role="status"` (truyền `role` để ghi đè).
- **Hợp đồng cấu hình (review2 B1):** `app.deploy_env` / `WEBKIT_APP_DEPLOY_ENV` là enum chuẩn hoá trong `go/platform/config` (bỏ khoảng trắng, chữ thường): `production` (mặc định), `staging`, `test`, `ci`, `local`, `development`, `dev`; `prod` là bí danh của `production`, giá trị rỗng là `production`. Giá trị khác làm app từ chối khởi động (`invalid config: app.deploy_env: unknown value ...`); Helm `values.schema.json` có cùng enum. Trước đây kiểm tra production của config (`sslmode=verify-full`, `WEBKIT_KEYS_PAGE_TOKEN`, `rediss://`, allowlist log, cookie Secure, `api.validate_requests=log`) chỉ khớp đúng chữ `production`, trong khi audit, `anonymize-copy` và mật khẩu plugin coi `prod`/`Production` là production. Nay `prod`, `Prod`, `PRODUCTION`, ` production ` chịu đủ kiểm tra production; `Dev`/`DEV` được coi là `dev`; khoá audit HMAC đọc deploy_env từ config, không đọc thẳng biến môi trường. `App.DeployEnv` luôn là giá trị chuẩn, nên tiền tố Redis mặc định của `prod` đổi từ `wk:<app>:prod:` thành `wk:<app>:production:` (cache và bộ đếm rate limit bắt đầu lại). API mới: `config.DeployEnv`, `ParseDeployEnv`, `IsProductionEnv`, `Config.Env()`.
- **Thay đổi hành vi (R-04, A2.1):** lần cài đầu của plugin chỉ được duyệt bởi mục khớp trong `plugins.capabilities.json` (`approval_mode: git`). Plugin `isolated` không có mục khớp (hoặc `approval_mode: ui`) khởi động ở `pending_approval`, không có quyền nào, tới khi super admin duyệt trong System › Plugin; trước đây lần deploy tự duyệt nó. Plugin `trusted` không đổi (chỉ snapshot). Bản duyệt đã có giữ nguyên, không migration. Dev/harness bật `plugins.approval.dev_auto_approve: true` (hoặc `WEBKIT_PLUGINS_APPROVAL_DEV_AUTO_APPROVE=true`, mặc định false) để deploy duyệt lần cài đầu của plugin `isolated` như cũ; production từ chối khởi động với công tắc này. `web/e2e/real/run.sh` bật công tắc cho plugin fixture `_e2edep`.
- Redis là thành phần bắt buộc: `serve` không khởi động khi thiếu `WEBKIT_REDIS_URL`, và `limits.rate_limit_store` mặc định là
  `redis`. Trước khi nâng cấp: thêm khoá này vào Secret của app và sửa `networkPolicy.egress.redis`. Tài khoản Redis cần thêm
  quyền `+pttl +incrby`, và cho hàng đợi việc nền `+xgroup|create +xadd +xreadgroup +xautoclaim +xack +xdel`. Xem
  docs/guides/redis.md.
- T2 (Helm): với Argo CD và mọi công cụ dùng `helm template`, phải đặt `pluginDB.existingSecret`; chart từ chối render thay vì
  sinh mật khẩu plugin mới ở mỗi lần sync. Pod app và CronJob mount ConfigMap `<fullname>-app-config`; `<fullname>-config`
  chỉ còn cho Job migrate. Cách chuyển: docs/runbook.md 2.1b.
- T4: `Deps.HTTP` là `module.HTTPClient` thay cho `*http.Client`. Nơi cần `*http.Client` (oauth2, SDK) dùng
  `Deps.HTTP.StdClient()`. Trong plugin `isolated`, `os.Exit`, `log.Fatal*`, `go` trần và `os/signal` là lỗi của `check`; migration
  có annotation goose ngoài `Up`, `Down`, `StatementBegin`, `StatementEnd`, `NO TRANSACTION` (vd. `ENVSUB`) bị `check` và job migrate từ chối. Giao diện plugin có QueryClient riêng: `useQueryClient()` không còn thấy cache của lõi,
  và `setHooks`, `setCsrfToken`, `getCsrfToken`, `setCachedEtag`, `clearEtagCache` của `useAuth().api` ném lỗi khi gọi (type vẫn khai báo).
- R1: giới hạn mặc định của plugin theo `tier` (mặc định standard: pool 4, 64 đồng thời, 500 req/s, burst 1000;
  trước đây là 50 req/s, pool 2, 32 đồng thời); trần `plugins.max_rate_limit` mặc định 5000 (trước là 1000).
  Plugin cần giới hạn cũ thì đặt rõ `limits.db_pool: 2`, `limits.concurrency: 32`, `limits.rate_limit: 50`,
  `limits.burst: 100` (`tier: light` không trả lại giới hạn cũ). `plugins.capabilities.json` có thêm các trường
  manifest liên quan tới duyệt, nên sau khi nâng cấp phải chạy `webkit-plugin sync`. Id plugin không được kết thúc
  bằng `_api`.
- P7 (review bảo mật plugin): migration của plugin `isolated` chạy bằng login role `webkit_plugin_<id>` (pg_hba phải cho role plugin
  đăng nhập từ Job migrate) và bị từ chối nếu có `DO`, `EXECUTE`, `$$`, `SECURITY DEFINER`, `GRANT/REVOKE`,
  `SET/RESET ROLE` hay tham chiếu `core.*`; `core_api.audit_append` đổi chữ ký (xếp hàng, có MAC) và
  `core_api.audit_chain_head` bị xoá; `capabilities_hash` thành `sha256v2:` (bản duyệt cũ cùng năng lực tự chuyển);
  pluginlint cấm `reflect`, `go/platform/config`, `go/webkit`, `httputil`, `httptest`, `go` trần (lỗi, không còn cảnh
  báo) và chỉ cho import danh sách gói webkit an toàn. Trong lúc rolling upgrade, pod bản cũ ghi audit của plugin sẽ lỗi
  (hàm cũ đã bị xoá vì chính nó là lỗ H1) cho tới khi được thay. Xem docs/internal/review-ext/PLUGIN-SECURITY-REVIEW.md.
- Thao tác lô sửa đối tượng có version nhận `items: [{id, version}]`; gửi `ids` hoặc `filter` → 428. Thao tác không theo version vẫn nhận `ids` (ví dụ `members:batchAdd`). `batchTarget` (webkit-core) đổi thành `batchItems`.
- npm scope đổi từ `@hieuny` sang `@hieunyit`.
- `migrate.on_start` mặc định `false` (OPS-03): bật bằng `WEBKIT_MIGRATE_ON_START=true` hoặc chạy lệnh `migrate`; Helm vẫn migrate qua Job.
- `examples/inventory` chuyển sang `plugins/inventory` (gói Go `.../plugins/inventory/backend`, frontend
  `@webkit-plugin/inventory`); bảng `inventory.resources` không còn FK sang `core.users` (migration `202612201201`).
  Server cần `WEBKIT_PLUGIN_INVENTORY_DB_PASSWORD` ở production (Helm tự sinh).

### Migration notes

- If production runs with `WEBKIT_CONFIG_STRICT=false`, check that `WEBKIT_KEYS_PAGE_TOKEN` is at least 32 bytes (`openssl rand -base64 32`) before upgrading; changing the key invalidates page cursors and signed download links (runbook section 2.2).
- `Idempotency-Key`: before upgrading, check your POST routes whose path ends in `/tokens` or one of the other suffixes above and add `module.NoReplayStore()` to those that return a secret.
- `config.strict` defaults to `true`. Before upgrading, run the current release with `WEBKIT_CONFIG_STRICT=true` (or read its `config <key>:` warnings) and fix every key; replace a `WEBKIT_KEYS_PAGE_TOKEN` shorter than 32 bytes with `openssl rand -base64 32` (this invalidates issued page tokens and signed download links, docs/runbook.md 2.2); remove `seed: {roles: ...}` from the `webkit.yaml` of projects generated by an older `create-webkit-app`. To deploy while still fixing, set `WEBKIT_CONFIG_STRICT=false`, then remove it. Rollback: `WEBKIT_CONFIG_STRICT=false` or the previous binary; no data is affected.
- `202612291000` makes `core.machine_tx_proofs.transaction_id` nullable for request tickets only (new `CHECK` constraint; a brief ACCESS EXCLUSIVE lock on a tiny table, bounded by `db.migrate_lock_timeout`) and replaces the body of `core_api.machine_require` (same signature, grants and errors; it now also refuses a transaction that is not READ COMMITTED, which the host already refused). An older binary works with it. Its Down deletes live tickets: runner requests in flight at that moment are refused.
- `202612290930` replaces the body of `core_api.machine_require` (same signature, grants and errors) and adds the `fence_machine_*` triggers on `core.plugins`, `core.plugin_grants`, `core.permissions`, `core.role_permissions` and `core.role_bindings`; `202612290931` replaces the body of `core_api.audit_append` (same signature) without the NOTIFY. Neither locks a table beyond the trigger DDL; an older binary works with both.
- Tests using `testkit` on a database whose name lacks `test`: rename the database or set `WEBKIT_TEST_ALLOW_DROP=1`.
- `202612290800` only runs `ALTER FUNCTION ... SET plan_cache_mode = force_custom_plan` on `core_api.stats_logins_range` and `core_api.stats_audit_range` (no table lock, signature and grants unchanged); an older binary works with it.
- Helm: if your values already set `config.observability.tracing.enabled: true`, the upgrade starts exporting traces. Use an OTLP/HTTP endpoint and open `networkPolicy.egress.otel`; a port you set there explicitly (for example 4317) is kept.
- `202612290702` chỉ thay thân `core.plugin_approved_list`; `202612290703` chạy `ALTER TABLE core.machine_tx_proofs SET UNLOGGED`: bảng nhỏ nên viết lại tức thì, nhưng cần khoá ACCESS EXCLUSIVE; thời gian chờ khoá bị chặn bởi `db.migrate_lock_timeout` (mặc định 5s), sau một transaction dài trên bảng migration lỗi 55P03 và chạy lại được, không làm request máy xếp hàng. Đừng tắt timeout này khi chạy. Cả hai an toàn khi rolling deploy. Sau crash hoặc failover bảng proof rỗng: request máy đang chạy lúc đó bị từ chối, request sau bình thường.
- Sau PgBouncer: nếu đã làm theo `docs/guides/pgbouncer.md` cũ, chạy `ALTER ROLE <app role> RESET plan_cache_mode;` để bỏ `force_custom_plan` trên role app.
- Redis bắt buộc: trước khi nâng cấp, thêm `WEBKIT_REDIS_URL` vào Secret của app, sửa `networkPolicy.egress.redis` và cấp quyền cho tài khoản Redis (chi tiết ở mục Redis trong Breaking và `docs/guides/redis.md`).
- Helm / Secret: với công cụ dùng `helm template` đặt `pluginDB.existingSecret` (`docs/runbook.md` 2.1b); release cũ còn giữ `WEBKIT_DB_MIGRATE_URL` trong Secret của app thì làm theo `NOTES.txt` của chart.
- Role plugin: `pg_hba` phải cho role `webkit_plugin_<id>` đăng nhập từ Job migrate; chạy `webkit-plugin sync` sau khi nâng cấp.
- Migration: chạy `migrate` (gồm `202612290505` và `202612290506` cho `machine_tx`) trước khi triển khai binary mới. `202612290506` chỉ thay thân hàm `core_api.machine_require`, giữ nguyên chữ ký. Dùng `machine_tx` cần đủ bốn khoá `tls.*` và `machine_ca.*` ([tham chiếu cấu hình](docs/reference/config.md)). `202612290505` đã được sửa tại chỗ vì chưa phát hành; goose không chạy lại migration đã áp dụng. `202612290300` và `202612281310` khoá bảng trong lúc dựng index.
- Cấu hình: kiểm tra `app.deploy_env` thuộc enum hợp lệ (`prod` nay là `production`, tiền tố Redis đổi theo) và `policies.inactive_lock_days` là `0` hoặc >= 8. Plugin `isolated` chưa có bản duyệt khớp sẽ ở `pending_approval`.
- Script vận hành: thêm `--confirm-database` cho `anonymize-copy`; xử lý mã thoát khác 0 của `rotate-keys`.
- Đổi public API Go / npm: `Deps.HTTP` là `module.HTTPClient` (dùng `StdClient()`), `batchTarget` thành `batchItems`, thao tác lô gửi `items: [{id, version}]`, npm scope `@hieunyit`, package inventory chuyển sang `plugins/inventory`.
- `202612290701` replaces the body of `core_api.human_require` only (same signature and grants); it is safe for a rolling deploy and its Down is a no-op.

### Nền tảng ban đầu (dự kiến 1.0.0, chưa phát hành)

Chưa có tag `v1.0.0` và chưa publish (Go module private, npm GitHub Packages và Helm OCI đang tạm dừng). 1.0.0 là version mục tiêu;
các commit dưới đây mới ở local. Khi gắn tag, mục này chuyển thành `## [1.0.0] - <ngày>` (xem [docs/RELEASING.md](docs/RELEASING.md)).

#### Lõi và module (Wave A-H, `94ba38f`)
- Khung modular monolith: `go/module` (hợp đồng `Module`, `Router`, `Deps`, `Extensions`), `go/webkit`
  (`webkit.New(cfg).Use(...).Run()`, CLI `serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|rotate-keys|routes`).
- Thành phần lõi: auth/sso/me (mật khẩu argon2, TOTP, WebAuthn, API token, OIDC, SCIM), iam/rbac (user, group,
  service account, vai trò tuỳ chỉnh, quyền theo scope), audit, notify, jobs, dataio (import/export CSV), search,
  settings, privacy, system.
- Tầng dữ liệu sqlc, model Go sinh bằng oapi-codegen từ `api/core.openapi.yaml`, test hợp đồng bằng kin-openapi;
  client web sinh bằng openapi-typescript.
- Giao diện kiểu shadcn + Storybook, Helm chart, CI, sửa review bảo mật (4 High / 7 Medium / 8 Low), index hiệu năng
  + k6, fuzz bằng schemathesis.

#### Review ngoài, e2e thật, vận hành (Wave I + K, `bea38c9`)
- Bảo mật: chống leo quyền qua role/group/service account tự cấp.
- Vận hành: provider SSO khai trong YAML, gate privacy notice, che dữ liệu trong log, dashboard Grafana, cảnh báo,
  runbook, các trang UI còn thiếu.
- CI: e2e thật trình duyệt → Go → Postgres, GitHub Actions pin theo SHA.
- Frontend: QR MFA, encoding WebAuthn, drawer trên mobile, CSV.
- Helm: khoá cấu hình mới (`smtp.allowed_hosts`, `sso.scim_grantable_permissions`, ...).

#### DX cho module (Wave L, `7ea158f`)
- `go/module`: `Deps.Pages`, `GetScopes`/`BatchGet`, `PersonalData`/`Anonymize`, service registry, `module.Write`,
  `MergePatch`, `RequireIfMatch`.
- `go/platform`: helper pagination, `validate` (validator theo tag), `crud` (merge-patch, diff, import theo khoá tự nhiên).
- `/api/docs`: Redoc tự host, gộp OpenAPI lõi và module lúc khởi động.
- Web: i18n module qua Suspense, phát hiện route trùng, breadcrumb.
- `examples/inventory` viết lại trên API mới (giảm 40,7% code viết tay).

#### Thu gọn API public (Wave L5, X8, `bf40522`)
- Chuyển `go/core`, `go/migrations` và gói nền tảng chỉ khung dùng vào `go/internal/`. Public chỉ còn `go/module`,
  `go/webkit`, `go/testkit`, `go/api/coreapi` và một nhóm nhỏ `go/platform`. Xem `docs/guides/public-api.md`.
- `go/platform/errors` và `go/platform/httpx` thành facade; thêm `module.OpenAPIProvider`, `testkit.AuditCore`;
  test `apisurface` chặn gói public mới chưa khai báo và import `go/internal` từ ngoài.

#### Thao tác hàng loạt (Wave J, `ce4939c`)
- `go/platform/batch` + `Router.Batch`: mỗi mục gửi `{id, version}` (If-Match theo từng mục, thiếu version → 428; chế độ lọc đã bỏ ở đợt M).
- Endpoint: users disable/enable/resendInvitation, thành viên group.
- `table_layouts` trong `/me/preferences` (cột + cột ẩn, có validate).
- Web: DataTable chọn nhiều dòng (trang / khoảng / mọi dòng khớp), `BulkActionBar`.
- SCIM không còn vô hiệu hoá hay đổi tên tài khoản tạo cục bộ.
- E2E thật: bulk disable/enable có kiểm `batch_id` trong audit.

#### Hiệu năng (P1, `6e02e0e`)
- Tra phiên cookie join sẵn users; import CSV dùng `COPY` + một `UPDATE ... unnest` (5k dòng: ~4,8 s → ~0,7 s).
- Cấu hình pool `db.min_conns`, `max_conn_lifetime`, `max_conn_idle_time`, `health_check_period` và metric pool.
- Đánh thức jobs/events bằng `LISTEN/NOTIFY` (poll dự phòng 30 s).
- k6: `GET /users/{id}` và kịch bản soak; mục Sizing trong `docs/PERF.md`.

#### Danh sách commit

```
6e02e0e Perf review fixes (P1): cookie auth, bulk import, pool metrics, NOTIFY
ce4939c Wave J: reusable bulk selection and batch actions
bf40522 Wave L5: shrink public Go API to 15 packages (X8)
7ea158f Wave L: module DX (pagination, services, write helpers, API docs)
bea38c9 Wave I+K: external review fixes, real e2e, ops hardening
94ba38f webkit 1.0: modular monolith framework (Go + React)
```

<!-- Link so sánh [Unreleased]/[1.0.0] sẽ thêm khi gắn tag đầu tiên (hiện chưa có tag). -->
