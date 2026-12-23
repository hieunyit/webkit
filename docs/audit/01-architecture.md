# 01 — Kiến trúc (Software Architect) — ARCH

Phạm vi: `origin/master` = `2a0e09e`. Tác giả: agent 01-arch. Chỉ đọc code + `go list` (không build/test, không chạm DB).

## 1. Phạm vi & phương pháp

- Đọc: `docs/ARCHITECTURE.md`, `docs/ai/ARCHITECTURE.md`, `docs/architecture/human-transaction-authorization.md`, các phần liên quan của `docs/DECISIONS.md` và `docs/guides/public-api.md`; `go/module/{deps,module}.go`, `go/webkit/{defaults,build,router,serve}.go`, `go/internal/apisurface`, các file `human_tx`/`authops` của core.
- Đã chạy (read-only): `go list -e -f '{{.ImportPath}} {{.Imports}}' ./go/... ./plugins/... ./cmd/...` (qua Docker) để dựng import graph **không tính test**; kiểm SCC bằng script Python; `grep` truy vấn sqlc (`go/internal/core/*/queries/*.sql`) để đo tham chiếu bảng chéo component; so sánh import giữa 4 package web qua `package.json` + grep.
- Hạn chế: không đọc sâu lifecycle `Build`/plugin gate (thuộc agent Core), không đánh giá API ergonomics (agent API). Phép đếm bảng chéo component là heuristic regex (`core.<table>`), có nhiễu với tên setting key (vd. `core.smtp`, `core.brand`).

## 2. Tóm tắt

- Kiến trúc **modular monolith** rõ ràng, nhất quán với mục tiêu (nội bộ, đội nhỏ). Không có vòng phụ thuộc: SCC = rỗng trên toàn bộ `go/...`, `plugins/...`, `cmd/...` (Confirmed).
- Dependency direction ở tầng SDK sạch: `go/module` chỉ import `contracts/core-api`; plugin chỉ import `go/module` + `go/platform/*`; core không import `go/webkit` hay `internal/plugins` (Confirmed bằng `go list`).
- Biên public được **cưỡng chế bằng test** (`apisurface`), nhưng biên **core↔core và schema `core` dùng chung thì không có test nào** (ARCH-01).
- Ranh giới dữ liệu giữa core component chỉ là quy ước: 42/81 bảng `core.*` được truy vấn bởi >1 component (heuristic), `core.users` bởi 11 component (ARCH-01).
- Một số hợp đồng ngầm qua type assertion trên interface vô danh (audit `RecordOutcome`/`RecordDenied`), lỗi theo kiểu **im lặng bỏ qua** (ARCH-02).
- Tài liệu kiến trúc lệch code ở nhiều con số/mô tả (13 vs 19 core component, 15/18/20 gói public, `main.go`) (ARCH-04).
- Human tx authorization là hợp đồng thử nghiệm gắn chặt vào schema `core` qua SQL function + row lock; **chưa có đường "machine"** cho thao tác ghi tự động của plugin (ARCH-05).
- Điểm đáng chú ý về chi phí: hạ tầng plugin ≈ 8,6k dòng Go + ≈ 9,5k dòng tooling cho **một plugin thật** (`inventory`) (ARCH-06, Unverified về lợi ích).

## 3. Điểm mạnh (có bằng chứng)

