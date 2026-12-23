# 04 — Security Engineering Review (thiết kế phòng thủ)

Agent: 04-sec (Security Architect) · Ngày: 2026-12-23 · Commit: `f349a55` · Chỉ đọc mã, không chạy công cụ quét, không gửi request tới hệ thống đang chạy.

## 1. Phạm vi & phương pháp

**Đã đọc:**
- **Auth:** `go/internal/core/auth/{middleware,session,password,totp,mfa,throttle,tokens,principalcache,component}.go`.
- **SSO:** `go/internal/core/sso/{sso,oidc,config,admin}.go`.
- **Phân quyền:** `go/internal/core/rbac/service.go` (`check`), `iam/escalation.go`.
- **Module lõi khác:** `mcp/mcp.go`, `reports/handlers.go`, `reporting/reporting.go`, `storage/{component,service}.go`, `privacy/privacy.go` + `queries`, `notify/notify.go`, `system/system.go`.
- **Nền tảng (`go/platform`, `go/internal/platform`):** `config/config.go`, `pagination/offset.go`, `upload/upload.go`, `keys/keyring.go`, `log/log.go`, `middleware/middleware.go`.
- **Kernel `go/webkit`:** `{serve,storage,cli,app,build}.go`.
- **Triển khai và CI:** `deploy/helm/webkit/{values.yaml,templates/deployment.yaml}`, `deploy/Dockerfile`, `.github/{workflows/*.yml,dependabot.yml,CODEOWNERS}`, `osv-scanner.toml`, `go.mod`.
- **Tài liệu:** `docs/SECURITY-REVIEW.md`, `docs/review-ext/PLUGIN-SECURITY-REVIEW.md` (phần trạng thái), `docs/COMPLIANCE.md` (phần đầu), `docs/runbook.md` (mục xoay khoá), `docs/DECISIONS.md` (grep theo chủ đề).

**Lệnh đã chạy:** chỉ `cat/sed/grep/find/ls` (read-only).

**Giới hạn:**
- Không chạy test, gosec hay govulncheck: kết luận về runtime đều là **đọc code**.
- Không xác minh được cấu hình branch protection trên GitHub.
- Plugin đang tạm dừng (từ 2026-12-14). Phần cô lập plugin chỉ được đối chiếu với báo cáo cũ, không đánh giá lại sâu.

## 2. Tóm tắt

- **Nền tảng xác thực rất chắc.** Cookie `__Host-` Secure/HttpOnly/Lax. CSRF bằng HMAC gắn với phiên, có kiểm Origin. Mật khẩu dùng Argon2id kèm dummy hash để chống dò tài khoản qua thời gian phản hồi. TOTP chống replay. Throttle MFA theo user. Throttle khi lỗi thì chặn (fail-closed). OIDC đủ PKCE, nonce, `iss` (RFC 9207), `azp` và allowlist thuật toán.
- **Phân quyền được thiết kế tốt.** Quyền của API token được giao với quyền của chủ token ngay trong `rbac.check`. Token không bao giờ có phiên elevated. Route thiếu `Require/Public` làm `Build` thất bại.
- **Prior reviews đã bao phủ rộng.** Các bản sửa High/Medium của `SECURITY-REVIEW.md` mà tôi lấy mẫu đều **có mặt trong code**: H1, H2, H3, M1, M2.
- **[SEC-01] `anonymize-copy` không ẩn danh đủ.** Bản sao staging vẫn giữ credential/MFA/token hash và toàn bộ dữ liệu cá nhân trong bảng của module, dù spec PRIV-06 dùng chính lệnh này làm điều kiện để đưa dữ liệu thật ra ngoài production.
- **[SEC-02] Secure defaults phụ thuộc chuỗi `app.deploy_env`.** Giá trị này không được kiểm theo danh sách cho phép, và có ít nhất 5 cách hiểu "production" khác nhau trong code. Đặt `staging`/`prod`/`prd` sẽ lặng lẽ tắt: bắt buộc TLS cho DB/Redis, bắt buộc khoá page token, log allowlist.
- **[SEC-03] `WEBKIT_KEYS_PAGE_TOKEN` là ngoại lệ trong mô hình keyring.** Không kiểm độ dài, không có phiên bản, nhưng lại ký **presigned download link (bearer capability)**. Runbook mô tả cách xoay khoá theo phiên bản mà code không hỗ trợ.
- **Supply chain nhìn chung tốt:** action ghim SHA, gitleaks, govulncheck, gosec, OSV, Trivy, cosign + SBOM, ZAP. Còn vài công cụ CI cài không ghim phiên bản (`@latest`, `npx --yes`, `pip install`) **[SEC-04]**.
- **Không thấy SQL dựng bằng `Sprintf` từ input** (grep toàn bộ `go/`). Không có `dangerouslySetInnerHTML`/`innerHTML` trong frontend.

