# 12 — Reality Check (Phase 2, kiểm chứng độc lập)

Người thực hiện: Reality Checker (độc lập với 11 agent Phase 1). Ngày: 2026-12-23.
Mặc định hoài nghi: một finding không đúng chỉ vì có agent viết ra. Nhưng cũng không thổi phồng: không nâng mức chỉ để báo cáo trông nghiêm trọng hơn.

---

## 1. Phạm vi và phương pháp

**Snapshot được audit:** `master` cục bộ, HEAD `f349a55` (2026-12-17), cộng thay đổi chưa commit (`README.md`, `AuditSection.tsx`).
**Upstream:** `origin/master` = `2a0e09e` (2026-12-23), đi trước **241 commit** (`git rev-list --count f349a55..origin/master`). `f349a55` là tổ tiên của `origin/master`.
Upstream chỉ được đọc read-only bằng `git show origin/master:<path>`, `git grep … origin/master`, `git log f349a55..origin/master`. Không checkout, pull hay fetch.

**Cách làm:**
- Đọc toàn bộ phần findings của 00–11 và đối chiếu với `framework-audit-2026-12-23.md`.
- Với mỗi mục trong brief: mở đúng file và dòng được trích, kiểm xem code có khớp mô tả không, rồi kiểm cùng đường dẫn trên `origin/master`.
- Chỉ dùng lệnh đọc (cat/sed/grep/git show/git log/git diff). **Không chạy build, test hay benchmark.** Các con số chạy thử (vitest, go test, benchmark) do agent Phase 1 cung cấp; ở đây chỉ kiểm chúng có nhất quán với source hay không.

**Quy ước verdict:**
| Verdict | Nghĩa |
|---|---|
| CONFIRMED | Đọc code/tài liệu thấy đúng như mô tả, có path:line |
| LIKELY | Cơ chế đúng, tác động chưa tái hiện được |
| UNVERIFIED | Không đủ dữ liệu trong môi trường này |
| FALSE POSITIVE | Sai, hoặc không phải vấn đề của sản phẩm |
| INTENTIONAL DESIGN | Đúng sự thật nhưng là quyết định có ghi lại; chỉ còn rủi ro hoặc nợ tài liệu |

**Cột Upstream:** `fixed` = đã sửa trên `origin/master`; `partial` = sửa một phần; `present` = vẫn còn; `changed-unclear` = có thay đổi liên quan nhưng không kết luận được nếu không chạy; `n/c` = chưa kiểm.

**Lưu ý quan trọng:** mọi điểm số và kết luận "production readiness" trong 11 báo cáo áp cho một snapshot đã cũ 6 ngày và thiếu 241 commit. Ít nhất 3 finding chính đã được sửa hoặc thay đổi đáng kể trên upstream (xem §2).

---

## 2. Bảng xác minh

### 2.1 Các finding High

