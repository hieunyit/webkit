# SPRINT_PLAN — Kế hoạch sprint

Gồm 6 sprint, mỗi sprint 1 tuần, cộng một backlog sau S6. Phạm vi: HEAD `725e3a8`. Task và chi tiết ở [TASKS.md](TASKS.md); thứ tự merge trong sprint ở [DEPENDENCIES.md](DEPENDENCIES.md) §4–§5.

## 1. Giả định năng lực

- Mỗi team là **một làn làm việc**: 1 người, hoặc 1 agent có người review. Mỗi sprint khoảng **5 ngày công effort**.
- Quy đổi effort: XS = 0,5 ngày, S = 2 ngày, M = 5 ngày, L = 10 ngày.
- **Mọi PR chỉ merge khi CI GitHub Actions xanh** (13 job, sau TST-05 gom vào `ci-gate`) và owner đã review. Owner review là nút cổ chai thật: khoảng 70 PR trong 6 tuần, tức 10–14 PR mỗi tuần (rủi ro R-P1 trong [RISKS.md](RISKS.md)).
- Bản nháp của các team dồn quá tải vào S1–S3 (ví dụ Architecture khoảng 7 ngày ở S1, Core khoảng 12 ngày ở S3). Lịch dưới đây đã cân lại. Task P3 và một ít P2 chuyển xuống backlog.
- Không đặt ngày lịch. S1 bắt đầu khi owner duyệt kế hoạch và trả lời các quyết định "đầu S1" ở [MASTER_PLAN.md](MASTER_PLAN.md) §6.

## 2. Tổng quan

| Sprint | Mục tiêu | Mốc kết thúc |
|---|---|---|
| **S1** | An toàn P0 và các nguồn sự thật | **M1**: master có branch protection; `anonymize-copy` xoá đủ dữ liệu nhạy cảm; trạng thái phát hành trung thực; danh sách gói public có một nguồn |
| **S2** | Gate chữ ký Go; lỗi đúng đắn P1 của Core; CI vững | Gate chữ ký Go chạy trên PR; maintenance và inactivity lock đã sửa; CI gate gom; skip-guard cưỡng chế |
| **S3** | Gate TS, gate release; config giai đoạn 1 | **M2**: đủ gate P0 (Go, TS, release-consistency); config cảnh báo key lạ; CHANGELOG có cấu trúc |
| **S4** | Hoàn tất P1 trước tag | **M3**: ứng viên tag. Mọi điều kiện của 12 §7 đã xong; owner quyết định EC-01 |
| **S5** | P1 còn lại và P2 vận hành | Config reference sinh từ mã; timeout cho handler; coverage web |
| **S6** | P2 và dọn dẹp | **M4**: P0/P1 xong toàn bộ; audit rút gọn theo N-ID |

## 3. Chi tiết từng sprint

Cột **Tải** là tổng effort ước của team trong sprint, tính bằng ngày công.

### S1 — An toàn P0 và các nguồn sự thật

| Team | Task | Tải |
|---|---|---|
| Testing | **TST-01** (P0, owner áp dụng cài đặt), TST-02, TST-03 (chế độ báo cáo) | 3,5 |
| Core | COR-09, **COR-01** (P0) | 5,5 |
| Architecture | **ARC-07** (P0), **ARC-02** (P0), **ARC-01** (P0, cùng PR với DOCP-05) | 5 |
| Code Quality | CQ-01, **CQ-07** (P0) + CQ-08 (cùng PR) | 3 |
| Performance | PRF-03, PRF-05, PRF-07 (bắt đầu: script có guard tên DB, capture môi trường) | 3 |
| Documentation | DOCP-01, DOCP-03, **DOCP-02** (P0), DOCP-05, DOCP-06 | 6 |

- **Thứ tự bắt buộc:**
  - `ci.yml`: TST-01 → PRF-05 → TST-02/03.
  - `cli.go`: COR-09 → COR-01.
  - ARC-07 phải được chấp nhận trước khi chốt chữ ở CQ-07 và DOCP-02. Nếu chưa có quyết định, dùng mặc định ở MASTER_PLAN §6.
