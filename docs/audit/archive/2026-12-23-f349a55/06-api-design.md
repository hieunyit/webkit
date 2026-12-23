# 06 — API Design Review (Agent 06-api)

Commit HEAD `f349a55`. Reviewer: API Platform Engineer. Phạm vi: public Go API, HTTP contract, npm exports, chính sách tương thích.

## 1. Phạm vi & phương pháp

Đã đọc: `docs/guides/public-api.md`, `docs/COMPATIBILITY.md`, `CHANGELOG.md` [Unreleased], `docs/DECISIONS.md` (O1, T4, X8), `go/module/{module,router,deps,ext,plugin}.go`, `go/webkit/{app,deprecation}.go`, `go/platform/{errors,httpx,batch}`, `go/internal/apisurface/apisurface_test.go`, `api/core.openapi.yaml` (info, Problem, servers, x-changelog), `api/.spectral.yaml` + `api/spectral/*.js`, `examples/hello`, `plugins/inventory/backend`, `docs/guides/module-authoring.md`, `web/packages/webkit-*/package.json` + `src/index.ts`, `.github/workflows/ci.yml` (job `api-breaking`).

Lệnh đã chạy: chỉ `cat/grep/find/git` đọc. Không build/test. Số đếm export dùng regex ở cột 0 (`^func [A-Z]|^type [A-Z]|...`) nên là **cận dưới xấp xỉ** (không đếm method, field, hằng trong khối `const (...)`).

Giới hạn: không biên dịch được `go doc` nên không có số export chính xác; không chạy oasdiff/spectral; không kiểm tra `.d.ts` thực tế trong `dist/`.

## 2. Tóm tắt

- Hợp đồng HTTP được quản trị tốt: OpenAPI 3.1 là nguồn sự thật, Spectral có 5 hàm custom (path kebab, snake_case, changelog, deprecation, operation rules), oasdiff chặn breaking trên PR, lỗi theo RFC 9457 với `code` ổn định và `request_id` bắt buộc.
- Cơ chế deprecation phía HTTP chuẩn sách giáo khoa (Deprecation RFC 9745, Sunset RFC 8594, `Link rel=successor-version`, metric theo client, runway tối thiểu 6 tháng do Spectral ép).
- Ranh giới public/internal rõ ràng nhờ `go/internal` + test allowlist `apisurface`. Nhưng test chỉ khoá **danh sách gói**, không khoá **chữ ký symbol**; CI không có `apidiff`/`gorelease` hay API-extractor cho npm, trong khi tài liệu cam kết "chỉ thêm" (API-02).
- Bề mặt `go/module` rất lớn (>= 165 khai báo top-level, `plugin.go` 693 dòng, `dataset.go` 520 dòng) và trộn hợp đồng module tối thiểu với phần plugin/dataset/storage mà plugin đang tạm dừng; đóng băng tất cả ở 1.0 là rủi ro (API-03).
- Tài liệu tự mâu thuẫn về số/danh sách gói public (16 / 18 / 19 / 10) (API-01).
- npm dùng `export *` hàng loạt, không có báo cáo API; bề mặt thực tế khó xác định (API-04).
- Chưa có tag; nhãn "1.0.0" đã xuất hiện ở CHANGELOG, OpenAPI, npm, Helm trong khi breaking changes còn ở [Unreleased]. Được DECISIONS chấp nhận (chưa có release), nhưng phải có điểm cắt rõ ràng (API-05).
- Trải nghiệm người mới ở mức tốt: `hello` dùng 1 permission + 1 route, route thiếu `Require/Public` làm Build thất bại.

## 3. Điểm mạnh (có bằng chứng)

