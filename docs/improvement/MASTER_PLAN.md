# MASTER_PLAN — Kế hoạch cải tiến framework webkit

- **Trạng thái:** Kế hoạch, **chưa thực hiện**. Không có thay đổi mã nguồn nào đi kèm tài liệu này.
- **Phạm vi mã:** HEAD `725e3a8` (= `origin/master`, 2026-12-23), gồm PR #89 machine_tx.
- **Đầu vào:** audit lần 2 (chạy trên `2a0e09e`; báo cáo không công bố trong repo public, owner giữ bản riêng); danh sách vấn đề N-01…N-22 lấy từ báo cáo reality-check §4.
- **Cách lập:** 6 agent team lập bản nháp song song. Mỗi team kiểm lại từng `path:line` trên HEAD mới. Điều phối hợp nhất, cân năng lực và phân tích xung đột liên team. Cuối cùng, một reviewer độc lập rà toàn bộ (1 blocker, 10 should-fix, 7 nit), và mọi lỗi đã được sửa trong bộ tài liệu (TASKS Phần C).

## Bộ tài liệu

| File | Nội dung |
|---|---|
| **MASTER_PLAN.md** | Mục tiêu, nguyên tắc, team và vai trò, ánh xạ N-ID → task, mốc, quyết định của owner, checklist trước tag, theo dõi tiến độ |
| [TASKS.md](TASKS.md) | 84 task: bảng tổng hợp (Phần A), chi tiết (Phần B), hiệu chỉnh sau review độc lập (Phần C, ghi đè Phần B). Mỗi task ghi file sửa, phụ thuộc, breaking/API, acceptance criteria, kiểm thử, rollback, rủi ro |
| [DEPENDENCIES.md](DEPENDENCIES.md) | Đồ thị phụ thuộc, đường găng, việc song song theo sprint, ma trận xung đột file và thứ tự merge |
| [RISKS.md](RISKS.md) | Rủi ro chương trình và kỹ thuật, sổ đăng ký thay đổi hành vi, chiến lược rollback |
| [TEST_STRATEGY.md](TEST_STRATEGY.md) | Nguyên tắc, môi trường, kim tự tháp theo loại thay đổi, test hồi quy theo N-ID, CI bắt buộc, kế hoạch kiểm thử và rollback cho task P0/P1 |
| [SPRINT_PLAN.md](SPRINT_PLAN.md) | 6 sprint 1 tuần cộng backlog, tải mỗi team, DoD và mốc |

## 1. Mục tiêu

1. **Đóng hai vấn đề High:**
   - N-01: `anonymize-copy` bỏ sót credential và token;
   - N-02: master nhận commit thẳng, CI chưa phải cổng chặn.
2. **Đủ điều kiện để owner cân nhắc gắn tag đầu tiên** (12 §7): N-01, N-02, N-03 (trạng thái phát hành trung thực), N-04 (gate chữ ký Go/TS), N-13 (một nguồn danh sách gói public), cộng UPGRADING, SECURITY và LICENSE.
3. **Sửa các lỗi đúng đắn Medium của lõi:**
   - N-05: config im lặng;
   - N-06: inactivity lock;
   - N-07: maintenance;
   - N-08: dispatcher;
   - N-09: PAGE_TOKEN;
   - N-10: nuốt lỗi;
   - N-11: env plugin.
4. **Chặn tái phát** bằng gate máy thay cho quy ước: snapshot API, release-consistency, expand-only lint, skip-guard, guard catalog dữ liệu nhạy cảm, errcheck ratchet, docs drift.
5. **Không** làm vỡ public API, **không** nới scanner bảo mật, **không** cải tổ kiến trúc.

**Mục tiêu đo được khi kết thúc S6:**
- 0 High mở;
- mọi P0/P1 đã merge;
- audit rút gọn (Reality Checker theo N-ID) xác nhận trạng thái;
- điểm audit dự kiến khoảng 72–76. Đây là ước lượng định hướng theo 13 §5; điểm thật do lần audit lại quyết định.

## 2. Nguyên tắc

1. **Fix trước feature:** trong 6 sprint, ưu tiên P0/P1 hơn tính năng mới. Owner quyết định có áp dụng không (Q-PROG1).
2. **Hạn chế breaking change:**
   - mọi thay đổi Go public là additive, gồm optional interface, field mới và hàm mới;
   - thay đổi hành vi có đường chuyển tiếp "cảnh báo → opt-in → mặc định ở major";
   - sổ đăng ký thay đổi hành vi ở [RISKS.md](RISKS.md) §3.
