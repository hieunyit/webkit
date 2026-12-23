# 09 — Technical Writing & Documentation Audit

- Agent: 09-docs (Technical Writer) · Finding prefix: DOC
- Phạm vi: `origin/master` = `2a0e09e` (đã đối chiếu: local `master` trùng hoàn toàn, 0 commit lệch). Mọi bằng chứng đọc qua `git show origin/master:<path>` hoặc `git grep origin/master`, không đọc working tree.
- Thư mục `docs/audit/archive/` và các báo cáo agent khác **không** được đọc.

## 1. Phạm vi & phương pháp

Đã đọc: `README.md` (232 dòng), `docs/ARCHITECTURE.md`, `docs/ai/ARCHITECTURE.md`, `AGENTS.md`, `go/AGENTS.md`, `web/AGENTS.md`, `plugins/AGENTS.md`, `docs/guides/{plugins,module-authoring,public-api,plugin-profiles,plugin-security-rules,mcp}.md`, `docs/runbook.md` (mục lục + §6), `docs/spec.md` / `docs/spec.txt` (so sánh diff), `docs/DECISIONS.md` (mục Redis), `docs/adr/ADR-redis.md`, `CHANGELOG.md` (mục `[Unreleased]`), `api/core.openapi.yaml` (đếm), `examples/hello`, `cmd/server/main.go`, `cmd/server/plugins_gen.go`, `plugins/inventory/backend/module.go`.

Đã kiểm chứng bằng grep/so khớp với code:
- Makefile (17 target), `web/package.json` scripts, `Makefile` lint/golangci, `docker-compose.yml`, `deploy/helm/webkit/values.yaml`.
- CLI: `go/webkit/cli.go:22` (`commands` const), `cli.go:28-40`.
- Public package allow-list: `go/internal/apisurface/apisurface_test.go:17-36`.
- Core wiring: `go/webkit/defaults.go:131-134`; cấu trúc `go/internal/core/*`.
- Config: `go/platform/config/config.go` + mọi `c.String/Int/Bool(...)` trong `go/**/*.go` (non-test).
- Link tương đối trong 180+ file markdown (không tính `progress/`, `review-ext/`): chỉ 1 kết quả, là false positive trong code block.
- Public Go package doc comments: 19/20 public packages có `// Package ...` tiếng Anh.

Giới hạn: không chạy `go doc`, không build/chạy ví dụ (Go không có trên host, không chạy DB/Redis theo brief). Số lượng config key là ước lượng heuristic (regex theo prefix), không phải danh sách chính xác. Không kiểm tra rendering `/api/docs`.

## 2. Tóm tắt

- Chất lượng nội dung **tốt và có bằng chứng** ở các chỗ then chốt: Quick Start, lệnh make/npm/CLI trong README đều tồn tại; đường dẫn file và link tương đối gần như không hỏng; ví dụ module inventory khớp code.
- Mâu thuẫn **trực tiếp** giữa `docs/spec.txt` (vẫn ghi "Không dùng Redis") và ADR-redis/DECISIONS/code (Redis bắt buộc). `docs/ARCHITECTURE.md` trỏ tới đúng file cũ `spec.txt`. Hai bản spec lệch nhau (2286 vs 2304 dòng).
- Số liệu kiến trúc lệch nhau: số core component (README/ARCHITECTURE "13"; code wiring 18 component + 1 adapter) và số gói public (README "16", `public-api.md` "18", allow-list test 20).
- **Không có config reference tập trung**: ~124 khoá đọc từ `webkit.yaml`/env qua `config` (ước lượng); nhiều khoá vận hành (`http.read_timeout`, `http.max_body_bytes`, `server.request_timeout`, `observability.*`, `storage.s3.*`, `plugins.*`) chỉ xuất hiện trong nhật ký `docs/progress` hoặc không xuất hiện.
- Thiếu file cộng đồng/pháp lý ở root: không có `LICENSE`, `CONTRIBUTING`, `SECURITY.md`, `CODE_OF_CONDUCT`; README không có mục License.
- Tài liệu cho agent và nhật ký nội bộ **rò rỉ vào tài liệu cho người**: 117/192 file markdown dưới `docs/` là `progress/` và `review-ext/`; mã ID nội bộ (A0, L1, P5, R3, X8, SEC-xx) xuất hiện trong guides; một HTML comment điều phối agent nằm trong `module-authoring.md`.
- OpenAPI lõi: 187 operation, **0 khối `examples:`**; ~79% `description` bằng tiếng Việt.
- Toàn bộ tài liệu người đọc là tiếng Việt (~190 file), trong khi package doc comment và thông điệp API là tiếng Anh. Chấp nhận được cho đội nội bộ; chưa đạt cho open-source.
- Không có migration/upgrade guide; `CHANGELOG [Unreleased]` (87 mục) chỉ có 1 mục ghi rõ "breaking", dù DECISIONS ghi nhận các break đã được chấp nhận.