## 3. Điểm mạnh (có bằng chứng)

| Hạng mục | Bằng chứng |
|---|---|
| Cookie phiên | `auth/middleware.go:198` `http.Cookie{Name: s.Cfg.CookieName ... HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}`; tên mặc định `__Host-session` (`service.go:84`), không cấu hình được qua config |
| CSRF + Origin | `auth/middleware.go:160-165`: mọi unsafe request dùng cookie phải qua `OriginOK` + `CheckCSRF`. Các bước trước khi có phiên (`csrfExempt`) vẫn bắt buộc Origin. Token CSRF = HMAC(id phiên), có keyring để xoay (`session.go:66-90`) |
| Mật khẩu | `password.go:20-26` Argon2id m=19 MiB, t=2 (mức tối thiểu OWASP). `password.go:113-114` dummy hash (AUTH-05). Bloom filter mật khẩu phổ biến (`password.go:142`). Giới hạn số lần Argon2 chạy đồng thời để chống OOM (`password.go:30`) |
| MFA | TOTP chống replay theo step (`mfa.go:110-126`, `totp.go:18-19`). Throttle lỗi MFA theo user (`session.go:297`, `mfa_user`). WebAuthn RPID/Origin lấy từ `base_url` (`service.go:114`) |
| Throttle fail-closed | `auth/throttle.go:73-83` trả lỗi DB lên trên. Middleware ratelimit PG trả 503 khi store lỗi (`ratelimit.go:376-379`) |
| API token | `rbac/service.go:435-450`: token phải chứa `perm`, và scope của token phải là tổ tiên của scope đích. Token không gọi được `/auth`, `/me` (`auth/middleware.go:126-129`). `IsElevated` chỉ đúng với phiên cookie (`middleware.go:46-55`) |
| OIDC | `sso.go:237-243` state/nonce/PKCE S256. `sso.go:292-309` so state bằng constant-time và kiểm tham số `iss`. `oidc.go:20` chỉ cho RS256/ES256/PS256. `oidc.go:165-177` kiểm nonce, azp, iat. Chỉ liên kết tài khoản khi `email_verified` (`sso.go:407,430`). `SafeReturnTo` chặn `//`, `\`, scheme và host (`config.go:132-141`) |
| Header | CSP mặc định chặt, không `unsafe-inline` (`middleware.go:277`), COOP/CORP, HSTS. `NoCORS` từ chối preflight cross-origin (`middleware.go:306-320`) |
| Upload/download | Sniff 512 byte đầu, active content (HTML/SVG/XML/JS) chỉ được nhận khi khai đúng tên loại (`upload.go:60-61,221-265`). Download mặc định là `attachment` + `nosniff`, chỉ hiển thị inline cho ảnh raster và PDF (`storage/component.go:231-282`) |
| CSV | Escape công thức theo OWASP (`dataio/csvsafe.go:38`) |
| Dataset/MCP | Allowlist tên, kiểm quyền theo scope, trần dòng/thời gian/đồng thời (`reporting.go:1-10,38-48`). MCP: chỉ nhận API token của user, từ chối cookie, từ chối token trong query, kiểm Origin, kiểm lại quyền ở mỗi lần gọi tool, giới hạn 64 KB/1 MB, ghi audit `mcp.tool_call` (`mcp.go:141-196,278-317`) |
| Cấu hình production | `config.go:507-528`: production bắt buộc `sslmode=verify-full`, `rediss://`, `WEBKIT_KEYS_PAGE_TOKEN`. SMTP `tls=none` chỉ được dùng ở dev. Keyring yêu cầu khoá ≥16 byte (`keys/keyring.go:43`) |
| Log | Denylist redaction luôn bật. Allowlist khoá ở production (`log/log.go:13-45`). Access log không ghi query string (`middleware.go:204,240`) |
| Helm | `automountServiceAccountToken: false`, `runAsNonRoot`, `readOnlyRootFilesystem`, `allowPrivilegeEscalation: false`, seccomp (`values.yaml:31-48`). NetworkPolicy default-deny (`values.yaml:190-215`). Không dùng `envFrom`: chỉ map từng key (`deployment.yaml:85-93`). Audit HMAC là key bắt buộc (`deployment.yaml:74-78`). Image distroless nonroot, ghim digest (`Dockerfile:49,58`) |
| CI | `permissions: contents: read` ở mức workflow (`ci.yml:12-13`). 45/45 `uses:` ghim SHA. gitleaks, `npm audit --audit-level=high`, govulncheck, gosec, OSV, license, Trivy `exit-code: "1"`, SBOM + `cosign sign/attest` keyless, ZAP baseline với rules file (`ci.yml:414-607`). Không dùng `pull_request_target`/`workflow_run` |

