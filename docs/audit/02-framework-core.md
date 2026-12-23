# 02 — Framework Core (Backend Architect) — origin/master 2a0e09e

## 1. Phạm vi & phương pháp

Đọc trực tiếp (không build/test, không kết nối DB): `go/webkit/{app,build,serve,router,router_denied,cli,rotate,defaults,migrate,plugins}.go`,
`go/module/{deps,write,module}.go`, `go/platform/config/config.go`, `go/platform/db/db.go`, `go/internal/platform/middleware/middleware.go`,
`go/internal/core/jobs/jobs.go`, `go/internal/core/auth/{middleware,human_tx}.go`, `go/internal/core/audit/audit.go` (phần InTx/prepare),
`go/internal/plugins/isolate.go`, `plugins/inventory/backend/{handlers,store,module}.go`, `cmd/server/main.go`.
Giới hạn: không chạy test nên các nhận định về hành vi runtime là suy luận từ code (đánh dấu Likely/Unverified); không đọc sâu
`internal/plugins` ngoài isolate/gating, `ratelimit`, `pluginiso`, SQL của `core_api.*`.
Lưu ý: không tìm thấy khái niệm "machine transaction authorization" trong code; chỉ có `human_tx` (`module.Human`, `auth/human_tx.go`). Xác thực
máy (Bearer token / service account) đi qua `Authz.Check` thường và bị `human_tx` từ chối có chủ đích (`human_tx.go:117`, `bearer`).

## 2. Tóm tắt

- Kernel được thiết kế chặt: Build fail-fast (tên module, trùng permission/route/job/audit action/setting/service, route thiếu guard, cycle service) và có test.
- Luồng ghi chính (`module.Write` -> `Record` -> outbox + audit trong cùng tx) đúng và an toàn; invariant "audit cùng transaction" được cưỡng chế bằng code CHỈ khi dùng `Write/Record`; còn lại là quy ước.
- Shutdown theo pha, có budget, flush bulk-read trước khi đóng pool; `readyz` 503 khi draining — tốt.
- Jobs/outbox: lease + heartbeat + claim token fence + reclaim, bookkeeping dùng `WithoutCancel` — tốt. Thiếu: timeout cho handler job/subscriber, dispatcher event chỉ 1 goroutine (CORE-02).
- Config: bí mật cấm trong YAML, TLS/deploy_env fail-closed, `Section.Decode` strict — nhưng getter typed (`Int/Bool/Duration`) và key lạ im lặng (CORE-01), có key chết (CORE-05).
- Maintenance mode chặn cả login/logout của super admin chưa có session (CORE-03, Likely).
- Không có Critical/High. Điểm đề xuất 8/10.

## 3. Điểm mạnh (có evidence)

- Guard bắt buộc ở build time: `router.go:93-95` `missing module.Require(...), module.Authenticated() or module.Public()`; `collect()` trả lỗi khi `rc.err != nil` (`build.go:341`). Test `TestGuardEnforced` (`app_test.go:67`).
- Plugin không chiếm được tên của core: `pluginCollisions` (`build.go:359`) fail plugin thay vì dừng app; plugin không nhận core Deps (`build.go:42`, `build.go:52`).
- Pipeline route có thứ tự rõ: `router.go:122` `logModule(deadline(guard(idempotent(preconditions(validate(WithMiddleware(handler)))))))` — Idempotency replay nằm *sau* guard (không replay cho caller mất quyền, `serve.go:139`); deadline theo route, Streaming bỏ write deadline (`router.go:184-205`).
- Audit từ chối ghi sau handler trong tx riêng, không che response (`router_denied.go:52-54`).
- `module.Write` rollback toàn bộ nếu audit/event lỗi (`write.go:51-78`), thứ tự event-trước-audit-sau có chủ đích để giữ chain-head lock ngắn (`write.go:32`). Test thật với DB: `module/l4_test.go:111` (skip khi không có `WEBKIT_TEST_DB`).
- `db.WithTx` rollback bằng ctx tách (`WithoutCancel`, 5s) cả khi panic (`db.go:179-192`).
- Jobs: claim `FOR UPDATE SKIP LOCKED` rồi commit trước khi chạy handler (`jobs.go:337-377`), claim token duy nhất mỗi lần chạy (`jobs.go:370`), heartbeat gia hạn lease và huỷ ctx khi mất lease (`jobs.go:568-598`), recover panic -> lỗi job (`jobs.go:600-606`), `MarkJob*` điều kiện theo `WorkerID+Attempt` (fence).
- Migration: row-lock `core.locks` thay advisory lock, plugin không với tới (`migrations/locker.go:14-22`); core migrate trước, module theo thứ tự `Use` (`migrate.go:23-48`); plugin migrate bằng role riêng.
- Config: `deploy_env` rỗng/lạ -> production hoặc lỗi to (`config.go:590-612`, `IsProductionEnv` fail-closed), secret trong YAML bị từ chối kèm số dòng (`config.go:206-215`), TLS verify-full, Redis `rediss://` bắt buộc ở production (`config.go:553-560`), `Section.Decode` dùng `DisallowUnknownFields` (`config.go:848`).
- Shutdown: thứ tự `draining` -> `srv.Shutdown` (15s) -> chờ workers (15s) -> `stopGoroutines` -> `Closer` ngược thứ tự đăng ký -> pool (`app.go:314-357`), defer trong `serve` flush bulk-read trước `a.Close()` (`serve.go:150-167`).