## 3. Điểm mạnh (có bằng chứng)

1. **Lệnh được tài liệu khớp với code.** Tất cả make target trong README (`build test lint golangci gen-api check-gen-api tidy db`) có trong Makefile; `make plugin-sync` có. Các npm script trong README (`gen:api`, `build`, `dev`, `storybook`, `test:e2e`, `test:e2e:real`, `check:i18n`, `check:budget`, `knip`) có trong `web/package.json`.
2. **CLI đầy đủ trong README.** `cli.go:22` liệt kê `serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|rotate-keys|routes`; README (mục 3) nêu đủ các lệnh phụ, `rotate-keys` có chi tiết trong `runbook.md §2.2`.
3. **Ví dụ module thật.** `README` "Viết module" khớp `plugins/inventory/backend/module.go:56-78` (`Module()`, `New()`, `Manifest()`, `Name()`, `OpenAPI()`, `Permissions()`, `Migrations()`); `module.Perm` khớp `go/module/write.go:81`; `module.Write` khớp `write.go:51`. `examples/hello` là module tối giản đúng như mô tả.
4. **Flag của `create-webkit-app` khớp README** (`--module --dir --go-module --base-url --primary --owner --webkit-path`, cộng `--webkit-version` chưa được README nêu).
5. **Package doc comment tiếng Anh** cho 19/20 gói public (`go/webkit`, `go/module`, `go/platform/*`, `go/testkit`, `go/api/coreapi`), mô tả đúng vai trò.
6. **Thông tin vận hành có chiều sâu**: `runbook.md` (rollback, xoay khoá, SLO, PITR, PrometheusRule, break-glass, SIEM) và `COMPLIANCE*.md` ánh xạ spec → trạng thái.
7. **Liên kết nội bộ gần như đầy đủ**: 0 link tương đối hỏng trong tài liệu người đọc (1 kết quả false positive trong code block `module-authoring.md`). Hai đường dẫn "hỏng" còn lại (`docs/one.txt`, `docs/core.openapi.yaml`) là chuỗi trong test/handler, không phải tài liệu.
8. **Tài liệu cho agent có cấu trúc** (`AGENTS.md` → `docs/ai/INDEX.md`, `RULES.md`, `TASKS.md`); các link trong đó đều trỏ tới file tồn tại.

## 4. Findings

### [DOC-01] `docs/spec.txt` mâu thuẫn với ADR/DECISIONS/code về Redis, và `ARCHITECTURE.md` trỏ tới file này
- Severity: High
- Priority: P0 (trước release — spec là nguồn chuẩn cho người mới)
- Confidence: High
- Status: Confirmed
- File: `docs/spec.txt` · Lines: 75–76, 89 · Component: docs/spec, docs/ARCHITECTURE.md
- Evidence:
  - `docs/spec.txt:75`: `Không dùng Redis`; `:89`: "KHÔNG ĐƯỢC thay công nghệ trong bảng (ví dụ thêm Redis…)".
  - `docs/spec.md:76` (cùng mục): `Redis 7+ (bắt buộc, theo docs/adr/ADR-redis.md)`.
  - `docs/adr/ADR-redis.md:3-5`: "Amended 2026-12-14 … Redis is a standard component, not an option."
  - `docs/DECISIONS.md:549` ("2026-12-13: Redis là kho tuỳ chọn của core") và `:558` (cache phiên/quyền bằng Redis).
  - `docs/ARCHITECTURE.md:3`: "Spec: `docs/spec.txt`".
  - `README.md` (mục Bắt đầu nhanh): Redis 7.2 "bắt buộc khi serve"; `go/platform/config/config.go:62` đọc `WEBKIT_REDIS_URL`.
