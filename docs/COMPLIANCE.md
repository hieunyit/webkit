# Báo cáo tuân thủ thiết kế webkit 1.0 — lần 5 (C5)

- Ngày kiểm: 2026-12-12, trên commit **`b397392`** (sau đợt M: `5310d86` + `b397392`; giữa v4 và đợt M còn `f9e254c` docs và `68a5e58` đổi scope npm). Bản trước: `docs/COMPLIANCE-v4.md` (85,9 %), v3 82,4 %, v2 75,8 %, v1 63,7 %. (Lịch sử git đã viết lại; bảng đổi hash xem docs/DECISIONS.md mục 2026-12-12 "Viết lại lịch sử git". b397392 = d768b35.)
- Kiểm toán **chỉ đọc**, độc lập. `docs/internal/progress/M1..M5.md` và `DECISIONS.md` chỉ dùng để biết agent tuyên bố gì. Mọi mục đổi điểm đều đã đối chiếu bằng file:dòng, tên test, hoặc chạy thử.
- Mọi lệnh chạy trên **bản xuất `git archive b397392`** (scratchpad `c5/src`), không chạy trên working tree. Lý do: lúc chấm, S1 đang sửa `api/core.openapi.yaml`, `go/internal/core/settings/*`, `schema.d.ts`, `schema.zod.ts` (chưa commit). Các thay đổi đó **không tính**.
- Phương pháp **giữ nguyên v4**: cùng 333 hạng mục, cùng cách gộp hàng, cùng ký hiệu. **Đ** = ĐẠT (1), **MP** = MỘT PHẦN (0,5), **T** = CHƯA ĐẠT, **S** = sai (0). CXM = chưa xác minh, không chấm. Một mục chỉ Đ khi đáp ứng đủ đặc tả.
- Quyết định cố ý lệch spec trong `DECISIONS.md` vẫn **chấm theo spec**; quyết định được ghi chú bên cạnh điểm.

**Đã chạy thật (trong phiên này, trên `b397392`):**

