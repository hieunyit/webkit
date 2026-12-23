# 12 — Reality Check (Phase 2, lần chạy 2)

Snapshot được kiểm: `2a0e09e` (`origin/master` = local HEAD, 2026-12-23). Working tree sạch, trừ các mục untracked `docs/audit/`, `.claude/`, `docs/plans/v2.md`.
Phạm vi: xác minh lại các finding High và các Medium quan trọng trong 00–11 dựa trên mã nguồn hiện tại. So sánh với audit trước (snapshot `f349a55`, `docs/audit/archive/2026-12-23-f349a55/`) chỉ dùng để báo phần thay đổi. Mọi verdict dựa trên source tại `2a0e09e`.

## 1. Phương pháp

- Chỉ dùng lệnh đọc (`sed`, `grep`, `git log`, `git rev-parse`). Không build, không chạy test, không gọi mạng, không dùng DB, không gọi GitHub API.
- Với mỗi finding: mở đúng `path:line` mà agent dẫn, đọc thêm vùng mã xung quanh, rồi tra `docs/DECISIONS.md`, `docs/adr/`, `docs/architecture/` xem đó có phải thiết kế có chủ đích không.
- Verdict:
  - **CONFIRMED**: mã hoặc git chứng minh trực tiếp.
  - **LIKELY**: mã khớp với claim nhưng claim về runtime chưa tái hiện.
  - **UNVERIFIED**: không kiểm được bằng công cụ được phép.
  - **FALSE POSITIVE**: claim sai so với mã.
  - **INTENTIONAL DESIGN**: hành vi có thật nhưng đã được quyết định và ghi lại.
- Severity cuối có thể khác severity của agent. Mọi chỗ khác đều có ghi lý do.

## 2. Bảng verdict