1. **Fail-closed ở khai báo route.** `go/module/router.go:9`: "Every route MUST get exactly one of Require(...), Authenticated() or Public(); otherwise the app refuses to start." Người mới không thể vô tình để route mở.
2. **`module.Base` giảm chi phí giao diện 10 phương thức.** `module.go:24`: `Base` no-op; `examples/hello/hello.go:14` chỉ `type helloModule struct{ module.Base }` rồi override `Name`, `Permissions`, `Routes`. Thêm method vào `Module` không vỡ module nhúng `Base`.
3. **Handler là `net/http` thuần** (`GET(path string, h http.HandlerFunc, ...)`), không buộc framework HTTP riêng; dễ đọc, dễ test.
4. **Generics dùng đúng chỗ**: `module.ProvideService[T]` / `MustService[T]` (module-authoring.md, mục service registry), `pagination.ListSource[Item]`; có kiểm tra lúc khởi động (trùng tên, thiếu provider, vòng phụ thuộc, sai kiểu).
5. **Một mô hình lỗi duy nhất.** `api/core.openapi.yaml:7960` `Problem` bắt buộc `[type,title,status,code,request_id]`; `go/platform/errors` là facade cùng kiểu với bản internal (`type Error = impl.Error`) nên `As/HasCode` hoạt động xuyên facade; catalog mã đóng với `Register` mở cho module; mã `etag_mismatch` được thống nhất cho cả 412 và lỗi từng mục batch (DECISIONS O1).
6. **Quy ước được máy kiểm tra**: `.spectral.yaml` rule `wk-snake-case`, `wk-path-kebab-plural`, `wk-path-depth` (tối đa 2 cấp), `wk-changelog`, `wk-deprecated-sunset` (`checkDeprecation.js`: `MIN_MONTHS = 6`).
7. **Idempotency, ETag, merge-patch, batch, pagination là primitive nhất quán**: `module.MergePatch()`, `RequireIfMatch()`, `Router.Batch`, `page_token`/`next_page_token`/`total_size`, `Idempotency-Key` có tham số dùng chung (`CORE_EXT_PARAMS` trong `checkOperationRules.js`).
8. **Deprecation có số liệu vận hành**: `go/webkit/deprecation.go` đặt header + metric `webkit_deprecated_calls_total{operation,client}`, nhãn client bị chặn trần 200 để không nổ cardinality.
9. **Lối thoát `Deprecated:` đã được dùng đúng**: `go/platform/batch/batch.go:82` `CodePreconditionFailed` giữ alias, ghi `Deprecated:` + tham chiếu DECISIONS O1.
10. **Ví dụ thực**: `plugins/inventory/backend/module.go:160` cho thấy toàn bộ option (`Scoped`, `ScopeFromBody`, `AnyScope`, `MergePatch`, `RequireIfMatch`, `Batch`, `WithTimeout`) trong một chỗ có chú thích.

## 4. Findings

### [API-01] Tài liệu mâu thuẫn về danh sách/số lượng gói public
- Severity: Medium · Priority: P0 · Confidence: High · Status: Confirmed
- File: `docs/COMPATIBILITY.md` (mục "Thế nào là thay đổi phá vỡ"), `docs/guides/public-api.md` (tiêu đề), `docs/guides/module-authoring.md:9`, `go/internal/apisurface/apisurface_test.go:16-36` · Component: tài liệu hợp đồng
- Evidence:
  - COMPATIBILITY: "trong 16 gói Go public".
  - public-api.md: "Danh sách gói public (18)" (bảng 18 dòng; `testkit` và `testkit/contract` gộp một dòng).
  - allowlist thực tế trong test: 19 mục (đếm `public = []string{...}`).
  - module-authoring.md:9 chỉ liệt kê `go/platform/{config,crud,db,errors,etag,httpx,idempotency,pagination,query,validate}`, thiếu `batch`, `dataset`, `twophase`, `upload`, `api/coreapi/testkit/contract`, trong khi inventory dùng `batch`, `upload`, `twophase`.