## 4. Đối chiếu với các review trước

| Review cũ | Mục | Trạng thái trong code (kiểm lấy mẫu) |
|---|---|---|
| SECURITY-REVIEW H1 | `envFrom` lộ URL của role migrate | **Có bản sửa**: grep `envFrom` trong templates → 0 kết quả; `deployment.yaml:84` |
| H2 | token một lần lưu rõ trong `core.jobs` | **Có**: `webkit/defaults.go:166-173` (`sealEmail`, payload chỉ còn `Sealed`) |
| H3 | leo thang quyền qua thêm thành viên nhóm | **Có**: `iam/escalation.go:84,94` `checkGroupGrantable` |
| M1 | lưu bí mật trong idempotency | **Có**: `platform/idempotency/idempotency.go:306` (bỏ qua route cấp bí mật) |
| M2 | dò mã MFA | **Có**: `auth/session.go:297,326` |
| M5 | audit chain không có khoá | Có `ResolveHMACKey` (`audit/audit.go:433-455`). `tamper_evidence: none` ở Helm là **quyết định có ghi nhận** (DECISIONS 2026-12-12) |
| PLUGIN-SECURITY-REVIEW T-1..T-6 | | Theo bảng "Đã xử lý sau rà soát": đã sửa, trừ **T-4** (plugin isolated vẫn chạy DDL được trên bảng của chính nó; cần mức `remote`). Phần R1/R2 ghi "bên sửa tự ghi, chưa được rà soát lại" |
| Mục còn mở/chấp nhận | | SCIM chưa giới hạn theo nguồn (H4 "Chưa làm"); chưa có cảnh báo SEC-27; byte chưa quét antivirus vẫn nằm trong WAL/backup (EXTERNAL-7-R3 1.4e, chờ người dùng quyết định); `validate_requests=log` ở production (DECISIONS) |

Tôi không chấm lại các mục trên như lỗi mới.

## 5. Findings