| ID gốc | Vấn đề | Sev gốc | Verdict | Sev cuối | Upstream | Bằng chứng (path:line) |
|---|---|---|---|---|---|---|
| API-02 | Không có gate tương thích chữ ký Go/npm | High | CONFIRMED | **Medium** (sẽ thành High lúc tag đầu tiên) | present | Grep `apidiff\|gorelease\|api-extractor` trong `.github`, `Makefile`, `web/package.json` không có kết quả, kể cả trên origin. `go/internal/apisurface/apisurface_test.go:16-36` chỉ so tên gói. Upstream thêm job `core-api-compat` (`origin/master:.github/workflows/ci.yml:137-156`), nhưng job này kiểm catalog schema `core_api` của DB, **không** kiểm chữ ký Go/TS. Hạ mức vì: chưa có tag, chưa publish và chưa có consumer ngoài, nên hiện chưa ai bị phá. Đây là việc **bắt buộc trước v1.0.0**, nhưng chưa phải lỗi đang gây hại. |
| DOC-01 | Thiếu LICENSE/CONTRIBUTING/SECURITY/CoC | High | CONFIRMED | **Medium** (High nếu mục tiêu là open-source) | present | `ls LICENSE* CONTRIBUTING* SECURITY*` không thấy file nào. Trên origin cũng không có (`git ls-tree origin/master`). Repo đang private (memory dự án). `docs/SECURITY-REVIEW.md` là báo cáo review, không phải chính sách disclosure. |
| DOC-02 | Không có configuration reference tập trung | High | CONFIRMED | **Medium** | present | `docs/guides/` không có file cấu hình nào, origin cũng vậy. `webkit.yaml` chỉ có 47 dòng demo, trong khi `go/platform/config/config.go` có hơn 100 khoá. Đây là rào cản cho người vận hành nhưng không phải lỗi runtime. Các khoá bí mật đã được tài liệu hoá rải rác trong `docs/runbook.md` (21 lần nhắc `WEBKIT_`). |
| OPS-01 | Rollback qua migration chưa diễn tập; expand-only không cưỡng chế | High | CONFIRMED tại HEAD | **Medium** | **partial** | HEAD: `docs/runbook.md:16` giả định "schema tương thích vì chỉ mở rộng". `docs/drills.md:9,18` ghi "chưa kiểm được rollback qua một migration". `go/internal/migrations/guard.go:13-25` chỉ kiểm migration **của module** (phạm vi schema), không kiểm expand-only cho core. Upstream đã thêm job CI `rolling-upgrade` (`origin/master:.github/workflows/ci.yml:189-202`, chạy `tools/contract/rolling-upgrade.sh`: binary cũ chạy trên schema mới, rồi rollback image) và mục runbook 2.0b (`origin/master:docs/runbook.md:25-37`, `TestR10_UpgradeFromFirstRelease`). Vẫn còn thiếu: lint tĩnh chặn DROP/RENAME trong migration core. Diễn tập chỉ phủ một cặp bản. |
| OPS-02 | Chưa có tag/workflow release nhưng đã ghi 1.0.0 | High | CONFIRMED (phần "tạm dừng publish" là INTENTIONAL) | **High** (release blocker) | present | `git tag` trả về rỗng. `CHANGELOG.md:114` ghi `## [1.0.0] - 2026-12-12` (trên origin ở dòng 254). `deploy/helm/webkit/Chart.yaml:5-6` ghi `appVersion "1.0.0"`. `docs/RELEASING.md:3` ghi "CHƯA KÍCH HOẠT". Việc tạm dừng publish là quyết định của chủ dự án. Nhưng **hành trình người dùng mặc định đang hỏng**: `helm install` kéo image `:1.0.0` không tồn tại, còn `create-webkit-app` không có `--webkit-path` thì sinh `go.mod` yêu cầu `v1.0.0` và npm `^1.0.0`, cả hai chưa tồn tại (`tools/create-webkit-app/index.mjs:120,132`). Giữ High vì đây là một luồng hỏng có thật, không chỉ là sai tài liệu. |
| TEST-01 | Vitest đỏ: 11 test, 6 file | High | CONFIRMED tại snapshot | **Low** (tạm thời); tách ra một vấn đề quy trình mới, R-05 | **fixed** (theo source, chưa chạy) | `web/packages/webkit-app/src/pages/HomePage.tsx:4,10` chỉ render `ReportsHome`. `app.test.tsx:44,90,187` vẫn chờ `home-widget-slot`. Commit sửa là `7dea26d` ("restore home widgets slot") trong PR #15 (`8282582`), tức merge **ngay sau** `f349a55` trên first-parent. Báo cáo 07 viết nguyên nhân là "HEAD cục bộ đã lệch origin", điều này **sai**: `f349a55` được **push thẳng lên master** (không phải merge commit, nằm trên first-parent của origin/master). Vậy CI gate trên PR đã bị bỏ qua. Xem R-05. |

### 2.2 Các finding Medium chính

