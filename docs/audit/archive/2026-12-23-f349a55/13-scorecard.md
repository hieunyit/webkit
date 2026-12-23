# 13 — Framework Scorecard (Phase 3)

Phạm vi chấm: snapshot `f349a55` (local `master`, 2026-12-17) + thay đổi chưa commit. `origin/master` đi trước 241 commit
(914 file) — xem §5. Điểm hạng mục lấy từ báo cáo chuyên môn **sau hiệu chỉnh của Reality Checker** (12-reality-check.md §10).

## 1. Bảng điểm

| Hạng mục | Trọng số | Điểm (0–10) | Đóng góp | Confidence | Nguồn |
|---|---|---|---|---|---|
| Architecture | 15% | 7.5 | 11.25 | Medium | 01, 12 |
| Framework Core | 15% | 7.5 | 11.25 | Medium | 02, 12 |
| Code Quality | 10% | 7.0 | 7.00 | Medium | 03, 12 |
| Security | 10% | 7.5 | 7.50 | Medium | 04, 12 |
| Performance | 10% | 7.0 | 7.00 | Medium (micro) / Low (end-to-end) | 05 |
| API Design | 10% | 7.0 | 7.00 | Medium | 06, 12 |
| Testing | 10% | 7.0 | 7.00 | Medium | 07, 12 |
| Developer Experience | 10% | 6.0 | 6.00 | Medium | 10, 12 |
| Documentation | 5% | 6.0 | 3.00 | Medium | 09, 12 |
| DevOps & Release | 5% | 5.5 | 2.75 | Medium | 08, 12 |
| **Tổng** | **100%** | | **69.75 ≈ 69.8 / 100** | | |

**Xếp loại tham khảo: Needs Improvement (60–69), sát ngưỡng Good.** Không có hạng mục N/A. Competitive Position
(11-comparison, 6.0, Confidence Low) chỉ để tham khảo, **không** tính trọng số vì không thuộc bộ tiêu chí.

**Điểm tạm tính.** Tỷ lệ đánh giá hoàn thành ước khoảng **80%**: chưa chạy test tích hợp cần Postgres/Redis (389/804 test Go
bị skip), chưa chạy Playwright/Schemathesis/`-race`/coverage, chưa đo startup và hiệu năng HTTP/DB end-to-end,
chưa kiểm tra branch protection/CI trên GitHub. Các phần này ghi **Unknown** trong từng hạng mục, không quy về 0 hay 10.

**Readiness không do điểm quyết định:** sau xác minh có 0 Critical, 1 High (R-01). Xem kết luận ở README.md.

## 2. Chi tiết từng hạng mục

### Architecture — 7.5
- Đạt: `go/module` không import nội bộ; đồ thị core→core là DAG; `internal/platform` không import core; frontend một chiều
  core→ui→app→demo; public API hẹp và được test cưỡng chế (`go/internal/apisurface/apisurface_test.go:16-36`, 19 gói).
- Trừ: hợp đồng audit qua type assertion trên interface vô danh (R-15, `go/internal/core/auth/service.go:144`, `go/webkit/router.go:320`);
  `go/platform/batch` import `internal/core/audit` (`batch.go:56`); `go/webkit` phình to; SQL xuyên component trên schema `core`
  (intentional, rủi ro drift); ARCHITECTURE.md lệch code (13 vs 17 component).
- Unknown: cohesion nội bộ `iam`/`auth`/`rbac`.
- Nâng điểm: test allowlist import giữa core component + bảng table-ownership; interface audit có tên kiểm lúc Build.

### Framework Core — 7.5
- Đạt: Build theo pha, route thiếu guard làm Build lỗi (`router.go:94`); router deny mặc định (`router.go:263,287`);
  shutdown có ngân sách từng bước; `WithTx` rollback an toàn khi panic; jobs `FOR UPDATE SKIP LOCKED` + lease.
- Trừ: getter cấu hình im lặng rơi về default khi parse lỗi, `Validate` dùng cùng getter (R-07); `deploy_env` nhiều cách hiểu
  tại HEAD (R-11, đã sửa upstream); bất biến "audit cùng tx" chỉ bằng convention (CORE-03); dispatcher event một goroutine,
  handler không timeout (R-16).