| ID agent | Claim | Verdict | Severity cuối | Bằng chứng (path:line) | Ghi chú |
|---|---|---|---|---|---|
| SEC-01 | `anonymize-copy` để lại credential/MFA/token/email/PII của module | CONFIRMED | **High** (agent: High) | `go/internal/core/privacy/privacy.go:193-231` chỉ có `AnonymizeAllUsers`, scrub `audit_pii`, `DeleteAllSessions`, `ClearAllLoginEventPII`, `DestroyAllPrivacyKeys`. `queries/privacy.sql:114-125` (`DeleteUserAuthSecrets`: credentials, mfa_factors, recovery_codes, password_resets, invitations, email_changes, known_devices, revoke api_tokens) chỉ chạy ở `:anonymize` từng user. `README.md:21` giới thiệu lệnh này là cách làm bản sao "cho DB non-prod". | DECISIONS B2.3 (`docs/DECISIONS.md:620`) chỉ quyết định tính giao dịch của lệnh, không quyết định phạm vi bảng, nên đây không phải thiết kế có chủ đích. Audit trước xếp Medium (R-03). Nâng lên High vì PRIV-06 hứa "luôn có", bản copy còn hash Argon2, ciphertext TOTP và `identities.email_at_link`, và hook ẩn danh của module/plugin không được gọi. Không xếp Critical vì đây là công cụ vận hành cho bản copy non-prod, không mở bề mặt tấn công production. |
| API-01 | Không có gate tương thích chữ ký Go/TS | CONFIRMED | **Medium** (High khi tag) (agent: High) | grep `apidiff\|gorelease\|api-extractor` trên `.github`, `Makefile`, `web/package.json`, `web/packages/*/package.json` không ra kết quả. `go/internal/apisurface/apisurface_test.go:77,100` chỉ allow-list thư mục gói. CI chỉ có `api-breaking` (OpenAPI) và `core-api-compat` (`.github/workflows/ci.yml:117,137`). | Repo vẫn private, chưa có tag, npm chưa publish (`git tag` rỗng). Chính 06 viết "không cần đổi gì nếu repo vẫn private" (`06-api-design.md:119`). Đây là việc bắt buộc trước tag đầu tiên, nhưng hôm nay chưa gây hậu quả. |
| TEST-01 | master không có branch protection; push thẳng | CONFIRMED (phần git) / UNVERIFIED (phần protection) | **High** (process) | `git log --first-parent --no-merges --since=2026-12-14 origin/master` cho 32/111 commit first-parent. Các commit vào thẳng gần nhất: `c4076cc`, `6731ddc`, `6043815` (2026-12-21, human-tx authorization và storage sealing, đều là vùng bảo mật). Từ 2026-12-22 không có commit nào vào thẳng (0). | Kết quả `gh api .../protection` = 404 trong 07 không kiểm lại được (không dùng mạng). Gộp với SEC-05 (cùng gốc). Memory dự án ghi "verified = PR green", tức quy trình mong muốn là đi qua PR. |
| SEC-05 | Thay đổi nhạy cảm vào thẳng master | CONFIRMED, trùng TEST-01 | gộp vào N-02 | cùng bằng chứng | 04 ghi Medium, 07 ghi High. Lấy High cho bản gộp vì có commit migration `SECURITY DEFINER` vào thẳng. |
| DOC-01 | `spec.txt` nói không dùng Redis, mâu thuẫn ADR/code | CONFIRMED | **Medium** (agent: High) | `docs/spec.txt:75` ("Không dùng Redis") so với `docs/spec.md:76` ("Redis 7+ (bắt buộc…)"), `docs/DECISIONS.md:565-566` (Redis bắt buộc từ 2026-12-14), `docs/runbook.md:50`. `docs/ARCHITECTURE.md:3` trỏ tới `spec.txt`. | `spec.txt:89` cho phép thay công nghệ "khi có ADR", và `docs/adr/ADR-redis.md` có tồn tại. Vì vậy đây là bản spec cũ bị bỏ lại (cả hai file sửa lần cuối cùng commit `f4c8343`), không phải mâu thuẫn quy trình. README, runbook và spec.md đều đúng. Hạ xuống Medium vì chỉ gây nhầm cho người/agent đọc `ARCHITECTURE.md`, không ảnh hưởng runtime. |
| DOC-03 | Không có config reference tập trung | CONFIRMED | **Medium** (High khi phát hành OSS) (agent: High) | Không có `docs/config*.md`. `webkit.yaml` ở gốc có 47 dòng, 2 dòng comment. `go/platform/config/config.go` có khoảng 113 literal key dạng dotted. | Kết hợp với CORE-01 thì nặng hơn: key gõ sai chạy im lặng mà không có tài liệu để đối chiếu. Gộp với DOC-07 và DX-04 thành N-05. |
| CORE-01 | Getter config nuốt lỗi parse; key lạ ở core không bị phát hiện | CONFIRMED | **Medium** | `go/platform/config/config.go:756-782` (`Bool`, `Int`, `Duration` trả `def` khi parse lỗi), `:485` (`Validate` dùng `c.Duration("server.shutdown_delay", 0)`). Chỉ `plugins.integrations` và module section là strict (`:155-159`, `:828-853`). | Audit trước đã có (R-07). Chưa sửa. |
| CORE-02 | Handler job/subscriber không timeout; dispatcher event 1 goroutine, reclaim chạy trong cùng vòng | CONFIRMED (mã) / LIKELY (tác động) | **Medium** | `go/internal/core/jobs/jobs.go:568-600` (heartbeat gia hạn lease vô hạn, không `WithTimeout`), `:645-650` (reclaim gọi bên trong `DispatchEventsOnce`), `:689` (`safeHandle(ctx, …)` không timeout), `:1119` (một `loop("event dispatch")`). | Không có DECISIONS/ADR nào nói về handler timeout. Có nhiều replica thì nhẹ hơn. Audit trước: R-16 (Low). Nâng lên Medium vì reclaim nằm trong chính vòng có thể bị kẹt. |
| CORE-03 | Maintenance chặn `/auth/login` khi chưa có actor | CONFIRMED (đọc mã; chưa chạy) | **Medium** | `go/internal/platform/middleware/middleware.go:532-540` (chỉ miễn safe method, dataset query, actor `Super`). `go/webkit/serve.go:68-76`: Maintenance gắn qua `a.Middleware` (áp cho mọi route `/api/v1`, chỉ root mount mới thoát, `serve.go:90`). Không có lệnh CLI tắt maintenance. | `docs/runbook.md:119,129` khuyên bật `core.maintenance` khi có sự cố. Lúc đó super admin hết phiên không đăng nhập lại được và phải sửa DB. 02 ghi Likely. Tôi nâng lên Confirmed vì đường mã đã rõ. |
| SEC-02 | Va chạm prefix env giữa plugin `a` và `a_b` | CONFIRMED | **Medium** | `go/module/plugin.go:232` (id cho phép `_`), `:430-435` (chỉ kiểm `HasPrefix`). `go/internal/platform/pluginiso/secrets.go:33` chỉ loại `PasswordEnv/URLEnv` của chính plugin. `names.go:37,40`. | Cần super admin duyệt capability secrets, và hiện chỉ có một plugin thật. Vẫn là lỗi cô lập của framework. |
| SEC-03 | Runbook xoay khoá sai: PAGE_TOKEN không phải keyring; gỡ TOTP cũ làm mất recovery code | CONFIRMED (sai lệch giữa runbook và mã) | **Medium** | `docs/runbook.md:106` (bước 6 coi PAGE_TOKEN như keyring) so với `go/platform/pagination/offset.go:29-33` và `go/webkit/storage.go:52-60` (dùng chuỗi thô). `go/internal/core/auth/mfa.go:163-186` (MAC recovery theo phiên bản keyring). | Việc mất recovery code khi gỡ khoá là **INTENTIONAL DESIGN** (`docs/DECISIONS.md:677`: "Bỏ một phiên bản khỏi keyring làm mất mã… chỉ bỏ sau khi người dùng đã tạo lại mã"). Lỗi thật là runbook bước 4–5 không nhắc điều này. |
| SEC-04 | PAGE_TOKEN không kiểm độ mạnh và ký cả link tải công khai | CONFIRMED | **Medium** | `go/platform/config/config.go:529-531` (chỉ kiểm rỗng), `go/webkit/storage.go:52-60` (HMAC từ PAGE_TOKEN cho download). | Audit trước: R-04. Chưa sửa. Gộp với SEC-03 thành N-09. |
| ARCH-01 | Không cưỡng chế biên core↔core và quyền sở hữu bảng | CONFIRMED (hiện trạng) | **Low–Medium** (agent: Medium) | `.golangci.yml` không có `depguard`/`importas`. `go/platform/batch/batch.go:56` (gói public) import `internal/core/audit`. Không có tài liệu table-ownership trong `docs/architecture/`. | Modular monolith dùng chung schema là lựa chọn hợp lệ. Đây là rủi ro trôi dần, không phải lỗi. Đã đối chiếu: không có ADR nào cấm việc dùng chung schema. |
| ARCH-02 | Hợp đồng audit outcome/denied dùng type assertion vô danh, thiếu thì bỏ qua im lặng | CONFIRMED (mẫu mã) | **Low** (agent: Medium) | `go/webkit/serve.go:82-86`. Chỉ `go/internal/core/audit/audit.go:903,927` cài `RecordOutcome/RecordDenied`. `go/testkit` không cài, nên trong test mọi outcome-audit bị bỏ qua. | Wiring production dùng `*audit.Service` trực tiếp. Không tìm thấy đường production nào làm mất audit. Rủi ro chỉ xuất hiện khi có người bọc `Deps.Audit`. |
| CODE-01 | Lỗi gửi mail mời/reset bị nuốt, không log | CONFIRMED | **Medium** | `go/internal/core/iam/users.go:492` (`_ = s.auth().SendLink(...)`). | DECISIONS chỉ cho phép best effort với notifyutil có log (`docs/DECISIONS.md:12`). Mail không thuộc diện đó. |
| CODE-02 | Audit sau export dữ liệu cá nhân, sau thêm MFA factor bị nuốt | CONFIRMED | **Medium** | `go/internal/core/privacy/privacy.go:723-731` (audit lỗi vẫn stream bundle ở `:733-736`), `go/internal/core/me/me.go:619-622`, `go/internal/core/auth/handlers.go:273`. | Không có quyết định "audit export là best-effort" trong DECISIONS. Logout audit (`handlers.go:273`) ít nghiêm trọng hơn. |
| OPS-01 / DX-01 / API-06 | Mặc định 1.0.0 nhưng không có tag | CONFIRMED | **Medium** (High khi có người dùng ngoài) | `git tag` rỗng. `CHANGELOG.md:254` ghi `## [1.0.0] - 2026-12-12`. `tools/create-webkit-app/index.mjs:24` (`v1.0.0`), `:120` (`^1.0.0`). `deploy/helm/webkit/Chart.yaml:5-6`. `web/packages/*/package.json:3`. | Audit trước: R-01 (High). Chưa sửa. Hạ xuống Medium vì memory dự án ghi rõ việc publish đang tạm dừng có chủ ý, nhưng nhãn "đã phát hành" vẫn sai sự thật. |
| OPS-08 | Expand-only không được CI kiểm | CONFIRMED | **Medium** | `go/internal/migrations/guard.go:23-38,426-442` chỉ kiểm cross-schema và denylist bảo mật. `docs/runbook.md:15,38` hứa "chỉ migration mở rộng trong bản minor". | Audit trước: R-10. Chưa sửa. |
| TEST-02 | DROP SCHEMA không guard, hai biến env, Makefile thiếu | CONFIRMED | **Medium** | 6 chỗ `DROP SCHEMA IF EXISTS core CASCADE` trong `*_test.go`. `WEBKIT_TEST_DB_URL` chỉ có ở `auth/flow_test.go`, `me/me_test.go`, `sso/sso_test.go`. `Makefile:2` chỉ forward `WEBKIT_TEST_DB`, `WEBKIT_TEST_REDIS`. `Makefile:6` không có `-p 1`. | Audit trước: R-12 (Low). Nâng lên Medium vì `make test` âm thầm skip auth/sso/me, đúng ba vùng nhạy cảm nhất. |
| DX-03 | Sau `webkit-plugin new` thì `go build` lỗi, cần `go mod tidy` | LIKELY | **Low–Medium** (agent: Medium) | `tools/webkit-plugin/bin/webkit-plugin.mjs:166` (dòng `next:` không nhắc `go mod tidy`). `tools/webkit-plugin/lib/doctor.mjs` không kiểm `go.mod`. | Không tái chạy được `new` và `go build` vì brief cấm build. Mã khớp với claim. |
| PERF-03 | Không nén response | CONFIRMED | **Low** (agent: Medium) | Không có `gzip`/`compress` trong `go/internal/platform/middleware`, `go/webkit`. Helm values và runbook không ghi yêu cầu nén ở ingress. | Ingress thường lo phần nén. Thiếu chính là tài liệu. Audit trước: R-17. |
| PERF-04 | Không pprof, không GOMEMLIMIT | CONFIRMED | **Low** (agent: Medium) | grep `net/http/pprof\|GOMEMLIMIT\|automemlimit` trên `go/`, `deploy/` không ra kết quả. | Không bật pprof mặc định là lựa chọn an toàn hợp lý. Đề xuất chỉ nên là cổng ops tuỳ chọn. |
| ARCH-05 | human_tx không có đường "machine" | INTENTIONAL DESIGN (machine path) / LIKELY (rủi ro hai bản logic quyền Go/SQL) | **Low** (agent: Medium) | `docs/architecture/human-transaction-authorization.md:7-9` ghi rõ: "Bearer-token requests, background jobs, and machine calls cannot satisfy the contract". Không có tài liệu nào hứa `machine_tx` (grep `machine_tx\|machine transaction` trong `docs/` không ra kết quả ngoài audit). | Không thể coi việc thiếu một tính năng chưa từng được hứa là lỗi. Phần còn lại là việc nên làm: test đối chiếu Go và SQL. |
| SEC-06 | `deploy_env=staging` bỏ guard production | INTENTIONAL DESIGN (một phần) | Low | `go/platform/config/config.go:589-606` (`ParseDeployEnv`, giá trị lạ thì fail-closed) | staging được định nghĩa là non-prod. Rủi ro chỉ còn ở cách đặt tên. |
| PERF-01 | Bundle còn 5,31 KB headroom (146,69/152 KB) | CONFIRMED theo số đo mới của 05 (không tái đo) | Low | 05 §2, §4 (đã cập nhật 14:40, build mới trên HEAD) | Bản nháp đầu của 05 ghi 151,56 KB từ dist cũ và đã được 05 tự sửa. Lần cập nhật này đã hạ severity. |
| TEST-03 | 44% test Go skip khi không có hạ tầng | UNVERIFIED | Medium | — | Không chạy được test. |

