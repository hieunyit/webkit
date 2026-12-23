# 06 — API Design Review (Agent 06-api)

Phạm vi: `origin/master` = `2a0e09e`. Prefix finding: `API`. Chỉ đọc (cat/grep/find); không build/test.

## 1. Phạm vi & phương pháp

Đã đọc: `go/internal/apisurface/apisurface_test.go`, `docs/guides/public-api.md`, `docs/COMPATIBILITY.md`, README (mục API public),
`docs/guides/module-authoring.md` (592 dòng), `docs/DECISIONS.md` (các mục X8, T4, Router.Batch), `CHANGELOG.md` `[Unreleased]`,
`go/module/*.go` (3936 dòng non-test), `examples/hello`, `plugins/inventory` (module.go, README, plugin.yaml), `plugins/AGENTS.md`,
`api/core.openapi.yaml` (146 path, 188 operationId, 106 thao tác ghi), `api/.spectral.yaml` + `api/spectral/*`, `contracts/core-api/README.md`,
`.github/workflows/ci.yml`, `Makefile`, `web/packages/webkit-*/package.json` và `src/index.ts*`.
Giới hạn: đếm identifier export của Go bằng grep (xấp xỉ, bỏ qua `const (...)`/`var (...)` block nên số thật cao hơn); không có
`go doc`/api-extractor để đếm chính xác; số export TS chỉ đếm dòng `export` ở barrel (nhiều là `export *`). Không chạy Spectral/oasdiff.

## 2. Tóm tắt

- Số gói public Go **thực tế = 20** (allowlist trong `apisurface_test.go`), nhưng tài liệu ghi **18** (`public-api.md`), **16** (README, COMPATIBILITY), 15 (DECISIONS, lịch sử). Cơ chế chặn gói mới tốt, nhưng bản thân tài liệu lệch → chính cam kết "không đổi chữ ký 16 gói" mơ hồ.
- Cam kết ổn định ghi rõ ("chỉ thêm, deprecate ≥1 MINOR") nhưng **CI không kiểm chữ ký Go/TS**: chỉ có `oasdiff` (HTTP) và `core-api-compat` (SQL catalog). Không `apidiff`/`gorelease`/`api-extractor`. `apisurface` chỉ kiểm *tên gói*, không kiểm *identifier*.
- Không có phân tầng Stable/Experimental cho Go/TS dù đã có tính năng "thử nghiệm" (`human_tx`); chỉ có nhãn trong changelog/OpenAPI.
- `go/module` là bề mặt rất rộng (≥174 top-level + 36 method, 16 file, hàng chục tên `Dataset*`, `Storage*`, `Plugin*`) gom nhiều mối quan tâm; `Deps` và các interface dịch vụ khiến "chỉ thêm" thực chất có thể phá người tự cài đặt (DECISIONS đã thừa nhận cho `Router.Batch`).
- TS: 4 gói dùng `export *` ở barrel → mọi export mới/đổi tên của file con tự thành public; không snapshot bề mặt.
- HTTP contract nhất quán, được lint mạnh (12 luật `wk-*`, RFC 9457 `Problem` bắt buộc, sunset ≥6 tháng, oasdiff trên PR). Điểm yếu nhỏ: header `RateLimit`/`RateLimit-Policy` server phát ra không có trong OpenAPI; `Idempotency-Key` khai ở 27/106 thao tác ghi.
- Nhãn "1.0.0" (README, COMPATIBILITY, OpenAPI `info.version`, package.json, CHANGELOG `[1.0.0] - 2026-12-12`) trong khi chưa có tag; mọi thay đổi sau đó nằm trong `[Unreleased]` và break được chấp nhận "vì chưa release" → nhãn 1.0.0 gây hiểu lầm, dù đã được ghi nhận có chủ đích.

## 3. Điểm mạnh