1. **Không có import cycle** và core DAG nông: `auth→audit; rbac→auth; iam→{audit,auth,rbac}; search→rbac; mcp→{auth,search}; sso→{auth,rbac}; privacy→settings; system→settings; storage→dataio; dataio→{audit,auth}` (từ `go list`, không tính test). Settings/jobs/notify/reports/reporting không phụ thuộc component khác.
2. **Cưỡng chế bề mặt public**: `go/internal/apisurface/apisurface_test.go:14-34` allowlist 20 gói; gói ngoài `internal` chưa khai báo làm test fail. Kèm quy trình đổi (`docs/guides/public-api.md:62`).
3. **Port/adapter đúng chỗ ở core**: `iam` định nghĩa `AuthOps` (`go/internal/core/iam/authops.go:31`) và adapter `authServiceAdapter` bọc `*auth.Service` — iam test được mà không cần auth thật. `module.Deps` toàn interface (`go/module/deps.go:30-`), core implement.
4. **Composition root tập trung**: `cmd/server/main.go` ~10 dòng; toàn bộ wiring ở `go/webkit/defaults.go:67-` (`installCore`), thứ tự `UseCore` = thứ tự Provide/SetRegistry/Init (tài liệu + code khớp ở mục này).
5. **Hợp đồng tuỳ chọn có tên** ở lifecycle: `module.Runner`, `Closer`, `ServiceProvider`, `RegistryAware`, `ServiceExporter/Consumer` (`go/webkit/build.go:45,55,320,331`) — mô hình "optional interface" nhất quán cho vòng đời.
6. **Quyết định được ghi lại** (DECISIONS.md ~679 dòng, ADR về Redis, `docs/architecture/*`), gồm cả trade-off chấp nhận (plugin in-process không phải sandbox: `docs/guides/plugin-isolation.md:9,65`). Đúng tinh thần "document WHY".
7. **Frontend DAG một chiều**: `core ← ui ← app ← testkit`; `webkit-core` không import gói webkit khác, `ui` chỉ import `core` (grep import). 
8. **Đường mở rộng có phân tầng rõ**: module (`Use`, tin cậy) vs plugin (`UsePlugin`, manifest + capability + isolation, role DB riêng) — phù hợp một framework nội bộ cần cả hai mức tin cậy.

## 4. Findings

### [ARCH-01] Không có test/lint cưỡng chế biên core↔core và quyền sở hữu bảng trong schema `core` dùng chung
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed (hiện trạng) / Likely (rủi ro trôi dần)
- File: `.golangci.yml` (không có `depguard`), `go/internal/apisurface/apisurface_test.go` (chỉ biên public) · Component: Go core
- Evidence:
  - `grep` test dùng `go/parser` chỉ thấy `go/internal/platform/log/n11_keys_test.go:56` và `go/webkit/p5_evil_test.go:225` (plugin fixture) — không có test nào dựng import graph của `internal/core/*`. `.golangci.yml` bật 17 linter, không có `depguard`/`importas`.
  - sqlc của **mỗi** component trỏ tới toàn bộ migration: `go/internal/core/sso/sqlc.yaml:5` `schema: ../../migrations/core` → mỗi component có bản sao model riêng của mọi bảng.
  - Truy vấn chéo thật: `go/internal/core/sso/queries/admin.sql:9` đọc `core.role_bindings`+`core.roles`; `sso/queries/scim.sql:48` `INSERT INTO core.group_members`; `go/internal/core/rbac/queries/rbac.sql:318` `DELETE FROM core.sessions`; `go/internal/core/jobs/queries/jobs.sql:184` `DELETE FROM core.sessions`. Heuristic: `core.users` có ở 11 component, `core.sessions` 8, `core.groups/group_members/role_bindings` đều ≥3 (42/81 bảng tham chiếu bởi >1 component; có nhiễu từ tên setting).
  - `go/platform/batch/batch.go:56` (gói **public**) import `internal/core/audit` để dùng `audit.Deferred/WithBatchID` — `audit` thực chất là shared kernel (cũng được import bởi auth, dataio, iam, privacy, webkit).
- Root cause: biên core được giữ bằng kỷ luật; coupling qua schema là cách đơn giản nhất cho 19 component chung một DB và một migration set.
- Impact: hôm nay DAG sạch và đây là **thiết kế chấp nhận được** cho modular monolith dùng chung schema (không thấy ADR cấm); rủi ro là agent/dev mới thêm `core/X → core/Y` hoặc SQL ghi bảng của component khác mà không ai phát hiện; khó trích xuất component sau này. `users`/`sessions`/`role_bindings` có thể đổi schema mà không biết ai đang đọc.
- Recommendation: (1) thêm test kiểu `p5_evil_test` (`parser.ImportsOnly`) khoá **danh sách cạnh hiện tại** của `internal/core/*` (allowlist như `apisurface`), cạnh mới = quyết định có chủ đích; (2) ghi `docs/architecture/core-table-ownership.md` (bảng → component chủ, ai được đọc/ghi); (3) tuỳ chọn: test đọc `queries/*.sql` kiểm `INSERT/UPDATE/DELETE core.<t>` chỉ trong component chủ (trừ allowlist: privacy erasure, jobs retention, sso SCIM).
- Alternative: `depguard` trong golangci (rẻ hơn, nhưng không kiểm được SQL).
- Effort: S · Breaking change: No · Verification: thêm cạnh giả `core/search → core/iam` → test fail; CI xanh với cạnh hiện tại.