### Luồng 1 request ghi dữ liệu có audit (POST /api/v1/resources của plugin inventory)

1. `cmd/server/main.go:15-18` `webkit.New(MustLoadConfig())` -> `registerPlugins` -> `UsePlugin` -> `Run()`.
2. `app.go:157` `Run` -> `signal.NotifyContext` -> `cli.go:25` `RunCommand` -> `installCore()` (`defaults.go:66`, chèn 19 core component trước module) -> `a.serve` (`cli.go:29`).
3. `serve.go:36-146` `requireRedis`, otel, dựng chain: `preAuthChain` (RequestID, ClientIP, OTel, Metrics, AccessLog, Recover, SecurityHeaders, NoCORS, BodyLimit; Timeout bị bỏ vì áp theo route, `serve.go:217-220`) -> `audit.Middleware` -> `auth.Middleware` -> privacy notice -> maintenance -> CSV -> route rules -> bulk-read -> rate limit chung.
4. `serve.go:146` `a.Start` -> `app.go:175` `Validate` -> `Connect` (pool, Redis) -> `migrateOnStart` (nếu bật) -> `build.go:29` `Build`: `collect` -> `setupPlugins` -> `Provide` (core) -> `SetRegistry` (core) -> `Init` từng component (plugin qua `initPlugin` có timeout 30s + recover, `plugins.go:273`) -> `svcs.resolve` -> `syncPlugins` -> `handler()` (`build.go:396`).
5. `app.go:261` `Serve`: Runner của core/plugin (jobs worker, dispatcher), ops listener, `srv.ListenAndServe`.
6. Request: pre-auth chain -> `auth/middleware.go:113` (`Authorization` hoặc cookie, CSRF + Origin cho cookie ghi, đặt `actorctx` + `audit.WithActorInfo` `middleware.go:182-185`) -> maintenance (`middleware.go:526`) -> rate limit (`serve.go:134-138`) -> chi route.
7. Route: `deadline` (`router.go:193`) -> `guard` (`router.go:257`): 401 nếu không actor, `ScopeFromBody` (`router.go:210`), `Authz.Check` từng perm (AND), ghi audit denied (`router.go:318-325`) -> `serveAudited` (`router_denied.go:27`) -> `idempotent` (PG store, `router.go:127`) -> `preconditions` (If-Match 428, `router.go:146`) -> `validate` (OpenAPI, `build.go:405`) -> handler.
8. Handler `plugins/inventory/backend/handlers.go:168` `module.Write` -> `db.Tx.WithTx` (`write.go:67`, `db.go:174`) -> `insert` (`store.go:65`) trả `*Change` -> `Deps.Record` (`write.go:25`): `Events.Publish` (`jobs.go:236`, outbox + delivery rows cùng tx) rồi `Audit.InTx` (`audit.go:460` -> `prepare` -> `appendPrepared` hash chain; plugin đi `InTxPlugin`/`core_api.audit_append`) -> `Commit`. Lỗi bất kỳ -> rollback toàn bộ.
9. Sau commit: `DispatchEventsOnce` (`jobs.go:645`) claim delivery -> handler subscriber -> `MarkDeliveryDelivered`; `serveAudited` ghi `permission_denied` nếu cần; `flushHumanAudit` (`middleware.go:189`) ghi audit human_tx.