- Root cause: mỗi đợt (L1, R2, R3) thêm gói và chỉ cập nhật một tài liệu.
- Impact: định nghĩa "breaking" của dự án tham chiếu một con số sai; người mới không biết gói nào được phép import. Thiệt hại thấp nhưng chạm đúng tài liệu cam kết.
- Recommendation: sinh danh sách gói từ `apisurface.public` vào một nguồn duy nhất (script hoặc test so khớp số trong COMPATIBILITY/public-api/module-authoring với allowlist); sửa module-authoring theo danh sách thật.
- Effort: XS · Breaking change: No
- Verification: test mới fail khi tài liệu lệch allowlist.

### [API-02] Không có kiểm tra tương thích chữ ký cho Go và npm
- Severity: High · Priority: P0 (trước tag đầu tiên) · Confidence: High · Status: Confirmed
- File: `.github/workflows/ci.yml` (chỉ có job `api-breaking` = oasdiff, dòng 116-131); `go/internal/apisurface/apisurface_test.go` · Component: CI / governance
- Evidence: `grep -nE 'apidiff|gorelease|api-extractor|attw'` trong `.github`, `Makefile`, `web/package.json` không trả kết quả. Test apisurface chỉ so tên gói (`TestL_X8_PublicPackagesAreAllowListed`).
- Root cause: bảo vệ breaking được làm cho HTTP (oasdiff) nhưng chưa cho Go/TS, dù COMPATIBILITY cam kết "đổi chữ ký hoặc xoá định danh export cần MAJOR".
- Impact: một PR đổi chữ ký trong `go/module` hay xoá export trong `@hieunyit/webkit-*` đi qua CI xanh. Cam kết ổn định chỉ dựa vào review thủ công; với đội phát triển bằng agent theo "wave", rủi ro thực.
- Recommendation: thêm `golang.org/x/exp/cmd/apidiff` (hoặc `gorelease`) so với tag/baseline cho 19 gói public, bắt đầu từ tag đầu tiên; với npm dùng `@microsoft/api-extractor` (báo cáo `.api.md` được commit) hoặc so snapshot `.d.ts`. Thêm điều kiện: fail nếu khác biệt không đi kèm changeset major/bản ghi DECISIONS.
- Alternative: snapshot đơn giản `go doc -all` của các gói public commit vào repo, diff trong CI (chi phí thấp, kém tinh vi).
- Effort: M · Breaking change: No
- Verification: PR thử đổi chữ ký `module.Require` bị CI chặn.

### [API-03] Bề mặt `go/module` quá rộng và trộn hợp đồng cốt lõi với phần plugin/dataset/storage
- Severity: Medium · Priority: P0 (quyết định trước 1.0; không phải sửa code ngay) · Confidence: Medium · Status: Confirmed (số đếm) / Likely (hệ quả)
- File: `go/module/*.go` · Component: SDK module
- Evidence: đếm top-level exported bằng regex: `go/module` >= 165, `go/webkit` >= 43, `go/testkit` >= 33, `go/platform/pagination` >= 52 (cận dưới). `wc -l`: `plugin.go` 693, `dataset.go` 520, `ext.go` 224, `deps.go` 221. `public-api.md` dòng `go/module` liệt kê khoảng 80 định danh kèm nhãn đợt (P1, P7, T4, R1, R2, R3). `Deps` có 17 trường, trong đó `HTTP`, `Secrets`, `Go`, `Storage`, `Datasets` chủ yếu cho plugin (`deps.go:48-66`).
- Root cause: mọi đợt cùng thêm vào một gói; ổn định public được áp dụng đồng đều bất kể mức trưởng thành. Plugin tạm dừng từ 2026-12-14 (memory/overview) nhưng hợp đồng plugin (R1 isolation/tier, R2 dataset, R3 storage) vẫn nằm trong gói "stable".
- Impact: mỗi định danh trong 1.0 là một cam kết SemVer. Người mới mở `go doc module` thấy hơn trăm định danh, đa số không liên quan module đầu tiên. Chi phí khi phải đổi R1/R2 sau khi plugin quay lại phát triển sẽ là MAJOR.
- Recommendation (chọn một, theo thứ tự chi phí tăng dần):
  1. Thêm bậc ổn định vào `public-api.md`: "Stable" (Module, Router, Deps cốt lõi, Extensions) và "Experimental" (Plugin*, Capabilities, Dataset*, Storage*), đồng thời ghi `// Experimental:` trong godoc; cam kết SemVer chỉ áp dụng cho Stable.
  2. Hoặc tách `go/module/plugin` (và tuỳ chọn `module/dataset`) trước tag đầu tiên.