- Nâng điểm: parse cấu hình strict + cảnh báo khoá lạ; lint/analyzer cho audit-in-tx; timeout handler.

### Code Quality — 7.0
- Đạt: 145 lần wrap `%w`; panic chỉ ở lỗi lập trình/init; không `log.Fatal`; TS: 0 `: any`, 0 `@ts-ignore`, 0 TODO;
  `go build`/`go vet`/`gofmt`/eslint sạch (đã chạy, EXIT 0 — 08-devops).
- Trừ: 277 chỗ `_ =` (≈32 `json.Unmarshal`), lỗi gửi mail mời im lặng (R-14); 37 hàm >100 dòng, `iam/users.go` 1589 dòng,
  `createApp()` 634 dòng (R-19); 11 cast `as any` quanh điều hướng; helper LIKE-escape lặp 3 lần.
- Nâng điểm: helper best-effort có log; tách file theo trách nhiệm; helper điều hướng typed.

### Security — 7.5
- Đạt: cookie `__Host-session` Secure/HttpOnly/Lax; CSRF HMAC gắn session, chỉ miễn `Bearer` (`middleware.go:371-426`);
  Argon2id có semaphore; TLS bắt buộc ở production (`config.go:513-527`); OIDC hardening; Helm non-root, read-only rootfs,
  default-deny NetworkPolicy; CI có gitleaks/govulncheck/gosec/OSV/Trivy/ZAP, 45/45 action pin SHA; fix review cũ có mặt.
- Trừ: `anonymize-copy` bỏ sót credential/token hash và dữ liệu module (R-03); khoá page-token thô, không min length,
  runbook rotation sai (R-04); `deploy_env` (R-11, HEAD); user bị khoá không cảnh báo (R-06); tool CI không pin (R-18).
- Unknown: kết quả scanner thực tế trên HEAD; branch protection.
- Nâng điểm: R-03, R-04, R-06 xong; pin tool CI.

### Performance — 7.0
- Đạt (đo thật, 05 §7): validate request ~29 µs/GET, 51–69 µs/POST; Argon2 20 MB/op khớp PERF.md; binary 48 MiB (stripped);
  initial JS 151,98 KB gzip ≤ budget 152 KB; keyset pagination, query-budget test, cache có chặn, import CopyFrom.
- Trừ: allocs POST tăng (94 vs 66 trong PERF.md) không ai phát hiện; budget còn dư 0,02 KB (PERF-08); không nén HTTP ở app,
  không yêu cầu nén ở ingress (R-17); không pprof/GOMEMLIMIT; perf gate CI vắng tại HEAD (đã có upstream).
- Unknown: startup (cần DB), latency/RPS HTTP+DB, Core Web Vitals. Đo trong điều kiện load 9–16 do session khác.
- Nâng điểm: đo lại PERF.md end-to-end ±30%; ghi yêu cầu nén; khôi phục headroom bundle.

### API Design — 7.0
- Đạt: RFC 9457 + `code` ổn định + `request_id`; oasdiff gate HTTP; Spectral custom rules; header Deprecation/Sunset; `module.Base`
  + example hello cho bề mặt nhỏ lúc bắt đầu.
- Trừ: không có gate tương thích chữ ký Go/npm (R-02); số gói public không nhất quán 15/16/18/19; `go/module` ≥165 khai báo
  trộn plugin/dataset/storage chưa phân tầng Stable/Experimental (R-08); npm `export *` không có API report.
- Nâng điểm: snapshot `go doc -all` + `.d.ts` diff trong CI; nhãn Experimental; một nguồn sự thật cho danh sách gói.

### Testing — 7.0
- Đạt (đã chạy): Go 54 package ok / 0 FAIL (415 pass, 389 skip không có DB); node tooling 98/98, Spectral 11/11; chất lượng assertion
  auth/RBAC cao, role matrix toàn route, clock injection; CI `-race` + coverage 75% + retries 0.
- Trừ: vitest 11/479 đỏ tại snapshot (tạm thời, sửa ở merge kế — R-21) nhưng được push thẳng (R-05); hai tên env DB, `DROP SCHEMA`
  không guard, `make test` không tới DB (R-12); không coverage frontend, không fuzz, migration chỉ có guard test; 45 `time.Sleep`.