### [ARCH-02] Hợp đồng audit "outcome/denied" biểu diễn bằng type assertion trên interface vô danh, thiếu thì bỏ qua im lặng
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `go/webkit/serve.go:82,113`; `go/webkit/router.go:320,378`; `go/internal/core/auth/human_tx.go:81`; `go/internal/core/auth/service.go:145`; `go/internal/core/sso/idtoken_audit.go:71`; `go/module/deps.go:213` · Component: module SDK / core
- Evidence: `module.Audit` chỉ có `InTx` (`deps.go:213-215`), nhưng ≥ 5 chỗ tự khai báo lại cùng method set:
  ```go
  rec, ok := s.Audit.(interface {
      RecordOutcome(ctx context.Context, result string, e module.AuditEntry) error })
  if !ok { return }
  ```
  (`auth/human_tx.go:81-85`; `auth/service.go:145` giống hệt; `router.go:320` dùng `RecordDenied(ctx, string, *ScopeRef)`).
- Root cause: mở rộng hợp đồng audit mà không đổi interface công khai (tránh breaking), nhưng không đặt tên cho phần mở rộng.
- Impact: nếu một `Audit` được bọc/giả (decorator, `testkit.AuditCore`, `moduletest`) mà không chuyển tiếp 2 method, audit của **login thất bại / permission_denied / human_tx** biến mất mà không có log hay lỗi (fail-open cho một control an ninh). Chữ ký lặp ở nhiều nơi dễ lệch. (Chưa xác minh `testkit`/`moduletest` có cung cấp 2 method — Unverified.)
- Recommendation: đặt tên `type OutcomeRecorder interface{ RecordOutcome(...) }`, `DeniedRecorder` (optional interface, cùng kiểu `module.Runner`), 1 helper `module.AsOutcomeRecorder(a Audit)`; khi thiếu → log Warn một lần + metric, hoặc `Build` fail nếu component core thiếu. Thêm test hợp đồng cho mọi implementation `Audit`.
- Alternative: gộp thẳng vào `module.Audit` — đúng hơn nhưng breaking cho plugin tự cài `Audit` (hiếm; chưa release nên rẻ ngay bây giờ).
- Effort: S · Breaking change: No (optional) / Yes nhẹ (gộp) · Verification: test decorator Audit không có `RecordOutcome` → thấy cảnh báo/fail; `grep 'Audit\.\(interface'` còn 0.

### [ARCH-03] `module.Deps` là service-locator lớn với ngữ nghĩa nil thay đổi theo loại module
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- File: `go/module/deps.go:30-` · Component: module SDK
- Evidence: ~20 trường (`DB, Tx, Authz, Audit, Users, Jobs, Events, Notify, Settings, Config, Log, Clock, Pages, Services, HTTP, Secrets, Integrations, Go, Storage, Datasets, Directory, Capabilities, Human…`); chú thích: "nil for core components and plain modules", "nil for non-plugins", "nil only when the app has no storage component" (`deps.go:51-80`). `Deps.DB *pgxpool.Pool` là pool thô cho module tin cậy.
- Root cause: Deps lớn dần theo từng tính năng (R1…R3, A1–A6, PR-xx) — mỗi trường nil-able.
- Impact: vi phạm Interface Segregation nhẹ; plugin author phải biết trường nào nil theo loại; kiểm tra `nil` rải rác. Khó nhận biết khi một dịch vụ "tắt" so với "không áp dụng". Đây là chi phí chấp nhận được khi API đang ổn định theo `apisurface`.
- Recommendation: không refactor lớn. Chỉ (a) thêm bảng "trường × loại module" vào `docs/guides/public-api.md` và test hợp đồng khẳng định nil/non-nil theo loại; (b) về dài hạn cân nhắc accessor `deps.Storage()` trả lỗi có kiểu thay vì nil.
- Alternative: chia Deps thành nhóm (`Deps.Plugin.*`) — breaking, chỉ làm ở major.
- Effort: S (doc+test) · Breaking change: No · Verification: test bảng nil/non-nil cho core, module, plugin trusted, plugin isolated.