- Lợi ích: giữ tự do thay đổi phần đang chưa dùng. Chi phí: (1) gần 0; (2) đổi import cho `plugins/inventory`, `tools/webkit-plugin` (breaking nội bộ, chưa có release nên miễn phí lúc này, đắt sau tag). Không đề xuất chia nhỏ module quá mức.
- Effort: XS (phương án 1) / M (phương án 2) · Breaking change: Yes (phương án 2, chỉ hiện tại là chấp nhận được)
- Verification: godoc hiển thị nhãn; `webkit-plugin check` vẫn xanh.

### [API-04] npm: bề mặt công khai là hợp của các `export *`, không có danh mục API
- Severity: Medium · Priority: P1 · Confidence: Medium · Status: Likely
- File: `web/packages/webkit-core/src/index.ts` (22 dòng `export *`), `webkit-app/src/index.ts` (11) · Component: npm
- Evidence: `webkit-core/src/index.ts:3`: `export * from './api/schema.zod';` (sinh tự động), `export * from './api/types'` ...; đếm `^export (const|function|type|interface|class)` toàn `src` (không kể test/story): core 406, ui 149, app 195 (cận trên cho phần tới được qua barrel, vì chưa lọc file nội bộ không nằm trong barrel). COMPATIBILITY: "chỉ những gì export từ entry là public".
- Root cause: barrel mở rộng; mọi `export` mới trong file được re-export tự động trở thành cam kết SemVer.
- Impact: đổi tên hàm nội bộ trong một file đã `export *` là breaking mà không ai nhận ra (liên quan API-02). Schema zod sinh tự động tăng số định danh với mỗi thay đổi OpenAPI. Người dùng khó biết phần nào là chủ đích.
- Recommendation: danh sách export tường minh cho các barrel ổn định (hoặc `@public/@internal` tag + api-extractor); đánh dấu `@internal` cho phần chỉ để `webkit-app` dùng (webkit-app import từ webkit-core hơn 30 định danh).
- Effort: M · Breaking change: Unknown (phụ thuộc phần nào đã được dùng ngoài repo; hiện chưa publish nên rủi ro thấp)
- Verification: báo cáo api-extractor; build `.d.ts`.