## 3. Mâu thuẫn giữa các agent và phần gộp

**Số core component.** 00 ghi 17, 09 ghi 18, 01/02 ghi 19, `docs/ARCHITECTURE.md:48` ghi 13.
- **Đúng theo mã là 19 module core được đăng ký**: `go/webkit/defaults.go:131-134`, gồm 17 gói `go/internal/core/*` cộng `c.plugins` và `coreExports`.
- Con số 17 của 00 là số thư mục, không sai nếu hiểu theo nghĩa đó.
- Con số 13 trong tài liệu kiến trúc đã lỗi thời (ARCH-04/DOC-02 CONFIRMED).

**Số gói public.**
- Mã: `apisurface_test.go:17-36` allow-list **20** mục.
- `docs/guides/public-api.md:7` ghi 18. `README.md:41` và `docs/COMPATIBILITY.md:88` ghi 16.
- Gộp API-02, DOC-02, ARCH-04 thành **N-13**. Vì COMPATIBILITY định nghĩa breaking change "trong 16 gói", 4 gói bị bỏ ngoài lời hứa SemVer.

**Điểm Security 8/10 và lỗ hổng quy trình.** 04 tự chấm 8/10 trong khi có SEC-01 (High, CONFIRMED), SEC-05/TEST-01 (process, CONFIRMED) và R-06 mà 04 bỏ sót. Đề xuất **7.0–7.5**. Nền tảng bảo mật kỹ thuật vẫn là thật (fail-closed deploy_env, keyring TOTP, HMAC recovery code, guard migration).