### [SEC-01] `anonymize-copy` để lại credential, MFA, token hash và PII của module trong bản sao "đã ẩn danh"
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed (đọc code)
- File: `go/internal/core/privacy/privacy.go` · Lines: 156-184 · Component: privacy / CLI `anonymize-copy`
- Evidence:
  - `AnonymizeCopy` chỉ chạy các bước: `AnonymizeAllUsers` (đổi `name`, `email`), scrub `core.audit_pii`, `DeleteAllSessions`, `ClearAllLoginEventPII`, `DestroyAllPrivacyKeys`.
  - Đối chiếu với luồng ẩn danh từng user (`privacy/queries/*.sql`, `DeleteUserAuthSecrets`), luồng này xoá thêm `core.credentials`, `mfa_factors`, `recovery_codes`, `password_resets`, `invitations`, `email_changes`, `known_devices` và revoke `api_tokens`. `AnonymizeCopy` không làm bước nào trong số đó.
  - `module/ext.go:23-24,191-197` có `AnonymizeProvider` cho module, nhưng CLI chỉ truyền pool (`webkit/cli.go:165` `privacy.AnonymizeCopy(ctx, a.Pool())`), nên dữ liệu của module không được ẩn danh.
  - Các bước sau bước đầu bỏ qua lỗi (`_ = q.ClearAllLoginEventPII(ctx)`). Stats không báo bước nào thất bại.
- Root cause: lệnh copy được viết riêng, không dùng lại luồng ẩn danh từng user và registry `Extensions.Anonymize`.
- Impact:
  - Spec PRIV-06 (`docs/spec.md:650`) coi lệnh này là điều kiện để đưa dữ liệu thật ra staging. Trên thực tế, staging vẫn giữ:
    - hash mật khẩu Argon2id của người dùng thật: crack offline được, dễ bị lấy hơn vì staging thường được bảo vệ kém;
    - hash SHA-256 không có khoá của API token (`auth/crypto.go:102`, `TokenByHash`): token production vẫn dùng được trên staging;
    - identity SSO;
    - toàn bộ dữ liệu cá nhân trong schema của module.
  - Báo cáo tuân thủ (GDPR/PDPD) dựa vào lệnh này sẽ sai.
- Recommendation:
  - Trong cùng transaction: xoá `credentials`, `mfa_factors`, `recovery_codes`, link một lần, `known_devices`, `identities`; revoke mọi `api_tokens`/SCIM token.
  - Gọi `Extensions.Anonymize` của mọi module cho mọi user (đổi CLI sang dựng registry, như `Build`).
  - Bước nào lỗi thì trả lỗi, exit code ≠ 0.
- Alternative: đánh dấu DB nguồn (bảng `core.instance_marker`) và chỉ chạy khi marker = `copy`.
- Effort: M
- Breaking change: No (CLI giữ nguyên tên)
- Verification: test tích hợp seed user có mật khẩu, TOTP, token, dữ liệu inventory → chạy `AnonymizeCopy` → assert các bảng trống hoặc đã scrub, token cũ trả 401.

### [SEC-02] Secure defaults gắn với chuỗi `app.deploy_env` không được kiểm, và có nhiều cách hiểu "production"
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `go/platform/config/config.go`, `go/webkit/{cli,app,redis}.go`, `go/internal/core/audit/audit.go`, `go/internal/platform/pluginiso/builder.go` · Component: config / secure defaults
- Evidence: cùng một khái niệm nhưng có ít nhất 5 cách hiểu khác nhau:
  - `config.go:547` `IsProduction() ... c.App.DeployEnv == "production"`, chỉ khớp đúng chuỗi này;
  - `cli.go:149-152` `case "production", "prod": return true`;
  - `audit.go:448` `env == "" || env == "production" || env == "prod"`;
  - pluginiso coi `{dev, development, local, test, ci}` là dev, mọi giá trị khác là production (runbook.md:51-52);
  - `system.go:100` mặc định `"development"`.

  `deploy_env` không được kiểm theo danh sách cho phép (grep `deploy_env` trong `Validate`: chỉ có `config.go:423`). Với mọi giá trị khác `production`:
  - không bắt buộc `sslmode=verify-full` (`config.go:514-521`), `rediss://` (`config.go:527`; `redis.go:91` `RequireTLS: a.cfg.IsProduction()`), hay `WEBKIT_KEYS_PAGE_TOKEN` (`config.go:509`);
  - tắt log allowlist (`app.go:97`).