| ID gốc | Vấn đề | Sev gốc | Verdict | Sev cuối | Upstream | Bằng chứng (path:line) |
|---|---|---|---|---|---|---|
| CORE-01 = SEC-02 | `deploy_env` là chuỗi tự do, có nhiều cách hiểu "production" | Medium | CONFIRMED | Medium | **fixed** | HEAD: `config.go:221` (mặc định "production", không validate), `config.go:546-547` `IsProduction` so khớp đúng chuỗi, `go/webkit/cli.go:148-153` chấp nhận thêm alias `prod`. Các kiểm tra phụ thuộc: `config.go:509-510` (page token), `513-520` (verify-full), `526-527` (rediss). Origin: `ParseDeployEnv` + enum + "unknown value is an error", `IsProductionEnv` fail-closed (`origin/master:go/platform/config/config.go:572-636`). |
| CORE-02 | Getter cấu hình im lặng rơi về default khi parse lỗi | Medium | CONFIRMED | Medium | present | `config.go:~615-650`: `Bool/Int/Duration` trả `def` khi parse lỗi. `config.go:464` validate `server.shutdown_delay` bằng chính getter đó, nên `"20"` (thiếu đơn vị) thành 0 và lọt qua. Trên origin getter giữ nguyên (`origin/master:…/config.go:~756-790`). Upstream chỉ thêm decode strict cho một số section (plugins), không áp cho getter. |
| CORE-03 | Audit cùng tx chỉ là quy ước | Medium | CONFIRMED (sự kiện) / INTENTIONAL một phần | **Low** | present | `go/module/deps.go:150` ghi "MUST call it in the same tx" nhưng không có cơ chế cưỡng chế. `go/testkit/contract/contract.go` không có kiểm tra audit (grep rỗng, origin cũng vậy). Hạ mức vì module in-process là code tin cậy theo DECISIONS 2026-12-12 ("in-process (tin cậy)"). Plugin không tin cậy đi qua `capAudit`/`seal` (`go/internal/plugins/deps.go:95`, `seal.go:40`). |
| CORE-04 | Một dispatcher event mỗi pod, handler không timeout, lease 10 phút | Medium | CONFIRMED (code) / LIKELY (tác động) | **Low** | present | `jobs.go:1104` chỉ có một `loop("event dispatch")`. `jobs.go:675` `safeHandle(ctx, …)` không có timeout riêng. `jobs.go:718-721` reclaim theo `DeliveryLease`. Origin giống hệt (`jobs.go:1119`). Ngữ nghĩa at-least-once vẫn đúng, các subscriber hiện tại đều nhẹ, và chưa có số đo nào cho thấy nghẽn. |
| SEC-01 | `anonymize-copy` để lại credential/token hash, bỏ qua Anonymize của module | Medium | CONFIRMED | Medium | **partial** | HEAD `go/internal/core/privacy/privacy.go:155-184`: chỉ đổi users, scrub audit_pii, xoá sessions, login events, privacy keys. Lỗi từ bước 2 trở đi bị nuốt. `AnonymizeAllUsers` (`queries/privacy.sql:16-21`) chỉ đổi `name/email`. `cli.go:165` chỉ truyền pool, không truyền registry. Origin (`privacy.go:193-231`) đã chạy trong một tx và trả lỗi khi một bước hỏng, nhưng **vẫn không** xoá `core.credentials`/MFA và không revoke `api_tokens`. Các lệnh đó chỉ có trong luồng ẩn danh từng user (`origin/master:queries/privacy.sql:117,124`). |
| SEC-03 | Page-token key thô, không min length; runbook hứa rotation có phiên bản | Medium | CONFIRMED | Medium | present | `go/platform/pagination/offset.go:28-34` dùng `module + ":" + k`, tức chuỗi thô. `go/webkit/storage.go:52-60` lấy HMAC từ cùng secret để ký download link. `config.go:509` chỉ kiểm khác rỗng. `docs/runbook.md:79` hứa "chỉ thêm phiên bản mới… khoá cũ chỉ dùng để xác minh", không khớp code. Bằng chứng phụ: `docker-compose.yml:22` truyền giá trị dạng `1:<b64>`, và code dùng nguyên chuỗi đó, kể cả tiền tố `1:`, làm khoá. Thêm `,2:…` sẽ đổi khoá của mọi token. Origin không đổi. |
| TEST-02 | `WEBKIT_TEST_DB` và `WEBKIT_TEST_DB_URL` | Medium | CONFIRMED | **Low** | present | `Makefile:2` chỉ forward `WEBKIT_TEST_DB`. `go/internal/core/auth/flow_test.go:69-72`, `sso_test.go`, `me_test.go` đọc `WEBKIT_TEST_DB_URL`. CI đặt cả hai biến (`ci.yml:207-208`) nên CI không bị ảnh hưởng. Chỉ chạy cục bộ mới bỏ sót test mà không báo. |
| TEST-03 | `DROP SCHEMA core CASCADE` không có guard tên DB | Medium | CONFIRMED | **Low** (rủi ro mất dữ liệu dev) | present | `flow_test.go:79,82`, `sso_test.go:364-365`, `me_test.go:57-58`. Origin giống hệt. Lưu ý cho khuyến nghị: DB test của CI tên là `webkit` (`ci.yml:207`), nên guard theo hậu tố `_test` như 07 đề xuất **sẽ làm CI đỏ**. Cách đúng là opt-in tường minh (`WEBKIT_TEST_ALLOW_DROP=1`). Production được bảo vệ gián tiếp vì DB production phải có `verify-full`. |
| ARCH-01 | Truy vấn SQL xuyên component trên schema `core` dùng chung | Medium | CONFIRMED (sự kiện) / INTENTIONAL DESIGN | **Low** | present | Đếm lại từ `go/internal/core/iam/queries/*.sql`: `core.role_bindings` ×16, `core.roles` ×10, `core.group_members` ×12. `rbac`: `core.group_members` ×13. Số đếm lệch nhẹ so với 01 nhưng cùng kết luận. Một schema và một bảng goose là thiết kế có ghi trong `docs/ARCHITECTURE.md`. Chính 01 cũng gọi đây là "trade-off chấp nhận được". |
| ARCH-02 | Hợp đồng audit qua type assertion vô danh | Medium | CONFIRMED | **Low** | present (mẫu này còn lan rộng) | `go/internal/core/auth/service.go:142-148`, `go/webkit/router.go:320-324`, `sso/idtoken_audit.go:72`. Đã có wrapper thật bọc `Deps.Audit` (`plugins/deps.go:95` `capAudit`, `seal.go:40` `auditFunc`), nhưng router và auth dùng `app.deps.Audit` gốc, nên hiện **không có đường nào thực sự mất audit**. Upstream thêm chỗ dùng mẫu này: `auth/human_tx.go:82`, `platform/batch/batch.go:633`. |
| API-03 | Bề mặt `go/module` quá rộng, chưa phân tầng ổn định | Medium | CONFIRMED | Medium | present (đang rộng thêm) | `go/module/plugin.go` 693 dòng, `dataset.go` 520 dòng. Hàng `go/module` trong `origin/master:docs/guides/public-api.md:12` đã thêm A5 `Workspace*`. Không có nhãn "Experimental" (grep rỗng trên origin). |
| PERF-01 | Không nén HTTP ở tầng Go | Medium | CONFIRMED (vắng mặt) | **Low** | present | Grep `gzip\|compress\|brotli` trong `go/` (trừ test) chỉ thấy `system/docs.go`. Không có trong `deploy/helm/webkit/templates`. DECISIONS và runbook không nói gì về nén. Hạ mức vì mô hình triển khai mục tiêu là K8s + ingress (runbook §2), nơi nén thường đã có. Chỉ cần sửa tài liệu (XS). Trong báo cáo 05 có mâu thuẫn số liệu: §4 nói "5-6x", §8 nói "~3,1x" cho initial JS. Số đúng là ~3,1x (466 KB raw / 152 KB gzip). |
| CODE-01/02 | File handler và hàm quá lớn | Medium | CONFIRMED (metric) | **Low** | present | `wc -l`: `iam/users.go` 1589 dòng (origin 1601), `rbac/handlers.go` 1108, `audit/audit.go` 1201, `jobs/jobs.go` 1169. Handler viết tay là INTENTIONAL (DECISIONS 2026-12-16 "spec là nguồn chân lý, handler không sinh từ spec"). Chưa có lỗi nào được quy cho kích thước file. |
| CODE-04 (+CORE-05) | `_ =` nuốt lỗi, kể cả mail mời | Low | CONFIRMED | Low | present | `iam/users.go:492,570,870,1354,1408` (`_ = s.auth().SendLink`). Trên origin vẫn còn ở `:492,570,870,1366,1420`. |
| DX-02 | Scaffold ghim đường dẫn tuyệt đối | Medium | CONFIRMED, nhưng chỉ khi dùng `--webkit-path` (chế độ dev có chủ đích) | Medium (gộp vào R-01) | present | `tools/create-webkit-app/index.mjs:42-43` (`path.resolve`), `117-132`. Không có cờ đó thì dùng `^1.0.0`/`v1.0.0`, nhưng các bản đó chưa tồn tại, nên chế độ mặc định không chạy được. Nguyên nhân gốc là OPS-02. |
| DX-01 | Scaffold không có CRUD và test | Medium | CONFIRMED | Medium | present | `index.mjs:224-228`: `handleList` trả `items: []` cứng. Origin giống hệt. Có generator khác là `webkit-plugin new --crud`, nhưng tài liệu không dẫn tới. |
| CMP-08 | Lõi quá rộng so với bằng chứng sử dụng | Medium | UNVERIFIED (giả thuyết chiến lược) | **Low** (không có hành động code) | n/a | `go/internal/core` có 17 thư mục. Khoảng 134,7k dòng Go không phải test (đo bằng `find go -name '*.go' ! -name '*_test.go'`; 11 nói ≈83k, có thể đếm khác phạm vi). Không có dữ liệu sử dụng nào. Agent 11 tự ghi Confidence: Low. |

