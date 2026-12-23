# 01 — Đánh giá Kiến trúc tổng thể (Agent 01-arch)

Commit khảo sát: `f349a55` (master). Phương pháp: đọc mã thật + thống kê import bằng `grep` (không build/test). Prefix finding: `ARCH`.

## 1. Phạm vi & phương pháp

- Đọc: `docs/ARCHITECTURE.md`, `docs/DECISIONS.md` (tới mục 2026-12-15), `go/module/{deps,services,module}.go`, `go/webkit/{defaults,router,serve,coreexports}.go`, `go/platform/batch/batch.go`, `go/internal/core/*` (đếm LOC, import chéo, truy vấn SQL), `go/internal/platform/*`, `go/internal/plugins`, package.json của 4 gói web.
- Dựng đồ thị import mức package bằng `grep` trên file không phải `_test.go` (kết quả mục 2). Không chạy `go list`/`go vet` (không được phép build) nên "không có cycle" là suy ra từ đồ thị grep + việc repo biên dịch được trong CI (CI không do tôi kiểm chứng).
- Không đọc sâu: vòng đời bootstrap (Framework Core agent), ergonomics API (API agent), bảo mật, hiệu năng.
- Giới hạn: chưa đọc từng file trong 17 core component; nhận định về cohesion nội bộ từng component là Unverified.

## 2. Tóm tắt

- Hướng phụ thuộc đúng như tài liệu: `go/module` **không import gì** trong repo (grep rỗng) → SDK hợp đồng sạch; core component implement interface của `module`; kernel `go/webkit` là composition root duy nhất import toàn bộ core.
- Đồ thị core → core là DAG: `iam → {auth, rbac, audit}`, `rbac → auth`, `auth → audit`, `storage → dataio`, `mcp → auth`, `privacy/system → settings`… Không thấy chu trình. `internal/platform/*` không import core (ngoại lệ duy nhất là một comment trong `mail.go`).
- Bề mặt public được chặn bằng test (`go/internal/apisurface`) và có quyết định thu hẹp 51 → 15 gói (DECISIONS 2026-12-12) — thực hành tốt hiếm thấy ở dự án giai đoạn này.
- Rủi ro cấu trúc lớn nhất: các component core **chia sẻ một schema `core` và truy vấn SQL xuyên component** (ARCH-01), và các hợp đồng "ngầm" qua type assertion interface vô danh trên `Deps.Audit` (ARCH-02) — thất bại là lặng lẽ.
- Không thấy over-engineering nghiêm trọng ở tầng backend: không có hexagonal giả, không microservice; modular monolith phù hợp mục tiêu (xem docs). Lo ngại over-engineering nhẹ: bề mặt `module.Deps`/`Extensions` đang lớn và có field chỉ dành cho plugin (đang tạm dừng).
- Hygiene bảo trì: tài liệu kiến trúc lệch code (13 vs 17 component), tên file test theo "mã wave" của agent (`n6_oracle_test.go`, `t1_external7_test.go`) khó tra cứu.
- Điểm đề xuất: **7.5/10**.

## 3. Kiến trúc hiện tại

```mermaid
graph TD
  subgraph Public["Bề mặt public (SemVer, chặn bởi apisurface test)"]
    module["go/module<br/>(0 import nội bộ)"]
    plat["go/platform/*<br/>(14 gói; errors,httpx = facade)"]
    testkit["go/testkit"]
    coreapi["go/api/coreapi (gen)"]
  end
  subgraph Kernel["go/webkit — composition root (~3.8k LOC)"]
    app["App: Use/UseCore/UsePlugin/Build/Run<br/>defaults.go: installCore (hardwire)"]
  end
  subgraph Core["go/internal/core/* — 17 component, 1 schema `core`"]
    audit --- store1[(core.*)]
    auth --> audit
    rbac --> auth
    iam --> auth
    iam --> rbac
    iam --> audit
    sso --> auth
    sso --> rbac
    me --> auth
    me --> rbac
    search --> rbac
    dataio --> auth
    dataio --> audit
    storage --> dataio
    mcp --> auth
    privacy --> settings
    system --> settings
    reporting
    reports
    jobs
    notify
  end
  subgraph IP["go/internal/platform/* (hạ tầng)"]
    mw[middleware, httpx, errors, ratelimit, keys, otel, metrics, log, rediskit, pluginiso, plugingate...]
  end
  plugins["go/internal/plugins (host plugin)"]
  app --> Core
  app --> IP
  app --> plugins
  app --> module
  Core --> module
  Core --> plat
  Core --> IP
  plat -. facade .-> IP
  plat -- batch --> audit
  plugins --> IP
  proj["cmd/server, examples, plugins/*"] --> app
  proj --> module
  subgraph Web["web/packages"]
    wcore[webkit-core] --> wui[webkit-ui] --> wapp[webkit-app] --> demo[apps/demo]
    wtk[webkit-testkit] --> wapp
  end
```