- Root cause: không có một hàm phân loại môi trường duy nhất. Logic phân nhánh dùng blocklist ("production") thay vì allowlist ("dev").
- Impact: môi trường `staging`/`uat`/`prod`/`prd` (thường chứa dữ liệu thật hoặc bản sao) chạy mà không có TLS bắt buộc tới DB/Redis, không có allowlist log, và dùng khoá page token là hằng số trong source. Không có cảnh báo nào. Với `deploy_env: prod`, `anonymize-copy` từ chối chạy, nhưng config lại không coi đó là production. Hai cách hiểu mâu thuẫn ngay trong cùng một deployment.
- Recommendation: một hàm `config.Env()` với enum `{dev, test, staging, production}`. Giá trị khác enum thì config không hợp lệ. Các yêu cầu TLS/khoá/log áp cho **mọi môi trường không phải dev/test** (fail-secure). Mọi call site dùng chung hàm này.
- Alternative: giữ chuỗi tự do nhưng đổi điều kiện thành `!IsDev()` cho các kiểm TLS/khoá/allowlist.
- Effort: S
- Breaking change: Yes (nhẹ). Config đang dùng giá trị lạ sẽ không khởi động được. Cần ghi CHANGELOG.
- Verification: test bảng `deploy_env` ∈ {staging, prod, prd, ""} × sslmode=disable → `Validate` lỗi. Grep để chắc chỉ còn một hàm phân loại.

### [SEC-03] `WEBKIT_KEYS_PAGE_TOKEN`: không kiểm độ mạnh, không phải keyring, nhưng ký presigned download link
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `go/webkit/storage.go` · Lines: 52-60; `go/platform/pagination/offset.go:28-34`; `go/internal/core/{rbac/component.go:150, iam/component.go:207}`; `go/platform/config/config.go:509`; `docs/runbook.md:78` · Component: key management / storage
- Evidence:
  - `downloadKey()` = `HMAC(secret = os.Getenv("WEBKIT_KEYS_PAGE_TOKEN"), "webkit/storage/download/v1")`. Route download là `module.Public()`, token chính là capability (`storage/component.go:225-227`).
  - Config chỉ kiểm chuỗi không rỗng (`config.go:509`). Trong khi đó các khoá khác qua `keys.Parse` phải ≥16 byte.
  - Pagination dùng chuỗi thô làm khoá (`module + ":" + k`), không parse `1:<b64>,2:<b64>`.
  - Ngược lại, runbook.md:78 ghi: "`WEBKIT_KEYS_PAGE_TOKEN` ... chỉ thêm phiên bản mới và rollout ... khoá cũ chỉ dùng để xác minh".
- Root cause: khoá này có trước mô hình keyring và được dùng lại cho mục đích thứ hai (storage, R3).
- Impact:
  - Secret yếu (ví dụ một từ) thì brute force offline được từ một link download hợp lệ. Sau đó có thể giả link tải mọi object khi biết id. Đây là Likely, cần có link mẫu và id object.
  - Làm theo runbook (thêm `2:...`) sẽ đổi toàn bộ khoá: mọi page token và link đang hiệu lực mất ngay. Không có cửa sổ xác minh bằng khoá cũ như tài liệu hứa.
- Recommendation: parse bằng `keys.Parse` (≥16 byte, có phiên bản). Ký bằng khoá hiện hành, xác minh bằng mọi phiên bản. Hoặc tách một khoá riêng `WEBKIT_KEYS_STORAGE_DOWNLOAD`. Sửa runbook cho khớp.
- Effort: S
- Breaking change: Yes nếu bắt định dạng keyring. Có thể chấp nhận chuỗi thô cũ như "v0" để chuyển tiếp.
- Verification: unit test: khoá `"short"` → config lỗi; token ký bằng v1 vẫn verify khi keyring là `1:..,2:..`.