### Bảng invariant

| Invariant | Cưỡng chế | Bằng chứng |
|---|---|---|
| Mọi route có guard khai báo | Code (build fail) + test | `router.go:93`, `app_test.go:67` |
| Tên trùng (module/permission/route/job/audit/setting/service) bị chặn | Code | `build.go:256-348` |
| Plugin không thấy core Deps/Registry | Code | `build.go:42,52` |
| Service chỉ tra cứu sau khi mọi Init xong, không cycle | Code | `build.go:143-150`, `checkServices` |
| Ghi dữ liệu + audit + event nguyên tử | Code nếu dùng `module.Write/Record`; còn lại là quy ước ("every write operation MUST call it", `deps.go` Audit doc) | `write.go`, `l4_test.go` |
| Mọi write route đều phát audit | Chỉ quy ước; không có test tổng quát duyệt route (grep không thấy) | xem CORE-07 |
| Audit action phải được khai báo | Plugin: DB cưỡng chế; core/module: không (action lạ lấy module từ prefix) | `audit.go:559-569` |
| Authorization -> idempotency -> schema -> handler | Code (cấu trúc closure), test partial | `router.go:122` |
| Handler job: recover + heartbeat + fence theo claim | Code | `jobs.go:568-606` |
| Handler job/subscriber có timeout | KHÔNG | CORE-02 |
| Event at-least-once, không bảo đảm thứ tự | Doc ("Handlers MUST be idempotent", `module.go:99`); không có ordering key | by design |
| human_tx là cổng cuối, READ COMMITTED, bind plugin/session/intent | Code + SQL + test | `human_tx.go:104-186` |
| `deploy_env` lạ -> fail closed | Code + test | `config.go:608`, `deploy_env_test.go` |
| Shutdown flush trước khi đóng pool | Code + test | `serve.go:150-167`, `t2_shutdown_test.go` |

## 4. Findings

### [CORE-01] Getter config có kiểu nuốt giá trị sai; key lạ ở core không bị phát hiện
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `go/platform/config/config.go` · Lines: 756-782 (getter), 368-585 (Validate) · Component: platform/config
- Evidence:
  ```go
  func (c *Config) Duration(key string, def time.Duration) time.Duration {
      if v, ok := c.lookup(key); ok {
          if d, err := time.ParseDuration(strings.TrimSpace(fmt.Sprint(v))); err == nil { return d } }
      return def }
  ```
  `Int`, `Bool` cùng mẫu (lỗi parse -> trả `def`). `Validate` đọc `c.Duration("server.shutdown_delay", 0)` (`config.go:485`) nên giá trị sai
  không bao giờ bị báo: `server.shutdown_delay: 20` (YAML số, thiếu đơn vị) thành 0 mà không lỗi. Không có registry key hợp lệ cho phần core
  (`flat map[string]any`); chỉ `modules.<name>.*` và `plugins.integrations` là strict (`config.go:848`, test `a4_test.go:39`).
- Root cause: config phẳng + getter "lenient by default"; Validate chỉ kiểm giá trị sau khi đã áp default.
- Impact: gõ sai (`policies.session_idel`) hoặc sai kiểu (`shutdown_delay: 20`, `limits.api_per_minute: "6oo"`, `db.statement_timeout: 10`) -> chạy với default,
  không log. Với tham số an toàn/vận hành (shutdown delay, timeouts, limits) đây là lỗi im lặng khó thấy; mâu thuẫn với kỳ vọng "fail loudly".
