# DEPENDENCIES — Phụ thuộc, song song và xung đột file

Phạm vi: HEAD `725e3a8`. ID task theo [TASKS.md](TASKS.md). Sprint theo cột "Sprint (chốt)" trong bảng TASKS. Tài liệu này gồm:
- đồ thị phụ thuộc;
- đường găng;
- việc có thể làm song song;
- file có nguy cơ xung đột và thứ tự merge bắt buộc;
- quyết định của owner đang chặn task nào.

## 1. Quy ước

- **Phụ thuộc cứng** (→): task sau không thể merge, hoặc sẽ làm CI đỏ, nếu task trước chưa merge.
- **Phụ thuộc mềm** (⇢): nên làm trước để giảm rủi ro hoặc tránh làm hai lần. Có phương án tạm nếu phải làm ngược.
- **Xung đột file**: hai task sửa cùng file hoặc cùng khối mã. Không phụ thuộc logic, nhưng **không mở PR song song**. Merge theo thứ tự ở §5, PR sau rebase trên PR trước.

## 2. Đồ thị phụ thuộc (P0/P1 và các cạnh liên team quan trọng)

```mermaid
graph LR
  subgraph Testing
    TST01[TST-01 branch protection P0]
    TST02[TST-02 test-DB helper + guard]
    TST03[TST-03 zero-skip]
    TST04[TST-04 expand-only lint]
    TST05[TST-05 ci-gate]
  end
  subgraph Architecture
    ARC07[ARC-07 ADR release-state P0]
    ARC02[ARC-02 tiers P0]
    ARC01[ARC-01 pkg list P0]
    ARC03[ARC-03 Go signature gate P0]
    ARC04[ARC-04 TS surface gate P0]
    ARC08[ARC-08 release-consistency gate P0]
    ARC05[ARC-05 interface policy]
    ARC06[ARC-06 auditport]
    ARC09[ARC-09 Go-SQL authz matrix]
  end
  subgraph Core
    COR01[COR-01 anonymize-copy P0]
    COR02[COR-02 sensitive-catalog guard P0]
    COR03[COR-03 maintenance + CLI]
    COR04[COR-04 inactivity lock]
    COR05[COR-05 PAGE_TOKEN]
    COR07[COR-07 config warn + registry]
    COR08[COR-08 strict opt-in]
    COR06[COR-06 plugin env]
    COR13[COR-13 redact presigned]
    COR10[COR-10 handler timeout]
    COR11[COR-11 dispatcher]
  end
  subgraph CodeQuality
    CQ07[CQ-07 scaffold unreleased P0]
    CQ08[CQ-08 relative path]
    CQ01[CQ-01 best-effort helper]
    CQ02[CQ-02 mail errors]
    CQ03[CQ-03 audit after side-effect]
    CQ04[CQ-04 decodeStored]
    CQ06[CQ-06 errcheck ratchet]
    CQ10[CQ-10 config messages]
  end
  subgraph Docs
    DOCP02[DOCP-02 release status P0]
    DOCP05[DOCP-05 pkg prose]
    DOCP06[DOCP-06 runbook page token]
    DOCP04[DOCP-04 config reference]
    DOCP07[DOCP-07 CHANGELOG restructure]
    DOCP11[DOCP-11 UPGRADING]
    DOCP08[DOCP-08 SECURITY/CONTRIBUTING/LICENSE]
  end
  subgraph Performance
    PRF05[PRF-05 bundle gate one source]
    PRF11[PRF-11 dispatcher baseline]
  end

  ARC07 --> CQ07 --> ARC08
  ARC07 --> DOCP02 --> ARC08
  CQ07 --- CQ08
  ARC02 --> ARC01 --> ARC03 --> ARC04
  ARC01 --- DOCP05
  ARC05 --> ARC03
  PRF05 --> ARC04
  TST01 --> TST05
  TST01 -.gate thật.-> ARC03
  TST01 -.gate thật.-> ARC08
  TST02 --> TST03
  TST02 -.-> COR02
  TST02 -.-> COR04
  TST02 -.-> ARC09
  ARC07 -.quy tắc migration bất biến.-> TST04
  COR01 --> COR02
  COR01 --> CQ03
  ARC06 --> CQ03
  CQ01 --> CQ02
  CQ01 --> CQ03 --> CQ04 --> CQ06
  CQ02 --> CQ06
  COR03 --> COR13
  COR05 --> COR07 --> COR08
  COR07 --> CQ10
  COR07 --> DOCP04
  COR07 --> COR10
  PRF11 --> COR10 --> COR11
  COR05 -.cập nhật runbook.-> DOCP06
  DOCP02 --> DOCP07 --> DOCP11
  ARC03 -.chính sách Breaking.-> DOCP11
```