- Unknown: coverage thực tế, flake rate, e2e.
- Nâng điểm: gộp env + guard; coverage FE; fuzz parser; test nâng cấp migration.

### Developer Experience — 6.0
- Đạt (đã chạy): scaffold → build → test → web build xanh không cần credential (~10–15 phút ước lượng); lỗi startup gom nhiều lỗi,
  nêu tên env; testkit không cần DB; typed client từ OpenAPI; Vite HMR + proxy.
- Trừ: luồng mặc định (không `--webkit-path`) hỏng vì tag `v1.0.0` không tồn tại (R-01); project sinh ghim đường dẫn tuyệt đối;
  scaffold không có CRUD/test; guide module dạng phụ lục theo ticket (R-13); không UPGRADING; `--help` thiếu `--webkit-path`.
- Nâng điểm: R-01; quickstart tuyến tính; scaffold có test mẫu + chỉ tới generator CRUD.

### Documentation — 6.0 (đối tượng nội bộ; 3.5 nếu đánh giá như open-source)
- Đạt: README (HEAD) đúng, 14/14 link nội bộ hợp lệ, 23/23 mục đối chiếu doc-code khớp, 19/19 gói public có `// Package`,
  DECISIONS.md ghi lý do thiết kế.
- Trừ: không LICENSE/CONTRIBUTING/SECURITY; không config reference (>100 trường); không upgrade guide (R-09); guide/kiến trúc chỉ
  tiếng Việt; ARCHITECTURE.md lệch code; ngày trong DECISIONS.md không đáng tin (12 mục ghi ngày sau commit).
- Nâng điểm: R-09 + đồng bộ ARCHITECTURE.md.

### DevOps & Release — 5.5
- Đạt: CI rất rộng; Dockerfile digest-pinned, `-trimpath`, distroless nonroot; quyền workflow read-only; promtool test; Helm hardened.
- Trừ: trạng thái phát hành mâu thuẫn — chart mặc định kéo image `:1.0.0` chưa từng build (R-01, High); push thẳng lên master
  bỏ qua gate (R-05); rollback qua migration chưa lint expand-only (R-10); observability Helm tắt mặc định, promtool phủ 20/29 alert;
  tool CI không pin, dependabot thiếu gomod/npm (R-18).
- Unknown: branch protection, CI có xanh trên origin.
- Nâng điểm: R-01, R-05, R-10, R-18.

## 3. Bảng phát hiện sau xác minh theo mức độ

| Mức | Số | Mục |
|---|---|---|
| Critical | 0 | — |
| High | 1 | R-01 |
| Medium | 9 | R-02, R-03, R-04, R-05, R-06, R-07, R-08, R-09, R-13 (+R-10 Medium tại HEAD) |
| Low | 8 | R-12, R-14, R-15, R-16, R-17, R-18, R-19, PERF-08 |
| Đã sửa upstream | 3 | R-11, R-20, R-21 |

## 4. Điều kiện để nâng xếp loại

- **Lên Good (≥70):** xử lý R-01 (+0.5 DevOps, +0.5 DX) là đủ vượt ngưỡng.
- **Lên Very Good (≥80):** thêm R-02/R-08 (API), R-03/R-04/R-06 (Security), R-07 (Core), R-09 (Docs), R-13 (DX), coverage FE + fuzz
  (Testing), đo end-to-end (Performance), và có bằng chứng runtime (test tích hợp chạy được).

## 5. Ghi chú về upstream

Theo 12-reality-check: trên `origin/master` đã sửa R-11 (`deploy_env`), R-20 (perf gate CI), R-21 (vitest); sửa một phần R-10
(diễn tập rolling-upgrade) và R-03 (anonymize-copy chạy trong một tx). Reality Checker ước Security ~7.5 và DevOps ~6.5 cho upstream.
Ước lượng định hướng cho upstream ≈ **71–72/100** — **không phải điểm chính thức** vì 914 file thay đổi chưa được audit; khuyến nghị
chạy lại audit trên `origin/master`.