- Root cause: hai bản spec được duy trì song song, không có nguồn chuẩn duy nhất; `spec.txt` không được cập nhật khi ADR đổi.
- Impact: người mới đọc spec hoặc ARCHITECTURE sẽ thiết kế ngược với ràng buộc thật (không cấu hình Redis → server không khởi động). Vi phạm nguyên tắc "docs phải khớp phiên bản code".
- Recommendation: chọn `docs/spec.md` làm chuẩn duy nhất; xoá `spec.txt` hoặc đặt nó thành bản sinh (generated) có cảnh báo; sửa link trong `ARCHITECTURE.md`, `COMPLIANCE*.md` (đang trỏ cả hai). Thêm CI check đơn giản: không có hai spec.
- Alternative: giữ `spec.txt` như bản tóm tắt ngắn, có header "Nguồn chuẩn: spec.md" và cùng ngày cập nhật.
- Effort: S
- Breaking change: No
- Verification: `git grep -n "spec.txt" -- docs README.md` không còn link tới bản cũ; so khớp nội dung mục "Không dùng Redis" với ADR-redis.

### [DOC-02] Số core component và số gói public mâu thuẫn giữa README, tài liệu kiến trúc và code
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `README.md`, `docs/ARCHITECTURE.md`, `docs/guides/public-api.md`, `go/internal/apisurface/apisurface_test.go` · Lines: README (Bố cục/Kiến trúc), ARCHITECTURE.md mục "Wiring", public-api.md:7, apisurface_test.go:17-36 · Component: docs / apisurface
- Evidence:
  - Core: `README.md` liệt kê 13 component; `docs/ARCHITECTURE.md` ghi "13 component UseCore". Code `go/webkit/defaults.go:131-134` đăng ký 18 component (`settings, jobs, audit, notify, mcp, rbac, auth, sso, me, iam, dataio, storage, search, reporting, reports, privacy, system, plugins`) cộng `coreExports` adapter. `go/internal/core/` có 17 thư mục (không kể `plugins`, nằm ở `internal/plugins`). Ba con số khác nhau.
  - Public: README: "16 gói"; `docs/guides/public-api.md:7`: "Danh sách gói public (18)"; `apisurface_test.go` allow-list: 20 mục (`api/coreapi`, `module`, `module/moduletest`, 13 `platform/*`, `testkit`, `testkit/contract`, `webkit`). README thiếu `platform/dataset`, `platform/twophase`, `platform/upload`, `module/moduletest`.
- Root cause: số liệu được viết tay trong nhiều chỗ, không sinh từ code; các phase mới (R2, R3, A6) thêm gói nhưng không cập nhật README.
- Impact: đội tích hợp không biết gói nào là hợp đồng ổn định (ví dụ `platform/upload` và `twophase` là API public nhưng README không nêu).
- Recommendation: bỏ số đếm cứng trong văn bản; liệt kê bằng bảng sinh từ allow-list (hoặc đưa đúng 20 mục vào public-api.md và đồng bộ README). Với core component, dùng danh sách sinh từ `defaults.go`.
- Alternative: viết lại `docs/ARCHITECTURE.md` mục "Wiring" thành bảng có cột "file nguồn".
- Effort: S
- Breaking change: No
- Verification: đếm lại bằng `grep -c` trên allow-list và `defaults.go`; test `apisurface` đã cưỡng chế allow-list, có thể thêm test so khớp bảng README.

### [DOC-03] Không có config reference tập trung; nhiều khoá vận hành không được tài liệu
- Severity: High
- Priority: P0 (khoá vận hành cần có trước release nội bộ đầu tiên)
- Confidence: Medium (đếm bằng heuristic)
- Status: Confirmed (thiếu reference); Likely (số lượng)
- File: `webkit.yaml`, `go/platform/config/config.go`, `docs/runbook.md` · Component: config
- Evidence:
  - Grep `c.String|Int|Bool|Duration(...)` trong `go/**/*.go` (không test): ~124 khoá. Khoảng một nửa không có dấu vết trong README, `docs/` người đọc (theo regex prefix; có false positive vì regex chưa bao phủ prefix `api.`).
  - Các khoá đã xác minh chỉ xuất hiện trong nhật ký nội bộ hoặc không có: `http.read_timeout`, `http.write_timeout`, `http.max_body_bytes`, `server.request_timeout`, `server.shutdown_delay`, `observability.log_level`, `observability.otlp_endpoint` (chỉ trong `docs/progress`, `review-ext`), `storage.s3.bucket/endpoint/region/prefix` (chỉ trong progress/DECISIONS), `plugins.breaker.*`, `plugins.workspace.*`.
  - `webkit.yaml:3-4` chỉ có comment cho vài khoá; không có `security_contact` (khoá dùng cho `/.well-known/security.txt`, `go/webkit/serve.go:199`).