- Recommendation: thêm bước `Load` kiểm toàn bộ key đã flatten so với danh sách key đã biết (sinh từ một bảng khai báo duy nhất) và kiểm kiểu của các key đã khai báo; lỗi/ cảnh báo kèm số dòng (đã có `c.lines`). Tối thiểu: `Validate` parse trực tiếp các key duration/int quan trọng và báo lỗi nếu có giá trị nhưng parse hỏng.
- Alternative: giữ getter lenient nhưng log WARN một lần khi `lookup` có giá trị mà parse thất bại.
- Effort: M
- Breaking change: Yes nhẹ (config đang chứa key thừa/sai sẽ không khởi động; cho cờ `config.strict=warn` một MINOR trước)
- Verification: test bảng — mỗi key typed với giá trị sai phải làm `Validate()`/`Load` lỗi; test key lạ.

### [CORE-02] Handler job/subscriber không có timeout; dispatcher event chỉ 1 goroutine
- Severity: Medium
- Priority: P1
- Confidence: Medium
- Status: Likely
- File: `go/internal/core/jobs/jobs.go` · Lines: 568-607, 645-705, 1102-1105 · Component: core/jobs
- Evidence: `runHandler` gia hạn lease mỗi `lease/3` *vô thời hạn* khi handler còn chạy (`jobs.go:577-596`) và `return h.Handle(runCtx, job)` không có `context.WithTimeout`;
  `safeHandle(ctx, sub.Handle, ev)` (`jobs.go:693`) dùng ctx của worker, không timeout. `module.JobHandler`/`Subscription` không có trường timeout (`module/module.go:90-104`);
  `plugins.runWork` chỉ có semaphore + recover (`internal/plugins/isolate.go:361-380`). Chỉ có đúng một vòng `loop("event dispatch", ..., DispatchEventsOnce)` (`jobs.go:1103`).
- Root cause: thời gian chạy handler được coi là "tin cậy"; reclaim (`ReclaimStuckDeliveries`, 10 phút) được gọi *trong* chính vòng dispatcher nên không chạy được khi vòng đó đang kẹt trong handler.
- Impact: một subscriber treo (HTTP/socket không timeout) làm đứng toàn bộ phát event trên pod đó (head-of-line); một job treo giữ vĩnh viễn một worker slot (mặc định 4) với lease được tự gia hạn. Nhiều replica giảm nhẹ vì pod khác reclaim delivery. Chưa có test mô phỏng (Unverified về mức độ thực tế).
- Recommendation: thêm `Timeout time.Duration` tuỳ chọn vào `JobHandler`/`Subscription` + trần mặc định (ví dụ `jobs.handler_timeout`, 10-15 phút; plugin ≤ trần của plugin) áp bằng `context.WithTimeout` quanh handler; cho phép dispatcher chạy N goroutine (`events.concurrency`) vì claim đã `SKIP LOCKED`.
- Alternative: giữ API, chỉ áp trần toàn cục từ config.
- Effort: M
- Breaking change: No (mặc định rộng; tuỳ chọn thêm)
- Verification: test handler ngủ vượt trần -> job requeue/failed, event kế tiếp vẫn được giao; chạy `-race`.

### [CORE-03] Maintenance mode chặn cả đăng nhập/đăng xuất của super admin chưa có session
- Severity: Medium
- Priority: P1
- Confidence: Medium
- Status: Likely
- File: `go/internal/platform/middleware/middleware.go`, `go/webkit/serve.go` · Lines: 526-542; 68-76 · Component: middleware
- Evidence: `Maintenance` cho qua khi `isSafeMethod || isDatasetQuery || !active`, hoặc `ActorFrom` có `Super`. Các route `POST /auth/login`, `/auth/logout`, MFA... là POST và (trước đăng nhập) không có actor, nên trả 503. Test `TestOPS05_MaintenanceMode` chỉ dùng actor đã có sẵn, không có route `/auth/*`. Doc ghi "super admin vẫn vào được" (`coreserver/server.gen.go:3436`).
- Root cause: miễn trừ dựa trên actor, mà actor chỉ tồn tại sau xác thực.
- Impact: khi bật `core.maintenance`, super admin có session hết hạn (idle 30m, tuyệt đối 12h) không đăng nhập lại để tắt được qua UI; phải sửa DB. Cũng chặn logout/đổi phiên. Mức Likely vì chưa chạy integration.
- Recommendation: miễn trừ `/auth/` (login, MFA, logout, SSO callback) khỏi Maintenance, để route login tự áp quyền; thêm test e2e.
- Effort: S
- Breaking change: No
- Verification: test integration: bật maintenance, super admin đăng nhập mới -> ghi được; user thường đăng nhập được nhưng ghi nghiệp vụ bị 503.

