# 09 — Đánh giá tài liệu và Developer Experience (Documentation)

Agent: 09-docs (Technical Writer). Tiền tố finding: `DOC`. Chế độ: chỉ đọc, không build, không test.

## 1. Phạm vi & phương pháp

- **Đã đọc**: `git show HEAD:README.md` (229 dòng, bản đúng để đánh giá); `docs/ARCHITECTURE.md`, `docs/guides/public-api.md`, `docs/guides/module-authoring.md` (mục lục), `docs/guides/plugins.md` (mục lục), `docs/DECISIONS.md` (tiêu đề), `docs/COMPATIBILITY.md` (đầu), `docs/RELEASING.md` (đầu), `CHANGELOG.md` (mục Unreleased), `webkit.yaml`, `go/platform/config/config.go` (struct và comment), `go/webkit/cli.go`, `cmd/server/main.go`, `Makefile`, `web/package.json`, `docker-compose.yml`, `.github/workflows/ci.yml`, `tools/create-webkit-app/index.mjs` (flag và template README).
- **Đã kiểm bằng grep/ls/find**: mọi link tương đối trong README, make target, npm script, biến môi trường, CLI subcommand, symbol Go được nêu trong tài liệu, `// Package` comment của gói public, sự hiện diện của CONTRIBUTING/LICENSE/SECURITY, ngôn ngữ của tài liệu và comment.
- **Không làm**: không chạy `make`, `npm`, `go`, không khởi động server, không chạy tutorial từ đầu. Mọi nhận định về "thời gian đến thành công đầu tiên" là giả thuyết.
- **Giới hạn**: không đọc toàn bộ `docs/spec.md`/`spec.txt` (2.300 dòng mỗi file) và không đọc hết `docs/guides/plugins.md`; chỉ kiểm cấu trúc và một số điểm cụ thể.
- **Bối cảnh**: repo private, chưa tag/release; plugin đang tạm dừng từ 2026-12-14; API message tiếng Anh theo thiết kế.

## 2. Tóm tắt

- README (HEAD) có cấu trúc tốt theo đúng thứ tự người đọc cần: mô tả, bảng tính năng, kiến trúc, bắt đầu nhanh theo 5 bước, viết module, tài liệu liên kết. Toàn bộ 14 link tương đối đều tồn tại.
- Độ chính xác với code cao: mọi make target, npm script, biến môi trường, CLI subcommand, phiên bản (Go 1.26, Postgres 16, Redis 7.2, Mailpit v1.21, Node >= 20, CI dùng Node 24) đều khớp code/CI. Các symbol Go mà `public-api.md` và `module-authoring.md` nêu đều tồn tại trong code.
- Mọi gói public (19 package Go) đều có `// Package` comment.
- Thiếu hẳn các tài liệu chuẩn của open-source: `CONTRIBUTING.md`, `LICENSE`, `SECURITY.md`, `CODE_OF_CONDUCT.md`. Không có tài liệu tham chiếu cấu hình tập trung (config reference); khóa cấu hình rải rác ở 10+ file.
- Không có migration/upgrade guide riêng, dù `CHANGELOG.md` mục `[Unreleased]` có mục "Phá vỡ" (breaking) sau 1.0.0.
- Tài liệu người dùng viết hoàn toàn bằng tiếng Việt, trong khi comment trong Go chủ yếu bằng tiếng Anh. Tài liệu dùng nhiều mã nội bộ (L1, X8, R3, AUTH-15, IAM-08...) mà không có glossary.
- Có một lỗi nhất quán nội bộ đã xác nhận: `public-api.md` ghi 18 gói public, README ghi 16 gói và thiếu 3 gói (`dataset`, `upload`, `twophase`).
- Working tree README (chưa commit) là một bản README của repo khác ("Webkit Plugins", CronHub). Không được dùng bản này thay HEAD.
- Cây `docs/` lẫn tài liệu nội bộ quy mô lớn (`docs/progress` 91 file, `docs/review-ext` 26 file, `COMPLIANCE-v1..v4`), không có trang index cho `docs/`.

## 3. Điểm mạnh (có bằng chứng)

1. **README đúng và có thể làm theo**: `git show HEAD:README.md` có các lệnh cụ thể, đúng cú pháp với Makefile. Ví dụ `make db` chạy `docker compose up -d db` (Makefile:13; docker-compose.yml:28 có service `db`).
2. **Link nội bộ sạch**: 14/14 link tương đối trong README tồn tại (CHANGELOG.md, docs/ARCHITECTURE.md, docs/COMPATIBILITY.md, docs/COMPLIANCE.md, docs/CONVENTIONS.md, docs/DECISIONS.md, docs/guides/{bulk-actions,module-authoring,plugins,public-api}.md, docs/PERF.md, docs/RELEASING.md, docs/runbook.md, docs/SECURITY-REVIEW.md).
3. **Ma trận tương thích có nguồn**: `docs/COMPATIBILITY.md` ghi rõ cột "Nguồn" (go.mod, Makefile, docker-compose.yml, CI) cho từng phiên bản. Đây là thực hành tốt, hiếm thấy ở dự án cỡ này.
4. **Tài liệu API được sinh/phục vụ từ spec**: `/api/docs` được đăng ký trong `go/internal/coreserver/server.gen.go:16909`; OpenAPI có `api/core.openapi.yaml`, Spectral lint chạy trong CI (`.github/workflows/ci.yml:77-79`).
5. **Hợp đồng public API được ghi rõ**: `docs/guides/public-api.md` có phần "không thêm gói public" và giải thích facade `errors`/`httpx` (cùng kiểu với `go/internal`). Đây là tài liệu thiết kế có giá trị.
6. **Ví dụ chạy được có trong repo**: `examples/hello` (có `cmd/hello/main.go`, `hello_test.go`) và `plugins/inventory` là code thật, không phải snippet tách rời.
7. **Ghi nhận quyết định**: `docs/DECISIONS.md` có 38 mục theo ngày, ghi cả quyết định hoãn (ví dụ `object_lock` hoãn 2026-12-11) và trade-off có chủ đích (Helm giữ `tamper_evidence: none`, 2026-12-12). Theo quy tắc 7 của brief, đây là thiết kế có chủ đích, không phải lỗi.
8. **Tài liệu bảo mật vận hành**: `docs/runbook.md` (341 dòng), `docs/drills.md`, `docs/SECURITY-REVIEW.md` tồn tại.