### [SEC-04] Một số công cụ trong CI cài không ghim phiên bản
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `.github/workflows/ci.yml` · Lines: 79, 266, 329, 446, 466 · Component: supply chain
- Evidence: `go install golang.org/x/vuln/cmd/govulncheck@latest` (446), `go install github.com/google/go-licenses@latest` (466), `npx --yes @stoplight/spectral-cli lint` (79, 266, không có trong lockfile), `pip install --quiet schemathesis` (329).
- Root cause: chính sách ghim SHA chỉ áp cho `uses:`.
- Impact: một bản phát hành độc hại của công cụ upstream sẽ chạy trong job CI. Các job này chỉ có `contents: read` và `GITHUB_TOKEN` read, nên blast radius nhỏ. Không ảnh hưởng tới job build-image/cosign (job riêng). Kết quả quét có thể thay đổi giữa các lần chạy.
- Recommendation: ghim `@vX.Y.Z` cho `go install`, `npx @stoplight/spectral-cli@<ver>` (hoặc thêm vào devDependencies), `pip install schemathesis==<ver>` kèm `--require-hashes` nếu được.
- Effort: XS
- Breaking change: No
- Verification: `grep -nE "@latest|npx --yes [^@ ]+ |pip install [a-z]+$" .github/workflows/*.yml` → 0.

### [SEC-05] Dependency Go/npm cập nhật thủ công; OSV chỉ quét `go.mod`
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Confirmed (cấu hình), Unverified (mức lỗi thời)
- File: `.github/dependabot.yml:1-3`, `.github/workflows/ci.yml:457-461`, `go.mod` · Component: dependency maintenance
- Evidence:
  - `dependabot.yml`: "npm and Go modules are upgraded by hand". OSV `--lockfile=go.mod` (npm do `npm audit` đảm nhận).
  - Vài dependency ít được bảo trì: `github.com/pquerna/otp v1.4.0` kéo theo `boombuler/barcode v1.0.1-0.20190219...` (2019). `prometheus/client_golang v1.20.5` cũ hơn đáng kể so với các dependency khác.
- Root cause: chủ ý của dự án (ghi trong RELEASING.md: chỉ dùng bản phát hành ≥2 tuần).
- Impact: CI chỉ phát hiện CVE đã công bố. Dependency bị bỏ rơi nhưng chưa có CVE sẽ không bị phát hiện. Rủi ro thấp vì govulncheck chạy theo call graph.
- Recommendation: bật Dependabot/Renovate cho gomod/npm ở chế độ chỉ mở PR, có `cooldown` 14 ngày để khớp chính sách. Thêm `--lockfile=web/package-lock.json` vào OSV để có lớp thứ hai cho npm. Theo dõi việc thay `pquerna/otp`.
- Effort: S
- Breaking change: No
- Verification: dependabot.yml có `gomod`, `npm`; log OSV liệt kê cả hai lockfile.

### [SEC-06] Một số route đã yêu cầu đăng nhập lại khai `module.Public()`, rồi kiểm actor trong handler
- Severity: Info
- Priority: P3
- Confidence: High
- Status: Confirmed
- File: `go/internal/core/system/system.go:224-226,229-232,364-370`; `go/internal/core/privacy/privacy.go:401-402,410-413` · Component: route guard
- Evidence: `p := module.Public() // actor checked in handlers` cho `/meta`, `/client-errors`, `/privacy-notice`. Handler tự gọi `ActorFrom`/`RequireActor` và trả 401.
- Root cause: dùng `Public` như lối thoát khỏi guard (có thể để phục vụ trạng thái phiên đặc biệt), trong khi đã có `module.Authenticated()`.
- Impact: hiện tại an toàn. Nhưng guard "build fails without Require/Public" mất tác dụng với các route này: refactor sau này bỏ dòng kiểm trong handler sẽ lộ endpoint mà test kiến trúc không bắt được. Manifest route (`webkit routes`) cũng báo sai là public.
- Recommendation: đổi sang `module.Authenticated()`. Nếu cần nhận phiên pending thì thêm một guard có tên rõ ràng (ví dụ `module.AnySession()`).
- Effort: XS
- Breaking change: No
- Verification: grep `module.Public()` chỉ còn auth/sso/scim/storage-download; test 401 giữ nguyên.