- Root cause: cấu hình được tài liệu theo từng tính năng (guide/progress) thay vì một bảng chuẩn; không có quy tắc "khoá mới phải có dòng trong bảng".
- Impact: vận hành viên phải đọc source để biết timeout, log level, OTLP, S3. Khoá đặt sai im lặng (chỉ có validate cho một số khoá).
- Recommendation: tạo `docs/reference/configuration.md` gồm bảng: khoá | env | kiểu | mặc định | ý nghĩa | bắt buộc ở production | guide liên quan. Sinh từ `config.go` (struct tag + default) và kiểm bằng CI: mỗi khoá đọc từ code phải có dòng trong bảng.
- Alternative: dùng comment có cấu trúc trong `config.go` và sinh markdown bằng một lệnh Go (`go run ./cmd/... config-doc`).
- Effort: M
- Breaking change: No
- Verification: script đếm khoá trong code so với khoá trong bảng; mục tiêu 100% khoá có mô tả.

### [DOC-04] Thiếu LICENSE, CONTRIBUTING, SECURITY.md, CODE_OF_CONDUCT; README không có mục License; báo lỗ hổng phụ thuộc cấu hình
- Severity: Medium (High nếu mở mã nguồn)
- Priority: P1 (P0 trước khi mở repo hoặc publish npm/Go module)
- Confidence: High
- Status: Confirmed
- File: root repo (`git ls-tree origin/master` ở cấp gốc), `README.md` mục "Bảo mật" · Component: repo meta
- Evidence:
  - Root `origin/master`: `.dockerignore .github .gitignore .golangci.yml .orch .zap AGENTS.md CHANGELOG.md Makefile README.md api cmd contracts deploy docker-compose*.yml docs examples go go.mod go.sum osv-scanner.toml plugins plugins.capabilities.json plugins.lock tools web webkit.yaml` — không có `LICENSE`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md`.
  - `README.md` không có heading License/Giấy phép (grep `licen|MIT` chỉ ra dòng CI).
  - `README.md` (Bảo mật): "Báo lỗ hổng: theo `/.well-known/security.txt` do server phục vụ"; nội dung file lấy từ `app.security_contact`, không có trong `webkit.yaml`; khi trống, `serve.go:277-289` dùng mailto trên host base URL.
  - CI chạy `go-licenses` (README), nhưng không có LICENSE để tuân thủ.
- Root cause: repo được phát triển như nội bộ; các file meta chưa được tạo khi chuẩn bị publish (`docs/RELEASING.md` ghi "CHƯA KÍCH HOẠT").
- Impact: không rõ điều khoản sử dụng cho bên nhận package; người phát hiện lỗ hổng không có kênh báo cáo rõ ràng trong repo.
- Recommendation: thêm `LICENSE` (quyết định của chủ sở hữu), `SECURITY.md` (kênh báo cáo, SLA, phiên bản được hỗ trợ), `CONTRIBUTING.md` (chạy `make lint test`, quy ước commit, cách chạy `plugin-check`, DCO nếu có), `CODE_OF_CONDUCT.md` nếu mở mã. Thêm mục License và Liên hệ bảo mật vào README; đặt `app.security_contact` mẫu trong `webkit.yaml` có comment.
- Alternative: nếu giữ private lâu dài, chỉ cần `SECURITY.md` và `CONTRIBUTING.md` nội bộ.
- Effort: S
- Breaking change: No
- Verification: `git ls-tree --name-only origin/master` có các file; README có mục License và Bảo mật với kênh cụ thể.

### [DOC-05] Tài liệu agent và nhật ký nội bộ rò rỉ vào tài liệu cho người
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `README.md`, `docs/ARCHITECTURE.md`, `docs/guides/module-authoring.md`, `docs/guides/public-api.md`, `docs/guides/plugins.md`, `docs/`, `cmd/server/main.go`, `go/module/module.go` · Component: docs structure, comments
- Evidence:
  - `README.md` mục "Tài liệu": "[Hướng dẫn AI Agent](docs/ai/INDEX.md)" và "[Context CLI và Developer MCP]" nằm cùng danh sách tài liệu người dùng.
  - `docs/ARCHITECTURE.md:5-9`: cột "Chủ" chứa nhãn `A0`, `A1`, `A7` (ID phiên làm việc agent).
  - `docs/guides/module-authoring.md:5`: `<!-- Các agent khác (L2, L3) thêm mục của mình bên dưới, mỗi mục một tiêu đề ##. -->`; các heading có hậu tố `(L1)`, `(L3, L4)`.
  - `docs/guides/public-api.md`: "X8", "P5", "R2/R3", "A5", "A6" trong bảng gói và mục "Ghi chú P5".
  - `docs/guides/plugins.md:3`: "Design: docs/plans/PLATFORM-EXT-PLAN.md §1" — trỏ tới kế hoạch nội bộ.
  - `go/module/module.go:1` và `cmd/server/main.go:3`: "(spec 4.1)", "same shape as a generated project (spec 4.1)" — ~91 tham chiếu "spec N.N" trong `go/`.
  - `docs/` có 192 file `.md`, trong đó 117 nằm ở `docs/progress/` và `docs/review-ext/`. Ở root có `.orch/` và `.zap/` (ngoài phạm vi, chỉ ghi nhận).