## 4. Findings

Tổng: **Critical 0 · High 2 · Medium 9 · Low 5** (16 finding). Sắp xếp theo mức độ nghiêm trọng.

### [DOC-01] Thiếu CONTRIBUTING, LICENSE, SECURITY và CODE_OF_CONDUCT ở gốc repo

- Severity: High
- Priority: P1 (bắt buộc trước khi mở public; P0 nếu có kế hoạch open-source trong 1.0)
- Confidence: High
- Status: Confirmed
- File: gốc repo · Lines: N/A · Component: Repo governance
- Evidence: `ls CONTRIBUTING* LICENSE* SECURITY* CODE_OF_CONDUCT*` trả về "No such file or directory". `ls -la .github/` chỉ có `CODEOWNERS`, `dependabot.yml`, `workflows/`. README không có mục License, không có liên kết đến chính sách bảo mật; chỉ có `docs/SECURITY-REVIEW.md` (nội bộ).
- Root cause: Repo đang ở chế độ private/nội bộ; các file chuẩn chưa được viết.
- Impact: Không có cách chuẩn để người đóng góp biết quy trình PR, không có kênh báo lỗ hổng (`SECURITY.md`), không rõ giấy phép (không có `LICENSE` thì mặc định là "all rights reserved", bên ngoài không được dùng). Không đạt yêu cầu tối thiểu của open-source readiness.
- Recommendation: Thêm `LICENSE` (chủ dự án chọn loại giấy phép), `CONTRIBUTING.md` (cách chạy `make build/test/lint`, quy ước commit, yêu cầu viết doc cùng PR theo quality gate), `SECURITY.md` (kênh báo cáo riêng tư, thời gian phản hồi), `CODE_OF_CONDUCT.md`. Thêm mục "License" và "Contributing" vào README.
- Alternative: Nếu giữ private lâu dài, chỉ cần `CONTRIBUTING.md` và `SECURITY.md`; `LICENSE` vẫn cần để người dùng nội bộ biết điều khoản.
- Effort: S
- Breaking change: No
- Verification: `ls` các file trên ở gốc repo; `grep -n "License\|Contributing" README.md` có liên kết tới file tồn tại.

### [DOC-02] Không có tài liệu tham chiếu cấu hình (configuration reference) tập trung

- Severity: High
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `webkit.yaml`, `go/platform/config/config.go` · Lines: config.go:38-111 (struct Config, có comment "secret: env only"), webkit.yaml:1-50 · Component: Documentation / Configuration
- Evidence: `Config` có hơn 100 trường (ví dụ `DB.MaxConns` config.go:71, `Audit.TamperEvidence` config.go:111, `App.DeployEnv` config.go:221). Không có file `docs/guides/configuration.md` hay tương đương trong `docs/guides/` (15 file, không có file cấu hình). Khóa cấu hình được nhắc rải rác: `db.max_conns` (9 lần), `audit.forward` (18 lần), `sso.break_glass` (12 lần), `limits.*`, `storage.*` ở `docs/spec.md`, `docs/DECISIONS.md`, `docs/guides/*`, `docs/runbook.md`. `webkit.yaml` tự chú thích "Spec 8.1 keys with their defaults", nhưng 8.1 là mục của `spec.txt`, không phải tài liệu người dùng.
- Root cause: Tài liệu cấu hình được viết theo đặc tả nội bộ (spec) và theo từng ADR/feature, chưa có một tham chiếu được duy trì.
- Impact: Người vận hành không có bảng "khóa / kiểu / mặc định / môi trường / bắt buộc hay không / ghi chú bảo mật". Khi thêm khóa mới, không có chỗ chuẩn để cập nhật. Với các khóa bí mật (`WEBKIT_DB_URL`, `WEBKIT_KEYS_*`, `WEBKIT_SMTP_URL`), quy tắc "chỉ qua env" chỉ được ghi trong comment của code.
- Recommendation: Tạo `docs/guides/configuration.md` gồm bảng theo section (app, http, features, policies, audit, privacy, limits, storage, migrate, db, redis, smtp, keys, sso). Mỗi khóa ghi mặc định lấy từ `defaults.go`/`config.go`. Thêm một bước CI sinh bảng từ struct (hoặc kiểm tra thủ công trong review) để tránh lệch.
- Alternative: Tạo bảng bằng script từ struct tag/comment trong `config.go` (cần thêm tag mô tả, không đổi hành vi).
- Effort: M
- Breaking change: No
- Verification: Mỗi khóa trong `webkit.yaml` và mỗi biến `WEBKIT_*` trong `README` có một dòng trong bảng; so sánh bằng `grep -o` với `config.go`.

### [DOC-03] Thiếu migration/upgrade guide cho các thay đổi phá vỡ trong [Unreleased]