### [ARCH-04] Tài liệu kiến trúc lệch code (số liệu và mô tả)
- Severity: Low · Priority: P1 (rẻ) · Confidence: High · Status: Confirmed
- File: `docs/ARCHITECTURE.md`, `docs/guides/public-api.md:7`, `docs/DECISIONS.md:89`, `go/webkit/defaults.go:62` · Component: docs
- Evidence (doc ↔ code):
  - "defaults.go (13 component UseCore…)" (`ARCHITECTURE.md` mục Wiring) và comment `defaults.go:62` "registers the 13 core components" ↔ danh sách `mods` ở `defaults.go:131-134` có **19** component (settings, jobs, audit, notify, mcp, rbac, auth, sso, me, iam, dataio, storage, search, reporting, reports, privacy, system, plugins, coreExports).
  - "`cmd/server/main.go` chỉ có … `app.Use(inventory.Module())`" ↔ `cmd/server/main.go:14-16` dùng `registerPlugins(app)` + `app.UsePlugin(extraPlugins...)`.
  - Số gói public: "15" (`DECISIONS.md:89`), "(18)" (`public-api.md:7`), allowlist thật 20 (`apisurface_test.go:14-34`).
  - `ARCHITECTURE.md` nhãn chủ "A0…A7" (tên agent cũ), danh sách `go/platform/{…10}` ↔ 14 gói thực; CLI thiếu `rotate-keys` (`cli.go:36`).
  - `docs/ai/ARCHITECTURE.md` (21 dòng) mô tả luồng request nhưng không có bản đồ gói/phụ thuộc; mở bằng "ghép các module Go" dù hướng hiện tại là plugin.
- Root cause: ARCHITECTURE.md viết ở giai đoạn A0 và không có test/CI giữ số liệu.
- Impact: người/agent mới học sai (đặc biệt "module KHÔNG import module", số lõi, `main.go`). Số gói public nên sinh từ test.
- Recommendation: cập nhật các mục trên; thay các con số bằng "xem `apisurface_test.go`"; thêm sơ đồ ở mục 5 dưới vào `ARCHITECTURE.md`; đổi comment `defaults.go:62`.
- Effort: XS · Breaking change: No · Verification: grep lại các chuỗi "13 component", "(18)", "app.Use(inventory".