Nét liền là phụ thuộc cứng. Nét đứt là phụ thuộc mềm hoặc nguồn chính sách. `---` nghĩa là làm cùng PR.

### Cạnh phụ thuộc không có trong hình (P2/P3 hoặc trong cùng team)

| Task | Phụ thuộc | Loại |
|---|---|---|
| ARC-10 core import allowlist | — (task Core thêm cạnh import mới phải cập nhật allowlist, cố ý) | — |
| ARC-11 bỏ `batch → core/audit` | ARC-06, ARC-10 | cứng |
| ARC-12 ownership `core.*` | ARC-10 | mềm |
| COR-12 route option bỏ idempotency | COR-06 (cùng `go/module/*.go`) | xung đột file |
| COR-14 strict mặc định | COR-08 + quyết định owner (major) | cứng |
| CQ-05 decodeStored đợt 2 | CQ-04 | cứng |
| CQ-12…14 refactor Go | mọi bug-fix cùng file đã merge (COR-04, CQ-02, CQ-03) | cứng (đóng băng file) |
| CQ-15/16 refactor web | PRF-05, TST-08 (lưới coverage web), PRF-06 nếu làm | mềm |
| PRF-04 nén tĩnh | PRF-03 (ADR), PRF-05 | cứng |
| PRF-06 headroom bundle | PRF-05 | cứng |
| PRF-08 bench HTTP | PRF-07 (phương pháp và CV của runner) | cứng |
| PRF-09 bench ghi | PRF-08, PRF-07, TST-02 (mềm) | cứng |
| PRF-10 k6 nightly | PRF-07, PRF-08 | cứng |
| PRF-12 cập nhật PERF.md | PRF-07…11 | cứng |
| TST-06 chuyển 54 file test DB | TST-02, TST-03 | cứng |
| TST-07 promtool | dùng chung digest với TST-09 | mềm |
| TST-10 fuzz | COR-05, COR-07 (bề mặt parse ổn định) | mềm |
| TST-11 goleak | COR-11 | mềm (tránh viết hai lần) |
| DOCP-03 ARCHITECTURE.md | DOCP-01 (cùng file) | xung đột file |
| DOCP-10 module-authoring | DOCP-05, DOCP-09, DOCP-04 | mềm |
| DOCP-13 docs-check CI | DOCP-01, DOCP-05, DOCP-09 | cứng (nếu chưa xong thì check đỏ) |
| DOCP-14b (config/migration note machine_tx) | DOCP-04, DOCP-07, DOCP-11 | cứng (DOCP-14a ở S2 không phụ thuộc) |

## 3. Đường găng

Đây là chuỗi P0 tới trạng thái **có thể gắn tag**. Việc gắn tag vẫn là quyết định của owner (EC-01), không nằm trong kế hoạch.

```
S1: TST-01 ─────────────────────────────────────────────┐  (mọi gate chỉ có nghĩa khi là required check)
S1: ARC-07 → CQ-07(+CQ-08) + DOCP-02 ─────→ S3: ARC-08 ─┤
S1: ARC-02 → ARC-01(+DOCP-05) → S2: ARC-05 → ARC-03 → S3: ARC-04 ┤
S1: COR-01 → S2: COR-02 ────────────────────────────────┤
S2: DOCP-08 (SECURITY/CONTRIBUTING; LICENSE = owner) ───┤
S3: DOCP-07 → S4: DOCP-11 (UPGRADING) ──────────────────┴─→ Cuối S4: ứng viên tag
```