- Severity: Medium
- Priority: P0 (theo quality gate: "mọi breaking change có migration guide trước release")
- Confidence: High
- Status: Confirmed
- File: `CHANGELOG.md` · Lines: 8-18 (mục "### Phá vỡ") · Component: Upgrade documentation
- Evidence: `CHANGELOG.md:10-12`: "Redis là thành phần bắt buộc: `serve` không khởi động khi thiếu `WEBKIT_REDIS_URL` ... Trước khi nâng cấp: thêm khoá này vào Secret của app và sửa `networkPolicy.egress.redis`." Mục "Phá vỡ" có ít nhất 3 thay đổi (Redis bắt buộc, `Deps.HTTP.StdClient()`, quy tắc plugin `isolated`). Không có file `docs/guides/upgrade*.md` hay `MIGRATING.md`; `grep -il "migration\|upgrade" docs/guides/*.md` không ra file hướng dẫn nâng cấp.
- Root cause: Thông tin nâng cấp nằm trong CHANGELOG dưới dạng ghi chú ngắn, không có các bước theo thứ tự.
- Impact: Người nâng từ 1.0.0 lên bản kế tiếp phải tự suy ra thứ tự thao tác (Secret, NetworkPolicy, role DB, `webkit-plugin sync`). Rủi ro: server không khởi động sau khi nâng cấp.
- Recommendation: Tạo `docs/guides/upgrading.md` (hoặc `docs/UPGRADING.md`): mục theo từng phiên bản, mỗi thay đổi phá vỡ gồm "trước", "sau", "kiểm tra", "lỗi khi bỏ sót" (ví dụ: lỗi `serve` khi thiếu `WEBKIT_REDIS_URL`).
- Effort: S
- Breaking change: No
- Verification: Mỗi mục "Phá vỡ" trong CHANGELOG có liên kết tới mục tương ứng trong upgrading guide.

### [DOC-04] Working-tree README là nội dung của repo khác, không được đưa vào

- Severity: Medium
- Priority: P0
- Confidence: High
- Status: Confirmed
- File: `/home/sysadmin/webkit/README.md` (working tree, chưa commit) · Lines: 1-12 · Component: Repo hygiene
- Evidence: `git diff --stat README.md`: 38 dòng thêm, 209 dòng xóa. Nội dung working tree bắt đầu bằng "# Webkit Plugins" và "This repository hosts first-party Webkit plugins ... `plugins/cronhub`". `ls plugins/cronhub` báo không tồn tại. HEAD README (`git show HEAD:README.md`) là bản "# webkit" đúng với repo.
- Root cause: Không rõ; được ghi đè bên ngoài quy trình. Đây không phải lỗi tài liệu trong HEAD.
- Impact: Nếu commit working tree, README của repo sẽ mô tả sai sản phẩm và liên kết tới thư mục không có trong repo.
- Recommendation: Chủ dự án xác nhận và khôi phục README từ HEAD (hoặc giữ thay đổi có chủ đích qua PR riêng). Agent này không sửa file.
- Effort: XS
- Breaking change: No
- Verification: `git diff README.md` rỗng sau khi xử lý; `ls plugins/cronhub` cho thấy liên kết trong bản working tree có tồn tại hay không (không kiểm tra thêm ở đây).

### [DOC-05] Số lượng và danh sách gói public Go không khớp giữa README và public-api.md

- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `README.md` (HEAD) và `docs/guides/public-api.md` · Lines: README "Bề mặt API public có 16 gói"; public-api.md:7 "Danh sách gói public (18)" · Component: API documentation
- Evidence: README liệt kê: `go/webkit`, `go/module`, `go/platform/{batch,config,db,errors,httpx,validate,crud,etag,query,pagination,idempotency}`, `go/testkit`, `go/testkit/contract`, `go/api/coreapi` (16). `public-api.md` có thêm `go/platform/dataset` (dòng 22-ish), `go/platform/upload` và `go/platform/twophase` (xác nhận bằng grep). Ba gói này có `// Package` comment (`go/platform/dataset/dataset.go`, `upload/upload.go`, `twophase/twophase.go`), nên đã là public.
- Root cause: Các gói R2/R3 được thêm sau khi README được viết; README không được cập nhật cùng commit.
- Impact: Người đọc README tin rằng `dataset`, `upload`, `twophase` là nội bộ, hoặc không biết tới chúng. Vi phạm nguyên tắc "docs ship cùng feature".
- Recommendation: Cập nhật số đếm và danh sách trong README về 19 package (hoặc 18 dòng bảng, ghi rõ quy ước đếm) và đồng bộ cả hai file. Thêm kiểm tra tự động: so sánh danh sách `go/platform/*` có `// Package` với bảng public-api.md.
- Effort: XS
- Breaking change: No
- Verification: `ls -d go/platform/*/ | wc -l` khớp danh sách; `grep -c "Package" ` trên các gói public khớp số lượng trong doc.

### [DOC-06] Mã nội bộ (review/ticket) xuất hiện trong tài liệu người dùng và comment cấu hình

- Severity: Medium
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `webkit.yaml`, `docs/guides/module-authoring.md`, `docs/guides/plugins.md`, `go/platform/config/config.go` · Lines: webkit.yaml:12-19 (ví dụ `# IAM-08`, `# AUTH-15`, `# SRCH-02`, `# CSV-01`, `# NTF-03`, `# AUTH-17`); module-authoring.md (tiêu đề như "L1", "L4", "M1", "R3", "X8", "J1") · Component: Documentation language and naming
- Evidence: Regex `[A-Z]{2,5}-[0-9]{2}` và các tiêu đề "(L1)", "(X8)", "(R3)" xuất hiện ở ít nhất 27 mã khác nhau trong `webkit.yaml`, `config.go`, `docs/guides/*.md`. Ví dụ `module-authoring.md:16`: "## Danh sách có phân trang: `Deps.Pages` và `pagination.ServeList` (L1)".
- Root cause: Mã là ID trong quá trình review nội bộ (các file `docs/review-ext/*`, `docs/progress/*`) và được copy sang tài liệu công khai.
- Impact: Người mới không biết "L1", "X8" hay "AUTH-15" nghĩa là gì; mã sẽ lỗi thời khi review mới được đóng. Làm tăng chi phí đọc tài liệu và làm giảm tính độc lập của tài liệu (vi phạm nguyên tắc "no assumption of context").
- Recommendation: Giữ mã trong `docs/progress` và `review-ext` làm lịch sử. Trong tài liệu người dùng và comment cấu hình, thay bằng mô tả chức năng (ví dụ "# /me/api-tokens" thay cho "AUTH-15"). Có thể giữ mã trong ngoặc như liên kết tới `DECISIONS.md` nếu cần truy vết.
- Alternative: Thêm `docs/glossary.md` ánh xạ mã -> chức năng cho người cũ trong nhóm.
- Effort: S
- Breaking change: No
- Verification: `grep -rhoE '\b[A-Z]{2,5}-[0-9]{2}\b' webkit.yaml docs/guides` cho kết quả rỗng hoặc chỉ còn trong glossary.