### [SEC-07] Trần Argon2 toàn tiến trình (2-4 slot) cho phép làm nghẽn đăng nhập mà không cần xác thực
- Severity: Info
- Priority: P3
- Confidence: Medium
- Status: Likely (đọc code; là trade-off có ghi nhận)
- File: `go/internal/core/auth/password.go:28-41` · Component: auth availability
- Evidence: `passwordSlots = make(chan struct{}, min(max(GOMAXPROCS,2),4))`, chờ 5 s rồi trả 503. Chú thích dẫn EXTERNAL-7 4.5 (chống OOM).
- Impact: kẻ tấn công có nhiều IP (giới hạn 20 lần/phút/IP) giữ được hết slot, khiến người dùng hợp lệ nhận 503 khi đăng nhập. Phiên đang có không bị ảnh hưởng. Đây là đánh đổi có chủ ý giữa availability và memory, **không coi là defect**.
- Recommendation: ghi rõ trong runbook là cần rate limit ở ingress/WAF cho `POST /auth/sessions`. Có thể thêm metric hoặc cảnh báo khi slot bão hoà.
- Effort: XS
- Breaking change: No
- Verification: có rule Prometheus cho slot bão hoà; runbook có mục này.

## 6. Bản đồ trust boundary

| Boundary | Vào → Ra | Kiểm soát chính (đã thấy trong code) | Ghi chú |
|---|---|---|---|
| Internet → SPA/API | trình duyệt → `/api/v1` | TLS (HSTS), CSP, NoCORS, Origin + CSRF, cookie `__Host-`, ratelimit, reqvalidate (log ở prod) | |
| Machine → API | Bearer token, MCP | token ∩ quyền, chặn `/auth`, `/me`, không elevated; MCP chỉ nhận token user, kiểm Origin | |
| IdP → app | OIDC callback, back-channel logout, SCIM | PKCE/nonce/iss/azp; jti một lần; SCIM bị giới hạn (H4, R2-S4) | SCIM chưa có cột nguồn (còn mở) |
| App → DB | role app ≠ role migrate ≠ role privacy ≠ role plugin | Secret tách riêng (H1), `verify-full` ở prod | SEC-02: chỉ khi `deploy_env=production` |
| App → Redis | principal cache, ratelimit | entry được seal bằng khoá dẫn xuất từ CSRF (`principalcache.go:37-55`), TTL 5 s | |
| App → outbound | SMTP (host do admin đặt), audit forward, S3, OIDC | SMTP: credential chỉ dùng khi host trùng env (M6), kiểm host; OIDC chỉ dùng HTTPS | |
| Prod → staging | `anonymize-copy` | chặn theo chuỗi deploy_env | SEC-01, SEC-02 |
| Plugin → core | in-process / DB role / out-of-process | capability + approval hash, egress allowlist, guard DDL | Tạm dừng; T-4 còn mở |
| CI → artifact | PR → image | ghim SHA, quét, cosign keyless, SBOM | SEC-04; branch protection chưa xác minh |

## 7. Đề xuất điểm hạng mục: **8/10**

- **Lý do đạt:**
  - Thiết kế auth/authz ở mức enterprise, có test hồi quy đặt tên theo từng finding cũ.
  - Secure defaults phần lớn fail-closed.
  - Kỷ luật supply chain tốt (ghim SHA, cosign, SBOM, nhiều scanner chặn build).
  - Đã qua nhiều vòng review độc lập và các bản sửa có trong code.