### [ARCH-05] Human tx authorization: chỉ có đường "human", gắn chặt vào schema `core`, chưa có đường "machine"
- Severity: Medium · Priority: P2 · Confidence: Medium · Status: Confirmed (thiếu machine path) / Likely (rủi ro khoá)
- File: `docs/architecture/human-transaction-authorization.md:7-20,38-48,70-75`; `go/module/deps.go:83-85,122-160`; migrations `202612290503/04` · Component: auth/plugin contract
- Evidence: "Bearer-token requests, background jobs, and machine calls cannot satisfy the contract" (dòng 9). Hàm SQL `core_api.human_require` khoá `core.sessions/users/group_members/role_bindings/permissions/plugins` (bảng Row locks); tài liệu thừa nhận "Row-lock ordering can deadlock against concurrent IAM/RBAC operations" và tự gắn "experimental" tới khi có test đủ. Không tìm thấy hợp đồng tương ứng cho service account/job (`grep -i machine_tx|MachineTx` = 0 kết quả; "machine" chỉ xuất hiện 1 lần trong doc).
- Root cause: bài toán được giải theo ca đầu tiên (thao tác nhạy cảm do người dùng thực hiện), bằng cách đẩy kiểm quyền xuống DB trong transaction của plugin.
- Impact: (1) plugin cần ghi tự động (job/runner như CronHub) không có cơ chế uỷ quyền tương đương → sẽ tự dựng cơ chế riêng, phân mảnh mô hình bảo mật; (2) logic phân quyền (RBAC effective permission) nay có **hai bản** — Go (`Authz`) và SQL (`human_require`) — phải giữ đồng bộ khi RBAC tiến hoá (scope kế thừa mới "fail closed" — dòng 70); (3) nhà cung cấp phụ thuộc vào thứ tự khoá của core → đổi migration RBAC/IAM có thể gây deadlock với plugin.
- Recommendation: trước khi mở rộng sang plugin thật: ghi ADR chốt (a) machine path = grant theo service account + capability + audit chung "actor_kind", hay (b) cố ý không hỗ trợ (job chỉ chạy dưới quyền do người duyệt); (c) test chéo Go-vs-SQL (cùng fixture → cùng quyết định). Giữ "experimental" cho tới khi đủ test ghi trong doc. (Chi tiết lifecycle/lock thuộc agent Core/Security.)
- Alternative: tách xác thực thành dịch vụ ngoài process — vượt quy mô hiện tại.
- Effort: M (ADR + test chéo) / L (nếu làm machine path) · Breaking change: No (đang experimental) · Verification: test tương đương Go/SQL; ADR được ghi.

### [ARCH-06] Chi phí hạ tầng plugin lớn so với bằng chứng sử dụng (một plugin thật)
- Severity: Low · Priority: P3 · Confidence: Medium · Status: Unverified (đánh giá lợi ích), số liệu LOC Confirmed
- File: `go/internal/plugins` (≈4,2k dòng non-test), `go/internal/platform/pluginiso` (≈3,6k), `workspace` (≈0,8k), `go/module/{plugin,capabilities,dataset,directory,integration,storage,workspace}.go` (≈2,0k), `tools/webkit-plugin` (≈9,5k); `plugins/` chỉ có `inventory` + 3 fixture `_evil/_e2edep/_dxfix`.
- Evidence: tổng Go non-test ≈92k dòng ⇒ hạ tầng plugin ≈ 10% Go, cộng ≈9,5k tooling; chỉ một plugin nghiệp vụ thật. Memory dự án ghi "plugin tạm dừng, ưu tiên web base" trong khi `AGENTS.md:9` hướng dẫn mọi nghiệp vụ mới dùng plugin.
- Root cause: thiết kế cho mô hình đa-plugin (isolation, approval, egress, core_api) trước khi có nhiều consumer.
- Impact: đây là **thiết kế có chủ đích** (không phải lỗi). Rủi ro là hợp đồng plugin được kiểm với 1 consumer ⇒ khả năng phải breaking khi plugin thứ 2–3 xuất hiện, trong lúc `COMPATIBILITY.md` hứa SemVer; và chi phí bảo trì cho mọi thay đổi core (mỗi thay đổi bảng `core.*` phải xét `core_api` view/catalog).
- Recommendation: không giảm bớt; thay vào đó **xây plugin thứ hai khác miền** (vd. workflow/job-heavy) như phép thử hợp đồng trước tag đầu tiên, và coi `docs/architecture/plugin-gap-analysis.md` là backlog. Gắn nhãn "experimental" cho phần chưa có consumer (human_tx, integrations).
- Effort: L · Breaking change: Unknown · Verification: plugin thứ hai chỉ dùng gói public, `webkit-plugin check` xanh, không sửa `go/module`.