### [DOC-07] Ngôn ngữ: tài liệu tiếng Việt, comment code tiếng Anh, không có chính sách rõ ràng

- Severity: Medium
- Priority: P2 (P1 nếu open-source)
- Confidence: High
- Status: Confirmed (mức độ ngôn ngữ); Likely (ảnh hưởng đến số người đóng góp)
- File: `README.md`, `docs/*.md`, `docs/guides/*.md`, `go/**/*.go` · Lines: N/A · Component: Language policy
- Evidence: README, ARCHITECTURE.md, COMPATIBILITY.md, module-authoring.md, public-api.md, spec.md đều viết bằng tiếng Việt (ví dụ `docs/ARCHITECTURE.md:1`: "# webkit - kiến trúc nền (A0)"). Trong `go/webkit`, `go/module`, `go/platform`, `go/internal/core` (tổng cộng hơn 4.600 dòng comment), chỉ 11 dòng có dấu tiếng Việt; phần lớn comment là tiếng Anh (ví dụ `go/platform/config/config.go:1`: "Package config loads webkit.yaml + WEBKIT_<KEY> env overrides"). Yêu cầu của brief (báo cáo tiếng Việt) không áp dụng cho sản phẩm; đây là câu hỏi về đối tượng đọc.
- Root cause: Chủ dự án và đội làm việc bằng tiếng Việt; comment code theo quy ước Go/tiếng Anh.
- Impact: Với open-source, người đọc ngoài Việt Nam không đọc được hướng dẫn chính. Với đội nội bộ, không có vấn đề. Không có quy ước nào quyết định ngôn ngữ cho tài liệu mới (ví dụ `docs/CONVENTIONS.md` chưa đề cập; chưa kiểm tra toàn bộ).
- Recommendation: Quyết định rõ: (a) README + Getting Started + API/config reference bằng tiếng Anh, bản tiếng Việt là bản dịch; hoặc (b) giữ tiếng Việt, ghi rõ ở README "Language: Vietnamese". Ghi quy ước vào `docs/CONVENTIONS.md`. Đừng dịch lịch sử `docs/progress` và `review-ext`.
- Effort: M (nếu dịch) / XS (nếu chỉ ghi quy ước)
- Breaking change: No
- Verification: README có dòng ghi rõ ngôn ngữ; `docs/CONVENTIONS.md` có mục ngôn ngữ.

### [DOC-08] Thiếu hướng dẫn tutorial đi từ đầu đến thành công; module-authoring là tài liệu tham chiếu

- Severity: Medium
- Priority: P1
- Confidence: Medium
- Status: Confirmed (không có tutorial); Likely (ảnh hưởng đến time-to-first-success)
- File: `docs/guides/module-authoring.md` · Lines: 1-592 (mục lục 7-584, khoảng 30 mục `##`) · Component: Tutorial
- Evidence: Không có file tutorial trong `docs/guides/`. `module-authoring.md` có 30+ mục `##` như "Thao tác ghi bị handler từ chối được audit tự động (M1, AUD-02)" và "Phát hiện route trùng (L1)"; các mục này là tham chiếu theo tính năng, không theo trình tự. Mục "Worked example: inventory" (dòng 366) là ví dụ duy nhất theo luồng, và nó dựa vào `plugins/inventory`. `examples/hello` không có README, nên không có hướng dẫn chạy kèm theo.
- Root cause: Tài liệu được viết theo từng tính năng khi triển khai (một mục cho mỗi ID review), không theo kế hoạch học tập.
- Impact: Người mới phải đọc 592 dòng để tạo module đầu tiên; không có đường đi "15 phút" như yêu cầu chuẩn của tài liệu developer.
- Recommendation: Thêm `docs/tutorials/01-first-module.md`: dùng `examples/hello`, các bước: cài toolchain, chạy `docker compose up -d`, chạy `go run ./cmd/server migrate`, thêm module, chạy test, xem `/api/docs`. Mỗi bước có "bạn nên thấy" và "nếu lỗi". Đo time-to-first-success với một người chưa quen dự án (chưa thực hiện).
- Alternative: Dùng `tools/create-webkit-app` làm đường nhanh, tutorial chỉ mô tả bước sau khi sinh dự án.
- Effort: M
- Breaking change: No
- Verification: Người thứ hai làm theo tutorial từ máy sạch và đạt điểm kiểm tra cuối (không cần hỏi thêm).

### [DOC-09] Cây docs/ lẫn tài liệu nội bộ quy mô lớn và không có index