### 2.3 Spot-check các finding khác

| ID gốc | Verdict | Sev cuối | Ghi chú |
|---|---|---|---|
| API-01 / DOC-05 | CONFIRMED | Medium → **Low** | Số gói là 19 (allowlist), 18 (`public-api.md:7`), 16 (`COMPATIBILITY.md:88`, README HEAD `:41`). Vẫn còn "16" trên origin. Gộp thành R-08. |
| API-05 | CONFIRMED / INTENTIONAL DESIGN | Low | DECISIONS chấp nhận break trước tag. Gộp vào R-01. |
| OPS-03 | LIKELY | Medium → Low | `Makefile:2` không có `--network host`. Cơ chế đúng, nhưng chưa chạy thử. |
| OPS-04 | CONFIRMED | Medium → Low | `docker-compose.yml` không có `profiles:` (grep rỗng). Là ma sát dev, không phải rủi ro. |
| OPS-05 | LIKELY nhưng **bị chặn bởi guard khác** | Low → Info | `docker-compose.yml:17-18` mặc định `sslmode=disable` và `redis://`. Nếu đặt `deploy_env=production` thì `config.go:513-527` đã từ chối khởi động. Kịch bản "production chạy với khoá công khai" chỉ xảy ra khi người dùng tự đổi cả DB URL lẫn Redis URL sang TLS mà vẫn quên khoá. |
| PERF-02 | CONFIRMED tại HEAD | Medium | **fixed** upstream: `perf-smoke` (`origin/master:ci.yml:269`), `perf-nightly.yml`, `perf-large.yml`. |
| TEST-08 | CONFIRMED, có một chi tiết sai | Low | 07 viết "chỉ job perf (`:616`) có `timeout-minutes`". Tại HEAD **không có job perf**, dòng 616 là `contract-fuzz`. 08 (OPS-17) ghi đúng. |
| DOC-04 | **FALSE POSITIVE** (không phải lỗi sản phẩm) | Info | Là thay đổi chưa commit trong working tree của người dùng (`git status`: `M README.md`). HEAD đúng. Agent 09 cũng tự ghi "không phải lỗi tài liệu trong HEAD", vậy mà vẫn xếp Medium/P0. |
| CODE-06 | CONFIRMED | Medium → Low | `as any` quanh router. Open redirect đã được `safeInternalPath` chặn (audit trước đã xác nhận FP). Chỉ còn nợ type. |
| DX-03, DX-07, DOC-03/06/08/09/10/11 | CONFIRMED (tài liệu) | Medium → Low | Chất lượng tài liệu nội bộ. Không chặn dùng nội bộ. Gộp vào R-09. |

---

## 3. Danh sách hợp nhất (canonical)