## 4. Điểm mạnh (có bằng chứng)

1. **SDK hợp đồng cô lập hoàn toàn**: `grep` import `github.com/hieunyit/webkit/go/...` trong `go/module` (không test) cho kết quả rỗng. Module/plugin chỉ phụ thuộc hợp đồng — đúng Dependency Inversion.
2. **Core phụ thuộc một chiều, không chu trình** (đồ thị mục 2/3); `internal/platform` không import core. Hạ tầng (`ratelimit`, `middleware`, `keys`) tách khỏi nghiệp vụ.
3. **Biên public được cưỡng chế bằng máy**: `go/internal/apisurface` + DECISIONS "Thu hẹp public Go API (X8)"; giảm bề mặt cam kết SemVer từ 51 xuống 15 gói là quyết định kiến trúc có ghi lý do và hệ quả.
4. **Facade có chủ đích** `go/platform/{errors,httpx}` che bản cài đặt nội bộ: cho phép đổi nội bộ không phá API.
5. **Fail-fast khi khởi động**: route thiếu `Require/Public`, trùng quyền/job/audit action/route, `ServiceConsumer` thiếu provider hoặc vòng → `Build` lỗi (docs/ARCHITECTURE.md, `module/services.go`). Lỗi kiến trúc bị phát hiện sớm thay vì lúc chạy.
6. **Quyết định được ghi lại cùng trade-off** (DECISIONS.md: hash-chain audit, SCIM scope, batch If-Match) — đây là ADR thực tế dù không dùng template ADR.
7. **Frontend phân tầng acyclic**: `core ← ui ← app ← demo`; `webkit-core` không import `ui/app`; `webkit-ui` chỉ import `webkit-core` (19 chỗ); `webkit-app` import `core` (99) + `ui` (67).

## 5. Findings

