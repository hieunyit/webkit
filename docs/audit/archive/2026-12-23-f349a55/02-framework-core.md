# 02 — Framework Core (Backend Architect)

Agent: 02-core · Commit HEAD `f349a55` · Phạm vi: `go/webkit`, `go/module`, `go/platform/{config,db}`, `go/internal/platform/middleware`, `go/internal/core/{jobs,audit}` (phần liên quan), `go/internal/plugins` (đọc lướt, plugin đang tạm dừng).

## 1. Phạm vi & phương pháp

- Đã đọc toàn văn: `app.go`, `build.go`, `serve.go`, `router.go`, `router_denied.go`, `defaults.go`, `cli.go`, `module/{deps,write,services}.go`, `platform/db/db.go`, `middleware.go` (chuỗi pre-auth, CSRF, Recover, Timeout, Maintenance), phần lớn `jobs.go` (Enqueue/Publish/processOne/DispatchEventsOnce/Run), `audit.go` (InTx/prepare/appendPrepared), `auth/middleware.go`, `config.go` (Load/Validate/getter), một handler ghi dữ liệu thật (`iam/users.go:handleInviteUser`).
- Chỉ đọc (cat/grep). Không build, không chạy test. Mọi nhận định về hành vi runtime là suy ra từ code, không đo.
- Hạn chế: `go/internal/plugins` chỉ đọc `GoFunc`/`RunPluginRunner`/`initPlugin`; test tích hợp cần `WEBKIT_TEST_DB` nên không biết kết quả thực.

## 2. Tóm tắt

- Kernel nhỏ gọn, rõ ràng: `New → Use/UseCore/UsePlugin → Run`; `Build` có thứ tự cố định (collect → plugin → Provide → SetRegistry → Init → resolve services → handler), lỗi cấu hình route/tên/quyền trùng đều làm **Build thất bại** (fail-closed).
- Vòng đời shutdown được thiết kế cẩn thận và có test (`t2_shutdown_test.go`, `ext_k2_test.go`): drain readyz → HTTP → workers → `Deps.Go` → Closer (ngược) → plugin → pool; mỗi bước có timeout riêng.
- Transactional outbox (audit + event + job cùng tx qua `module.Write`/`Deps.Record`) là xương sống nhất quán; nhưng bất biến "mọi ghi đều có audit trong cùng tx" chỉ được ép bằng **quy ước + helper**, không bằng code/test.
- Rủi ro cấu hình đáng kể nhất: `app.deploy_env` không validate (typo `prod` tắt các kiểm tra production) và getter `Duration/Int/Bool` im lặng rơi về default khi parse lỗi.
- Event dispatcher: 1 goroutine/pod, handler chạy đồng bộ không timeout/heartbeat → head-of-line blocking (rủi ro vận hành, không phải lỗi đúng-sai).
- Không thấy data race hay deadlock rõ ràng trong các đường đọc; không tìm thấy lỗi Critical/High ở lõi.

## 3. Điểm mạnh (có bằng chứng)

