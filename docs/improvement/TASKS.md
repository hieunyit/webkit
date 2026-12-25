# TASKS — Danh sách task cải tiến framework

Phạm vi: HEAD `725e3a8` (= `origin/master`, gồm PR #89 machine_tx). Nguồn vấn đề: báo cáo reality-check §4 của audit lần 2 (N-01…N-22; báo cáo không công bố trong repo).

File này có 2 phần:
- **Phần A — bảng tổng hợp** sau điều phối liên team. Cột *Điều chỉnh* ghi chỗ priority/sprint khác bản nháp của team, kèm lý do. Khi bảng và Phần B khác nhau, **bảng thắng** (sprint đã cân theo năng lực, xem SPRINT_PLAN.md §1).
- **Phần B — chi tiết từng task**, giữ nguyên văn bản nháp của 6 team. Mỗi task có: nguồn N-ID, file sẽ sửa, phụ thuộc, khả năng song song, breaking change và ảnh hưởng public API, migration, acceptance criteria, kế hoạch kiểm thử, rollback, rủi ro.

**Phần C** (cuối file) ghi đè Phần B khi khác nhau.

Phụ thuộc và xung đột file: [DEPENDENCIES.md](DEPENDENCIES.md). Lịch: [SPRINT_PLAN.md](SPRINT_PLAN.md). Kiểm thử: [TEST_STRATEGY.md](TEST_STRATEGY.md). Rủi ro và rollback: [RISKS.md](RISKS.md).

**Tổng: 84 task** (CQ-11 đã gộp vào CQ-10). Theo priority: P0: 11, P1: 31, P2: 26, P3: 16.

## Phần A — Bảng tổng hợp

| ID | Task | Team | Priority | Effort | Sprint (chốt) | Điều chỉnh khi điều phối |
|---|---|---|---|---|---|---|
| ARC-01 | Một nguồn sự thật cho danh sách gói public, có cột tầng (Tier) | Architecture | P0 | XS–S | S1 |  |
| ARC-02 | Chính sách tầng Stable/Experimental/Test-support + đánh dấu human_tx/machine_tx là Experimental | Architecture | P0 | S | S1 |  |
| ARC-03 | Gate chữ ký Go: snapshot bề mặt 20 gói public + phân loại thay đổi trong CI | Architecture | P0 | S–M | S2 | team đề xuất: S1 (snapshot) → S2 (phân loại trong CI) |
| ARC-04 | Gate bề mặt TypeScript cho 4 gói npm | Architecture | P0 | S–M | S3 | team đề xuất: S2 |
| ARC-05 | Chính sách tiến hoá interface public (additive) + phân loại mọi interface | Architecture | P1 | S | S2 | team đề xuất: S2; phải merge **trước** phần phân loại của ARC-03 (Phần C1) |
| ARC-06 | Interface audit outcome/denied có tên, kiểm lúc Build (thay 9 type assertion vô danh) | Architecture | P2 | S | S3 | P2 thay vì P1 (12 xếp Low); S3, trước CQ-03 vì cùng dòng mã (Phần C1) |
| ARC-07 | Chính sách trạng thái phát hành (release-state) — ADR | Architecture | P0 | S | S1 |  |
| ARC-08 | Release-consistency gate (tag ↔ Chart ↔ CHANGELOG ↔ package.json ↔ scaffold) | Architecture | P0 (PR) / P1 (tag) | S | S3 | team đề xuất: S2; giữ S3 (đường găng P0); step trên `push: tags` cần owner duyệt (Q-PROG2, Phần C8) |
| ARC-09 | Đối chiếu quyết định quyền Go ↔ SQL (human_require, machine_require) bằng test ma trận | Architecture | P1 | M | S4–S5 | team đề xuất: S3 |
| ARC-10 | Test allowlist import core↔core và public→internal/core | Architecture | P2 | S | S5 | team đề xuất: S3 |
| ARC-11 | Bỏ import `platform/batch → internal/core/audit` | Architecture | P3 | S | S6 | team đề xuất: S4 |
| ARC-12 | Bản đồ sở hữu bảng `core.*` có kiểm bằng máy (tuỳ chọn mức 2) | Architecture | P3 | S (mức 1) / M (mức 2) | S6 | team đề xuất: S5 |
| COR-01 | anonymize-copy xoá đủ credential/PII và gọi AnonymizeProvider | Core | P0 | M | S1 |  |
| COR-02 | Guard chống tái phát: test kiểm danh mục bảng/cột nhạy cảm của anonymize-copy | Core | P0 | S | S2 | team đề xuất: S1 (sau COR-01) |
| COR-03 | Maintenance mode không khoá đăng nhập super admin + CLI tắt | Core | P1 | S | S2 |  |
| COR-04 | Job khoá user không hoạt động: cảnh báo trước, đánh dấu và gửi nguyên tử, log lỗi | Core | P1 | S | S2 |  |
| COR-05 | PAGE_TOKEN: độ dài tối thiểu và nhất quán giữa config và storage | Core | P1 | S | S3 | team đề xuất: S2 |
| COR-06 | Va chạm tiền tố env giữa plugin (`inv` vs `inv_x`) | Core | P1 | S | S4 | team đề xuất: S3 |
| COR-07 | Config: đường 1 - cảnh báo key lạ, key chết, lỗi parse getter (không đổi hành vi) | Core | P1 | M | S3 |  |
| COR-08 | Config: đường 2 - strict opt-in (`config.strict`) và lỗi cho key chết | Core | P1 | S | S4 |  |
| COR-09 | rotate-keys thoát khác 0 khi còn hàng không giải mã được | Core | P1 | XS | S1 | team đề xuất: S1 (tách sớm, độc lập) |
| COR-10 | Timeout cho handler job và subscriber event | Core | P2 | M | S5 | team đề xuất: S4; 1.x mặc định **không** timeout, opt-in (Phần C6) |
| COR-11 | Dispatcher event nhiều goroutine và reclaim ngoài vòng dispatcher | Core | P2 | M | S6 | team đề xuất: S5 |
| COR-12 | Route option để module/plugin loại response khỏi idempotency store | Core | P2 | S | Backlog | team đề xuất: S5 |
| COR-13 | Access log không ghi token presigned | Core | P2 | XS | S4 | team đề xuất: S3 (sau COR-03, cùng middleware.go) |
| COR-14 | Config: đường 3 - strict mặc định (major) | Core | P3 | S | Major (ngoài kế hoạch) | chỉ ở major, owner quyết; team đề xuất: ngoài 6 sprint |
| CQ-01 | Helper best-effort (log + metric) và chính sách swallow | Code Quality | P1 | S | S1 |  |
| CQ-02 | Áp helper cho mail mời/reset/MFA-reset/email-change-notice | Code Quality | P1 | S | S2 |  |
| CQ-03 | Audit/event sau side-effect: quyết định theo site | Code Quality | P1 | M | S3 | sau ARC-06 (cùng dòng mã); team đề xuất: S2 |
| CQ-04 | `decodeStored` — xử lý `_ = json.Unmarshal` ở site nhạy cảm (đợt 1) | Code Quality | P1 | M | S4–S5 | team đề xuất: S3 |
| CQ-05 | `decodeStored` đợt 2 (các site còn lại) | Code Quality | P2 | S | S5 | team đề xuất: S4 |
| CQ-06 | Lint ratchet: errcheck bắt `_ =` ở gói nhạy cảm | Code Quality | P1 | S | S6 | team đề xuất: S4 |
| CQ-07 | create-webkit-app: cảnh báo/từ chối khi chưa publish + `--help` đầy đủ | Code Quality | P0 | XS | S1 |  |
| CQ-08 | create-webkit-app: `--webkit-path` ghi đường dẫn tương đối | Code Quality | P1 | XS | S1 |  |
| CQ-09 | webkit-plugin: bước `go mod tidy` + doctor kiểm go.mod | Code Quality | P1 | S | S2 | team đề xuất: S2 |
| CQ-10 | Thông điệp lỗi config: sạch, gom, in một lần, có hint | Code Quality | P1 | S–M | S4 | team đề xuất: S3 |
| CQ-11 | Hậu kiểm hint dev & ví dụ (gộp vào CQ-10 nếu nhỏ) | Code Quality | — |  | — | gộp vào CQ-10 |
| CQ-12 | Refactor: tách `iam/users.go` (1601 dòng) | Code Quality | P3 | M | Backlog | team đề xuất: S5 |
| CQ-13 | Refactor: `rbac/handlers.go` + `handleCreateBinding` | Code Quality | P3 | M | Backlog | team đề xuất: S5 |
| CQ-14 | Refactor: `storage nsStore.Put` (208 dòng) | Code Quality | P3 | S–M | Backlog | team đề xuất: S5 |
| CQ-15 | Refactor web: `DataTable` (hàm ~840 dòng) | Code Quality | P3 | L | Backlog | team đề xuất: S6 |
| CQ-16 | Refactor web: `createApp.tsx` closure (~650 dòng) | Code Quality | P3 | L | Backlog | team đề xuất: S6 |
| CQ-17 | Đổi tên test theo mã đợt (TEST-05) | Code Quality | P3 | S–M | Backlog | chờ owner (CQ-Q5); team đề xuất: S6 |
| PRF-01 | pprof trên cổng ops, mặc định tắt | Performance | P2 | S | S3 | P2 thay vì P1 (theo 12 §4) |
| PRF-02 | GOMEMLIMIT từ Helm resources | Performance | P2 | XS (A) / S (B) | S3 | P2 thay vì P1 (theo 12 §4) |
| PRF-03 | Quyết định nén response và tài liệu hoá yêu cầu ingress | Performance | P1 | XS (ADR + tài liệu) | S1 | giữ P1: từ PR #89 app có thể tự terminate TLS |
| PRF-04 | Phục vụ static asset tiền nén (`.br`/`.gz`) trong spaHandler | Performance | P2 | S | S6 | team đề xuất: S4 |
| PRF-05 | Một nguồn cho bundle budget, bỏ gate 200 KB giả | Performance | P2 | XS | S1 |  |
| PRF-06 | Tạo headroom bundle (i18n/schema ra khỏi initial) - theo số đo | Performance | P3 | S-M | Backlog | team đề xuất: S5 |
| PRF-07 | Phương pháp đo và tái đo end-to-end trên DB tạm (EC-02) | Performance | P2 | M | S1–S2 | P2 thay vì P1 (EC-02 là giai đoạn sau); team đề xuất: S1 (bắt đầu) → S2 |
| PRF-08 | Benchmark Go cho HTTP middleware chain + gate không flake | Performance | P2 | M | S3–S4 | team đề xuất: S3 |
| PRF-09 | Benchmark đường ghi (write path) với testkit | Performance | P2 | M | S5 | team đề xuất: S3-S4 |
| PRF-10 | k6 nightly trên DB tạm với ngưỡng từ baseline | Performance | P2 | M | S6 (ghi nhận) | team đề xuất: S4 ghi nhận · S5–S6 bật ngưỡng |
| PRF-11 | Benchmark throughput dispatcher jobs/outbox (phối hợp N-08, Core team sửa) | Performance | P2 | S-M | S4 | team đề xuất: S3 (baseline trước COR-10) |
| PRF-12 | Cập nhật PERF.md và hiệu chỉnh smoke (sau khi đo) | Performance | P2 | S | Backlog | team đề xuất: S5 |
| PRF-13 | Theo dõi kích thước binary và allocs reqvalidate (tuỳ chọn) | Performance | P3 | XS | Backlog | team đề xuất: S6 |
| TST-01 | Bật branch protection cho master (cổng PR + required checks) và sửa `cancel-in-progress` trên push | Testing | P0 | XS | S1 | team đề xuất: S1 (ngày đầu) |
| TST-02 | Helper test DB dùng chung, guard `DROP`, gộp tên biến env, Makefile forward và `-p 1` | Testing | P1 | S | S1 | team đề xuất: S1 (trước test DB mới của Core) |
| TST-03 | CI khẳng định "không skip vì thiếu hạ tầng" trong job có service DB | Testing | P1 | S | S1–S2 | team đề xuất: S1 báo cáo → S2 cưỡng chế |
| TST-04 | Lint expand-only cho migration `core` (có baseline và ngoại lệ có chủ đích) | Testing | P1 | M | S2–S3 | team đề xuất: S2 |
| TST-05 | Job gom "CI gate" và quy ước đổi tên job (chống treo required check) | Testing | P1 | S | S2 |  |
| TST-06 | Chuyển 54 file test DB còn lại sang helper và bật `REQUIRE_DB` trong CI | Testing | P2 | M (cơ học) | S5–S6 | team đề xuất: S3–S4 |
| TST-07 | Unit test promtool cho 9 alert chưa có test | Testing | P2 | M | S4 | team đề xuất: S2 |
| TST-08 | Coverage frontend (Vitest) có ngưỡng ratchet và mock canvas | Testing | P2 | S | S5 | team đề xuất: S3 |
| TST-09 | Chuỗi cung ứng CI: dependabot gomod/npm và ghim công cụ | Testing | P2 | S | S3 |  |
| TST-10 | Fuzz test cho bề mặt parse (config, page token, approvals/manifest) | Testing | P2 | M | S6 | team đề xuất: S4 |
| TST-11 | Kiểm rò goroutine (goleak) cho jobs, notify, ratelimit | Testing | P3 | S-M | Backlog | team đề xuất: S5; chờ COR-11 (S6) |
| TST-12 | Giảm sleep mù và đo flake (test Go) | Testing | P3 | S-M | Backlog | team đề xuất: S5-S6 |
| TST-13 | Quy ước và `make test-ci` (TEST-05, TEST-07) | Testing | P3 | XS | Backlog | team đề xuất: S6 |
| DOCP-01 | Giải quyết spec.txt vs spec.md, sửa mọi link tới spec.txt | Documentation | P1 | S | S1 |  |
| DOCP-02 | Honest release status trong README/CHANGELOG/RELEASING (N-03 docs) | Documentation | P0 | XS | S1 | team đề xuất: S1 (chốt version sau ARC-07) |
| DOCP-03 | Sửa docs/ARCHITECTURE.md và các số liệu component | Documentation | P1 | S | S1 |  |
| DOCP-04 | Config reference sinh từ code + CI drift check (N-05 docs) | Documentation | P1 | M | S5 | team đề xuất: S3 (sau khi Core có registry key) |
| DOCP-05 | Một nguồn cho số/danh sách gói public (prose theo quyết định Architecture) | Documentation | P1 | XS-S | S1 | team đề xuất: S1 (cùng PR ARC-01) |
| DOCP-06 | Sửa runbook §2.2 (PAGE_TOKEN, recovery code) (N-09 docs) | Documentation | P1 | XS | S1 |  |
| DOCP-07 | Cấu trúc lại CHANGELOG [Unreleased] | Documentation | P1 | M (87 mục, cần đọc t | S3 | team đề xuất: S2 (cuối, freeze) |
| DOCP-08 | Governance files: SECURITY.md, CONTRIBUTING.md, CODE_OF_CONDUCT.md, LICENSE (placeholder + quyết định owner) | Documentation | P1 | S | S2 | team đề xuất: S2 (SECURITY/CONTRIBUTING); LICENSE chờ owner |
| DOCP-09 | Làm sạch rò rỉ nội bộ trong tài liệu người đọc (module-authoring ...) | Documentation | P1 | S | S2 | team đề xuất: S1-S2 |
| DOCP-10 | module-authoring.md thành guide tuần tự + dev loop + bảng module vs plugin (DX-05, DX-07, DX-08) | Documentation | P2 | M | Backlog | team đề xuất: S4 |
| DOCP-11 | UPGRADING.md / upgrade guide (DX-06) | Documentation | P1 | M | S4 | team đề xuất: S3 |
| DOCP-12 | Tách tài liệu nội bộ (progress/review-ext) và OpenAPI examples/English (phased) | Documentation | P2 | M (A) / L (B,C) | S6 (phase A); B/C backlog | team đề xuất: A: S2 · B: S4–S5 · C: S6+ |
| DOCP-13 | Docs-check trong CI (link, drift, no-internal-ID, no-duplicate-spec) | Documentation | P2 | S-M | S6 | team đề xuất: S3–S4 |
| DOCP-14 | Đồng bộ tài liệu machine_tx (PR #89) | Documentation | P2 | XS | S2 (a) · S5 (b) | tách 2 phần (Phần C3) |
| DOCP-15 | README cho gói npm, Helm chart, tools (DOC-08) | Documentation | P3 | S | Backlog | team đề xuất: S5 |
| DOCP-16 | Ghi chú nhỏ (P3, gói chung): README mismatch DOC-10, DOC-11 comment CLI trong code, DOC-09 tách getting-started | Documentation | P3 | XS–S | Backlog | team đề xuất: S6 |

## Phần B — Chi tiết task theo team (nguyên văn bản nháp)

> Bản nháp được viết song song. Các chỗ nhắc "Security team" hay "DevOps team" nghĩa là người review bảo mật hoặc người sở hữu CI/release. Hai vai trò này không phải team riêng trong kế hoạch ([MASTER_PLAN.md](MASTER_PLAN.md) §4). Mã kiểu "TST-xx", "CORE-xx" trong bản nháp đã được ánh xạ sang ID thật ở bảng Phần A và DEPENDENCIES.md.


### Architecture Team

#### ARC-01 Một nguồn sự thật cho danh sách gói public, có cột tầng (Tier)
- Nguồn: N-13 (API-02, ARCH-04 phần số gói) · CONFIRMED
- Mục tiêu: `apisurface_test.go` là nguồn duy nhất; tài liệu không còn con số cứng lệch; mỗi gói có Tier.
- Priority: P0 (điều kiện trước tag, 12 §7) · Effort: XS–S · Sprint đề xuất: S1
- File/khu vực sẽ sửa:
  - `go/internal/apisurface/apisurface_test.go` (đổi `public []string` → `[]struct{Path, Tier string}`; giữ nguyên 2 test cũ)
  - `go/internal/apisurface/docs_test.go` (mới): parse bảng gói trong `docs/guides/public-api.md`, so tập đường dẫn + Tier; nếu
    `docs/COMPATIBILITY.md`, `README.md`, `docs/guides/public-api.md` có cụm `N gói (Go )?public` thì N phải = `len(public)`
  - `docs/guides/public-api.md` — **chỉ** phần cấu trúc bảng (tiêu đề "(18)" → bỏ số, thêm cột Tier). Prose do Documentation team.
- Phụ thuộc: ARC-02 (định nghĩa Tier) — có thể cùng PR. Liên team: Documentation team sửa prose `COMPATIBILITY.md:88`,
  `README.md:41`, `docs/guides/module-authoring.md:9`, `docs/DECISIONS.md:89` **trong cùng PR hoặc ngay trước** (test mới sẽ đỏ
  nếu prose còn "16 gói").
- Song song được với: ARC-06, ARC-09, ARC-10. Không song song với: task Docs sửa `docs/guides/public-api.md`/`COMPATIBILITY.md`
  (cùng file) → gộp chung PR hoặc tuần tự (ARC-01 trước).
- Breaking change: No · Public API ảnh hưởng: none (chỉ test + docs)
- Migration DB: none
- Acceptance criteria:
  - `grep -rn "16 gói\|(18)" docs README.md` không còn khớp với danh sách gói Go public.
  - Xoá một dòng khỏi bảng `public-api.md` hoặc thêm gói vào `public` mà không cập nhật bảng → `go test ./go/internal/apisurface` đỏ với thông báo chỉ đúng file.
  - Mỗi mục trong `public` có Tier ∈ {`stable`, `experimental`, `test-support`}.
- Kế hoạch kiểm thử: unit `go/internal/apisurface/docs_test.go` (không cần DB) chạy trong job `test-go`; mutation thủ công trong PR: sửa bảng → đỏ, khôi phục → xanh (ghi vào mô tả PR).
- Rollback: revert PR (chỉ test + docs, không dữ liệu).
- Rủi ro & giảm thiểu: parse Markdown giòn → chỉ parse cột đầu (backtick path) của một bảng có anchor cố định `## Danh sách gói public`; thông báo lỗi nêu cách sửa.

#### ARC-02 Chính sách tầng Stable/Experimental/Test-support + đánh dấu human_tx/machine_tx là Experimental
- Nguồn: N-13 phần API (API-03), bằng chứng mới PR #89 · CONFIRMED (không nhãn) / LIKELY (rủi ro)
- Mục tiêu: trước tag, có lối thoát cho API chưa chín; human_tx/machine_tx không bị "đóng đinh" vào SemVer 1.x.
- Priority: P0 (trước tag) · Effort: S · Sprint đề xuất: S1
- Chính sách đề xuất (ghi trong ADR mới `docs/adr/ADR-api-stability-tiers.md`; Docs team đưa vào COMPATIBILITY):
  - `stable`: mặc định; mọi quy tắc "Thế nào là thay đổi phá vỡ" áp dụng.
  - `experimental`: cấp **symbol** (doc comment Go bắt đầu dòng `// Experimental:`; TSDoc `@experimental`) hoặc cấp gói (Tier
    trong ARC-01). Có thể đổi/xoá ở MINOR, phải ghi CHANGELOG mục "Experimental". Thoát tầng = PR xoá marker + ghi DECISIONS.
  - `test-support` (`testkit`, `testkit/contract`, `module/moduletest`): SemVer áp dụng cho hàm/kiểu export; fake có thể thêm
    method ở MINOR.
  - Đề xuất phân loại 4 gói "ngoài lời hứa": `platform/dataset` = stable (có consumer core `reporting/core_datasets.go` + inventory);
    `platform/upload` = stable (consumer `core/storage/service.go` + inventory); `platform/twophase` = **experimental** (một
    consumer duy nhất: `plugins/inventory/backend/attachments.go`); `module/moduletest` = test-support. → **Owner quyết** (Q1).
  - Symbol experimental ban đầu: `module.Human`, `HumanIntent` (+ kiểu liên quan), `Deps.Human`, `Capabilities.HumanTx`,
    `module.Machines`, `MachineIntent`, `MachineRef`, `EnrollmentIntent`, `EnrollmentRef`, `Deps.Machines`,
    `Capabilities.MachineTx`, `MachineOnly`, `TransactionalReplay`, `RouteSpec.Machine`, `RouteSpec.TransactionalReplay`,
    `Deps.CoreStats` (catalog đã `experimental`, `v2-open-decisions.md:145`).
- File/khu vực sẽ sửa: `go/module/machines.go`, `go/module/deps.go` (comment `Human`, `Machines`, `CoreStats` + kiểu Human),
  `go/module/router.go`, `go/module/plugin.go` (comment `HumanTx`, `MachineTx`); `go/internal/apisurface/experimental_test.go`
  (mới: quét doc comment bằng `go/parser`+`go/doc` trong các gói public, so với danh sách trong mục "Experimental" của
  `docs/guides/public-api.md`); `docs/adr/ADR-api-stability-tiers.md` (mới).
- Phụ thuộc: không. ARC-01, ARC-03, ARC-04, ARC-05 dựa vào định nghĩa này.
- Song song được với: ARC-06, ARC-09–12. Không song song với: bất kỳ task nào sửa `go/module/deps.go`, `router.go` (Core team
  nếu có thay đổi Deps/Router; ARC-05) → chỉ sửa comment, xung đột dễ giải nhưng nên merge sớm trong S1.
- Breaking change: No (chỉ comment) · Public API ảnh hưởng: none về chữ ký; cam kết SemVer được thu hẹp cho symbol experimental — chỉ hợp lệ **trước** tag đầu tiên.
- Migration DB: none
- Acceptance criteria:
  - Mỗi symbol trong danh sách trên có dòng `Experimental:` trong doc comment; `go doc github.com/hieunyit/webkit/go/module Machines` hiển thị.
  - Test đỏ khi thêm `// Experimental:` mà không liệt kê trong `public-api.md` hoặc ngược lại.
  - ADR có mục "Hậu quả" nêu điều kiện thoát tầng cho human_tx/machine_tx (khớp `human-transaction-authorization.md:73`).
- Kế hoạch kiểm thử: unit `experimental_test.go` (không DB), job `test-go`. Không có test hành vi vì không đổi code.
- Rollback: revert PR.
- Rủi ro & giảm thiểu: lạm dụng "experimental" để né cam kết → ADR quy định experimental tối đa 2 MINOR hoặc phải có issue theo dõi; danh sách hiện ra trong snapshot ARC-03 (tiền tố `[exp]`) nên reviewer thấy.

#### ARC-03 Gate chữ ký Go: snapshot bề mặt 20 gói public + phân loại thay đổi trong CI
- Nguồn: N-04 (API-01) · CONFIRMED · phương án nhẹ theo 12 §6
- Mục tiêu: mọi thay đổi chữ ký Go public hiện ra trong diff PR; thay đổi không tương thích làm CI đỏ trừ khi được duyệt tường minh.
- Priority: P0 (trước tag) · Effort: S–M · Sprint đề xuất: S1 (snapshot) → S2 (phân loại trong CI)
- Thiết kế (so sánh phương án):
  - (a) **Đề xuất:** test std-only trong `go/internal/apisurface` dùng `go/parser` + `go/types` (`importer.ForCompiler(fset,"source",nil)`)
    in mỗi object export một dòng ổn định: `func`, `var/const` (kèm kiểu), `type X struct` → mỗi field export một dòng
    `field X.F T` (theo tên, không theo thứ tự), `type I interface` → một dòng gồm method set đã sắp xếp, method của kiểu
    → mỗi method một dòng. Tiền tố `[exp]` cho symbol experimental (ARC-02), `[impl:framework]` cho interface do framework cài
    (ARC-05). Không phụ thuộc mới, không cần mạng, comment-only change không gây diff.
  - (b) `go doc -all` → file: rẻ nhất nhưng diff cả comment (nhiễu), không phân loại được. Dùng làm fallback nếu (a) vướng
    importer trong module mode (spike timebox 0,5 ngày).
  - (c) `apidiff`/`gorelease`: chính xác nhất, nhưng thêm dependency `golang.org/x/exp` và cần tag baseline — để sau tag (EC).
- File/khu vực sẽ sửa:
  - `go/internal/apisurface/surface_test.go` (mới), `go/internal/apisurface/testdata/api/*.txt` (mới, 20 file, sinh tự động)
  - `Makefile` (target `api-surface-update`: `WEBKIT_API_UPDATE=1 go test -run TestAPISurface ./go/internal/apisurface`)
  - `.github/workflows/ci.yml` job `api-breaking` (thêm step, **không thêm job** để giữ 13 job): so `testdata/api` với
    merge-base; dòng bị xoá/đổi không có tiền tố `[exp]` (và không phải `[impl:framework]` chỉ thêm method) → fail, trừ khi
    PR có nhãn `api-break-approved` **và** diff `docs/DECISIONS.md` có mục mới.
  - `tools/apisurface/classify.mjs` (mới, script Node không dependency, dùng chung cho Go và TS — ARC-04)
  - `.github/CODEOWNERS` (thêm `/go/internal/apisurface/ @hieunyit`)
- Phụ thuộc: ARC-01 (nguồn danh sách gói), ARC-02 (tiền tố `[exp]`), ARC-05 (tiền tố `[impl:framework]`) — S1 có thể ship snapshot
  không phân loại, S2 bật phân loại. Liên team: DevOps/Testing nếu đang sửa `ci.yml` job `api-breaking` (N-02 branch protection
  không đụng file này).
- Song song được với: ARC-04 (khác file trừ `classify.mjs` — ARC-03 tạo trước), ARC-06, ARC-09. Không song song với: task khác
  sửa `.github/workflows/ci.yml` cùng tuần → rebase; task Core sửa chữ ký `go/module` cùng lúc sẽ phải cập nhật snapshot (đó là mục đích).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria:
  - `go test ./go/internal/apisurface` đỏ khi snapshot lệch code, thông báo "run make api-surface-update".
  - PR thử nghiệm (không merge): đổi tham số một hàm `module.*` → job `api-breaking` đỏ; thêm hàm export mới → xanh (chỉ cần cập nhật snapshot); thêm method vào `module.Module` (user-implemented) → đỏ; thêm method vào `module.Machines` (`[exp]`) → xanh.
  - Đổi chỉ comment → không diff snapshot.
  - Snapshot tất định (chạy 2 lần cùng kết quả; không phụ thuộc GOOS ngoài linux/amd64 — ghi rõ build tags mặc định).
- Kế hoạch kiểm thử: unit golden test (`surface_test.go`) trong `test-go`; test cho `classify.mjs` bằng `node --test tools/apisurface/classify.test.mjs` với fixture diff (xoá, đổi, thêm, exp, impl:framework); chạy trong job `api-breaking`.
- Rollback: revert PR; hoặc tắt riêng step phân loại (để lại snapshot) nếu báo nhầm nhiều — không ảnh hưởng runtime.
- Rủi ro & giảm thiểu: `coreapi` là mã sinh 534+ symbol → snapshot lớn, thay đổi OpenAPI sinh diff kép; giảm thiểu: vẫn snapshot (là public) nhưng phân loại `api/coreapi` theo kết quả oasdiff (đã gate) — cho phép đổi khi oasdiff xanh. Báo nhầm do thứ tự field → in theo tên.

#### ARC-04 Gate bề mặt TypeScript cho 4 gói npm
- Nguồn: N-04 (API-01, API-05) · CONFIRMED
- Mục tiêu: thêm/đổi/xoá export của `@hieunyit/webkit-{core,ui,app,testkit}` hiện ra trong diff; xoá/đổi → CI đỏ trừ khi duyệt.
- Priority: P0 (trước tag) · Effort: S–M · Sprint đề xuất: S2
- Thiết kế: `web/scripts/api-surface.mjs` dùng TypeScript compiler API trên `packages/*/dist/index.d.ts` (sau `build:libs`):
  `checker.getExportsOfModule` → mỗi export một dòng `kind name: typeToString(...)` (props component in theo từng thuộc tính,
  đánh dấu optional/required); tôn trọng `@experimental` → `[exp]`. Không đổi `export *` (API-05) để tránh breaking — snapshot
  làm bề mặt hiển thị; thu hẹp export là việc riêng sau, cần deprecation.
- File/khu vực sẽ sửa: `web/scripts/api-surface.mjs` (mới), `web/api-surface/*.api.txt` (mới, 4 file), `web/package.json`
  (script `check:api-surface`, `update:api-surface`; thêm vào `verify`), `.github/workflows/ci.yml` job `test-web` (một dòng sau
  `npm run build`) và job `api-breaking` (gọi `tools/apisurface/classify.mjs` cho thư mục `web/api-surface`), `web/knip.json`
  nếu knip báo script mới.
- Phụ thuộc: ARC-03 (classify.mjs), ARC-02 (quy ước `@experimental`). Liên team: Performance team (N-20) sửa job `test-web`
  bundle gate cùng file/cùng job → **không song song**, merge tuần tự (đề xuất Perf trước hoặc gộp).
- Song song được với: ARC-05, ARC-06, ARC-09–12. Không song song với: N-20 (ci.yml `test-web`), ARC-03 (cùng `classify.mjs`, `api-breaking` step).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria:
  - `npm run check:api-surface` đỏ khi snapshot lệch `dist`, xanh khi khớp; tất định.
  - PR thử: xoá export khỏi `webkit-core` → `api-breaking` đỏ; đổi prop optional → required của một component `webkit-ui` → đỏ; thêm export → xanh.
  - Kích thước snapshot được ghi trong PR (ước lượng số dòng) để chấp nhận chi phí review.
- Kế hoạch kiểm thử: `node --test web/scripts/api-surface.test.mjs` với một gói fixture nhỏ (`web/scripts/__fixtures__/api-surface/`); chạy trong `test-web`.
- Rollback: revert PR; script độc lập, không ảnh hưởng build.
- Rủi ro & giảm thiểu: `typeToString` của kiểu suy luận rất dài (zod schema, `schema.d.ts` sinh) → cắt bằng `TypeFormatFlags.NoTruncation` + thay kiểu sinh từ OpenAPI bằng tên alias; nếu snapshot quá nhiễu, giới hạn ở tên export + kind (mức tối thiểu 06 đề xuất: `Object.keys(import(...))`) cho `schema.*`.

#### ARC-05 Chính sách tiến hoá interface public (additive) + phân loại mọi interface
- Nguồn: API-04 (LIKELY), DECISIONS:125 (`Router.Batch` đã từng phá implementer)
- Mục tiêu: thêm khả năng mà không phá người tự cài interface; quy tắc kiểm được bằng máy.
- Priority: P1 · Effort: S · Sprint đề xuất: S2
- Chính sách (ADR `docs/adr/ADR-interface-evolution.md`):
  - Mỗi interface export trong gói public thuộc đúng một loại:
    - **user-implemented** (`module.Module`, `module.Plugin`, `DatasetProvider`, `OrphanCollector`, `JobHandler`…): **không bao giờ**
      thêm method trong 1.x. Mở rộng bằng *optional interface* có tên, kiểm bằng type assertion tại một chỗ (mẫu hiện có:
      `module.Runner`, `ScopeBatchGetter`), có hằng/hàm helper `module.AsX(v) (X, bool)` nếu dùng nhiều nơi.
    - **framework-implemented** (`Router`, `Authz`, `Audit`, `Users`, `Jobs`, `Events`, `Storage`, `Human`, `Machines`, …): được
      thêm method ở MINOR; downstream không được tự cài, ngoại trừ qua fake của `moduletest`/`testkit` (framework cập nhật fake
      cùng PR). Ghi vào COMPATIBILITY (Docs team).
  - Struct: chỉ thêm field; field mới phải có zero value an toàn (giữ hành vi cũ).
  - Hàm: không đổi tham số; thêm biến thể `FooWith(opts)` hoặc functional option.
- File/khu vực sẽ sửa: `go/internal/apisurface/interfaces_test.go` (mới: liệt kê mọi interface export trong gói public, yêu cầu
  có mặt trong map `interfaceKind` — interface mới chưa phân loại → đỏ), map `interfaceKind` trong
  `go/internal/apisurface/apisurface_test.go` (hoặc file `kinds_test.go` cùng gói), `docs/adr/ADR-interface-evolution.md` (mới).
- Phụ thuộc: ARC-01 (danh sách gói). Cung cấp tiền tố `[impl:framework]` cho ARC-03.
- Song song được với: ARC-04, ARC-06, ARC-09–12. Không song song với: ARC-01/ARC-03 nếu cùng sửa `apisurface_test.go` → đặt map ở file riêng `kinds_test.go` để tránh xung đột.
- Breaking change: No · Public API ảnh hưởng: none (chính sách + test)
- Migration DB: none
- Acceptance criteria:
  - Mọi interface export trong 20 gói đã phân loại; thêm interface mới không phân loại → test đỏ.
  - ADR liệt kê ví dụ `Router.Batch` và cách đã nên làm (optional interface `BatchRouter`) — chỉ minh hoạ, **không** đổi `Router` hiện tại.
  - `moduletest` fake cho mọi interface framework-implemented mà plugin dùng phải biên dịch được với interface mới (đã có nhờ build).
- Kế hoạch kiểm thử: unit `interfaces_test.go` (không DB) trong `test-go`; ARC-03 PR thử thêm method vào interface user-implemented → đỏ.
- Rollback: revert PR.
- Rủi ro & giảm thiểu: phân loại sai một interface → review của owner trên PR (CODEOWNERS `/go/module/`, đã có).

#### ARC-06 Interface audit outcome/denied có tên, kiểm lúc Build (thay 9 type assertion vô danh)
- Nguồn: ARCH-02 · CONFIRMED (mẫu mã), Low
- Mục tiêu: một định nghĩa duy nhất; không còn đường "im lặng bỏ qua audit" khi `Deps.Audit` bị bọc.
- Priority: P1 (rẻ, chạm control an ninh; 12 xếp Low/P3 — nâng lên P1 vì là tiền đề ARC-11 và đụng cùng dòng với N-10) · Effort: S · Sprint đề xuất: S2
- Thiết kế (không thêm public API):
  - Gói mới `go/internal/platform/auditport`: `type OutcomeRecorder interface{ RecordOutcome(ctx, result string, e module.AuditEntry) error }`,
    `type DeniedRecorder interface{ RecordDenied(ctx, perm string, scope *module.ScopeRef) error }`, `func Outcome(a module.Audit) (OutcomeRecorder, bool)`, `func Denied(...)`.
  - `*audit.Service` có assertion biên dịch `var _ auditport.OutcomeRecorder = (*Service)(nil)`.
  - `webkit.App.Build`: nếu app có core audit component mà `Deps.Audit` không cài `OutcomeRecorder`/`DeniedRecorder` → `Build` trả lỗi
    (fail closed); nếu app không có audit component (app test tự lắp) → log Warn một lần.
  - Phương án thay thế (bị loại): gộp vào `module.Audit` → breaking cho người tự cài `Audit` (ARC-05: `Audit` framework-implemented
    nên về chính sách thì được, nhưng không cần thiết vì code plugin không gọi 2 method này).
- File/khu vực sẽ sửa: `go/internal/platform/auditport/auditport.go` + `auditport_test.go` (mới); `go/internal/core/audit/audit.go`
  (assertion); `go/webkit/serve.go:82,113`; `go/webkit/router.go:348,406`; `go/webkit/router_denied.go:17`; `go/webkit/build.go`
  (kiểm lúc Build); `go/internal/core/auth/human_tx.go:83`; `go/internal/core/auth/service.go:146`;
  `go/internal/core/sso/idtoken_audit.go:71`; `go/platform/batch/batch.go:633`.
- Phụ thuộc: không. Liên team: **Code Quality N-10** (nuốt lỗi `_ = rec.RecordOutcome(...)` ở cùng các dòng serve.go:85,116,
  router.go:351,409, router_denied.go:54, service.go:157, idtoken_audit.go:79, batch.go:672) → **xung đột file chắc chắn**.
  Đề xuất: ARC-06 merge trước (đổi cách lấy recorder), N-10 sau (xử lý lỗi trả về) — hoặc gộp một PR.
- Song song được với: ARC-01..05, ARC-09, ARC-12. Không song song với: N-10 (cùng dòng), ARC-11 (cùng `batch.go`), task Core sửa
  `auth/human_tx.go`/`auth/service.go`, `webkit/router.go`.
- Breaking change: No · Public API ảnh hưởng: none (gói internal; `platform/batch` chỉ đổi phần không export)
- Migration DB: none
- Acceptance criteria:
  - `grep -rn "Audit\.(interface" go --include=*.go | grep -v _test` = 0; `router_denied.go` dùng `auditport`.
  - Test: app với decorator `Audit` chỉ cài `InTx` + có core audit → `Build` trả lỗi nêu tên method thiếu.
  - Test: app không có audit component → Build thành công, có đúng 1 log Warn.
  - Toàn bộ test hiện có về `authz.permission_denied`, `human_tx` denied, login failure audit vẫn xanh.
- Kế hoạch kiểm thử: unit `go/internal/platform/auditport/auditport_test.go`; `go/webkit/build_audit_test.go` (mới, không DB nếu Build không cần DB — nếu cần thì `WEBKIT_TEST_DB`); integration hiện có `go/webkit/serve_test.go`, `go/internal/core/auth/human_tx_proofs_test.go`, `pluginiso/authorized_tx_test.go` (WEBKIT_TEST_DB) trong `test-go`.
- Rollback: revert PR (không dữ liệu). Nếu kiểm lúc Build gây lỗi khởi động ở một deployment → hạ xuống Warn bằng forward-fix nhỏ.
- Rủi ro & giảm thiểu: Build fail-closed làm app downstream tự bọc Audit không khởi động được → hiện chưa có downstream (chưa tag); ghi CHANGELOG.

#### ARC-07 Chính sách trạng thái phát hành (release-state) — ADR
- Nguồn: N-03 (OPS-01, OPS-02, OPS-13, DX-01, DX-02, API-06) · CONFIRMED
- Mục tiêu: một định nghĩa máy đọc được cho "đã/chưa phát hành", từ đó mọi nơi (CHANGELOG, Chart, package.json, scaffold, README,
  quy tắc sửa migration) suy ra cùng một sự thật. Team này chỉ quyết chính sách + gate; Docs team viết prose; Code Quality sửa scaffold.
- Priority: P0 (trước người dùng thứ hai) · Effort: S · Sprint đề xuất: S1
- Nội dung ADR `docs/adr/ADR-release-state.md`:
  1. **Nguồn sự thật:** "đã phát hành phiên bản X" ⇔ tồn tại git tag `vX` trên origin. Không có tag ⇒ trạng thái `unreleased`.
     Không thêm file trạng thái riêng (tránh nguồn thứ hai); gate đọc `git tag`.
  2. **Version "mục tiêu" khi unreleased** — hai phương án, owner chọn (Q2):
     - (A, đề xuất) Giữ số `1.0.0` trong Chart/package.json làm version mục tiêu; CHANGELOG **không** có mục có ngày cho version chưa
       tag: `## [1.0.0] - 2026-12-12` → gộp vào `## [Unreleased]` (tiêu đề phụ "dự kiến 1.0.0"). Ít churn nhất, không đụng changesets.
     - (B) Đổi mọi số thành pre-release `1.0.0-rc.N` cho tới khi tag. Trung thực hơn với công cụ (helm/npm), nhưng churn lớn
       (4 package.json + changesets `pre` mode + Chart + test đọc version).
  3. **Scaffold:** không bao giờ mặc định trỏ tới tag không tồn tại. Khi unreleased: bắt `--webkit-path` hoặc `--webkit-ref <commit>`
     với thông báo lỗi rõ (Code Quality team hiện thực ở `tools/create-webkit-app/index.mjs:24,120`).
  4. **Migration:** khi unreleased, được sửa migration tại chỗ **chỉ nếu** không có môi trường nào đã chạy nó (Q3 — cần owner xác
     nhận có deployment nội bộ nào đã áp `202612290505` chưa). Sau tag đầu tiên: mọi migration có trong tag là bất biến
     (checksum), chỉ thêm migration mới — nối với N-12 (expand-only lint, team khác).
  5. **Mốc nâng cấp trong COMPATIBILITY** ("schema của bản 1.0" = trước `202612201000_plugins.sql`) phải đổi thành "schema tại tag
     v1.0.0" khi tag tồn tại; trước đó gọi là "baseline nội bộ" (Docs team).
  6. **Gắn tag là quyết định owner** (brief (d)); ADR chỉ định nghĩa điều kiện tối thiểu: N-01, N-02, ARC-01..04, ARC-08 xanh.
- File/khu vực sẽ sửa: `docs/adr/ADR-release-state.md` (mới), `docs/DECISIONS.md` (một mục trỏ tới ADR).
- Phụ thuộc: không. Là đầu vào cho ARC-08, Code Quality (scaffold), Docs (CHANGELOG/README/COMPATIBILITY/RELEASING), team sở hữu N-12.
- Song song được với: tất cả ARC khác. Không song song với: task Docs sửa `docs/DECISIONS.md` cùng lúc (append-only, xung đột nhỏ).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria: ADR có Status, Context (dẫn chứng mục 2), Decision (chọn A hoặc B), Consequences; owner ghi "Accepted";
  mọi task phụ thuộc trích dẫn ADR.
- Kế hoạch kiểm thử: không có code; được kiểm gián tiếp bởi ARC-08.
- Rollback: chuyển Status → Superseded bằng ADR mới.
- Rủi ro & giảm thiểu: chọn B gây churn rộng và xung đột với changesets job → khuyến nghị A.

#### ARC-08 Release-consistency gate (tag ↔ Chart ↔ CHANGELOG ↔ package.json ↔ scaffold)
- Nguồn: N-03, OPS-02 · CONFIRMED
- Mục tiêu: không thể có lại trạng thái "1.0.0 đã phát hành" khi không có tag; không thể push tag lệch version.
- Priority: P0 (phần PR check) / P1 (phần tag check) · Effort: S · Sprint đề xuất: S2 (sau khi Docs/Code Quality làm số liệu trung thực, nếu không gate sẽ đỏ ngay)
- Thiết kế: `tools/release/check-release-state.mjs` (Node, không dependency), hai chế độ:
  - `--pr` (chạy trong job `changesets` có sẵn, luôn chạy chứ không chỉ khi chạm `web/packages`): đọc `Chart.yaml version/appVersion`,
    4 `web/packages/*/package.json` version, `tools/create-webkit-app/index.mjs` default, mục version có ngày trên cùng của
    `CHANGELOG.md`, `git tag -l 'v*'`. Quy tắc: 4 gói npm bằng nhau (fixed group); `appVersion` = version mục tiêu; nếu `vX` chưa
    có tag thì CHANGELOG không được có `## [X] - <ngày>` và scaffold không được mặc định `vX`/`^X`.
  - `--tag vX` (chạy trên `push: tags v*`, step đầu job `build-image` trước khi push image): tag = `appVersion` = npm version =
    mục CHANGELOG có ngày; thất bại thì không publish/ký image.
- File/khu vực sẽ sửa: `tools/release/check-release-state.mjs` + `tools/release/check-release-state.test.mjs` (mới);
  `.github/workflows/ci.yml` job `changesets` (thêm step, bỏ điều kiện `touched` cho step này) và job `build-image` (step đầu khi tag);
  `Makefile` (target `release-check`).
- Phụ thuộc: ARC-07 (Accepted). Liên team: Docs (CHANGELOG `[1.0.0]`), Code Quality (scaffold default) phải merge **trước hoặc cùng
  PR**, nếu không gate đỏ. DevOps/Testing nếu đang sửa job `build-image`/`changesets`.
- Song song được với: ARC-01..06, ARC-09–12. Không song song với: các PR khác sửa `ci.yml` jobs `changesets`/`build-image`; Docs sửa `CHANGELOG.md` mục 1.0.0.
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria:
  - Trên HEAD hiện tại (chưa sửa số liệu) `node tools/release/check-release-state.mjs --pr` **đỏ** với 2 lỗi (CHANGELOG có ngày, scaffold `v1.0.0`); sau PR Docs+CQ → xanh.
  - Test với fixture: tag v1.0.0 + Chart appVersion 1.0.1 → `--tag` đỏ; khớp → xanh.
  - Job `build-image` khi tag không push image nếu check đỏ (kiểm bằng `act`/dry-run hoặc đọc workflow trong review).
- Kế hoạch kiểm thử: `node --test tools/release/*.test.mjs` (fixture thư mục tạm, git init cục bộ) — thêm vào job `changesets` hoặc `plugin-scaffold`; review YAML bằng `actionlint` (job đã có).
- Rollback: revert PR hoặc xoá step; không ảnh hưởng runtime/dữ liệu.
- Rủi ro & giảm thiểu: gate dựa vào `git tag` → checkout phải `fetch-depth: 0` + `fetch-tags` (job `changesets` đã `fetch-depth: 0`).

#### ARC-09 Đối chiếu quyết định quyền Go ↔ SQL (human_require, machine_require) bằng test ma trận
- Nguồn: N-22 (ARCH-05 phần LIKELY) · LIKELY, nay rộng hơn vì machine_tx (PR #89)
- Mục tiêu: không đổi kiến trúc; khoá tương đương (hoặc khác biệt có chủ đích) giữa RBAC Go và hàm SQL bằng test, để thay đổi RBAC
  (scope kế thừa mới, quy tắc super_admin, global_only…) không âm thầm làm lệch cổng giao dịch.
- Priority: P1 (12 xếp P2; nâng vì (i) giờ có 3 bản logic, (ii) PR #89 cần 15 commit review với nhiều sửa an ninh H-A/M-A ⇒ vùng dễ lỗi,
  (iii) tài liệu tự đặt "experimental tới khi đủ test", `human-transaction-authorization.md:73`) · Effort: M · Sprint đề xuất: S3
- Đánh giá phương án:
  - (a) **Đề xuất:** test ma trận cùng fixture → so `Authz.Check` (Go) với kết quả `core_api.human_require`; với machine: bảng khác biệt
    có chủ đích (chỉ binding đúng scope của service account, không global, không super_admin, không group, permission phải
    `<plugin>:runner` và không `is_global_only`) được viết thành test khẳng định *cả hai chiều* (Go cho phép nhưng SQL từ chối ở đúng
    các ô đã ghi).
  - (b) Một nguồn: hàm SQL chung `core.subject_has_permission(...)` dùng cho cả truy vấn sqlc RBAC và `human_require`. Loại bỏ trùng
    lặp thật, nhưng phải viết lại `human_require` (định nghĩa lần 4) và đổi thứ tự khoá `FOR SHARE` → rủi ro deadlock/hồi quy; sqlc
    queries hiện không khoá. Chi phí L, rủi ro Trung bình–Cao. **Không làm bây giờ**; xét lại khi RBAC đổi mô hình scope.
  - (c) Sinh SQL từ Go: không khả thi hợp lý (plpgsql có lock semantics).
- File/khu vực sẽ sửa: `go/internal/platform/pluginiso/authz_parity_test.go` (mới, `WEBKIT_TEST_DB`); có thể thêm helper fixture vào
  `go/internal/platform/pluginiso/*_test.go` hiện có (không sửa); `docs/architecture/human-transaction-authorization.md` thêm bảng
  "Go vs SQL decision table" (phối hợp Docs team — bảng do team này viết vì là hợp đồng).
- Phụ thuộc: liên team **Testing team (N-14 cách ly DB test)** nên xong trước để test DB mới không chạm guard DROP; không bắt buộc.
- Song song được với: ARC-01..08, ARC-10–12. Không song song với: task Core/Security sửa migration machine_tx/human_tx hoặc `auth/human_tx.go`, `auth/machine_tx.go` (fixture sẽ phải đổi theo).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none (chỉ test)
- Acceptance criteria:
  - Ma trận tối thiểu (human): binding user global / đúng scope / scope khác; binding qua group; group membership hết hạn; binding hết
    hạn; super_admin; permission `is_global_only` + scope; permission của module khác; user không active; session không active
    (chỉ SQL). Mỗi ô: Go và SQL cùng quyết định, hoặc ô nằm trong bảng khác biệt có chủ đích.
  - Machine: mỗi khác biệt trong bảng có một test khẳng định.
  - Cố ý làm lệch (ví dụ sửa tạm query Go bỏ kiểm `expires_at`) → test đỏ (ghi vào PR).
- Kế hoạch kiểm thử: integration `WEBKIT_TEST_DB` trong job `test-go` (job đã có Postgres service). Chạy `-race` không bắt buộc.
- Rollback: revert PR (chỉ test).
- Rủi ro & giảm thiểu: test DB chậm → dùng một fixture schema chung, sub-test bảng; flaky do khoá → không chạy song song sub-test chạm cùng user.

#### ARC-10 Test allowlist import core↔core và public→internal/core
- Nguồn: N-18 (ARCH-01) · CONFIRMED (hiện trạng)
- Mục tiêu: khoá DAG hiện tại (20 cạnh); cạnh mới là quyết định có chủ đích; gói public không import `internal/core/*` (trừ ngoại lệ
  đang tồn tại, có hạn).
- Priority: P2 (12: P3; rẻ, chặn trôi dần ngay trước giai đoạn nhiều agent sửa song song) · Effort: S · Sprint đề xuất: S3
- Thiết kế: std-only `go/parser` `ImportsOnly` (mẫu `go/webkit/evil_plugin_test.go:225`). Chọn test thay `depguard` vì: thông báo lỗi tuỳ
  biến, cùng kiểu `apisurface`, không phụ thuộc phiên bản golangci; `depguard` là phương án thay thế rẻ tương đương.
- File/khu vực sẽ sửa: `go/internal/apisurface/coreimports_test.go` (mới) với map `allowedCoreEdges` (20 cạnh ở mục 2) và
  `allowedPublicToCore = {"platform/batch": {"audit"}}` (đánh dấu TODO → ARC-11); quy tắc: `go/module/**` không import
  `go/internal/core/**`.
- Phụ thuộc: không (ARC-11 sẽ xoá ngoại lệ). Liên team: Core team thêm cạnh mới khi sửa N-05/N-06/N-07 → phải cập nhật allowlist (cố ý).
- Song song được với: mọi task. Không song song với: ARC-11 (sửa cùng allowlist — tuần tự ARC-10 → ARC-11).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria: thêm import giả `core/search → core/iam` → đỏ với thông báo chỉ cách cập nhật; HEAD xanh; cạnh trong allowlist
  không còn tồn tại → đỏ (giữ allowlist chính xác).
- Kế hoạch kiểm thử: unit, không DB, job `test-go`.
- Rollback: revert PR.
- Rủi ro & giảm thiểu: ma sát khi Core team thêm cạnh hợp lệ → thông báo lỗi nêu rõ "thêm vào allowlist + 1 dòng lý do".

#### ARC-11 Bỏ import `platform/batch → internal/core/audit`
- Nguồn: N-18 (ARCH-01) · CONFIRMED
- Mục tiêu: gói public chỉ dựa vào `go/module` + `go/internal/platform/*`; `audit` không còn là shared kernel ngầm.
- Priority: P3 · Effort: S · Sprint đề xuất: S4
- Thiết kế: chuyển `WithBatchID`, `Deferred` (+ `Len/Truncate/Flush`), `WithDeferred` và context key sang
  `go/internal/platform/auditctx` (mới); `core/audit` dùng lại từ đó (giữ alias/forwarder trong `core/audit` để không phải sửa các
  core component khác trong cùng PR).
- File/khu vực sẽ sửa: `go/internal/platform/auditctx/auditctx.go` (+ test), `go/internal/core/audit/audit.go:60-110`,
  `go/platform/batch/batch.go:56,447-449,658`, `go/internal/apisurface/coreimports_test.go` (xoá ngoại lệ).
- Phụ thuộc: ARC-10, ARC-06 (cùng `batch.go`; ARC-06 trước).
- Song song được với: ARC-07..09, ARC-12. Không song song với: ARC-06, ARC-10, N-10 (`audit.go`, `batch.go`), task Perf chạm `audit.go`.
- Breaking change: No · Public API ảnh hưởng: none (`platform/batch` không export các symbol này; ARC-03 snapshot không đổi — là AC)
- Migration DB: none
- Acceptance criteria: `grep internal/core go/platform -r --include=*.go | grep -v _test` = 0; snapshot ARC-03 không đổi; test batch
  (audit chain, all_or_nothing rollback giữ entry denied) xanh.
- Kế hoạch kiểm thử: test hiện có của `go/platform/batch` và `go/internal/core/audit` (WEBKIT_TEST_DB) trong `test-go`; unit `auditctx_test.go`.
- Rollback: revert PR.
- Rủi ro & giảm thiểu: thay đổi thứ tự lấy head của audit chain → giữ nguyên logic, chỉ di chuyển; review diff thuần di chuyển.

#### ARC-12 Bản đồ sở hữu bảng `core.*` có kiểm bằng máy (tuỳ chọn mức 2)
- Nguồn: N-18 (ARCH-01) · CONFIRMED (không có tài liệu), Low
- Mục tiêu: biết ai đọc/ghi `core.users/sessions/role_bindings…` trước khi đổi schema; bảng mới phải có chủ.
- Priority: P3 · Effort: S (mức 1) / M (mức 2) · Sprint đề xuất: S5
- Thiết kế: mức 1 — `go/internal/migrations/core/ownership.yaml` (bảng → component chủ, danh sách writer được phép: privacy erasure,
  jobs retention, sso SCIM, rbac/jobs `DELETE core.sessions`) + test: mọi `CREATE TABLE core.<t>` trong migration có mục ownership.
  Mức 2 — test quét `go/internal/core/*/queries/*.sql` và SQL nội tuyến cho `INSERT|UPDATE|DELETE ... core.<t>` ngoài chủ và allowlist.
  Tài liệu `docs/architecture/core-table-ownership.md` sinh/trỏ về YAML (Docs team viết lời dẫn).
- File/khu vực sẽ sửa: `go/internal/migrations/core/ownership.yaml` (mới), `go/internal/apisurface/tableowner_test.go` (mới) hoặc đặt
  trong `go/internal/migrations` nếu có gói test sẵn; `docs/architecture/core-table-ownership.md` (mới).
- Phụ thuộc: ARC-10 (cùng kiểu). Liên team: bất kỳ migration mới (N-06, N-12, Core) phải thêm dòng ownership → đặt sau S3 để không cản P0/P1.
- Song song được với: mọi task trừ PR thêm migration cùng tuần (xung đột nhẹ ở YAML).
- Breaking change: No · Public API ảnh hưởng: none · Migration DB: none
- Acceptance criteria: 81 bảng có chủ; migration mới tạo bảng không có ownership → đỏ; (mức 2) thêm `DELETE FROM core.users` vào queries của `search` → đỏ.
- Kế hoạch kiểm thử: unit, không DB (parse file), `test-go`.
- Rollback: revert PR.
- Rủi ro & giảm thiểu: heuristic SQL nhiễu (42/81 có nhiễu từ tên setting) → mức 2 chỉ bắt câu ghi, bỏ qua đọc.


### Core Framework Team

#### COR-01 anonymize-copy xoá đủ credential/PII và gọi AnonymizeProvider
- Nguồn: N-01 / SEC-01 · CONFIRMED High
- Mục tiêu: `webkit anonymize-copy` trên bản sao DB không để lại password hash, MFA, recovery code, link một lần, thiết bị, token API/SCIM/service-account, email trong identities/import/export, credential machine_tx; gọi hook ẩn danh của module và plugin; mọi thứ trong một transaction core, plugin chạy trên pool riêng và lỗi thì báo, không báo thành công giả.
- Priority: P0 · Effort: M · Sprint đề xuất: S1
- File/khu vực sẽ sửa:
  - go/internal/core/privacy/privacy.go (AnonymizeCopy, AnonymizeCopyStats thêm trường, giữ chữ ký `AnonymizeCopy(ctx, pool)` nguyên và thêm hàm mới `AnonymizeCopyWith(ctx, pool, Options)` nhận hook module/plugin)
  - go/internal/core/privacy/queries/privacy.sql + regenerate go/internal/core/privacy/store/privacy.sql.go (sqlc)
  - go/webkit/cli.go (cliAnonymize :160-168 truyền provider; in thêm số liệu), go/webkit/plugin_iso.go (:30 tái dùng `JobAnonymizePlugin`/pool plugin)
  - go/internal/core/privacy/{b2_test,privacy_test}.go (+ file test mới `anonymize_copy_full_test.go`)
  - docs: phần nội dung cho Documentation (hướng dẫn staging); không sửa docs trong task này.
- Chi tiết bảng cần xử lý (đã xác nhận từ migration 202612010002_auth.sql, 007_dataio, 202612111850, 202612290400, 202612290505):
  - `core.users.password_hash` -> đặt hash không dùng được (chuỗi không phải hash hợp lệ), `locked`/status giữ nguyên hoặc `disabled` tuỳ owner (xem câu hỏi); `core.mfa_factors`, `core.recovery_codes`, `core.known_devices`, `core.password_resets`, `core.invitations`, `core.email_changes`: DELETE.
  - `core.identities.email_at_link` (và `subject` nếu chứa email/ID IdP): ghi đè; hoặc DELETE identities (đơn giản nhất, nhưng staging mất SSO link; chọn scrub để giữ quan hệ).
  - `core.api_tokens`, `core.scim_tokens`: DELETE (hoặc revoke + xoá hash). `core.service_accounts`: xoá secret/hash nếu có cột; `core.service_account_controllers`: kiểm tra cột PII.
  - `core.import_rows` (dữ liệu hàng import có email), `core.exports`, `core.exports_chunks`: DELETE hoặc scrub payload; storage_objects trỏ tới export: ghi chú không xoá object ở bucket (ngoài DB copy).
  - **PR #89**: `core.machine_credentials` (token_hash, certificate_hash): UPDATE revoked_at = now() và xoá hash không thể (cột NOT NULL UNIQUE) -> DELETE hàng; `core.machine_tx_proofs`, `core.human_tx_proofs`: DELETE.
  - Hook: truyền `Extensions.Anonymize` của core module (`module.AnonymizeProvider` trong go/module/ext.go:24) và plugin (qua `JobAnonymizePlugin` trên pool plugin, vì bảng của plugin thuộc role plugin). Với copy: iterate mọi user đã đổi thành staging và gọi `AnonymizeProvider` per-user, hoặc thêm interface tuỳ chọn `module.BulkAnonymizer` (additive, tuỳ chọn, type-assert) - ưu tiên per-user để không đổi public API.
  - Lưu ý FK/cascade: DELETE nhiều bảng liên quan; thứ tự trong cùng tx; dùng bảng danh sách tường minh thay vì TRUNCATE CASCADE.
- Phụ thuộc: không phụ thuộc task khác trong team. Cross-team: cần Testing cung cấp cách ly DB (TST-xx) để test integration chạy sạch; trong lúc chờ chạy test với DB `WEBKIT_TEST_DB` dùng schema riêng. COR-02 (guard test) phụ thuộc COR-01 danh sách.
- Song song được với: COR-03, COR-04, COR-05, COR-06, COR-09 (khác file). Không song song với COR-02 (cùng file test/khu vực privacy), với bất kỳ task Testing nào đụng `go/internal/core/privacy/*_test.go`.
- Breaking change: No. Hành vi `anonymize-copy` mạnh hơn (đúng mục đích); chữ ký `AnonymizeCopy` giữ nguyên. Public API ảnh hưởng: none (package internal); nếu thêm `module.BulkAnonymizer` thì là additive trong `go/module` (cập nhật apisurface golden; tránh nếu có thể).
- Migration DB: none (DML trong lệnh CLI, không cần migration). Có thể cần migration nếu muốn thêm cột `anonymized_at` ở bảng khác: không cần.
- Acceptance criteria:
  - Sau `AnonymizeCopy` trên DB seed đầy đủ: `SELECT count(*)` = 0 cho mfa_factors, recovery_codes, known_devices, password_resets, invitations, email_changes, api_tokens, scim_tokens, machine_credentials, machine_tx_proofs, human_tx_proofs, import_rows, exports_chunks; `users.password_hash` không còn giá trị gốc; không còn chuỗi email gốc ở bất kỳ cột text nào của schema `core` (test quét toàn bộ cột text/jsonb).
  - AnonymizeProvider của module và plugin có đăng ký được gọi cho mọi user; lỗi plugin làm lệnh thoát khác 0 và in rõ plugin nào; lỗi core rollback toàn bộ (giữ hành vi B2.3).
  - Chạy lần 2 idempotent (không lỗi).
  - Không còn thông tin đăng nhập nào dùng được để đăng nhập vào bản copy bằng mật khẩu/MFA/token gốc.
- Kế hoạch kiểm thử: integration (WEBKIT_TEST_DB) `go/internal/core/privacy/anonymize_copy_full_test.go` seed mọi bảng liệt kê rồi kiểm; mở rộng `personal_data_providers_test.go` (provider được gọi), `notice_gate_scrub_test.go` (rollback); unit cho thứ tự tx. Chạy CI jobs go-test/integration. Cần WEBKIT_TEST_DB: tất cả test mới ở đây.
- Rollback: revert PR (lệnh CLI offline, không ảnh hưởng runtime). Nếu lệnh đã chạy trên copy: copy chỉ dùng cho staging, xoá và tạo lại từ dump; không có rollback dữ liệu (cố ý, trong tx một lần).
- Rủi ro & giảm thiểu: (1) bỏ sót bảng mới trong tương lai -> COR-02. (2) xoá nhầm trên production: giữ guard hiện có của cliAnonymize (đọc `cli.go:160-175`, kiểm `deploy_env`), thêm test từ chối khi `deploy_env=production` nếu chưa có. (3) FK ON DELETE ảnh hưởng bảng khác: test với seed đầy đủ.

#### COR-02 Guard chống tái phát: test kiểm danh mục bảng/cột nhạy cảm của anonymize-copy
- Nguồn: N-01 (tái phát) · CONFIRMED (đề xuất của team)
- Mục tiêu: một test fail khi migration mới thêm bảng/cột chứa credential/PII mà không có trong danh sách xử lý hoặc danh sách "đã xét, không nhạy cảm".
- Priority: P0 (cùng sprint với COR-01, vì machine_tx đã bỏ sót một lần) · Effort: S · Sprint: S1 (sau COR-01)
- File: go/internal/core/privacy/anonymize_catalog_test.go (mới), go/internal/core/privacy/anonymize_catalog.yaml hoặc map trong test (mới)
- Phụ thuộc: COR-01. Cross-team: Testing (WEBKIT_TEST_DB isolation).
- Song song: không song song với COR-01 (cùng khu vực). Song song được các task khác.
- Breaking: No · API: none · Migration: none
- Acceptance criteria: test duyệt `information_schema.columns` của schema `core`; mọi cột khớp mẫu (`*hash*`, `*token*`, `*secret*`, `*email*`, `*ip*`, `*phone*`, `*key_material*`, `*credential*`) phải nằm trong allowlist có chú thích `handled-by: <query>` hoặc `reviewed-not-sensitive: <lý do>`. Thêm cột mới không có trong danh sách -> test đỏ.
- Kiểm thử: integration (WEBKIT_TEST_DB); chạy trong CI go integration job.
- Rollback: revert PR (chỉ test).
- Rủi ro: allowlist ồn (nhiều false positive) -> bắt đầu bằng mẫu hẹp, mở rộng dần; không dùng skip ẩn.

#### COR-03 Maintenance mode không khoá đăng nhập super admin + CLI tắt
- Nguồn: N-07 / CORE-03 · CONFIRMED Medium
- Mục tiêu: khi `core.maintenance` bật, super admin chưa có phiên vẫn đăng nhập được; có lệnh CLI `webkit maintenance off|on|status` để thoát khỏi tình huống khoá.
- Priority: P1 · Effort: S · Sprint: S2
- File:
  - go/internal/platform/middleware/middleware.go (Maintenance :526-543; thêm allowlist đường dẫn xác thực)
  - go/webkit/serve.go (:71-73 truyền predicate/allowlist), go/webkit/cli.go (:22 `commands` const + switch; thêm `cliMaintenance`)
  - go/internal/core/settings/settings.go (:434, đọc/ghi `core.maintenance` từ CLI), go/internal/core/system/system.go (:326 banner)
  - go/internal/platform/middleware/middleware_test.go hoặc test hiện có cho Maintenance; go/webkit/cli_test.go (mới hoặc mở rộng)
- Thiết kế: (a) đường dẫn pre-auth được miễn: `POST /api/v1/auth/login`, `/auth/mfa/*`, `/auth/refresh|logout`, SSO callback; kèm kiểm sau xác thực: nếu maintenance bật và user không phải Super thì login vẫn thành công nhưng chỉ đọc (do middleware sau auth tiếp tục chặn ghi) HOẶC từ chối login của non-super với 503 `is_maintenance` sau khi xác thực mật khẩu (tránh lộ user enumeration: chỉ làm sau khi mật khẩu đúng). Chọn phương án (a-1): miễn đường dẫn auth, để mọi chặn ghi tiếp theo xử lý (đơn giản, không đổi hợp đồng API). (b) CLI ghi trực tiếp vào settings bằng pool (không cần HTTP). (c) Xác nhận route machine/`human_tx` mới của PR #89 hoạt động hợp lý: machine proof là pre-auth theo cơ chế riêng, kiểm thử bổ sung.
- Phụ thuộc: không. Cross-team: Documentation cập nhật runbook (thêm lệnh CLI) - cung cấp cú pháp cho họ.
- Song song: song song được với COR-01, 02, 04, 05, 06. Không song song với COR-13 (cùng middleware.go) và task nào đụng `webkit/cli.go` (COR-01, COR-09: dễ conflict cấu trúc switch; xếp COR-09 trước hoặc rebase).
- Breaking: No (thêm lệnh CLI; một số đường dẫn auth thôi bị 503). Public API: none; OpenAPI không đổi.
- Migration: none.
- Acceptance:
  - Bật maintenance, chưa có session: `POST /auth/login` (và MFA verify) trả 200 cho super admin; API ghi khác của non-super vẫn trả 503 `is_maintenance: true`.
  - `webkit maintenance off` tắt được khi API không đăng nhập được; `status` in trạng thái.
  - Lệnh sai quyền DB hoặc DB không lên: exit != 0 + thông điệp rõ.
- Kiểm thử: unit cho `Maintenance` (bảng cases đường dẫn x actor), integration (WEBKIT_TEST_DB) cho CLI + settings; e2e Playwright tuỳ chọn: đăng nhập khi maintenance bật (thuộc Testing, tham chiếu).
- Rollback: revert PR; cấu hình khẩn cấp: sửa trực tiếp `core.settings` hoặc `WEBKIT_` env nếu có. Không dữ liệu bị đổi.
- Rủi ro: miễn quá rộng cho phép ghi pre-auth trong lúc maintenance (login tạo session/ghi login_events) - chấp nhận và ghi trong ADR ngắn; giữ danh sách miễn là allowlist tường minh, có test.

#### COR-04 Job khoá user không hoạt động: cảnh báo trước, đánh dấu và gửi nguyên tử, log lỗi
- Nguồn: N-06 · CONFIRMED Medium
- Mục tiêu: chỉ khoá user đã được cảnh báo >= 7 ngày (hoặc cửa sổ hợp lệ) trước; mark + gửi thông báo trong cùng transaction; lỗi gửi được log và retry lần chạy sau.
- Priority: P1 · Effort: S · Sprint: S2
- File:
  - go/internal/core/iam/service.go (~:365-420; khối warn và khối lock)
  - go/internal/core/iam/queries/users.sql (:148-154: `ListInactiveLockCandidates` thêm `inactive_warned_at IS NOT NULL AND inactive_warned_at <= @now - interval '7 days'`; `MarkInactiveWarned`) + regenerate go/internal/core/iam/store/*.go
  - test: go/internal/core/iam/ (test inactivity hiện có - tìm bằng `grep -l ListInactiveLockCandidates`), file mới `inactive_lock_test.go`
- Thiết kế: warn trong `withTx`: `Send` trước hoặc cùng tx với `MarkInactiveWarned`; nếu Send lỗi, rollback tx và log `Warn` (không nuốt `_ =`). Với `days <= 7` không có cửa sổ cảnh báo: định nghĩa `warnWindow = min(7, days-1)`; nếu `days == 1`, khoá thẳng (ghi chú) - chờ owner quyết định (câu hỏi Q2). Reset `inactive_warned_at` khi user đăng nhập lại (đã có điều kiện `< @cutoff`; kiểm tra).
- Phụ thuộc: không. Song song: được với mọi COR task khác. Không song song với task khác đụng `iam/service.go` hoặc `users.sql` (không có trong team; báo Architecture/Code Quality nếu họ tách `iam/service.go`).
- Breaking: Có thay đổi hành vi nhưng là sửa lỗi: user không còn bị khoá đột ngột. Không đổi API. Migration: none (dùng cột `inactive_warned_at` sẵn có).
- Acceptance:
  - User đủ điều kiện khoá nhưng `inactive_warned_at IS NULL` -> không bị khoá, được cảnh báo ở lần chạy đó.
  - Send lỗi -> `inactive_warned_at` vẫn NULL, có log level warn kèm user_id, lần chạy sau thử lại.
  - Break-glass và last-super-admin giữ nguyên miễn trừ.
  - Thời gian giữa cảnh báo và khoá >= cửa sổ.
- Kiểm thử: integration (WEBKIT_TEST_DB) dùng `s.now` giả để tiến thời gian; unit cho Notify lỗi; mở rộng test IAM hiện có.
- Rollback: revert PR (query + logic). Dữ liệu: `inactive_warned_at` chỉ thêm thông tin, an toàn. Feature flag không cần.
- Rủi ro: user đang ở trạng thái "đã đủ ngày" ngay sau deploy sẽ được cảnh báo rồi mới khoá sau 7 ngày (chậm hơn kỳ vọng nhưng đúng); thông báo cho Documentation/changelog.

#### COR-05 PAGE_TOKEN: độ dài tối thiểu và nhất quán giữa config và storage
- Nguồn: N-09 / SEC-03, SEC-04 · CONFIRMED Medium
- Mục tiêu: `keys.page_token` phải >= 32 byte (hoặc base64/hex giải mã >= 32 byte) ở production, cảnh báo ở non-prod khi đặt giá trị yếu; `downloadKey()` dùng cùng giá trị đã validate; rotation: bàn giao dữ kiện cho Documentation.
- Priority: P1 · Effort: S · Sprint: S2
- File: go/platform/config/config.go (:146, :345, :546-548 trong Validate), go/webkit/storage.go (:52-60 downloadKey; nên nhận key từ config thay vì `os.Getenv`), go/platform/pagination/offset.go (:27-33, kiểm xem có dùng `WEBKIT_KEYS_PAGE_TOKEN`), test: go/platform/config/config_test.go (hoặc file `pool_keys_test.go` hiện có), go/webkit/storage test.
- Phụ thuộc: COR-07 (cùng config.go, xếp COR-05 trước hoặc gộp commit cẩn thận). Cross-team: Documentation (runbook rotation).
- Song song: song song được với COR-01..04, 06, 09. Không song song với COR-07, COR-08, COR-14 (cùng config.go).
- Breaking: Có thể (deployment dùng token ngắn sẽ thất bại khởi động ở production). Đường additive: giai đoạn 1 (release này) chỉ `Warn` khi < 32 byte, kể cả production; giai đoạn 2 (release sau, hoặc khi `config.strict=true`, COR-08) mới lỗi. Production hiện tại của owner là nội bộ: xác nhận độ dài thật (Q4).
- Migration: none. Public API: none (config key đã có).
- Facts cho Documentation (runbook, docs/runbook.md:107 hiện nói "chỉ thêm phiên bản mới" - sai cho PAGE_TOKEN):
  - `WEBKIT_KEYS_PAGE_TOKEN` là chuỗi đơn, không phải keyring; `downloadKey()` = HMAC-SHA256(secret, "webkit/storage/download/v1"); đổi giá trị làm mọi presigned download link đang sống (TTL <= 1h) vô hiệu ngay (không có giai đoạn song song), và page_token phân trang hiện có hết hiệu lực. Không cần `rotate-keys`. Đổi khi không có người đang tải file lớn. Khi rỗng ở non-prod, key là ngẫu nhiên theo process, nên multi-replica phải đặt.
  - Mất recovery code do xoay là thiết kế có chủ đích (chỉ áp dụng cho khoá TOTP, không phải PAGE_TOKEN): runbook cần nêu rõ khác biệt.
- Acceptance: production + token 8 byte -> Validate lỗi (sau giai đoạn 2) hoặc warn có tên khoá (giai đoạn 1); 32 byte pass; downloadKey và config dùng cùng nguồn; test không còn đọc `os.Getenv` trực tiếp trong `downloadKey` hoặc có test chứng minh tương đương.
- Kiểm thử: unit (không cần DB) config tests; unit storage sign/verify. Không cần WEBKIT_TEST_DB.
- Rollback: revert PR; hoặc đặt cờ cấu hình `keys.page_token_min_len=0` (opt-out tạm; giá trị mặc định 32) - thêm nếu owner cần.
- Rủi ro: lộ nội dung secret trong thông điệp lỗi -> chỉ in độ dài, không in giá trị; test kiểm tra thông điệp không chứa secret.

#### COR-06 Va chạm tiền tố env giữa plugin (`inv` vs `inv_x`)
- Nguồn: N-11 / SEC-02 · CONFIRMED Medium
- Mục tiêu: plugin không đọc được secret của plugin khác có id bắt đầu bằng id của nó + `_`; phát hiện sớm khi cài/khởi động; có đường chuyển cho plugin hiện có.
- Priority: P1 · Effort: S · Sprint: S3
- File: go/module/plugin.go (:232 `pluginIDRe`, :430-435 kiểm secret; thêm hàm kiểm "ambiguous" nhận danh sách id đã đăng ký), go/internal/platform/pluginiso/secrets.go (Get :22-40) và go/internal/platform/pluginiso/names.go (EnvPrefix :34), nơi đăng ký plugin (tìm `grep -rn "Secrets{" go/webkit go/internal/plugins`; ví dụ go/webkit/plugins.go, go/internal/plugins/caps.go), tools/webkit-plugin/lib/ (validate manifest phía CLI, nếu có kiểm secret), tests: go/module/plugin_test.go, go/internal/platform/pluginiso/*_test.go.
- Thiết kế (additive, 3 bước):
  1. Phát hiện: khi đăng ký bộ plugin (registry), với mọi cặp (A, B) mà `B` bắt đầu bằng `A + "_"`: log `Error`-level cảnh báo "plugin ids are prefix-ambiguous for env secrets" và từ chối khai secret của A mà phần sau prefix bắt đầu bằng `B_suffix` (tức secret `WEBKIT_PLUGIN_<A>_<B-suffix>_*` thuộc không gian của B). Đây là kiểm theo tập plugin đang cài, không đổi regex id.
  2. `Secrets.Get`: từ chối tên nằm trong prefix của plugin dài hơn đang đăng ký (cần callback `OwnerOf(fullName)`), trả `ErrSecretNotDeclared`. Plugin id không lồng nhau không bị ảnh hưởng.
  3. Về sau (major): đổi quy ước sang delimiter không thể nhầm (ví dụ `WEBKIT_PLUGIN_<ID>__<NAME>`) với alias đọc cả hai trong 1-2 phiên bản; ghi vào ADR, chưa làm trong kế hoạch này.
- Phụ thuộc: không. Song song: song song được với COR-01..05. Không song song với task đụng `go/module/plugin.go`/`go/module/router.go` (COR-12 thêm route option; xếp COR-12 sau COR-06) và với task Architecture/Code Quality nếu tách plugin.go.
- Breaking: Có thể với plugin tự khai secret chéo (không có trong repo: `plugins/*` kiểm bằng test quét). Public API ảnh hưởng: `module.ValidateManifest`-tương đương (nếu export) và `module.SecretReader` hành vi lỗi; ghi vào apisurface golden nếu thêm hàm export. Không đổi regex id (tránh phá plugin đã đặt tên).
- Migration DB: none.
- Acceptance: plugin `inv` khai `WEBKIT_PLUGIN_INV_X_TOKEN` khi `inv_x` đã đăng ký -> từ chối manifest/khởi động (hoặc secret bị chặn) kèm thông điệp nêu cả hai id; cặp không lồng nhau không đổi hành vi; `_evil` plugin trong test vẫn bị chặn như cũ; `plugins/*/plugin.yaml` hiện có pass.
- Kiểm thử: unit (không DB) `module` + `pluginiso` secrets; thêm cặp `inv`/`inv_x` vào `go/internal/platform/pluginiso/` test adversarial (cạnh `machine_enrollment_test.go`); test quét `plugins/*/plugin.yaml`. CI: go-test, plugin catalog contract (`catalog_contract_test.go`). Không cần WEBKIT_TEST_DB trừ test provision.
- Rollback: revert PR; hoặc cờ `plugins.strict_env_namespace=false` (mặc định true sau giai đoạn quan sát) để hạ thành cảnh báo. Không dữ liệu.
- Rủi ro: plugin bên thứ ba đã cài có id lồng nhau sẽ không khởi động -> giai đoạn 1 chỉ cảnh báo và chặn đọc chéo, không từ chối khởi động; kế hoạch chuyển trong CHANGELOG. Plugin feature đang on hold nên rủi ro thấp.

#### COR-07 Config: đường 1 - cảnh báo key lạ, key chết, lỗi parse getter (không đổi hành vi)
- Nguồn: N-05 / CORE-01, CORE-05, CORE-06 · CONFIRMED Medium
- Mục tiêu: mỗi giá trị cấu hình sai kiểu hoặc key lạ được báo (WARN có `key`, dòng YAML) nhưng ứng dụng chạy như cũ; có registry key hợp lệ làm nguồn duy nhất cho config reference.
- Priority: P1 · Effort: M · Sprint: S3
- File: go/platform/config/config.go (getter :756-782; Load :191-230; Validate :384; vùng `c.flat` :225, :361, :854-881; `validateMachineTLS` :1150-1200), file mới go/platform/config/keys.go (registry: key, kiểu, mặc định, env, trạng thái `active|deprecated|dead`, mô tả), tests go/platform/config/config_test.go + file mới `strict_test.go`; webkit.yaml (không sửa nội dung; chỉ test nạp).
- Thiết kế:
  - Registry sinh từ các lệnh gọi hiện có (`c.String("a.b", ...)`: khoảng 113 key) cộng 4 key machine TLS của PR #89, kèm env tương ứng; test "registry khớp mã" quét `go/platform/config/*.go` để ngăn lệch.
  - Typed getters: giữ chữ ký `String/Bool/Int` và trả default như cũ; ghi lỗi parse vào `c.warnings` (khi giá trị có nhưng không parse được). Thêm API additive `c.Warnings() []Warning` và `c.IntErr(key) (int, error)` v.v. (không bắt buộc).
  - Key lạ trong `c.flat` (và biến `WEBKIT_*` không khớp registry, loại trừ biến plugin `WEBKIT_PLUGIN_*` và biến nội bộ) -> warning có gợi ý "did you mean" (Levenshtein).
  - Key chết `http.max_body_bytes`, `seed.roles`: đánh dấu `dead` -> warning "ignored: no effect". Quyết định giữ field struct (`Config.HTTP.MaxBodyBytes`, `Config.Seed.Roles`) để không phá public API của `platform/config`; chưa xoá.
  - `Load/Validate` log warnings qua logger khởi động; không đổi mã thoát.
- Phụ thuộc: COR-05 xong trước (cùng file) hoặc gộp trong một chuỗi PR tuần tự. Cross-team: Documentation dùng registry để sinh `docs/config-reference.md` (DOC task); Testing có thể thêm test "webkit.yaml + helm values chỉ dùng key hợp lệ" (TST).
- Song song: song song được với COR-01..04, 06, 09. Không song song với COR-05, COR-08, COR-14 (cùng config.go/keys.go). Machine TLS: coordinate với bất kỳ team nào đụng `machine_tls_test.go`.
- Breaking: No (chỉ warning). Public API ảnh hưởng: `go/platform/config` (có trong apisurface 20 package? kiểm tra danh sách trong go/internal/apisurface/apisurface_test.go; chỉ thêm symbol mới -> cập nhật golden theo quy ước).
- Migration: none.
- Acceptance: file YAML có `http.max_body_byte` (gõ sai) -> warning gợi ý `http.max_body_bytes`; `limits.import_max_rows: abc` -> warning "not an int; using default"; cả 4 key machine TLS và env của chúng được nhận diện, không báo lạ; `webkit.yaml` gốc và `deploy/helm` values (nếu truyền qua env) không sinh warning; hành vi runtime giống hệt trước (test so sánh Config struct trước/sau).
- Kiểm thử: unit (không DB); test "registry khớp mã"; helm/yaml fixture. CI go-test.
- Rollback: revert PR; không có dữ liệu. Warnings ồn -> cờ `config.warn_unknown=false` (env `WEBKIT_CONFIG_WARN_UNKNOWN`) để tắt.
- Rủi ro: false positive với biến môi trường thuộc plugin/OTel/Helm -> loại trừ có chủ đích bằng allowlist tiền tố và test; cung cấp cách tắt.

#### COR-08 Config: đường 2 - strict opt-in (`config.strict`) và lỗi cho key chết
- Nguồn: N-05 · CONFIRMED Medium
- Mục tiêu: người vận hành bật `config.strict=true` (hoặc `webkit serve --strict-config`) để mọi warning của COR-07 thành lỗi khởi động; bật bắt buộc ở CI/staging của repo (`webkit.yaml` ví dụ, e2e).
- Priority: P1 · Effort: S · Sprint: S4
- File: go/platform/config/config.go (Validate :384, thêm `Config.Strict`), go/platform/config/keys.go, go/webkit/cli.go + go/webkit/serve.go (cờ), webkit.yaml/deploy config chỉ khi owner đồng ý bật cho môi trường CI; tests go/platform/config/strict_test.go.
- Phụ thuộc: COR-07. Song song: không song song với COR-05/07/14 (config.go). Song song được với COR-10.
- Breaking: No (opt-in). Public API: `Config.Strict` field additive.
- Migration: none.
- Acceptance: `config.strict=true` + key lạ/giá trị không parse -> Validate trả lỗi liệt kê toàn bộ key; `strict=false` -> như COR-07; CI e2e và `make` dev config chạy strict và pass; thông điệp nêu key và file:dòng.
- Kiểm thử: unit; một job e2e hiện có khởi động app với strict (đề xuất cho Testing, TST-xx).
- Rollback: đặt `strict=false` hoặc revert; không dữ liệu.
- Rủi ro: Helm chart sinh biến không có trong registry -> chạy test "helm template -> config strict" trước khi bật.

#### COR-09 rotate-keys thoát khác 0 khi còn hàng không giải mã được
- Nguồn: CORE-08 (audit 02) · LIKELY/CONFIRMED (xem 12) 
- Mục tiêu: `webkit rotate-keys` trả lỗi (exit 1) nếu bất kỳ `rep.Failed[label] > 0` (ở cả dry-run và chạy thật); báo cáo vẫn in đủ.
- Priority: P1 (runbook rotation dựa vào exit code; rủi ro mất dữ liệu cũ khi gỡ khoá cũ) · Effort: XS · Sprint: S1 (tách sớm, độc lập)
- File: go/webkit/rotate.go (RotateKeys :66-82 hoặc cliRotateKeys :206-231; thêm `func (r *RotateReport) HasFailures() bool` additive), test go/webkit/rotate_test.go (tìm file hiện có bằng `grep -l RotateKeys`).
- Thiết kế: `RotateKeys` giữ nguyên (trả `rep, nil`, tránh phá caller có ý định đọc report); `cliRotateKeys` trả `fmt.Errorf("rotate-keys: %d rows could not be decrypted (see report)", n)` sau khi in report. Thêm cờ `--allow-failures` để giữ hành vi cũ nếu cần.
- Phụ thuộc: không. Song song: được với mọi task. Không song song với COR-03 nếu cùng sửa cli.go (nhỏ; rotate.go là file chính).
- Breaking: Nhỏ (script gọi rotate-keys và bỏ qua lỗi sẽ thấy exit 1); `--allow-failures` làm đường lùi. Public API: `webkit.RotateKeys` giữ nguyên; thêm method trên `RotateReport` (additive trong package go/webkit nếu nằm trong apisurface -> cập nhật golden).
- Migration: none.
- Acceptance: DB có 1 hàng TOTP mã hoá bằng khoá không có trong keyring: exit 1, report in `failed=1`; không có hàng lỗi: exit 0; `--allow-failures` -> exit 0; dry-run phản ánh tương tự.
- Kiểm thử: integration (WEBKIT_TEST_DB) trong `go/webkit/` (seed hàng với key lạ); unit cho `HasFailures`.
- Rollback: revert PR hoặc dùng `--allow-failures`.
- Rủi ro: pipeline vận hành hiện tại dùng exit code 0 -> thông báo trong CHANGELOG và runbook (Documentation).

#### COR-10 Timeout cho handler job và subscriber event
- Nguồn: N-08 / CORE-02 · CONFIRMED Medium (P2 theo 12)
- Mục tiêu: handler job/subscriber bị huỷ context sau một timeout trần; lease không gia hạn vô hạn.
- Priority: P2 · Effort: M · Sprint: S4
- File: go/internal/core/jobs/jobs.go (runHandler ~:577-596; safeHandle :724; DispatchEventsOnce :645-690; `reclaimEvery` :561), go/module/ (JobHandler/Subscription struct: thêm field `Timeout time.Duration` - additive; go/module/jobs.go hoặc tương đương, kiểm bằng grep), go/platform/config/config.go (`jobs.handler_timeout` mặc định 15m: phối hợp với COR-07/08, thêm vào registry), tests go/internal/core/jobs/*_test.go.
- Phụ thuộc: COR-07 (registry key mới) để khỏi warn; cross-team: Testing isolation DB. 
- Song song: không song song với COR-11 (cùng jobs.go); song song được với COR-01..06.
- Breaking: No (mặc định trần 15 phút, field mới tuỳ chọn). Public API: `module.JobHandler`/`module.Subscription` thêm field (additive; cập nhật apisurface golden); handler nhận context đã có deadline - handler dài hơn 15 phút bị huỷ -> cho cấu hình trần per-job và thông báo.
- Migration: none (dùng `attempt`/retry hiện có; kiểm tra rằng timeout đếm như lần thất bại).
- Acceptance: handler ngủ vượt timeout bị huỷ, job/delivery ghi `failed`/retry theo chính sách, worker slot được giải phóng; handler bình thường không đổi; trần cấu hình được; log và metric ghi `timeout`.
- Kiểm thử: integration (WEBKIT_TEST_DB) jobs với handler treo (đồng hồ ngắn); race test; mở rộng test jobs hiện có.
- Rollback: đặt `jobs.handler_timeout=0` (không trần, hành vi cũ) hoặc revert PR; không đổi schema.
- Rủi ro: huỷ giữa side-effect không idempotent -> handler đã được kỳ vọng idempotent (at-least-once); ghi trong docs plugin.

#### COR-11 Dispatcher event nhiều goroutine và reclaim ngoài vòng dispatcher
- Nguồn: N-08 / CORE-02 · CONFIRMED Medium (P2)
- Mục tiêu: `events.concurrency` goroutine dispatcher (mặc định 1 = như cũ); reclaim chạy bằng goroutine/ticker riêng, không bị kẹt trong handler.
- Priority: P2 · Effort: M · Sprint: S5
- File: go/internal/core/jobs/jobs.go (:645-690 bỏ gọi reclaim khỏi `DispatchEventsOnce`, thêm `RunReclaim`; :~1100-1130 nơi `go loop("event dispatch", ...)` + ticker TickSchedules), go/platform/config/config.go (`events.concurrency`), tests jobs.
- Phụ thuộc: COR-10. Không song song với COR-10 (cùng jobs.go). Cross-team: Performance team (có thể đụng jobs polling/chan) - phối hợp thứ tự.
- Breaking: No (mặc định concurrency=1; hành vi thứ tự trong cùng subscription: claim `SKIP LOCKED` cần đảm bảo không phát song song cùng subscription nếu có yêu cầu thứ tự - kiểm tra `ClaimDueDelivery`, nếu thứ tự theo subscription cần giữ thì chỉ cho phép concurrency > 1 với subscription đánh dấu `Unordered`).
- Migration: none (có thể thêm index nếu đo được; không bắt buộc).
- Acceptance: một subscriber treo không làm đứng subscriber khác khi concurrency >= 2; reclaim chạy đúng chu kỳ khi một handler đang kẹt; concurrency=1 hành vi giống cũ; test race sạch.
- Kiểm thử: integration (WEBKIT_TEST_DB) + `-race`; test thứ tự cho subscription có ordering.
- Rollback: `events.concurrency=1` + revert PR; không đổi schema.
- Rủi ro: vi phạm thứ tự/idempotency -> xem trên; tăng tải DB -> mặc định 1.

#### COR-12 Route option để module/plugin loại response khỏi idempotency store
- Nguồn: SEC-07 · LIKELY Low (P2)
- Mục tiêu: `module` có tuỳ chọn route (ví dụ `module.NoReplayStore()`) hoặc header phản hồi nội bộ khiến middleware không lưu response; route cấp token của PR #89 (machine credentials) được đánh dấu nếu trả secret.
- Priority: P2 · Effort: S · Sprint: S5
- File: go/platform/idempotency/idempotency.go (:302-317 secretPathSuffixes, :493-495), go/module/router.go (route option; PR #89 đã sửa router.go +28), go/webkit/router.go, go/internal/core/auth/machine_credentials.go (kiểm response có chứa secret), tests go/platform/idempotency/*_test.go.
- Phụ thuộc: COR-06 xong (cùng module/*.go) hoặc phối hợp. Song song: được với COR-10/11. 
- Breaking: No (option mới additive; mặc định không đổi). Public API: `go/module` thêm 1 route option -> cập nhật apisurface golden và docs plugin (Documentation).
- Migration: none (tuỳ chọn: job dọn `idempotency_keys.response_body` cũ - không cần).
- Acceptance: route có option -> không có hàng trong `core.idempotency_keys` chứa response; replay cùng key trả lỗi 409/xử lý lại thay vì replay body; route lõi hiện có không đổi; machine credentials route trả secret được xác nhận không lưu.
- Kiểm thử: integration (WEBKIT_TEST_DB) idempotency; contract test cho option; apisurface.
- Rollback: revert PR; option không dùng thì không ảnh hưởng.
- Rủi ro: client retry với cùng key sẽ thực thi lại lần hai -> route cấp secret phải tự chống lặp; ghi rõ trong docs.

#### COR-13 Access log không ghi token presigned
- Nguồn: SEC-08 · CONFIRMED Low (P2)
- Mục tiêu: log không chứa segment bí mật của `/api/v1/files/{token}`.
- Priority: P2 · Effort: XS · Sprint: S3 (gói cùng COR-03 nhưng phải tuần tự vì cùng middleware.go)
- File: go/internal/platform/middleware/middleware.go (AccessLog :~236-245, field `"path"`), go/internal/core/storage/component.go (:228, đánh dấu route), tests middleware_test.go.
- Thiết kế: dùng route pattern (đã có `SetLogModule`/LogFields) thay vì path cho route có option `SecretPath`; fallback: thay segment sau `/files/` bằng `[redacted]`.
- Phụ thuộc: không; Song song: không song song với COR-03 (cùng middleware.go) - làm sau COR-03. Breaking: No (log đổi định dạng ở route đó; thông báo Observability nếu có alert theo path). API: none. Migration: none.
- Acceptance: request `GET /api/v1/files/x.y` -> dòng log không chứa `x.y`; route khác không đổi; có `route=/api/v1/files/{token}`.
- Kiểm thử: unit (không DB).
- Rollback: revert PR. Rủi ro: dashboard dựa trên path -> thông báo.

#### COR-14 Config: đường 3 - strict mặc định (major)
- Nguồn: N-05 · P3 · Effort: S · Sprint: ngoài S6 (chỉ khi owner quyết định phát hành major)
- Mục tiêu: đổi mặc định `config.strict` thành true và xoá hẳn key chết sau một chu kỳ phát hành có cảnh báo.
- File: go/platform/config/config.go, keys.go, CHANGELOG. Phụ thuộc: COR-07, COR-08 + ít nhất một release có warning. Breaking: Yes (chỉ major, đường dẫn: COR-07 warn -> COR-08 opt-in -> mặc định mới). Public API: `Config.HTTP.MaxBodyBytes`, `Config.Seed.Roles` bị loại ở major (deprecation notice trước).
- Acceptance/Kiểm thử/Rollback: `strict=false` mở lại hành vi cũ trong một phiên bản chuyển tiếp; chi tiết khi có quyết định.


### Code Quality Team

#### CQ-01 Helper best-effort (log + metric) và chính sách swallow
- Nguồn: N-10 (CODE-01/02/03, audit.go:756) · CONFIRMED
- Mục tiêu: một helper nhỏ, thống nhất để các site "side-effect đã xong, bước phụ lỗi" không còn `_ =` im lặng; đồng thời ghi chính sách vào DECISIONS để mọi site mới có tiêu chí.
  - Thiết kế: gói `go/internal/platform/besteffort` (internal, không đổi public API): `besteffort.Do(ctx, op string, err error, attrs ...any)` — nếu `err != nil`: `log.FromContext(ctx).Warn("best-effort step failed", "op", op, "err", err, attrs...)` và tăng counter Prometheus `webkit_best_effort_failures_total{op}` (đăng ký trong `platform/metrics/besteffort.go`, `op` là hằng số khai báo sẵn, không dùng giá trị người dùng để tránh cardinality). Biến thể `besteffort.Tx(ctx, op, txRunner, fn)` dùng savepoint kiểu `notifyutil.SendBestEffort` cho site có tx. `notifyutil.SendBestEffort` giữ nguyên, có thể gọi helper để có metric (không đổi chữ ký).
  - Chính sách (ghi vào `docs/DECISIONS.md`, mục mới "Chính sách lỗi sau side-effect"): (1) **Mặc định = trả lỗi**. (2) Được log+metric khi đồng thời: bước phụ không thay đổi kết quả nghiệp vụ, side-effect chính đã commit không thể hoàn tác, và có đường phục hồi (resend/reconcile). (3) **Audit ghi cho thao tác trả dữ liệu ra ngoài (export) phải fail-closed khi audit chưa ghi được TRƯỚC khi gửi dữ liệu**; nếu dữ liệu đã gửi thì log+metric mức Error. (4) `_ =` chỉ còn hợp lệ cho `Rollback` sau lỗi, `Close`, và write vào `http.ResponseWriter`; mọi `_ =` khác cần comment lý do (được lint ép, CQ-06).
- Priority: P1 · Effort: S · Sprint: S1
- File/khu vực: `go/internal/platform/besteffort/besteffort.go` (+`_test.go`) mới; `go/internal/platform/metrics/besteffort.go` mới; `docs/DECISIONS.md`; (tuỳ chọn) `go/internal/platform/notifyutil/notifyutil.go`.
- Phụ thuộc: không. Cần Docs team biết để cập nhật `docs/ai/RULES.md` (1 dòng tham chiếu) — tránh sửa chung file; CQ chỉ sửa DECISIONS.
- Song song được với: mọi task không sửa `platform/metrics`; Không song song với: Performance team nếu họ thêm metric vào `platform/metrics` (file mới riêng nên ít xung đột; chỉ conflict ở `metrics.go` nếu đăng ký chung).
- Breaking: No · Public API: none (gói internal; không thuộc 20 gói apisurface)
- Migration DB: none
- Acceptance: helper log đủ `op`, `err`, thuộc tính; counter tăng đúng một lần/lỗi; không log giá trị nhạy cảm (email, token) — chỉ `user_id`/`kind`; redact handler vẫn áp dụng; DECISIONS có chính sách 4 điều; `go vet`, golangci-lint xanh.
- Kiểm thử: unit `besteffort_test.go` (nil err không log/không đếm; err log + đếm; context không logger dùng default; không panic khi ctx nil logger); test metric bằng `testutil.ToFloat64`. Không cần DB.
- Rollback: revert PR (gói mới, chưa ai dùng). Không có data impact.
- Rủi ro: label cardinality => hằng số `op` + test liệt kê; spam log nếu SMTP/queue hỏng => dùng `Warn` và để rate-limit ở log pipeline (ghi chú trong DECISIONS).

#### CQ-02 Áp helper cho mail mời/reset/MFA-reset/email-change-notice
- Nguồn: N-10/CODE-01 · CONFIRMED
- Mục tiêu: 6 site `SendLink`/`Mailer.Send` bị nuốt có log+metric và quyết định theo site:
  - `iam/users.go:492, 570` (invite đơn/batch), `:870` (resend invite): **log+metric**, op `iam.invite_mail`; batch: ghi số lỗi vào log tổng. Lý do: user đã tạo, token đã phát hành; admin dùng resend. (Owner có thể chọn thêm field `mail_queued:false` additive ở response — xem câu hỏi §7.)
  - `:1366` (MFA reset link), `:1420` (password reset do admin): **log+metric** (op `iam.mfa_reset_mail`, `iam.password_reset_mail`); token đã tạo và đã audit nên không rollback.
  - `auth/login.go:754` (`email_change_notice` tới địa chỉ cũ): **log+metric** vì là thông báo bảo mật phụ; dòng 755 đã trả lỗi đúng.
  - So sánh: `login.go:573` (self-service reset) và `:755` đã `return` lỗi — không đổi.
- Priority: P1 · Effort: S · Sprint: S2
- File: `go/internal/core/iam/users.go`, `go/internal/core/auth/login.go`; test mới `go/internal/core/iam/mail_besteffort_test.go`, `go/internal/core/auth/login_notice_besteffort_test.go`.
- Phụ thuộc: CQ-01. **Xung đột file**: `iam/users.go` — Core team có thể sửa quanh `iam/service.go` (N-06) và N-01 ở privacy; CQ-13 (tách users.go) phải đi SAU CQ-02. `auth/login.go` có thể bị Core/Security (N-09 PAGE_TOKEN không đụng login.go; Security có thể đụng email change). Kiểm tra `git log -- login.go` trước khi mở PR.
- Song song được với: CQ-03 (khác file), CQ-07/08/09 (tools). Không song song với: CQ-13.
- Breaking: No · Public API: none (HTTP response không đổi; log mới)
- Migration: none
- Acceptance: khi `Mailer.Send` trả lỗi, API vẫn 2xx như cũ, có đúng 1 log Warn (op, user_id, template) và metric tăng; không log địa chỉ email/token; test fake Mailer lỗi cho cả 6 site.
- Kiểm thử: unit với fake `module.Mailer`/`auth.Service.Mailer` trả lỗi; integration (WEBKIT_TEST_DB) qua test iam hiện có (`iam_test.go`, `batch_invite_roundtrips_test.go` mở rộng); bắt log bằng slog buffer handler; assert counter.
- Rollback: revert PR (hành vi API không đổi). 
- Rủi ro: token xuất hiện trong log do truyền `attrs` sai => test kiểm log không chứa token; reviewer checklist.

#### CQ-03 Audit/event sau side-effect: quyết định theo site
- Nguồn: N-10/CODE-02 + `audit.go:756` · CONFIRMED
- Mục tiêu (quyết định từng site, chính sách CQ-01):
  1. `privacy/privacy.go:723` (export dữ liệu cá nhân, trả JSON bundle): **fail-closed** — chuyển ghi audit lên TRƯỚC khi ghi response; nếu audit lỗi trả `500 audit_unavailable` (mã lỗi mới trong errors catalog cần Docs/Core biết; English message). Lý do: đây là lần truy cập PII, thiếu dấu vết là lỗi tuân thủ (DSAR). Dữ liệu `bundle` đã dựng nhưng chưa gửi, nên không rò rỉ.
  2. `dataio/dataio.go:653` (CSV export đồng bộ): hiện audit chạy SAU `cw.Flush()` — dữ liệu đã trong buffer. Đổi thứ tự: ghi audit trước khi flush ra client (đệm ở bộ nhớ/`bufio`), fail-closed nếu audit lỗi; nếu giữ streaming thì log Error+metric (owner chọn, §7). Cần kiểm tra giới hạn số hàng sync export để chắc đệm được.
  3. `me/me.go:619` (MFA factor add; audit+SecurityNotice sau khi factor đã commit ở tx trước): chuyển audit + security notice vào **cùng tx tạo factor** nếu cấu trúc hàm cho phép (tránh lỗ audit); nếu không, log+metric (`op=me.mfa_added_audit`). Ưu tiên cùng tx.
  4. `audit/audit.go:756` (`Events.Publish` core.audit.recorded, chỉ khi `ForwardEvents`): **log+metric** `op=audit.publish_recorded` vì sự kiện forward có outbox/đường reconcile riêng; ghi chú trong comment. Không trả lỗi để khỏi phá chuỗi hash audit.
  5. Rà soát cùng mẫu (không thuộc danh sách audit nhưng cùng nguy cơ): `auth/handlers.go:275` (audit logout), `auth/service.go:157` (`RecordOutcome`), `sso/idtoken_audit.go:79`. Phân loại; các site ghi "outcome" best-effort có chủ đích thì thêm comment + `besteffort.Do`.
- Priority: P1 · Effort: M · Sprint: S2
- File: `go/internal/core/privacy/privacy.go`, `go/internal/core/dataio/dataio.go`, `go/internal/core/me/me.go`, `go/internal/core/audit/audit.go`, `go/internal/core/auth/handlers.go`, `go/internal/core/auth/service.go`, `go/internal/core/sso/idtoken_audit.go`; `docs/DECISIONS.md` (một mục, chung CQ-01).
- Phụ thuộc: CQ-01. **Xung đột file**: `privacy/privacy.go` — Core team N-01 (anonymize-copy, SEC-01) sửa chính gói privacy/`cmd`; PHẢI phối hợp: mở PR CQ-03 sau khi N-01 merge (hoặc tách riêng hunk 723 trong 1 PR rất nhỏ). `audit/audit.go` có thể bị Performance (nếu lock/partition) và Security chạm — theo dõi. `dataio.go` có thể bị Testing (N-14) chạm test.
- Song song được với: CQ-02 (khác file). Không song song với: N-01 (privacy.go), bất kỳ PR sửa `audit.go`.
- Breaking: **Có thể có thay đổi hành vi** (export fail-closed trả 500 khi audit hỏng; trước đây im lặng thành công) — không đổi schema/OpenAPI nếu dùng mã `internal` hiện có; nếu thêm mã mới `audit_unavailable` thì additive trong errors catalog (cần regenerate nếu catalog nằm trong OpenAPI). Public API: none ở Go; HTTP: thêm response 500 hợp lệ đã có.
- Migration: none
- Acceptance: với audit writer lỗi (fake): export dữ liệu cá nhân trả 5xx và **không** gửi bundle; CSV sync tương tự; MFA add có audit trong cùng tx hoặc log+metric; publish lỗi => log+metric, audit row vẫn commit; mọi site khác đã phân loại trong bảng ở DECISIONS.
- Kiểm thử: unit/integration (WEBKIT_TEST_DB) mở rộng `privacy_test`, `dataio` tests (tên file hiện có theo mã đợt — thêm file mới `audit_failclosed_test.go` mỗi gói), `me` test MFA; fault injection bằng `Audit` interface giả; test golden: response body rỗng khi audit lỗi.
- Rollback: revert PR; không migration. Nếu fail-closed gây sự cố vận hành audit => feature flag cấu hình `audit.export_fail_closed` (mặc định true) — chỉ thêm nếu owner yêu cầu (thêm key mới phải được Core team ghi trong config reference).
- Rủi ro: fail-closed khiến export hỏng khi audit DB trục trặc (đánh đổi có chủ đích; ghi trong runbook); giảm thiểu: audit dùng cùng pool nên khi audit hỏng thì export vốn cũng sắp lỗi.

#### CQ-04 `decodeStored` — xử lý `_ = json.Unmarshal` ở site nhạy cảm (đợt 1)
- Nguồn: N-10/CODE-03 · CONFIRMED
- Mục tiêu: helper generic `jsonutil.DecodeStored[T](raw, op) (T, error)` (hoặc `decodeStored` cục bộ) phân loại từng site thành: **A** trả lỗi (dữ liệu dùng để quyết định), **B** log+metric+giá trị mặc định rõ ràng, **C** giữ `_ =` kèm comment (vd `restriction.go:37` đã fail-closed, `errors.go:516`).
  Đợt 1 (rủi ro hành vi cao): `auth/session.go:145,173` (Pending), `sso/sso.go:673` (link), `sso/oidc.go:165` (group claim), `dataio/dataio.go:200,211,324,356,481` + `dataio/http.go:429,430,510` (params/filter — hiện rỗng im lặng => export/import chạy với tham số rỗng), `settings/settings.go:324,597,771` (giá trị hiện tại), `me/me.go:243`.
- Priority: P1 · Effort: M · Sprint: S3
- File: các file trên; helper tại `go/internal/platform/jsonutil/` mới (hoặc trong `besteffort`); test mới theo gói.
- Phụ thuộc: CQ-01. Xung đột: `dataio.go`/`me.go` cùng CQ-03 => **tuần tự CQ-03 → CQ-04**; `settings.go` có thể bị Core (N-05 settings/config) chạm; `auth/session.go` Security.
- Song song với: tools tasks. Không song song với: CQ-03 (dataio.go, me.go).
- Breaking: dataio chuyển từ "chạy với rỗng" sang lỗi 4xx/5xx có kiểm soát khi params JSONB hỏng (dữ liệu hỏng là bất thường; ghi trong CHANGELOG mục Fixed). Public API: none.
- Migration: none
- Acceptance: mỗi site có phân loại A/B/C ghi trong bảng kèm PR; không còn `_ = json.Unmarshal` trong 5 gói đợt 1 nếu không có comment `// decode-ignored: <lý do>`; test với JSONB hỏng cho dataio (job fail rõ ràng, không export rỗng), session pending (fail-closed) và settings.
- Kiểm thử: unit bảng-theo-site với raw hỏng; integration dataio với params hỏng chèn trực tiếp qua DB; chạy toàn bộ test gói liên quan.
- Rollback: revert PR; không migration, không dữ liệu bị đổi.
- Rủi ro: dữ liệu cũ hợp lệ-nhưng-lạ làm đường cũ im lặng nay lỗi => chạy truy vấn đo trước (DB staging) / test migration fixtures; đưa site B thay A khi không chắc.

#### CQ-05 `decodeStored` đợt 2 (các site còn lại)
- Nguồn: N-10/CODE-03 · CONFIRMED · Priority: P2 · Effort: S · Sprint: S4
- Mục tiêu: xử lý các site còn lại: plugins/api.go 276,569; plugins.go 705; rbac/dynamic.go 88; sso/scim.go 436,440; privacy.go 712; audit/http.go 236; audit.go 857; notify/http.go 104,105; notify.go 548; jobs/redact.go 37; errors.go 516; csvlist.go 209 — phần lớn loại B/C (hiển thị), thêm log+metric ở B.
- File: các file kể trên + test. Phụ thuộc: CQ-04 (helper), CQ-03 cho `privacy.go`/`audit.go`. Xung đột: `plugins/*` (plugin hold nhưng CI phải xanh; Architecture N-22/N-18 có thể sửa), `jobs/redact.go` (Core N-08).
- Breaking: No · Migration: none
- Acceptance: grep `_ = json.Unmarshal` ngoài `_test.go` chỉ còn site có comment `decode-ignored`.
- Kiểm thử: unit theo gói; chạy suite đầy đủ. Rollback: revert PR.
- Rủi ro: thấp.

#### CQ-06 Lint ratchet: errcheck bắt `_ =` ở gói nhạy cảm
- Nguồn: N-10 (phòng tái phát) · Priority: P1 · Effort: S · Sprint: S4 (sau CQ-02..04)
- Mục tiêu: không thể thêm mới `_ = <call trả error>` ở gói nhạy cảm mà không có lý do.
  - `.golangci.yml` v2: `linters.settings.errcheck: { check-blank: true, check-type-assertions: false, exclude-functions: [ (*database/sql.Tx).Rollback ... , io.Closer.Close ... , (net/http.ResponseWriter).Write, (*encoding/json.Encoder).Encode ] }`, đồng thời thêm rule trong `exclusions.rules` giới hạn phạm vi: `- path-except: go/internal/core/(iam|auth|sso|privacy|dataio|me|audit|settings|notify|jobs)/` `linters: [errcheck]` — tức chỉ thực thi check-blank ở các gói nhạy cảm; phần còn lại giữ như hiện nay. Mọi ngoại lệ còn lại dùng `//nolint:errcheck // <lý do>` (nolintlint đã bắt buộc lý do và specific).
  - **Không nới scanner nào**: gosec/errcheck mặc định giữ nguyên; thay đổi này chỉ siết thêm. Thêm `_ = g.refuse("not_elevated")` (human_tx.go:143,196, PR #89) vào danh sách xử lý (nolint có lý do hoặc `noteRefusal`).
  - Nếu số vi phạm còn dư lớn: dùng `issues.new-from-merge-base` ở job CI chỉ cho PR (ratchet) thay vì ép sạch toàn bộ ngay — cần xác nhận cú pháp trên golangci-lint v2.6.2 (task tự kiểm chứng ở bước đầu).
- File: `.golangci.yml`; sửa các `_ =` còn dư bằng nolint trong các gói liên quan (nhiều file nhỏ — rủi ro conflict thấp nhưng rộng, nên làm khi CQ-02..05 đã merge).
- Phụ thuộc: CQ-02, CQ-03, CQ-04 (giảm số site); Security/DevOps team nếu họ sửa `.golangci.yml` (gosec) — **hotspot `.golangci.yml`**, thông báo trước.
- Song song với: tools tasks. Không song song với: bất kỳ PR khác sửa `.golangci.yml`.
- Breaking: No (chỉ CI). Public API: none. Migration: none.
- Acceptance: `golangci-lint run` xanh trên master; PR thử cố ý thêm `_ = svc.Foo()` ở `iam/` bị fail (kiểm chứng thủ công 1 lần, ghi trong PR); không dòng nào của `gosec`/OSV/ZAP đổi.
- Kiểm thử: chạy golangci-lint cục bộ/CI job lint; negative test bằng nhánh thử (không merge).
- Rollback: revert `.golangci.yml` (1 file). Nếu CI đỏ do dependency của team khác: tạm hạ phạm vi path-except (không tắt errcheck).
- Rủi ro: ồn do false positive => `exclude-functions` + phạm vi gói; giảm thiểu bằng bước đo số vi phạm trước.

#### CQ-07 create-webkit-app: cảnh báo/từ chối khi chưa publish + `--help` đầy đủ
- Nguồn: N-17/N-03 (DX-01) · CONFIRMED · Priority: **P0** (XS; đi cùng N-03 trước người dùng thứ hai) · Sprint: S1
- Mục tiêu: khi không có `--webkit-path` và release chưa kích hoạt: in thông báo rõ ("webkit v1.0.0 chưa được publish; dùng `--webkit-path <checkout>`") và **thoát mã 2** trừ khi có `--allow-unpublished` (cho người đã tự đặt tag/registry riêng). Kiểm tra ở lớp CLI (`main`/`scaffoldApp`), KHÔNG ở `parseArgs`/`buildFiles` để không vỡ test hiện có. Trạng thái release đọc từ một hằng `RELEASE_STATE` trong tool (`'unpublished'|'published'`), do **Architecture team** định nghĩa chính sách (N-03) — CQ chỉ implement, test CI khẳng định hằng khớp trạng thái (vd `published` chỉ khi `git tag v1.0.0` tồn tại — kiểm ở bước release, không ở CI thường). `--help` liệt kê `--webkit-path`, `--allow-unpublished`; tự phát hiện checkout lân cận là tuỳ chọn (không làm ở đợt này).
- File: `tools/create-webkit-app/index.mjs`, `tools/create-webkit-app/test.mjs`; (README sinh ra trong `buildFiles` — Docs team nếu đổi chữ).
- Phụ thuộc: **Architecture N-03** (chọn chính sách warn vs refuse + chuỗi thông báo). Nếu chưa có quyết định, mặc định ship "warn + exit 2 có override".
- Song song với: mọi task Go. Không song song với: CQ-08 (cùng file → làm chung một PR hoặc tuần tự), Documentation/Architecture sửa README sinh trong `index.mjs`.
- Breaking: Có thay đổi hành vi CLI (không `--webkit-path` giờ từ chối) — đường additive: cờ `--allow-unpublished`; môi trường CI nội bộ gọi create-webkit-app không path hiện không resolve được dù sao (DX-01) nên rủi ro thực thấp. Public API: none (npm package `create-webkit-app` là tool, không thuộc 4 package public).
- Migration: none
- Acceptance: `create-webkit-app x` (không path) in lỗi hướng dẫn và exit 2; với `--allow-unpublished` sinh như cũ kèm cảnh báo; `--help` có `--webkit-path` và `--allow-unpublished`; test cũ qua.
- Kiểm thử: `node --test tools/create-webkit-app/test.mjs` thêm test spawn CLI (exit code + stderr); CI job node tools tests hiện có.
- Rollback: revert PR (1 file + test). Hành vi cũ quay lại.
- Rủi ro: chặn người đang dùng đường duy nhất => thông báo chỉ ra `--webkit-path`/`--allow-unpublished`.

#### CQ-08 create-webkit-app: `--webkit-path` ghi đường dẫn tương đối
- Nguồn: N-17/N-03 (DX-02) · CONFIRMED · Priority: P1 · Effort: XS · Sprint: S1
- Mục tiêu: `replace github.com/hieunyit/webkit => ../webkit` (tương đối so với thư mục `go.mod`), `file:../../webkit/web/packages/<pkg>` (tương đối so với `web/`), Makefile `pluginCli` dùng đường tương đối từ `$(CURDIR)`. Cờ `--absolute-paths` giữ hành vi cũ. Nếu relative không tính được (khác ổ đĩa Windows) fallback tuyệt đối + cảnh báo.
- File: `tools/create-webkit-app/index.mjs` (dòng 43, 117-120, 132 và nơi dùng `opts.webkitPath` trong Makefile/README), `tools/create-webkit-app/test.mjs`.
- Phụ thuộc: cùng PR/ngay sau CQ-07 (cùng file). Song song: không với CQ-07.
- Breaking: Thay đổi nội dung file sinh ra (không phải API); đường cũ qua `--absolute-paths`. Public API: none. Migration: none.
- Acceptance: sinh app ở 2 thư mục khác nhau đều build (`go build`, `npm install --dry-run`/`npm ls`) khi sao chép cả cây; go.mod/package.json không chứa `/home/...`.
- Kiểm thử: test.mjs mở rộng: assert chuỗi tương đối, assert không có path tuyệt đối; test e2e hiện có dùng docker Go image (`WEBKIT_GO_IMAGE`) — chạy lại.
- Rollback: revert PR. Rủi ro: relative sai khi `--dir` lồng sâu => test với dir lồng 3 cấp và dir ngoài cây.

#### CQ-09 webkit-plugin: bước `go mod tidy` + doctor kiểm go.mod
- Nguồn: N-17 (DX-03) · CONFIRMED · Priority: P1 · Effort: S · Sprint: S2
- Mục tiêu: (a) dòng `next:` sau `new` (và sau `sync` khi thêm dependency) có `go mod tidy`; (b) `doctor` báo lỗi/cảnh báo mã mới `WEBKIT-ENV-xxx` "go.mod chưa đủ dependency của plugin" bằng cách đối chiếu `dependencies` trong `plugin.yaml` với `require` trong `go.mod` của dự án (parse text, **không chạy `go`**), kèm `hint: go mod tidy`; không báo khi dự án không có go.mod (mono repo webkit).
- File: `tools/webkit-plugin/lib/new.mjs`, `tools/webkit-plugin/lib/doctor.mjs`, (mã lỗi catalog nếu có: tìm `WEBKIT-ENV` trong `tools/webkit-plugin/lib/*`), tests `tools/webkit-plugin/test/dx-commands.test.mjs`, `dx-verification.test.mjs`, thêm fixture.
- Phụ thuộc: không. Xung đột: Testing/Architecture nếu họ sửa `doctor.mjs`; plugin hold nên thấp. Plugin repo `plugins/*` không đụng.
- Breaking: No (thêm cảnh báo; doctor có thể trả exit code khác nếu nâng thành error — dùng **warning** trước để không phá CI hiện có `webkit-plugin doctor` trong plugin CI). Public API: none (CLI tool; mã lỗi mới cộng thêm).
- Acceptance: scenario DX-03 — `new tickets --crud` → `next:` có `go mod tidy`; `doctor tickets` cảnh báo trước khi `go build` lỗi; sau `go mod tidy` doctor sạch.
- Kiểm thử: node tests với fixture project (go.mod thiếu/đủ require); `generated-e2e.sh` (nếu chạy trong CI) kiểm lại. 
- Rollback: revert PR. Rủi ro: parse go.mod sai với `require (...)` block/replace => dùng tách dòng đơn giản + test block, indirect.

#### CQ-10 Thông điệp lỗi config: sạch, gom, in một lần, có hint
- Nguồn: N-05 (phần thông điệp, DX-04) · CONFIRMED · Priority: P1 · Effort: S–M · Sprint: S3 (sau Core N-05)
- Mục tiêu:
  1. Bỏ mã ticket (`SECREV L1`, `SEC-18`, `SECREV-M7`) khỏi message người dùng thấy; thay bằng hành động; có thể thêm `docs: docs/...#anchor` (chỉ khi anchor tồn tại).
  2. Hint: TLS lỗi ở production => "đặt `WEBKIT_APP_DEPLOY_ENV=dev` cho local dev"; key thiếu/sai => định dạng `<version>:<base64 32 byte>` và lệnh `openssl rand -base64 32` (vd `1:$(openssl rand -base64 32)`), không in giá trị nào.
  3. Gom Redis: đưa kiểm `redis.url` (hiện tách ở `go/webkit/redis.go requireRedis`, `serve.go:36`) vào cùng lượt `Config.Validate` khi `serve` (qua tham số/`ValidateFor("serve")` hoặc trả danh sách lỗi), để người dùng thấy toàn bộ lỗi một lần.
  4. In một lần: `go/webkit/app.go:168-169` hiện `Fprintln(os.Stderr, "error:", err)` + `a.log.Error("webkit stopped", "err", err)`. Đổi: lỗi cấu hình (kiểu `*config.ValidationError`) in khối dễ đọc 1 lần ra stderr, log JSON chỉ mang `err_kind=config` ngắn (không lặp toàn văn); lỗi khác giữ log hiện tại để log collector vẫn thu được.
  5. WARN `trusted_proxies` (`serve.go:50-51`): chỉ phát khi `!deploy_env=dev` (hoặc hạ xuống Debug), bỏ mã `SECREV-M7` khỏi text.
  6. Cập nhật mọi test assert chuỗi cũ: `notify/smtp_test.go:65` (`"SEC-18"`), `config_test.go` quanh 218; chuyển assert sang khoá (`redis.url`) hoặc cụm hành động ổn định, không dùng mã ticket.
- File: `go/platform/config/config.go` (Validate ~546-580, `validateMachineTLS` ~1157 từ PR #89 cùng khu vực), `go/platform/config/config_test.go`, `go/webkit/app.go`, `go/webkit/redis.go`, `go/webkit/serve.go`, `go/internal/core/notify/smtp.go` + `smtp_test.go`, `go/webkit/*_test.go`.
- Phụ thuộc: **Core team N-05** (ngữ nghĩa validate: unknown key, getter strict, key chết — cùng `config.go`/`Validate`): CQ-10 mở sau khi Core merge phần strict-config, hoặc cùng sprint với một người điều phối file; thống nhất kiểu lỗi `*config.ValidationError` (Core đưa ra, CQ dùng). Docs team (config reference DOC-03) tham chiếu các message => thông báo cho họ. Architecture N-03 không liên quan.
- Song song với: tools tasks; CQ-02..06. **Không song song với**: Core N-05 PRs, Security PRs sửa config.go (N-09 PAGE_TOKEN min-length: cùng dòng 546-548!), Machine TLS follow-ups.
- Breaking: Chuỗi message thay đổi — chỉ test nội bộ bám theo; **không** có API/exit-code đổi (exit 1 giữ). Operators grep log theo `SEC-18` sẽ mất — ghi CHANGELOG (Changed) và giữ khoá `key` ở đầu message. Public API: `go/platform/config` có thể thuộc apisurface — thêm kiểu lỗi mới là additive, không đổi chữ ký có sẵn `Validate() error`.
- Migration: none
- Acceptance: chạy kịch bản DX-04 (serve không env, deploy_env mặc định production): một lần chạy hiện đủ lỗi (gồm Redis) in đúng 1 lần, mỗi lỗi có hành động cụ thể, không có mã ticket; `deploy_env=dev` không có WARN trusted_proxies; test cũ cập nhật xanh.
- Kiểm thử: unit `config_test.go` (bảng lỗi nhiều cùng lúc, thứ tự ổn định, không lộ secret); `go/webkit` test chạy `RunCommand` bắt stderr/log (không in trùng); smtp test. Không cần DB.
- Rollback: revert PR (chỉ chuỗi/format); không data. 
- Rủi ro: hint vô tình in secret => lint test: output không chứa giá trị env; xung đột merge với Core => làm sau Core.

#### CQ-11 Hậu kiểm hint dev & ví dụ (gộp vào CQ-10 nếu nhỏ)
(Không tách: hint dev/key-format đã nằm trong CQ-10 mục 2.)

#### CQ-12 Refactor: tách `iam/users.go` (1601 dòng)
- Nguồn: N-21/CODE-04 · Priority: P3 · Effort: M · Sprint: S5
- Mục tiêu: chia theo trách nhiệm trong **cùng package `iam`**: `users_crud.go`, `users_invite.go` (invite/resend/batch invite), `users_credentials.go` (reset/MFA reset), `users_lifecycle.go` (lock/unlock/delete), giữ nguyên tên/chữ ký; commit 1 = **move-only** (không đổi logic, `git mv`/cắt dán, `gofmt`), commit 2 (tuỳ chọn) rút gọn hàm >100 dòng thành bước có tên. 
- File: `go/internal/core/iam/users.go` → các file mới; không sửa test (test cùng package).
- Phụ thuộc: **sau** CQ-02 và mọi bug-fix chạm `iam/` (Core N-06 `iam/service.go`; Security; Architecture N-01/N-18 nếu đụng iam). Chỉ merge khi không còn PR mở sửa `users.go`; thông báo đóng băng 1 ngày.
- Không song song với: bất kỳ task sửa `go/internal/core/iam/*` (cả test).
- Breaking: No · Public API: none (gói internal) · Migration: none.
- Acceptance: `git diff --stat -M` cho thấy rename/move; `go build ./...`, toàn bộ test gói iam xanh; `go vet`; số dòng file lớn nhất <600; OpenAPI/`server.gen.go` không đổi; diff logic = 0 (reviewer dùng `git diff --color-moved=dimmed-zebra`).
- Kiểm thử: toàn bộ `go test ./internal/core/iam/...` (WEBKIT_TEST_DB), `apisurface_test`, CI full.
- Rollback: revert PR (thuần di chuyển). Rủi ro: conflict với PR dở dang => rebase sớm, đóng băng; mất blame => `git log --follow` + `.git-blame-ignore-revs` entry.

#### CQ-13 Refactor: `rbac/handlers.go` + `handleCreateBinding`
- Nguồn: N-21/CODE-04 · Priority: P3 · Effort: M · Sprint: S5
- Mục tiêu: tách `handlers.go` (1122) theo tài nguyên (roles, bindings, permissions); chia `handleCreateBinding` (từ dòng 614, dài) thành `validateBindingRequest`, `authorizeBindingGrant`, `persistBinding`, `notifyBinding` (dùng `notifyutil` hiện có). Giữ nguyên thứ tự kiểm quyền (escalation guard) — test hiện có `rbac/escalation.go` tests là lưới an toàn.
- File: `go/internal/core/rbac/handlers.go` → file mới; `escalation.go`, `batch.go` chỉ đọc.
- Phụ thuộc: bug-fix chạm rbac (Security/Core: `escalation`, N-01?) xong trước. Không song song với: sửa `rbac/*`.
- Breaking: No · Public API: none · Migration: none.
- Acceptance: không thay đổi OpenAPI; test rbac xanh; không hàm >100 dòng trong 2 file mới (kiểm bằng script `gocyclo`/đếm dòng, không thêm linter mới nếu không muốn nới/siết ngoài kế hoạch).
- Kiểm thử: `go test ./internal/core/rbac/...` (DB), test authorization deny cases hiện có (n1_batch_denied, n6_grantcap…). Rollback: revert PR.
- Rủi ro: đổi thứ tự kiểm quyền => review từng bước + test deny; làm move-only trước.

#### CQ-14 Refactor: `storage nsStore.Put` (208 dòng)
- Nguồn: N-21/CODE-04 · Priority: P3 · Effort: S–M · Sprint: S5
- Mục tiêu: tách `Put` (`go/internal/core/storage/service.go:205`) thành các bước (validate key/opts → stream+hash+size limit → seal/encrypt → persist metadata → cleanup khi lỗi); giữ nguyên tên lỗi, thứ tự cleanup, và hành vi `defer` với named return `err`.
- File: `go/internal/core/storage/service.go` (+ file mới `put.go`).
- Phụ thuộc: bug-fix chạm storage trước; Performance team (N-19 nén?) có thể sửa luồng ghi — thống nhất. Không song song với: sửa `storage/service.go`.
- Breaking: No · Public API: `module.Storage`/`PutOptions` không đổi · Migration: none.
- Acceptance: test storage xanh (kể cả seal: `plugins/seal.go` PR #89 không đổi hợp đồng); dung lượng đỉnh bộ nhớ không tăng (không đệm toàn bộ).
- Kiểm thử: `go test ./internal/core/storage/...` + test hiện có về cleanup khi lỗi giữa chừng (bổ sung nếu thiếu: lỗi khi persist => object bị xoá). Rollback: revert PR.

#### CQ-15 Refactor web: `DataTable` (hàm ~840 dòng) 
- Nguồn: N-21/CODE-05 · Priority: P3 · Effort: L · Sprint: S6
- Mục tiêu: tách `DataTable` (`web/packages/webkit-ui/src/components/DataTable.tsx`, hàm từ 235) thành hook (`useTableSelection`, `useColumnState`, `useTableKeyboard`, …) và subcomponent nội bộ **không export**; giữ nguyên props, tên export, hành vi a11y. Không thêm dependency; bundle không tăng (headroom 3,5% — N-20).
- File: `web/packages/webkit-ui/src/components/DataTable.tsx` (+ file nội bộ mới cùng thư mục), `DataTable.stories.tsx` không đổi.
- Phụ thuộc: Performance N-20 (ngưỡng bundle thật) trước để đo chính xác; Testing team test web (vitest/a11y) cho DataTable nên có trước làm lưới an toàn; sửa lỗi DataTable khác xong trước.
- Không song song với: bất kỳ PR sửa DataTable/webkit-ui lớn; Performance nếu thêm virtualization.
- Breaking: No · Public API: `@hieunyit/webkit-ui` DataTable props/exports giữ nguyên (api-extractor/`tsc` surface check) · Migration: none.
- Acceptance: snapshot/DOM test, storybook không đổi, size-limit không tăng, `npm run typecheck`, `lint`, test a11y qua.
- Kiểm thử: vitest cho DataTable (viết trước refactor nếu thiếu), `npm run build`, size check, CI web jobs. Rollback: revert PR. Rủi ro: re-render/hook order => test tương tác + React Profiler spot-check.

#### CQ-16 Refactor web: `createApp.tsx` closure (~650 dòng)
- Nguồn: N-21/CODE-05 · Priority: P3 · Effort: L · Sprint: S6
- Mục tiêu: tách closure trong `createApp` (`web/packages/webkit-app/src/createApp.tsx`, 951 dòng) thành các module (`routes`, `providers`, `bootstrap`) có tham số tường minh; `createApp(options)` và kiểu options giữ nguyên.
- Phụ thuộc: Performance/Core thay đổi bootstrap (nếu có), Testing e2e web. Không song song với: sửa `createApp.tsx`, `webkit-app/src/pages/**` routing.
- Breaking: No · Public API: `createApp` signature/exports của `@hieunyit/webkit-app` không đổi · Migration: none.
- Acceptance: typecheck/lint/test xanh; export surface giống nhau (so sánh `tsc --declaration` trước/sau); e2e smoke (Playwright) xanh; bundle không tăng.
- Kiểm thử: vitest cho createApp, e2e CI job; diff `.d.ts`. Rollback: revert PR.

#### CQ-17 Đổi tên test theo mã đợt (TEST-05)
- Nguồn: N-21/TEST-05 · Priority: P3 · Effort: S–M · Sprint: S6 (cửa sổ yên tĩnh)
- Mục tiêu: đổi tên file test kiểu `n6_grantcap_test.go`, `stab1_*`, `secrev_g7c_test.go`, `t1_external7_test.go`... sang tên theo hành vi (`grant_cap_test.go`). **Chỉ `git mv` + đổi tên hàm Test khi không có CI tham chiếu**; tuyệt đối không đổi nội dung kiểm thử trong cùng PR. Không đổi tên hàm `Test…` được tham chiếu bởi workflow/Makefile (`-run`) — grep trước.
- File: `go/internal/core/iam/*_test.go`, `rbac/*_test.go`, `go/webkit/*_test.go`...; có thể chạm `.github/workflows/*.yml` nếu có `-run`.
- Phụ thuộc: tất cả task khác thêm/sửa test đã merge (CQ-02..05 thêm test mới — đặt tên đúng chuẩn ngay từ đầu: `<tính_năng>_test.go`); Testing team (N-14) sửa test helper.
- Không song song với: mọi task sửa test cùng gói. Có thể giao Testing team nếu họ muốn (ghi vào cross-team).
- Breaking: No · Public API: none. Acceptance: số test/`go test -list` trước = sau; CI xanh. Rollback: revert PR.


### Performance Team

Quy ước đo (áp dụng cho mọi task có ngưỡng, xem PRF-07): ngưỡng KHÔNG được đặt trước khi có baseline từ >= 10 lần chạy độc lập trên đúng môi trường sẽ gate (GitHub runner cho CI gate; máy tham chiếu có ghi môi trường cho PERF.md). Số allocs/op và B/op là xác định nên được phép gate chặt (blocking); ns/op và latency trên runner chia sẻ chỉ là advisory cho tới khi CV (độ lệch chuẩn / trung bình) của baseline < 10%.

#### PRF-01 pprof trên cổng ops, mặc định tắt
- Nguồn: N-19 / PERF-04 · CONFIRMED (Likely về mức độ; Low trong 12)
- Mục tiêu: có đường lấy goroutine/heap/CPU profile trên production mà không mở bề mặt tấn công mới. Thêm `observability.pprof` (bool, mặc định `false`, env `WEBKIT_OBSERVABILITY_PPROF`). Khi bật VÀ `server.ops_addr` là listener riêng thì mount `/debug/pprof/*` (index, cmdline, profile, symbol, trace, và các profile named qua `pprof.Index`) vào `probes` mux. Khi `ops_addr` là `""`/`"-"` (ops chung cổng chính, chỉ dev) thì KHÔNG mount, log cảnh báo `pprof_ignored_no_ops_listener` và (production) `config.Validate` từ chối cấu hình `pprof=true` + ops chung cổng. Dùng handler của `net/http/pprof` bằng đăng ký tường minh vào mux riêng, tuyệt đối không import side-effect vào `http.DefaultServeMux`. Ghi ADR ngắn (`docs/adr/ADR-pprof-ops.md`).
- Priority: P1 · Effort: S · Sprint đề xuất: S2
- File/khu vực sẽ sửa:
  - `go/webkit/serve.go` (khối ops mux dòng ~177-191; thêm hàm `registerPprof(probes, enabled)`)
  - `go/platform/config/config.go` (+ `Observability.Pprof` quanh dòng 323-332) và `config.Validate`
  - `go/webkit/serve_test.go` (hoặc file test mới `go/webkit/pprof_test.go`), `go/platform/config/config_test.go`
  - `deploy/helm/webkit/values.yaml` (`config.observability.pprof: false`), `values.schema.json`, `templates/configmap.yaml` nếu cấu hình đi qua configmap
  - `docs/runbook.md` (mục chẩn đoán: cách `kubectl port-forward` tới ops, bật/tắt, cảnh báo pprof lộ dữ liệu bộ nhớ), `docs/PERF.md:232-233` (đóng đề xuất)
  - `docs/adr/ADR-pprof-ops.md` (mới)
- Phụ thuộc: không. Giả định liên team: Security (SEC) review ADR; NetworkPolicy hiện chỉ cho Prometheus/kubelet tới cổng ops (xem `templates/networkpolicy.yaml`), không nới.
- Song song được với: PRF-02, PRF-03 (phần tài liệu), PRF-05, PRF-07. Không song song với: mọi task khác sửa `go/webkit/serve.go` khối ops/listener (Security TLS/machine, Core refactor `serve.go`) vì cùng hàm; thứ tự: PRF-01 sau khi PR sửa listener TLS (nếu có) đã merge, hoặc rebase ngay trước merge.
- Breaking change: No (tuỳ chọn mới, mặc định tắt) · Public API ảnh hưởng: none (`go/platform/config` có thêm field cấu hình; kiểm `apisurface_test.go` không đổi chữ ký hiện có, chỉ thêm trường)
- Migration DB: none
- Acceptance criteria:
  - Mặc định (`pprof` không đặt): `GET :ops/debug/pprof/` trả 404; mux main port cũng 404.
  - `pprof=true` + ops riêng: `/debug/pprof/goroutine?debug=1`, `/debug/pprof/heap`, `/debug/pprof/profile?seconds=1` trả 200 trên cổng ops, KHÔNG có trên cổng chính (`:8080`).
  - `pprof=true` + `ops_addr=-` trong `deploy_env=production`: `Validate` lỗi; trong dev: bỏ qua + log cảnh báo, cổng chính vẫn 404 cho `/debug/pprof`.
  - `http.DefaultServeMux` không chứa route pprof (test duyệt `http.DefaultServeMux`).
  - `WriteTimeout` của ops server không làm `profile?seconds=30` cụt giữa chừng (hiện `opsSrv` không đặt WriteTimeout; test xác nhận không bị thêm).
  - Helm `values.schema.json` chấp nhận và mặc định false; `helm template` mặc định không đổi cấu hình hiệu lực khác.
- Kế hoạch kiểm thử: unit `go/webkit/pprof_test.go` (httptest mux: bật/tắt, ops riêng vs chung, DefaultServeMux sạch); `config_test.go` cho Validate; `helm lint` + `helm template` (job Helm hiện có trong ci.yml, kubeconform); thủ công/soak: bật pprof trong soak PRF-07 và so heap đầu/cuối (đóng đề xuất PERF.md).
- Rollback: revert PR; hoặc đặt `observability.pprof=false` (mặc định) mà không cần deploy lại ngoài cấu hình. Không có dữ liệu bị ảnh hưởng.
- Rủi ro & giảm thiểu: lộ dữ liệu nhạy cảm qua heap/cmdline nếu ops port bị route nhầm -> chỉ mount khi ops riêng, NetworkPolicy giữ nguyên, ADR yêu cầu bật theo cửa sổ ngắn; pprof CPU làm chậm khi bật -> ghi trong runbook; xung đột `serve.go` -> xem Hotspots.

#### PRF-02 GOMEMLIMIT từ Helm resources
- Nguồn: N-19 / PERF-04 · CONFIRMED
- Mục tiêu: GC biết giới hạn bộ nhớ container (Go 1.19+ không tự đọc cgroup cho GC target). Đặt `GOMEMLIMIT` khoảng 80% limit (đỉnh đã biết: argon2 tối đa 4 slot x ~20 MB = 80 MB, import/export CSV, response lớn; PERF.md cũ "heap 400 MB" đã lỗi thời vì `password.go:32`). Quyết định thiết kế: Helm values `runtime.goMemLimit` (chuỗi, vd `"400MiB"`, mặc định đặt theo limit 512Mi), thêm env `GOMEMLIMIT` vào `deployment.yaml`; thêm template helper cảnh báo/lỗi (`fail`) nếu `goMemLimit` rỗng nhưng `resources.limits.memory` có (khuyến khích) hoặc nếu goMemLimit >= limit (dùng so sánh qua values.schema + `helm unittest`/script kiểm). Lý do không dùng `resourceFieldRef limits.memory` trực tiếp: nó trả đúng 100% limit (đơn vị byte) nên GC không còn dư địa cho non-heap (stack, cgo-free nhưng runtime overhead, mmap), dễ gây thrashing trước khi OOMKill. Phương án A (khuyến nghị): giá trị tường minh trong values, tài liệu cách tính. Phương án B (P3, tuỳ chọn): app tự đọc `/sys/fs/cgroup/memory.max` khi `GOMEMLIMIT` chưa đặt và gọi `debug.SetMemoryLimit(0.8*max)` (config `runtime.memory_limit_ratio`); chỉ làm nếu owner muốn mặc định đúng cả ngoài Helm (docker-compose).
- Priority: P1 · Effort: XS (A) / S (B) · Sprint đề xuất: S2
- File/khu vực sẽ sửa:
  - `deploy/helm/webkit/values.yaml` (thêm `runtime.goMemLimit`, cạnh `resources` ~dòng 70-77), `values.schema.json`, `templates/deployment.yaml` (khối `env:` ~dòng 60), `templates/_helpers.tpl` (nếu thêm helper kiểm), `deploy/helm/webkit/tests/*` (đọc để thêm test), `templates/NOTES.txt`
  - `docs/runbook.md` (mục sizing/bộ nhớ), `docs/PERF.md` (mục Sizing argon2 dòng 158-170: sửa lỗi thời, xem PRF-12)
  - (B) `go/webkit/serve.go` hoặc `go/webkit/app.go` (đầu `Run`), `go/platform/config/config.go`
- Phụ thuộc: không cho phương án A. PRF-07 cung cấp RSS/heap thực tế để chọn ratio; nếu chưa có thì dùng 80% có ghi rõ "chưa đo", chỉnh lại sau PRF-07.
- Song song được với: PRF-01, PRF-03. Không song song với: task DevOps/Security khác sửa `templates/deployment.yaml`, `values.yaml`, `values.schema.json` (cùng file; rebase trước merge, các thay đổi env là diff nhỏ nên merge conflict dễ giải).
- Breaking change: No. Hành vi thay đổi: GC chủ động hơn khi sát limit; không đổi API · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria:
  - `helm template` mặc định có `GOMEMLIMIT=400MiB` (hoặc giá trị chốt) trong container web; giá trị < `resources.limits.memory` và >= `resources.requests.memory`.
  - Schema/test từ chối `goMemLimit` >= limit (nếu giữ cơ chế kiểm) hoặc tài liệu ghi quy tắc 80%.
  - Người dùng ghi đè được bằng `extraEnv`/values mà không bị trùng khoá env (kiểm `helm template` không sinh hai `GOMEMLIMIT`).
  - Sau khi có PRF-07: soak 1-2 giờ ở 100 RPS với limit 512Mi không OOMKill và RSS đỉnh < 85% limit; ghi kết quả.
  - (B nếu làm) khi `GOMEMLIMIT` đã đặt thì app KHÔNG ghi đè (test).
- Kế hoạch kiểm thử: `helm lint`/`helm template` + kubeconform trong CI hiện có; test Helm trong `deploy/helm/webkit/tests/`; kiểm thử thủ công bằng soak (PRF-07) với `GODEBUG=gctrace=1` một lần; (B) unit test đọc cgroup file giả.
- Rollback: revert PR hoặc đặt `runtime.goMemLimit: ""` (bỏ env, quay lại hành vi cũ). Không ảnh hưởng dữ liệu.
- Rủi ro & giảm thiểu: đặt quá thấp -> GC chạy liên tục, tăng CPU, p95 tệ hơn (soft limit nên không crash nhưng có thể "death spiral") -> mặc định 80%, đo CPU/p95 ở soak trước/sau; đặt quá cao -> vẫn OOMKill -> 80%; thay đổi `values.yaml` gây checksum rollout -> chỉ pod restart bình thường.

#### PRF-03 Quyết định nén response và tài liệu hoá yêu cầu ingress
- Nguồn: N-19 / PERF-03 · Likely
- Mục tiêu: chốt chính sách bằng ADR và tài liệu để không ai phải đoán. Quyết định đề xuất (cần owner xác nhận, Q1):
  1. **Không thêm gzip middleware on-the-fly cho API JSON** trong lõi. Lý do: (a) BREACH: nén response trộn dữ liệu do kẻ tấn công kiểm soát (query reflected, search term) với bí mật trong cùng body (CSRF token, session/refresh, token API vừa tạo, secret enrollment TOTP/QR, export) cho phép đoán dần qua kích thước; API này có endpoint trả secret một lần (tạo API token, TOTP secret, machine credential sau PR #89), nên nén theo mặc định là rủi ro; (b) streaming export (CSV/NDJSON) cần flush theo từng chunk; middleware nén phải xử lý `http.Flusher`, `Content-Length`, `Range`, và buffer làm tăng RSS (liên quan limit 512Mi); (c) CPU nén tranh với argon2/JSON trên 1000m CPU; (d) ingress/CDN làm việc này tốt hơn, và có thể loại trừ route nhạy cảm.
  2. **Yêu cầu ở ingress/CDN được tài liệu hoá**: nén `text/html, text/css, application/javascript, application/json, image/svg+xml`; KHÔNG nén (hoặc tách location) route trả secret: `POST /api/v1/auth/*`, endpoint cấp token/MFA enroll, export có secret (liệt kê chính xác sau khi grep OpenAPI); mẫu annotation ingress-nginx (`nginx.ingress.kubernetes.io/server-snippets` hoặc ConfigMap `use-gzip`, `gzip-types`, `enable-brotli`) đặt dạng comment trong `values.yaml`, không bật mặc định.
  3. **Trường hợp app terminate TLS trực tiếp (PR #89) hoặc không có ingress**: nén tĩnh bằng PRF-04 (an toàn BREACH vì nội dung tĩnh không có secret, nén một lần lúc build).
  4. NOTES.txt của chart in nhắc nhở: "Ingress phải nén text/js/css/json; xem runbook".
- Priority: P1 · Effort: XS (chỉ tài liệu + ADR + comment values) · Sprint đề xuất: S1
- File/khu vực sẽ sửa:
  - `docs/adr/ADR-response-compression.md` (mới), `docs/DECISIONS.md` (một dòng tham chiếu)
  - `docs/runbook.md` (mục mới "Nén response và ingress", cạnh mục TLS trực tiếp đã có từ PR #89; chú ý hotspot)
  - `deploy/helm/webkit/values.yaml` (chỉ comment mẫu trong `ingress.annotations` dòng 60-63), `deploy/helm/webkit/templates/NOTES.txt`
  - `docs/PERF.md` (ghi rõ "không nén on-the-fly trong app; xem ADR")
- Phụ thuộc: không. Cần Security team xác nhận danh sách route chứa secret (cross-team, đầu vào cho mục 2).
- Song song được với: tất cả task PRF; Không song song với: Documentation team sửa `docs/runbook.md` cùng mục (xếp lịch riêng/rebase), DevOps sửa `values.yaml`/`NOTES.txt`.
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria:
  - ADR có: bối cảnh, 3 phương án (ingress; middleware; tiền nén tĩnh), quyết định, hệ quả, điều kiện xem lại (khi có số đo CPU/RSS và danh sách route an toàn).
  - Runbook có checklist xác minh ingress: lệnh `curl -sI -H 'Accept-Encoding: gzip,br' https://<host>/assets/<file>.js` phải có `Content-Encoding` và API `GET /api/v1/...` ghi chú theo chính sách.
  - Danh sách route "không nén" sinh từ `api/core.openapi.yaml` (liệt kê trong ADR, kèm lệnh grep để người sau tái sinh).
  - Không có thay đổi hành vi runtime.
- Kế hoạch kiểm thử: không có code; kiểm tài liệu bằng link-check/`docs` lint hiện có của CI (job docs nếu có) và rà soát chéo bởi Security; chạy lệnh `curl` mẫu trong môi trường thật khi có (ghi vào PRF-07 như bước xác minh, không chặn).
- Rollback: revert PR tài liệu.
- Rủi ro & giảm thiểu: ADR bị xem là cam kết hiệu năng -> ghi rõ "tuỳ chọn hạ tầng"; danh sách route secret thiếu -> Security review + test OpenAPI (xem PRF-04 test trích route nhạy cảm nếu cần).

#### PRF-04 Phục vụ static asset tiền nén (`.br`/`.gz`) trong spaHandler
- Nguồn: N-19 / PERF-03 (a tuỳ chọn) · Likely
- Mục tiêu: shell SPA nén được kể cả khi không có ingress nén (TLS trực tiếp theo PR #89, docker-compose). Build tạo sẵn `*.js.gz`/`*.br` cạnh file gốc (script hậu build, không thêm dependency runtime); `spaHandler` chọn biến thể theo `Accept-Encoding` (br > gzip), đặt `Content-Encoding`, `Vary: Accept-Encoding`, giữ `Content-Type` của file gốc, `Cache-Control` như cũ; chỉ áp dụng cho `/assets/*` và `index.html`; KHÔNG áp dụng cho `/api/*`. Nén tĩnh nên an toàn BREACH vì nội dung tĩnh không phản chiếu input và không chứa secret.
- Priority: P2 · Effort: S · Sprint đề xuất: S4
- File/khu vực sẽ sửa: `go/webkit/serve.go` (`spaHandler` dòng ~251-275), `go/webkit/serve_test.go` hoặc `go/webkit/spa_test.go` (mới), `web/apps/demo/vite.config.*` hoặc `web/scripts/precompress.mjs` (mới) + `web/package.json` (`build` hook / script mới), `deploy/Dockerfile` (nếu stage web copy dist; kiểm `.gz` đi cùng), `docs/runbook.md`
- Phụ thuộc: PRF-03 (ADR chốt hướng); PRF-05 (cùng vùng build web/budget, để số gzip budget nhất quán: budget đo gzip của file thô, giữ nguyên định nghĩa).
- Song song được với: PRF-08..PRF-11. Không song song với: PRF-01 (cùng `serve.go`), Web team sửa `web/apps/demo/vite.config.*`/`web/package.json` (cùng file).
- Breaking change: No (thêm file `.gz/.br` và header; client không gửi Accept-Encoding vẫn nhận bản thô) · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria:
  - `GET /assets/index-*.js` với `Accept-Encoding: gzip` trả `Content-Encoding: gzip`, `Vary: Accept-Encoding`, `Content-Type: text/javascript...`, body giải nén khớp file gốc; không có header -> bản thô.
  - Không có `.gz` tương ứng -> phục vụ bản thô, không lỗi.
  - Path traversal vẫn bị chặn (test `p := path.Clean` hiện có chạy xanh); `/api/*` không bao giờ bị nén bởi handler này.
  - `Range` request trên biến thể nén trả 200 toàn bộ hoặc 206 đúng (chọn một và ghi test); `ETag/Last-Modified` không mâu thuẫn giữa biến thể.
  - Kích thước `dist` không làm image vượt ngưỡng đã có (đo `docker image` size, chỉ ghi nhận).
- Kế hoạch kiểm thử: unit table-driven với `t.TempDir()` + file giả (gzip/br/không có), test header; kiểm tra `serve_test.go` hiện có (spaHandler traversal) vẫn xanh; e2e Playwright hiện có chạy trên dist có `.gz` (không đổi nội dung); đo trước/sau byte truyền cho shell (một lần, ghi vào PERF.md).
- Rollback: revert PR; hoặc không sinh file nén (feature tự tắt vì thiếu `.gz/.br`) - có thể dùng cờ build bỏ script precompress.
- Rủi ro & giảm thiểu: cache proxy trộn biến thể -> `Vary`; file `.gz` lỗi thời so với gốc sau rebuild -> script xoá và sinh lại mỗi build, test so sánh nội dung; xung đột `serve.go` -> sau PRF-01.

#### PRF-05 Một nguồn cho bundle budget, bỏ gate 200 KB giả
- Nguồn: N-20 / PERF-02, OPS-07 · CONFIRMED
- Mục tiêu: một con số budget duy nhất, nằm trong `web/scripts/check-budget.mjs` (hoặc file cấu hình nhỏ `web/performance-budget.json`), CI chỉ gọi script đó. Xoá step "Check JS shell gzip budget (<= 200 KB, Spec 9.2)" ở `ci.yml:441-447`. Script in số theo từng chunk và ghi vào `$GITHUB_STEP_SUMMARY` (CI) để theo dõi trend; cho phép biến môi trường `BUNDLE_BUDGET_KB` chỉ để thử nghiệm cục bộ, không dùng trong CI. Ghi policy: nâng budget chỉ kèm PR giải trình/ADR ngắn (`docs/DECISIONS.md`). Spec 9.2 nêu 200 KB: ghi chú trong docs rằng 152 KB là ngưỡng nội bộ chặt hơn spec, không mâu thuẫn.
- Priority: P2 · Effort: XS · Sprint đề xuất: S1
- File/khu vực sẽ sửa: `.github/workflows/ci.yml` (xoá khối dòng ~441-447, job `test-web`), `web/scripts/check-budget.mjs`, (tuỳ chọn) `web/performance-budget.json`, `docs/DECISIONS.md`, `docs/PERF.md` (mục bundle), `web/package.json` (không đổi tên script `check:budget`; được `verify` gọi)
- Phụ thuộc: không. Cross-team: DevOps team cũng đụng `ci.yml` (OPS-07 trong N-20 thuộc DevOps/QW-12): thống nhất để Performance sở hữu bước budget, DevOps không sửa cùng khối.
- Song song được với: PRF-01..PRF-04, PRF-07. Không song song với: bất kỳ PR nào khác sửa `ci.yml` job `test-web` (cùng file; đổi nhỏ, rebase).
- Breaking change: No · Public API ảnh hưởng: none (CI/script nội bộ)
- Migration DB: none
- Acceptance criteria:
  - `grep -n "204800\|200 KB" .github/workflows/ci.yml` rỗng; chỉ còn `npm run check:budget`.
  - Chỉ một hằng số budget trong repo (grep `152` trong `web/scripts` chỉ một nguồn; chuỗi in ra lấy từ hằng số).
  - Thêm cố ý ~10 KB (gzip) vào shell (thử trên nhánh) làm job `test-web` đỏ; gỡ ra thì xanh.
  - Job summary hiện bảng chunk gzip + headroom (KB và %).
  - Số headroom trên HEAD được đo lại và ghi (không trích 5,31 KB từ audit).
- Kế hoạch kiểm thử: chạy `npm run build && npm run check:budget` cục bộ/CI; thử nghiệm âm (PR nháp thêm file lớn vào import shell) trước khi merge; (tuỳ chọn) `web/scripts/check-budget.test.mjs` cho hàm tính tổng, chạy bởi `npm test`.
- Rollback: revert PR (khôi phục step cũ).
- Rủi ro & giảm thiểu: gate 152 KB sát (headroom ~3,5% theo audit) làm PR vô hại đỏ -> PRF-06; không loosening scanner nào ở đây.

#### PRF-06 Tạo headroom bundle (i18n/schema ra khỏi initial) - theo số đo
- Nguồn: N-20 / PERF-01 · CONFIRMED (Low)
- Mục tiêu: tăng headroom lên >= 10 KB (~7%) mà KHÔNG nâng budget, bằng cách đo và cắt: chạy `vite-bundle-visualizer` một lần ghi kết quả; ứng viên: nạp namespace i18n theo route (initial `i18n` ~17,7 KB gzip), kiểm `index` có kéo `schemas-*.js` không, tách phụ thuộc chỉ dùng ở trang con. Chỉ làm sau khi có số đo HEAD (PRF-05). Nếu cắt không đạt thì chốt policy "nâng budget cần ADR" thay vì ép code (acceptance thay thế).
- Priority: P3 · Effort: S-M · Sprint đề xuất: S5
- File/khu vực sẽ sửa: `web/apps/demo/vite.config.*`, `web/packages/webkit-app/src/i18n/*` (loader namespace; chạm file i18n mà Web/i18n team và PR dịch cũng sửa), `web/apps/demo/src/**` (điểm vào), `docs/PERF.md`
- Phụ thuộc: PRF-05. Cross-team: Web/Code Quality team (nếu tách `createApp.tsx` 951 dòng, N-21) - cùng khu vực, nên làm trước hoặc sau, không song song; nếu i18n đổi cách nạp phải giữ `npm run check:i18n`.
- Song song được với: task Go. Không song song với: Web refactor `createApp.tsx`/i18n.
- Breaking change: No nếu giữ nguyên API `@hieunyit/webkit-app`; nạp i18n lazy có thể đổi thời điểm khả dụng của chuỗi -> kiểm không có flash khoá trống · Public API ảnh hưởng: none dự kiến (`@hieunyit/webkit-app` i18n export giữ nguyên; kiểm `api-extractor`/typecheck)
- Migration DB: none
- Acceptance criteria: headroom >= 10 KB so với budget hiện hành trên build CI; `check:i18n`, `npm test`, Playwright e2e/axe xanh; không có chuỗi hiện khoá thô ở lần render đầu (test e2e kiểm tiêu đề trang đăng nhập); LCP lab không xấu hơn (so 5 lần Lighthouse trước/sau, chỉ chỉ báo).
- Kế hoạch kiểm thử: vitest cho loader; e2e Playwright hiện có; `check:budget` trước/sau; đo 5 lần chạy build để loại nhiễu (build xác định nên 1 lần là đủ cho size, nhưng ghi commit).
- Rollback: revert PR; kích thước quay lại như cũ.
- Rủi ro & giảm thiểu: flash nội dung/ngôn ngữ -> giữ ngôn ngữ mặc định trong initial, lazy các ngôn ngữ còn lại; xung đột với Web team -> khoá vùng bằng điều phối sprint.

#### PRF-07 Phương pháp đo và tái đo end-to-end trên DB tạm (EC-02)
- Nguồn: EC-02 / PERF-08, PERF-06 · Likely
- Mục tiêu: tái đo startup, RSS, p50/p95/p99 HTTP+DB trên HEAD tại một máy/DB tạm, ghi môi trường, so với `docs/PERF.md`; đây là điều kiện tiên quyết để đặt ngưỡng cho PRF-08..PRF-10 và chọn GOMEMLIMIT (PRF-02). Đây là task đo, không sửa mã sản phẩm; chỉ sửa script đo để bảo vệ dev DB.
- **Phương pháp**:
  1. Môi trường: máy riêng hoặc runner cố định; ghi vào `env.txt` mỗi lần: commit, `go version`, kernel, CPU model + số lõi, governor, RAM, load average 1/5/15 phút trước và sau, Postgres version + các tham số (`shared_buffers`, `max_connections`, `synchronous_commit`), k6 version, kích thước dataset (50k users/200k audit/50k jobs/50k resources như PERF.md), cờ cấu hình server (`db.max_conns`, hash_chain bật/tắt, Redis có/không).
  2. DB tạm: bắt buộc DB mới do script tạo (`PERF_DB=webkit_perf_<ts>`); `setup.sh` phải TỪ CHỐI chạy khi DB name không khớp `^webkit_(perf|g6|soak)[_a-z0-9]*$` hoặc host khác `localhost/127.0.0.1/socket` mà không có cờ `--i-know`; không bao giờ dùng DB dev (`webkit`). Xoá DB sau khi đo (trap EXIT) trừ khi `KEEP=1`.
  3. Cách ly nhiễu: chỉ đo khi load average 1 phút < 25% số lõi (script đợi/huỷ); không chạy song song agent/test khác; một workload mỗi lần; warm-up 30 s loại khỏi thống kê; `DUR>=60` cho k6 (PERF.md dùng 15-20, quá ngắn cho p99).
  4. Số lần chạy: mỗi kịch bản k6 chạy 5 lần xen kẽ thứ tự (A B C, C B A...) khởi động lại server giữa các lần đo startup; báo cáo trung vị, min, max và CV; startup/RSS: 10 lần khởi động lạnh (đo từ exec đến `/readyz` 200; RSS sau warm-up 60 s và sau tải). Soak 1-2 giờ một lần ở 100 RPS với pprof bật (PRF-01) để lấy goroutine/heap đầu và cuối (đóng đề xuất PERF.md).
  5. Thống kê: không dùng trung bình; p50/p95/p99 từ k6 `--summary-export`; so sánh với PERF.md bằng tỷ lệ trung vị mới/cũ; nhiễu ước lượng từ CV 5 lần.
  6. Ghi: kết quả thô vào artifact/`.orch`-style thư mục ngoài repo; chỉ bảng tóm tắt vào PERF.md (PRF-12).
- **Acceptance** (chuẩn kiểm): mỗi chỉ số chính (login, users, resources, user_get, write p95; startup; RSS idle; goroutine/RSS soak) nằm trong **±30%** số PERF.md, hoặc PERF.md được cập nhật số mới kèm ngày/commit/môi trường và ghi nguyên nhân khác biệt (tính năng mới: hash chain, AccessLog, otel, Redis limiter). Nếu ngoài ±30% và không giải thích được -> mở issue hồi quy, không đặt ngưỡng CI từ số đó.
- Priority: P1 (chặn PRF-08..PRF-10, PRF-02 hiệu chỉnh) · Effort: M · Sprint đề xuất: S1 (script bảo vệ + bắt đầu), S2 (đo và chốt)
- File/khu vực sẽ sửa: `tools/perf/setup.sh` (guard tên DB, `PERF_DB`), `tools/perf/run.sh`, `tools/perf/soak.sh`, `tools/perf/k6.js` (thêm tham số `SEED`, `WARMUP`, tách token, `DUR`), `tools/perf/env-capture.sh` (mới), `tools/perf/startup.sh` (mới: đo startup/RSS), `tools/perf/README.md` (mới, hoặc mục trong `docs/PERF.md`), `docs/PERF.md` (chỉ sau khi đo, xem PRF-12)
- Phụ thuộc: PRF-01 (pprof, cho soak; nếu chưa merge, soak vẫn đo RSS/goroutine qua `/metrics`), TST (Testing team) cách ly DB test chỉ gián tiếp (cùng chủ đề tên DB; PRF-07 dùng quy ước tên riêng, không phụ thuộc).
- Song song được với: PRF-01..PRF-05. Không song song với: PRF-10 (cùng `tools/perf/*`), PRF-12 (cùng PERF.md, tuần tự).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none (script tạo và xoá DB tạm; không chạm migration repo)
- Acceptance criteria: ngoài bảng ±30% ở trên: (a) chạy `setup.sh` với `PERF_DB=webkit` bị từ chối (test bash đơn giản trong `tools/perf/`); (b) `env.txt` có đủ trường liệt kê; (c) script từ chối chạy khi load quá cao (lệnh override có ghi vào env.txt); (d) báo cáo ghi số lần chạy và CV; (e) dev DB không bị thay đổi (so `\l` và checksum schema trước/sau không bắt buộc, chỉ cần tên DB guard).
- Kế hoạch kiểm thử: smoke thủ công script guard (3 tên DB: hợp lệ, `webkit`, host từ xa); chạy full method một lần trên máy tham chiếu; không có CI job (đo trên máy tham chiếu). Kiểm chéo: chạy `tools/core-api-bench/run.sh small` một lần để chắc DB tạm tương thích.
- Rollback: script thay đổi -> revert PR; DB tạm bị xoá nên không có dữ liệu cần rollback; PERF.md cập nhật theo PRF-12 revert độc lập.
- Rủi ro & giảm thiểu: máy dùng chung nhiễu (audit ghi load 2-12) -> guard load + 5 lần + CV; khác biệt kiến trúc máy -> không so tuyệt đối giữa máy, chỉ so cùng máy; đo nhầm vào DB dev -> guard tên.

#### PRF-08 Benchmark Go cho HTTP middleware chain + gate không flake
- Nguồn: PERF-05 · Confirmed
- Mục tiêu: bench không cần DB cho chuỗi `StandardPreAuth` (RequestID, SecurityHeaders, AccessLog, rate limit memory backend, BodyLimit, request validation) và pagination encode/decode, serialization JSON của một danh sách 200 dòng qua `httpx`. Thêm job CI `perf-bench` (cùng workflow `ci.yml`, hoặc workflow riêng để không làm chậm PR chính): chạy base và head trong CÙNG job, tuần tự xen kẽ, `-count=10 -benchmem`, so bằng `benchstat`. **Gate**: allocs/op và B/op (xác định) blocking nếu tăng > 10% và p<0.05; ns/op chỉ advisory (comment trong job summary) cho tới khi CV baseline < 10% qua >= 10 lần chạy runner; nâng thành blocking (+50%) chỉ bằng PR riêng có số đo.
- Priority: P2 · Effort: M · Sprint đề xuất: S3
- File/khu vực sẽ sửa: `go/internal/platform/middleware/bench_test.go` (mới), `go/internal/platform/httpx/bench_test.go` (mới, nếu package tồn tại; kiểm tên), `go/internal/platform/pagination/*_test.go` (bench), `go/internal/platform/reqvalidate/reqvalidate_test.go` (giữ `BenchmarkM_8_Overhead`), `.github/workflows/ci.yml` (job mới `perf-bench`) hoặc `.github/workflows/perf-bench.yml` (mới; khuyến nghị tách file để tránh xung đột), `tools/perf/benchcmp.sh` (mới: chạy base/head + benchstat, in bảng), `docs/PERF.md` (mục "Gate HTTP/microbench")
- Phụ thuộc: PRF-07 (phương pháp + biết CV runner). Cross-team: DevOps (pin `benchstat` bằng commit/hash, theo quy ước pin của repo; không `@latest`).
- Song song được với: PRF-09, PRF-11, PRF-01. Không song song với: các PR khác sửa `ci.yml` (nếu tách workflow riêng thì không xung đột); Code Quality team đổi tên/refactor `middleware.go` (cùng package; chỉ thêm file `_test.go` nên ít xung đột).
- Breaking change: No (chỉ thêm test/CI) · Public API ảnh hưởng: none (bench dùng package `internal`, không tăng bề mặt `apisurface`)
- Migration DB: none
- Acceptance criteria:
  - >= 6 benchmark mới chạy xanh với `-run '^$' -bench . -benchmem`: chain đầy đủ cho `GET /api/v1/users` stub, chain khi 401 sớm, SecurityHeaders only, AccessLog (writer rỗng), pagination encode/decode, JSON list 200 dòng.
  - Job chạy base/head và in bảng benchstat trong summary; thời gian job < 10 phút.
  - Thử nghiệm âm: PR nháp thêm alloc thừa (ví dụ `fmt.Sprintf` trong `AccessLog` mỗi request) làm job đỏ ở allocs; PR nháp thêm `time.Sleep(20ms)` KHÔNG làm đỏ ở giai đoạn advisory nhưng hiện cảnh báo trong summary (bắt bởi k6 nightly PRF-10).
  - 10 lần chạy trên master liên tiếp: không có false-positive blocking (đếm và ghi).
- Kế hoạch kiểm thử: các bench là test; thêm `go vet` và `go test -run '^$' -bench . -benchtime=1x` vào `test-go` (smoke nhanh, chỉ chắc bench biên dịch và không panic); chạy 10 lần job trên master để đo CV; so sánh hai tiến trình khác nhau để kiểm soát nhiễu.
- Rollback: gỡ job (revert PR) hoặc đặt job thành `continue-on-error: true` ngay; không ảnh hưởng mã sản phẩm.
- Rủi ro & giảm thiểu: runner nhiễu -> chỉ gate allocs; benchstat cần nhiều mẫu -> `-count=10`; thời gian PR tăng -> chạy job chỉ khi diff chạm `go/internal/platform/**`, `go/webkit/**` (paths filter), nightly chạy đủ.

#### PRF-09 Benchmark đường ghi (write path) với testkit
- Nguồn: PERF-05 · Confirmed
- Mục tiêu: bench/regression cho một ghi có audit qua toàn stack (`go/testkit` full server): `POST` tạo group/resource, gồm hash_chain bật và tắt, đo ns/op, allocs/op, SQL/request (đã có `testkit/querycount.go`, `sqlbudget_test.go`). Dùng DB thử qua `WEBKIT_TEST_DB` trên DB tạm của job. Đo song song `b.RunParallel` (1, 4, 10 goroutine) để thấy trần hash_chain 200-245 ghi/s (PERF-07: số tái đo ghi vào sizing; không đổi chain).
- Priority: P2 · Effort: M · Sprint đề xuất: S3-S4
- File/khu vực sẽ sửa: `go/testkit/bench_write_test.go` (mới) hoặc `go/internal/core/<pkg>/bench_test.go`; `.github/workflows/perf-bench.yml` (job có service Postgres, chạy trong workflow riêng của PRF-08); `docs/PERF.md`
- Phụ thuộc: PRF-08 (workflow khung), PRF-07 (baseline), Testing team: cách ly DB test (N-14, TEST-02: một biến env `WEBKIT_TEST_DB` có guard DROP) - bench phải dùng schema/DB tạo riêng và không DROP bất kỳ DB nào ngoài tên bench; nếu Testing chưa xong thì PRF-09 tự tạo DB `webkit_bench_<rand>` và tự xoá.
- Song song được với: PRF-08 (khác file test), PRF-10. Không song song với: Testing team sửa `go/testkit/testkit.go` (cùng package; thêm file mới nên ít xung đột nhưng helper dùng chung có thể đổi chữ ký).
- Breaking change: No · Public API ảnh hưởng: none (go/testkit là internal? kiểm `apisurface_test.go`: nếu `go/testkit` thuộc 20 gói public thì chỉ thêm file `_test.go`, không đổi export)
- Migration DB: none (dùng migration hiện có; không tạo migration)
- Acceptance criteria: bench chạy xanh; allocs/op và SQL/request ghi vào baseline; gate allocs/SQL (xác định) tăng > 10% -> đỏ; ns/op advisory; chạy được cục bộ với `WEBKIT_TEST_DB`; bị bỏ qua (skip) rõ ràng khi không có DB (như test khác); không để lại DB/schema rác.
- Kế hoạch kiểm thử: chính bench; một test sanity (`TestBenchWriteSetup`) kiểm helper tạo/xoá DB; chạy với `-race` không bắt buộc (bench không chạy race); thử âm: thêm một truy vấn thừa -> SQL/request vượt -> đỏ.
- Rollback: revert PR / `continue-on-error`.
- Rủi ro & giảm thiểu: DB thử trong CI chậm hơn dev -> không gate ns/op; test flake do DB shared -> DB riêng mỗi job; vi phạm quy ước DB tạm -> guard tên (cùng PRF-07).

#### PRF-10 k6 nightly trên DB tạm với ngưỡng từ baseline
- Nguồn: PERF-05, EC-02 / PERF-06 · Confirmed
- Mục tiêu: job nightly (workflow mới `perf-http-nightly.yml` hoặc thêm job vào `perf-nightly.yml`) chạy server `cmd/server` thật + k6 `ONLY=users,user_get,write,login` (DUR >= 60, 3 lần, trung vị) trên Postgres service container (DB tạo riêng trong job, tên `webkit_perf_ci`; không có DB dev trong CI nên không rủi ro, nhưng giữ guard), image k6 pin theo digest. Ngưỡng k6 `p(95)`: **chỉ đặt sau khi có >= 10 lần chạy nightly ở chế độ ghi nhận (không gate)**; công thức: `threshold = max(2 x median(p95 của 10 lần), floor theo spec)` làm tròn; artifact lưu `results.json` + `env.txt` 30 ngày; thêm mô tả xử lý run đỏ (hạn 3 ngày làm việc, issue tự mở: `if: failure()` tạo issue qua `gh` với quyền `issues: write`, tối thiểu quyền). Giai đoạn 1 (tuần đầu): non-blocking, chỉ upload. Giai đoạn 2: bật threshold.
- Priority: P2 · Effort: M · Sprint đề xuất: S4 (ghi nhận), S5-S6 (bật ngưỡng sau >= 10 đêm)
- File/khu vực sẽ sửa: `.github/workflows/perf-nightly.yml` (hoặc file mới), `tools/perf/setup.sh`, `tools/perf/run.sh`, `tools/perf/k6.js` (đọc ngưỡng từ file `tools/perf/thresholds.json` thay vì hard-code `p95[n]`), `tools/perf/thresholds.json` (mới), `tools/perf/ci-run.sh` (mới), `docs/PERF.md`, `docs/RELEASING.md` (tham chiếu bước kiểm hiệu năng nếu cần)
- Phụ thuộc: PRF-07 (guard + method + k6 tham số), PRF-08 (khung artifact/benchstat), PRF-01 (tuỳ chọn: thu heap profile làm artifact). Quyền ghi issue: DevOps duyệt `permissions`.
- Song song được với: PRF-09, PRF-11. Không song song với: PRF-07 (cùng `tools/perf/*`; làm tuần tự), PRF-12.
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none (chạy migration hiện có trên DB tạm của job)
- Acceptance criteria:
  - Job chạy xanh >= 10 đêm liên tiếp ở chế độ ghi nhận; bảng p50/p95/p99, RPS, lỗi% xuất vào summary.
  - `thresholds.json` được sinh từ số đo thật (ghi nguồn: run IDs), không từ số đoán; PR bật ngưỡng nêu rõ các số đó.
  - Thử âm: PR nháp thêm `time.Sleep(20ms)` vào handler `GET /users/{id}` làm job đỏ ở giai đoạn 2 (đúng với verification của PERF-05).
  - Không có secret lộ trong log; DB tạm bị huỷ cùng service container.
  - Run đỏ có quy trình xử lý ghi trong `docs/PERF.md`.
- Kế hoạch kiểm thử: `workflow_dispatch` thủ công vài lần trước khi bật schedule; kiểm `actionlint` (job lint hiện có nếu có); `shellcheck` script mới; chạy k6 với `--no-thresholds` giai đoạn 1.
- Rollback: tắt schedule trong workflow (revert) hoặc `continue-on-error: true`; không ảnh hưởng PR gate.
- Rủi ro & giảm thiểu: runner chia sẻ làm p95 dao động -> ngưỡng 2x median và 3 lần chạy; thời gian chạy dài (seed 50k) -> `timeout-minutes: 45`; kéo image k6 chậm -> pin digest + cache; false alarm làm "thông báo watcher" mệt -> giai đoạn 1 non-blocking.

#### PRF-11 Benchmark throughput dispatcher jobs/outbox (phối hợp N-08, Core team sửa)
- Nguồn: N-08 / ST-06 / CORE-02 · Medium (đo cho Core)
- Mục tiêu: cung cấp đo xác định trước/sau cho Core team khi họ thêm timeout handler và tách reclaim: benchmark `go/internal/core/jobs` (claim -> run handler giả -> complete) với N job (1k, 10k) ở `Concurrency` 1/4/8, ghi jobs/s, độ trễ claim, số truy vấn/job; thêm kịch bản "handler chậm/treo" (handler ngủ quá timeout) để Core dùng kiểm hành vi mới. Ta KHÔNG sửa `jobs.go`. Thỏa thuận: Core mở PR sửa; Performance cung cấp bench và baseline TRƯỚC khi PR của họ merge (baseline cần thiết để chứng minh không hồi quy throughput); kết quả đính kèm vào PR của Core.
- Priority: P2 · Effort: S-M · Sprint đề xuất: S3 (baseline trước khi Core sửa; Core ST-06 theo kế hoạch ở S4)
- File/khu vực sẽ sửa: `go/internal/core/jobs/bench_test.go` (mới), có thể `go/internal/core/jobs/export_test.go` nếu cần truy cập nội bộ, `docs/PERF.md`
- Phụ thuộc: DB thử (cùng PRF-09, `WEBKIT_TEST_DB`); PRF-08 khung workflow (tuỳ chọn, chạy nightly thay vì mỗi PR). Cross-team: Core team (CORE-xx: N-08) sửa `jobs.go:645-690,1119`; phải thống nhất tên API test hook; Testing team cách ly DB.
- Song song được với: PRF-09, PRF-10. Không song song với: Core PR sửa `go/internal/core/jobs/*` (cùng package; PRF-11 chỉ thêm file `_test.go` mới nên ít xung đột, nhưng nếu Core đổi chữ ký nội bộ thì bench phải cập nhật: phối hợp merge bench trước).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria: bench chạy được với `WEBKIT_TEST_DB`, skip khi không có DB; baseline (jobs/s, truy vấn/job, p95 claim) ghi vào PERF.md với commit và môi trường; Core PR N-08 so được trước/sau bằng cùng lệnh; không có sleep thật dài làm bench > 2 phút.
- Kế hoạch kiểm thử: chính bench + một test xác định cho kịch bản handler treo (chỉ kiểm dispatcher không đứng yên nếu Core đã sửa, nếu chưa thì đánh dấu `t.Skip("N-08")` để không đỏ giả).
- Rollback: revert PR (chỉ file test).
- Rủi ro & giảm thiểu: bench phụ thuộc chi tiết nội bộ jobs -> viết qua API công khai của service (`Enqueue`, worker run), tránh gọi hàm không export; DB chung nhiễu -> số liệu xác định (truy vấn/job) gate, jobs/s advisory.

#### PRF-12 Cập nhật PERF.md và hiệu chỉnh smoke (sau khi đo)
- Nguồn: EC-02 / PERF-06, PERF-08 · Likely
- Mục tiêu: sau PRF-07/09/10, cập nhật `docs/PERF.md`: bảng số mới có ngày/commit/môi trường; sửa mục argon2 lỗi thời ("heap ~400 MB", `password.go:32` chỉ cho <= 4 đồng thời); đánh dấu soak 12-12 là lịch sử, thêm soak mới; ghi rõ phạm vi 3 tầng R-09 (smoke chỉ SQL đọc) và thêm tầng HTTP/microbench mới; hiệu chỉnh `tools/core-api-bench/budgets/small.txt` bằng p95 đo trên runner GitHub sau >= 10 PR (PERF-06). KHÔNG nới `standard.txt`/`large.txt` (ngân sách sản phẩm; `perf-large.yml` ghi rõ "never fixed by raising the budget"); nếu `small.txt` cần đổi, đổi theo p95 runner, có số liệu 10 run đi kèm, owner duyệt.
- Priority: P2 · Effort: S · Sprint đề xuất: S5
- File/khu vực sẽ sửa: `docs/PERF.md`, `tools/core-api-bench/budgets/small.txt`, `docs/runbook.md` (sizing)
- Phụ thuộc: PRF-07, PRF-08/09/10/11 (số), PRF-02 (số RSS). Cross-team: Documentation team (DOC) sở hữu rà soát chéo `docs/*`; xác nhận không chồng lên task "số liệu lệch" N-13.
- Song song được với: task Go khác. Không song song với: Documentation PR sửa `docs/PERF.md`/`docs/runbook.md`, PRF-07/PRF-10 (tuần tự).
- Breaking change: No · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria: mỗi bảng số trong PERF.md có ngày + commit + máy; không còn "~400 MB" argon2; có mục "Phạm vi gate hiệu năng" liệt kê 4 tầng; `small.txt` mới có comment nguồn; `perf-smoke` xanh 10/10 lần PR liên tiếp (đếm flake, mục tiêu 0).
- Kế hoạch kiểm thử: `tools/core-api-bench/run.sh small --check` cục bộ (corebench `check` hỏng khi ngân sách trỏ truy vấn không còn); CI `perf-smoke` 10 lần; link-check docs.
- Rollback: revert PR; số cũ trong git history.
- Rủi ro & giảm thiểu: siết ngân sách quá mạnh làm flake -> dùng p95 runner x hệ số, không siết nếu CV > 20%; nới trái ý nghĩa gate -> chỉ nới cho `small` (smoke), giữ nguyên sản phẩm.

#### PRF-13 Theo dõi kích thước binary và allocs reqvalidate (tuỳ chọn)
- Nguồn: PERF Measurements (67,2 MiB / 48,8 MiB stripped; reqvalidate 94 allocs vs 66 tài liệu) · Info
- Mục tiêu: (a) in kích thước binary `cmd/server` (đã `-s -w`) vào job summary mỗi PR build image, cảnh báo (không fail) khi > +10% so master; (b) đối chiếu số allocs reqvalidate (`PERF.md` M5: 66) với đo mới, cập nhật PERF.md hoặc mở issue nếu allocs thật tăng (đã có bench; PRF-08 sẽ gate allocs).
- Priority: P3 · Effort: XS · Sprint đề xuất: S6
- File/khu vực sẽ sửa: `.github/workflows/ci.yml` (job build/docker, chỉ thêm step summary; hotspot) hoặc workflow mới, `docs/PERF.md` (mục M5, dòng 193-204)
- Phụ thuộc: PRF-08, PRF-12. Song song được với: mọi task. Không song song với: sửa `ci.yml` cùng job.
- Breaking change: No · Public API ảnh hưởng: none · Migration DB: none
- Acceptance criteria: summary có kích thước; cảnh báo khi +10%; PERF.md ghi allocs hiện tại với commit.
- Kế hoạch kiểm thử: chạy workflow trên PR nháp.
- Rollback: revert PR.
- Rủi ro & giảm thiểu: kích thước thay đổi theo phiên bản Go/dep -> chỉ cảnh báo.


### Testing Team

#### TST-01 Bật branch protection cho master (cổng PR + required checks) và sửa `cancel-in-progress` trên push
- Nguồn: N-02 / TEST-01, SEC-05 · CONFIRMED (git) / UNVERIFIED (protection)
- Mục tiêu: CI là cổng trước merge thật. Không ai (kể cả agent) đẩy thẳng vào master mà không qua PR xanh.
- Priority: **P0** · Effort: XS · Sprint đề xuất: **S1** (ngày đầu)
- File/khu vực sẽ sửa:
  - Cài đặt GitHub (ngoài repo): **owner phải duyệt và thực hiện** (tôi không áp dụng thay owner).
  - `.github/workflows/ci.yml:14-16` (`concurrency.cancel-in-progress`): đổi thành `${{ github.event_name == 'pull_request' }}` để run trên push vào master không bị huỷ.
  - `.github/CODEOWNERS`: thêm dòng catch-all `*  @hieunyit` ở **đầu file** (các dòng sau ghi đè theo quy tắc "khớp cuối cùng thắng", nên chỉ thêm, không đổi dòng cũ).
  - Lưu bản cấu hình dưới dạng JSON để khôi phục: `.github/branch-protection.json` (không chứa secret).
- Phụ thuộc: không. Cần owner trả lời 3 câu hỏi ở mục 7 (tập required check, số approval, enforce_admins).
- Song song được với: mọi task. **Không song song với** chỉnh sửa `ci.yml` của team khác trong cùng PR (cùng file): tách PR riêng, nhỏ, merge trước.
- Breaking change: No (quy trình, không đổi API) · Public API ảnh hưởng: none
- Migration DB: none
- Cấu hình đề xuất (tập required check theo `name:` trong `ci.yml`, kiểm lại bằng `gh api repos/hieunyit/webkit/commits/<sha>/check-runs --jq '.check_runs[].name'` trên một PR run xanh):
  - Bắt buộc từ ngày 1: `Lint (Go, Web, OpenAPI Spectral, Helm)`, `actionlint (workflow syntax)`, `OpenAPI Breaking Change Check (oasdiff)`, `core_api catalog compatibility (make core-api-compat)`, `Rolling upgrade and image rollback`, `Go Unit & Integration Tests`, `Plugins (webkit-plugin check)`, `Plugins (generated CRUD sample)`, `Frontend Tests & Bundle Budget`, `API Contract (Schemathesis) & E2E (Playwright + axe)`, `E2E real (Playwright + Go binary + Postgres)`, `Security Scan (SEC-16 & SEC-24)`, `Contract fuzz (schemathesis)`.  Đây là **13 job** (đối chiếu với con số "13" của owner).
  - Để owner quyết định thêm hay không: `Changeset present (web/packages)` (chỉ chạy khi có thay đổi trong web/packages, nên có thể bị skipped), `Performance smoke (core-api-bench, Small)`, `Build Image, Trivy Scan, SBOM & Cosign Sign`, `DAST (OWASP ZAP baseline, spec 9)`. Không đặt build-image/dast làm required ở S1 vì chúng phụ thuộc chuỗi `needs` và chạy lâu; chúng vẫn chạy trên PR.
  - Lệnh áp dụng (owner chạy; `contexts` là danh sách 13 tên ở trên; không dùng `--input` với secret):
    `gh api -X PUT repos/hieunyit/webkit/branches/master/protection --input .github/branch-protection.json`
    với JSON gồm: `required_status_checks {strict: false, contexts: [...]}`, `enforce_admins: false` (giai đoạn đầu để owner có đường thoát; đặt `true` khi TST-05 xong), `required_pull_request_reviews {require_code_owner_reviews: true, required_approving_review_count: <0 hoặc 1, xem câu hỏi owner>, dismiss_stale_reviews: true}`, `restrictions: null`, `allow_force_pushes: false`, `allow_deletions: false`, `required_conversation_resolution: true`. Không bật `required_linear_history` vì repo dùng merge commit (`Merge pull request #89`).
  - Lưu ý gói GitHub: repo private cần plan hỗ trợ branch protection/ruleset. Nếu API trả 403 `Upgrade to GitHub Pro`, dùng phương án thay thế của audit (TST-05 job gom + kiểm tra định kỳ bằng script) và ghi rõ đây là "giảm thiểu, không phải cưỡng chế".
  - Code Owner review: `CODEOWNERS` chỉ có một owner `@hieunyit`; tác giả PR không tự duyệt được PR của mình. Nếu owner cũng là tác giả duy nhất, bật `require_code_owner_reviews` sẽ chặn chính owner. Đây là quyết định của owner (mục 7): hoặc thêm người duyệt thứ hai, hoặc chỉ bật code-owner review cho các đường dẫn nhạy cảm và để owner dùng quyền bypass có ghi nhận.
- Acceptance criteria:
  - `gh api repos/hieunyit/webkit/branches/master/protection` trả **200** (hiện 404 theo 07), có `required_status_checks.contexts` đúng 13 tên, `required_pull_request_reviews` có `require_code_owner_reviews`, `allow_force_pushes.enabled == false`.
  - Thử `git push origin HEAD:master` từ một nhánh thử (không có thay đổi vô hại ngoài một commit rỗng trên nhánh tạm đã thoả thuận) bị từ chối (`GH006 Protected branch update failed`). Nếu owner không muốn thử trên master thật, dùng nhánh thử phù hợp quy tắc bằng một ruleset áp dụng cho `refs/heads/protect-test`.
  - Một PR cố ý làm đỏ một check (ví dụ `lint`) không merge được (nút merge bị khoá).
  - Một push vào master (merge PR xanh) cho kết quả **đủ 13 check có trạng thái**, không bị `cancelled` do `cancel-in-progress` (kiểm bằng `gh run list --branch master --limit 10`: không có `cancelled` mới do push dồn).
  - `.github/branch-protection.json` có trong repo và khớp với cấu hình đang áp dụng (so sánh bằng `gh api ... | jq -S` với `jq -S` của tệp).
- Kế hoạch kiểm thử: không có test mã. Kiểm chứng bằng `gh api`, một PR đỏ thử nghiệm và một PR xanh thật (ví dụ chính PR đổi `ci.yml`). `actionlint` (job có sẵn) kiểm cú pháp `ci.yml`.
- Rollback: `gh api -X DELETE repos/hieunyit/webkit/branches/master/protection` (tức thì, không đụng dữ liệu). Revert PR đổi `cancel-in-progress` bằng `git revert`. Nếu một required check bị treo vì job đổi tên, owner tạm gỡ check đó khỏi `contexts` (hướng dẫn trong `docs/RELEASING.md` hoặc CONTRIBUTING, do Documentation team viết, tôi chỉ cung cấp nội dung).
- Rủi ro & giảm thiểu: (1) Đổi tên một job làm required check "treo mãi ở trạng thái Expected" và khoá mọi PR → TST-05 (job gom) loại rủi ro này; trong lúc chờ, quy ước: đổi `name:` job phải kèm cập nhật `.github/branch-protection.json` trong cùng PR. (2) Owner tự khoá mình → `enforce_admins: false` ở giai đoạn đầu. (3) `Changeset present`/job có `if:` bị skipped bị coi là đạt: chấp nhận, vì mục đích của nó là điều kiện, không phải cổng cứng.

#### TST-02 Helper test DB dùng chung, guard `DROP`, gộp tên biến env, Makefile forward và `-p 1`
- Nguồn: N-14 / TEST-02, TEST-07 · CONFIRMED
- Mục tiêu: ngăn mất dữ liệu DB dev khi chạy test; một tên biến duy nhất; `make test` chạy đúng các test auth/sso/me; **enabler** cho integration test của Core team.
- Priority: **P1** (nâng so với 12) · Effort: S · Sprint đề xuất: **S1** (merge sớm, trước khi Core viết test DB mới)
- File/khu vực sẽ sửa:
  - Mới: `go/internal/testdb/testdb.go`, `go/internal/testdb/testdb_test.go` (package `internal`, không phải API công khai, không nằm trong `go/internal/apisurface`).
  - Sửa chỉ 3 fixture có `DROP SCHEMA core`: `go/internal/core/auth/flow_test.go:69-82`, `go/internal/core/sso/sso_test.go:~360-365`, `go/internal/core/me/me_test.go:~55-58` (đọc URL và reset qua helper). 54 file còn lại đọc `WEBKIT_TEST_DB` **chưa đổi** ở task này (xem TST-06).
  - `Makefile:2` (thêm `-e WEBKIT_TEST_DB_URL -e WEBKIT_TEST_ALLOW_DROP -e WEBKIT_TEST_REQUIRE_DB`), `Makefile:6` (`go test -p 1 ./...` khi có DB), mục tiêu mới `make test-db` và `make test-integration` (compose Postgres/Redis riêng, DB tên `webkit_test`).
  - `.github/workflows/ci.yml` bước `test-go` (dòng ~241-246): thêm `WEBKIT_TEST_ALLOW_DROP: "1"` (DB CI tên `webkit`, đây là DB dùng một lần của service container).
  - `docker-compose.yml`: thêm service/profile `db-test` (hoặc DB thứ hai trong cùng instance). Chỉ thêm, không đổi service `db` hiện có.
- Thiết kế helper (hợp đồng cho Core team dùng ngay):
  - `testdb.URL(t) string`: đọc `WEBKIT_TEST_DB`; nếu rỗng, rơi về `WEBKIT_TEST_DB_URL` (alias **deprecated**, ghi log `t.Log` một lần); nếu cả hai rỗng: `t.Skip`, trừ khi `WEBKIT_TEST_REQUIRE_DB=1` thì `t.Fatal` (nối với TST-03).
  - `testdb.ResetCore(t, pool)`: chỉ cho phép `DROP SCHEMA core CASCADE` nếu một trong hai điều kiện đúng: `current_database()` khớp `(^|_)test($|_)` hoặc `WEBKIT_TEST_ALLOW_DROP=1`. Không thì `t.Fatalf` với thông báo rõ ràng (tên DB, hướng dẫn đặt cờ). Đăng ký `t.Cleanup` đúng một lần.
  - Không đổi hành vi test hiện có khi cờ/DB hợp lệ.
- Phụ thuộc: không (đứng đầu chuỗi). TST-03, TST-06 phụ thuộc task này.
- Song song được với: TST-01, TST-04, TST-07, TST-08, TST-09. **Không song song với** mọi PR của Core team sửa 3 file fixture auth/sso/me (xung đột file) và PR sửa `Makefile` của team khác (xem hotspot).
- Breaking change: No (biến cũ vẫn chạy, chỉ thêm cảnh báo) · Public API ảnh hưởng: none
- Migration DB: none
- Acceptance criteria:
  - Chạy `go test ./go/internal/core/auth` với `WEBKIT_TEST_DB_URL` trỏ DB tên `webkit` và **không** đặt `WEBKIT_TEST_ALLOW_DROP`: test **fail** với thông báo từ chối, schema `core` còn nguyên (kiểm bằng `\dn` trước/sau).
  - Với DB tên `webkit_test` hoặc có `ALLOW_DROP=1`: chạy như cũ, kết quả tương đương.
  - `grep -rn "DROP SCHEMA IF EXISTS core" go --include=*_test.go` chỉ còn trong `go/internal/testdb`.
  - `make test` với `WEBKIT_TEST_DB` đặt: auth/sso/me **chạy** (không SKIP), các package chạy tuần tự (`-p 1`).
  - Chỉ một tên biến được ghi trong tài liệu test (`go/AGENTS.md` và `docs/ai/TASKS.md` do Documentation team cập nhật theo nội dung tôi cung cấp).
- Kế hoạch kiểm thử:
  - Unit: `go/internal/testdb/testdb_test.go` kiểm bảng chân trị (tên DB hợp lệ, cờ có/không, alias biến, REQUIRE_DB) bằng hàm tách rời không cần DB thật (nhận `dbName string`, `env func(string) string`); một test tích hợp dùng DB thật khi có.
  - Integration: chạy `auth`, `sso`, `me` với DB thật qua CI `test-go`.
  - CI: `test-go`, `lint` (golangci).
- Rollback: `git revert` PR (helper là mã thêm mới; 3 fixture quay về dạng cũ). Không đổi schema, không dữ liệu.
- Rủi ro & giảm thiểu: (1) CI quên đặt `ALLOW_DROP` → test đỏ ngay ở PR của chính task (thấy sớm). (2) Regex tên DB lọt DB "contest"/"latest": dùng ranh giới `(^|_)test($|_)`. (3) Core team viết test DB mới với đường cũ trước khi task merge: thông báo hợp đồng helper ở S1 ngày 1, merge task này trước các PR test DB.

#### TST-03 CI khẳng định "không skip vì thiếu hạ tầng" trong job có service DB
- Nguồn: TEST-03 (UNVERIFIED về 44%) · cần đo trước
- Mục tiêu: nếu Postgres/Redis trong CI hỏng, job `test-go` phải **đỏ**, không xanh giả. Đo số skip thực.
- Priority: **P1** · Effort: S · Sprint đề xuất: **S1** (chế độ báo cáo) → **S2** (cưỡng chế)
- File/khu vực sẽ sửa:
  - `.github/workflows/ci.yml` bước `Run go test with race & coverage` (dòng 240-248): `go test ... -json | tee test.json` rồi gọi script kiểm; thêm `shell: bash` để có `pipefail`.
  - Mới: `tools/go-skipcheck.py` (cùng kiểu với `tools/go-coverage.py`) và `tools/go-skip-allowlist.txt`.
  - Mới: `tools/go-skipcheck_test.py` (hoặc test bằng `python3 -m unittest`, chạy trong job `test-go` ở bước có sẵn "create-webkit-app & Spectral rule tests").
  - Giai đoạn 2: bật `WEBKIT_TEST_REQUIRE_DB=1` ở bước test (hiệu lực khi helper TST-02 đã được các package dùng, xem TST-06).
- Phụ thuộc: TST-02 (tên biến, REQUIRE_DB). Một phần độc lập: bước đo (S1) chạy được ngay không cần TST-02.
- Song song được với: TST-01, TST-04, TST-07. **Không song song với** TST-02 trên cùng khối `env:` của bước `test-go`, và các PR khác đổi bước `go test` (xung đột `ci.yml`, ví dụ Performance/Core thêm `-bench`).
- Breaking change: No · Public API ảnh hưởng: none · Migration DB: none
- Thiết kế: script đọc `go test -json`, thu mọi `Action:"skip"` có `Output` khớp `WEBKIT_TEST_(DB|DB_URL|REDIS)` hoặc `not set`; in bảng theo package; fail nếu tồn tại skip không có trong allowlist. Allowlist ghi `package.TestName  # lý do` cho skip hợp lệ (ví dụ cần docker, cần Windows). Giai đoạn S1: script chạy ở `continue-on-error: true`, in số skip vào job summary để lấy **số đo thật** (xác minh 44%); S2: bỏ `continue-on-error` khi số skip vì thiếu env = 0.
- Acceptance criteria:
  - Job summary của `test-go` hiển thị số test pass/skip/fail và số skip vì thiếu env (con số thật thay cho 452/1024 UNVERIFIED).
  - Sau S2: trên CI đầy đủ hạ tầng, số skip vì thiếu env **= 0** và job xanh.
  - Bằng chứng âm: một PR thử (không merge, nhánh `ci-skipcheck-proof`) xoá service `postgres` khỏi `test-go` → job **đỏ** với danh sách package bị skip.
  - Script có test: input JSON giả có 1 skip thiếu env → exit 1; skip nằm trong allowlist → exit 0.
- Kế hoạch kiểm thử: unit Python cho script; kiểm tay trên PR thử; CI job `test-go`.
- Rollback: revert PR; hoặc đặt lại `continue-on-error: true` (một dòng) nếu cưỡng chế gây nhiễu; không ảnh hưởng mã sản phẩm.
- Rủi ro & giảm thiểu: (1) Phân tích output `-json` khi test in ra stdout lẫn → dùng `Action` và `Test`, không regex trên toàn log. (2) `go test -json` làm log dài: giữ `test.json` làm artifact `if: failure()`. (3) Skip hợp lệ bị chặn nhầm → allowlist có lý do bắt buộc, thay đổi allowlist cần review của owner (thêm dòng vào CODEOWNERS cho `tools/go-skip-allowlist.txt`).

#### TST-04 Lint expand-only cho migration `core` (có baseline và ngoại lệ có chủ đích)
- Nguồn: N-12 / OPS-08 · CONFIRMED
- Mục tiêu: máy kiểm chính sách "bản MINOR chỉ có migration mở rộng" (`docs/runbook.md` mục 2/2.0b) để rollback image an toàn.
- Priority: **P1** · Effort: M · Sprint đề xuất: **S2**
- File/khu vực sẽ sửa:
  - Mới: `go/internal/migrations/expand.go`, `go/internal/migrations/expand_test.go`, `go/internal/migrations/expand_baseline.txt` (hoặc hằng số mốc cắt `expandOnlyFrom = "202612290506"`).
  - **Không** sửa `guard.go`/`guard_lists.go` (tránh xung đột với mọi team đụng guard); tái dùng `lexSQL` trong cùng package để bỏ comment/chuỗi/dollar-quote.
  - Tài liệu: một đoạn trong `docs/runbook.md` mục 2 (Documentation team) mô tả marker `-- expand-exception:`.
- Quy tắc (chỉ trên phần `-- +goose Up`, chỉ cho file có tên > mốc cắt):
  - Cấm: `DROP TABLE`, `DROP COLUMN`, `DROP CONSTRAINT`, `RENAME` (bảng/cột), `ALTER COLUMN ... TYPE`, `ALTER COLUMN ... SET NOT NULL` (không kèm backfill), `ADD COLUMN ... NOT NULL` **không có DEFAULT**, `TRUNCATE`, `DROP FUNCTION` trong schema `core_api` (là hợp đồng với plugin), `DELETE FROM` không có `WHERE`.
  - Cho phép: `CREATE TABLE/INDEX/FUNCTION`, `ADD COLUMN` nullable hoặc có DEFAULT, `CREATE OR REPLACE FUNCTION`, `DROP INDEX` (cảnh báo, không fail).
  - Ngoại lệ: dòng đầu file `-- expand-exception: <lý do>`; `go/internal/migrations/` đã nằm trong CODEOWNERS nên cần owner duyệt. Test khẳng định marker thiếu lý do thì lỗi.
  - Mốc cắt: mọi migration hiện có (đến `202612290505`, gồm PR #89) được **miễn** vì thuộc chuỗi 1.0 chưa phát hành. `TestExpandBaselineFrozen` đảm bảo danh sách baseline không được mở rộng (chỉ owner đổi).
- Phụ thuộc: không về mã. Liên quan Core team: bất kỳ migration mới (N-06, N-07, N-09...) sẽ đi qua lint này; thông báo mốc cắt sớm.
- Song song được với: TST-01, TST-02, TST-03, TST-07. **Không song song với** PR thêm migration core trong cùng sprint nếu chúng cần ngoại lệ (cùng thứ tự file `core/2026123*`): merge lint trước hoặc đưa ngoại lệ có lý do vào chính PR đó.
- Breaking change: No cho API công khai; **Yes về quy trình** cho người viết migration (lint mới), giảm nhẹ bằng baseline + marker ngoại lệ · Public API ảnh hưởng: none
- Migration DB: none (đây là kiểm tra các migration, không thêm migration)
- Acceptance criteria:
  - `go test ./go/internal/migrations` (không cần DB) xanh trên cây hiện tại (mọi file cũ miễn theo mốc cắt).
  - Test bảng (table-driven) có ca: file giả `…0506_drop_col.sql` chứa `ALTER TABLE core.x DROP COLUMN y` trong Up → lỗi; cùng câu lệnh chỉ trong Down → qua; `ADD COLUMN z int NOT NULL` → lỗi, `ADD COLUMN z int NOT NULL DEFAULT 0` → qua; câu lệnh nằm trong chuỗi/comment → qua; marker `-- expand-exception: lý do` → qua; marker rỗng → lỗi.
  - Một migration thật mới của Core team đi qua lint mà không cần ngoại lệ (kiểm bằng `TestExpandOnlyCoreMigrations` chạy trên toàn thư mục `core/`).
- Kế hoạch kiểm thử: unit (`expand_test.go`) thuần chuỗi; chạy trong `test-go`. Tích hợp: job `rolling-upgrade` có sẵn là bằng chứng bổ sung (không sửa).
- Rollback: revert PR (file mới, không đổi hành vi runtime). Nếu lint chặn nhầm, thêm marker hoặc nâng mốc cắt trong một PR nhỏ.
- Rủi ro & giảm thiểu: lexer chưa cover cú pháp hiếm → dùng chung `lexSQL` đã được kiểm thử và để lỗi phân tích ở chế độ fail-closed có thông báo; không dùng regex trên thô.

#### TST-05 Job gom "CI gate" và quy ước đổi tên job (chống treo required check)
- Nguồn: N-02 (phần cưỡng chế bền vững)
- Mục tiêu: required check chỉ cần một tên ổn định; job bị `skipped`/`cancelled`/`failure` đều làm gate đỏ.
- Priority: **P1** · Effort: S · Sprint đề xuất: **S2**
- File/khu vực sẽ sửa: `.github/workflows/ci.yml` (thêm job `ci-gate`, `if: always()`, `needs: [tất cả job bắt buộc]`, bước kiểm `needs.*.result` đều `success` hoặc `skipped` chỉ với job có điều kiện `pull_request`); `.github/branch-protection.json` (đổi `contexts` thành `["CI gate"]` + giữ vài check quan trọng); sau khi ổn: `enforce_admins: true`.
- Phụ thuộc: TST-01.
- Song song được với: TST-02, TST-04. **Không song song với** mọi PR thêm/đổi tên job trong `ci.yml` (cùng file, cùng khối `needs`).
- Breaking change: No · Public API ảnh hưởng: none · Migration DB: none
- Acceptance criteria:
  - PR có một job đỏ → `CI gate` đỏ; PR có job bị huỷ → `CI gate` đỏ; PR xanh → `CI gate` xanh.
  - Job `if: pull_request` (api-breaking, core-api-compat, changesets) bị `skipped` trên push vào master **không** làm gate đỏ.
  - Thêm job mới vào `needs` của `ci-gate` được `actionlint` kiểm cú pháp, và có một test shell nhỏ (`tools/ci/gate_test.sh`) cho logic quyết định.
- Kế hoạch kiểm thử: PR thử (nhánh không merge) làm hỏng từng loại job; `actionlint`.
- Rollback: đặt lại `contexts` về danh sách tên job gốc (JSON trong repo) bằng `gh api -X PUT`; revert PR `ci-gate`.
- Rủi ro & giảm thiểu: gate có `if: always()` luôn chạy dù PR đỏ, tốn vài giây; chấp nhận. Quên thêm job mới vào `needs` → bước kiểm `needs` liệt kê job qua `toJSON(needs)` và test so với danh sách job của workflow (script đọc `ci.yml`).

#### TST-06 Chuyển 54 file test DB còn lại sang helper và bật `REQUIRE_DB` trong CI
- Nguồn: N-14, TEST-03 (giai đoạn cưỡng chế)
- Mục tiêu: mọi test DB đi qua `testdb.URL`; CI chạy với `WEBKIT_TEST_REQUIRE_DB=1` (skip thành fatal).
- Priority: P2 · Effort: M (cơ học) · Sprint đề xuất: **S3-S4**, làm dần theo từng package
- File/khu vực sẽ sửa: các file có `os.Getenv("WEBKIT_TEST_DB")` (57 chỗ, danh sách bằng `grep -rln 'Getenv("WEBKIT_TEST_DB'`), ví dụ `go/internal/core/rbac/rbac_test.go:177`, `rbac/matrix_test.go:23`, `dataio/dataio_test.go:35`, `auth/human_tx_proofs_test.go:88`.
- Phụ thuộc: TST-02, TST-03. **Không song song với** Core team: cùng file test. Quy tắc: chỉ đổi file khi Core team không có PR mở cùng package; thực hiện theo từng package, PR nhỏ (≤ 5 file), `gofmt`/codemod `sed` kiểm tay.
- Breaking change: No · Public API ảnh hưởng: none · Migration DB: none
- Acceptance criteria: `grep -rn 'Getenv("WEBKIT_TEST_DB' go plugins --include=*_test.go` chỉ còn trong `go/internal/testdb`; CI `test-go` đặt `WEBKIT_TEST_REQUIRE_DB=1` và xanh; số skip thiếu env = 0.
- Kế hoạch kiểm thử: CI `test-go` (race, `-p 1`); chạy lại cục bộ từng package với DB thật.
- Rollback: revert từng PR package; đặt `WEBKIT_TEST_REQUIRE_DB` về rỗng nếu cần.
- Rủi ro: xung đột file với Core team (giảm thiểu bằng PR nhỏ và thứ tự), thay đổi âm thầm hành vi skip (kiểm bằng TST-03).

#### TST-07 Unit test promtool cho 9 alert chưa có test
- Nguồn: OPS-10 · CONFIRMED
- Mục tiêu: ngưỡng/biểu thức sai ở alert ảnh hưởng người dùng bị phát hiện trước khi triển khai.
- Priority: P2 (audit P1) · Effort: M · Sprint đề xuất: **S2**
- File/khu vực sẽ sửa: `deploy/helm/webkit/tests/prometheusrule.test.yaml` (thêm test; sửa chú thích đầu file); `deploy/helm/promtool.sh` chỉ nếu cần đặt `--set` giá trị ngưỡng (hiện đã có `certManagerAlerts.enabled=true`).
- Phụ thuộc: không. Đồng bộ digest promtool với TST-09.
- Song song được với: mọi task trừ chỉnh `deploy/helm/webkit/templates/prometheusrule.yaml` của Performance team (nếu họ thêm/đổi alert: cùng file/giá trị ngưỡng).
- Breaking change: No · Public API ảnh hưởng: none · Migration DB: none
- Acceptance criteria: mỗi alert trong 9 alert có ít nhất một ca "fires" và một ca "không fire":
  - `WebkitHigh5xxRate`: 5xx/(tổng) > `error5xxRate` trong 5m (ca fires), dưới ngưỡng hoặc tổng traffic bằng 0 (`clamp_min` bảo vệ chia 0) không fire.
  - `WebkitHighP95Latency`: bucket dồn trên `p95LatencySeconds` trong 10m.
  - `WebkitSLOErrorBudgetFastBurn`: cần **cả** cửa sổ 1h và 5m vượt `14.4 * (1 - availability)`; ca "chỉ 5m cao" không fire; `for: 2m`.
  - `WebkitSLOErrorBudgetSlowBurn`: 6h vượt `6 * (1 - availability)`, `for: 30m`.
  - `WebkitJobQueueBacklog`, `WebkitFailedLoginSpike`, ba alert chứng chỉ (`for: 1h/10m/15m`, nhãn `namespace` khớp release namespace trong rule).
  - `make promtool` xanh; CI step "PrometheusRule promtool (check + unit tests)" xanh.
  - Đột biến thử (không merge): đổi `14.4` thành `1.4` hoặc `le` trong rule → ít nhất một test đỏ.
- Kế hoạch kiểm thử: `promtool test rules` (đã chạy trong job `lint`); kiểm đột biến thủ công trên nhánh thử.
- Rollback: revert PR (chỉ file test). Nếu một test sai kỳ vọng, sửa test chứ không sửa rule (rule là hành vi sản phẩm).
- Rủi ro & giảm thiểu: test `promtool` ghi sai giá trị mặc định ngưỡng → đọc `values.yaml` khi viết; ghim giá trị `--set` trong `promtool.sh` để test không đổi theo mặc định chart.

#### TST-08 Coverage frontend (Vitest) có ngưỡng ratchet và mock canvas
- Nguồn: TEST-04 (+ TEST-09 phần xuất coverage Go) · CONFIRMED
- Mục tiêu: có số đo coverage frontend, chặn tụt; bỏ cảnh báo `HTMLCanvasElement.getContext`.
- Priority: P2 · Effort: S · Sprint đề xuất: **S3**
- File/khu vực sẽ sửa: `web/vitest.config.ts` (thêm `coverage`), `web/vitest.setup.ts` (mock `getContext`), `web/package.json` + `web/package-lock.json` (thêm devDependency `@vitest/coverage-v8` cùng phiên bản `vitest`), `.github/workflows/ci.yml` bước `Install, test, and build` (đổi `npm test` thành chạy kèm coverage khi cần; chỉ báo cáo ở lần đầu).
- Phụ thuộc: không. Lockfile là hotspot (Performance team đổi bundle/dependency, Code Quality đổi eslint).
- Song song được với: Go tasks. **Không song song với** mọi PR đổi `web/package-lock.json` hoặc `ci.yml` bước test-web (xung đột lockfile: rebase bằng `npm install --package-lock-only`, không sửa tay).
- Breaking change: No · Public API ảnh hưởng: none (devDependency, không vào `@hieunyit/webkit-*`)
- Acceptance criteria: `npm test -- --coverage` tạo `web/coverage/lcov.info` và bảng tóm tắt; ngưỡng ban đầu **bằng giá trị đo thật trừ 1 điểm** (không đặt số "đẹp"), CI fail khi tụt dưới; coverage Go (`coverage.out`) được tóm tắt vào job summary; không còn 7 cảnh báo canvas; `npm audit` high+ vẫn 0 (không nới scanner).
- Kế hoạch kiểm thử: chạy vitest toàn bộ (73 file/544 test hiện xanh) vài lần; kiểm tra ngưỡng bằng cách tạm xoá một test trên nhánh thử.
- Rollback: revert PR (kể cả lockfile); ngưỡng chỉ nâng dần, không tự động.
- Rủi ro: thêm dependency làm đổi `npm audit`/OSV/licence check (job `security-scan`) → chạy trước trên PR; license MIT/Apache của `@vitest/coverage-v8` phù hợp allowlist (kiểm tra thật khi thực hiện).

#### TST-09 Chuỗi cung ứng CI: dependabot gomod/npm và ghim công cụ
- Nguồn: N-16 / OPS-03, OPS-04, SEC-12 · CONFIRMED
- Mục tiêu: có cập nhật bảo mật định kỳ cho Go/npm, công cụ CI tái lập được. **Không nới scanner**.
- Priority: P2 · Effort: S · Sprint đề xuất: **S3**
- File/khu vực sẽ sửa: `.github/dependabot.yml` (thêm `gomod` ở `/`, `npm` ở `/web` và `/tools/webkit-plugin`, `schedule: monthly`, `open-pull-requests-limit: 1`, nhóm minor/patch, `cooldown` ≥ 14 ngày để giữ quy tắc "≥ 2 tuần" của `docs/RELEASING.md`); `.github/workflows/ci.yml:96` (kubeconform ghim `tag@sha256`), `ci.yml:101` và `deploy/helm/promtool.sh:6` (một digest duy nhất cho `v3.16.0`; quyết định image nguồn `ghcr.io` hay `prom/prometheus`); `Makefile:1` và `docker-compose.yml:29,42,53` (ghim digest) nếu owner muốn; `.github/CODEOWNERS` đã bao `go.mod`, `go.sum`, vì vậy PR dependabot Go cần owner duyệt, giữ nguyên.
- Phụ thuộc: không. Digest promtool dùng chung với TST-07.
- Song song được với: hầu hết. **Không song song với** mọi PR sửa `ci.yml`, `Makefile`, `docker-compose.yml` của team khác (hotspot). `docs/RELEASING.md` có đoạn mô tả "nâng bằng tay": Documentation team cập nhật cho nhất quán.
- Breaking change: No · Public API ảnh hưởng: none · Migration DB: none
- Acceptance criteria: dependabot mở được PR thử cho `gomod` và `npm` (`gh api repos/hieunyit/webkit/dependabot/alerts` hoặc tab Dependabot không báo lỗi cấu hình); `grep -n "kubeconform" .github/workflows/ci.yml` có digest; hai nơi dùng promtool cùng một digest (test shell nhỏ so khớp chuỗi trong `tools/ci/check-pins.sh`, chạy trong job `lint`); gosec/OSV/ZAP/Trivy/gitleaks **không đổi cấu hình hoặc mức nghiêm trọng**.
- Kế hoạch kiểm thử: `actionlint`, `helm template`, `make promtool`, `deploy/helm/check-chart.sh`; PR dependabot đầu tiên đi qua toàn bộ CI.
- Rollback: revert; xoá block trong `dependabot.yml` (tức thì).
- Rủi ro: PR dependabot dày đặc (`limit: 1`, nhóm, monthly); digest kubeconform đổi khiến schema mới làm đỏ lint (chạy thử trước).

#### TST-10 Fuzz test cho bề mặt parse (config, page token, approvals/manifest)
- Nguồn: TEST-08 · CONFIRMED (sự vắng mặt)
- Mục tiêu: các parser nhận dữ liệu không tin cậy không panic và không chấp nhận dữ liệu sai.
- Priority: P2 · Effort: M · Sprint đề xuất: **S4**
- File/khu vực sẽ sửa (mới): `go/platform/config/fuzz_test.go` (mục tiêu `Load` với YAML/env), `go/platform/pagination/fuzz_test.go` (`DecodeKeyset`, `DecodeOffset`, token HMAC), `go/internal/plugins/fuzz_test.go` (`ParseGitApprovals`, parse manifest `plugin.yaml` nếu có hàm Go: xác định khi thực hiện), tuỳ chọn `go/internal/core/dataio/fuzz_test.go` (CSV/XLSX).
- Phụ thuộc: không về hạ tầng (không cần DB). Liên quan Core team: N-05 (config không báo key lạ) và N-09 (PAGE_TOKEN) sẽ đổi `config.Load` và token; viết fuzz **sau** khi các thay đổi đó merge hoặc chỉ khẳng định bất biến (không panic, lỗi trả về là typed error).
- Song song được với: mọi task. **Không song song với** PR của Core team sửa `go/platform/config/config.go` (kiểm tra hành vi, tránh test cũ sai).
- Breaking change: No · Public API ảnh hưởng: none
- Acceptance criteria: mỗi target có seed corpus trong `testdata/fuzz/` chạy ở `go test` thường (nhanh, < 2s); `go test -fuzz=. -fuzztime=60s` không crash trên từng target; tìm ra crash thì tạo regression test và issue (không sửa trong task này nếu khác phạm vi); CI chỉ chạy seed (không fuzz dài); thêm lane nightly tuỳ chọn (workflow riêng `perf-nightly`-style, không chặn merge).
- Kế hoạch kiểm thử: bản thân là test; chạy `-race`. Không cần DB.
- Rollback: xoá file test (không đụng sản phẩm).
- Rủi ro: fuzz sinh file corpus lớn → giới hạn kích thước, đặt `testdata/fuzz` trong `.gitattributes` nếu cần.

#### TST-11 Kiểm rò goroutine (goleak) cho jobs, notify, ratelimit
- Nguồn: TEST-08 · Likely
- Priority: P3 · Effort: S-M · Sprint đề xuất: S5
- File/khu vực sẽ sửa: `go/internal/core/jobs/main_test.go`, `go/internal/core/notify/main_test.go`, `go/platform/ratelimit` (xác định khi làm; tên package thật cần xác minh), `go.mod`/`go.sum` (dependency mới `go.uber.org/goleak`: **phải được owner duyệt qua CODEOWNERS**; kiểm license allowlist SEC-24). Phương án không thêm dependency: kiểm bằng `runtime/pprof` tự viết trong `go/internal/testdb`-style helper.
- Phụ thuộc: N-08 của Core team (handler timeout/dispatcher) đổi vòng đời goroutine; làm goleak **sau** hoặc cùng sprint với N-08 để không viết hai lần. **Không song song với** Core team sửa `jobs` (cùng package).
- Breaking change: No · Public API ảnh hưởng: none
- Acceptance criteria: `goleak.VerifyTestMain` xanh trên 3 package; thử cố ý quên `Stop()` trên nhánh thử làm test đỏ.
- Kiểm thử: `go test -race -count=3` các package đó với DB thật. Rollback: xoá `main_test.go` và revert dependency.
- Rủi ro: false positive từ goroutine hạ tầng (pgx pool) → `IgnoreTopFunction` có comment lý do.

#### TST-12 Giảm sleep mù và đo flake (test Go)
- Nguồn: TEST-06 · LIKELY
- Priority: P3 (P2 nếu số đo cho thấy flake) · Effort: S-M · Sprint đề xuất: S5-S6
- File/khu vực sẽ sửa: `go/internal/core/jobs/panic_heartbeat_test.go:90`, `go/internal/platform/pluginiso/role_guards_test.go:106`, `pluginiso/audit_queue_watchdog_test.go:195`, `core/jobs/worker_fencing_shutdown_test.go:352`, `core/auth/login_races_test.go:437-440` (vòng poll không deadline), `go/platform/rediskit/rediskit_test.go:125`.
- Bước 1 (đo trước khi sửa): lane nightly `go test -race -count=20` các package auth/jobs/pluginiso với DB thật, ghi tỉ lệ fail; thống kê pass-on-rerun hàng tuần từ `gh run list` (TEST-09).
- Phụ thuộc: TST-02 (DB isolation) và chia sẻ file với Core team (auth, jobs). **Không song song với** Core PR cùng file.
- Breaking change: No · Public API ảnh hưởng: none
- Acceptance criteria: không còn vòng `for ... { time.Sleep }` không deadline; các sleep mù ≥ 500ms được thay bằng poll có deadline hoặc hook; `-count=20 -race` 0 lỗi trên 3 package.
- Rollback: revert từng PR. Rủi ro: thay sleep làm test chậm hơn hoặc che lỗi thật → giữ assertion cũ, chỉ đổi cơ chế chờ.

#### TST-13 Quy ước và `make test-ci` (TEST-05, TEST-07)
- Nguồn: TEST-05, TEST-07 · Priority: P3 · Effort: XS · Sprint: S6
- File: `Makefile:46` (`plugin-test` thêm `npm ci --prefix tools/webkit-plugin --ignore-scripts` hoặc in hướng dẫn), mục tiêu mới `test-ci` phản chiếu `ci.yml` (`-race -p 1 -coverpkg`), `docs/ai/TASKS.md`/`go/AGENTS.md` (quy ước đặt tên file test theo hành vi, không theo mã đợt; **không đổi tên hàng loạt**).
- Phụ thuộc: TST-02. **Không song song với** mọi PR sửa `Makefile`.
- Acceptance: checkout sạch → `make plugin-test` xanh; `make test-ci` chạy cùng lệnh với CI.
- Rollback: revert. Breaking: No.


### Documentation Team

#### DOCP-01 Giải quyết spec.txt vs spec.md, sửa mọi link tới spec.txt
- Nguồn: N-13 / DOC-01 · CONFIRMED (Medium theo 12)
- Mục tiêu: một nguồn spec duy nhất, hết mâu thuẫn "Không dùng Redis".
- Priority: P1 (làm đầu S1, trước tag) · Effort: S · Sprint: S1
- File/khu vực: `docs/spec.txt` (xoá bằng `git mv` sang `docs/archive/spec-2026-12-12.txt` có banner OBSOLETE, hoặc xoá; khuyến nghị: giữ trong archive để không mất lịch sử), `docs/spec.md` (thêm header "Nguồn chuẩn duy nhất"), `docs/ARCHITECTURE.md:3`, `docs/COMPATIBILITY.md:12`, `docs/SECURITY-REVIEW.md:3`, `docs/COMPLIANCE-v1.md`, `docs/COMPLIANCE-v3.md`, `docs/COMPLIANCE-v4.md:20`, `docs/DECISIONS.md:280,289` (đổi `spec.txt` -> `spec.md` kèm số mục; KHÔNG sửa nội dung quyết định), có thể `tools/**`/script đối chiếu endpoint nếu đọc spec.txt (cần `git grep spec.txt -- tools go Makefile .github`).
- Phụ thuộc: owner chọn "xoá/archive". Không cần team khác.
- Song song: với DOCP-02..; KHÔNG song song với DOCP-03 (cùng `docs/ARCHITECTURE.md`) và DOCP-05 (cùng `docs/COMPATIBILITY.md`) -> gộp thành một PR docs "drift pass" nếu muốn.
- Breaking: No · Public API: none
- Migration DB: none
- Acceptance: `git grep -n "spec.txt" -- . ':!docs/audit' ':!docs/progress' ':!docs/review-ext' ':!docs/archive'` rỗng; file archive có banner "OBSOLETE: dùng spec.md"; số dòng/số mục trích dẫn trong DECISIONS/COMPLIANCE khớp spec.md (kiểm tay 5 mẫu); CI check `no-duplicate-spec` (xem DOCP-13) pass.
- Kiểm thử: script `tools/docs-check` (DOCP-13) chạy local + CI job docs; reviewer mở 3 link bất kỳ.
- Rollback: revert PR (docs-only, không dữ liệu); file archive còn trong git history.
- Rủi ro: link mục cũ (dòng 761-882) lệch số dòng giữa 2 spec -> dùng tiêu đề mục thay số dòng, đối chiếu bằng diff spec.txt/spec.md trước khi đổi.

#### DOCP-02 Honest release status trong README/CHANGELOG/RELEASING (N-03 docs)
- Nguồn: N-03 (OPS-01, DX-01, DX-02, API-06) · CONFIRMED
- Mục tiêu: không còn nhãn "đã phát hành 1.0.0" khi chưa có tag; mô tả đúng "pre-release, chưa publish".
- Priority: P0 (trước bất kỳ tag nào/ người dùng thứ hai) · Effort: XS · Sprint: S1 (bản văn); phần chốt version sau quyết định Architecture
- File: `README.md:7` ("Phiên bản hiện tại") và `README.md:116` (go.mod require v1.0.0, `--webkit-path`), `CHANGELOG.md:256` (heading `[1.0.0]` -> thêm ghi chú "chưa tag/ chưa publish" hoặc đổi theo chính sách), `CHANGELOG.md:1-7` (header), `docs/RELEASING.md` (đã có banner; đồng bộ), `docs/COMPATIBILITY.md` (mục chính sách version).
- Phụ thuộc: ARCH release-state policy (chọn: giữ 1.0.0 nhưng ghi "unreleased/pre-release", hoặc hạ xuống `0.x`/`1.0.0-rc.N`). DOC chỉ viết văn bản theo quyết định; không đổi `tools/create-webkit-app/index.mjs:24,120`, `Chart.yaml`, `package.json` (đó là việc của Architecture/DevOps; ghi rõ để tránh xung đột file).
- Song song: tách được với mọi task trừ những task đụng `README.md` (DOCP-05, DOCP-08, DOCP-10) và `CHANGELOG.md` (DOCP-07) -> thứ tự: DOCP-07 trước DOCP-02 phần CHANGELOG.
- Breaking: No · Public API: none · DB: none
- Acceptance: README nêu trạng thái "chưa phát hành, chỉ dùng nội bộ/ qua --webkit-path" ở 5 giây đầu; `git grep "Phiên bản hiện tại"` khớp chính sách; `CHANGELOG` không khẳng định ngày phát hành khi chưa có tag; link COMPATIBILITY còn đúng.
- Kiểm thử: docs-check (link), reviewer đối chiếu `git tag` rỗng.
- Rollback: revert PR.
- Rủi ro: lệch với quyết định Architecture -> chỉ merge sau khi có ADR/DECISIONS ngắn về release-state; nếu chưa có thì làm bản "an toàn" (ghi nhãn pre-release, không đổi số).

#### DOCP-03 Sửa docs/ARCHITECTURE.md và các số liệu component
- Nguồn: N-13 / DOC-02, ARCH-04 · CONFIRMED
- Mục tiêu: mô tả wiring đúng 19 component, ví dụ `main.go` đúng.
- Priority: P1 · Effort: S · Sprint: S1
- File: `docs/ARCHITECTURE.md:48` (và mục Wiring), `README.md` (mục Kiến trúc/Bố cục, số "13"), `docs/ai/ARCHITECTURE.md` (đối chiếu số, chỉ sửa nếu lệch; file này thuộc nhóm agent docs — hỏi owner AGENTS.md trước khi đổi).
- Phụ thuộc: DOCP-01 (cùng file `ARCHITECTURE.md:3`) — làm cùng PR hoặc sau.
- Song song: không với DOCP-01/05/09 (cùng ARCHITECTURE/README).
- Breaking: No
- Acceptance: bảng "component | file nguồn | vai trò" liệt kê đủ 17 gói `go/internal/core/*` + `plugins` + `coreExports` đối chiếu `go/webkit/defaults.go:131-134`; ví dụ main.go khớp `cmd/server/main.go` (`registerPlugins(app)`, `app.UsePlugin`); không còn số cứng "13" ở README/ARCHITECTURE (dùng "xem bảng").
- Kiểm thử: docs-check script đếm tên component trong `defaults.go` so với bảng (DOCP-13, phần optional); review tay.
- Rollback: revert PR.
- Rủi ro: số lại lệch khi thêm component -> tránh số cứng.

#### DOCP-04 Config reference sinh từ code + CI drift check (N-05 docs)
- Nguồn: N-05 / DOC-03, DOC-07 (phần config), DX-04 · CONFIRMED Medium
- Mục tiêu: `docs/reference/configuration.md` (khoá | env | kiểu | mặc định | production bắt buộc | mô tả | experimental), tự sinh, CI fail khi lệch.
- Priority: P1 · Effort: M · Sprint: S3 (sau khi Core có registry key)
- File: mới `docs/reference/configuration.md`, mới `tools/gen-config-docs/` (hoặc `go/internal/tools/configdoc`), `Makefile` (target `gen-config-docs`, `check-gen-config-docs`), `.github/workflows/ci.yml` (step trong job lint/gen-check hiện có, KHÔNG thêm job mới nếu tránh đổi tên check bắt buộc — CI-gate 13 jobs), `webkit.yaml` (thêm comment trỏ tới reference), `README.md` (1 link).
- Nguồn dữ liệu: `go/platform/config/config.go` — nếu Core team tạo registry khai báo key (strict-config, CORE-01/05/06) thì generator đọc registry; nếu chưa, phương án tạm: generator quét AST các lời gọi `c.String/Int/Bool/Duration("...")` (heuristic, ~113 key) + file allowlist mô tả viết tay `docs/reference/config-descriptions.yaml` và kiểm "mỗi key trong code có mô tả" (CI fail nếu thiếu). Cần chốt với Core trước S2.
- Phụ thuộc: Core "strict config" (tên task do Core đặt, giả định CORE-xx) cho đường chuẩn; phương án AST không cần chờ. Nên có `machine_tx` keys (`tls.*`, `machine_ca.*`) và `plugins.*`, `storage.s3.*`, `observability.*`.
- Song song: với DOCP-06/07; không với task Core sửa `go/platform/config/config.go` (cùng file đọc, generator chỉ đọc nhưng thay đổi tên key làm vỡ drift) -> sắp xếp: Core merge trước.
- Breaking: No · Public API: none (chỉ đọc `go/platform/config`; không đổi chữ ký)
- Migration DB: none
- Acceptance: mọi key literal trong `config.go` + các `c.X("...")` non-test có dòng trong bảng; `make check-gen-config-docs` fail khi thêm key mà chưa regenerate; key chết/experimental được đánh dấu; bảng có cột env tương ứng `WEBKIT_*`; README/`webkit.yaml` link tới.
- Kiểm thử: unit test của generator (golden file `testdata/`), CI step drift (`git diff --exit-code`), thử thêm key giả trong một PR nháp (đưa vào test bằng fixture, không sửa config thật).
- Rollback: revert PR; check có thể tắt riêng step CI (không đụng gate bảo mật). Không dữ liệu.
- Rủi ro: generator heuristic bỏ sót key động -> allowlist thủ công + test "đếm key >= ngưỡng"; markdown sinh nhiễu diff -> sắp xếp ổn định theo key.

#### DOCP-05 Một nguồn cho số/danh sách gói public (prose theo quyết định Architecture)
- Nguồn: N-13 / API-02, DOC-02 · CONFIRMED
- Mục tiêu: không còn 15/16/18 lệch 20.
- Priority: P1 · Effort: XS-S · Sprint: S1 (bản tay theo allow-list 20) rồi S2 (chuyển sang bảng sinh nếu Architecture làm tiering)
- File: `README.md:41`, `docs/COMPATIBILITY.md:88` (và định nghĩa breaking change), `docs/guides/public-api.md:7` + bảng, `docs/guides/module-authoring.md` (mục "Bề mặt API được phép import (X8)" liệt kê thiếu `platform/{dataset,twophase,upload}`, `module/moduletest`), `docs/ai/*` nếu có số.
- Phụ thuộc: Architecture quyết cơ chế (allow-list là nguồn sự thật? có tier stable/experimental?). Nếu họ tạo bảng sinh -> task này chỉ nhúng/link. Nếu chưa -> sửa tay đủ 20 và bỏ số cứng.
- Song song: không với DOCP-02/03/08 (README), DOCP-07 không (COMPATIBILITY ít), cùng file `COMPATIBILITY.md` với DOCP-01 (dòng 12 khác dòng 88, vẫn gộp PR).
- Breaking: No · Public API: none (chỉ tài liệu). Lưu ý nội dung: việc mở rộng lời hứa SemVer sang 4 gói là thông báo, không phải đổi API; ghi rõ tier nếu Architecture có.
- Acceptance: một bảng trong `public-api.md` khớp từng mục `go/internal/apisurface/apisurface_test.go:17-36` (kiểm bằng docs-check so sánh tập tên); README/COMPATIBILITY chỉ trỏ tới bảng, không số cứng.
- Kiểm thử: docs-check (so allow-list với bảng).
- Rollback: revert PR.
- Rủi ro: Architecture đổi tên/tiering sau -> dùng link không dùng số.

#### DOCP-06 Sửa runbook §2.2 (PAGE_TOKEN, recovery code) (N-09 docs)
- Nguồn: N-09 / SEC-03 · CONFIRMED
- Mục tiêu: runbook đúng với code: `PAGE_TOKEN` là chuỗi thô, không keyring; cảnh báo gỡ khoá TOTP cũ làm vô hiệu mã khôi phục cũ (thiết kế có chủ đích, `DECISIONS.md:677`).
- Priority: P1 · Effort: XS · Sprint: S1
- File: `docs/runbook.md` §2.2 (dòng ~99-106, đặc biệt bước 6; thêm callout ở bước 5 về recovery code), `docs/runbook.md` (chỗ liệt kê env PAGE_TOKEN), có thể `docs/guides/redis.md`/config reference sau DOCP-04.
- Phụ thuộc: kiểm `go/platform/pagination/offset.go:29-33`, `go/webkit/storage.go:52-60` trên HEAD. Nếu Security/Core đổi PAGE_TOKEN sang keyring/độ dài tối thiểu, văn bản phải chờ hoặc ghi "hiện tại" kèm link task. Giả định: phần doc đi trước theo hiện trạng.
- Song song: với mọi task khác trừ chỉnh sửa `runbook.md` khác (DOCP-08 UPGRADING link; hotspot nhẹ).
- Breaking: No
- Acceptance: bước 6 chỉ còn `KEYS_PAGE_TOKEN`... CHỈ nếu code thực sự dùng keyring (kiểm); `PAGE_TOKEN` được mô tả đúng (thay đổi = vô hiệu page token đang phát và link download đã ký; có cửa sổ); thêm cảnh báo nổi bật: "Gỡ phiên bản TOTP cũ làm mất mã khôi phục (recovery code) tạo bằng phiên bản đó; chỉ gỡ sau khi người dùng đã sinh lại mã" kèm link DECISIONS:677; không mâu thuẫn bước 4.
- Kiểm thử: đọc đối chiếu code (reviewer nêu file:line); docs-check link.
- Rollback: revert PR.
- Rủi ro: viết sai lần nữa -> bắt buộc reviewer Security duyệt (DOCP-06 là doc vận hành nhạy cảm; phải có 1 reviewer từ Security team).

#### DOCP-07 Cấu trúc lại CHANGELOG [Unreleased]
- Nguồn: N-15 / DOC-07 · CONFIRMED
- Mục tiêu: `[Unreleased]` có nhóm chuẩn Added / Changed / Fixed / Breaking / Migration notes, không còn nhóm lặp.
- Priority: P1 · Effort: M (87 mục, cần đọc từng mục) · Sprint: S2
- File: `CHANGELOG.md` (chỉ mục `[Unreleased]`, dòng 8-255). KHÔNG đổi `[1.0.0]` ngoài DOCP-02.
- Phụ thuộc: DOCP-02 (heading 1.0.0), chính sách "Breaking" từ Architecture (apidiff/api-compat); thời điểm: làm NGAY SAU khi các team khác đã merge phần lớn, nếu không CHANGELOG sẽ conflict liên tục. Đề xuất: giữ quy ước "mỗi PR thêm 1 dòng ở đúng nhóm" ngay từ S1 (DOCP-08 CONTRIBUTING), và gộp/sắp xếp lại một lần ở cuối S2 (freeze CHANGELOG 1 ngày).
- Song song: KHÔNG song song với bất kỳ PR nào khác sửa `CHANGELOG.md` (hotspot lớn nhất). Giải pháp: thêm quy ước "fragment": mỗi PR code ghi vào `docs/changelog.d/<pr>.md` (tuỳ chọn) rồi gộp khi phát hành — chỉ làm nếu owner đồng ý (tăng độ phức tạp; mặc định không).
- Breaking: No (doc) · Public API: none
- Acceptance: không còn tiêu đề nhóm trùng trong `[Unreleased]`; mọi mục "Thay đổi hành vi"/"Phá vỡ" nằm ở `### Breaking` (dòng 138 `### Phá vỡ` được di chuyển, không mất mục); có `### Migration notes` liệt kê: Redis bắt buộc, migrate Secret, role plugin, migration `202612290505` chạy trước binary (machine_tx), đổi public API; tổng số mục trước/sau bằng nhau (đếm bullet; script so sánh); link PR/commit giữ nguyên.
- Kiểm thử: script đếm bullet + diff từ-khoá (không mất mục); docs-check link.
- Rollback: revert PR (git history giữ bản gốc).
- Rủi ro: mất mục/ xếp sai nhóm -> kiểm đếm tự động; xung đột với PR khác -> freeze window.

#### DOCP-08 Governance files: SECURITY.md, CONTRIBUTING.md, CODE_OF_CONDUCT.md, LICENSE (placeholder + quyết định owner)
- Nguồn: N-15 / DOC-04 · CONFIRMED
- Mục tiêu: có đủ file cộng đồng/pháp lý mức tối thiểu trước khi publish.
- Priority: P1 (P0 nếu owner quyết mở mã/ publish) · Effort: S · Sprint: S2 (SECURITY.md và CONTRIBUTING.md sớm: S1-S2); LICENSE chờ owner
- File: mới `SECURITY.md`, `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md` (chỉ khi mở mã), `LICENSE` (CHỈ khi owner chọn), `README.md` (mục License + Liên hệ bảo mật, hotspot), `web/packages/*/package.json` field `license` hiện `UNLICENSED` (KHÔNG sửa trong task này: thuộc DevOps/Architecture khi license được chốt; ghi vào Phụ thuộc), `docs/RELEASING.md` (đã nói "chưa có LICENSE").
- Nội dung: SECURITY.md (kênh báo cáo — cần owner cung cấp email/Security Advisory GitHub; phiên bản được hỗ trợ; SLA đề xuất, đánh dấu TBD owner; liên kết `/.well-known/security.txt` do `app.security_contact`); CONTRIBUTING.md (`make lint test`, `make gen-api`/`check-gen-api`, `plugin-check` nhưng ghi rõ plugin on hold, quy ước commit/ PR, CHANGELOG nhóm, "verified = CI xanh trên PR", AGENTS.md dành cho agent).
- Phụ thuộc: OWNER: (1) license (MIT/Apache-2.0/proprietary), (2) kênh bảo mật, (3) có mở mã không. Không placeholder trá hình: nếu chưa chọn, KHÔNG tạo LICENSE trống; tạo `docs/decisions-pending` hoặc ghi vào DECISIONS "LICENSE: chờ owner" + README ghi "All rights reserved / chưa cấp phép".
- Song song: tốt với mọi task, trừ README (hotspot).
- Breaking: No
- Acceptance: SECURITY.md có kênh + phạm vi + phiên bản hỗ trợ + không bịa email; CONTRIBUTING.md các lệnh được copy từ Makefile/README và chạy được (kiểm chéo bằng `make -n`); README có mục License nêu đúng trạng thái; không file nào chứa secret/ email cá nhân.
- Kiểm thử: docs-check (lệnh trong CONTRIBUTING tồn tại trong Makefile target); reviewer Security cho SECURITY.md.
- Rollback: revert PR; LICENSE đã công bố khó thu hồi -> chỉ thêm sau khi owner chốt (không rollback pháp lý).
- Rủi ro: chọn license sai; kênh bảo mật chưa tồn tại -> phải do owner.

#### DOCP-09 Làm sạch rò rỉ nội bộ trong tài liệu người đọc (module-authoring ...)
- Nguồn: N-13 / DOC-05 · CONFIRMED
- Mục tiêu: không còn HTML comment điều phối, ID nội bộ (X8, L2/L3, P5, A0...) trong guides.
- Priority: P1 · Effort: S · Sprint: S1-S2
- File: `docs/guides/module-authoring.md:5` (comment) + tiêu đề "(X8)" + các tham chiếu ID khác, `docs/guides/public-api.md`, `docs/guides/plugins.md`, `docs/guides/plugin-isolation.md`, `docs/guides/core-api/*`, `docs/ARCHITECTURE.md` (SEC-02/21, OPS-01), `docs/runbook.md` (OPS-06...), `docs/guides/*.md` còn lại. Danh sách chính xác: `git grep -nE "\b(X8|L[0-9]|P[0-9]|R[0-9]|A[0-9]|N[0-9]+)\b|<!--.*agent" -- docs/guides docs/ARCHITECTURE.md docs/runbook.md` (chạy khi bắt đầu).
- Phụ thuộc: nên làm CÙNG PR/ngay trước DOCP-10 (viết lại module-authoring); DECISIONS.md/ADR giữ ID (đó là tài liệu quyết định nội bộ, được phép).
- Song song: không với DOCP-10, DOCP-03, DOCP-06 (cùng file docs/runbook, ARCHITECTURE).
- Breaking: No
- Acceptance: grep trên danh sách file người đọc cho 0 kết quả ID nội bộ ngoài whitelist (`DECISIONS`, `adr/`, `audit/`); các thay thế dùng tên khái niệm; mọi link còn hoạt động.
- Kiểm thử: docs-check rule "no agent comment / no internal ID" (DOCP-13).
- Rollback: revert PR.
- Rủi ro: mất ngữ cảnh truy vết -> giữ liên kết tới DECISIONS thay vì ID.

#### DOCP-10 module-authoring.md thành guide tuần tự + dev loop + bảng module vs plugin (DX-05, DX-07, DX-08)
- Nguồn: N-13-liên quan, DX-05/07/08 (10-developer-experience) · CONFIRMED (Medium/Low)
- Mục tiêu: người mới đi từ 0 đến module chạy được theo thứ tự; có bảng quyết định module vs plugin; có mục vòng lặp dev (`make`, web dev server, `webkit routes`, test, `gen-api`).
- Priority: P2 (theo base-first: ưu tiên web/core base; module guide vẫn có giá trị cho base) · Effort: M · Sprint: S4
- File: `docs/guides/module-authoring.md` (viết lại cấu trúc), mới `docs/guides/dev-loop.md`, mới `docs/getting-started.md` (tuỳ chọn, tách khỏi README), `README.md` (link, chỉ 2 dòng), `examples/hello/README.md` (nếu thiếu).
- Ràng buộc: bảng module vs plugin PHẢI khớp `AGENTS.md`: "Nghiệp vụ mới dùng plugin" nhưng plugin work on hold — bảng ghi "hiện tại: base module (in-process, `go/module`) cho ví dụ/ test; plugin: hướng nghiệp vụ mới theo AGENTS.md nhưng tạm dừng tính năng mới" — KHÔNG đưa khuyến nghị trái AGENTS.md; nếu mâu thuẫn tồn tại, hỏi owner (Q4).
- Phụ thuộc: DOCP-05 (danh sách gói), DOCP-09 (làm sạch), DOCP-04 (config link); xác minh mọi lệnh ví dụ: không chạy build (planning) nhưng khi thực hiện phải chạy trong môi trường có Go/Docker (theo quy tắc "code examples must run").
- Song song: không với DOCP-09/05 (cùng file).
- Breaking: No
- Acceptance: các mục có thứ tự (1 tạo module, 2 manifest/permissions, 3 migration, 4 handler/crud, 5 test với `go/module/moduletest`, 6 OpenAPI, 7 chạy); mỗi ví dụ code copy từ `examples/hello` hoặc `plugins/inventory` và được compile trong CI (xem DOCP-13: "doc snippet = file thật + `//go:build`/ link tới file"); bảng quyết định có ≥5 tiêu chí; dev-loop liệt kê lệnh tồn tại trong Makefile/package.json.
- Kiểm thử: `examples/hello` build+test trong CI hiện có; docs-check kiểm các lệnh `make X` tồn tại.
- Rollback: revert PR (docs-only).
- Rủi ro: doc dài, lệch code -> dùng snippet trỏ file thật.

#### DOCP-11 UPGRADING.md / upgrade guide (DX-06)
- Nguồn: N-15 / DX-06, DOC-07 · CONFIRMED
- Mục tiêu: hướng dẫn nâng cấp từ trạng thái hiện tại; mỗi breaking có bước migrate.
- Priority: P1 (trước tag) · Effort: M · Sprint: S3
- File: mới `docs/guides/upgrading.md` (+ `UPGRADING.md` ở gốc là stub trỏ tới), `docs/COMPATIBILITY.md` (link), `CHANGELOG.md` header (link), `docs/RELEASING.md` (quy trình: breaking phải có mục upgrade).
- Nội dung bắt buộc: Redis bắt buộc (ADR-redis), migrate Secret (`secrets.migrateSecret`), role plugin/ approvals, thu gọn API public (X8), thứ tự migration trước binary (đặc biệt `202612290504/05`, `machine_tx`: "chạy migration trước binary; hạ cấp xoá credential máy" từ runbook:115), đổi `PAGE_TOKEN`/keyring, behaviour changes của web (Alert role...). Đối chiếu từng mục từ `### Phá vỡ`/Thay đổi hành vi trong CHANGELOG.
- Phụ thuộc: DOCP-07 (nhóm Breaking), Architecture (policy breaking), Core/Security có thay đổi hành vi mới trong sprint -> bổ sung mỗi sprint (mục "quy trình": PR có breaking phải cập nhật file này).
- Song song: với DOCP-04; không với DOCP-07 (nguồn).
- Breaking: No
- Acceptance: mỗi mục `### Breaking` của `[Unreleased]` có mục tương ứng trong upgrading.md với "trước/sau/việc cần làm/ cách rollback"; checklist trước-sau nâng cấp; link từ README/CHANGELOG.
- Kiểm thử: reviewer chạy đối chiếu 100% mục Breaking (script đếm); với Redis/migrate Secret, kiểm lại trên môi trường dev khi thực hiện.
- Rollback: revert PR.
- Rủi ro: thiếu mục -> CI check mềm (DOCP-13) cảnh báo khi `### Breaking` thay đổi mà upgrading.md không đổi.

#### DOCP-12 Tách tài liệu nội bộ (progress/review-ext) và OpenAPI examples/English (phased)
- Nguồn: DOC-05, DOC-06, DOC-12 · CONFIRMED
- Priority: P2 (phase A: P1 nhẹ) · Effort: M (A) / L (B,C) · Sprint: A: S2; B: S4-S5; C: S6+
- Phase A (S2, rủi ro thấp): đánh dấu, KHÔNG di chuyển: thêm `docs/progress/README.md` và `docs/review-ext/README.md` banner "nhật ký nội bộ/ không phải tài liệu sản phẩm", thêm `docs/README.md` mục lục chia "Sản phẩm / Vận hành / Quyết định / Nội bộ"; AGENTS.md/docs/ai links không đổi.
- Phase B (S4): di chuyển `docs/progress` + `docs/review-ext` -> `docs/internal/{progress,review-ext}` (git mv) NHƯNG chỉ khi khảo sát `git grep -n "docs/progress\|docs/review-ext"` (AGENTS.md, docs/ai/*, DECISIONS, tools, CI) cho thấy sửa link được; chuẩn bị file chuyển hướng (stub) không khả thi cho md nên cập nhật mọi link trong cùng PR. Rủi ro conflict cực cao với mọi PR agent đang ghi `docs/progress` -> làm trong cửa sổ yên lặng, báo trước. Có thể bỏ nếu owner thấy banner đủ.
- Phase C (OpenAPI): `api/core.openapi.yaml` (187 operation, 0 examples, ~79% mô tả tiếng Việt). Quy tắc owner: API messages English-only -> description mới/ sửa bằng tiếng Anh; dịch dần theo nhóm tag (auth, me, users, audit, batch, errors `problem+json` trước). Thêm `examples` cho ≥ login, me, users list/create, audit-events, batch + 1 ví dụ problem+json cho 400/403/409/429. Thêm Spectral rule `wk-operation-has-example` ở mức warn trong `api/.spectral.yaml`.
- File: `api/core.openapi.yaml` (HOTSPOT với mọi team đổi API; sinh `web/packages/core` types và `go/api/coreapi` -> chạy `make gen-api`, kiểm diff mã sinh; thay đổi chỉ description/examples không đổi schema nên mã sinh không đổi; kiểm `check-gen-api`), `api/.spectral.yaml`, `.github/workflows/ci.yml` (không đổi nếu rule ở mức warn).
- Phụ thuộc: API/Architecture team (nếu họ sửa schema trong cùng file); oasdiff job `api-breaking` phải xanh (không được thay đổi schema). Không dịch thông điệp lỗi runtime (đã English).
- Breaking: No (additive, description/example); Public API: HTTP `api/core.openapi.yaml` chỉ văn bản.
- Acceptance: A: banner + docs/README.md; B: `git grep` không còn link gãy; C: ≥ 10 operation có example; % description tiếng Việt ở các tag đã làm = 0; `make gen-api && git diff --exit-code` sạch, `api-breaking`/Spectral xanh.
- Kiểm thử: CI jobs OpenAPI Spectral lint, api-breaking, check-gen-api (đã có); script đếm description tiếng Việt (regex dấu) làm báo cáo.
- Rollback: revert PR; không DB.
- Rủi ro: xung đột lớn trên `core.openapi.yaml` -> chia PR theo tag, merge nhanh, không giữ nhánh dài; bản dịch sai nghĩa -> reviewer có chuyên môn.

#### DOCP-13 Docs-check trong CI (link, drift, no-internal-ID, no-duplicate-spec)
- Nguồn: kỷ luật chống tái phát DOC-01/02/05 · (đề xuất mới, theo mục tiêu "outdated docs fail the build")
- Priority: P2 · Effort: S-M · Sprint: S3-S4
- File: mới `tools/docs-check/` (Node hoặc Go nhỏ), `Makefile` (`docs-check`), `.github/workflows/ci.yml` (thêm step vào job lint hiện có, KHÔNG thêm required check mới nếu branch protection phụ thuộc tên job; nếu thêm job phải báo owner vì "13 jobs" là gate), có thể markdownlint config mới.
- Rule: (1) link tương đối nội bộ không gãy (loại `audit/archive`, `progress`, `review-ext`); (2) không `spec.txt`; (3) không HTML comment chứa "agent"; (4) bảng gói public khớp allow-list; (5) lệnh `make X` trong README/CONTRIBUTING tồn tại; (6) không ID nội bộ trong whitelist-thư-mục người đọc.
- Phụ thuộc: DOCP-01, 05, 09 trước (nếu không check sẽ đỏ). Không nới scanner bảo mật.
- Breaking: No
- Acceptance: chạy sạch trên HEAD sau khi các task trên merge; thử nghiệm âm: thêm tạm 1 link gãy -> fail (test của tool).
- Kiểm thử: unit test tool với fixtures; CI.
- Rollback: gỡ step (đơn lẻ), không ảnh hưởng gate khác.
- Rủi ro: flaky/ quá nghiêm -> bắt đầu ở chế độ warn 1 sprint rồi enforce.

#### DOCP-14 Đồng bộ tài liệu machine_tx (PR #89)
- Nguồn: kiểm tra yêu cầu của brief · N-22 outdated
- Priority: P2 · Effort: XS · Sprint: S2
- File: `docs/architecture/human-transaction-authorization.md` (lead + tiêu đề mục: nêu rõ "human_tx và machine_tx, cả hai experimental"; không đổi tên file), `docs/guides/plugin-isolation.md:332` (đối chiếu bảng quyền `core_api.*` có `machine_require`; đã có), `README.md`/`docs/COMPATIBILITY.md` (liệt kê `machine_tx` là experimental, không thuộc SemVer? — theo quyết định Architecture), `docs/reference/configuration.md` (từ DOCP-04), `docs/guides/upgrading.md` (DOCP-11), CHANGELOG Migration notes (DOCP-07).
- Phụ thuộc: DOCP-04/07/11. Security reviewer xác nhận câu chữ về mô hình tin cậy.
- Breaking: No
- Acceptance: grep `machine_tx` cho thấy mỗi khoá/capability trong config reference + upgrading + COMPATIBILITY; không còn câu "machine calls cannot satisfy" ở vị trí gây hiểu lầm (làm rõ thuộc human contract); đánh dấu experimental thống nhất.
- Kiểm thử: docs-check; reviewer.
- Rollback: revert.

#### DOCP-15 README cho gói npm, Helm chart, tools (DOC-08)
- Priority: P3 · Effort: S · Sprint: S5
- File: mới `web/packages/{core,ui,app,testkit}/README.md`, `deploy/helm/webkit/README.md`, `tools/create-webkit-app/README.md` nếu thiếu. Lưu ý: `files` trong package.json của npm có thể kéo README vào gói; không sửa package.json.
- Phụ thuộc: DOCP-02 (trạng thái release), DOCP-04 (values). Acceptance: mỗi gói có mục đích/ cài đặt (trạng thái chưa publish)/ export chính/ peer deps; link đúng. Rollback revert. Breaking: No.

#### DOCP-16 Ghi chú nhỏ (P3, gói chung): README mismatch DOC-10, DOC-11 comment CLI trong code, DOC-09 tách getting-started
- File: `README.md` (bước verify), comment CLI trong `go/webkit/cli.go` (đụng code Go: để Code Quality team làm, DOC chỉ cung cấp văn bản; không sửa .go trong team Docs), `docs/getting-started.md` (cùng DOCP-10). Priority P3 · Effort XS-S · Sprint S5-S6.


## Phần C — Hiệu chỉnh sau review độc lập (ghi đè Phần B)

Một reviewer độc lập đã rà toàn bộ kế hoạch ở chế độ read-only trên HEAD `725e3a8`. Các tham chiếu mã dưới đây đã được kiểm lại trên HEAD. Khi Phần B khác với Phần C, **Phần C có hiệu lực**.

### C1. Blocker: ARC-05 phải xong trước phần phân loại của ARC-03

- **Vấn đề:** ARC-03 cần tiền tố `[impl:framework]` từ ARC-05.
  - Thiếu tiền tố này, gate không tách được interface do framework implement (thêm method là additive, ví dụ `module.Machines`) với interface do người dùng implement (thêm method là breaking, ví dụ `module.Module`).
  - Lịch cũ đặt ARC-05 ở S4, nên gate ở S2 sẽ chặn nhầm hoặc bỏ lọt.
- **Sửa:**
  - ARC-05 chuyển lên **S2** và merge trước bước phân loại của ARC-03. Cạnh phụ thuộc này là **cứng**.
  - ARC-06 (P2) chuyển sang S3, đứng trước CQ-03. CQ-03 làm trọn trong S3. CQ-09 lên S2.
  - ARC-08 giữ S3 vì nằm trên đường găng P0. Nếu S3 quá tải thì ARC-06 và CQ-03 trượt, ARC-08 không trượt.

### C2. Chuỗi release-state (P0) phải dùng một nguồn sự thật

- **CQ-07:**
  - Không thêm hằng `RELEASE_STATE` cố định.
  - Trạng thái "đã phát hành" lấy từ `git tag`, hoặc từ đúng giá trị mà ARC-08 kiểm (ARC-07 §1).
  - Cờ CLI theo ARC-07 §3: `--webkit-ref <commit>` khi chưa có tag. `--allow-unpublished` chỉ dùng nếu ARC-07 chấp nhận làm bí danh.
- **DOCP-02:**
  - Acceptance criteria đổi thành "**không còn heading `[1.0.0]` có ngày** khi chưa có tag". Không chỉ "thêm ghi chú".
  - Lý do: nếu giữ heading có ngày, ARC-08 `--pr` sẽ đỏ ngay.

### C3. DOCP-14 tách hai phần

- **DOCP-14a (S2):**
  - câu mở đầu về machine_tx trong `docs/architecture/human-transaction-authorization.md`;
  - README;
  - COMPATIBILITY.
- **DOCP-14b (S5, sau DOCP-04 và DOCP-11):**
  - key `tls.*` và `machine_ca.*` trong config reference;
  - migration note cho `202612290505` trong UPGRADING và CHANGELOG.

### C4. CQ-10: sửa danh sách file

- `go/internal/core/notify/smtp.go` **không tồn tại**.
  - Chuỗi SEC-18 nằm ở `go/internal/core/notify/notify.go:469`.
  - Test assert chuỗi đó ở `notify/smtp_test.go:65`.
- Thêm `go/internal/core/settings/settings.go:471`.
  - Đây là thông điệp **problem của API**.
  - Chỉ bỏ mã ticket, **giữ nguyên error code** (`forbidden` tại `/core/smtp/tls_mode`). Job `api-breaking` phải xanh.
- Thêm `go/platform/config/config.go:546-548` (SECREV L1).

### C5. COR-06: bổ sung acceptance cho secret DB

- **Lỗ hổng hiện tại:** plugin `inv` khai báo và đọc được `WEBKIT_PLUGIN_INV_X_DB_PASSWORD`, vì:
  - `go/module/plugin.go:432-436` chỉ kiểm prefix của chính plugin khai báo;
  - `pluginiso/secrets.go` `Get` chỉ chặn `PasswordEnv`/`URLEnv` của chính plugin đó.
- **Thêm acceptance:** manifest khai `..._DB_PASSWORD` hoặc `..._DB_URL` thuộc plugin khác thì bị từ chối. Có test cho ca này.
- Cờ rollback `plugins.strict_env_namespace`:
  - mặc định là **enforce**;
  - phải đăng ký vào registry của COR-07.
- Tham chiếu `pluginIDRe` đúng là `plugin.go:234`, không phải :232.

### C6. COR-10 là thay đổi hành vi, không phải "Breaking: No"

- Trần mặc định 15 phút sẽ huỷ các job dài hiện có (privacy, dataio, storage).
- **Sửa:**
  - Ở 1.x, mặc định `jobs.handler_timeout = 0` (không timeout). Bật theo từng handler hoặc qua config (opt-in).
  - Chỉ đặt mặc định khác 0 sau khi đã kiểm kê thời gian chạy thực bằng PRF-11.
  - CHANGELOG ghi **Changed**, kèm ghi chú UPGRADING.
- Thêm field vào `module.JobHandler` và `module.Subscription` là an toàn: mọi literal trên HEAD đều dùng key.

### C7. CQ-06: không tắt lint bằng `//nolint` trong mã auth

- Áp dụng cho `auth/human_tx.go:143,196` (`_ = g.refuse("not_elevated")`).
- Ưu tiên xử lý tường minh (phương án `noteRefusal`).
- Nếu vẫn dùng `//nolint`, bắt buộc review bảo mật và ghi lý do ngay tại chỗ.

### C8. Owner phải duyệt hai việc chạm đường phát hành và cổng merge

- **ARC-08 (Q-PROG2):** step trên `push: tags v*` trong job `build-image` thay đổi đường phát hành.
- **Hạ gate P0 bắt buộc (Q-PROG3):**
  - Áp dụng cho ARC-03, ARC-04, ARC-08 và TST-05 `ci-gate`.
  - Hạ bằng `continue-on-error` thực chất là mở cổng merge, nên cần owner duyệt và một mục DECISIONS.
  - Gate không bắt buộc vẫn được hạ theo RISKS §4.2: TST-03 ở chế độ báo cáo, DOCP-13, CQ-06.

### C9. Nit

- **ARC-02:** danh sách file thêm `go/module/capabilities.go` (`HumanTx`, `MachineTx`) và `go/module/directory.go` (`CoreStats`).
- **COR-09:** `go/webkit/rotate_test.go` là file **mới**.
- **DOCP-01:**
  - Sửa đường dẫn `spec.txt` ở `docs/DECISIONS.md:280,289` chỉ là sửa link.
  - Nếu cần đổi nội dung quyết định thì thêm mục mới, vì DECISIONS là append-only.
- **Số job CI:** sau TST-05 có 13 job cộng job gom `ci-gate`, tổng 14 job. Required check chính thức là `ci-gate`.