### [ARCH-01] Các core component chia sẻ một schema `core` và truy vấn SQL xuyên ranh giới component; không có luật phụ thuộc nội bộ được cưỡng chế
- Severity: Medium
- Priority: P2
- Confidence: Medium
- Status: Confirmed (sự kiện), Likely (tác động)
- File: `go/internal/core/{iam,rbac,me,privacy,search}/queries/*.sql`, `docs/ARCHITECTURE.md` mục Migration · Component: core
- Evidence: số tham chiếu bảng trong sqlc của từng component — `iam`: `core.users` ×27, `core.role_bindings` ×14, `core.roles` ×10, `core.group_members` ×8; `rbac`: `core.role_bindings` ×27, `core.role_permissions` ×16; `privacy`: `core.sessions` ×3, `core.mfa_factors` ×2, `core.audit_pii` ×2; `me`: `core.sessions`, `core.mfa_factors`, `core.login_events`. Go-level: `iam` dùng cụ thể `auth.APIToken`, `auth.Service`, `rbac.Service`, `rbac.RoleSuperAdmin`… (không qua `module.Deps` interface); `storage` import `dataio.FileStore`. ARCHITECTURE.md: "MỘT bảng goose `core.goose_db_version`". `apisurface` chỉ chặn ranh giới public/internal, không thấy luật cho phụ thuộc giữa core component (chưa thấy test tương đương — Unverified).
- Root cause: core được thiết kế như một khối (một schema, một dòng version) để đơn giản; cohesion theo "chủ đề" nhưng sở hữu bảng không rõ.
- Impact: (a) đổi schema bảng của một component có thể làm vỡ truy vấn của component khác mà compile Go không báo; (b) không thể tách/tắt một component (ví dụ bỏ `mcp`, `reports`) hay thay bản cài đặt `rbac` mà không đụng nhiều chỗ; (c) về 3–5 năm, khi core tới ~25+ component, nguy cơ "big ball of mud" bên trong core. Đây là trade-off **chấp nhận được** cho một modular monolith có một đội — không phải lỗi.
- Recommendation: (1) ghi bảng "table ownership" (bảng → component sở hữu) vào ARCHITECTURE.md; (2) thêm test kiểu `apisurface` cho import nội bộ core (allow-list cạnh `iam→auth/rbac/audit`, …) để DAG hiện tại được cố định; (3) quy ước: component khác chỉ đọc bảng của chủ qua hàm/ view do chủ export, không viết JOIN thẳng. Chi phí: S; lợi ích: ngăn trôi kiến trúc; không phá API.
- Alternative: tách schema theo component (`iam.*`, `rbac.*`) — lợi ích cô lập thật nhưng chi phí migration lớn (FK, goose version riêng, cross-schema join), breaking cho DB đã triển khai; **chưa chứng minh được lợi ích** nên không đề xuất lúc này.
- Effort: S (guard + doc) · Breaking change: No
- Verification: test mới fail khi thêm import `core/x → core/y` ngoài allow-list.

### [ARCH-02] Hợp đồng ngầm qua type assertion interface vô danh trên `Deps.Audit` — thất bại lặng lẽ
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `go/webkit/router.go:320,378`, `go/webkit/serve.go:80,111`, `go/internal/core/auth/service.go:144`, `go/internal/core/sso/idtoken_audit.go:71` · Component: kernel/auth/sso/audit
- Evidence:
```go
rec, ok := s.Audit.(interface {
    RecordOutcome(ctx context.Context, result string, e module.AuditEntry) error
})
if !ok { return }
```
(auth/service.go:144–148). `RecordDenied` được assert tương tự tại `webkit/router.go:320`. Các assertion tương tự còn ở `jobs` (batch handler, DECISIONS: "gắn qua type assertion trên `Deps.Events`"), `reporting.go:208`, `search.go:637`, `audit.go:1057`.
- Root cause: interface `module.Audit` công khai được giữ nhỏ; khả năng mở rộng dùng cho riêng core được thêm bằng optional interface thay vì khai báo tên.
- Impact: nếu ai đó thay `Deps.Audit` bằng wrapper (test fake, decorator, hoặc audit mới) thì `RecordOutcome`/`RecordDenied` biến mất mà **không lỗi biên dịch lẫn lỗi khởi động** → mất audit từ chối đăng nhập (AUD-02) — một yêu cầu tuân thủ. Đây là chỗ kiến trúc phụ thuộc vào "trùng hợp kiểu dữ liệu".
- Recommendation: khai báo một interface nội bộ có tên (vd. `internal/core/audit.OutcomeRecorder`) và assert **một lần** ở `Build`/`Provide`; thiếu thì fail startup (hoặc ít nhất log ERROR một lần). Giữ nguyên `module.Audit` public. Effort S, không breaking.
- Alternative: mở rộng `module.Audit` — không nên, vì cam kết SemVer cho phương thức chỉ core cần.
- Effort: S · Breaking change: No
- Verification: test dựng `App` với Audit wrapper thiếu phương thức → `Build` trả lỗi có tên interface.