- **Chuỗi dài nhất:** DOCP-02 (S1) → DOCP-07 (S3) → DOCP-11 (S4). Muốn rút ngắn thì cho DOCP-11 viết song song với DOCP-07, theo nhóm Breaking đã biết.
- **Đường găng kỹ thuật:** ARC-02 → ARC-01 → ARC-05 → ARC-03 → ARC-04 (ARC-05 → ARC-03 là cạnh cứng, xem TASKS Phần C1). Nếu ARC-03 trễ thì ARC-04 và ARC-08 trễ theo.
- **Đường găng về quyết định:** ARC-07 cần owner trả lời ARC-Q2/ARC-Q3 ngay đầu S1, nếu không CQ-07, DOCP-02 và ARC-08 bị chặn. Phương án mặc định khi chưa có quyết định ở [MASTER_PLAN.md](MASTER_PLAN.md) §6.

## 4. Việc có thể làm song song

Mỗi sprint có 6 làn tương ứng 6 team. Trong cùng sprint, các làn chạy song song được, **trừ** các cặp ghi "tuần tự" (xung đột file, chi tiết §5).

| Sprint | Song song được (một làn mỗi team) | Phải tuần tự trong sprint |
|---|---|---|
| S1 | TST-01, TST-02, TST-03(báo cáo) · COR-09, COR-01 · ARC-07, ARC-02, ARC-01 · CQ-01, CQ-07+CQ-08 · PRF-03, PRF-05, PRF-07(bắt đầu) · DOCP-01, DOCP-03, DOCP-02, DOCP-05, DOCP-06 | `ci.yml`: TST-01 → PRF-05 → TST-02/03. `cli.go`: COR-09 → COR-01. ARC-02 → ARC-01 (hoặc cùng PR). `README`/`COMPATIBILITY`: ARC-01+DOCP-05 cùng PR → DOCP-02 → DOCP-03. `docs/ARCHITECTURE.md`: DOCP-01 → DOCP-03. `DECISIONS.md`: append (ARC-07, CQ-01); DOCP-01 chỉ sửa link |
| S2 | COR-02, COR-03, COR-04 · ARC-05 → ARC-03 · CQ-02, CQ-09 · TST-03(cưỡng chế), TST-05, TST-04 · PRF-07 · DOCP-08, DOCP-09, DOCP-14a | ARC-05 → ARC-03 (cứng). `serve.go`: chỉ COR-03. `docs/runbook.md`: COR-03 → TST-04 → DOCP-09. `ci.yml`: TST-03 → TST-05 → ARC-03 (step trong `api-breaking`). `privacy/*`: COR-02 → CQ-03 (hunk `privacy.go:723`) |
| S3 | COR-05, COR-07 · ARC-04, ARC-08, ARC-06 · CQ-03 · TST-04(kết), TST-09 · PRF-01, PRF-02, PRF-08 · DOCP-07 | `config.go`: COR-05 → COR-07 → PRF-01. `serve.go`/`audit.go`/`batch.go`: ARC-06 → CQ-03 → PRF-01. `ci.yml`: ARC-04 → ARC-08 → TST-09. `serve.go`: PRF-01 sau CQ-03. `CHANGELOG.md`: DOCP-07 trong cửa sổ đóng băng 1 ngày |
| S4 | COR-06, COR-08, COR-13 · ARC-09 · CQ-10, CQ-04 · TST-07 · PRF-08(kết), PRF-11 · DOCP-11 | `config.go`: COR-08 → CQ-10 (cùng `Validate`, hoặc thống nhất kiểu lỗi trước). `middleware.go`: COR-13 (COR-03 đã merge S2). `go/module/*`: COR-06 trước |
| S5 | COR-10 · DOCP-14b · ARC-09(kết), ARC-10 · CQ-04(kết), CQ-05 · TST-08, TST-06 · PRF-09 · DOCP-04 | `jobs.go`: PRF-11 (S4, chỉ `_test.go`) → COR-10. `config.go`: key timeout của COR-10 vào registry. TST-06 chỉ chạm package không có PR Core đang mở |
| S6 | COR-11 · ARC-11, ARC-12 · CQ-06 · TST-06(kết), TST-10 · PRF-04, PRF-10 · DOCP-12A, DOCP-13 | `jobs.go`: COR-11 (sau COR-10). `serve.go`: PRF-04. `.golangci.yml`: CQ-06. `ci.yml`: DOCP-13 |