**TEST-01 và SEC-05.** Cùng một gốc. Severity khác nhau (High/Medium), lấy High.

**DOC-03, DOC-07 (phần config reference), CORE-01, CORE-05, CORE-06, DX-04.** Đều thuộc chủ đề "cấu hình không được mô tả và không được kiểm chặt". Gộp thành **N-05**.

**OPS-01, DX-01, DX-02, API-06, OPS-02, OPS-13.** Đều là chuyện trạng thái phát hành chưa trung thực. Gộp thành **N-03**.

**API-07 và DX-05** (module-authoring.md dạng nhật ký): trùng nhau. Gộp vào N-17.

**CODE-01, CODE-02, CODE-03 và `audit.go:756` (`_ = s.Events.Publish`).** Cùng một mẫu nuốt lỗi. Gộp thành **N-10**.

**Thiếu sót chung của cả 12 báo cáo: R-06** (job khoá user không hoạt động). Không báo cáo nào nhắc, lần này cũng vậy (grep `inactive` trên 00–11 không ra kết quả). Lỗi vẫn còn tại `2a0e09e`:
- `go/internal/core/iam/service.go:384` gọi `MarkInactiveWarned` **trước** khi gửi, và lỗi gửi bị `_ =` (`:386`).
- `queries/users.sql:154` (`ListInactiveLockCandidates`) không yêu cầu `inactive_warned_at`.
- `service.go:362-367`: mặc định `days = 90` khi không đọc được setting.