| Việc | Kết quả |
|---|---|
| `go build ./... && go vet ./... && gofmt -l` (docker `golang:1.26`, DB `webkit_c5`) | sạch |
| `go test -p 1 -count=1 ./...` (module gốc, gồm `examples/`) | **44 gói ok, 0 FAIL** (v4: 42). Test Go dựng app từ `config.Config{}` nên chạy **reqvalidate ở chế độ enforce** |
| Test dò của C5 (`examples/inventory/c5_probe_test.go`, chỉ trong scratchpad, đã xoá sau khi chạy) | `PATCH /resources/{id}` ngoài phạm vi → 403, **+1** `authz.permission_denied`. `:batchUpdate` có một mục ngoài phạm vi → 422 `batch_failed`, **+0** audit từ chối (xem gap #1) |
| `helm template` + `promtool check rules` + `promtool test rules` (helm 3.16.3, prom v3.16.0) | **19 luật**, unit test SUCCESS. Bản render mặc định: `validate_requests: log`, `rate_limit_store: postgres`, `migrate.on_start: false`, 2 replica. `WEBKIT_DB_MIGRATE_URL` chỉ có ở Job migrate và CronJob partitions |
| Script If-Match trên OpenAPI lõi | 36 op khai If-Match. 6 op lô sửa đối tượng đã có nhận `items` bắt buộc + 428. `members:batchRemove` khai If-Match của nhóm + 412/428. `batchInvite`/`members:batchAdd` chỉ tạo mới (`x-batch-creates`). Các op còn lại không có If-Match là ngoại lệ như v3/v4 (phiên, token, SCIM, `:test`) |
| Script nullable trên body PATCH merge-patch | Các trường xoá được (`disable_at`, `expires_at`) khai `anyOf [Timestamp, null]`, nên reqvalidate không chặn `null` của RFC 7396. Test gửi `expires_at: nil` pass ở enforce |
| Web (`node:22`): `check:api`, `lint`, `typecheck`, `vitest`, `check:i18n`, `build`, `check:budget`, `knip`; Spectral; `rules.test.mjs` | `check:api`, `lint`, `check:i18n`, `build`, `knip` rc=0. Spectral: 0 lỗi (lõi + inventory). `rules.test.mjs` **8/8**. Bundle đầu **147,63 KB gzip** (ngưỡng 152). `typecheck` rc=0 **sau** `build`; trên bản checkout sạch thì `apps/demo` báo không tìm thấy `@hieunyit/webkit-ui` vì `types` trỏ vào `dist/`. Lỗi này có từ trước đợt M; nhưng job CI `ci.yml:56-64` chạy `typecheck` trước `build`, nên cần xác minh CI có xanh không. `vitest`: **240/241 pass, 29 file**. Test lỗi là `k4.test.tsx` "Users: Export CSV" (`FileReader.readAsText`: Blob khác realm giữa Node 22 và jsdom). File test này không bị đợt M sửa (chỉ đổi scope ở `68a5e58`); CI dùng Node 24. Xếp là lỗi môi trường, CXM, không phải hồi quy |

Chưa chạy lại: e2e Playwright (mock và thật), `storybook:build` + axe, `golangci-lint`, k6/soak (một soak đang chạy trên `webkit_soak`, không đụng tới), schemathesis live. Các mục này lấy theo báo cáo agent và đánh dấu CXM.

---

## (a) Bảng điểm

### a.1 Theo nhóm, so với v4

| Mục spec | Số mục | v4 Đ/MP/T/S | v5 Đ/MP/T/S | % v4 | % v5 | Δ |
|---|---|---|---|---|---|---|
| 2. Kiến trúc & công nghệ | 21 | 17/4/0/0 | 18/3/0/0 | 90,5 | **92,9** | +2,4 |
| 3. Tính năng (96 mã + ma trận + UI-01..10) | 107 | 89/18/0/0 | 93/14/0/0 | 91,6 | **93,5** | +1,9 |
| 4. Hợp đồng module | 18 | 15/3/0/0 | 15/3/0/0 | 91,7 | 91,7 | 0 |
| 5. Chuẩn giao diện | 33 | 27/6/0/0 | 28/5/0/0 | 90,9 | **92,4** | +1,5 |
| 6. SEC (27 mục chấm, 3 CXM) | 27 | 17/10/0/0 | 19/8/0/0 | 81,5 | **85,2** | +3,7 |
| 7. Dữ liệu & migration | 10 | 8/2/0/0 | 8/2/0/0 | 90,0 | 90,0 | 0 |
| 8. Cấu hình | 4 | 3/1/0/0 | 3/1/0/0 | 87,5 | 87,5 | 0 |
| 9. Chất lượng, CI, vận hành | 13 | 7/6/0/0 | 9/4/0/0 | 76,9 | **84,6** | +7,7 |
| 10. Phiên bản & quản trị | 6 | 2/1/3/0 | 3/2/1/0 | 41,7 | **66,7** | +25,0 |
| Tab Chuẩn API | 69 | 47/19/3/0 | 50/16/3/0 | 81,9 | **84,1** | +2,2 |
| 11. Checklist (25 mục; #26 CXM) | 25 | 13/12/0/0 | 16/9/0/0 | 76,0 | **82,0** | +6,0 |
| **Tổng** | **333** | **245/82/6/0** | **262/67/4/0** | **85,9** | **88,7** | **+2,8** |

### a.2 Tỷ lệ có trọng số

| | Đ | MP | T | S | Tính | % |
|---|---|---|---|---|---|---|
| v1 | 150 | 124 | 35 | 24 | 212 / 333 | 63,7 % |
| v2 | 193 | 119 | 18 | 3 | 252,5 / 333 | 75,8 % |
| v3 | 224 | 101 | 8 | 0 | 274,5 / 333 | 82,4 % |
| v4 | 245 | 82 | 6 | 0 | 286 / 333 | 85,9 % |
| **v5** | **262** | **67** | **4** | **0** | (262 + 67 × 0,5) / 333 = **295,5 / 333** | **88,7 %** |

Chuyển trạng thái v4 → v5: **19 mục tăng** (MP→Đ 17; T→Đ 1 là ma trận tương thích; T→MP 1 là changesets). **0 mục hạ.** Điểm ròng +9,5 → 295,5.

Trong 19 mục tăng, 3 mục là nhờ commit docs `f9e254c` (README, CHANGELOG, `docs/COMPATIBILITY.md`, `web/.changeset`), không phải đợt M: SEC-30, 10.3 changesets, 10.3 ma trận tương thích. Đợt M đóng góp 16 mục.

### a.3 Điểm của 8 gap xếp hạng trong v4

| # v4 | Gap | Kết quả v5 | Mục đổi điểm |
|---|---|---|---|
| 1 | AUD-02: ghi bị handler từ chối không audit | **Đóng phần chính, còn lỗ ở thao tác lô** | AUD-02 vẫn MP. Checklist #9 → Đ (cùng allowlist #6) |
| 2 | SEC-27 cảnh báo bảo mật | **Gần đủ**: 6 luật + counter + runbook + promtool test. Còn lỗ: gán super admin gián tiếp | 9.4 Cảnh báo → Đ; SEC-27 vẫn MP |
| 3 | AUD-05 forwarder audit | **Đóng** | AUD-05 → Đ, 9.4 Metric → Đ. 8.1 vẫn MP vì `object_lock` |
| 4 | A54 If-Match cho lô (hồi quy R1 của v4) | **Đóng** | A54 → Đ, checklist #10 → Đ |
| 5 | PLT-06/A64 limiter dùng chung | **Đóng**; A65 còn đếm theo từng pod | PLT-06 → Đ, A64 → Đ; A65 vẫn MP |
| 6 | AUD-04/SEC-11 allowlist | **Đóng cho audit**; log vẫn chỉ denylist | AUD-04 → Đ; SEC-11 vẫn MP |
| 7 | hidden_count | **Đóng** | RBAC-06, SEC-09, A53, checklist #8 → Đ |
| 8 | Kiểm schema lúc chạy, zod sinh, changelog | **Một phần**: zod sinh và changelog xong. Middleware có nhưng production mặc định `log`; Go vẫn không sinh server | §2 #11, §5 #31 → Đ. PLT-01, A69, A01, PLT-07, §2 #14 vẫn MP |

---

## (b) Lỗ hổng còn lại, xếp theo tác động thực tế

Effort: **S** ≤ 1 ngày, **M** 2–5 ngày, **L** > 1 tuần.

| # | Mã | Vấn đề (bằng chứng) | Đề xuất sửa cụ thể | Effort |
|---|---|---|---|---|
| 1 | AUD-02 | Thao tác lô bị từ chối quyền **theo từng đối tượng** không có audit từ chối. `batch.checkPerms` trả `PermissionDenied` (`go/platform/batch/batch.go:507-512, 620-621`), `fail()` chỉ ghi vào `errors[]`. Response là 422 `batch_failed` (all_or_nothing) hoặc 200 (per_item), không phải 403, nên `serveAudited` (`go/webkit/router_denied.go:27-55`) không bắt. Đã dò thật: lô có mục ngoài phạm vi → +0 `authz.permission_denied`; PATCH đơn lẻ cùng đối tượng → +1. Thử leo thang qua lô (`/users:batchDisable` với super admin, `/role-bindings:batchDelete` ngoài phạm vi) vì vậy không để lại dấu | Trong `batch.Handle`, gom các mục có `permission_denied`/`self_action_forbidden` rồi gọi `RecordOutcome(ctx, "denied", {Action: "authz.permission_denied", TargetID: id, Changes: {permission, route, code}})` với `batch_id`, trong tx riêng sau khi tx lô kết thúc (giống `serveAudited`). Thêm test kiểu probe ở trên | S |
| 2 | SEC-27 | "Gán super admin" chỉ được đếm khi tạo **trực tiếp** binding `role_code=super_admin` (`go/internal/core/audit/security.go:13-17`). Không đếm: thêm user vào nhóm đang giữ binding super_admin (`group.member_added`, SCIM `scim.group_updated`, ánh xạ nhóm IdP), hay CLI `auth.admin_created`. RBAC không cấm bind super_admin cho nhóm (`rbac/handlers.go:680-730`). Lối gán qua nhóm lại là cách phổ biến | Ở `group.member_added` / SCIM / IdP sync: nếu nhóm có binding super_admin hiện hành (một câu sqlc `EXISTS`) thì đặt `changes.grants_super_admin=true` và map sang `rbac.super_admin_granted`. Đếm thêm `auth.admin_created` | S |
| 3 | PLT-01, A69, A19 (DECISIONS M5) | Bước kiểm schema chạy ở mọi route, nhưng **production mặc định `log`** (`go/webkit/build.go:289-292`; Helm `values.yaml:281` `validate_requests: log`). Request sai spec, kể cả gửi trường `readOnly`, vẫn tới handler. Spec PLT-01 "Luôn có… kiểm schema"; dòng 2217 "readonly… gửi lên bị từ chối"; dòng 2227. Lý do trong DECISIONS hợp lý cho bản đầu, nhưng vẫn chấm theo spec | Theo dõi `webkit_request_validation_failures_total` qua một bản phát hành rồi đổi mặc định production sang `enforce`. Trước đó có thể enforce ngay riêng `read_only_field`/`unknown_field`. Thêm cảnh báo trên trang Hệ thống khi đang `log` (checklist "cấu hình nới lỏng") | S (code) + 1 chu kỳ |
| 4 | A65 | Đã đếm đúng số dòng thật (`listrows`, `ratelimit/routes.go:47-85`). Nhưng bộ đếm 20.000 bản ghi/giờ vẫn **trong bộ nhớ từng pod** (`buckets` map). Helm mặc định 2 replica: đọc 30.000 dòng chia đều 2 pod sẽ không cảnh báo | Đếm qua `PGLimiter`/bảng `rate_limit` dùng chung (đã có cho `rate_limit_store=postgres`): `Allow(ctx, "bulk_read", actor, 20000, 1h)` cộng `n` dòng | S |
| 5 | OPS-02, §2 #19 | Không đổi từ v4: access log vẫn đọc actor từ ctx ngoài (`internal/platform/middleware/middleware.go:169-171`) nên không có `user_id`; không có `module` | Đặt holder có thể sửa vào ctx ở `AccessLog`; `auth.Middleware` ghi actor, router ghi module | S |
| 6 | CSV-01, 7.4 | Không đổi: `PurgeImportRows` dùng `purgeBefore` (`dataio/dataio.go:620`; `queries/dataio.sql:55-56`), nên dữ liệu nhập còn tới 48 giờ | Dùng `expires_at < now` | S |
| 7 | 10.3 Deprecated/Sunset (T), A43 (T), 10.3 changesets | Không có header `Deprecation`/`Sunset` và metric (grep `Sunset` rỗng). Có `web/.changeset` nhưng CI không bắt PR kèm changeset, chưa có workflow "Version Packages". Hai commit đợt M không có changeset; `CHANGELOG.md:53` vẫn ghi lô "chọn theo id hoặc theo bộ lọc" (đã bỏ filter) | Middleware đọc `deprecated: true`/`x-sunset` từ spec gộp (reqvalidate đã index sẵn op), trả header và đếm `webkit_deprecated_calls_total{operation,token}`. CI: `changeset status --since=origin/master`. Sửa CHANGELOG | S–M |
| 8 | PLT-07, A01, §2 #14 | Go vẫn chỉ sinh model (`go/api/coreapi/gen.sh`); route/handler không sinh từ spec. Đã bù một phần: kiểm request lúc chạy, kiểm response trong test, `TestRBAC07_XPermissionMatchesRouter` | oapi-codegen `strict-server` chỉ cho kiểu request/response (không ép router), hoặc ghi ADR "spec là nguồn chân lý qua kiểm lúc chạy" và sửa câu chữ spec | L |
| 9 | 9 Schemathesis, 9.3, 9.1, A68, checklist #16 | Không đổi: `contract-fuzz` vẫn tuỳ chọn, có `continue-on-error` (`ci.yml:449-456`). Job bắt buộc chỉ nạp spec (`:206-208`). Chưa có ma trận vai trò × endpoint sinh từ x-permission. Đợt M thêm bước promtool (`ci.yml:91-94`) | Chạy schemathesis giới hạn ví dụ trên mỗi PR, bỏ `continue-on-error`. Sinh bảng test từ `RouteInfo` × vai trò | M |
| 10 | UI-07, §5 #13, UI-01/§5 #2, UI-05/§5 #25/#27 | Không đổi: `Conflict412Dialog` chỉ dùng ở `AdminSystemPage`; cảnh báo rời trang chỉ `beforeunload` (`webkit-ui/src/components/Form.tsx:107`), không có `useBlocker`; không có `sidebar_collapsed` trên server; chưa có `check:contrast` | Như v4 gap #11 | M |
| 11 | SEC-11 | Audit đã dùng allowlist. **Log** vẫn chỉ denylist (DECISIONS M1: "Không áp allowlist cho log") | Cho `wklog` một allowlist khoá thuộc tính ở cấp handler (`slog` ReplaceAttr): khoá ngoài danh sách bị bỏ ở production | M |
| 12 | IAM-11 | Không đổi: chưa có danh sách token không dùng quá N ngày | Job hằng ngày + danh sách trên trang Hệ thống | S |
| 13 | A34/A62, A50, A26, A35 | Không đổi: 304 chỉ ở `/settings` (`etag.CheckIfNoneMatch` không có nơi gọi khác); không có `fields`/`expand`; thông điệp lỗi trường của reqvalidate chỉ tiếng Việt (`reqvalidate.go:495-530`) | Như v4 gap #15. Đưa thông điệp reqvalidate qua `LocaleFromRequest` | M |
| 14 | OPS-03, OPS-08 | Không đổi: `migrate.on_start` mặc định true trong binary (`platform/config/config.go:278`; Helm false); dashboard không có panel SLO (grep `slo`/`error budget` trong `dashboard.json`: 0) | Như v4 gap #16 | S |
| 15 | AUD-07, 8.1 (DECISIONS: hoãn `object_lock`) | Không đổi | Làm sau qua S3 Object Lock | L |

Ghi chú về quyết định có chủ đích (chấm theo spec):
- **M5: `api.validate_requests=log` ở production** → PLT-01, A69, A19 giữ MP (gap #3). Ngoài production là `enforce` và toàn bộ test Go chạy enforce, nên phía kỹ thuật đã sẵn sàng.
- **M3: bỏ chế độ filter của lô, thay bằng `items [{id, version}]`** → đúng spec 5.1. A54 và checklist #10 lên Đ. Đây là thay đổi phá vỡ trong `/api/v1`. Chấp nhận được vì 1.0.0 chưa phát hành (CHANGELOG), nhưng phải xong trước khi publish (spec §11).
- **M4: `hidden_count` chỉ tính khi `include_hidden_count=true`** (trừ SA và effective-permissions luôn trả) → không trái spec ("chỉ được đếm"), Đ.
- **M1: action chưa khai allowlist vẫn giữ giá trị vô hướng** → lõi khai đủ (`audit/redact.go:16-85`), inventory khai `WithFields`. Mặc định này là lớp tương thích cho module bên thứ ba, không trừ điểm AUD-04; nên log cảnh báo cả khi giữ vô hướng.
- `object_lock` hoãn, SCIM không khoá tài khoản cục bộ, `tamper_evidence: none`: như v4.

---

## (c) Hồi quy

### Kết quả: **không có hồi quy làm hạ điểm**

Đã soát 30 mục Đ (bảng e), tập trung vào 5 vùng mà đợt M chạm tới:

| Vùng | Kiểm gì | Kết luận |
|---|---|---|
| If-Match cho lô (bỏ filter) | Mọi op lô trong OpenAPI (script); `batch.go:249-265` (ids/filter → 428); `TestM_4_*` pass; UI "chọn tất cả N" tải dòng (tối đa `BULK_RESOLVE_MAX=1000`, `webkit-core/src/bulk/bulk.ts:14`) rồi gửi theo lô 200; hộp xác nhận vẫn nêu số lượng (`BulkRunDialog.tsx:276-294`) | Không hồi quy. A58, UI-06, §5 #18 vẫn Đ. Hạn chế mới: chọn tất cả > 1.000 dòng thì báo thu hẹp bộ lọc. Không trái spec |
| Kiểm request lúc chạy | Vị trí sau guard quyền + 415/428, trước handler (`go/webkit/router.go:27-41, 116-117`); route không có trong spec, SCIM, streaming được bỏ qua (`reqvalidate.go:182-196`); `r.Batch` chỉ kiểm tham số nên giữ `batch_too_large` và 428; multipart không bị đọc body; trường nullable của merge-patch không bị chặn; 44 gói test pass ở enforce | Không hồi quy. **Production mặc định `log` không đạt PLT-01** (gap #3), nhưng v4 đã chấm PLT-01 là MP, nên đây không phải hạ điểm |
| Allowlist audit | Đối chiếu khoá `Changes` thật của mọi action lõi (grep `Action:` + `Changes:`) với `coreAuditFields` | Không mất dữ liệu quan trọng. `role.updated`/`role_binding.updated` dạng before/after vẫn giữ (`redact.go:128-133`); `scope` dạng object của `role_binding.*` được giữ; `settings.update` lấy khoá theo registry (`audit.go:793-799`). Chỉ bỏ địa chỉ email của `settings.test_email`, đúng AUD-05. Action không khai (`user.locked`, `auth.logout`...) không có Changes |
| Forwarder audit | `audit/forward.go`: subscription `audit.forward` cho `core.audit.recorded`, lô, retry 3 lần trong lời gọi + backoff outbox, dead-letter, `Idempotency-Key`, mặc định không PII, TLS verify mặc định; outbox không bị bỏ âm thầm khi tắt forward (`errForwardDisabled`); có metric và 3 alert | Đạt AUD-05. Không ảnh hưởng tx nghiệp vụ (chỉ publish trong tx) |
| Giới hạn tần suất | `rateLimitStore` (`go/webkit/serve.go:221-229`): production → postgres, có fallback fail-open về memory (`:231-245`); Helm render `postgres`; API thường (600/phút) vẫn memory như v4 | PLT-06/A64 lên Đ. A65 còn đếm theo pod (gap #4) |

### Phát hiện nhỏ (không đổi điểm)
- **Tài liệu agent sai so với code:** `docs/internal/progress/M5.md` mục 1.5 nói "spec giữ `required: [password, code]`… không đổi". Thực tế commit `b397392` đã bỏ `code` khỏi `required` (`api/core.openapi.yaml`, `x-changelog` dòng 13). Hành vi handler không đổi, nên SSO-05 vẫn Đ.
- `CHANGELOG.md:53` (gốc repo) còn mô tả chế độ filter của lô đã bị bỏ; đợt M không thêm changeset.
- Mã mục lô `precondition_failed` chỉ có trong mô tả OpenAPI và gói `batch`, chưa có trong bảng mã lỗi của spec/`apierr`. Spec cho phép thêm mã (§11), nên nên ghi vào danh mục mã.
- `webkit_security_events_total` tăng lúc ghi trong tx, nên có thể đếm dư khi tx rollback. DECISIONS chấp nhận đánh đổi này; ổn.
- Từ v4 vẫn còn: migration ngày tương lai `202612141000_notify_wakeup.sql`; `go/platform/batch` nay đã có test đơn vị riêng (`batch_test.go`), nên phát hiện này của v4 đã đóng.

---

## (d) Kiểm lại mọi mục v4 là MP/T (88 mục)

Đường dẫn Go tính từ `go/internal/core/` nếu không ghi khác; web tính từ `web/packages/`.

### Mục 2
| # | Hạng mục | v4 | v5 | Bằng chứng v5 |
|---|---|---|---|---|
| 9 | shadcn/Radix | MP | MP | không đổi |
| 11 | RHF + zod sinh từ OpenAPI | MP | **Đ** | `web/scripts/openapi-zod.mjs` chạy trong `gen:api`/`check:api`; `webkit-core/src/api/schema.zod.ts` (1.208 dòng); 12 file form import schema sinh; `m8.zod.test.tsx`. Chỉ form cài đặt hệ thống còn viết tay (`AdminSystemPage.tsx:42`) vì `SettingsPatch` là record không kiểu; chấp nhận được |
| 14 | oapi-codegen | MP | MP | vẫn chỉ sinh model (gap #8) |
| 19 | Prometheus/slog/OTel | MP | MP | access log vẫn thiếu `user_id`/`module` (gap #5) |

### Mục 3
| Mã | v4 | v5 | Bằng chứng v5 |
|---|---|---|---|
| IAM-11 | MP | MP | gap #12 |
| RBAC-06 | MP | **Đ** | `go/platform/pagination` `HiddenWhere`/`AndScopeCond`; role-bindings (`rbac/handlers.go`, `TestM_7_RoleBindingsHiddenCount`), effective-permissions (`rbac/service.go` `VisibleEffectivePermissions`, `TestM_7_EffectivePermissionsHTTP`), inventory `/resources` (`TestM_7_InventoryHiddenCount`), SA (đã có), `/audit-events` (`TestM_8_AuditHiddenCount`). Đếm trong SQL; `ScopeSet` rỗng thì bỏ trường. Web `HiddenCountNote` |
| AUD-02 | MP | MP | Đã ghi lệnh ghi bị handler từ chối (`go/webkit/router_denied.go`, `internal/platform/errors/outcome.go`, `TestM_1_HandlerDeniedWritesAudited`; probe C5 xác nhận). Còn lỗ: từ chối theo từng mục trong lô (gap #1). Đã có audit `dataio.export.download` |
| AUD-04 | MP | **Đ** | `audit/redact.go:16-85` (allowlist mọi action lõi có Changes), `module.AuditAction.WithFields`, `AuditEntry.Fields`; denylist là lớp 2; `TestM_6_*`. Inventory khai `WithFields` (`examples/inventory/module.go:73-82`) |
| AUD-05 | MP | **Đ** | `audit/forward.go` (stdout/http(s), NDJSON `webkit.audit.v1`, retry, dead-letter, idempotency, PII tắt mặc định); `jobs/batchsub.go`; metric `webkit_audit_outbox_*`; `TestM_3_*` pass |
| AUD-07 | MP | MP | `object_lock` hoãn (DECISIONS) |
| CSV-01 | MP | MP | gap #6 |
| PLT-01 | MP | MP | Đã có bước kiểm schema đúng vị trí (`go/webkit/router.go:27-41`), nhưng production mặc định `log` (gap #3; DECISIONS M5) |
| PLT-06 | MP | **Đ** | `go/webkit/serve.go:78-85, 221-229` (production/Helm → PG limiter dùng chung, fail-open); `TestM_5_RateLimitStoreDefault`, `TestEXT_S4_PGLimiterSharedAcrossPods`; header RateLimit/Retry-After như v4 |
| PLT-07 | MP | MP | `/api/docs` gộp + changelog (`system/openapi.go`, `TestM_8_DocsChangelog`), Spectral `wk-changelog`; không sinh server (gap #8) |
| OPS-02 | MP | MP | gap #5 |
| OPS-03 | MP | MP | `platform/config/config.go:278` mặc định true |
| OPS-08 | MP | MP | dashboard không có panel SLO |
| PRIV-05 | MP | MP | không đổi |
| UI-01 | MP | MP | sidebar chỉ `localStorage` |
| UI-05 | MP | MP | không có kiểm tương phản lúc build |
| UI-07 | MP | MP | gap #10 |
| UI-09 | MP | MP | không đổi |

### Mục 4
| Hạng mục | v4 | v5 | Bằng chứng |
|---|---|---|---|
| 4.1 Không import chéo | MP | MP | `.golangci.yml` không có depguard |
| 4.2 Trùng route báo lúc build | MP | MP | không đổi |
| 4.2 Lint examples/ | MP | MP | `web/package.json:15` |

### Mục 5
| # | v4 | v5 | Bằng chứng |
|---|---|---|---|
| 2 Sidebar nhớ theo user | MP | MP | như UI-01 |
| 13 Form/412 | MP | MP | gap #10 |
| 25 Kiểm AA lúc build | MP | MP | không đổi |
| 27 2 mức bóng | MP | MP | không đổi |
| 31 Form zod sinh | MP | **Đ** | như §2 #11 |
| 32 Ngôn ngữ | MP | MP | không đổi; thông điệp reqvalidate chỉ tiếng Việt |

### Mục 6
| Mã | v4 | v5 | Ghi chú |
|---|---|---|---|
| 09 | MP | **Đ** | như RBAC-06 |
| 11 | MP | MP | audit allowlist đã có; log vẫn denylist (gap #11) |
| 13 | MP | MP | không đổi |
| 17 | MP | MP | không đổi |
| 19 | MP | MP | không đổi |
| 24 | MP | MP | không đổi |
| 26 | MP | MP | không đổi |
| 27 | MP | MP | 6 luật `category: security` (`prometheusrule.yaml:91-155`), `for: 0m`, counter `webkit_security_events_total` (`platform/metrics/audit.go`), `docs/guides/siem.md`, runbook 10.2–10.8; promtool pass. Còn: gán super admin qua nhóm/SCIM/CLI không đếm (gap #2) |
| 29 | MP | MP | không đổi |
| 30 | MP | **Đ** | `README.md:190-194` (đầu mối báo lỗ hổng → `/.well-known/security.txt`), `go/webkit/serve.go:128,197-206`, runbook mục 5. Nhờ commit docs `f9e254c` |

### Mục 7, 8, 9, 10
| Hạng mục | v4 | v5 | Bằng chứng |
|---|---|---|---|
| 7.2 bảng lõi | MP | MP | không đổi |
| 7.4 giữ và xoá | MP | MP | như CSV-01 |
| 8.1 Khoá có tác dụng | MP | MP | `audit.forward` nay có tác dụng thật (đích stdout/http(s), `forward.go:59-95`); còn `object_lock` |
| 9 Schemathesis | MP | MP | không đổi (gap #9) |
| 9.3 Các bước CI | MP | MP | thêm promtool (`ci.yml:91-94`); còn thiếu schemathesis bắt buộc, test quyền sinh tự động, Argo CD |
| 9.4 Metric | MP | **Đ** | `webkit_audit_outbox_pending`/`oldest_pending_seconds`/`dead_letter`, `webkit_audit_forward_failures_total`, `webkit_audit_forwarded_total` (`platform/metrics/audit.go`); cùng các metric v4 đã có |
| 9.4 Cảnh báo | MP | **Đ** | Đủ danh sách mẫu của 9.4: 5xx, p95, job, **outbox audit** (`WebkitAuditForwardBacklog/Failing/DeadLetter`), login, cert TLS. Render 19 luật; `promtool test rules` SUCCESS |
| 9.1 testkit | MP | MP | không đổi |
| 9.1 Test quyền sinh từ x-permission | MP | MP | không đổi |
| 10.3 changesets | T | **MP** | `web/.changeset/config.json` (fixed group `@hieunyit/webkit-*`), script `changeset`. Chưa có CI bắt changeset theo PR và workflow Version Packages; đợt M không kèm changeset |
| 10.3 Deprecated/Sunset | T | T | grep `Sunset`, `// Deprecated:` trong Go: rỗng |
| 10.3 Ma trận tương thích | T | **Đ** | `docs/COMPATIBILITY.md` (Go, Node, PostgreSQL, Kubernetes ≥ 1.26, Helm), có cột nguồn |
| 10.4 examples/hello | MP | MP | không đổi |

### Tab Chuẩn API
| # | v4 | v5 | Bằng chứng |
|---|---|---|---|
| A01 | MP | MP | như §2 #14 |
| A05 | MP | MP | không đổi |
| A15 | MP | MP | không đổi |
| A19 | MP | MP | reqvalidate trả `read_only_field` ở enforce; production `log` (gap #3) |
| A25 | MP | MP | không đổi |
| A26 | T | T | không có expand |
| A34 | MP | MP | không đổi |
| A35 | MP | MP | không đổi |
| A41 | MP | MP | không đổi |
| A43 | T | T | không có Deprecation/Sunset |
| A49 | MP | MP | không đổi |
| A50 | T | T | không có `fields` |
| A51 | MP | MP | không đổi |
| A53 | MP | **Đ** | như RBAC-06 |
| A54 | MP | **Đ** | Khắc phục R1 của v4: `go/platform/batch/batch.go:249-265, 342-391, 513-528` (items bắt buộc, 428, so version trên dòng đã khoá sau kiểm quyền); `members:batchRemove` dùng If-Match của nhóm; Spectral `wk-if-match` bắt custom method mức collection (`api/spectral/checkOperationRules.js`); `TestM_4_*` (batch, iam, jobs, inventory) pass |
| A56 | MP | MP | không đổi |
| A57 | MP | MP | không đổi |
| A62 | MP | MP | không đổi |
| A64 | MP | **Đ** | như PLT-06 |
| A65 | MP | MP | đếm dòng thật (`TestM_5_BulkRead*`); bộ đếm theo từng pod (gap #4) |
| A68 | MP | MP | không đổi |
| A69 | MP | MP | `/api/docs` gộp + changelog + middleware kiểm schema đã có; production `log` (gap #3) |

### Mục 11 — checklist
| # | v4 | v5 | Ghi chú |
|---|---|---|---|
| 4 Brand + kiểm tương phản | MP | MP | không đổi |
| 8 Lọc trong SQL, chỉ đếm | MP | **Đ** | như RBAC-06 |
| 9 Audit cùng tx, đã che | MP | **Đ** | allowlist (AUD-04) + audit ghi bị handler từ chối. Lỗ của lô được tính ở AUD-02 |
| 10 version + If-Match | MP | **Đ** | như A54 |
| 11 Migration chỉ mở rộng | MP | MP | không đổi |
| 12 Handler idempotent | MP | MP | không đổi (forwarder có idempotency_key, nhưng mục này nói chung) |
| 13 Trang từ mẫu, 4 trạng thái | MP | MP | không đổi |
| 16 CI đủ bước và xanh | MP | MP | như 9.3 |
| 20 Kiểm thử SSO | MP | MP | không đổi |
| 22 Super admin dùng passkey | MP | MP | không đổi |
| 24 Pentest/DAST | MP | MP | không đổi |
| 25 SEC-18..23, WAL | MP | MP | không đổi |

---

## (e) Kiểm tra hồi quy trên 30 mục v4 là Đ

**Kết quả: 30/30 giữ Đ.**

| # | Mục | Kết quả | Bằng chứng |
|---|---|---|---|
| 1 | A58 lô ≤ 200, all_or_nothing, 422 `errors[]` | Đ | `batch.go:61` `MaxItems = 200`, `AllOrNothing` mặc định; `TestM_4_ParseItems`; reqvalidate bỏ body của `r.Batch` nên `batch_too_large` kèm count/max vẫn giữ |
| 2 | UI-06 bảng, chọn tất cả kết quả lọc | Đ | `useBulkTable({loadAll})`, `collectPages` (≤ 1.000 dòng, lô 200); `TestM_4_collectPages`, `j2.test.tsx` |
| 3 | §5 #18 xác nhận nêu số lượng | Đ | `BulkRunDialog.tsx:276-294` |
| 4 | RBAC-04 chống leo thang | Đ | lô so version **sau** kiểm quyền (`batch.go:507-528`; `TestM_4_RoleBindingsStaleAfterAuthz`: version cũ không lộ đối tượng ngoài phạm vi) |
| 5 | IAM-09 không mất super admin cuối | Đ | `TestJ_UsersBatchDisableSelfSuperAdminAndAudit` chuyển sang items, pass |
| 6 | RBAC-07 x-permission khớp router | Đ | gói `go/testkit` pass |
| 7 | 4.1 Route thiếu quyền không khởi động | Đ | `router.go`; `validateSlot` không đổi guard |
| 8 | AUD-01 audit cùng tx | Đ | audit nghiệp vụ vẫn `InTx`; chỉ bản ghi từ chối dùng tx riêng (`RecordOutcome`), hợp lý vì không có tx nghiệp vụ |
| 9 | AUD-03 cấu trúc | Đ | bản ghi từ chối có target lấy từ path (`router_denied.go:59-77`), batch_id cho lô |
| 10 | AUD-06 tra cứu theo phạm vi | Đ | `audit.Service.Query` dùng `pagination.List` + `AndScopeCond`; `TestM_8_AuditHiddenCount` |
| 11 | A46/A48 phân trang keyset + HMAC | Đ | `include_hidden_count` là khoá dành riêng, không đổi checksum page_token (`platform/query/filter.go`) |
| 12 | A59/A61 problem+json | Đ | reqvalidate 422 `validation_failed` có `pointer`/`parameter` (`TestM_8_EnforceBodyPointers`, `TestM_8_EnforceParams`) |
| 13 | A45 405 + Allow | Đ | route không khớp vẫn rơi về 404/405 (reqvalidate chỉ bọc route đã đăng ký) |
| 14 | A55 Idempotency-Key | Đ | `platform/idempotency` pass; reqvalidate trả lại body cho handler |
| 15 | PLT-04 ETag/If-Match đơn lẻ | Đ | `preconditions` (428) vẫn chạy trước bước kiểm schema (`router.go:117, 124-140`) |
| 16 | A12 201 + Location | Đ | Spectral (xem bảng chạy thật) |
| 17 | RFC 7396 merge-patch xoá trường bằng null | Đ | schema nullable (`anyOf [..., null]`); `TestEXT_H3_PatchGroupMemberAntiEscalation` (`iam/group_anti_escalation_test.go`) và `rbac/self_extend_role_elevation_test.go` gửi `expires_at: nil`, pass ở enforce |
| 18 | CSV-01/upload `POST /imports` (multipart) | Đ | reqvalidate không đọc body multipart (M5 mục 1.2); gói dataio pass |
| 19 | AUTH-08 CSRF + Origin | Đ | không đổi (`auth/middleware.go`) |
| 20 | A30 token không gọi /auth, /me | Đ | không đổi |
| 21 | SEC-02 CSP | Đ | không đổi |
| 22 | SEC-14 tách role migrate | Đ | `helm template`: URL migrate chỉ ở Job migrate và CronJob partitions |
| 23 | 9.4 Helm 2 replica | Đ | render `replicas: 2` |
| 24 | 7.3 migration | Đ | đợt M không thêm migration (cột `version` đã có); sqlc mới trong `queries/` |
| 25 | §2 #5 sqlc | Đ | `ClaimDueDeliveriesForSubscription`, `ForwardOutboxStats`, `CountHiddenEffectiveGrants` đều qua sqlc |
| 26 | SSO-05 liên kết tài khoản | Đ | handler không đổi; schema bỏ `required: code` cho tài khoản chưa có MFA (xem c) |
| 27 | SSO-10 SCIM | Đ | không đổi |
| 28 | CSV-04 chống CSV injection | Đ | không đổi (`csvlist.go`) |
| 29 | §5 #33 / checklist 15 i18n | Đ | `check:i18n` (xem bảng chạy thật); khoá mới `app.hiddenByScope`, `bulk.*` có đủ vi/en |
| 30 | 9.2 bundle | Đ | xem bảng chạy thật (ngưỡng 152 KB) |

---

## (f) Tuyên bố của agent không đúng hoặc chưa đủ

| Nguồn | Tuyên bố | Thực tế |
|---|---|---|
| M1 / DECISIONS M1 | "AUD-02: router audit lần ghi bị handler từ chối" | Đúng với 403 ở mức request. Từ chối theo từng mục trong thao tác lô không được audit (probe C5) |
| M2 | "WebkitSuperAdminGranted" phủ việc gán super admin | Chỉ phủ binding trực tiếp; gán qua thành viên nhóm, SCIM, CLI không đếm |
| M2 | "Bulk-read counts the real rows" | Đúng, nhưng bộ đếm vẫn theo từng pod |
| M5 §1.5 | "`confirmLink` spec giữ `required: [password, code]`, không đổi" | Commit đã bỏ `code` khỏi `required` (`x-changelog` ghi rõ) |
| M5 / DECISIONS | "Kiểm request lúc chạy (PLT-01)" | Có, nhưng production mặc định `log`, không chặn; spec yêu cầu kiểm luôn có |
| M3 | Docs cập nhật | `CHANGELOG.md:53` gốc repo còn mô tả chế độ filter đã bỏ |

---

## Phụ lục: chưa xác minh
- CXM: e2e Playwright (mock và thật; M3/M5 báo 8/8 pass), `storybook:build` + axe, `golangci-lint` (M5 báo 0 issue), k6/soak, schemathesis live. Hạ tầng: SEC-01, 07, 28; checklist #26.
- Mockup `Mockup giao diện chuẩn webkit.html` là file đóng gói, không đọc được dạng văn bản. Đợt M chỉ thêm `HiddenCountNote` và thay đổi luồng lô; không có thay đổi bố cục cần đối chiếu mockup.