- Severity: Medium
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `docs/` · Lines: N/A · Component: Information architecture
- Evidence: `docs/progress` có 91 file; `docs/review-ext` có 26 file (`EXTERNAL-7-R3.md`, `K1.md`, `O1-codes.md`...); `docs/COMPLIANCE.md` và `COMPLIANCE-v1..v4.md`; `docs/plans` có 8 file; `docs/spec.md` và `docs/spec.txt` gần như trùng nhau (2.304 và 2.286 dòng). Không có `docs/README.md` hay `docs/index.md`. `docs/spec.md` không có tiêu đề Markdown (`grep '^#' docs/spec.md` rỗng), đầu file là tiêu đề trang đã export ("Bộ chuẩn khung web webkit", dòng byline có tên nhóm nội bộ).
- Root cause: Tài liệu được tạo theo quy trình review và đặc tả; không có phân loại Divio (tutorial/how-to/reference/explanation).
- Impact: Người đọc không biết đọc file nào trước; hai bản spec có thể lệch nhau; file nội bộ lẫn với tài liệu công khai, làm khó việc công bố.
- Recommendation: Tạo `docs/README.md` là index phân loại theo Divio. Chuyển `docs/progress`, `docs/review-ext`, `COMPLIANCE-v*` sang `docs/internal/` (hoặc `docs/archive/`). Chọn một trong `spec.md`/`spec.txt` làm nguồn chính, file còn lại là bản sinh hoặc xóa (chỉ khi chủ dự án đồng ý).
- Effort: S (index) / M (tái cấu trúc)
- Breaking change: No (nếu không đổi đường dẫn đã được liên kết trong code; kiểm tra trước)
- Verification: `grep -rn "docs/progress\|docs/review-ext" --include=*.md --include=*.go` trước khi di chuyển; index có liên kết đến mọi tài liệu công khai.

### [DOC-10] Thiếu tài liệu tham chiếu Go API được sinh tự động và không có bước build doc trong CI

- Severity: Medium
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `.github/workflows/ci.yml`, `Makefile` · Lines: ci.yml:29 (job Lint), ci.yml:67 (`npm run check:api`), ci.yml:77-79 (Spectral) · Component: API reference pipeline
- Evidence: CI có Spectral lint cho OpenAPI và `check:api` cho web. `grep -niE "markdown|mdlint|link|godoc|pkgsite|docs" .github/workflows/ci.yml` không có bước kiểm tra link hay build godoc. Không tìm thấy `mkdocs.yml`, `docusaurus.config.*` hay `typedoc` trong repo gốc (kiểm bằng `ls`). Tài liệu Go API chỉ có `// Package` comment và `public-api.md` viết tay.
- Root cause: Chưa có quyết định về nơi công bố tài liệu tham chiếu.
- Impact: Không có cảnh báo khi comment Go hoặc link trong doc bị lỗi; người dùng không có trang tham chiếu tìm kiếm được. Với OpenAPI thì đã có (`/api/docs`), đây là điểm mạnh.
- Recommendation: Thêm bước CI kiểm tra link markdown (ví dụ `lychee` hoặc script nội bộ dựa trên lệnh `grep` ở phần 5). Chọn `pkgsite`/`go doc` để sinh tham chiếu Go; không cần site riêng cho giai đoạn private.
- Alternative: Dùng Docusaurus như mẫu ở SKILL của agent, chỉ khi có nhu cầu công bố public.
- Effort: S
- Breaking change: No
- Verification: CI fail khi có link hỏng; `go doc ./go/platform/config` in ra nội dung.

### [DOC-11] README hướng dẫn Quick Start nhiều bước, nhiều điều kiện tiên quyết; chưa có đo lường

- Severity: Medium
- Priority: P2
- Confidence: Medium
- Status: Likely (giả thuyết, chưa đo)
- File: `README.md` (HEAD) · Lines: "## Bắt đầu nhanh" (khoảng dòng 60-115) · Component: Quick start
- Evidence: Phần "Bắt đầu nhanh" có 5 bước: hạ tầng (docker compose, 3 dịch vụ), build/test Go (Docker), chạy server (12 biến môi trường, `openssl rand`, 3 lệnh Go), web (`npm ci`, 4 lệnh), tạo dự án (9 cờ). Yêu cầu: Docker, Node ≥ 20, Go 1.26 hoặc image `golang:1.26`. Bước 3 yêu cầu Redis, SMTP (Mailpit) và 4 khóa mã hóa trước khi `serve` chạy được (`webkit.yaml` và `config.go` kiểm chứng Redis bắt buộc).
- Root cause: Cấu hình dev đầy đủ phản ánh mức bảo mật thực tế, không có profile "dev nhanh".
- Impact: Người mới phải làm đủ 4 nhóm lệnh trước khi thấy kết quả đầu tiên. Không có "kết quả nhìn thấy được" sớm (ví dụ trang đăng nhập) được ghi trong README; Quick Start chưa có bước "bạn nên thấy".
- Recommendation: Thêm `make dev-up` hoặc script một lệnh (cần thay đổi code, nằm ngoài phạm vi audit) hoặc ít nhất thêm khối "Kết quả mong đợi" sau bước 3 (ví dụ "/readyz trả 200", "trang đăng nhập tại :8080"). Đo time-to-first-success với 2-3 người mới.
- Alternative: Tách "Chạy demo nhanh" (chỉ `serve` với cấu hình mẫu) khỏi "Cấu hình đầy đủ".
- Effort: S (tài liệu) / M (script)
- Breaking change: No
- Verification: Người chưa biết dự án hoàn thành bước 3 trong thời gian được đo, không cần hỏi.

### [DOC-12] Thiếu tài liệu kiến trúc đầy đủ và sơ đồ; ARCHITECTURE.md quá ngắn

- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `docs/ARCHITECTURE.md` · Lines: 1-48 · Component: Architecture documentation
- Evidence: `docs/ARCHITECTURE.md` có 48 dòng, gồm bảng "Bản đồ gói" và các ghi chú Extensions (dòng 22 nêu `ext.go` mà không có đường dẫn đầy đủ; đường dẫn đúng là `go/module/ext.go`). README có sơ đồ ASCII tốt hơn; ARCHITECTURE.md không có sơ đồ luồng request, vòng đời khởi động (`New` -> `Use` -> `Run`) hay sơ đồ phụ thuộc giữa lõi và module. Các file được nhắc (`cli.go`, `defaults.go`, `serve.go`) có tồn tại trong `go/webkit`.
- Root cause: Kiến trúc chi tiết nằm trong `spec.md` (2.300 dòng), không được tóm tắt.
- Impact: Người muốn hiểu lifecycle (migrate, plugin, shutdown) phải đọc spec dài.
- Recommendation: Mở rộng ARCHITECTURE.md với 3 mục: vòng đời khởi động/tắt (`go/webkit/app.go`, `serve.go`), luồng một request (auth -> RBAC -> handler -> audit trong cùng tx), mô hình DB (schema per module, role DB). Dùng Mermaid vì nó đã được dùng trong audit này. Mỗi mục có liên kết tới file code.
- Effort: M
- Breaking change: No
- Verification: Mỗi sơ đồ có ít nhất một đường dẫn code tồn tại; `grep` các tên hàm trong sơ đồ tìm thấy trong code.

### [DOC-13] Comment cấu hình trong `cmd/server/main.go` lệch với CLI thực tế

- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `cmd/server/main.go` · Lines: 2-3 · Component: Code comments
- Evidence: Comment dòng 3 ghi "CLI: serve|migrate|create-admin|reset-mfa|anonymize-copy|routes". `go/webkit/cli.go:21` ghi `const commands = "serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|rotate-keys|routes"`. README (HEAD) liệt kê đủ 8 lệnh, khớp với `cli.go`.
- Root cause: Comment không được cập nhật khi thêm `partitions` và `rotate-keys`.
- Impact: Thấp; người đọc code có thể tưởng hai lệnh không tồn tại.
- Recommendation: Sửa comment thành danh sách đầy đủ hoặc tham chiếu `go/webkit/cli.go`.
- Effort: XS
- Breaking change: No
- Verification: `grep -n "CLI:" cmd/server/main.go` khớp `cli.go:21`.

### [DOC-14] Các lệnh `make admin`, `make dev-server`, `make dev-web`, `make env`, `make migrate` chỉ tồn tại trong dự án sinh ra

- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed (không có trong Makefile repo); Confirmed (có trong template)
- File: `README.md` (HEAD) dòng 118; `tools/create-webkit-app/index.mjs` · Lines: index.mjs:705-731 (target trong template) · Component: Makefile docs
- Evidence: `grep -nE '^(env|admin|dev-server|dev-web|migrate):' Makefile` không có kết quả. Template trong `tools/create-webkit-app/index.mjs` có các target này (dòng 705, 721, 724, 728, 731). README dòng 118 mô tả chúng đúng là "trong `README.md` của dự án sinh ra".
- Root cause: Không lỗi về nội dung; nhưng câu văn dễ hiểu nhầm khi người đọc chạy lệnh tại repo gốc.
- Impact: Người chạy `make dev-server` tại repo gốc sẽ thấy lỗi "No rule". Rủi ro thấp.
- Recommendation: Thêm chú thích "(chỉ trong dự án sinh ra bởi create-webkit-app)" ngay trong danh sách lệnh của README.
- Effort: XS
- Breaking change: No
- Verification: `make dev-server` tại repo gốc báo lỗi, dòng chú thích có mặt trong README.

Ghi chú: đây là kết luận từ đọc mã và không chạy `make`.

### [DOC-15] Thiếu README cho `examples/hello` và `tools/create-webkit-app`

- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `examples/hello/`, `tools/create-webkit-app/` · Lines: N/A · Component: Example docs
- Evidence: `find examples -iname 'readme*'` rỗng. `tools/create-webkit-app/` chỉ có `index.mjs`, `package.json`, `test.mjs`. README mô tả tool bằng 1 lệnh mẫu và 2 câu; không có liệt kê đầy đủ cờ (`--webkit-version`, `--help` xuất hiện trong code nhưng không trong README; xem index.mjs). `examples/hello/hello.go` có doc comment tốt, dòng 2 nói "see cmd/hello for a runnable main", tồn tại.
- Root cause: Thư mục ví dụ được thêm mà không kèm README.
- Impact: Người đọc không biết cách chạy `examples/hello` (`go run ./examples/hello/cmd/hello`?) mà không đọc code.
- Recommendation: Thêm `examples/hello/README.md` (5-10 dòng: mục đích, lệnh chạy, lệnh test, liên kết tới module-authoring). Thêm bảng cờ đầy đủ vào README phần "Tạo dự án mới" hoặc `tools/create-webkit-app/README.md`.
- Effort: XS
- Breaking change: No
- Verification: Lệnh trong README chạy được (kiểm bằng CI có sẵn `node --test tools/create-webkit-app/test.mjs`, không chạy trong audit này).

### [DOC-16] Các khóa mã hóa và định dạng bí mật trong README chưa được kiểm chứng đầy đủ

- Severity: Low
- Priority: P3
- Confidence: Medium
- Status: Unverified
- File: `README.md` (HEAD) · Lines: "Khoá có dạng `<phiên bản>:<base64 32 byte>`" · Component: Security configuration docs
- Evidence: README mô tả định dạng `1:<base64 32 byte>` và lệnh `openssl rand -base64 32` (đã xác nhận README có chuỗi `k() { echo "1:$(openssl rand -base64 32)"; }`). Code giải mã base64 tại `go/internal/core/auth/crypto.go:37` (`base64.StdEncoding.DecodeString`). Chưa đọc phần parse prefix phiên bản và kiểm độ dài 32 byte.
- Root cause: Chưa xác minh.
- Impact: Nếu định dạng sai, người dùng gặp lỗi khởi động khó hiểu.
- Recommendation: Đọc `go/internal/core/auth/crypto.go` quanh dòng 30-60 để xác nhận prefix và độ dài; thêm ví dụ lỗi khi sai định dạng vào runbook.
- Effort: XS
- Breaking change: No
- Verification: Chạy `go run ./cmd/server serve` với khóa sai (trong môi trường thử) và đối chiếu thông báo với tài liệu.