- Root cause: quy trình multi-agent ghi trực tiếp vào docs người dùng; không tách thư mục "nội bộ/agent" khỏi "tài liệu sản phẩm".
- Impact: người đọc mới gặp mã ID không có nghĩa; nội dung dễ lỗi thời; tăng tải đọc; khi mở mã nguồn sẽ lộ quy trình nội bộ.
- Recommendation: tách thành `docs/` (sản phẩm) và `docs/internal/` hoặc `.agents/` (agent, progress, review-ext, plans). Thay ID nội bộ bằng tên khái niệm (ví dụ "human transaction authorization" thay "X8/P5"). Xoá các HTML comment điều phối. Trong code, đổi "spec 4.1" thành link tới mục spec công khai hoặc bỏ.
- Alternative: giữ nguyên nhưng thêm `docs/README.md` phân loại rõ "Dành cho người dùng" và "Dành cho agent/nội bộ".
- Effort: M
- Breaking change: No
- Verification: `git grep -nE "\b(A[0-9]|L[0-9]|P[0-9]|R[0-9]|X[0-9])\b" -- docs/guides docs/*.md README.md` chỉ còn trong mục nội bộ; không còn `<!-- ... agent ... -->` trong guides.

### [DOC-06] OpenAPI lõi không có example; phần lớn mô tả bằng tiếng Việt
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `api/core.openapi.yaml` · Lines: toàn file (11161 dòng) · Component: API reference
- Evidence:
  - 187 operation (`get|post|put|patch|delete` ở cấp 4 space), **0** khối `example:`/`examples:` (grep `examples?:` cho 0 kết quả).
  - 457 trường `description`, trong đó 359 có dấu tiếng Việt (~79%). Ví dụ: `info.summary: Chuẩn API lõi của khung ứng dụng webkit 1.0`.
  - Có `x-changelog` (tốt) và 977 dòng liên quan 4xx/5xx; mã lỗi và `application/problem+json` được mô tả, nhưng không có ví dụ response.
  - `docs/CONVENTIONS.md`/`README`: API messages chỉ tiếng Anh (quyết định thiết kế), nhưng mô tả trong spec bằng tiếng Việt — hai chuẩn ngôn ngữ khác nhau trong cùng một hợp đồng.
- Root cause: spec được viết cho đội nội bộ; không có checklist "mỗi operation có ví dụ request/response và lỗi tiêu biểu" trong Spectral (`api/.spectral.yaml`).
- Impact: tích hợp viên không có mẫu request để thử; Schemathesis/fuzz không dùng ví dụ; trang `/api/docs` thiếu phần giúp người mới.
- Recommendation: thêm `examples` cho ít nhất các operation chính (login, me, users, audit-events, batch) và một ví dụ `problem+json` cho lỗi 400/403/409/429. Thêm luật Spectral `wk-operation-has-example` ở mức warn. Tiêu chí ngôn ngữ: mô tả tiếng Anh, tiếng Việt chỉ ở `docs/`.
- Alternative: giữ tiếng Việt trong spec nhưng bổ sung `summary` tiếng Anh cho mọi operation (đúng với "API English only").
- Effort: M
- Breaking change: No (thêm example không đổi contract; đổi `description` là thay đổi tài liệu — oasdiff có thể không coi là breaking)
- Verification: `grep -c "example" api/core.openapi.yaml` > 0 cho mỗi operation; Spectral báo 0 lỗi mới.