### [ARCH-03] `go/platform/batch` (public) phụ thuộc cụ thể vào `internal/core/audit`
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `go/platform/batch/batch.go:56,447-449,658` · Component: platform/batch
- Evidence: `"github.com/hieunyit/webkit/go/internal/core/audit"` và dùng `audit.Deferred{}`, `audit.WithBatchID`, `audit.WithDeferred`. Toàn bộ các gói public khác chỉ import `module`/`internal/platform`/gói public khác; `batch` là gói public duy nhất kéo một core component vào.
- Impact: lớp "platform" (helper cho module) không còn là lớp thấp hơn core → vi phạm hướng phụ thuộc mô tả trong ARCHITECTURE.md ("module → module + platform"; core → platform). Không gây lỗi hiện tại (cùng một Go module), nhưng làm `batch` không thể dùng với Audit khác hoặc test với fake audit thuần.
- Recommendation: chuyển phần ngữ cảnh audit (`WithBatchID`, `Deferred`) xuống `internal/platform` hoặc một gói `auditctx` nhỏ mà cả `audit` và `batch` cùng dùng. Effort S, không breaking (API public của `batch` không đổi).
- Effort: S · Breaking change: No
- Verification: `go list -deps ./go/platform/batch` không còn `internal/core/audit`.

### [ARCH-04] `go/webkit` là composition root cứng: 17 component được hardwire, không có cách tắt từng cái
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `go/webkit/defaults.go:64-…`, `core` struct · Component: kernel
- Evidence: `installCore` dựng `core{auth, iam, rbac, jobs, settings, privacy, dataio, notify, system, plugins, storage, mcp}` và "registers the 13 core components … unless the caller already registered core components itself (tests)". Cơ chế thay thế là all-or-nothing (nếu có bất kỳ `UseCore` nào thì bỏ toàn bộ mặc định — `for _, c := range a.comps { if c.core { return } }`). `go/webkit` import mọi core package (bảng import: auth, audit, system, storage, settings, privacy, sso, search, reports, reporting, rbac, notify, me, mcp, jobs, iam, dataio).
- Impact: dự án downstream muốn bỏ `mcp`/`reports` hay thay `notify` phải tự dựng lại toàn bộ danh sách `UseCore` đúng thứ tự (thứ tự = thứ tự Provide/SetRegistry/Init — một ràng buộc ngầm). `features.*` có thể che một phần ở runtime (Unverified chi tiết). Đây có vẻ là chủ ý ("project's main.go không lặp lại wiring").
- Recommendation: chưa cần đổi. Nếu có nhu cầu thật: thêm option `webkit.WithoutCore("mcp", ...)`/cờ trong config thay vì mở kiến trúc. Ghi rõ ràng buộc thứ tự trong doc. Không đề xuất refactor lớn — chưa chứng minh được lợi ích.
- Effort: S · Breaking change: No
- Verification: test `WithoutCore("reports")` → route không đăng ký, `Build` vẫn thành công.

### [ARCH-05] Tài liệu kiến trúc lệch code
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `docs/ARCHITECTURE.md` (Bản đồ gói, Wiring A7), `go/webkit/defaults.go:64` · Component: docs
- Evidence: ARCHITECTURE.md: "13 component UseCore"; `ls go/internal/core` có 17 thư mục. Bản đồ gói liệt kê `{auth,sso,me}/{iam,rbac}/{audit,notify,jobs,dataio,search,settings,privacy,system}` — thiếu `storage`, `mcp`, `reporting`, `reports`. Câu "Spec 4.1: `cmd/server/main.go` chỉ có … `app.Use(inventory.Module())`" khác `main.go` hiện tại (registerPlugins/UsePlugin, theo 00-project-overview §4).
- Impact: người đọc mới (và agent) nhận bản đồ sai; mâu thuẫn với chính nguyên tắc "tài liệu chống drift".
- Recommendation: cập nhật bảng gói + số lượng; thêm một mục "core component & phụ thuộc" (sinh từ ARCH-01 test). Effort XS.
- Effort: XS · Breaking change: No
- Verification: một test đếm thư mục `internal/core/*` so với danh sách trong doc (hoặc sinh bảng tự động).