## 5. Bảng kiểm tính nhất quán tài liệu với code (≥ 12 mục)

| # | Mục được tài liệu | Vị trí tài liệu | Vị trí code | Trạng thái |
|---|---|---|---|---|
| 1 | `make build` = `go build ./... && go vet ./...` | README §2 | Makefile:5 | Khớp |
| 2 | `make test` = `go test ./...` | README §2 | Makefile:6 | Khớp |
| 3 | `make lint`, golangci v2.6.2 | README §2 | Makefile:7-9 (`GOLANGCI_VERSION ?= v2.6.2`) | Khớp |
| 4 | `make gen-api`, `make check-gen-api`, `make tidy` | README §2 | Makefile có các target này | Khớp |
| 5 | `make db` chạy Postgres | README §1 | Makefile:13 -> docker-compose.yml:28 (service `db`) | Khớp |
| 6 | `make plugin-sync` | README §3 (Viết module) | Makefile:34 | Khớp |
| 7 | `npm run gen:api`, `build:libs`, `storybook`, `storybook:build`, `verify`, `test:storybook-a11y` | README §4 | web/package.json scripts | Khớp |
| 8 | `npm run dev -w @hieunyit/webkit-demo` | README §4 | web/apps/demo (name `@hieunyit/webkit-demo`) | Khớp |
| 9 | Script `web/e2e/real/serve.mjs` | README §4 | web/e2e/real/serve.mjs (tồn tại) | Khớp |
| 10 | Biến `WEBKIT_KEYS_PAGE_TOKEN`, `_TOTP`, `_CSRF`, `_SSO_COOKIE` | README §3 | Có trong code (5-8 tham chiếu mỗi biến) | Khớp |
| 11 | Biến `WEBKIT_CONFIG`, `WEBKIT_WEB_DIR`, `WEBKIT_APP_BASE_URL` | README §3-4 | Có trong code (1-2 tham chiếu) | Khớp |
| 12 | CLI: `migrate`, `create-admin`, `serve`, `partitions`, `reset-mfa`, `anonymize-copy`, `rotate-keys`, `routes` | README §3 | go/webkit/cli.go:21 | Khớp (xem DOC-13 cho comment lệch) |
| 13 | Cờ `create-webkit-app`: `--module`, `--dir`, `--go-module`, `--base-url`, `--primary`, `--owner`, `--webkit-path` | README §5 | tools/create-webkit-app/index.mjs | Khớp |
| 14 | Symbol public: `webkit.New`, `UsePlugin`, `PluginFrontendSlots`, `module.Require/Public`, `module.Perm`, `module.Write`, `RequireIfMatch`, `ScopeFromBody`, `WithTimeout`, `Streaming`, `pagination.ServeList`, `batch.Handler`, `config.MustLoadConfig`, `testkit.NewWithDB`, `httpx.DecodeMergePatch`, `apierr.Validation` | public-api.md, module-authoring.md | go/webkit/app.go, plugins.go, plugin_frontend.go, defaults.go; go/module/router.go, write.go, ext.go; go/platform/*; go/testkit/testkit.go | Khớp |
| 15 | Số gói public Go | README §1 ("16") vs public-api.md ("18") | Có 19 gói có `// Package` | **Lệch** (DOC-05) |
| 16 | `/api/docs` phục vụ OpenAPI | README §1 | go/internal/coreserver/server.gen.go:16909 | Khớp |
| 17 | Khóa `audit.tamper_evidence: none | hash_chain` | webkit.yaml:28-30, config.go:111 | Cùng giá trị; `object_lock` đã bỏ (config.go:207, DECISIONS 2026-12-11) | Khớp |
| 18 | Phiên bản: Go 1.26, Postgres 16, Redis 7.2, Mailpit v1.21, Node >= 20 (CI 24) | README §Bắt đầu nhanh, COMPATIBILITY.md | go.mod (`go 1.26.0`), docker-compose.yml:29,42,53, package.json engines `>=20`, ci.yml:20-21 | Khớp |
| 19 | `docs/ARCHITECTURE.md` tham chiếu `cli.go`, `defaults.go`, `serve.go` | ARCHITECTURE.md | go/webkit/ | Khớp (`ext.go` nằm ở go/module/) |
| 20 | Ví dụ module tối thiểu `examples/hello` | README §5 | examples/hello/hello.go (có `Module()`, doc comment) | Khớp |
| 21 | Khóa `db.max_conns` | spec/guides | config.go:71 (`MaxConns`) | Khớp về tên; cách map key -> field chưa đọc (Unverified) |
| 22 | Lệnh `make admin`, `dev-server`, `dev-web` | README §5 (dự án sinh ra) | Không có trong Makefile repo, có trong template | Khớp với ngữ cảnh (DOC-14) |
| 23 | Cờ `--help`, `--webkit-version` của `create-webkit-app` | Không nêu trong README | tools/create-webkit-app/index.mjs | Thiếu trong tài liệu (DOC-15) |

## 6. Chất lượng ngôn ngữ và đối tượng đọc

- **Tiếng Việt cho tài liệu người dùng**: phù hợp với đội nội bộ. Nếu công bố open-source, thiếu đối tượng đọc tiếng Anh; xem DOC-07.
- **Tiếng Anh cho comment code**: phổ biến trong Go, thuận lợi cho godoc. Không có quy ước nào nói rõ; cần ghi vào `docs/CONVENTIONS.md`.
- **Thuật ngữ kỹ thuật**: giữ tiếng Anh (`Deps`, `Router`, `module.Write`, `If-Match`) theo đúng yêu cầu brief.
- **Thông điệp lỗi API**: tiếng Anh theo thiết kế (ghi trong memory của dự án); tài liệu có nêu điều này không cần kiểm thêm.
- **Câu chữ**: ngôi thứ hai và thể hiện tại (quy ước của Technical Writer) đa phần được giữ trong README; các tài liệu nội bộ dùng văn phong đặc tả, không áp dụng cho người dùng ngoài.

## 7. Đề xuất cấu trúc tài liệu cho framework open-source

```
README.md                      Giới thiệu 30 giây, Quick Start (có "kết quả mong đợi"), liên kết tới mọi thứ khác
CONTRIBUTING.md                Cách chạy build/test/lint, quy ước commit, yêu cầu doc cùng PR
SECURITY.md                    Kênh báo lỗ hổng, thời gian phản hồi
LICENSE, CODE_OF_CONDUCT.md
CHANGELOG.md                   (đã có) + liên kết tới upgrading
docs/
  README.md                    Index phân loại
  tutorials/
    01-first-module.md         Từ đầu đến module chạy được (dùng examples/hello)
  guides/                      How-to theo tác vụ (đã có ~15 file: module-authoring, plugins, redis, pgbouncer...)
    configuration.md           (MỚI) bảng khóa cấu hình và biến môi trường
    upgrading.md               (MỚI) theo từng phiên bản, kèm lỗi khi bỏ sót
  reference/
    public-api.md              (đã có) + bảng gói tự động
    openapi.md                 Cách đọc /api/docs và api/core.openapi.yaml
    go-api                     Sinh bằng go doc/pkgsite (CI)
  explanation/
    architecture.md           (ARCHITECTURE.md mở rộng: lifecycle, request flow, DB)
    decisions.md              (DECISIONS.md) và adr/
  troubleshooting.md           (mới, lấy từ runbook.md mục lỗi thường gặp)
  internal/                    progress, review-ext, COMPLIANCE-v*, plans (không công bố)
examples/hello/README.md       (MỚI)
tools/create-webkit-app/README.md   (MỚI, bảng cờ đầy đủ)
```

Nguyên tắc: tách tutorial/how-to/reference/explanation theo Divio; mỗi trang có một mục đích; tài liệu nội bộ ra khỏi đường đi chính. Không đề xuất đổi công cụ (Docusaurus/MkDocs) cho giai đoạn private: chi phí cao, lợi ích chưa chứng minh. Khi công bố, chọn một site generator, và đưa vào CI kiểm tra link (DOC-10).

## 8. Đánh giá điểm hạng mục

**Documentation: 6/10 (cho đội nội bộ), 3-4/10 (cho open-source hôm nay)**

- Lý do đạt 6: README đúng và có cấu trúc tốt; mọi lệnh, biến môi trường, symbol và phiên bản được kiểm đều khớp code; mọi gói public có `// Package`; có ma trận tương thích có nguồn; có `/api/docs` và Spectral trong CI; có `DECISIONS.md` ghi trade-off.
- Lý do trừ: thiếu governance file (DOC-01); thiếu config reference (DOC-02); thiếu upgrade guide cho thay đổi phá vỡ (DOC-03); một lệch nhất quán giữa README và public-api (DOC-05); mã nội bộ lẫn vào tài liệu người dùng (DOC-06); thiếu tutorial (DOC-08); cây docs lẫn tài liệu nội bộ (DOC-09).
- Confidence: Medium (chưa đo time-to-first-success, chưa đọc toàn bộ spec).
- Điều kiện nâng điểm lên 8/10: DOC-01, DOC-02, DOC-03, DOC-05 đóng; có tutorial đã được một người mới kiểm (DOC-08); CI kiểm link và số gói (DOC-10, DOC-05).

## 9. Tổng hợp

| Mức | Số lượng | Mã |
|---|---|---|
| Critical | 0 | |
| High | 2 | DOC-01, DOC-02 |
| Medium | 9 | DOC-03, DOC-04, DOC-05, DOC-06, DOC-07, DOC-08, DOC-09, DOC-10, DOC-11 |
| Low | 5 | DOC-12, DOC-13, DOC-14, DOC-15, DOC-16 (DOC-16 ở trạng thái Unverified, giữ làm mục theo dõi) |

## 10. Những gì chưa xác minh được

- Thời gian đến thành công đầu tiên (time-to-first-success): không đo, chỉ là giả thuyết (DOC-11).
- Việc `db.max_conns` và các khóa khác được ánh xạ đúng từ `webkit.yaml` sang struct: chỉ kiểm tên, chưa đọc hàm load.
- Các đoạn code trong `docs/guides/plugins.md` và README mục "Viết module" (snippet `plugins/inventory/backend/module.go`): chưa kiểm từng symbol.
- Nội dung đầy đủ của `docs/spec.md`, `docs/spec.txt`, `docs/guides/plugins.md`, `docs/runbook.md`: chỉ đọc cấu trúc và một số mục.
- Các lệnh build/test trong README và tutorial: không chạy (theo quy tắc chỉ đọc của audit).
- Ngôn ngữ của `docs/CONVENTIONS.md` và các quy ước tài liệu khác: chưa đọc toàn bộ.
- Chính sách giấy phép: không có quyết định nào trong repo; chủ dự án cần chọn.
- Nội dung của working tree README (DOC-04) ngoài phần đầu: chỉ xem 12 dòng đầu.