- Allowlist public có test và thông điệp lỗi dẫn đường: `apisurface_test.go` "move it under go/internal/ or ... add it here, to docs/guides/public-api.md and docs/DECISIONS.md"; test thứ hai chặn `examples/ cmd/ tools/` import `go/internal/` — mã ngoài viết như downstream.
- Hello-world thật sự nhỏ: `examples/hello/hello.go` ~30 dòng, `module.Base` nhúng cho các hook mặc định, `Require("greeting:read")` bắt buộc khai quyền (route thiếu guard làm `Build` lỗi), kèm test 3 dòng bằng `testkit.New(t, testkit.Allow(...))`.
- `module.Module` + `Base` là mẫu mở rộng không sửa core đúng nghĩa: `Permissions/Migrations/Routes/Jobs/Events/AuditActions/Settings/Extensions` (`go/module/module.go:11-35`); `Extensions` cho search/export/import/PD provider.
- Facade `platform/errors`, `platform/httpx` dùng type alias → bề mặt hẹp nhưng `apierr.As/HasCode` vẫn khớp với lõi (`public-api.md` đoạn cuối).
- Deprecation có quy trình: Go (`// Deprecated:` trước ≥1 MINOR, ví dụ `go/platform/batch/batch.go:82`), HTTP (`x-deprecated-at`, `x-sunset` ≥6 tháng, Spectral `wk-deprecated-sunset`, header `Deprecation/Sunset/Link`, metric `webkit_deprecated_calls_total{operation,client}`) — theo dõi usage theo client đúng chuẩn platform.
- HTTP: `wk-problem` (mọi 4xx/5xx `application/problem+json` → `Problem` có `code`, `request_id`, `errors[]`), `wk-snake-case`, `wk-timestamp-suffix`, `wk-boolean-prefix`, `wk-enum-snake`, `wk-operation-id`, `wk-patch-merge`, `wk-if-match`, `wk-create-location`, `wk-changelog`; `info.x-changelog` hiển thị trong `/api/docs`. 429 khai `Retry-After` (`core.openapi.yaml:7913`).
- `contracts/core-api` (catalog + `compatibility.yaml` + `make core-api-compat`) là cơ chế chống breaking cho hợp đồng SQL của plugin, tương đương oasdiff — hiếm gặp, tốt.
- Chuẩn hoá thông điệp lỗi API tiếng Anh + code ổn định (phù hợp quyết định thiết kế đã ghi trong memory).

## 4. Findings