| R-ID | Vấn đề | Gộp từ | Sev cuối | Priority | Upstream |
|---|---|---|---|---|---|
| R-01 | Phát hành: "1.0.0" đã ghi nhưng chưa có tag/image/module/npm. Helm mặc định và scaffold mặc định hỏng | OPS-02, API-05, DX-02, OPS-13 (một phần), DOC-14 | **High** | P0 trước khi có người dùng thứ hai | present |
| R-02 | Không có gate tương thích chữ ký Go/npm | API-02, API-04 | Medium (High lúc tag) | P0 trước tag | present |
| R-03 | `anonymize-copy` không ẩn danh credential/token/dữ liệu module | SEC-01 | Medium | P1 | partial |
| R-04 | Khoá page-token: chuỗi thô, không min length, dùng lại cho download link; runbook rotation sai | SEC-03 | Medium | P1 | present |
| R-05 | **(mới)** Commit được push thẳng lên `master`, bỏ qua CI gate của PR | TEST-01 (nguyên nhân gốc) | Medium | P1 | present (4 commit push thẳng từ snapshot đến nay, gồm 2 `feat`) |
| R-06 | **(mới, bị 11 báo cáo bỏ sót)** Job khoá user không hoạt động có thể khoá mà không cảnh báo | framework-audit CODE-02 | Medium | P1 | present |
| R-07 | Getter cấu hình im lặng rơi về default; khoá viết sai bị bỏ qua | CORE-02 | Medium | P1 | present |
| R-08 | Số gói public và hợp đồng SemVer không nhất quán; `go/module` chưa phân tầng ổn định | API-01, DOC-05, API-03, ARCH-07, API-07 | Medium | P0 (quyết định trước tag) | present |
| R-09 | Thiếu tài liệu vận hành và đóng góp: LICENSE/SECURITY/CONTRIBUTING, config reference, upgrade guide | DOC-01, DOC-02, DOC-03, DX-07 | Medium | P1 | present |
| R-10 | Rollback qua migration: expand-only chưa được lint | OPS-01 | Medium → Low trên upstream | P1 | partial |
| R-11 | `deploy_env` nhiều cách hiểu | CORE-01, SEC-02 | Medium tại HEAD | đóng | **fixed** |
| R-12 | Test infra: hai tên biến env, DROP SCHEMA không guard, `make test` không tới DB | TEST-02, TEST-03, TEST-09, OPS-03 | Low | P2 | present |
| R-13 | Onboarding: scaffold không có CRUD/test, guide dạng phụ lục | DX-01, DX-03, DOC-08, API-08 | Medium | P2 | present |
| R-14 | Nuốt lỗi: mail mời, `json.Unmarshal`, `Events.Publish` | CODE-04, CORE-05, CORE-08 | Low | P2 | present |
| R-15 | Hợp đồng ngầm qua type assertion; `batch` import core | ARCH-02, ARCH-03 | Low | P3 | present |
| R-16 | Event dispatcher: không timeout handler | CORE-04 | Low | P3 | present |
| R-17 | Không nén HTTP (cần ghi rõ yêu cầu ở ingress) | PERF-01 | Low | P2 | present |
| R-18 | Supply chain CI: tool không pin, dependabot thiếu gomod/npm | OPS-06, OPS-07, SEC-04, SEC-05, OPS-08 | Low–Medium | P2 | n/c chi tiết |
| R-19 | Kích thước file/hàm, mã đợt trong tên test | CODE-01, CODE-02, CODE-05, ARCH-06, CODE-06, CODE-07, ARCH-08 | Low | P3 | present |
| R-20 | Perf gate trong CI | PERF-02, PERF-04 | Medium tại HEAD | đóng | **fixed** |
| R-21 | Vitest đỏ tại snapshot | TEST-01 | Low (tạm thời) | đóng | **fixed** (theo source) |

**Sau xác minh: Critical = 0. High = 1 (R-01).**

---

## 4. False positive và kết luận thiếu bằng chứng

1. **DOC-04 (Medium/P0):** working tree của người dùng không phải khiếm khuyết của sản phẩm. Hạ xuống Info.
2. **TEST-01, phần root cause:** "HEAD cục bộ đã lệch origin" là sai. `git log --first-parent origin/master` cho thấy `f349a55` là commit thường trên master, không phải merge. Vấn đề thật là push thẳng (R-05).
3. **TEST-08:** "job perf (`:616`)" sai; dòng đó là `contract-fuzz`.
4. **OPS-05:** tác động "production chạy với khoá công khai" đã bị guard TLS chặn (`config.go:513-527`), vì compose mặc định dùng `sslmode=disable` và `redis://`.
5. **PERF-01:** hệ số "5-6x" ở §4 không có cơ sở và mâu thuẫn với số đo ~3,1x ở §8 của chính báo cáo.
6. **00-project-overview §5 và 01-architecture:16,84 ("15 gói"):** con số này lấy từ DECISIONS 2026-12-12 (lúc thu hẹp từ 51 gói), đã cũ. Allowlist hiện có 19.
7. **CMP-08 / CMP-02:** là giả thuyết chiến lược (agent tự ghi Confidence Low), không phải finding. Không được dùng để trừ điểm như một lỗi đã xác nhận.
8. **11-comparison "≈83k dòng Go":** đo lại non-test được ~134,7k. Có thể khác phạm vi (bỏ generated hoặc plugins), nhưng 11 không ghi phạm vi đo.
9. **TEST-03, khuyến nghị guard hậu tố `_test`:** sẽ làm CI đỏ vì DB của CI tên là `webkit`. Đề xuất chưa kiểm khả thi.
10. **SEC-01, câu "token production vẫn dùng được trên staging":** đúng về cơ chế (hash SHA-256 không khoá). Nhưng tác động chỉ là quyền truy cập **staging**, không phải production. Mức Medium là phù hợp, không nên nâng.