Hậu quả: khi job chạy lần đầu, người dùng đã quá hạn bị khoá mà không hề được cảnh báo.

## 4. Danh sách vấn đề canonical (xếp hạng)

| N-ID | Vấn đề | Severity cuối | Priority | Map ID agent | Trạng thái so với audit trước |
|---|---|---|---|---|---|
| **N-01** | `anonymize-copy` không xoá credential/MFA/recovery/token/identities, không gọi hook ẩn danh của module/plugin | **High** | P0 trước khi ai dùng lệnh | SEC-01 | R-03, còn nguyên (nâng severity) |
| **N-02** | master nhận commit thẳng, không có cổng PR/CI bắt buộc | **High** (process) | P0, XS | TEST-01, SEC-05 | R-05, còn (không có commit thẳng mới sau 12-21) |
| N-03 | Trạng thái phát hành không trung thực: CHANGELOG 1.0.0, mặc định `v1.0.0`/`^1.0.0`, không có tag. Scaffold mặc định không resolve được | Medium (High khi có người dùng ngoài) | P0 trước người dùng thứ hai | OPS-01, OPS-02, OPS-13, DX-01, DX-02, API-06 | R-01, còn |
| N-04 | Không có gate tương thích chữ ký Go/TS | Medium (High khi tag) | P0 trước tag | API-01, API-05 | R-02, còn |
| N-05 | Config: getter im lặng dùng default, key lạ không báo, không có config reference, key chết | Medium | P1 | CORE-01, CORE-05, CORE-06, DOC-03, DOC-07, DX-04 | R-07 + R-09, còn |
| N-06 | Job khoá user không hoạt động: khoá mà không cảnh báo, đánh dấu đã cảnh báo trước khi gửi | Medium | P1 | (không agent nào báo) | R-06, còn và bị bỏ sót lần 2 |
| N-07 | Maintenance mode khoá đăng nhập của super admin chưa có phiên; không có CLI để tắt | Medium | P1, S | CORE-03 | mới |
| N-08 | Handler job/event không timeout; một dispatcher; reclaim nằm trong vòng có thể kẹt | Medium | P2 | CORE-02 | R-16, còn (nâng severity) |
| N-09 | PAGE_TOKEN: không độ dài tối thiểu, dùng cho download link, runbook rotation sai (và không nhắc việc recovery code bị mất, vốn là thiết kế có chủ đích) | Medium | P1, S | SEC-03, SEC-04 | R-04, còn |
| N-10 | Nuốt lỗi sau thao tác nhạy cảm: mail mời, audit export/MFA, `Events.Publish`, `json.Unmarshal` | Medium | P1 | CODE-01, CODE-02, CODE-03 | R-14, còn |
| N-11 | Va chạm prefix env giữa các plugin (`a` và `a_b`) | Medium | P1, S | SEC-02 | **mới** (audit trước ghi SEC-02 đã sửa upstream là một vấn đề khác, deploy_env) |
| N-12 | Expand-only không được lint | Medium | P1 | OPS-08 | R-10, còn |
| N-13 | Tài liệu lệch mã: spec.txt cũ, số component (13/19), số gói public (16/18/20) | Medium | P1, XS | DOC-01, DOC-02, ARCH-04, API-02 | R-08 (một phần), còn |
| N-14 | Cách ly DB test: DROP không guard, hai biến env, `make test` skip auth/sso/me | Medium | P2, S | TEST-02, TEST-07 | R-12, còn (nâng severity) |
| N-15 | Thiếu LICENSE/SECURITY/CONTRIBUTING, upgrade guide | Medium (High nếu OSS) | P1 khi publish | DOC-04, DX-06 | R-09, còn |
| N-16 | Supply chain CI: dependabot chỉ phủ docker và github-actions; kubeconform không pin | Low–Medium | P2 | OPS-03, OPS-04, SEC-12 | R-18, còn |
| N-17 | Onboarding: module-authoring dạng nhật ký; thiếu `go mod tidy` sau `new` | Low–Medium | P2 | DX-03, DX-05, API-07, DX-08 | R-13, thay đổi (đã có `webkit-plugin new --crud`, `tools/webkit-plugin/lib/crud-template.mjs`) |
| N-18 | Biên core↔core và quyền sở hữu bảng không được cưỡng chế; `platform/batch` import core | Low–Medium | P3 | ARCH-01, ARCH-02 | R-15, còn |
| N-19 | Không nén, không pprof/GOMEMLIMIT, chưa ghi yêu cầu nén ở ingress | Low | P2 | PERF-03, PERF-04 | R-17, còn |
| N-20 | Gate bundle: ngưỡng 200 KB trong ci.yml gần như vô hiệu, budget khai ở hai nơi; headroom 5,31 KB (~3,5%) | Low | P2 | PERF-01, PERF-02, OPS-07 | mới |
| N-21 | File/hàm lớn (`iam/users.go` 1601 dòng, `rbac/handlers.go` 1122, `createApp.tsx` 951); tên test theo mã đợt | Low | P3 | CODE-04, CODE-05, TEST-05 | R-19, còn |
| N-22 | human_tx: logic quyền nằm ở cả Go và SQL. Thiếu machine path là **có chủ đích** | Low | P2 | ARCH-05 | mới |