### [API-01] Không có kiểm tra tương thích chữ ký Go/TypeScript trong CI
- Severity: High
- Priority: P0 (trước release)
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/ci.yml`, `Makefile`, `go/internal/apisurface/apisurface_test.go`, `web/knip.json` · Component: CI / public API
- Evidence: grep `apidiff|gorelease|api-extractor` trên `.github/workflows`, `Makefile`, `web/package.json` → không có kết quả. CI chỉ có job `api-breaking` (oasdiff, `ci.yml:118`) và `core-api-compat`. `apisurface_test.go` chỉ so danh sách *thư mục gói* (`TestL_X8_PublicPackagesAreAllowListed`). `knip` tìm export không dùng, không phải snapshot API. `docs/RELEASING.md` không nhắc `gorelease`.
- Root cause: bề mặt Go/TS được bảo vệ ở mức "gói nào được công khai", không ở mức "identifier/chữ ký nào".
- Impact: cam kết `COMPATIBILITY.md` ("đổi chữ ký hoặc xoá định danh export ... cần MAJOR") và `public-api.md` ("chỉ thêm") hoàn toàn dựa vào kỷ luật review. Đổi tham số một hàm trong `go/module`, đổi tên một export trong `webkit-core`, hay đổi props bắt buộc sẽ lọt qua CI. Với `export *` (API-05) rủi ro tăng. Hiện chưa release nên chưa có hậu quả; sau tag 1.0.0 thì sẽ.
- Recommendation: (1) Go: thêm job PR chạy `golang.org/x/exp/cmd/apidiff` (hoặc `gorelease -base=<tag>` sau khi có tag; trước đó dùng `apidiff` so với `origin/<base>`) trên 20 gói public, fail khi có thay đổi không tương thích; cho phép bypass bằng nhãn PR + dòng trong DECISIONS. (2) TS: `@microsoft/api-extractor` hoặc snapshot `.d.ts` bề mặt (`dist/index.d.ts` đã có) commit vào repo và diff trong CI; tối thiểu một test liệt kê `Object.keys(await import('@hieunyit/webkit-core'))`.
- Alternative: nhẹ nhất là `go doc -all` ra file `api/go-surface.txt` + diff, và tương tự cho TS; kém tinh tế hơn apidiff nhưng 1 ngày công.
- Effort: M
- Breaking change: No
- Verification: PR thử đổi chữ ký `module.Write…` / xoá một export `webkit-core` → job fail; PR thêm export → pass.

### [API-02] Số lượng gói public trong tài liệu mâu thuẫn với code (20 vs 18 vs 16)
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `go/internal/apisurface/apisurface_test.go:16-37` (20 mục), `docs/guides/public-api.md:7` ("(18)"), `docs/COMPATIBILITY.md:88` ("16 gói"), `README.md:41` ("16 gói", danh sách thiếu `dataset`, `twophase`, `upload`, `moduletest`), `docs/guides/module-authoring.md:9` (danh sách 12 gói, thiếu `batch`, `dataset`, `upload`, `twophase`, `moduletest`)
- Evidence: allowlist đếm lại: api/coreapi, module, module/moduletest, 15 gói `platform/*` (batch, config, crud, dataset, db, errors, etag, httpx, idempotency, pagination, query, twophase, upload, validate = 14; cộng `testkit`, `testkit/contract`, `webkit`) = 20. Bảng `public-api.md` cũng liệt kê đúng 20 mục (nhóm testkit chung một dòng) nhưng tiêu đề ghi 18.
- Root cause: đã nêu ngay trong test ("update the list, docs/guides/public-api.md và DECISIONS.md together") nhưng chỉ list được test; số trong văn xuôi không được test.
- Impact: tài liệu hợp đồng không nhất quán là điểm đầu tiên người tích hợp/agent sẽ thấy; "16 gói" trong định nghĩa breaking change của COMPATIBILITY khiến 4 gói mới (`dataset`, `twophase`, `upload`, `moduletest`) có thể bị hiểu là ngoài cam kết.
- Recommendation: bỏ con số cứng trong văn xuôi hoặc sinh tự động từ allowlist; thêm test đọc bảng `public-api.md` và so với `public`. Sửa README, COMPATIBILITY, module-authoring cho khớp. Dùng chung một danh sách.
- Effort: XS
- Breaking change: No
- Verification: test mới so bảng trong docs với `public`; grep không còn số lệch.

### [API-03] Không phân tầng Stable/Experimental cho Go/TS; tính năng thử nghiệm không có dấu hiệu trong code
- Severity: Medium
- Priority: P1
- Confidence: Medium
- Status: Confirmed (không có nhãn); Likely (rủi ro)
- File: `go/module/*.go`, `CHANGELOG.md [Unreleased]` ("Capability thử nghiệm `human_tx`"), `api/core.openapi.yaml` x-changelog ("thử nghiệm CH05")
- Evidence: grep `experimental|thử nghiệm` trong `go/module/*.go` và `public-api.md`/`COMPATIBILITY.md` → không có. Toàn bộ `go/module` (storage, datasets, workspace, human_tx, integration, plugin manifest) chịu chung cam kết "chỉ thêm, không đổi chữ ký".
- Root cause: chỉ có hai trạng thái: public (cam kết) hoặc `internal`.
- Impact: bề mặt đang tăng nhanh (R1–R3, A4–A6, CH05 trong ~12 ngày); mọi thứ thêm vào đều trở thành cam kết vĩnh viễn trong 1.x. Không có lối thoát để thử API mới (như `human_tx`) mà không "đóng đinh" nó.
- Recommendation: định nghĩa tầng bằng quy ước tối thiểu: doc comment `// Experimental:` (analyzer/`webkit-plugin check` cảnh báo) + `@experimental` TSDoc, và mục "Experimental" trong `public-api.md` được loại khỏi cam kết; hoặc đặt API mới dưới `go/module/experimental` (gói con, cần thêm vào allowlist). Cost: 1 quy ước + 1 mục doc; không breaking.
- Alternative: giữ nguyên và chấp nhận mọi thứ là stable, nhưng khi đó cần review API kỹ hơn trước khi merge (API-01).
- Effort: S
- Breaking change: No
- Verification: danh sách Experimental trong docs khớp grep `Experimental:`; test đọc doc comment.

### [API-04] Bề mặt `go/module` rộng, trộn nhiều mối quan tâm; "chỉ thêm" không an toàn với người tự cài đặt interface
- Severity: Medium
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `go/module/` (capabilities, dataset, deps, directory, ext, http, integration, memo, module, openapi, plugin, router, services, storage, workspace, write: 3936 dòng), `docs/DECISIONS.md:116`
- Evidence: đếm grep top-level export (xấp xỉ, thiếu const/var block): `go/module` 174 + 36 method; `go/api/coreapi` 534 + 170 (sinh); `platform/pagination` 38; `platform/errors` 30; `testkit` 26. DECISIONS:116 — "`module.Router` thêm phương thức `Batch`: phá vỡ cho ai tự cài đặt `module.Router`". Dòng `public-api.md` cho `go/module` liệt kê >60 định danh trong một ô.
- Root cause: `go/module` vừa là hợp đồng module (Module/Router/Deps), vừa là hợp đồng plugin (Manifest/Capabilities), vừa là kiểu dữ liệu dataset/storage.
- Impact: người mới khó phân biệt "cần để viết module" với "nội bộ plugin host"; thêm method vào interface (`Router`, `Deps.*`) là breaking với fake do người dùng tự viết (đã xảy ra một lần). Đây là rủi ro thực nếu có downstream tự cài `module.Router`/`Storage`.
- Recommendation: (a) tài liệu hóa quy tắc "interface do framework triển khai — người dùng không tự cài; chỉ `moduletest` cài" và coi thêm method là không breaking (ghi vào COMPATIBILITY); hoặc (b) tách interface mở rộng bằng optional interface (cách `ScopeBatchGetter` đã làm) thay vì thêm method. Chưa khuyến nghị tách gói `go/module`: chi phí migration import cao, lợi ích chủ yếu về discoverability — có thể giải quyết bằng `doc.go` + nhóm tài liệu.
- Effort: S (docs) / L (tách gói)
- Breaking change: No (docs) / Yes (tách gói)
- Verification: COMPATIBILITY có mục "interface do framework cài"; thêm `doc.go` với bản đồ nhóm.

### [API-05] Barrel `export *` làm mọi export file con thành public API npm
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `web/packages/webkit-core/src/index.ts` (21/22 dòng `export *`), `webkit-ui/src/index.ts` (26/26), `webkit-app/src/index.ts` (11/11), `webkit-testkit/src/index.tsx`
- Evidence: `export * from './api/client'; export * from './auth/AuthContext'; ...` (core); `export * from './components/DataTable'` ... (ui). `COMPATIBILITY.md` cuối: "chỉ những gì export từ entry của mỗi gói ... là public".
- Root cause: tiện cho tác giả; không có danh sách tường minh.
- Impact: thêm/đổi tên hàm helper trong bất kỳ file con nào → thay đổi public API ngầm; không thể đánh dấu `@internal`; type-inference tốt nhưng bề mặt không kiểm soát được (không đếm được bằng đọc barrel). Gộp với API-01: không có gate.
- Recommendation: đổi sang `export { a, b } from ...` cho các file ổn định, hoặc giữ `export *` nhưng thêm snapshot bề mặt (API-01) và `/** @internal */` + `stripInternal` ở `tsconfig`. Nếu dùng api-extractor có thể áp dụng release tags `@public/@beta/@internal` (đồng thời giải API-03).
- Effort: M
- Breaking change: No (snapshot) / có thể Yes nếu thu hẹp export
- Verification: `api-extractor run` sạch; thêm export mới mà không cập nhật report → CI fail.

### [API-06] Nhãn "1.0.0 đã phát hành" trong khi chưa tag; breaking `[Unreleased]` chỉ có ghi chú tự do
- Severity: Medium
- Priority: P0
- Confidence: High
- Status: Confirmed
- File: `README.md` ("Phiên bản hiện tại: 1.0.0"), `docs/COMPATIBILITY.md:1` ("webkit 1.0.0"), `api/core.openapi.yaml:3` (`version: 1.0.0`, `x-changelog` nhiều ngày đều dưới `1.0.0`), `CHANGELOG.md:136` (`### Phá vỡ` trong `[Unreleased]`, dòng 136–166), `docs/DECISIONS.md:533`
- Evidence: `CHANGELOG.md` `[1.0.0] - 2026-12-12` tồn tại nhưng không có tag; `[Unreleased]` có mục "Phá vỡ" gồm Redis bắt buộc, `Deps.HTTP` đổi kiểu (T4), batch API đổi (`ids`/`filter` → 428), đổi scope npm, manifest/migration plugin bị từ chối (P7), `core_api.audit_append` đổi chữ ký. DECISIONS:533 chấp nhận "vì `Deps.HTTP` chưa có trong bản phát hành nào"; COMPATIBILITY ghi "Repo chưa có tag phát hành".
- Root cause: dự án đóng nhãn 1.0.0 từ 2026-12-12 rồi tiếp tục thay đổi lớn. Đây là **quyết định có chủ đích đã ghi nhận** (private, chưa publish), không phải lỗi; vấn đề là nhãn và changelog sẽ gây nhầm cho người đọc ngoài.
- Impact: với người tích hợp, "1.0.0" ngầm hứa SemVer; thực tế ngày 12→23/12 đã có ≥9 mục "Phá vỡ". `info.x-changelog` của OpenAPI (hợp đồng đi kèm client) ghi nhiều mục theo ngày nhưng cùng `1.0.0` → client không phân biệt được snapshot nào. Khi tag lần đầu, `oasdiff` base và `TestR10_UpgradeFromFirstRelease` (đang cắt theo tên migration) cần chuyển sang tag thật.
- Recommendation: trước tag đầu tiên: (1) quyết định rõ "v1.0.0 = commit nào", đóng `[Unreleased]` thành 1.0.0 mới thay bản 2026-12-12 hoặc đổi nhãn bản cũ thành `0.x/rc`; (2) thêm vào COMPATIBILITY một dòng "Trước tag đầu tiên, cam kết chưa có hiệu lực" nếu giữ nhãn; (3) tạo tag baseline để API-01 (gorelease) có điểm so sánh. Không cần đổi gì nếu repo vẫn private và không có consumer.
- Alternative: dùng `1.0.0-rc.N`/`0.x` cho tới khi có consumer ngoài.
- Effort: XS
- Breaking change: No
- Verification: một nguồn duy nhất về version; `git tag` có baseline; x-changelog mỗi mục gắn version riêng.