---

## 5. Mâu thuẫn giữa các báo cáo và cách giải quyết

| Mâu thuẫn | Các phía | Giải quyết |
|---|---|---|
| Số gói Go public: 15 / 16 / 18 / 19 | 00 và 01 (15), COMPATIBILITY và README (16), public-api (18), 06 và 09 (19) | **19** là con số đúng, vì `apisurface_test.go:16-36` được test cưỡng chế. 18 là cách gộp `testkit`+`testkit/contract` thành một dòng bảng. 16 và 15 đã cũ. |
| Severity của `deploy_env` | CORE-01 Medium, SEC-02 Medium, cùng một vấn đề | Gộp thành R-11. Đã sửa upstream. |
| DevOps "CI gate mạnh, build/lint sạch" vs Testing "vitest đỏ" | 08 vs 07 | Không thật sự mâu thuẫn: 08 không chạy test (`08-devops.md:24,447`). Cả hai bỏ sót điểm chính: CI chỉ gate **PR**, còn master nhận push thẳng (R-05). Gate tồn tại nhưng không bắt buộc. |
| Perf trong CI | 05 (PERF-02: không có) vs 07 (TEST-08: "job perf :616") | 05 đúng tại HEAD. 07 nhầm dòng. Upstream đã có perf-smoke và nightly. |
| Mức độ "1.0.0 khi chưa có tag" | OPS-02 High, API-05 Medium (INTENTIONAL) | Cả hai đúng một phần. Việc giữ nhãn là chủ ý, nhưng hậu quả (Helm và scaffold mặc định hỏng) là có thật. Gộp R-01 = High. |
| Hệ số tải JS khi không nén | PERF-01 §4 (5-6x) vs §8 (3,1x) | Dùng 3,1x (có số đo). |
| ARCH-01: lỗi hay thiết kế | 01 xếp Medium nhưng gọi là "trade-off chấp nhận được" | INTENTIONAL DESIGN. Rủi ro là drift, xếp Low. Chỉ cần allowlist import, không tách schema. |

---

## 6. Đánh giá đề xuất (feasibility, cost/benefit, breaking risk)

| Đề xuất | Nguồn | Đánh giá | Phương án nhỏ hơn được khuyến nghị |
|---|---|---|---|
| Tách `go/module/plugin` (và `module/dataset`) trước tag | API-03 phương án 2 | **Over-engineering lúc này.** Phải đổi import ở `plugins/inventory` và `tools/webkit-plugin` trong khi plugin đang tạm dừng (memory "Base first"). Lợi ích chỉ hiện ra nếu plugin quay lại và phải đổi API. | Nhãn `// Experimental:` trong godoc, cộng bảng Stable/Experimental trong `public-api.md`, cộng một câu trong COMPATIBILITY rằng SemVer không áp cho phần Experimental. Chi phí XS, không breaking. |
| `Deps.Plugin *PluginDeps` sub-struct | ARCH-07 | Breaking cho mọi module. Chỉ đáng làm nếu thật sự có nhiều module ngoài, mà hiện chưa có. | Ghi tài liệu field nào có thể nil. Hoãn lại. |
| Schema theo component (`iam.*`, `rbac.*`) | ARCH-01 alternative | Chính 01 đã bác. Đồng ý: chi phí migration, FK và goose rất lớn, lợi ích chưa chứng minh. | Test allowlist import nội bộ core cộng bảng table-ownership (S). |
| Contract test động "mọi route ghi phải tăng audit_events" | CORE-03 | Khả thi nhưng tốn công (fixture cho từng route). Module in-process là code tin cậy. | Analyzer hoặc lint cảnh báo `TxRunner.WithTx` trong handler; contract test làm sau dưới dạng opt-in. |
| apidiff/gorelease + api-extractor | API-02 | Đúng hướng. api-extractor thêm dependency npm (cần PR riêng, quy tắc 8 của audit). | Snapshot `go doc -all` cho 19 gói và snapshot `.d.ts` commit vào repo, rồi `git diff --exit-code` trong CI. Chi phí S, không thêm dependency. Nâng lên apidiff khi có tag. |
| Release workflow đầy đủ + dry-run cosign/SBOM | OPS-02 | Cần thiết nhưng việc publish đang bị chủ dự án hoãn có chủ ý. | Trước mắt: đổi CHANGELOG thành `[1.0.0-rc]`/Unreleased, chart `appVersion` khớp với thực tế, README nói rõ chế độ `--webkit-path` là con đường duy nhất hiện chạy được. Chi phí XS. |
| Lint expand-only cho migration core | OPS-01 | Khả thi: đã có lexer SQL ở `go/internal/migrations/guard.go`, có thể tái dùng cho core với quy tắc "chặn DROP COLUMN/RENAME/ALTER TYPE trong file mới so với merge-base". | Đúng là phương án nhỏ. Upstream đã có diễn tập rolling-upgrade, chỉ còn thiếu phần lint. |
| Template DB theo package, bỏ `-p 1` | TEST-03 | L effort. Lợi ích chỉ là thời gian CI, chưa có số đo CI chậm. | Chỉ thêm guard opt-in `WEBKIT_TEST_ALLOW_DROP=1` và gộp biến env (XS). |
| Middleware gzip/br trong Go | PERF-01 | Có rủi ro BREACH với API đi kèm cookie, và trùng việc với ingress. | Ghi yêu cầu nén ở ingress trong runbook. Tuỳ chọn: precompress asset SPA ở bước build Vite. |
| `create-webkit-app --crud` | DX-01 | Đã có generator ở `webkit-plugin new --crud`. Tái dùng thay vì viết mới. | Một dòng "next step" trong README sinh ra, trỏ tới generator, cộng một `module_test.go` mẫu. |
| Đưa `mcp`, `reports` ra khỏi core | CMP-08 | Không có dữ liệu sử dụng, breaking. | Không làm. Chỉ áp tiêu chí "có ít nhất 2 người dùng thật" trước khi thêm core component mới. |
| Pprof + GOMEMLIMIT | PERF-03 | Rẻ, hợp lý, cổng ops đã tách riêng. | Giữ nguyên đề xuất. |