### [DOC-07] Thiếu config reference và thiếu migration/upgrade guide cho `[Unreleased]`
- Severity: Medium
- Priority: P0 (quality gate: "every breaking change has a migration guide before release")
- Confidence: High
- Status: Confirmed (thiếu guide); Likely (số lượng break)
- File: `CHANGELOG.md` (dòng 8–253), `docs/COMPATIBILITY.md`, `docs/DECISIONS.md` · Component: release docs
- Evidence:
  - `CHANGELOG.md` `[Unreleased]`: 87 mục, nhưng chỉ 1 mục có từ "breaking/phá vỡ" trong phạm vi đó; không có nhóm "Changed (breaking)" hay "Migration".
  - `docs/DECISIONS.md` ghi các break trong `[Unreleased]` được chấp nhận vì chưa release (theo tóm tắt tổng quan; cần đối chiếu mục DECISIONS tương ứng).
  - Không có file `docs/MIGRATION*` hoặc `UPGRADING.md`; `grep` "migration guide|upgrade guide|nâng cấp" chỉ ra `COMPATIBILITY`, `runbook.md` (mục 2.1 "Nâng cấp lên bản có Secret migrate riêng"), `CHANGELOG`.
  - `docs/COMPATIBILITY.md`: chính sách SemVer, deprecation ≥ 1 MINOR — đã có; thiếu phần thực thi cho 1.0.0.
- Root cause: CHANGELOG được ghi theo tính năng; không có nhãn breaking chuẩn.
- Impact: khi publish, người dùng không biết phải đổi gì (đặc biệt: Secret migrate tách riêng, role plugin, `spec.txt`/Redis bắt buộc, `api/core` thay đổi).
- Recommendation: thêm nhóm `### Breaking` trong Keep-a-Changelog; viết `docs/guides/upgrading.md` với các bước theo từng phiên bản (Redis bắt buộc, migrate Secret, role plugin, đổi public API). Gắn CI check: mục `Breaking` không rỗng khi oasdiff/apisurface báo thay đổi.
- Alternative: dùng changesets (`web/.changeset` đã có) mở rộng sang Go module.
- Effort: S–M
- Breaking change: No
- Verification: có `docs/guides/upgrading.md`; mọi break trong `apisurface` hoặc oasdiff có dòng tương ứng trong CHANGELOG.

### [DOC-08] Thiếu README cho các gói npm và thư mục công cụ
- Severity: Medium
- Priority: P1 (bắt buộc trước khi publish npm)
- Confidence: High
- Status: Confirmed
- File: `web/packages/webkit-{core,ui,app,testkit}/`, `go/`, `tools/create-webkit-app/`, `tools/webkit-plugin/`, `examples/hello/`, `deploy/helm/webkit/` · Component: package docs
- Evidence: `git ls-tree` của `origin/master` chỉ có README ở `CHANGELOG.md`, `README.md`, `contracts/core-api/`, `plugins/inventory/`, `plugins/_dxfix/`, `tools/core-api-bench/`, `web/.changeset/`. Không có README trong bốn gói npm, `go/`, `tools/create-webkit-app/`, `tools/webkit-plugin/`, `deploy/helm/webkit/`.
- Root cause: README chỉ ở root; các gói con không được viết cho người dùng ngoài.
- Impact: trang npm sẽ trống; Helm chart không có `values` giải thích; người dùng `create-webkit-app` không biết các flag ngoài README gốc.
- Recommendation: mỗi gói npm có README ngắn (mục đích, cài đặt, export chính, peer deps, liên kết); `deploy/helm/webkit/README.md` liệt kê `values` quan trọng (`secrets.existingSecret`, `pluginDB.existingSecret`, `secrets.migrateSecret`, `replicaCount`).
- Alternative: sinh README gói từ `package.json` + docs/api.
- Effort: S
- Breaking change: No
- Verification: `npm pack --dry-run` (khi được phép) có README trong tarball.

### [DOC-09] Hướng dẫn cho người mới và tutorial chưa tách khỏi README; README trộn nhiều Divio mode
- Severity: Medium
- Priority: P1
- Confidence: Medium
- Status: Likely
- File: `README.md` · Component: onboarding
- Evidence: một README 232 dòng gồm tính năng, kiến trúc, Quick Start (5 bước), viết module (có code), triển khai Helm, kiểm thử, bảo mật, bố cục repo, tài liệu. Không có tutorial từng bước "từ 0 đến module đầu tiên" (chỉ có `create-webkit-app` và `examples/hello`). Quick Start yêu cầu chạy 5 bước với 4 biến `WEBKIT_KEYS_*` và Mailpit; không có bước "kiểm tra thành công" (ví dụ `curl /readyz`, `/healthz`).
- Root cause: README phục vụ đồng thời mọi đối tượng; chưa có phân loại Divio (tutorial / how-to / reference / explanation).
- Impact: thời gian đến thành công đầu tiên dài và không đo được; người mới không biết khi nào bước thành công.
- Recommendation: giữ README ở mức "what/why/quick start 10 phút"; tách `docs/getting-started.md` (tutorial có "bạn sẽ thấy…" ở mỗi bước) và `docs/how-to/*`. Thêm bước xác nhận: `curl -s localhost:9090/readyz` và đăng nhập thử.
- Alternative: dùng `examples/hello` làm tutorial đầu tiên (không cần DB).
- Effort: M
- Breaking change: No
- Verification: một người chưa biết dự án chạy được tutorial trong dưới 15 phút (đo thực tế, chưa có số liệu).