### [API-05] Nhãn "1.0.0" đã dùng trước khi có tag; x-changelog gom nhiều thay đổi dưới cùng một version
- Severity: Medium · Priority: P0 · Confidence: High · Status: Confirmed
- File: `CHANGELOG.md` (`[1.0.0] - 2026-12-12` + `[Unreleased]`), `api/core.openapi.yaml:4,8-86`, `docs/COMPATIBILITY.md` ("webkit 1.0.0"), `git tag` rỗng · Component: versioning
- Evidence: `info.version: 1.0.0`; `x-changelog` có >= 10 mục đều `version: 1.0.0` (đếm bằng grep), trải nhiều ngày (mục đầu `date: '2026-12-23'`); CHANGELOG [Unreleased] liệt kê break (Redis bắt buộc, `Deps.HTTP` đổi kiểu, `batchTarget` -> `batchItems`, đổi npm scope). `docs/DECISIONS.md:454` chấp nhận break vì "chưa có trong bản phát hành nào".
- Root cause: 1.0.0 là nhãn kế hoạch, chưa phải điểm cắt.
- Impact: nếu tag tạo xong mà `x-changelog` vẫn theo quy ước hiện tại (`wk-changelog` cho phép nhiều mục cùng version), changelog API không cho tích hợp biết thay đổi nào có trong bản nào; ngoài ra hai nguồn changelog (CHANGELOG.md và `x-changelog`, tiếng Việt) phải đồng bộ thủ công. Đây là việc được chấp nhận theo DECISIONS (INTENTIONAL DESIGN) cho giai đoạn hiện tại, không phải lỗi; vấn đề là thiếu quy tắc chuyển đổi.
- Recommendation: ghi vào RELEASING.md bước "đóng băng": tag `v1.0.0` -> từ đó `x-changelog` mục mới phải version cao hơn (cập nhật `checkChangelog` để yêu cầu strictly-increasing sau tag hoặc khi version khác `1.0.0` base); sửa ngày `[1.0.0] - 2026-12-12` thành ngày tag thật hoặc để `Unreleased`. Xác nhận lại việc cắt 1.0.0 gồm cả phần plugin tạm dừng (liên hệ API-03).
- Effort: S · Breaking change: No
- Verification: spectral lint fail khi thêm mục mới cùng version đã phát hành.

### [API-06] Predictability của route options: tên và ngữ nghĩa không đồng đều
- Severity: Low · Priority: P2 · Confidence: Medium · Status: Confirmed
- File: `go/module/router.go:49-121` · Component: Router options
- Evidence: tiền tố lẫn lộn: `Require`, `Public`, `Authenticated`, `Scoped`, `AnyScope`, `Summary` (trần) vs `WithTimeout`, `WithMiddleware` (`With*`) vs `Streaming()`, `MergePatch()`, `RequireIfMatch()`. `Require` nghĩa là "cần permission" còn `RequireIfMatch` là "cần header". Đáng chú ý hơn: `AnyScope(AnyScopeAll)` đổi `Require` từ AND sang OR (router.go:81-84: "ANY of the Require perms (OR, unlike the usual AND)"). `Streaming` và `WithTimeout` loại trừ nhau, `ScopeFromBody` loại trừ `Scoped` (chỉ có trong doc, không có ở type).
- Impact: người mới dễ đoán sai ngữ nghĩa quyền (rủi ro bảo mật mềm); xung đột option chỉ phát hiện nếu Build kiểm.
- Recommendation: không đổi tên (breaking); bổ sung bảng "option nào loại trừ nhau" và kiểm Build-time lỗi rõ cho tổ hợp sai (cần xác minh Build đã làm chưa: Unverified); với `AnyScopeAll` cân nhắc option riêng `RequireAny(...)` ở bản MINOR, giữ cũ làm `Deprecated`.
- Effort: S · Breaking change: No
- Verification: test tổ hợp option sai trả lỗi Build có thông điệp.

### [API-07] `go/module` và `Deps` lộ kiểu `pgx` / `pgxpool`
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed (INTENTIONAL DESIGN một phần)
- File: `go/module/deps.go:11,28-34,175-215` · Component: Deps
- Evidence: `DB *pgxpool.Pool`, `Audit.InTx(ctx, tx pgx.Tx, ...)`, `Jobs.Enqueue(ctx, tx pgx.Tx, ...)`, `TxRunner.WithTx(fn func(tx pgx.Tx) error)`; comment ở `Jobs.Enqueue` ghi rõ lý do (outbox cùng giao dịch).
- Impact: nâng pgx major (v6) là breaking cho mọi module; ghi nhận làm ràng buộc dài hạn, không phải lỗi. `Changes map[string]any`, `Payload any`, `Settings.Schema []byte` kém type-safety nhưng hợp lý vì JSON.
- Recommendation: ghi trong COMPATIBILITY rằng pgx v5 là một phần hợp đồng và nâng major pgx là MAJOR của webkit.
- Effort: XS · Breaking change: No