---

## 7. Technical debt và Intentional design

**Intentional design (có ghi lại, không tính là lỗi):**
- Một schema `core` và một bảng goose (`docs/ARCHITECTURE.md`): ARCH-01.
- Handler viết tay, spec là nguồn chân lý (DECISIONS 2026-12-16): CODE-01 một phần.
- Tạm dừng publish và đóng gói (`docs/RELEASING.md:3`, memory dự án): một phần của OPS-02.
- Break trong `[Unreleased]` được chấp nhận vì chưa có bản phát hành (`docs/DECISIONS.md` ~:454): API-05.
- Hash chain audit tuần tự hoá ghi (DECISIONS 2026-12-11): PERF-06, đã được 05 đánh dấu INTENTIONAL.
- Lộ kiểu `pgx` trong `Deps` (comment outbox cùng tx ở `deps.go`): API-07.
- Plugin tạm dừng từ 2026-12-14 (memory "Base first"): CMP-07, phạm vi TEST-07.
- Redis bắt buộc (`docs/adr/ADR-redis.md`, sửa ngày 2026-12-14).
- Module in-process là code tin cậy, plugin out-of-process thì không (DECISIONS 2026-12-12): làm giảm mức CORE-03.

**Technical debt thật:**
- Getter cấu hình fail-open (R-07).
- Khoá page-token không đúng mô hình keyring mà runbook mô tả (R-04).
- anonymize-copy chưa đầy đủ (R-03).
- Tài liệu lệch code: số gói, ARCHITECTURE "13 component" so với 17 thư mục thực tế (R-08, ARCH-05).
- Nuốt lỗi không log (R-14).
- Test infra không nhất quán (R-12).
- Mã ticket hay mã đợt trong tên file và comment (CODE-05, ARCH-06, DOC-06).

**Ranh giới cần nói rõ:** "intentional" không xoá hậu quả. Ví dụ OPS-02: hoãn publish là chủ ý, nhưng để Helm và scaffold trỏ vào bản chưa tồn tại thì không phải chủ ý được ghi lại ở đâu cả.

---

## 8. Tiêu chí bị 11 báo cáo bỏ sót

1. **Branch protection và push thẳng lên master (R-05).** Không agent nào kiểm. Có 4 commit không phải merge trên first-parent từ `f349a55` đến `origin/master`, gồm `6731ddc feat(auth)…` và `6043815 feat(storage)…`. Bản thân `f349a55` (vitest đỏ) cũng được push thẳng. Điều này mâu thuẫn với nguyên tắc "CI is the gate" của dự án.
2. **Job khoá user không hoạt động (R-06).** Audit trước đã tìm ra, nhưng 11 báo cáo không nhắc. `go/internal/core/iam/service.go:379-395` đánh dấu `MarkInactiveWarned` **trước** khi gửi, lỗi gửi bị `_ =`. Truy vấn khoá `queries/users.sql:153-154` không yêu cầu `inactive_warned_at`, nên người dùng đã quá cutoff khi chính sách vừa bật sẽ bị khoá ngay mà không được cảnh báo. Vẫn còn trên origin.
3. **Độ tin cậy của ngày tháng trong hồ sơ quyết định.** `git show f349a55:docs/DECISIONS.md` có **12 mục ghi ngày sau ngày commit** (2026-12-18 đến 2026-12-23), trong khi commit là 2026-12-17. `x-changelog` có `date: '2026-12-23'` (06 có thấy nhưng không bình luận). Ngày trong DECISIONS không dùng được làm bằng chứng thứ tự thời gian.
4. **Tuổi dự án và bus factor ở mức kỹ thuật.** 70 commit trong 6 ngày tại HEAD (311 commit trên origin), 2 danh tính commit, phần lớn code do agent sinh. 11 có nhắc trong CMP-05, nhưng không báo cáo nào dùng điều này để hiệu chỉnh mức tin cậy cho các khẳng định "đã kiểm".
5. **Độ lệch snapshot.** Chỉ 07 ghi rõ việc thiếu 241 commit. Các báo cáo khác chấm điểm như thể HEAD là hiện trạng.
6. **Accessibility và i18n của UI.** Có `tests/a11y.test.tsx` và axe trong e2e, nhưng không agent nào đánh giá phạm vi WCAG.
7. **Backup và restore thực tế.** Runbook có PITR qua pgBackRest, `docs/drills.md:18` ghi chưa diễn tập với kho đối tượng ngoài cụm. 08 chỉ nói tới rollback.
8. **License compliance của dependency.** CI có `go-licenses`, nhưng không ai đối chiếu kết quả. Chưa có LICENSE gốc thì cũng chưa xác định được tương thích.
9. **Threat model của MCP (bề mặt AI-agent có quyền).** 07 nói mỏng test, 04 không phân tích riêng.