1. **Guard route bắt buộc, fail-closed.** `router.go:93-95`: route thiếu `Require/Authenticated/Public` → `Build` lỗi `missing module.Require(...)`. `guard` (`router.go:263`) trả 401 nếu không có Actor, 500 nếu `Authz == nil` (`:287`), không fail-open. Test: `app_test.go:67 TestGuardEnforced`.
2. **Va chạm tên/quyền/route phát hiện lúc Build** (`build.go:240 collect`, `dup(...)`), kể cả plugin đè lõi (`pluginCollisions`, `build.go:345`) → plugin bị đánh dấu failed chứ không dừng app.
3. **Service registry an toàn:** resolve sau mọi `Init`, kiểm nil + kiểu bằng reflect, phát hiện chu trình bằng DFS (`build.go:146-238`); panic getter được recover (`:166`).
4. **Transaction helper đúng:** `db.WithTx` rollback bằng `context.WithoutCancel` + timeout 5s, kể cả khi panic (`db.go:165-188`). `module.Write` (`write.go:51`) gom row + audit + event vào một tx; audit lỗi → rollback (test `module/l4_test.go:111`, cần DB).
5. **Pool DB có kỷ luật:** `statement_timeout` mặc định 10s (`db.go:118-128`), `jit=off`, `plan_cache_mode=force_custom_plan` có lý do ghi chú; DDL pool tách riêng với `lock_timeout` (`cli.go:180-185`).
6. **Job/outbox đúng kiểu:** `FOR UPDATE SKIP LOCKED`, lease + heartbeat + cancel khi mất lease (`jobs.go:553-591`), bookkeeping dùng `WithoutCancel` để sống qua shutdown (`jobs.go:407`, `:678`), panic handler → retry/dead-letter (`safeHandle`, `jobs.go:709`).
7. **Chuỗi middleware có thứ tự có chủ ý và test hoá:** RequestID → ClientIP → OTel → Metrics → AccessLog → Recover → SecurityHeaders → NoCORS → BodyLimit (`middleware.go:489-508`); `Timeout` bị bỏ để áp theo route (`serve.go:213-218`, test `TestL_X3_PreAuthChainDropsTimeout`). AccessLog bọc ngoài Recover nên status 500 vẫn được log.
8. **Audit từ chối ghi 1 lần, bền qua rollback:** `serveAudited` (`router_denied.go:27-55`) ghi `authz.permission_denied` bằng tx riêng + `WithoutCancel`.
9. **Goroutine do module sinh ra được quản:** `Deps.Go` gắn vòng đời app, recover, WaitGroup (`build.go:65-67`, `plugins.go:329`).

## 4. Trace một request ghi dữ liệu có audit

Ví dụ: `POST /api/v1/users` (mời user), route `iam/component.go:220` với `module.Require("user:manage")`.

**Khởi động**
1. `cmd/server/main.go:14` `webkit.New(MustLoadConfig())` → `app.go:85`.
2. `main.go:17` `app.Run()` → `app.go:155` (signal ctx) → `app.go:163` `RunCommand` → `cli.go:25` `installCore()` (`defaults.go:66`, nạp 19 core component trước module người dùng, `defaults.go:128-137`) → `cli.go:28` `serve` → `serve.go:32`.
3. `serve.go:34` `requireRedis` → `:37` `otel.Setup` → `:56-136` đăng ký chuỗi middleware vào `a.mws` → `:144` `a.Start` (`app.go:173`: `Validate :174`, `Connect :179`→`:191`, `migrateOnStart :183`, `Build :187`).
4. `Build` (`build.go:29`): `collect :30` → `setupPlugins :33` → `Provide :36-42` → `SetRegistry :43-49` → `Init :55-80` → `svcs.resolve :95` → `syncPlugins :98` → `requestValidator :101` → `handler :106` (`build.go:382`).
5. `serve.go:201` → `a.Serve` (`app.go:258`): bắt Runner (`:271-294`), ops listener (`:295`), HTTP (`:303-310`).