## 5. Delta so với audit trước (`f349a55`, 241 commit cũ hơn)

| R | Nội dung | Trạng thái trên `2a0e09e` | Bằng chứng |
|---|---|---|---|
| R-01 | Phát hành 1.0.0 giả, mặc định hỏng | **Còn** | `git tag` rỗng; `CHANGELOG.md:254`; `tools/create-webkit-app/index.mjs:24,120`; `Chart.yaml:5-6` |
| R-02 | Không có gate chữ ký Go/npm | **Còn** | grep apidiff/api-extractor rỗng |
| R-03 | anonymize-copy thiếu | **Còn** (nâng lên High) | `privacy.go:193-231` |
| R-04 | Khoá page-token và runbook | **Còn** | `config.go:529-531`; `runbook.md:106`; `storage.go:52-60` |
| R-05 | Push thẳng master | **Còn**, không tăng thêm | 32 commit thẳng từ 12-14, gần nhất 12-21; 0 từ 12-22 |
| R-06 | Job khoá user không hoạt động | **Còn**, và cả 12 báo cáo lại bỏ sót | `iam/service.go:384-386`; `users.sql:154` |
| R-07 | Getter config im lặng | **Còn** | `config.go:756-782` |
| R-08 | Số gói public / SemVer | **Còn** (đã có 20 gói trong code; tài liệu vẫn 16/18) | `apisurface_test.go:17-36`; `README.md:41`; `COMPATIBILITY.md:88` |
| R-09 | LICENSE/SECURITY/CONTRIBUTING/config ref/upgrade | **Còn** | `ls LICENSE* SECURITY* CONTRIBUTING*` không có |
| R-10 | Expand-only chưa lint | **Còn** | `guard.go` |
| R-11 | deploy_env nhiều cách hiểu | **Đã sửa** (giữ nguyên) | `config.go:589-606` |
| R-12 | Test infra | **Còn** | `Makefile:2,6`; 3 package dùng `_DB_URL` |
| R-13 | Onboarding | **Thay đổi một phần** (có `new --crud`; guide vẫn dạng nhật ký) | `tools/webkit-plugin/lib/crud-template.mjs` |
| R-14 | Nuốt lỗi | **Còn** | `iam/users.go:492`; `audit/audit.go:756`; 32 chỗ `_ = json.Unmarshal` trong `go/internal` |
| R-15 | Type assertion / batch import core | **Còn** | `serve.go:82`; `platform/batch/batch.go:56` |
| R-16 | Dispatcher không timeout | **Còn** | `jobs.go:645-690,1119` |
| R-17 | Không nén | **Còn** | grep rỗng |
| R-18 | Supply chain CI | **Còn** | `.github/dependabot.yml` chỉ có `docker`, `github-actions`; `ci.yml:96` kubeconform không tag |
| R-19 | Kích thước file | **Còn** | `wc -l` như ở N-21 |
| R-20 | Perf gate CI | **Đã sửa** (theo 05; không kiểm lại workflow chi tiết) | 05 §1 |
| R-21 | Vitest đỏ | **Chưa kiểm lại** | không chạy test |