### [API-07] `module-authoring.md` là tài liệu tích luỹ khó làm điểm vào cho người mới; ví dụ đầu tiên và tài liệu không cùng đường đi
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Confirmed
- File: `docs/guides/module-authoring.md` (592 dòng; dòng 5 "Các agent khác (L2, L3) thêm mục của mình bên dưới"), `plugins/AGENTS.md`, `examples/hello/hello.go`
- Evidence: tiêu đề mục mang mã nội bộ ("(X8)", "(L1)"); mục đầu là "Bề mặt API được phép import" thay vì "viết module đầu tiên". AGENTS.md hướng dẫn *plugin mới luôn bắt đầu bằng `webkit-plugin new <id> --crud`*, trong khi `module-authoring.md` và `hello` dạy `app.Use(module)`; hello dùng `json.NewEncoder` thủ công thay vì `httpx.JSON` (mà `inventory` và public-api.md dùng).
- Root cause: tài liệu lớn lên theo wave, không có bước biên tập; hai đường (module vs plugin) cùng tồn tại.
- Impact: first-time developer thấy 2 đường, 2 phong cách (hello: `encoding/json`; inventory: `httpx` + `apierr` + `pagination` + sqlc + migration + capabilities, ~206 dòng `module.go` chỉ phần lõi và nhiều file), không có bậc thang trung gian. `plugin.yaml` + `manifest.go` + `openapi.go` + sync là nhiều thứ phải học trước khi chạy.
- Recommendation: thêm "Hello → CRUD đầu tiên (30 dòng) → inventory" theo thứ tự; sửa hello dùng `httpx.JSON` để dạy đúng API public; mở đầu `module-authoring.md` bằng quyết định "module hay plugin?"; đổi tiêu đề mục bỏ mã wave. Không đề xuất đổi code.
- Effort: S
- Breaking change: No
- Verification: người mới (hoặc agent) tạo module CRUD đầu tiên chỉ bằng 1 trang; link check.