### [API-08] Ví dụ `hello` chưa minh hoạ cách idiomatic của framework
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- File: `examples/hello/hello.go:32-36` · Component: DX
- Evidence (hiện tại): handler tự set header và `json.NewEncoder(w).Encode(map[string]string{...})` trong khi `httpx.JSON`, `httpx.Fail` là helper công khai (public-api.md) và inventory dùng chúng (`handlers.go:143`).
- Improved alternative (chỉ khi justified: giúp người mới học đúng helper và định dạng lỗi):
```go
r.GET("/hello", func(w http.ResponseWriter, r *http.Request) {
    httpx.JSON(w, http.StatusOK, map[string]string{"message": "hello"})
}, module.Require("greeting:read"), module.Summary("Say hello"))
```
(chữ ký chính xác của `httpx.JSON` cần kiểm: Unverified.)
- Effort: XS · Breaking change: No

### [API-09] `Router` là interface do framework cài; thêm method là breaking cho bên tự cài
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed (đã ghi nhận trong DECISIONS)
- Evidence: `docs/DECISIONS.md:37`: `Router.Batch` "phá vỡ cho ai tự cài đặt module.Router (chỉ fake trong test)". Cam kết public-api.md nói "interface tuỳ chọn mới" làm cách thêm.
- Recommendation: cho các interface do framework cài (`Router`, `Storage`, `DatasetRegistry`, `Authz`) mở rộng qua interface tuỳ chọn kiểm bằng type assertion (như `ServiceProvider`/`Runner`) sau 1.0, đúng cam kết hiện có; ghi rõ "không tự cài các interface này" trong godoc.
- Effort: XS · Breaking change: No

## 5. Đề xuất điểm: **7.0 / 10** (confidence: Medium)

- Lý do đạt: hợp đồng HTTP có kỷ luật cao (Spectral custom, oasdiff, Problem Details thống nhất, deprecation machinery đầy đủ); public/internal tách bằng cơ chế của Go và có test khoá; thiết kế fail-closed; ví dụ và hướng dẫn tốt; các quyết định break được ghi trong DECISIONS.
- Lý do trừ: không có kiểm tra chữ ký Go/npm (-1.0, API-02); bề mặt `go/module` lớn và chưa phân bậc ổn định (-0.7, API-03); `export *` npm (-0.4, API-04); tài liệu mâu thuẫn (-0.3), thiếu quy tắc chuyển đổi version (-0.3), tên option chưa đồng nhất (-0.3).
- Điều kiện nâng lên 8.5+: API-02 (apidiff + api-extractor trong CI), phân bậc Stable/Experimental cho phần plugin, nguồn sự thật duy nhất cho danh sách gói.
- Không trừ điểm cho: thông điệp API chỉ tiếng Anh, break trong [Unreleased] (đã chấp nhận), plugin tạm dừng.

## 6. Chưa xác minh được

- Số export chính xác (`go doc`/`go list` chưa chạy); số trong báo cáo là cận dưới/ước lượng bằng regex.
- Build-time có từ chối tổ hợp option loại trừ nhau (`Streaming`+`WithTimeout`, `ScopeFromBody`+`Scoped`) hay không.
- Chữ ký `httpx.JSON` và nội dung `.d.ts` thực tế của 4 gói npm.
- `oasdiff` có thật sự cấu hình bỏ qua/cho phép break ở [Unreleased] hay không (CI log không có).
- Ngôn ngữ mô tả OpenAPI là tiếng Việt (430 `description:`); chưa đánh giá tác động tới người tích hợp ngoài nhóm (có thể là INTENTIONAL theo đối tượng nội bộ, DECISIONS O1 chỉ nói về message lỗi).
- Chất lượng thông báo lỗi Build cho người mới (chưa chạy).