### [ARCH-07] Wiring core bằng setter/closure phụ thuộc thứ tự; `Service.DB` là kiểu cụ thể
- Severity: Low · Priority: P3 · Confidence: High · Status: Confirmed
- File: `go/webkit/defaults.go:84-129`; `docs/DECISIONS.md:631`; 16 khai báo `DB *pgxpool.Pool` trong `go/internal/core/*` · Component: composition root
- Evidence: `c.mcp.SetPrivacyGate(...)`, `c.mcp.SetSearch(...)`, `c.auth.Hooks = func(s){ c.iam.SetAuthService(s); s.IsAdmin = ...; c.settings.Service().ElevatedCheck = s.IsElevated; c.privacy...; c.plugins.ElevatedCheck... }` — nhiều cross-wiring qua trường func đặt sau khi tạo. DECISIONS:631 tự thừa nhận "`Service.DB` là `*pgxpool.Pool` cụ thể, không tiêm được lỗi".
- Root cause: tránh vòng import giữa core bằng cách bơm hàm thay vì interface có tên (DIP ở dạng func-field).
- Impact: quên một setter → nil func chỉ lộ lúc chạy; khó test lỗi DB. Không phải vấn đề tức thời; `iam.AuthOps` cho thấy mô hình tốt hơn đã có.
- Recommendation: khi chạm vào, chuyển từng cụm func-field sang port nhỏ có tên (theo mẫu `AuthOps`), và thêm test "installCore wired" kiểm mọi func-field không nil. Không cần dự án riêng.
- Effort: S–M · Breaking change: No (internal) · Verification: test khẳng định wiring đầy đủ.

## 5. Sơ đồ kiến trúc hiện tại (Mermaid, đã kiểm bằng `go list`)

```mermaid
graph TD
  main[cmd/server main.go + plugins_gen] --> kernel[go/webkit<br/>composition root, Build, Serve, CLI]
  kernel --> core
  kernel --> host[go/internal/plugins<br/>plugin host + state]
  kernel --> iplat[go/internal/platform/*<br/>middleware, pluginiso, plugingate, ratelimit, otel...]
  host --> iplat
  subgraph core[go/internal/core 17 pkg, 19 component]
    audit
    auth --> audit
    rbac --> auth
    iam --> rbac
    iam --> auth
    iam --> audit
    sso --> rbac
    sso --> auth
    me --> rbac
    notify --> auth
    search --> rbac
    mcp --> search
    mcp --> auth
    dataio --> auth
    dataio --> audit
    storage --> dataio
    privacy --> settings
    privacy --> audit
    system --> settings
    jobs
    reports
    reporting
    settings
  end
  core --> sdk[go/module SDK<br/>Module, Router, Deps, Plugin, Capabilities]
  core --> pub[go/platform/* public helpers]
  pub -. facade .-> iplat
  pub -. batch imports .-> audit
  plug[plugins/id backend] --> sdk
  plug --> pub
  sdk --> contracts[contracts/core-api]
  core -. shared schema core.* .-> pg[(PostgreSQL schema core)]
  plug -. role + schema riêng .-> pg2[(schema plugin + core_api views)]
  wcore[webkit-core] --> wui[webkit-ui] --> wapp[webkit-app] --> wtk[webkit-testkit]
  pfe[plugins/id frontend] --> wapp
```

Chú thích: cạnh `core→core` là cạnh Go thật (không tính test); đường nét đứt `core.*` là coupling qua schema (ARCH-01); `pub -.-> audit` là `platform/batch → core/audit`.

## 6. Đánh giá theo khía cạnh

| Khía cạnh | Nhận xét |
|---|---|
| Pattern | Modular monolith + ports (Deps) + composition root; phù hợp đội nhỏ, một binary. Layered trong từng component (handlers → service → sqlc store). |
| SOLID | SRP: file lớn nhưng theo component (iam 8,8k dòng, `users.go` 1,6k — Likely cần tách khi tiếp tục lớn). DIP: tốt ở SDK, trung bình ở core (func-field, ARCH-07). ISP: `Deps` lớn (ARCH-03). |
| Coupling/cohesion | Component cohesive; coupling qua DB schema cao hơn qua Go (ARCH-01). |
| Abstraction | Optional interface tên rõ cho lifecycle; còn vài hợp đồng ẩn (ARCH-02). |
| Consistency | sqlc + chi + problem+json nhất quán; mỗi component cùng layout (`queries/`, `store/`, `sqlc.yaml`). |
| Over/under-engineering | Plugin platform nhiều hơn mức consumer hiện có (ARCH-06); phần core không thấy trừu tượng thừa. |
| Debt | Docs drift (ARCH-04); `Service.DB` concrete; test đặt tên theo mã tính năng (`p5_`, `r1_`, `n3_`…) khó tìm theo miền. |
| Scalability | Stateless-ish, Redis bắt buộc, nhiều replica có test (`r10_replicas_test.go`, runbook 2.0b); **worker chạy chung process API** (`app.go:269-283`, CLI không có chế độ worker-only) — scale API và job gắn nhau. |