### [ARCH-06] Tên file test theo "mã wave/đợt" thay vì chủ đề
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `go/internal/core/dataio/t1_external7_test.go`, `go/internal/core/iam/n6_oracle_test.go`, `go/webkit/p5_*_test.go`, `web/packages/webkit-app/src/{f4,k4,l2,o3,o4,t3}*.test.tsx` · Component: test organization
- Evidence: tên như `secrev_g7c_test.go`, `ext3_k5_test.go`, `n6_group_source_test.go`, `base1.screens.test.tsx`; hàm `TestN6_4c_NoBindingExistenceOracle`. ARCHITECTURE.md đặt quy ước `TestAUTH01_...` (mã tính năng), nhưng nhiều test dùng mã đợt.
- Impact: khó trả lời "hành vi X được kiểm ở đâu"; mã đợt vô nghĩa sau khi lịch sử agent bị lãng quên. Ảnh hưởng bảo trì 3–5 năm, không ảnh hưởng đúng đắn.
- Recommendation: khi chạm tới file, đổi tên theo chủ đề; không làm hàng loạt một lần (rủi ro diff lớn, vô ích trước release). Effort M nếu làm hết.
- Effort: M · Breaking change: No
- Verification: không còn tên file khớp `^[a-z]\d+_` khi review.

### [ARCH-07] `module.Deps` là struct "to" với field chỉ dành cho plugin/test
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Confirmed (cấu trúc), Unverified (mức đau thực tế)
- File: `go/module/deps.go:33-70` · Component: SDK
- Evidence: `Deps` có 17 field, trong đó `HTTP`, `Secrets` "nil for core components and plain modules", `Storage`/`Datasets` "nil only when the app has no … component (unit tests)". Đồng thời `DB *pgxpool.Pool` đưa kiểu pgx vào hợp đồng public.
- Impact: Interface Segregation yếu: module phải đoán field nào có thể nil; mỗi field mới là thêm cam kết SemVer. Cho dự án đã chọn Postgres/pgx làm nền, việc lộ `pgxpool` là nhất quán (INTENTIONAL DESIGN), nhưng nâng pgx lên v6 sẽ là breaking cho mọi module.
- Recommendation: không đổi ngay. Trước tag 1.0 cân nhắc: ghi rõ trong COMPATIBILITY.md rằng pgx v5 là một phần hợp đồng; nhóm field plugin-only vào sub-struct (`Deps.Plugin *PluginDeps`) **trong giai đoạn chưa phát hành** khi chi phí breaking ≈ 0. Sau release phương án này đắt hơn nhiều. Quyết định cuối thuộc API agent/chủ dự án.
- Alternative: giữ nguyên và chỉ thêm field mới khi thật cần.
- Effort: M · Breaking change: Yes (nếu gộp field)
- Verification: build `examples/` và `plugins/inventory` sau thay đổi.

### [ARCH-08] Frontend `webkit-app` đang lớn dần thành một gói đơn khối
- Severity: Low
- Priority: P3
- Confidence: Medium
- Status: Confirmed (kích thước), Unverified (đau thực tế)
- File: `web/packages/webkit-app/src/createApp.tsx` (929 dòng), `pages/settings/PersonalSettingsPage.tsx` (1087), `pages/admin/AdminIamPage.tsx` (929) · Component: web
- Evidence: `webkit-app` ≈ 18.8k dòng không test; ba file > 900 dòng; thư mục `src/` gồm cả ~30 file test cạnh code.
- Impact: khó tái sử dụng từng trang/tính năng; thời gian build/test tăng; ranh giới "trang admin" vs "shell" chỉ là thư mục. Chưa có bằng chứng đây đang gây lỗi.
- Recommendation: không tách package. Chỉ tách file lớn theo chức năng khi sửa. Tách gói chỉ khi có nhu cầu tải lười/độc lập phát hành (không có bằng chứng).
- Effort: S/lần · Breaking change: No
- Verification: n/a.

## 6. Đánh giá theo tiêu chí