### [API-08] Hợp đồng HTTP chưa mô tả đủ header vận hành: `RateLimit*`, `Idempotency-Key` không đồng đều
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `api/core.openapi.yaml:7913` (`RateLimited`), `:7773` (param `IdempotencyKey`), `go/internal/platform/ratelimit/ratelimit.go:350-355`
- Evidence: server phát `RateLimit-Policy` và `RateLimit` (`WriteHeaders`), nhưng grep `RateLimit` trong OpenAPI chỉ thấy `$ref RateLimited`, không có header definition ngoài `Retry-After`. `parameters/IdempotencyKey` được tham chiếu 27 lần trên 106 thao tác ghi (POST/PUT/PATCH/DELETE).
- Root cause: header khai báo thủ công theo từng response; không có luật Spectral buộc.
- Impact: SDK sinh từ spec không đọc được `RateLimit` để backoff chủ động; khách không biết thao tác ghi nào hỗ trợ replay. (Có thể do middleware idempotency áp toàn cục — `inventory` ghi "Idempotency-Key (global middleware)" — khi đó spec nên nói vậy ở một chỗ.) Mức độ thấp vì client chính là web UI nội bộ.
- Recommendation: khai `components/headers/RateLimit`, `RateLimit-Policy` và thêm vào response 2xx/429 (hoặc ghi trong `info.description`); thêm luật Spectral `wk-idempotency-key` hoặc ghi rõ "áp dụng toàn cục cho POST" để khỏi hiểu nhầm; rate limit và idempotency là thay đổi additive nên safe cho oasdiff.
- Effort: S
- Breaking change: No
- Verification: Spectral lint + Schemathesis kiểm header.