Tóm tắt: trong 21 mục, 2 đã sửa (R-11, R-20), 1 thay đổi một phần (R-13), 1 chưa kiểm lại (R-21), 17 còn nguyên. 241 commit mới chủ yếu là tính năng mới (human_tx, storage sealing, MCP, reports, CRUD scaffold) và review hardening (HMAC recovery code). Hầu như chưa có commit nào nhắm vào roadmap QW/ST của audit trước.

## 6. Đánh giá các đề xuất lớn

- **01 (kiến trúc):** không đề xuất tách dịch vụ ("**Không** khuyến nghị microservices", `01-architecture.md:185`). ARCH-06 đề xuất xây plugin thứ hai làm phép thử hợp đồng (Effort L). Lợi ích này hợp lý nhưng chưa được chứng minh. Cũng mâu thuẫn với quyết định "plugins on hold since 2026-12-14" trong memory. **Không nên làm bây giờ.** Chỉ làm sau tag, khi có nhu cầu thật.
- **01 ARCH-05:** "tách xác thực thành dịch vụ ngoài process" được chính agent gạt đi. Đồng ý.
- **02:** chỉ có đề xuất mức S–M (timeout handler, miễn `/auth/` khỏi maintenance, config strict). Chi phí thấp, lợi ích rõ. Nên làm.
- **11 CMP-04 (Effort L, thu hẹp phạm vi):** chưa có bằng chứng định lượng về chi phí bảo trì. Đây là quyết định sản phẩm, không phải finding kỹ thuật. Ghi nhận, không xếp hạng.
- **06 API-01:** đề xuất `apidiff` + `api-extractor`. Phương án nhẹ hơn (`go doc -all` + `.d.ts` snapshot, ~1 ngày) cho đủ lợi ích trước tag đầu. Nên chọn phương án nhẹ.