| Tiêu chí | Nhận định |
|---|---|
| Pattern | Modular monolith + plugin host; Ports/Adapters nhẹ qua `module.Deps`. Phù hợp; không "architecture astronautics". |
| Separation of concerns | Tốt ở biên public/internal; core ↔ core còn nối trực tiếp (ARCH-01). |
| SOLID | D (đảo phụ thuộc) tốt ở `module`; I yếu ở `Deps` (ARCH-07); O tốt qua `Extensions`/`ServiceProvider`. |
| Coupling/cohesion | Coupling bảng DB cao trong core (ARCH-01); cohesion theo component tốt ở mức tên/LOC (reporting 743, reports 652 LOC, tách bạch registry vs dashboards, có doc). |
| Circular dependency | Không phát hiện (Confirmed bằng grep). |
| Extensibility | Cao cho module (Extensions, Services, Events); khó thay/tắt core (ARCH-04). Plugin: tạm dừng. |
| Over/under-engineering | Hơi dư ở bề mặt Deps/Extensions so với 1 dự án tham chiếu; chưa quá mức. Service locator `Lookup(name) any` + reflect mất type-safety nhưng được bù bằng `Requires()` kiểm lúc khởi động (trade-off chấp nhận được). |
| Technical debt | Nhẹ: doc drift, tên test theo wave, hợp đồng ngầm audit. |

### Khả năng tiến hoá 3–5 năm (giả định)

Giả định: (A1) vẫn là một đội/một repo, tối đa 25–30 core component; (A2) Postgres + Redis vẫn là nền; (A3) plugin sẽ được tiếp tục sau khi web base ổn; (A4) có ít nhất một dự án downstream thật dùng v1.x.
- Với A1–A2: **modular monolith đủ**, không cần microservice. Đòn bẩy đáng làm nhất là cố định DAG core + ownership bảng (ARCH-01), vì đây là thứ nhanh mục nhất khi component tăng.
- Nếu A3 thành hiện thực: ARCH-02/07 trở nên quan trọng hơn (nhiều bên thứ ba dựa vào hợp đồng); nên rà soát `Deps` **trước** tag đầu tiên.
- Điểm gãy tiềm ẩn (Hypothesis, chưa đo): hash-chain audit có trần thông lượng ghi (DECISIONS) và migration core một dòng version — cả hai là điểm nghẽn quy mô, không phải cấu trúc; để Performance/DevOps agent đánh giá.
- Không đề xuất tái kiến trúc lớn (tách service, tách schema, event sourcing): chưa có bằng chứng lợi ích > chi phí.

## 7. Đề xuất điểm: **7.5 / 10**

- Lý do đạt: SDK sạch, đồ thị phụ thuộc DAG, biên public được cưỡng chế bằng test, fail-fast khi khởi động, quyết định có ghi chép/trade-off, không over-engineer theo kiểu chia service giả.
- Lý do trừ: coupling schema/SQL xuyên component chưa có guard (ARCH-01); hợp đồng ngầm audit thất bại lặng (ARCH-02); `platform/batch → core/audit` ngược tầng (ARCH-03); doc drift; `Deps` phình.
- Confidence: Medium (đánh giá cấu trúc từ import graph + mẫu, chưa đọc từng component; chưa chạy `go list -deps`/CI).
- Điều kiện nâng lên ≥ 8.5: có test cưỡng chế DAG core + ownership bảng, startup-check cho các optional interface audit/events, cập nhật ARCHITECTURE.md, quyết định `Deps` trước tag đầu tiên.

## 8. Chưa xác minh được

- Không chạy `go list -deps`/`go vet`, nên "không chu trình" dựa vào grep import (ngoại trừ import qua alias/dot-import — không thấy trong mẫu).
- Có hay không test bảo vệ import giữa các core component (ngoài `apisurface`) — chưa tìm thấy, chưa đọc hết `go/internal/apisurface`.
- Mức hoạt động thực của `features.*` trong việc tắt component (liên quan ARCH-04).
- Cohesion nội bộ của `iam` (8.1k LOC), `auth` (6k), `rbac` (5.1k) — ba component lớn nhất; chưa đánh giá có cần tách hay không.
- Phụ thuộc nội bộ của `webkit-core` với `webkit-app` (grep thấy chuỗi `webkit-app` trong 3 file của `webkit-core`/`ui`; có vẻ là comment/tên, chưa xác nhận không phải import).