## 5. Ma trận xung đột file và thứ tự merge

"Thứ tự" là thứ tự merge bắt buộc. PR sau phải rebase trên PR trước và chạy lại CI.

| File / khu vực | Task chạm vào | Thứ tự merge | Ghi chú |
|---|---|---|---|
| `.github/workflows/ci.yml` | TST-01 (`cancel-in-progress`), PRF-05, TST-02, TST-03, TST-05, ARC-03, ARC-04, ARC-08, TST-08, TST-09, DOCP-04, DOCP-13, PRF-13 | S1: TST-01 → PRF-05 → TST-02/03 · S2: TST-03 → TST-05 → ARC-03 · S3: ARC-04 → ARC-08 → TST-09 · S5: TST-08 → DOCP-04 · S6: DOCP-13 | **Hotspot số 1.** Có một người điều phối CI (vai trò ở MASTER_PLAN §4). Job mới phải vào `needs` của `ci-gate` (TST-05) và `.github/branch-protection.json`. PRF-08 và PRF-10 dùng workflow riêng (`perf-bench.yml`, `perf-nightly.yml`), không sửa `ci.yml` |
| `go/platform/config/config.go` (+ `keys.go` mới) | COR-05, COR-07, PRF-01 (key pprof), PRF-02 (phương án B), CQ-10, COR-08, COR-06 (key `plugins.strict_env_namespace`), COR-10 (key), COR-14 | COR-05 (S3) → COR-07 (S3) → PRF-01 (S3) → COR-08 (S4) → CQ-10 (S4) → COR-10 (S5) | Sau COR-07, **mọi key mới phải đăng ký vào registry**, kể cả `server.ops_addr` (hiện đọc thẳng ở `go/webkit/serve.go:178`) và key pprof. Test assert chuỗi lỗi ở `go/internal/core/notify/smtp_test.go:65` đổi trong CQ-10 |
| `go/webkit/serve.go` (+ `serve_test.go`) | COR-03 (`:71-73`), ARC-06, CQ-03, PRF-01, PRF-02 (B), COR-08, CQ-10, PRF-04 | COR-03 (S2) → ARC-06 (S3) → CQ-03 (S3) → PRF-01 (S3) → COR-08 → CQ-10 (S4) → PRF-04 (S6) | ARC-06 và CQ-03 cùng sửa các dòng `_ = rec.RecordOutcome` |
| `go/webkit/cli.go`, `rotate.go` | COR-09, COR-01, COR-03, COR-08, CQ-10 | COR-09 (S1) → COR-01 (S1) → COR-03 (S2) → COR-08 → CQ-10 (S4) | DOCP-16 chỉ cung cấp văn bản comment; CQ sửa |
| `go/webkit/app.go`, `redis.go` | CQ-10 | — | Lỗi in hai lần ở `app.go:168-169`; `requireRedis` ở `redis.go` |
| `go/webkit/storage.go` | COR-05 | — | `downloadKey()` đọc `os.Getenv` trực tiếp, nên phải kiểm cả hai nơi |
| `go/internal/platform/middleware/middleware.go` | COR-03, COR-13 | COR-03 (S2) → COR-13 (S4) | |
| `go/internal/core/privacy/*` + `queries/privacy.sql` + sqlc | COR-01, COR-02, CQ-03 | COR-01 (S1) → COR-02 (S2) → CQ-03 (S3) | Tách commit mã sinh sqlc |
| `go/internal/core/iam/service.go`, `queries/users.sql` | COR-04 | — | |
| `go/internal/core/iam/users.go` | CQ-02, CQ-12 | CQ-02 (S2) → CQ-12 (backlog, đóng băng file 1 ngày) | |
| `go/internal/core/auth/{human_tx,service,login}.go` | ARC-06, CQ-02 (`login.go:754`), CQ-06 (`//nolint` cho `human_tx.go:143,196`), ARC-09 (chỉ test) | CQ-02 (S2) → ARC-06 (S3) → CQ-06 (S6) | Mọi sửa logic quyền phát hiện qua ARC-09 thành task riêng có review bảo mật |
| `go/internal/core/audit/audit.go` | ARC-06, CQ-03, CQ-05 | ARC-06 → CQ-03 → CQ-05 | |
| `go/platform/batch/batch.go` | ARC-06, ARC-11 | ARC-06 (S3) → ARC-11 (S6) | |
| `go/internal/core/jobs/jobs.go` (+ `redact.go`) | PRF-11 (chỉ `_test.go`), COR-10, COR-11, CQ-05 (`redact.go`), TST-11 | PRF-11 (S4) → COR-10 (S5) → CQ-05 (S5, chỉ `redact.go`) → COR-11 (S6) → TST-11 (backlog) | Baseline của PRF-11 phải có **trước** khi merge COR-10 |
| `go/module/{plugin,router,deps,machines}.go` | ARC-02 (chỉ comment; thêm `capabilities.go`, `directory.go`), COR-06, COR-10 (field), COR-12 | ARC-02 (S1) → COR-06 (S4) → COR-10 (S5) → COR-12 (backlog) | Public API: chỉ additive. Sau ARC-03 phải cập nhật snapshot trong cùng PR |
| `go/internal/apisurface/*` + snapshot chữ ký | ARC-01, ARC-03, ARC-05 (`kinds_test.go`), ARC-10 (file riêng), ARC-12 + mọi PR đổi API public (COR-06/07/09/10/12) | ARC-01 (S1) → ARC-03 (S2) → ARC-05 (S4) → ARC-10 (S5) | Tách file test theo task để tránh xung đột. Từ S2, đổi chữ ký public thì phải regenerate snapshot, và reviewer duyệt diff snapshot |
| `go/internal/platform/pluginiso/{secrets,names}.go` | COR-06 | — | Plugin hiện có (`inventory`, `_evil`, `_dxfix`, `_e2edep`) không có cặp id lồng nhau |
| `tools/create-webkit-app/index.mjs` (+ `test.mjs`) | CQ-07, CQ-08 | cùng PR (S1) | ARC-08 chỉ đọc |
| `tools/webkit-plugin/lib/{new,doctor}.mjs` | CQ-09 | — | |
| `.golangci.yml` | CQ-06 | — | Chỉ siết thêm (errcheck `check-blank`), không nới scanner |
| `Makefile` | TST-02, ARC-03 (`api-surface-update`), ARC-08 (`release-check`), DOCP-04 (target gen), TST-13 | TST-02 (S1) → ARC-03 (S2) → ARC-08 (S3) → DOCP-04 (S5) → TST-13 (backlog) | |
| `deploy/helm/webkit/{values.yaml,values.schema.json,templates/deployment.yaml}` | PRF-01, PRF-02 | PRF-02 → PRF-01 (S3, cùng tuần) | |
| `deploy/helm/webkit/templates/prometheusrule.yaml` + `tests/` | TST-07 | — | Digest promtool thống nhất với TST-09 |
| `web/package.json`, `web/package-lock.json` | ARC-04 (script), TST-08 (`@vitest/coverage-v8`), PRF-04/06 | ARC-04 (S3) → TST-08 (S5) → PRF-04 (S6) | Thêm dependency cần owner duyệt (TST-Q5). Lockfile chỉ đổi ở TST-08 |
| `web/scripts/check-budget.mjs` | PRF-05 | — | |
| `web/.../DataTable.tsx`, `createApp.tsx` | CQ-15, CQ-16, PRF-06 | PRF-06 → CQ-16 (đều backlog) | |
| `go/internal/core/{auth/flow_test.go,sso/sso_test.go,me/me_test.go}` và test DB khác | TST-02, TST-06, test mới của COR-01/02/04 | TST-02 (S1) **trước** test DB mới của Core; TST-06 chỉ chạm package không có PR Core đang mở | |
| `go/internal/migrations/core/` | TST-04 (file lint mới), ARC-12 | — | Không task nào tạo migration mới. Nếu phát sinh thì phải qua TST-04 lint (mốc cắt sau `202612290505`) |
| `CHANGELOG.md` | mọi team; DOCP-02 (S1, heading), DOCP-07 (S3) | DOCP-02 → DOCP-07 (đóng băng 1 ngày) | Mỗi PR thêm đúng một dòng. Sau DOCP-07, ghi vào đúng nhóm Added/Changed/Fixed/Breaking/Migration |
| `README.md` | DOCP-02, DOCP-03, DOCP-05 (+ARC-01), DOCP-08, DOCP-10 | DOCP-05+ARC-01 → DOCP-02 → DOCP-03 (S1) → DOCP-08 (S2) | Team Docs tự xếp tuần tự |
| `docs/COMPATIBILITY.md`, `docs/guides/public-api.md` | ARC-01, ARC-02, ARC-05, DOCP-05, DOCP-11 | ARC-01+DOCP-05 (S1) → ARC-05 (S2) → DOCP-11 (S4) | |
| `docs/runbook.md` | DOCP-06, PRF-03, COR-03 (văn bản CLI), TST-04, DOCP-09, PRF-01/02, TST-09 (chính sách) | DOCP-06 (S1) → PRF-03 (S1) → COR-03 → TST-04 → DOCP-09 (S2) → PRF-01/02 (S3) | DOCP-06 viết theo hiện trạng; cập nhật lại khi COR-05 merge (S3) |
| `docs/DECISIONS.md`, `docs/adr/*` | ARC-07, ARC-02, ARC-05, CQ-01, PRF-03, COR-*, DOCP-08 | append-only | Xung đột nhỏ: rebase rồi giữ cả hai mục |
| `docs/guides/module-authoring.md` | DOCP-09, DOCP-10, ARC-01 (prose số gói) | ARC-01 → DOCP-09 → DOCP-10 | |
| `api/core.openapi.yaml` (+ mã sinh) | DOCP-12 (examples/EN), CQ-02 (nếu thêm `mail_queued`) | không song song | `api-breaking` và `core-api-compat` phải xanh. Mã sinh `go/api/coreapi`, `web/packages/core` đổi theo |