## 7. Release blocker

- **Không có finding Critical nào được xác nhận.**
- High đã xác nhận: **N-01** (SEC-01) và **N-02** (TEST-01/SEC-05).
- Nếu "release" nghĩa là gắn tag v1.0.0 và publish thì nên chặn tag tới khi xong: N-01, N-02, N-03 (tag và mặc định trung thực), N-04 (gate chữ ký), N-13 (một nguồn danh sách gói public). Đây là điều kiện để tag, không phải lỗi production đang chạy.
- Với triển khai nội bộ hiện tại, không có blocker kỹ thuật. Chỉ cần: không dùng `anonymize-copy` cho tới khi N-01 được sửa, và không bật `core.maintenance` mà không có phiên super admin còn sống (N-07).

## 8. Chưa xác minh được

- Cấu hình branch protection trên GitHub (07 báo 404; không gọi lại được API). Kết quả `gh run list` (3 failure, 6 cancelled).
- Hành vi runtime của CORE-02 (head-of-line) và CORE-03 (503 ở login): chỉ đọc mã.
- DX-03 (`go build` lỗi sau `new`): không tái chạy.
- Số đo hiệu năng: 05 được cập nhật lúc 14:40. Pass 2 của 05 đã chạy 2 benchmark Go và build web trên `2a0e09e` (initial JS 146,69 KB gzip). Tôi không tái đo. Mọi số khác vẫn lấy từ `docs/PERF.md`. Điểm của 05 đổi từ 7,5 thành 7,7, và tôi chấp nhận.
- TEST-03 (tỷ lệ skip 44%), TEST-09 (coverage Go), R-21 (Vitest).
- SEC-07..SEC-10, OPS-09..OPS-15, DOC-05..DOC-13, CMP-*: không kiểm lại từng mục. Giữ nguyên severity của agent (đều ≤ Medium).
- Ngày trong `DECISIONS.md` không dùng được làm bằng chứng thứ tự thời gian (lưu ý từ audit trước, chưa kiểm lại).