### [DOC-10] README có chỗ không khớp với Makefile/package.json
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `README.md` mục "Web (đủ bộ)" · Component: docs
- Evidence: README liệt kê `npm run verify` gồm "check:api, lint, typecheck, vitest, build, check:i18n, check:budget, storybook:build, knip". `web/package.json` `verify` còn chạy `check:contrast` và `check:css-vars`, README không nêu.
- Root cause: danh sách viết tay, không đồng bộ với script.
- Impact: người chạy tưởng đã đủ bước kiểm tra màu/CSS.
- Recommendation: bổ sung hai bước hoặc viết "xem `package.json` script `verify`".
- Effort: XS · Breaking change: No
- Verification: so khớp danh sách với `package.json`.

### [DOC-11] Cùng một khái niệm được mô tả bằng nhiều nguồn, lệch nhau nhỏ (CLI trong comment code)
- Severity: Low
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `cmd/server/main.go:3` · Lines: 3 · Component: code comment
- Evidence: comment ghi "CLI: serve|migrate|create-admin|reset-mfa|anonymize-copy|routes", thiếu `partitions` và `rotate-keys`; `go/webkit/cli.go:22` có đủ 8 lệnh.
- Root cause: comment viết tay ở ví dụ.
- Impact: nhỏ; người đọc ví dụ tưởng không có `rotate-keys`.
- Recommendation: bỏ danh sách trong comment và trỏ tới `go run ./cmd/server routes`/README.
- Effort: XS · Breaking change: No
- Verification: `grep -n "CLI:" cmd/server/main.go`.

### [DOC-12] Ngôn ngữ: toàn bộ tài liệu người đọc tiếng Việt, không có bản tiếng Anh cho phần công khai
- Severity: Info (Medium nếu mở mã nguồn)
- Priority: P2 (nếu mở mã nguồn); P3 hiện tại
- Confidence: High
- Status: Confirmed
- File: `README.md`, `docs/**/*.md`, `CHANGELOG.md`, `AGENTS.md` · Component: i18n docs
- Evidence: ~190 file `.md` đều viết tiếng Việt (ví dụ `README.md` đầu file: "webkit là khung (framework) dựng ứng dụng web quản trị nội bộ…"). Package doc comment và spec OpenAPI `summary` một phần tiếng Anh/Việt. Thông điệp API tiếng Anh (theo quyết định đã ghi nhận: API English-only, UI localize theo error code).
- Root cause: đối tượng ban đầu là đội nội bộ.
- Impact: với đối tượng open-source, rào cản ngôn ngữ cao; công cụ tìm kiếm/AI tool không hiểu tốt nội dung tiếng Việt cho cộng đồng quốc tế.
- Recommendation: giữ tiếng Việt cho tài liệu nội bộ; cho phần công khai (README, Getting Started, API reference, CONTRIBUTING, SECURITY, config reference) cung cấp tiếng Anh là chính, tiếng Việt là bản dịch.
- Effort: L (nếu làm đầy đủ) · Breaking change: No
- Verification: danh sách tài liệu công khai có bản tiếng Anh.