## 6. Quyết định của owner đang chặn task

Danh sách đầy đủ ở [MASTER_PLAN.md](MASTER_PLAN.md) §6, kèm phương án mặc định nếu chưa có câu trả lời.

| Quyết định | Chặn | Hạn cần có |
|---|---|---|
| Áp dụng branch protection và tập required check (TST-Q1..Q3) | TST-01, TST-05; giá trị thật của mọi gate | Đầu S1 |
| ARC-08 thêm step vào đường phát hành `push: tags v*` (Q-PROG2) | ARC-08 phần tag | S3 |
| Hạ gate P0 bắt buộc bằng `continue-on-error` khi gate báo sai (Q-PROG3) | Rollback của ARC-03/04/08, TST-05 | S2 |
| Release-state A/B; migration đã chạy ở môi trường nào chưa (ARC-Q2, ARC-Q3) | ARC-07 → CQ-07, DOCP-02, ARC-08, TST-04 | Đầu S1 |
| Phân tầng 4 gói; Experimental cho human_tx/machine_tx (ARC-Q1, ARC-Q5) | ARC-01, ARC-02, DOCP-05 | S1 |
| Trạng thái user sau anonymize (COR-Q1) | COR-01 | S1 |
| `create-webkit-app` warn hay refuse (CQ-Q3) | CQ-07 | S1 |
| Maintenance miễn những route nào (COR-Q3); inactivity khi số ngày ≤7 (COR-Q2) | COR-03, COR-04 | S2 |
| Export lỗi audit thì fail-closed? (CQ-Q1) | CQ-03 | S2 |
| PAGE_TOKEN: warn hay fail ở production (COR-Q4) | COR-05 | S3 |
| LICENSE, kênh báo lỗ hổng (DOCP-Q1, Q3) | DOCP-08 (phần LICENSE/SECURITY), tag | S2 (SECURITY), trước tag (LICENSE) |
| Dependency mới goleak, `@vitest/coverage-v8`; dependabot gomod/npm (TST-Q5, Q6) | TST-08, TST-09, TST-11 | S3 |
| Bypass gate API bằng nhãn `api-break-approved` (ARC-Q4) | ARC-03, ARC-04 | S2 |