## 7. Khả năng tiến hoá 3–5 năm (giả định tường minh)

Giả định: (A1) vẫn một tổ chức/đội 3–10 dev, deploy một binary; (A2) 2–10 plugin nghiệp vụ nội bộ; (A3) một Postgres duy nhất, tải vài trăm rps/instance; (A4) có release SemVer sau khi publish; (A5) agent AI viết phần lớn code.

- Giữ được: thêm module/plugin, thêm core component (đã có mẫu), thêm replica. Biên public + OpenAPI + catalog `core_api` là điểm neo ổn định.
- Điểm nghẽn có khả năng xuất hiện: (1) schema `core` chung — đổi `users/sessions/role_bindings` chạm nhiều component, không có bản đồ sở hữu (ARCH-01); (2) plugin contract mới có 1 consumer (ARCH-06) → rủi ro break thứ nhất khi A4 đúng; (3) co-located worker nếu job nặng (ARCH-gap, dưới); (4) hai bản logic quyền (Go/SQL) (ARCH-05).
- Khi A1/A2 sai (nhiều đội độc lập): lúc đó mới cần tách worker và cân nhắc tách `iam/rbac/auth` thành module độc lập; chuẩn bị rẻ bây giờ = ARCH-01 (khoá biên + bản đồ bảng). **Không** khuyến nghị microservices.
- Khi A5 đúng: các test chặn biên (apisurface, analyzer plugin) là cơ chế bảo vệ kiến trúc chính — nên bổ sung ARCH-01/02 theo cùng kiểu.

Khoảng trống phụ (Info, không thành finding riêng): thiếu chế độ `serve --role=worker|api` để scale job độc lập; hiện mọi replica chạy cả worker (`go/webkit/app.go:269-283`; chưa đo — Unverified về tác động tải).

## 8. Đề xuất điểm hạng mục: **7.5/10**

- Đạt: không cycle (Confirmed), dependency direction đúng ở SDK/plugin, biên public có test, tài liệu quyết định phong phú, DIP có mẫu tốt (`AuthOps`), phân tầng module/plugin hợp lý, frontend DAG sạch.
- Trừ: biên core↔core và quyền sở hữu bảng không được cưỡng chế (−0,8); hợp đồng audit ngầm fail-open (−0,5); tài liệu kiến trúc lệch (−0,4); human_tx chưa có machine path, logic quyền nhân đôi Go/SQL (−0,5); plugin platform chưa được kiểm bằng nhiều consumer (−0,3).
- Confidence: Medium–High (graph Confirmed bằng `go list`; số liệu bảng chéo là heuristic).
- Nâng điểm lên ≥ 8,5: ARCH-01 + ARCH-02 + ARCH-04 xong; ADR cho ARCH-05; plugin thứ hai khác miền qua `webkit-plugin check` mà không sửa SDK.

## 9. Chưa xác minh được

- `testkit`/`moduletest` có cài `RecordOutcome/RecordDenied` hay không (ARCH-02 impact).
- Đếm bảng chéo component chỉ là regex; chưa phân loại đọc vs ghi cho từng bảng (chỉ kiểm tay 4 trường hợp).
- Tác động tải của worker đồng vị (không chạy benchmark).
- Lifecycle `Build`, plugin gate/isolation, SQL `core_api` — thuộc agent Core/Security; chưa đọc sâu.
- Không đánh giá API ergonomics, OpenAPI (agent API).