### [DOC-13] Thiếu README/guide cho người dùng plugin (plugins/AGENTS.md dùng cho agent, không cho người mới)
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `plugins/AGENTS.md`, `docs/guides/plugins.md`, `docs/guides/plugin-profiles.md`, `docs/guides/plugin-security-rules.md` · Component: plugin docs
- Evidence: `plugins/AGENTS.md` (không có heading người dùng) hướng dẫn agent dùng lệnh `webkit-plugin new …`; `docs/guides/plugins.md` mở đầu bằng liên kết tới `docs/plans/…`; `plugin-profiles.md` và `plugin-security-rules.md` dùng nhiều ID nội bộ (`standard@1`, `internal@1`, `P7`, `R1`…). Không có "Plugin quickstart" cho người phát triển con người.
- Root cause: tài liệu plugin được sinh cùng hệ thống agent.
- Impact: người phát triển plugin phải đọc nhiều file rải rác (plan, profile, security rules) để biết bắt đầu từ đâu.
- Recommendation: viết `docs/guides/plugin-quickstart.md` (một trang: tạo plugin, manifest tối thiểu, chạy `plugin-check`, `plugin-test`) và để `plugins/AGENTS.md` là tệp chỉ dẫn agent.
- Effort: S · Breaking change: No
- Verification: một người mới tạo được plugin inventory-lite theo trang đó.

## 5. Đề xuất cấu trúc tài liệu (cho framework open-source)

```
README.md                      What / why / 10-minute quick start / link tới các mục dưới (ngắn, ≤150 dòng)
LICENSE, SECURITY.md, CONTRIBUTING.md, CODE_OF_CONDUCT.md (nếu mở mã)
CHANGELOG.md                   Keep-a-Changelog, có nhóm "Breaking" và liên kết upgrade
docs/
  getting-started.md           Tutorial: 0 → module đầu tiên → UI (có bước kiểm tra)
  how-to/                      Việc cụ thể: viết module, thêm plugin, bulk action, import/export, xoay khoá, backup
  reference/
    configuration.md           Sinh từ config.go (DOC-03)
    public-go-api.md           Sinh từ allow-list (DOC-02)
    http-api.md                Từ api/core.openapi.yaml, có example + error (DOC-06)
    cli.md                     Từ cli.go
    make-and-npm.md            Từ Makefile/package.json
  explanation/                 Kiến trúc, quyết định (DECISIONS, ADR), bảo mật, tương thích
  operations/                  runbook, SLO, Helm, PERF, troubleshooting (mục §6 hiện có, mở rộng)
  upgrading.md                 Theo phiên bản (DOC-07)
  internal/                    progress, review-ext, plans, archive, spec nội bộ (DOC-05)
AGENTS.md (+ docs/ai/)         Chỉ dẫn agent, không link từ README người dùng ngoài một dòng
```

Nguyên tắc: một nguồn chuẩn cho mỗi con số (sinh từ code khi có thể), kiểm bằng CI (DOC-01, DOC-02, DOC-03, DOC-06).

## 6. Đánh giá theo hạng mục

**Điểm: 5/10** (Confidence: Medium)

- Lý do đạt: lệnh, CLI, ví dụ module và link nội bộ đáng tin cậy; package doc tiếng Anh rõ ràng; runbook sâu; chính sách tương thích và ADR có.
- Lý do trừ: spec mâu thuẫn với ADR/code (DOC-01); không có config reference (DOC-03); số liệu kiến trúc lệch (DOC-02); thiếu LICENSE/SECURITY/CONTRIBUTING (DOC-04); rò rỉ nội bộ và agent vào docs người dùng (DOC-05); OpenAPI không có ví dụ (DOC-06); không có migration guide (DOC-07).
- Điều kiện nâng điểm lên 7–8: sửa DOC-01, DOC-03, DOC-07 trước release; DOC-02, DOC-04, DOC-05 trong bản kế; DOC-06 và DOC-08 trước khi publish gói npm/Helm.

## 7. Những gì chưa xác minh được

- Số lượng config key chính xác (ước lượng ~124 đọc từ code; số không có tài liệu là heuristic). Cần script đối chiếu đầy đủ để có con số tin cậy.
- Hành vi "serve từ chối khởi động khi thiếu Redis" (README và ADR nói vậy) chưa tái lập được vì không chạy server; chỉ xác minh `WEBKIT_REDIS_URL` được đọc tại `go/platform/config/config.go:62`.
- Rendering và trải nghiệm `/api/docs` (UI Redoc) chưa kiểm tra.
- `go doc` output chưa chạy (Go chỉ qua Docker, ngoài phạm vi lệnh cho phép).
- Thời gian đến thành công đầu tiên (đo bằng người mới) chưa có số liệu.
- Nội dung `docs/DECISIONS.md` về các break trong `[Unreleased]` chỉ đối chiếu một phần; cần đọc đầy đủ khi viết upgrade guide.
- `.orch/`, `.zap/`, `docs/progress/` và `docs/review-ext/` không đánh giá chi tiết theo brief (chỉ đếm và ghi nhận rò rỉ).