### [CORE-04] `server.request_timeout` không được kiểm chéo với `http.write_timeout`
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `go/webkit/router.go`, `go/platform/config/config.go` · Lines: 193-204, 255 · Component: router/config
- Evidence: nhánh mặc định của `deadline` chỉ đặt `context.WithTimeout(r.Context(), a.requestTimeout())`, không nới write deadline (chỉ nhánh `spec.Timeout != 0` mới `SetWriteDeadline`, `router.go:199`); `http.write_timeout` mặc định 30s; `Validate` không kiểm `server.request_timeout`/`http.*_timeout`.
- Root cause: hai tham số độc lập, không ràng buộc.
- Impact: đặt `server.request_timeout: 60s` mà không tăng `http.write_timeout` -> request chạy 30-60s bị cắt kết nối thay vì trả problem+json.
- Recommendation: `Validate` yêu cầu `request_timeout <= write_timeout` (hoặc tự nới write deadline theo `request_timeout + 10s` như nhánh WithTimeout), và kiểm giá trị dương.
- Effort: XS
- Breaking change: No
- Verification: unit test Validate; test handler chậm với request_timeout > write_timeout.

### [CORE-05] Key config chết: `http.max_body_bytes`, `seed.roles`
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `go/platform/config/config.go` · Lines: 257, 323 · Component: config
- Evidence: `c.HTTP.MaxBodyBytes = ...("http.max_body_bytes", 1<<20)` và `c.Seed.Roles`; grep trên `go/` chỉ thấy gán, không nơi nào đọc; giới hạn thực tế hard-code `JSONMaxBytes: 1 << 20` (`serve.go:61,94`). Không có trong docs/deploy.
- Impact: operator đặt giá trị nhưng không có tác dụng; cùng họ với CORE-01 (cấu hình "có vẻ được chấp nhận").
- Recommendation: nối `JSONMaxBytes` với `HTTP.MaxBodyBytes` (có trần) hoặc xoá hai key.
- Effort: XS · Breaking change: No (nếu nối giữ default 1 MiB)
- Verification: test `serve` dùng giá trị config; grep không còn field chết.

### [CORE-06] Lỗi giải mã `sso.providers` bị bỏ qua
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `go/platform/config/config.go` · Lines: 195-202 · Component: config
- Evidence: `if err := yaml.Unmarshal(b, &ssoWrap); err == nil { c.SSO.Providers = ... }` — khi lỗi kiểu (ví dụ `issuer` là map) toàn bộ danh sách provider bị bỏ im lặng, trong khi `decodeIntegrations` ngay dưới trả lỗi.
- Impact: `sso.mode: enforced` + providers rỗng không bị `Validate` bắt (vòng lặp provider không có phần tử) -> đăng nhập SSO biến mất không lý do (break-glass users là lối thoát). Chưa kiểm hành vi runtime của sso khi `enforced` mà không có provider (Unverified).
- Recommendation: trả lỗi `fmt.Errorf("%s: %w", path, err)`; `Validate` yêu cầu ≥1 provider khi mode khác `off`.
- Effort: XS · Breaking change: No (chỉ làm lộ config sai)
- Verification: test Load với providers sai kiểu phải lỗi.