- **Lý do trừ:**
  - SEC-01: tính năng bảo vệ dữ liệu cá nhân không làm đúng điều nó tuyên bố.
  - SEC-02: secure defaults phụ thuộc chuỗi môi trường tự do.
  - SEC-03: khoá ký capability không qua kiểm độ mạnh, tài liệu xoay khoá sai.
  - Không có finding Critical/High mới.
- **Confidence:** Medium. Chỉ đọc code, không chạy test bảo mật hay công cụ quét trong phiên này, không kiểm được runtime và branch protection.
- **Điều kiện nâng lên 9:** sửa SEC-01..03, ghim công cụ CI, có bằng chứng branch protection bắt buộc CI + Code Owners. Lên 9+ khi có pentest bên ngoài trên bản tag.

## 8. Checklist hardening theo ưu tiên

| # | Việc | Liên quan | P | Effort |
|---|---|---|---|---|
| 1 | Một enum môi trường, fail-secure cho mọi môi trường không phải dev/test (TLS DB/Redis, khoá bắt buộc, log allowlist) | SEC-02 | P1 | S |
| 2 | `anonymize-copy`: xoá credential/MFA/token/identity, gọi `Extensions.Anonymize`, lỗi thì dừng | SEC-01 | P1 | M |
| 3 | Đưa `WEBKIT_KEYS_PAGE_TOKEN` thành keyring (≥16 byte, có phiên bản) hoặc tách khoá storage download; sửa runbook:78 | SEC-03 | P1 | S |
| 4 | Xác minh và ghi lại branch protection: bắt buộc các job CI + "Require review from Code Owners" (CODEOWNERS tự nó không chặn merge) | §6 | P1 | XS |
| 5 | Ghim `govulncheck`, `go-licenses`, `spectral-cli`, `schemathesis` | SEC-04 | P2 | XS |
| 6 | Dependabot/Renovate cho gomod/npm (chỉ mở PR, cooldown 14 ngày); OSV quét thêm `package-lock.json`; theo dõi `pquerna/otp` | SEC-05 | P2 | S |
| 7 | Hoàn tất các mục còn mở từ review cũ: SCIM giới hạn theo nguồn, cảnh báo SEC-27, quyết định về byte chưa quét trong WAL | §4 | P2 | M |
| 8 | Chuyển `api.validate_requests` sang `enforce` khi metric về 0 (theo DECISIONS) | §4 | P2 | XS |
| 9 | Đổi các route "Public nhưng kiểm actor" sang `Authenticated()` | SEC-06 | P3 | XS |
| 10 | Runbook: rate limit ở ingress cho `POST /auth/sessions`; metric/cảnh báo khi slot Argon2 bão hoà | SEC-07 | P3 | XS |
| 11 | Khi mở lại plugin: chỉ cho plugin bên thứ ba chạy ở mức `remote` (T-4), rồi re-review phần R1/R2 vốn chỉ do bên sửa tự ghi | §4 | P2 (khi mở lại) | M |

## 9. Những gì chưa xác minh được

- Kết quả thực tế của gosec, govulncheck, OSV, Trivy, ZAP trên HEAD: không chạy (lệnh bị giới hạn read-only). Lần chạy CI gần nhất cũng chưa xem.
- Branch protection, cấu hình secret và environment trên GitHub.
- Hành vi runtime của các luồng auth: chỉ đọc code. Không chạy test tích hợp vì bị cấm dùng DB/Redis dev.
- Mức độ khai thác thực của SEC-03 phụ thuộc độ mạnh của secret mà người vận hành chọn và khả năng lấy được id object (Likely).
- Phần cô lập plugin: không đánh giá lại; dựa vào PLUGIN-SECURITY-REVIEW.md.
- Frontend: chỉ grep các sink XSS và cách dùng storage, không review toàn bộ luồng UI.