3. **Bảo toàn public API:**
   - 20 gói Go trong allowlist `apisurface`, 4 gói npm `@hieunyit/webkit-*`, HTTP `api/core.openapi.yaml`;
   - từ S2/S3, gate chữ ký (ARC-03, ARC-04) làm mọi thay đổi hiện trong diff để review.
4. **Mỗi task có acceptance criteria, kế hoạch kiểm thử và rollback** (TASKS.md Phần B). Mỗi PR sửa một N-ID có test hồi quy đỏ trước, xanh sau.
5. **"Đã xác minh" = CI GitHub Actions xanh trên PR** (13 job; sau TST-05 gom vào `ci-gate`), rồi mới merge.
6. **Ràng buộc có sẵn của dự án:**
   - plugin feature tạm dừng từ 2026-12-14, nhưng plugin hiện có phải tiếp tục pass CI;
   - thông điệp lỗi API chỉ tiếng Anh, UI bản địa hoá theo mã lỗi;
   - phát hành npm/Helm/tag tạm dừng do owner quyết định;
   - nới scanner cần owner duyệt.
7. **Làm nhỏ:** mỗi PR đúng một task; P3 refactor đặt cuối và chỉ move-only.

## 3. Ngoài phạm vi

| Hạng mục | Lý do |
|---|---|
| Tách microservices, tách auth ra process riêng | 01 tự loại; 12 §6: chưa chứng minh được lợi ích |
| Plugin thứ hai làm phép thử hợp đồng (ARCH-06) | Mâu thuẫn quyết định tạm dừng plugin; xét lại sau tag |
| Thu hẹp phạm vi sản phẩm (CMP-04) | Quyết định sản phẩm, không phải task kỹ thuật |
| Gate apidiff + api-extractor đầy đủ | Dùng phương án nhẹ (ARC-03/04, snapshot bằng go/types và TS compiler API, không thêm dependency) |
| Single-source logic quyền human_tx/machine_tx (Go ↔ SQL) | Phải viết lại `human_require` lần 4, nguy cơ deadlock. Thay bằng test ma trận ARC-09 |
| Các mục INTENTIONAL DESIGN trong 12: mất recovery code khi gỡ khoá TOTP cũ (`DECISIONS.md:677`), một phần SEC-06 | Chỉ sửa tài liệu (DOCP-06) |
| Gắn tag và phát hành thật (EC-01) | Quyết định của owner sau mốc M3 |
| Không lập task trong vòng này (≤ Medium, không thuộc 6 team): OPS-11 (Helm tắt observability mặc định), OPS-12 (tần suất diễn tập DR), SEC-09 (`core_api` write khi plugin bị trip, cần đọc lại SQL), SEC-10 (MCP `ReadOnly` tự khai), CMP-01 (ADR build-vs-buy), PERF-09 (Redis fault injection) | Đưa vào backlog chung. Owner chọn đưa vào vòng sau, hoặc giao cho vai trò DevOps/Security nếu có |

## 4. Team và vai trò

| Team | Prefix | Phạm vi chính (N-ID) | Số task (P0/P1/P2/P3) |
|---|---|---|---|
| Architecture | ARC | N-04, N-13 (cơ chế), N-18, N-22, N-03 (chính sách), ARCH-02, API-04 | 12 (6/2/2/2) |
| Core Framework | COR | N-01, N-05, N-06, N-07, N-08, N-09, N-11, CORE-08, SEC-07/08 | 14 (2/7/4/1) |
| Code Quality | CQ | N-10, N-21, N-17 (tooling), N-03 (scaffold), lint ratchet | 16 (1/8/1/6) |
| Performance | PRF | N-19, N-20, PERF-05, EC-02 | 13 (0/1/10/2) |
| Testing | TST | N-02, N-14, N-12, N-16, OPS-10, TEST-03/04/06/08, chiến lược kiểm thử | 13 (1/4/5/3) |
| Documentation | DOCP | N-13 (prose), N-15, N-05 (reference), N-03 (prose), N-09 (runbook), DX-05/06/07/08 | 16 (1/9/4/2) |