- **Definition of Done của S1:**
  - `gh api .../branches/master/protection` trả 200;
  - test integration của COR-01 xanh trên CI, assert từng bảng nhạy cảm, kể cả `machine_credentials`, `machine_tx_proofs`, `human_tx_proofs`;
  - README, COMPATIBILITY và allowlist cùng nói 20 gói;
  - scaffold không có `--webkit-path` không còn sinh `go.mod` trỏ tới tag không tồn tại.

### S2 — Gate chữ ký Go, lỗi đúng đắn P1, CI vững

| Team | Task | Tải |
|---|---|---|
| Testing | TST-03 (cưỡng chế), TST-05, TST-04 (bắt đầu) | 5 |
| Core | **COR-02** (P0), COR-03, COR-04 | 6 |
| Architecture | ARC-05 (trước), **ARC-03** (P0) | 6 |
| Code Quality | CQ-02, CQ-09 | 4 |
| Performance | PRF-07 (đo end-to-end trên DB tạm) | 3 |
| Documentation | DOCP-08 (SECURITY/CONTRIBUTING; LICENSE chờ owner), DOCP-09, DOCP-14a | 4,5 |

- **Thứ tự:**
  - ARC-05 → ARC-03 (bước phân loại `[impl:framework]`, phụ thuộc cứng);
  - `serve.go`: chỉ COR-03 sửa trong S2;
  - `docs/runbook.md`: COR-03 → TST-04 → DOCP-09;
  - `ci.yml`: TST-03 → TST-05 → ARC-03.
- **DoD của S2:**
  - một PR thử đổi chữ ký public làm gate ARC-03 đỏ (bằng chứng âm);
  - super admin đăng nhập được khi maintenance bật; có lệnh CLI tắt maintenance;
  - inactivity lock chỉ khoá sau khi đã cảnh báo, có test cho nhánh gửi lỗi;
  - job DB của CI fail khi có test skip vì thiếu env.

### S3 — Gate TS, gate release, config giai đoạn 1

| Team | Task | Tải |
|---|---|---|
| Testing | TST-04 (kết), TST-09 | 5 |
| Core | COR-05, COR-07 | 7 (quá tải nhẹ; COR-07 có thể tràn sang đầu S4) |
| Architecture | **ARC-04** (P0), **ARC-08** (P0), ARC-06 (P2, trượt S4 nếu quá tải) | 7 |
| Code Quality | CQ-03 (sau ARC-06 và COR-02) | 5 |
| Performance | PRF-01, PRF-02, PRF-08 (bắt đầu) | 4,5 |
| Documentation | DOCP-07 (CHANGELOG, đóng băng 1 ngày) | 5 |

- **Thứ tự:**
  - `config.go`: COR-05 → COR-07;
  - `ci.yml`: ARC-04 → ARC-08 → TST-09;
  - `serve.go`/`batch.go`/`audit.go`: ARC-06 → CQ-03 → PRF-01;
  - `config.go`: COR-05 → COR-07 → PRF-01 (key pprof vào registry).
- **DoD của S3 (M2):**
  - ba gate P0 (chữ ký Go, bề mặt TS, release-consistency) chạy trên PR và nằm trong required checks;
  - key config lạ hoặc giá trị không parse được sinh cảnh báo có tên key;
  - CHANGELOG `[Unreleased]` chia thành Added/Changed/Fixed/Breaking/Migration notes, kiểm đếm không mất mục.

### S4 — Hoàn tất P1 trước tag

| Team | Task | Tải |
|---|---|---|
| Testing | TST-07 | 5 |
| Core | COR-06, COR-08, COR-13 | 4,5 |
| Architecture | ARC-09 (bắt đầu) | 5 |
| Code Quality | CQ-10, CQ-04 (bắt đầu) | 5 |
| Performance | PRF-08 (kết), PRF-11 (baseline dispatcher, trước COR-10) | 5 |
| Documentation | DOCP-11 (UPGRADING) | 5 |

- **Thứ tự:** `config.go`: COR-08 → CQ-10. `go/module/*`: COR-06 trước. `middleware.go`: COR-13.
- **DoD của S4 (M3, ứng viên tag):**
  - xong N-01, N-02, N-03, N-04, N-13;
  - có UPGRADING và SECURITY;
  - LICENSE đã được quyết định;
  - owner nhận checklist ở MASTER_PLAN §7 và **tự quyết định** có gắn tag hay không (EC-01, ngoài kế hoạch).