### [CORE-07] Invariant "mọi ghi đều có audit" chỉ là quy ước ở tầng router; action audit core không được kiểm
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Confirmed (phần code) / Unverified (mức vi phạm thực tế)
- File: `go/module/deps.go` (Audit doc), `go/internal/core/audit/audit.go` · Lines: 559-569 · Component: module/audit
- Evidence: `Audit` doc: "every write operation MUST call it in the same tx" nhưng router không biết handler có gọi hay không; không có test duyệt `Registry().Routes` để khẳng định route POST/PUT/PATCH/DELETE có audit (grep `AuditCover|EveryWrite` không có kết quả). `prepare` suy `module` từ prefix khi action không được đăng ký (`audit.go:561-567`), không từ chối action lạ cho core/module (plugin thì DB chặn).
- Impact: lập trình viên module/plugin quên audit hoặc gõ sai mã action -> không phát hiện; mất tính bao phủ audit của framework. `module.Write` giải quyết cho đường chính nên mức độ thấp.
- Recommendation: (a) `Record` từ chối action không có trong `AuditActions` ở môi trường non-production hoặc luôn luôn cho module; (b) test bảo chứng ở `testkit`: gọi mọi route ghi của registry với fake Audit và khẳng định ≥1 entry (hoặc danh sách ngoại lệ có chủ đích); (c) lint của `webkit-plugin` cảnh báo `INSERT/UPDATE/DELETE` ngoài `module.Write`.
- Effort: M · Breaking change: Yes nhẹ cho module dùng action chưa khai báo
- Verification: test conformance chạy trên reference binary + plugin inventory.

### [CORE-08] `rotate-keys` thoát mã 0 khi có hàng không giải mã được
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `go/webkit/rotate.go` · Lines: 225-230, 60-80 · Component: CLI
- Evidence: `RotateKeys` trả `rep, nil` dù `rep.Failed` > 0; `cliRotateKeys` chỉ in báo cáo và `return err` (nil).
- Impact: pipeline/Job vận hành xem rotate là thành công trong khi còn hàng chưa re-encrypt; nếu operator sau đó xoá key cũ, dữ liệu (TOTP secret, payload email) mất không khôi phục được. Chỉ phủ TOTP và job seal; các keyring khác (CSRF/SSO cookie/page token là token ngắn hạn, audit HMAC) không xét — Unverified liệu có cần.
- Recommendation: trả lỗi (hoặc cờ `--strict`, mặc định bật) khi `sum(Failed) > 0`, in rõ "do not remove old key".
- Effort: XS · Breaking change: Yes nhẹ (exit code)
- Verification: test đưa hàng seal bằng key lạ -> exit != 0.

### [CORE-09] Lệnh `serve` bỏ qua đối số thừa
- Severity: Info
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `go/webkit/cli.go` · Lines: 27-29 · Component: CLI
- Evidence: `case "serve": return a.serve(ctx)` không kiểm `args`; `migrate/create-admin` có kiểm cờ lạ. Gõ nhầm `serve --addr :9000` vẫn chạy với cấu hình mặc định.
- Recommendation: từ chối đối số thừa như các lệnh khác. Effort XS; Breaking: No.

## 5. Đề xuất điểm hạng mục: 8/10

- Lý do đạt: kernel khởi tạo/shutdown có trật tự và test; invariant quan trọng (guard, tx nguyên tử qua `Write`, plugin isolation, human_tx, lease/fence job) được cưỡng chế bằng code; migration/lock cẩn trọng; lỗi được propagate kèm rollback/ctx tách đúng chỗ.
- Lý do trừ: config lenient/không phát hiện key sai và có key chết (CORE-01/05/06); thiếu timeout cho handler async và dispatcher đơn (CORE-02); maintenance có thể khoá admin (CORE-03); bao phủ audit chỉ là quy ước (CORE-07).
- Confidence: Medium (không chạy test/integration; phần auth/ratelimit/pluginiso chỉ đọc lướt).
- Điều kiện nâng lên 9: sửa CORE-01/02/03 kèm test; thêm test conformance audit-on-write; xác nhận bằng integration (maintenance login, handler treo).

## 6. Những gì chưa xác minh được

- Hành vi thực của CORE-02/03 trong runtime (chưa chạy; không kết nối DB theo quy tắc).
- SQL của `core_api.human_require` và `audit_append` (độ chặt của khoá, chain continuity) — chỉ đọc phía Go.
- Đường Redis stream của jobs (`DispatchRedisOnce/ProcessRedisOnce`) và batch subscription (`batchsub.go`) chưa đọc kỹ.
- `ratelimit`, `pluginiso`, `reqvalidate` (chi tiết trong phạm vi agent khác).
- Thread-safety bằng `-race` (không chạy được); chỉ rà tay `serviceRegistry` (RWMutex đúng), `jobs.Service` (RWMutex cho map đăng ký), `App.deps` (ghi lúc Build, đọc lúc request — an toàn do happens-before qua `ListenAndServe`).