Số task theo priority là sau điều phối: ARC-06, PRF-01, PRF-02 và PRF-07 hạ từ P1 xuống P2. Lý do ghi trong TASKS.md Phần A.

**Vai trò liên team.** Hai vai trò không có team riêng; bản nháp nhắc tới "Security team" hay "DevOps team" là nói đến hai vai trò này.

- **Điều phối CI** (mặc định: trưởng Testing team):
  - giữ thứ tự merge các PR chạm `.github/workflows/ci.yml`, `.github/branch-protection.json` và job `ci-gate`;
  - pin tool CI.
- **Review bảo mật** (owner, có thể kèm một agent review bảo mật):
  - bắt buộc với COR-01, COR-02, COR-03, COR-05, COR-06, COR-13, ARC-06, ARC-09, CQ-03, PRF-01, PRF-03, DOCP-06, DOCP-08;
  - mọi lệch quyền ARC-09 phát hiện được thành task riêng.
- **Owner / release:**
  - quyết định ở §6;
  - áp dụng branch protection (TST-01);
  - review và merge PR;
  - quyết định gắn tag (EC-01).

## 5. Ánh xạ vấn đề → task

| N-ID | Vấn đề (12 §4) | Mức | Task | Sprint |
|---|---|---|---|---|
| **N-01** | `anonymize-copy` thiếu, kể cả bảng machine_tx mới | **High** | COR-01, COR-02 | S1–S2 |
| **N-02** | Commit thẳng master, CI không là cổng | **High** | TST-01, TST-05 | S1–S2 |
| N-03 | Trạng thái phát hành 1.0.0 không trung thực | Medium | ARC-07, CQ-07, CQ-08, DOCP-02, ARC-08 | S1–S3 |
| N-04 | Không có gate chữ ký Go/TS | Medium | ARC-05, ARC-03, ARC-04 | S2–S3 |
| N-05 | Config im lặng, không có reference | Medium | COR-07, COR-08, CQ-10, DOCP-04, (COR-14 major) | S3–S5 |
| N-06 | Inactivity lock không cảnh báo | Medium | COR-04 | S2 |
| N-07 | Maintenance khoá đăng nhập super admin | Medium | COR-03 | S2 |
| N-08 | Handler không timeout, một dispatcher | Medium | PRF-11, COR-10, COR-11, (TST-11) | S4–S6 |
| N-09 | PAGE_TOKEN | Medium | COR-05, DOCP-06 | S1–S3 |
| N-10 | Nuốt lỗi ở thao tác nhạy cảm | Medium | CQ-01, CQ-02, CQ-03, CQ-04, CQ-05, CQ-06 | S1–S6 |
| N-11 | Va chạm env giữa plugin | Medium | COR-06 | S4 |
| N-12 | Expand-only chưa lint | Medium | TST-04 | S2–S3 |
| N-13 | Tài liệu lệch mã, số gói public | Medium | ARC-01, ARC-02, DOCP-05, DOCP-01, DOCP-03, DOCP-09 | S1–S2 |
| N-14 | Cách ly DB test | Medium | TST-02, TST-03, TST-06, (TST-13) | S1–S6 |
| N-15 | LICENSE/SECURITY/CONTRIBUTING/UPGRADING | Medium | DOCP-08, DOCP-07, DOCP-11 | S2–S4 |
| N-16 | Supply chain CI | Low–Medium | TST-09 | S3 |
| N-17 | Onboarding và tooling | Low–Medium | CQ-07, CQ-08, CQ-09, CQ-10, (DOCP-10, DOCP-16) | S1–S4 |
| N-18 | Biên core↔core, table ownership | Low–Medium | ARC-06, ARC-10, ARC-11, ARC-12 | S3–S6 |
| N-19 | Nén, pprof, GOMEMLIMIT | Low | PRF-03, PRF-01, PRF-02, PRF-04 | S1–S6 |
| N-20 | Gate bundle | Low | PRF-05, (PRF-06) | S1 |
| N-21 | File/hàm lớn, tên test | Low | CQ-12…CQ-17 | Backlog |
| N-22 | Logic quyền human_tx/machine_tx ở Go và SQL | Low (nâng P1 vì PR #89 thêm bản thứ 3) | ARC-09 | S4–S5 |
| ngoài N | CORE-08 rotate-keys; SEC-07/08; PERF-05; OPS-10; TEST-04/06/08; DOC-08; DX-06/07 | — | COR-09, COR-12, COR-13, PRF-07…10/12/13, TST-07, TST-08, TST-10, TST-12, DOCP-12…15 | S1–backlog |

**Phát hiện mới khi lập kế hoạch trên HEAD `725e3a8`:**
- PR #89 thêm bảng nhạy cảm (`core.machine_credentials`, `core.machine_tx_proofs`) mà `anonymize-copy` chưa xử lý, nên N-01 rộng hơn audit.
- PR #89 thêm 4 key cấu hình TLS máy và nhiều symbol mới trong `go/module` không có nhãn Experimental. Đây là lý do ARC-02 phải xong trước tag.
- Có thêm 2 chỗ `_ = g.refuse(...)` ở `auth/human_tx.go:143,196`.
- Nhận định "master chưa có machine_tx" trong audit (ARCH-05) đã lỗi thời.

## 6. Quyết định cần owner

Mỗi câu có phương án mặc định bảo thủ. Nếu tới hạn chưa có câu trả lời, task chạy theo mặc định và có thể đổi sau. ID theo team, ví dụ ARC-Q2 là câu Q2 của team Architecture.

### Cần đầu S1

| ID | Câu hỏi | Mặc định nếu chưa trả lời | Chặn |
|---|---|---|---|
| Q-PROG1 | Áp dụng "fix trước feature" trong 6 sprint? | Có, với P0 | Toàn bộ lịch |
| Q-PROG3 | Cho phép hạ gate P0 bắt buộc (ARC-03/04/08, `ci-gate`) bằng `continue-on-error` khi gate báo sai? | Không, trừ khi owner duyệt từng lần và ghi DECISIONS | Rollback gate |
| TST-Q1 | Áp dụng branch protection; tập required check gồm 13 job: lint, actionlint, api-breaking, core-api-compat, rolling-upgrade, test-go, plugins, plugin-scaffold, test-web, test-contract, e2e-real, security-scan, contract-fuzz | 13 job như liệt kê | TST-01 |
| TST-Q2 | Số approval; bật code-owner review khi CODEOWNERS chỉ có một người? | 0 approval bắt buộc; PR và CI là bắt buộc | TST-01 |
| TST-Q3 | `enforce_admins` | `false` giai đoạn đầu, bypass phải ghi DECISIONS | TST-01 |
| ARC-Q2 | Release-state: A (giữ 1.0.0 làm mục tiêu, CHANGELOG ghi "chưa phát hành", bỏ ngày) hay B (`1.0.0-rc.N`)? | A | ARC-07, CQ-07, DOCP-02, ARC-08 |
| ARC-Q3 | Đã có môi trường nào chạy migration `202612290505` hoặc migration bị "sửa tại chỗ" chưa? | Coi như **đã có**: cấm sửa migration tại chỗ từ nay | ARC-07 §4, TST-04 |
| ARC-Q1 | Phân tầng: `dataset`, `upload` = stable; `twophase` = experimental; `moduletest` = test-support | Như đề xuất | ARC-01 |
| ARC-Q5 | Đánh dấu human_tx/machine_tx (và symbol PR #89) là Experimental trước tag | Có | ARC-02 |
| COR-Q1 | User sau anonymize: giữ status (hash vô hiệu) hay disabled? | Giữ status, hash vô hiệu; staging dùng `create-admin` | COR-01 |
| CQ-Q3 | `create-webkit-app` khi chưa phát hành: warn hay refuse? | Refuse (exit 2), kèm cờ `--allow-unpublished` | CQ-07 |
| DOCP-Q2 | `docs/spec.txt`: xoá hay lưu trữ? | Chuyển vào `docs/archive/`, có banner OBSOLETE | DOCP-01 |

### Cần trong S2–S3

| ID | Câu hỏi | Mặc định | Chặn |
|---|---|---|---|
| Q-PROG2 | ARC-08 thêm step kiểm release vào job `build-image` trên `push: tags v*` (đường phát hành) | Chỉ chạy kiểm tra, không đổi artefact; owner duyệt PR | ARC-08 |
| ARC-Q4 | Bypass gate API bằng nhãn `api-break-approved` kèm mục DECISIONS | Có | ARC-03/04 |
| ARC-Q6 | ARC-06 kiểm lúc Build: fail-closed hay Warn? | Fail-closed | ARC-06 |
| COR-Q2 | Inactivity khi `inactive_lock_days ≤ 7` | Validate yêu cầu ≥ 8 | COR-04 |
| COR-Q3 | Maintenance miễn toàn bộ đường auth hay chỉ super admin sau xác thực? | Miễn `/auth/login`, `/auth/logout`, bước MFA; route quản trị vẫn chặn | COR-03 |
| CQ-Q1 | Export dữ liệu cá nhân hoặc CSV khi audit lỗi: fail-closed (500)? | Fail-closed cho privacy export; CSV log + metric | CQ-03 |
| CQ-Q2 | Mail mời/reset thất bại: chỉ log + metric hay thêm `mail_queued:false`? | Log + metric (không đổi OpenAPI) | CQ-02 |
| CQ-Q4 | Siết errcheck `check-blank` cho gói nhạy cảm | Có (siết, không nới) | CQ-06 |
| CQ-Q6 | Bỏ hẳn mã ticket khỏi log vận hành? | Bỏ khỏi thông điệp, giữ trong comment và DECISIONS | CQ-10 |
| COR-Q4 | PAGE_TOKEN ngắn: lỗi ở production ngay hay cảnh báo một release? (Cho biết độ dài khoá đang dùng) | Cảnh báo một release | COR-05 |
| COR-Q5 | Cờ `--allow-failures` cho `rotate-keys`, exit 1 mặc định | Có | COR-09 |
| TST-Q4 | Mốc expand-only áp dụng ngay cho migration sau `202612290505`? | Áp dụng ngay | TST-04 |
| TST-Q5/Q6 | Thêm `goleak`, `@vitest/coverage-v8`; dependabot gomod/npm (monthly, tối đa 1 PR, cooldown 14 ngày) | Đồng ý coverage-v8 và dependabot; goleak để backlog | TST-08, TST-09 |
| TST-Q7 | Image promtool chuẩn | `prom/prometheus` ghim digest, thống nhất trong TST-07/09 | TST-07 |
| PRF-Q1 | Nén: ADR "không nén on-the-fly cho API; ingress/CDN + tiền nén tĩnh" | Đồng ý | PRF-03/04 |
| PRF-Q3/Q4 | GOMEMLIMIT phương án A (Helm, 80%); pprof chỉ trên ops listener riêng, production từ chối cấu hình khác | Đồng ý; NetworkPolicy là đủ | PRF-01/02 |
| PRF-Q5/Q6 | Workflow `perf-bench.yml` trên PR (5–10 phút, chỉ khi diff chạm Go platform) hay chỉ nightly; nightly đỏ thì tự mở issue? | Chỉ nightly; không mở issue tự động | PRF-08/10 |
| PRF-Q7/Q8 | Máy tham chiếu cho PERF.md; giữ budget 152 KB hay đưa spec về một con số | Máy dev hiện tại, ghi rõ nhiễu; giữ 152 KB | PRF-07, PRF-05 |
| DOCP-Q1/Q3 | LICENSE (MIT/Apache-2.0/proprietary), có mở mã không; kênh báo lỗ hổng và SLA | Chưa có LICENSE: README ghi "chưa cấp phép"; SECURITY.md dùng kênh riêng của owner | DOCP-08, tag |
| DOCP-Q4…Q7 | Bảng module vs plugin; chuyển `docs/progress` sang `docs/internal/`; fragment changelog; thời điểm chuyển tài liệu công khai sang tiếng Anh | Nêu hiện trạng, không đổi hướng; chỉ thêm banner; không dùng fragment; chờ quyết định mở mã | DOCP-10, 12, 07 |

### Sau S4 (major / backlog)

| ID | Câu hỏi | Mặc định |
|---|---|---|
| COR-Q6 | Strict config thành mặc định ở major tiếp theo? | Giữ opt-in tới khi có quyết định |
| COR-Q7 | Delimiter env `__` cho plugin ở major? | Chỉ kiểm xung đột (COR-06) |
| CQ-Q5 | Đổi tên test theo mã đợt (mất `git blame`)? | Không đổi tên file cũ; test mới đặt tên theo tính năng |
| PRF-Q2 | Nâng PRF-01/02 lên P1? | Giữ P2 (theo 12) |
| PRF-Q9 | Redis fault injection để backlog | Có |

## 7. Checklist ứng viên tag (mốc M3, cuối S4)

Owner dùng checklist này để quyết định EC-01. Kế hoạch **không tự gắn tag**.

- [ ] TST-01: branch protection bật; `gh api .../branches/master/protection` trả 200. TST-05: `ci-gate` là required check.
- [ ] COR-01 và COR-02: `anonymize-copy` xoá đủ dữ liệu nhạy cảm, kể cả bảng machine_tx; guard catalog xanh.
- [ ] ARC-07, CQ-07, CQ-08, DOCP-02, ARC-08: trạng thái phát hành trung thực; release-consistency gate xanh.
- [ ] ARC-01, ARC-02, DOCP-05: một nguồn danh sách 20 gói, có tầng; Experimental đã đánh dấu.
- [ ] ARC-03 và ARC-04: gate chữ ký Go và bề mặt TS là required.
- [ ] DOCP-08 và DOCP-11: có SECURITY.md và UPGRADING.md; LICENSE đã quyết định.
- [ ] DOCP-07: CHANGELOG có nhóm Breaking và Migration notes.
- [ ] TST-04: lint expand-only áp dụng cho migration mới.
- [ ] Không còn finding High mở; Medium còn mở có quyết định chấp nhận ghi trong DECISIONS.

## 8. Theo dõi tiến độ

Cập nhật cuối mỗi sprint (SPRINT_PLAN §5). Trạng thái: `open` / `in-progress` / `fixed` / `accepted` (chấp nhận, có lý do).

| N-ID | Mức | Task | Trạng thái | PR | Ghi chú |
|---|---|---|---|---|---|
| N-01 | High | COR-01, COR-02 | open | | |
| N-02 | High | TST-01, TST-05 | open | | |
| N-03 | Medium | ARC-07, CQ-07, CQ-08, DOCP-02, ARC-08 | open | | |
| N-04 | Medium | ARC-03, ARC-04, ARC-05 | open | | |
| N-05 | Medium | COR-07, COR-08, CQ-10, DOCP-04 | open | | |
| N-06 | Medium | COR-04 | open | | |
| N-07 | Medium | COR-03 | open | | |
| N-08 | Medium | PRF-11, COR-10, COR-11 | open | | |
| N-09 | Medium | COR-05, DOCP-06 | open | | |
| N-10 | Medium | CQ-01…CQ-06 | open | | |
| N-11 | Medium | COR-06 | open | | |
| N-12 | Medium | TST-04 | open | | |
| N-13 | Medium | ARC-01, ARC-02, DOCP-01, DOCP-03, DOCP-05, DOCP-09 | open | | |
| N-14 | Medium | TST-02, TST-03, TST-06 | open | | |
| N-15 | Medium | DOCP-07, DOCP-08, DOCP-11 | open | | |
| N-16 | Low–Medium | TST-09 | open | | |
| N-17 | Low–Medium | CQ-07…CQ-10 | open | | |
| N-18 | Low–Medium | ARC-06, ARC-10, ARC-11, ARC-12 | open | | |
| N-19 | Low | PRF-01…PRF-04 | open | | |
| N-20 | Low | PRF-05 | open | | |
| N-21 | Low | CQ-12…CQ-17 | open (backlog) | | |
| N-22 | Low | ARC-09 | open | | |

## 9. Cách thực hiện (khi owner duyệt)

1. Owner trả lời các câu "đầu S1" ở §6, hoặc chấp nhận mặc định.
2. Mỗi task làm trên một nhánh riêng, PR nhỏ. PR ghi:
   - N-ID, task ID;
   - lệnh test đã chạy và kết quả đỏ/xanh;
   - cơ chế rollback đã thử;
   - một dòng CHANGELOG.
3. Chỉ merge khi CI xanh (13 job, sau TST-05 là `ci-gate`) và owner đã review. PR chạm hotspot theo thứ tự ở DEPENDENCIES §5.
4. Cuối mỗi sprint:
   - cập nhật §8;
   - ghi số đo theo TEST_STRATEGY §F;
   - rà lại task nếu master có thay đổi lớn ngoài kế hoạch (R-P5).
5. Cuối S6: chạy audit rút gọn theo N-ID và cập nhật báo cáo audit (bản riêng của owner, không đưa vào repo public).