### S5 — P1 còn lại và P2 vận hành

| Team | Task | Tải |
|---|---|---|
| Testing | TST-08, TST-06 (bắt đầu) | 4,5 |
| Core | COR-10 (mặc định không timeout, opt-in) | 5 |
| Architecture | ARC-09 (kết), ARC-10 | 5 |
| Code Quality | CQ-04 (kết), CQ-05 | 5 |
| Performance | PRF-09 | 5 |
| Documentation | DOCP-04 (config reference sinh từ registry của COR-07), DOCP-14b (sau DOCP-04) | 6 |

- **Thứ tự:** `jobs.go`: PRF-11 (S4) → COR-10. CQ-05 chạm `jobs/redact.go` sau COR-10.
- **DoD:**
  - handler job/event quá timeout bị huỷ, có metric;
  - test ma trận Go↔SQL cho `human_require` và `machine_require` xanh;
  - `docs/reference/config.md` (hoặc tên tương đương) sinh tự động và có kiểm drift trong CI.

### S6 — P2 và dọn dẹp

| Team | Task | Tải |
|---|---|---|
| Testing | TST-06 (kết), TST-10 | 7 (TST-10 có thể sang backlog) |
| Core | COR-11 | 5 |
| Architecture | ARC-11, ARC-12 (mức 1) | 4 |
| Code Quality | CQ-06 (lint ratchet, sau CQ-02…05) | 2 |
| Performance | PRF-04, PRF-10 (k6 nightly, giai đoạn ghi nhận) | 5 |
| Documentation | DOCP-12 phase A (banner tài liệu nội bộ), DOCP-13 (docs-check) | 5 |

- **DoD của S6 (M4):**
  - mọi task P0/P1 đã merge;
  - chạy lại audit rút gọn: Reality Checker kiểm từng N-ID trên HEAD mới và ghi kết quả lần chạy 3 vào bản báo cáo riêng của owner (không đưa vào repo public).

## 4. Backlog sau S6 (P2/P3, xếp khi có năng lực)

| Task | Priority | Lý do để sau |
|---|---|---|
| COR-12 route option bỏ idempotency | P2 | Low security (SEC-07); cùng `go/module` với COR-06/10 |
| COR-14 strict config mặc định | P3 | Chỉ ở major, owner quyết |
| CQ-12…CQ-16 refactor file lớn | P3 | Move-only; đóng băng file; làm sau khi các bug-fix cùng file đã xong |
| CQ-17 đổi tên test | P3 | Chờ owner (mất `git blame`) |
| PRF-06 headroom bundle, PRF-12 cập nhật PERF.md, PRF-13 theo dõi binary/allocs | P2–P3 | Cần số đo của PRF-07…11 |
| PRF-10 bật ngưỡng k6 | P2 | Cần ≥10 đêm baseline |
| TST-11 goleak, TST-12 sleep/flake, TST-13 `make test-ci` | P3 | Sau COR-11; cần số đo flake |
| DOCP-10 module-authoring tuần tự, DOCP-12 phase B/C, DOCP-15, DOCP-16 | P2–P3 | Theo base-first; cần DOCP-04/05/09 xong |

## 5. Nghi thức mỗi sprint

- **Ngày 1:**
  - điều phối CI chốt thứ tự PR chạm `ci.yml`, `config.go`, `serve.go`, `CHANGELOG.md` trong sprint (DEPENDENCIES §5);
  - owner trả lời các quyết định có hạn trong sprint.
- **Trong sprint:**
  - PR nhỏ, mỗi PR đúng một task;
  - PR ghi N-ID, test hồi quy đỏ trước/xanh sau, và cơ chế rollback đã thử ([TEST_STRATEGY.md](TEST_STRATEGY.md) §E);
  - mỗi PR thêm đúng một dòng CHANGELOG.
- **Cuối sprint:**
  - bảng trạng thái N-ID (fixed/partial/open) cập nhật vào MASTER_PLAN §8;
  - số đo của TEST_STRATEGY §F (skip, coverage, thời gian CI, tỉ lệ pass khi rerun);
  - task trễ thì chuyển sang sprint sau, không bỏ DoD.