**Request**
6. `http.Server` → `root` chi → mount `/api/v1` (`build.go:406`) → `api.Use(mw)` theo thứ tự `a.mws` (`build.go:386`): preAuth `middleware.go:100,175,218,194,281,451` → `audit.Middleware` (`audit.go:933`, UA vào ctx) → `auth.Middleware` (`auth/middleware.go:102`: cookie/Bearer, CSRF + Origin `:164-168`, đặt Actor bằng `actorctx.With :173-176`, kèm tên/email cho audit để khỏi tra user) → privacy notice → `Maintenance` (`middleware.go:526`) → csvlist → `RouteRules` → bulk-read → rate limit thường (`serve.go:132-136`).
7. Handler chain của route (lắp ở `router.go:113-122`, `build.go:391-399`), từ ngoài vào: plugin gate (nếu là plugin) → `deprecation` → `ConditionalGET` (chỉ GET) → `logModule` (`router.go:138`) → `deadline` (`:184`, timeout theo route) → `guard` (`:257`: Actor `:263`, `Authz.Check :308`) → `serveAudited` (`:330`→`router_denied.go:27`) → `idempotent` (`:127`, replay nằm *trong* guard, EXTERNAL-7 #9) → `preconditions` (`:146`) → `validator.Wrap` (`build.go:391`) → `WithMiddleware` → handler.
8. `iam.handleInviteUser` (`iam/users.go:459`) → validate → `s.withTx` (`iam/service.go:208`) → `db.WithTx` (`db.go:165`) → `insertInvitedUserTx` (`users.go:395`) → `s.auditInTx` (`users.go:447`) → `audit.Service.InTx` (`audit.go:459`) → `inTx :475` → `prepare :501` (actor, scope, redaction allowlist, PII digest; `publishRecorded :753` chèn outbox `core.audit.recorded` qua `jobs.Service.Publish`, `jobs.go:236`) → `appendPrepared :626` (insert thường hoặc khoá head hash-chain) → `tx.Commit` (`db.go:187`).
9. Sau commit: `SendLink` (`users.go:492`) → `queuedMailer.Send` (`defaults.go:147`) → `jobs.Enqueue(ctx, nil, …)` (tx riêng, `jobs.go:164`).
10. Bất đồng bộ: vòng `event dispatch` (`jobs.go:1104`, `DispatchEventsOnce :629`) nhận delivery → subscription `audit.forward`; job email qua `processOne` (`:337`).

## 5. Bất biến cốt lõi và mức độ được ép

| # | Bất biến | Ép bằng | Bằng chứng |
|---|---|---|---|
| I1 | Mọi route phải khai báo Require/Authenticated/Public | **Code + test** | `router.go:93`; `app_test.go` |
| I2 | Route non-public không chạy khi thiếu Actor / Authz | **Code + test** | `router.go:263,287`; `TestGuardEnforced` |
| I3 | Tên module/quyền/job/route/service không trùng; service graph không chu trình | **Code** (Build fail) | `build.go:240-338`, `checkServices` |
| I4 | Provide → SetRegistry → Init theo thứ tự `a.comps`; core trước module | **Code** (cấu trúc) | `build.go:36-80`, `defaults.go:137` |
| I5 | Lookup service chỉ sau mọi Init | **Code** | `build.go:129-134` `ErrServicesNotReady` |
| I6 | Row + audit + event + job commit/rollback cùng nhau | **Quy ước + helper** `module.Write`; core tự gọi `InTx` | `deps.go:150` ("MUST"), `write.go`; test chính cần DB |
| I7 | Mọi thao tác ghi *đều có* audit | **Chỉ quy ước** (không có kiểm tra tĩnh/động) | xem CORE-03 |
| I8 | Audit từ chối ghi đúng 1 lần | **Code + test** | `router_denied.go:37`, `aud02_i1_test.go` |
| I9 | Thứ tự shutdown (HTTP → worker → Go → Closer ngược → pool) | **Code + test** | `app.go:326-353`, `t2_shutdown_test.go`, `ext_k2_test.go:69` |
| I10 | Event giao *at-least-once*, handler idempotent | **Tài liệu** (`Subscription` comment); không có ordering | `module.go:99`; lease reclaim `jobs.go:720` |
| I11 | Plugin audit đi cùng tx | **Cố ý KHÔNG** (hàng đợi, nối sau commit) | DECISIONS.md:334 |
| I12 | Production bật các kiểm tra TLS/key | **Code, nhưng phụ thuộc chuỗi `"production"` chính xác** | CORE-01 |

## 6. Findings

### [CORE-01] `app.deploy_env` không validate; "prod" hoặc typo tắt toàn bộ kiểm tra production
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed (đọc code)
- File: `go/platform/config/config.go` · Lines: 221, 509-527, 546-547; `go/webkit/cli.go:148-155` · Component: config
- Evidence: `c.App.DeployEnv = c.String("app.deploy_env", "production")` (`:221`, không có enum check trong `Validate`). `IsProduction()` là `c.App.DeployEnv == "production"` (`:547`) và là điều kiện của: bắt buộc `WEBKIT_KEYS_PAGE_TOKEN` (`:509`), `sslmode=verify-full` (`:513-520`), `rediss://` (`:526`), allowlist log (`app.go:97`), request-validator mode (`build.go:415`), cảnh báo trusted proxies (`serve.go:294`). Trong khi `cli.go:149-153` chấp nhận alias `"prod"` cho `anonymize-copy`.
- Root cause: hai định nghĩa "production" khác nhau; giá trị lạ được coi là non-production thay vì bị từ chối.
- Impact: `WEBKIT_APP_DEPLOY_ENV=prod` (hoặc `Production`) khởi động bình thường với page-token key là hằng số trong source, DB không verify TLS, log không allowlist; trong khi `anonymize-copy` lại từ chối chạy — hành vi mâu thuẫn. Nhiều check khác dùng `!= "dev"` (nghiêm hơn) nên kết quả không nhất quán.
- Recommendation: `Validate` chấp nhận tập đóng (`production|staging|dev|test`), chuẩn hoá chữ thường; một hàm duy nhất `IsProduction`, `cli.go` gọi lại nó.
- Effort: XS · Breaking change: Yes nhẹ (deploy đang dùng giá trị lạ sẽ không start) · Verification: unit test `Validate` với `prod`, `Production`, `` .

### [CORE-02] Getter cấu hình im lặng rơi về default khi parse lỗi; khoá lạ không bị báo
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed (đọc code); tác động thực tế Likely
- File: `go/platform/config/config.go` · Lines: 606-650 (`lookup/Bool/Int/Duration`), 464-466, 217-330 · Component: config
- Evidence: `Duration` — `if d, err := time.ParseDuration(...); err == nil { return d }; return def` (`:643-649`); `Bool`, `Int` tương tự. `Validate` kiểm `server.shutdown_delay` bằng chính getter đó (`:464`) nên giá trị hỏng (`WEBKIT_SERVER_SHUTDOWN_DELAY=20`, thiếu đơn vị) trả `0` và **vượt** validate. `Load` flatten YAML thành map không có danh sách khoá hợp lệ → khoá viết sai (`server.shutdown_delya`) bị bỏ qua.
- Root cause: getter dùng cho cả đọc lẫn validate; không có bước "parse strict" cho các khoá đọc rải rác (`cfg.Duration("limits.bulk_read_flush_interval", …)` ở `serve.go:124`, `server.request_timeout` ở `router.go:174`).
- Impact: giá trị vận hành quan trọng (shutdown delay, request timeout, giới hạn) bị mặc định mà không cảnh báo; Helm kiểm `terminationGracePeriodSeconds` theo giá trị người vận hành *nghĩ* mình đặt.
- Recommendation: (a) khi key tồn tại mà parse lỗi → thu vào danh sách lỗi của `Validate` (không đổi chữ ký getter); (b) cảnh báo khoá không thuộc registry đã biết (log warn trước, strict sau).
- Alternative: chỉ làm (a) — rẻ, không thêm registry.
- Effort: S · Breaking change: Yes nhẹ (cấu hình sai trước đây âm thầm chạy sẽ bị từ chối) · Verification: test với `WEBKIT_SERVER_SHUTDOWN_DELAY=20` phải lỗi.

### [CORE-03] Bất biến "mọi ghi đều audit trong cùng tx" chỉ là quy ước
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `go/module/deps.go:150`, `go/module/write.go`, `go/testkit/contract/contract.go` · Component: module contract
- Evidence: `Audit` interface ghi chú "every write operation MUST call it in the same tx" (`deps.go:150`). Không có kiểm tra nào buộc: module tự dùng `d.Tx.WithTx` (`module.TxRunner` công khai) mà không gọi audit vẫn commit; `contract.go` không có phép thử audit; analyzer `tools/webkit-plugin` chỉ có fixture `psrpoc` liên quan tới audit. `module.Write` giúp nhưng không bắt buộc.
- Root cause: khó kiểm tĩnh "ghi DB ⇒ audit"; chọn helper thay vì enforcement.
- Impact: module (kể cả của đội khác) có thể thay đổi dữ liệu mà không có dấu vết; đây là bất biến mà người dùng enterprise tin tưởng nhất.
- Recommendation: thêm vào `testkit/contract` một phép thử động: gọi mỗi route POST/PUT/PATCH/DELETE đã đăng ký (qua `Registry.Routes`) với dữ liệu fixture và khẳng định số dòng `audit_events` tăng (hoặc route khai `module.NoAudit(reason)` tường minh). Lợi ích: biến quy ước thành cổng CI; chi phí: mỗi module phải cung cấp fixture; không breaking nếu opt-in.
- Alternative: analyzer `go vet` cấm `TxRunner.WithTx` trực tiếp trong handler, chỉ cho phép `module.Write`.
- Effort: M · Breaking change: No (opt-in) · Verification: module cố ý quên audit làm contract test đỏ.

### [CORE-04] Event dispatcher đơn luồng/pod, handler không timeout, lease 10 phút không heartbeat
- Severity: Medium · Priority: P2 · Confidence: Medium · Status: Likely (đọc code, chưa đo)
- File: `go/internal/core/jobs/jobs.go` · Lines: 1104 (một `loop("event dispatch")`), 629-697, 720-727 · Component: events
- Evidence: `Run` tạo `n = jobs.concurrency` worker cho job nhưng chỉ **một** vòng `DispatchEventsOnce`; subscriber chạy đồng bộ `safeHandle(ctx, sub.Handle, ev)` (`:672`) với `ctx` của Run, không timeout riêng; `ReclaimStuckDeliveries` đặt lại delivery `running` > `DeliveryLease` (mặc định 10m, `:722-726`) và không có `ExtendLease` như job (`runHandler`).
- Root cause: dispatcher thiết kế cho subscriber nhẹ (audit forward, notify).
- Impact: một subscriber chậm/treo chặn mọi delivery khác trên pod đó (các pod khác vẫn nhận); subscriber chạy quá 10 phút bị giao lại *trong khi vẫn chạy* → thực thi song song hai bản (vẫn đúng ngữ nghĩa at-least-once nhưng bất ngờ). Cũng không có đảm bảo thứ tự (đúng thiết kế, `ORDER BY next_attempt_at`).
- Recommendation: thêm timeout theo subscription (mặc định < lease) và tài liệu hoá "không thứ tự, một handler chậm chặn pod"; chỉ khi có số đo mới tăng số dispatcher (`events.concurrency`).
- Effort: S (timeout) / M (concurrency) · Breaking change: No · Verification: subscriber ngủ 2× timeout không làm trễ delivery thứ hai quá timeout.

### [CORE-05] Email mời/reset gửi sau commit, lỗi bị nuốt (không dùng outbox cho chính luồng core)
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- File: `go/internal/core/iam/users.go` · Lines: 492, 570, 870, 1354, 1408; `iam/batch.go:83` · Component: iam / jobs
- Evidence: `_ = s.auth().SendLink(r.Context(), in.Email, "auth.invitation", "/invite", tok)` sau khi `withTx` đã commit; `SendLink→queuedMailer.Send→jq.Enqueue(ctx, nil, …)` mở tx riêng (`defaults.go:172`). DECISIONS.md không ghi quyết định này (chỉ ghi ngoại lệ của plugin, dòng 209-210, 334).
- Impact: nếu Enqueue lỗi (DB nhấp nháy), user đã được tạo nhưng không có email và API vẫn trả 201; có `resendInvitation` để cứu nên mức thấp. Mâu thuẫn nhẹ với chính nguyên tắc outbox mà framework giao cho module.
- Recommendation: truyền `tx` vào `Enqueue` bên trong `withTx` (token đã có trong tx), hoặc ghi log/metric khi lỗi thay vì `_ =`.
- Effort: S · Breaking change: No · Verification: test chèn lỗi Enqueue → user không được tạo (hoặc lỗi được log).

### [CORE-06] `middleware.CSRF` là mã chết trong luồng production, test bảo vệ nhầm bản
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- File: `go/internal/platform/middleware/middleware.go:363-431`; `auth/middleware.go:164-168` · Component: middleware
- Evidence: grep `CSRF(` chỉ thấy lời gọi trong `middleware_test.go:107`; `StandardPreAuth` không dùng; CSRF thực chạy trong `auth.Middleware` (`OriginOK` + `CheckCSRF`).
- Impact: hai cài đặt CSRF có thể lệch nhau; test của bản chết cho cảm giác an toàn giả.
- Recommendation: xoá bản chết hoặc để auth gọi nó; đảm bảo test CSRF nhắm vào `auth.Middleware`.
- Effort: XS · Breaking change: No (internal) · Verification: grep không còn `CSRF(` ngoài test.

### [CORE-07] Dọn dẹp khi `Start` thất bại giữa chừng; `webkit routes` có tác dụng phụ migrate
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- File: `go/webkit/serve.go:144-147`, `cli.go:106-109`, `cli.go:241-249` · Component: lifecycle
- Evidence: `if err := a.Start(...); err != nil { return err }` rồi mới `defer a.Close()`; nếu `Build` lỗi sau `Connect`, pool/Redis không đóng và goroutine `Deps.Go` đã tạo trong `Init` không bị dừng. `Routes()` gọi `a.Start(ctx, true)` (migrate) chỉ để liệt kê route.
- Impact: tiến trình CLI thoát ngay nên vô hại; chỉ ảnh hưởng nhà nhúng `RunCommand`/test. `routes` chạm DB thật và migrate là bất ngờ cho lệnh "chỉ đọc".
- Recommendation: `defer a.Close()` ngay sau `Connect` (Close idempotent); cho `routes` một chế độ không migrate.
- Effort: XS · Breaking change: No · Verification: test Build lỗi → pool đóng.

### [CORE-08] Nuốt lỗi `Events.Publish` trong `audit.publishRecorded` và `lazyAuthz` fail-open khi `Authz == nil`
- Severity: Info · Priority: P3 · Confidence: Medium · Status: Confirmed (code), tác động Likely thấp
- File: `go/internal/core/audit/audit.go:753-759`; `go/webkit/serve.go:364-368` · Component: audit / csvlist
- Evidence: `_ = s.Events.Publish(ctx, tx, "core.audit.recorded", …)` — lỗi SQL làm tx rơi vào trạng thái aborted nên lệnh insert audit kế tiếp vẫn lỗi (an toàn), nhưng khi caller dùng savepoint (batch) hoặc lỗi marshal thì lỗi bị mất. `lazyAuthz.Check` trả `nil` nếu `Authz == nil` (khác `guard` trả 500), trong khi `ScopeFilter` panic nil.
- Recommendation: trả lỗi từ `publishRecorded`; `lazyAuthz` fail-closed.
- Effort: XS · Breaking change: No.

## 7. Điểm hạng mục: **7.5/10** (Framework Core)

- Lý do đạt: kernel nhỏ, thứ tự khởi động/tắt tường minh và có test; guard fail-closed; outbox/lease/shutdown được xử lý kỹ hơn mức thường thấy; ghi chú thiết kế gắn với DECISIONS.md; không thấy race/deadlock ở các đường đã đọc.
- Lý do trừ: cấu hình dễ sai âm thầm (CORE-01, 02); bất biến audit-ngoài-helper chưa được ép (CORE-03); dispatcher event đơn luồng (CORE-04); test then chốt cho tx/audit phụ thuộc DB (bị skip khi không đặt `WEBKIT_TEST_DB`); kernel gom nhiều trách nhiệm trong package `webkit` (~10k dòng, 70+ file với tên theo "wave" như `p5_`, `r1_`, `secrev_`) khiến khó đọc.
- Confidence: Medium (không chạy test; chỉ đọc code).
- Điều kiện nâng lên 8.5+: sửa CORE-01/02, thêm contract test audit (CORE-03), số liệu đo dispatcher dưới tải.

## 8. Chưa xác minh được

- Kết quả thực của các test cần DB/Redis (atomicity audit+outbox, shutdown thật) — chưa chạy.
- Hành vi dưới tải: head-of-line của dispatcher, tranh chấp khoá head hash-chain khi `audit.tamper_evidence=hash_chain` (DECISIONS.md:6-8 thừa nhận có trần thông lượng).
- Thread-safety của `go/internal/plugins` (breaker, gate cache) và `pluginiso`; plugin đang tạm dừng nên chỉ đọc lướt.
- `Build` gọi nhiều lần (comment `pluginsReady`) — chỉ là đường test, chưa kiểm tính idempotent.
- Phần ratelimit/Redis fallback (`serve.go:300-359`) chỉ đọc, không đánh giá sâu (thuộc agent khác).