---

## 9. Kết luận chưa thể kiểm chứng trong môi trường này

- Vitest đã xanh trên `origin/master` hay chưa: chỉ suy luận từ commit `7dea26d`, không chạy test.
- Mọi số chạy do agent Phase 1 báo (11/479 vitest, 389 skip/415 pass Go, benchmark, kích thước bundle 151,98 KB): không chạy lại.
- Tác động thực của OPS-03 (`make test` và localhost), PERF-01 (header thực tế), CORE-04 (nghẽn dispatcher), TEST-04 (flake rate).
- CI trên GitHub có đang xanh, branch protection có được bật hay không: không có mạng. R-05 chỉ dựa trên lịch sử git.
- Upstream của R-18 (pin tool CI, dependabot) và các finding DOC chi tiết: chưa kiểm từng dòng.
- Toàn bộ khẳng định so sánh cạnh tranh trong 11 (Django, ABP, PocketBase, Refine): không có dữ liệu để xác minh.
- Rolling-upgrade của upstream có thật sự chạy xanh trong CI hay không: chỉ thấy job được định nghĩa.

---

## 10. Nhận xét về điểm số của từng agent

| Agent | Điểm đề xuất | Nhận xét | Điểm hiệu chỉnh (snapshot) |
|---|---|---|---|
| 01 Architecture | 7.5 | Hợp lý. ARCH-01/02 bị xếp hơi cao nhưng điểm không bị kéo xuống vì chúng. | 7.5 |
| 02 Core | 7.5 | Hợp lý. CORE-01 đã sửa upstream, còn CORE-02 thì chưa. | 7.5 |
| 03 Code quality | 7.0 | Hơi thấp nếu chỉ dựa trên metric kích thước. Không có lỗi nào được quy cho kích thước file. | 7.0–7.5 |
| 04 Security | 8.0 | **Hơi cao** cho snapshot: SEC-01/02/03 đều CONFIRMED, cộng R-06 bị bỏ sót. Nền bảo mật (CSRF, `__Host-`, guard fail-closed, Argon2, TLS bắt buộc ở production) là thật. | 7.0–7.5 (upstream có thể ~7.5 vì SEC-02 đã sửa) |
| 05 Performance | 7.0 | Hợp lý. Có đo thật, có ghi nhiễu. Tự mâu thuẫn 5-6x/3,1x. | 7.0 |
| 06 API design | 7.0 | Hợp lý. | 7.0 |
| 07 Testing | 7.0 | Hơi thấp vì trừ điểm cho TEST-01, một lỗi tạm thời đã được sửa ở merge kế tiếp. Nhưng lại bỏ qua vấn đề thật là push thẳng. | 7.0 (giữ, chuyển phần trừ sang R-05) |
| 08 DevOps | 6.0 | Hợp lý đến hơi cao: R-01 làm hỏng luồng cài đặt mặc định, và không kiểm branch protection. Upstream tốt hơn (rolling-upgrade, perf). | 5.5–6.0 (upstream ~6.5) |
| 09 Documentation | 6 (nội bộ) / 3-4 (OSS) | Hợp lý. Việc tách hai đối tượng đọc là cách chấm đúng. DOC-04 không nên nằm trong danh sách. | 6 / 3.5 |
| 10 DX | 6.5 | Hợp lý. | 6.0–6.5 |
| 11 Comparison | 6.0 | Dựa phần lớn vào giả thuyết, không thể kiểm. Nên được đánh dấu Confidence thấp trong tổng hợp. | 6.0 (Confidence Low) |

**Kết luận của Reality Checker:** không có Critical. Có đúng **một High sau xác minh (R-01: trạng thái phát hành không nhất quán, làm hỏng luồng cài đặt và scaffold mặc định)**. Các High khác hoặc là release gate chưa tới hạn (API-02), hoặc là nợ tài liệu (DOC-01/02), hoặc đã được sửa hay sửa một phần trên upstream (OPS-01, TEST-01). Trạng thái hợp lý cho snapshot là **ALPHA/BETA cho dùng nội bộ, NOT READY cho phát hành 1.0 công khai**. Mọi kết luận tổng hợp phải ghi rõ chúng áp cho `f349a55`, và upstream đã đi trước 241 commit.