### [API-09] `Problem.additionalProperties: true` và cờ trường theo loại lỗi: hợp đồng lỗi mở, khó tạo type chặt trong SDK
- Severity: Low
- Priority: P3
- Confidence: Medium
- Status: Likely
- File: `api/core.openapi.yaml:8090-8130`
- Evidence: `Problem` có `required: [type, title, status, code, request_id]`, `additionalProperties: true`, và các trường tuỳ loại (`required_permission`, `required_role`, `conflicting_id`, `plugin`, `state`, `missing`, `is_maintenance` ...) dồn chung một schema.
- Root cause: một schema cho mọi loại lỗi.
- Impact: tiện (RFC 9457 cho phép extension members), nhưng typed SDK không biết trường nào đi với `code` nào; `code` là `type: string` không enum nên không có type narrowing ở TS. Thiết kế hợp lý cho 1.x; chỉ ảnh hưởng ergonomic.
- Recommendation: đưa danh sách `code` ổn định vào `x-error-codes` hoặc `enum` mở (documented "tolerate unknown") và liệt kê trường mở rộng theo `code`; có thể dùng `discriminator` ở bản 2. Không bắt buộc.
- Effort: M
- Breaking change: No (nếu chỉ thêm tài liệu)
- Verification: `webkit-core` sinh union theo `code`.

### [API-10] Trùng thuật ngữ/alias sót lại trong API chưa release (`CodePreconditionFailed` deprecated)
- Severity: Info
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `go/platform/batch/batch.go:80-83`
- Evidence: `const CodePreconditionFailed = CodeETagMismatch` với `// Deprecated: use CodeETagMismatch ... (DECISIONS O1)`; không có tham chiếu nào khác trong repo (`grep CodePreconditionFailed` chỉ ra chính file này).
- Root cause: giữ alias cho tương thích dù chưa release.
- Impact: nhiễu nhỏ trong bề mặt; đồng thời là ví dụ tốt của quy trình deprecate. Không phải lỗi.
- Recommendation: xoá trước tag đầu tiên (miễn phí về breaking vì chưa release) hoặc giữ làm minh hoạ quy trình. Ghi nhận như lựa chọn.
- Effort: XS
- Breaking change: Yes (trong 1.x), No nếu làm trước tag
- Verification: build sạch.

## 5. Điểm đề xuất: 7/10

- Đạt: public/internal boundary mạnh và được test cưỡng chế; facade errors/httpx gọn; hello rất nhỏ và test dễ; mô hình Module/Base/Extensions mở rộng không sửa core; HTTP contract lint chặt, RFC 9457 nhất quán, deprecation có sunset và đo usage theo client; `core-api-compat` cho SQL contract; quy ước doc rõ về ổn định.
- Trừ: không có gate chữ ký Go/TS (API-01) — khoảng cách giữa cam kết viết và cam kết được cưỡng chế; tài liệu lệch số gói (API-02); không có tầng experimental (API-03); `export *` (API-05); nhãn 1.0.0 trước khi tag (API-06); tài liệu vào cửa tích luỹ (API-07).
- Confidence: Medium (đếm identifier bằng grep xấp xỉ; không chạy Spectral/oasdiff/tsc).
- Điều kiện nâng điểm lên 8–9: thêm apidiff/gorelease + snapshot TS trong CI, hợp nhất số gói bằng test, tag baseline và đóng `[Unreleased]`, đánh dấu experimental cho API mới.

## 6. Chưa xác minh được

- Số identifier export chính xác (Go: cần `go doc`/`go list` qua Docker; TS: cần `tsc`/api-extractor) — chỉ có số xấp xỉ ở API-04.
- Mức đồng đều của 12 luật Spectral trên toàn spec (không chạy lint); `oasdiff` chạy thật hay không trên PR chưa kiểm (chỉ đọc workflow).
- Việc `Idempotency-Key` có áp toàn cục cho mọi POST hay chỉ 27 thao tác (đọc middleware chưa làm).
- Trải nghiệm thật của người mới từ `create-webkit-app` đến route đầu tiên (không chạy scaffolder).
- `contracts/core-api` có `compatibility.yaml` nhưng chưa xác nhận CI job `core-api-compat` thực thi với base ref đúng.
