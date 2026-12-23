# 04 — Security (defensive design review)

Agent: 04-sec (Security Architect) · Phạm vi: `origin/master` = `2a0e09e` · Ngày: 2026-12-23

## 1. Phạm vi & phương pháp

- Chỉ đọc mã, cấu hình, tài liệu (cat/grep/find/git log). Không chạy test, không quét, không gửi request, không kết nối DB.
- Đã đọc: `go/platform/config/config.go` (Load/Validate/deploy_env), `go/internal/platform/keys/keyring.go`, `go/webkit/{rotate,storage,redis,cli,serve}.go`,
  `go/internal/core/auth/{middleware,mfa,password}.go`, `go/internal/core/rbac/{service,escalation,handlers}.go`, `go/internal/core/sso/{scim,admin}.go`,
  `go/internal/core/mcp/mcp.go`, `go/internal/core/privacy/{privacy.go,queries/privacy.sql}`, `go/internal/core/storage/{service,component}.go`,
  `go/platform/idempotency/idempotency.go`, `go/platform/pagination/{offset,list}.go`, `go/internal/platform/{middleware,ratelimit,pluginiso}/*`,
  `go/module/{plugin,ext}.go`, migration `202612290504_human_tx_review.sql` (+ đếm `SECURITY DEFINER`/`search_path` toàn bộ migration lõi),
  `deploy/helm/webkit/values.yaml`, `templates/prometheusrule.yaml`, `deploy/Dockerfile`, `.github/workflows/ci.yml`, `.github/CODEOWNERS`, `osv-scanner.toml`,
  `docs/SECURITY-REVIEW.md`, `docs/runbook.md` §2.2, `docs/DECISIONS.md` (B1 deploy_env, plugin modes), `docs/architecture/{human-transaction-authorization,plugin-access-matrix}.md`,
  `docs/guides/plugin-security-rules.md`, `tools/webkit-plugin/analyzer/pluginlint/pluginlint.go`.
- Giới hạn: không xác minh được cấu hình GitHub (branch protection), không kiểm hành vi runtime; OIDC/SCIM chỉ đối chiếu điểm chính với review trước.

## 2. Tóm tắt

- Nền tảng bảo mật **rất tốt so với mặt bằng framework nội bộ**: cookie `__Host-`, CSRF HMAC + Origin, no-CORS, CSP chặt không `unsafe-inline`, Argon2id, MFA throttle theo user, recovery code HMAC gắn user, fail-closed `deploy_env`, secret bị cấm trong yaml, Helm PSS restricted + NetworkPolicy default-deny, CI ghim SHA mọi action + gosec/govulncheck/OSV/Trivy/gitleaks/cosign/SBOM.
- Review trước (SECURITY-REVIEW H1–H4, M1–M7, L1–L8, K1) đã được sửa; tôi kiểm mẫu H1, H2, M1, M7, L1, L4, L8 và thấy khớp mã.
- **Lỗ lớn nhất còn lại: `anonymize-copy` (PRIV-06) không ẩn danh hoá đủ**: giữ password hash, MFA, recovery code, token chưa thu hồi, email thật trong `core.identities`, dữ liệu import/export và toàn bộ dữ liệu module/plugin (không gọi `AnonymizeProvider`).
- **Quản lý khoá có lệch giữa runbook và mã**: `WEBKIT_KEYS_PAGE_TOKEN` không phải keyring nhưng runbook bảo "thêm phiên bản"; gỡ khoá TOTP cũ sau `rotate-keys` làm mất hiệu lực mọi recovery code cũ mà runbook không cảnh báo.
- `WEBKIT_KEYS_PAGE_TOKEN` là một chuỗi thô, không có độ dài tối thiểu, dùng cho 4 mục đích (page token, presigned download, khoá Redis, rbac/iam) → khoá yếu cho phép giả link tải file công khai.
- Ranh giới plugin: va chạm tiền tố env `WEBKIT_PLUGIN_<ID>_` cho phép plugin `a` khai báo (và nếu được duyệt, đọc) mật khẩu DB của plugin `a_b`.
- Quy trình: các thay đổi nhạy cảm bảo mật (human_tx authorization, storage sealing) được commit thẳng lên `master` (2026-12-21), bỏ qua cổng PR/CODEOWNERS/CI.
- MCP được thiết kế phòng thủ tốt (token-only, read-only, schema chặt, audit mỗi call); rủi ro còn lại là `ReadOnly` tự khai và indirect prompt injection.

Đếm: Critical 0 · High 1 · Medium 4 · Low 5 · Info 3.

## 3. Điểm mạnh (có bằng chứng)

- **Secure defaults & config fail-closed**: `ParseDeployEnv` — rỗng/`prod` → production, giá trị lạ là lỗi (`config.go:589-604`); `IsProductionEnv` coi giá trị không parse được là production (`config.go:606-611`). Production bắt buộc `sslmode=verify-full` mọi host, `rediss://`, page token (`config.go:529-556`). Secret trong `webkit.yaml` bị từ chối kể cả trong sequence (`config.go:215-220, 959-979`).
- **Session/CSRF**: cookie `__Host-session`, HttpOnly, Secure, Lax (`auth/middleware.go:210-216`); cookie+Bearer cùng lúc → 400; mọi unsafe request kiểm Origin, CSRF token gắn phiên (`middleware.go:121-186`). API token không gọi được `/auth`, `/me` (`middleware.go:136-139`).
- **Header**: CSP mặc định `default-src 'self'; script-src 'self'; style-src 'self'; … frame-ancestors 'none'`, COOP/CORP same-origin, HSTS 2 năm (`platform/middleware/middleware.go:277-296`); `NoCORS`.
- **Mật khẩu**: Argon2id m=19MiB,t=2,p=1 (mức OWASP), so sánh constant-time, giới hạn tham số khi verify chống DoS (`auth/password.go:21-27, 91-111`), dummy hash chống dò user, bloom filter mật khẩu lộ.
- **Recovery code**: HMAC-SHA256 với sub-key dẫn xuất (không dùng trực tiếp khoá AES TOTP), bind `user_id` (`auth/mfa.go:162-173`), thử mọi phiên bản keyring.
- **Authorization**: token restriction được giao với quyền trước mọi kiểm tra super (`rbac/service.go:435-450`); anti-escalation khi gán binding gọi `Check` cho từng quyền của role và cap thời hạn (`rbac/handlers.go:722-733`); super_admin chỉ do super admin ở phiên elevated cấp (`handlers.go:693-701`).
- **human_tx**: hàm `core_api.human_require` là `SECURITY DEFINER SET search_path = pg_catalog, pg_temp`, kiểm approval, plugin sở hữu quyền, proof gắn `txid_current()`, khoá hàng tối thiểu, `REVOKE ALL … FROM PUBLIC` (`202612290504_human_tx_review.sql:8-120`). Tất cả 17 migration có `SECURITY DEFINER` đều đặt `search_path` (đếm grep).
- **Rate limit fail-closed**: lỗi store → 503, không cho qua (`ratelimit/ratelimit.go:375-381`).
- **Storage download**: chỉ inline cho image/pdf, `nosniff`, `CSP: default-src 'none'; sandbox`, `no-store`, TTL ≤1h (`storage/component.go:232-288`, `service.go:854-859`); không có khoá fallback hằng (`go/webkit/storage.go:41-60`).
- **Plugin**: egress chặn metadata/link-local kể cả khi AllowPrivate (`pluginiso/egress.go:82-135`), kiểm lại mỗi redirect; secret chỉ đọc biến đã khai; pluginlint cấm `os.Getenv`, `reflect`, `unsafe`, `os/exec`, net thô. Tài liệu nói rõ in-process "không phải sandbox" (`plugin-security-rules.md:7`, `DECISIONS.md:402-455`).
- **MCP**: chỉ user API token, từ chối cookie và `access_token` trong query, kiểm Origin, `mcp:connect` theo scope token, tool module phải `ReadOnly` + schema `additionalProperties:false` + validator, giới hạn 64 KiB vào / 1 MiB ra, audit mỗi lần gọi và fail-closed khi audit lỗi (`core/mcp/mcp.go:127-150, 165-243, 344-388`).
- **Supply chain**: mọi `uses:` ghim SHA 40 ký tự; image base ghim digest (`deploy/Dockerfile:11,23,50`, distroless nonroot); gosec, govulncheck, OSV, Trivy (CRITICAL/HIGH fail), gitleaks, npm audit, go-licenses, cosign keyless + SBOM chỉ khi tag `v*` (`ci.yml:551-660`); dependabot; CODEOWNERS cho `plugins.lock`, `plugins.capabilities.json`, `go.mod`, `go/module/`.
- **Helm**: runAsNonRoot 65532, readOnlyRootFilesystem, drop ALL, seccomp, `automountServiceAccountToken: false`, không `envFrom`, URL migrate ở Secret riêng (`values.yaml:27-50, 150-175`).

## 4. Findings

### [SEC-01] `anonymize-copy` không xoá credential, MFA, token, email trong identities và dữ liệu module/plugin
- Severity: High
- Priority: P0
- Confidence: High
- Status: Confirmed
- File: `go/internal/core/privacy/privacy.go` · Lines: 193-231 · Component: privacy / CLI `anonymize-copy` (PRIV-06)
- Evidence: `AnonymizeCopy` chỉ chạy 6 bước: `AnonymizeAllUsers` (name, email), scrub `audit_pii`, `DeleteAllSessions`, `ClearAllLoginEventPII`, `DestroyAllPrivacyKeys` (`privacy.go:198-224`; SQL `queries/privacy.sql:16-37`). So với `:anonymize` từng user (`DeleteUserAuthSecrets`, `privacy.sql:114-125`) bị thiếu: `core.credentials`, `mfa_factors`/`webauthn_credentials`, `recovery_codes`, `password_resets`, `invitations`, `email_changes`, `known_devices`, thu hồi `api_tokens`. Ngoài ra không đụng `core.identities` (có cột `email_at_link`, `subject`: `202612010002_auth.sql:123-133`), `scim_tokens`, `import_rows.raw_data`, `exports_chunks`, `notifications`, `idempotency_keys`, `jobs`. Vòng `m.anonymize` (AnonymizeProvider của module/plugin) chỉ được gọi ở `:anonymize` từng user (`privacy.go:808-820`), không ở bản copy. Test duy nhất (`b2_test.go:224`) chỉ kiểm rollback.
- Root cause: bản copy được viết trước EXT M7 và không được cập nhật theo danh sách bảng nhạy cảm; không có test "phủ đủ bảng".
- Impact: bản staging "đã ẩn danh" vẫn chứa hash Argon2 của mọi user thật (bẻ offline), ciphertext TOTP (giải được nếu staging dùng lại `WEBKIT_KEYS_TOTP`), API/SA/SCIM token vẫn hợp lệ trên bản copy, email thật trong `identities.email_at_link` và trong file import/export, toàn bộ PII ở schema plugin (ví dụ `inventory` khai `personal_data`). Người dùng thật còn đăng nhập SSO vào staging bằng `(issuer, subject)` cũ nếu staging dùng chung IdP. Vi phạm PRIV-06 ("Luôn có") trong khi README/runbook giới thiệu lệnh như cách tạo bản sao an toàn.
- Recommendation: trong cùng transaction: `DELETE` các bảng credential/MFA/recovery/one-time-link/known_devices/scim_tokens/idempotency_keys/import_rows/exports_chunks/notifications; `UPDATE api_tokens SET revoked_at`; `UPDATE identities SET email_at_link='', subject='anon-'||id`; xoá payload jobs đã seal; lặp `AnonymizeProvider` cho mọi user (hoặc thêm hook `AnonymizeAll(ctx, tx)` tuỳ chọn cho module, fallback lặp từng user). Thêm test liệt kê mọi bảng `core.*` có cột PII/secret và fail khi bảng mới chưa được phân loại.
- Alternative: bản copy chỉ export schema + dữ liệu tổng hợp; hoặc bắt `anonymize-copy` từ chối chạy khi `WEBKIT_KEYS_TOTP` trùng fingerprint với production (khó xác minh).
- Effort: M
- Breaking change: No
- Verification: test DB: seed user có password, TOTP, recovery, token, identity, import, plugin row → chạy `AnonymizeCopy` → assert 0 dòng/đã thu hồi; test "bảng chưa phân loại" fail khi thêm bảng mới.

### [SEC-02] Va chạm tiền tố env plugin: plugin `a` khai báo được secret và mật khẩu DB của plugin `a_b`
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed (đọc mã; chưa chạy)
- File: `go/module/plugin.go` · Lines: 430-435 (và `pluginiso/names.go:34-40`, `pluginiso/secrets.go:22-40`) · Component: plugin manifest / Deps.Secrets
- Evidence:
  ```go
  prefix := "WEBKIT_PLUGIN_" + strings.ToUpper(m.ID) + "_"
  for _, s := range c.Secrets {
      if !strings.HasPrefix(s, prefix) || len(s) == len(prefix) { bad(...) }
  ```
  `Secrets.Get` chỉ loại `PasswordEnv(s.ID)`/`URLEnv(s.ID)` của **chính** plugin. Plugin id cho phép `_` (`pluginIDRe ^[a-z][a-z0-9_]{1,30}$`). Vậy plugin `inv` khai `WEBKIT_PLUGIN_INV_X_DB_PASSWORD` (= `PasswordEnv("inv_x")`) là hợp lệ.
- Root cause: dấu phân cách `_` vừa là ký tự trong id vừa là ký tự phân tách namespace (đã xử lý cho schema `_api` ở `names.go:55`, chưa cho env).
- Impact: sau khi được duyệt (UI super admin với plugin isolated), plugin đọc được DSN/mật khẩu role DB của plugin khác và secret tích hợp của nó → phá cô lập DB giữa plugin. Người duyệt dễ bỏ sót vì tên trông như "của plugin mình".
- Recommendation: khi validate, từ chối tên secret có hậu tố `_DB_PASSWORD`/`_DB_URL`; và ở Build, từ chối hai plugin mà id này là tiền tố `id+"_"` của id kia (hoặc từ chối secret khai báo khớp `EnvPrefix(other)` của plugin khác đã biên dịch). Hiển thị cảnh báo trên màn duyệt.
- Alternative: đổi sang dấu phân cách `__` (`WEBKIT_PLUGIN_<ID>__<NAME>`) — sạch hơn nhưng breaking với manifest/Helm hiện có (chưa release nên chi phí thấp).
- Effort: S
- Breaking change: No (phương án 1) / Yes (phương án `__`)
- Verification: unit test `ParseManifest` cho id `inv` khai `WEBKIT_PLUGIN_INV_X_DB_PASSWORD` → lỗi; test Build hai plugin `inv` + `inv_x`.

### [SEC-03] Runbook xoay khoá sai với mã: PAGE_TOKEN không phải keyring; gỡ khoá TOTP cũ làm mất recovery code
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed
- File: `docs/runbook.md` · Lines: 100-106 · Component: key management (OPS-06)
- Evidence: runbook bước 6: "`WEBKIT_KEYS_PAGE_TOKEN`, `WEBKIT_KEYS_CSRF`, `WEBKIT_KEYS_SSO_COOKIE`: chỉ thêm phiên bản mới và rollout… khoá cũ chỉ dùng để xác minh". Nhưng page token dùng chuỗi env thô: `KeyFor` → `[]byte(module + ":" + k)` (`pagination/offset.go:29-33`), `rbac/component.go:150`, `iam/component.go:207`, `downloadKey()` (`go/webkit/storage.go:52-60`), khoá Redis (`go/webkit/redis.go:88`) — không có `keys.Parse`, không có phiên bản cũ. Bước 5 cho phép gỡ khoá TOTP cũ sau `rotate-keys`; nhưng `rotate-keys` chỉ mã hoá lại `mfa_factors.secret_enc` và job payload (`rotate.go:66-82`), recovery code là HMAC theo phiên bản khoá (`mfa.go:175-186`) và không thể tính lại → gỡ khoá cũ = mọi recovery code cũ hết hiệu lực âm thầm. Ngoài ra mã có `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (`audit.go:405, 1079`) trong khi runbook ghi "không được đổi".
- Root cause: tài liệu viết chung cho mọi `WEBKIT_KEYS_*` theo mô hình keyring, mã chỉ áp keyring cho TOTP/CSRF/SSO/JOB_SEAL.
- Impact: vận hành làm theo runbook khi nghi lộ khoá → (a) đổi PAGE_TOKEN thành `1:..,2:..` vô hiệu toàn bộ page token, link tải, cache Redis cùng lúc (không có giai đoạn chuyển tiếp như runbook hứa); (b) người dùng mất đường khôi phục MFA và chỉ biết khi bị khoá ngoài (tăng tải `reset-mfa`, rủi ro social engineering ở helpdesk).
- Recommendation: sửa runbook: PAGE_TOKEN là khoá đơn, đổi = vô hiệu ngay (chấp nhận được vì TTL ngắn) hoặc chuyển nó sang keyring; thêm bước "trước khi gỡ khoá TOTP v-cũ: thông báo người dùng tạo lại recovery code; `rotate-keys --dry-run` nên in số `recovery_codes` theo phiên bản" (cần lưu `key_version` cho recovery code). Ghi đúng quy trình `AUDIT_HMAC_PREVIOUS`.
- Effort: S (docs) / M (lưu version recovery code + báo cáo)
- Breaking change: No
- Verification: drill xoay khoá trên staging theo runbook mới; test `rotate-keys --dry-run` liệt kê `recovery:v1 found=N`.

### [SEC-04] `WEBKIT_KEYS_PAGE_TOKEN` không có kiểm tra độ mạnh và gánh 4 mục đích, gồm ký link tải công khai
- Severity: Medium
- Priority: P1
- Confidence: High
- Status: Confirmed (khả năng brute-force phụ thuộc giá trị operator chọn)
- File: `go/platform/config/config.go` · Lines: 529-532 · Component: secrets / storage presign
- Evidence: Validate chỉ kiểm rỗng: `if c.IsProduction() && strings.TrimSpace(c.Keys.PageToken) == ""`. So sánh: keyring đòi ≥16 byte (`keys/keyring.go:43`), audit HMAC đòi ≥16 byte (`audit.go:443-445`). Cùng giá trị được dùng làm khoá HMAC cho link `GET /api/v1/files/{token}` — route `module.Public()` (`storage/component.go:228`, `go/webkit/storage.go:52-60`).
- Root cause: page token ban đầu chỉ ký cursor (ảnh hưởng thấp, SECREV L1), sau đó được tái dùng làm gốc cho download key và Redis key secret mà không nâng yêu cầu.
- Impact: một giá trị yếu (ví dụ chuỗi ngắn do người cài gõ tay) cho phép kẻ có một link tải hợp lệ brute-force offline khoá, rồi giả link tới bất kỳ `storage_objects.id` đã commit (UUID cần biết/đoán; lộ qua API/log — xem SEC-08) mà không cần đăng nhập. Không có cách xoay mềm (SEC-03).
- Recommendation: production yêu cầu ≥32 byte ngẫu nhiên (base64) hoặc định dạng keyring; tách `WEBKIT_KEYS_DOWNLOAD` (fallback HKDF từ page token cho tương thích); helm `values.schema.json` mô tả độ dài.
- Effort: S
- Breaking change: No (chỉ từ chối cấu hình yếu)
- Verification: test config: PageToken 8 ký tự + production → lỗi; test storage verify dùng khoá riêng.

### [SEC-05] Thay đổi nhạy cảm bảo mật vào thẳng `master`, bỏ qua PR/CODEOWNERS/CI gate
- Severity: Medium
- Priority: P1
- Confidence: Medium
- Status: Likely (commit đã xác nhận; cấu hình branch protection không xác minh được)
- File: lịch sử git `origin/master` · Component: SDLC / supply chain
- Evidence: `git log --first-parent --no-merges --since=2026-12-19 origin/master`:
  `6731ddc 2026-12-21 feat(auth): add transaction-bound plugin human authorization`,
  `6043815 2026-12-21 feat(storage): add durable sealing for one-use object keys`,
  `c4076cc 2026-12-21 fix(auth): make human transaction migration idempotent` (48 commit non-merge trên first-parent tổng cộng). `.github/CODEOWNERS` tự ghi: "These rules block nothing on their own: branch protection … must require … Code Owners".
- Root cause: branch protection chưa bật hoặc admin bypass.
- Impact: migration `SECURITY DEFINER` (human_tx) và mã auth vào nhánh chính khi CI bảo mật (gosec, plugin gate, DB test) chưa chạy trên chính commit đó; CODEOWNERS cho `go/module/`, `go/internal/plugins/` vô hiệu. (Có migration review `202612290504` sau đó, nên rủi ro thực tế đã giảm.)
- Recommendation: bật branch protection cho `master`: required checks (security, plugins, go), "Require review from Code Owners", "Do not allow bypassing", linear history; cân nhắc commit signing. Thêm người thứ hai vào CODEOWNERS (hiện chỉ một chủ).
- Effort: XS
- Breaking change: No
- Verification: `gh api repos/:owner/:repo/branches/master/protection` trả cấu hình; thử push trực tiếp bị từ chối.

### [SEC-06] `deploy_env=staging` bỏ qua toàn bộ guard production (TLS DB/Redis, page token)
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `go/platform/config/config.go` · Lines: 529-556 · Component: config validation
- Evidence: mọi guard bọc trong `c.IsProduction()`; `staging` là enum riêng (`config.go:578`), không thuộc `AllowsDerivedSecrets` nhưng cũng không được áp verify-full/rediss/page token. Thiết kế B1 (`DECISIONS.md:639-644`) nói rõ chỉ `production` được siết.
- Root cause: phân loại nhị phân production / không-production.
- Impact: staging thường giữ bản copy dữ liệu thật (kết hợp SEC-01) nhưng có thể chạy Postgres/Redis không TLS và page token hằng trong mã (`webkit-<module>-page-key`).
- Recommendation: coi `staging` là "production-like" cho TLS và khoá (hoặc thêm `security.strict` mặc định true ngoài dev/test/ci/local).
- Effort: S
- Breaking change: Unknown (staging hiện có thể đang chạy không TLS)
- Verification: test config `deploy_env=staging` + `sslmode=disable` → lỗi.

### [SEC-07] Danh sách route chứa secret của idempotency là hard-code; route module/plugin cấp secret bị lưu plaintext 24h
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Likely
- File: `go/platform/idempotency/idempotency.go` · Lines: 302-317, 493-495 · Component: idempotency middleware
- Evidence: `secretPathSuffixes = {"/api-tokens","/scim-tokens","/tokens","/mfa-factors","/recovery-codes:regenerate"}`; không có tuỳ chọn route hay header để module tự đánh dấu. SPA tự gắn `Idempotency-Key` cho mọi POST ngoài `/auth/` (SECURITY-REVIEW M1).
- Root cause: sửa M1 theo denylist đường dẫn lõi.
- Impact: plugin tạo webhook secret/API key riêng sẽ có response (chứa secret) trong `core.idempotency_keys.response_body` 24h, đọc được từ DB/backup.
- Recommendation: thêm `module.NoReplayStore()` (route option) hoặc tôn trọng header phản hồi nội bộ (ví dụ `X-Webkit-No-Idempotency-Store`) và ghi vào hướng dẫn plugin.
- Effort: S
- Breaking change: No
- Verification: test route plugin có option → không có dòng trong `idempotency_keys`.

### [SEC-08] Access log ghi nguyên `r.URL.Path`, gồm token presigned download
- Severity: Low
- Priority: P2
- Confidence: High
- Status: Confirmed
- File: `go/internal/platform/middleware/middleware.go` · Lines: 236-245 · Component: logging (SEC-11)
- Evidence: `"path", r.URL.Path,` trong AccessLog; route tải là `GET /api/v1/files/{token}` công khai (`storage/component.go:228`), token sống tới 1h. Redaction chỉ theo tên key (`platform/log/log.go:1-48`), không theo giá trị path.
- Root cause: log path thô thay vì route pattern cho route bearer-in-path.
- Impact: ai đọc log (SIEM, ops) dùng lại link trong TTL; đồng thời cung cấp mẫu cho brute-force SEC-04.
- Recommendation: với route có tham số bí mật, log `route` thay `path` (đánh dấu bằng route option `module.SecretPath()`), hoặc thay segment cuối của `/files/` bằng `[redacted]`.
- Effort: XS
- Breaking change: No
- Verification: test AccessLog cho `/api/v1/files/x.y` → log không chứa `x.y`.

### [SEC-09] `audit_append` / `publish_event` / `enqueue_job` vẫn chạy khi plugin disabled/tripped/failed
- Severity: Low
- Priority: P2
- Confidence: Medium
- Status: Confirmed (theo `plugin-access-matrix.md` §2; chưa đọc lại SQL từng hàm)
- File: `docs/architecture/plugin-access-matrix.md` · Lines: 85-95 · Component: core_api gate
- Evidence: bảng trạng thái: `tripped | … | audit_append, publish_event, enqueue_job: OK`; ghi chú "tiền tố + allowlist đã duyệt; không kiểm active".
- Root cause: giữ "nghĩa vụ dữ liệu" cho plugin không active.
- Impact: plugin bị ngắt cầu dao vì hành vi bất thường vẫn ghi audit, phát event, xếp job (job lõi xử lý) qua pool riêng nếu còn goroutine chạy. Không phải leo thang quyền, nhưng làm yếu ý nghĩa của "tripped".
- Recommendation: `publish_event`/`enqueue_job` kiểm `state='active' AND enabled`; giữ `audit_append` (nhưng đánh dấu trạng thái plugin trong entry). Nếu đây là chủ ý, ghi vào DECISIONS.
- Effort: S
- Breaking change: Unknown
- Verification: mở rộng `TestPR05_LifecycleMatrix` cho tripped → 42501 ở publish/enqueue.

### [SEC-10] MCP: `ReadOnly` là tự khai, kết quả tool chuyển nguyên văn dữ liệu người dùng cho AI agent
- Severity: Low
- Priority: P3
- Confidence: Medium
- Status: Confirmed (thiết kế)
- File: `go/internal/core/mcp/mcp.go` · Lines: 132-134, 200-207 · Component: MCP
- Evidence: `if !tool.ReadOnly || tool.Permission == "" …` — chỉ kiểm cờ do module đặt (`module/ext.go:39-45`); nội dung `TextContent{Text: string(data)}` trả thẳng dữ liệu nghiệp vụ.
- Root cause: chưa có contract xác nhận cho write-tool (đã ghi trong comment).
- Impact: module khai `ReadOnly` nhưng ghi dữ liệu sẽ cho AI agent (với token người dùng) thực hiện thay đổi mà không có bước xác nhận; dữ liệu do người khác nhập (tên, mô tả) có thể chứa chỉ dẫn prompt injection gián tiếp tới agent.
- Recommendation: thực thi read-only kỹ thuật: chạy `Call` trong transaction `READ ONLY` (nếu tool dùng `Deps.DB`) hoặc context đánh dấu read-only khiến `module.Write` từ chối; tài liệu cho người dùng MCP về nguồn dữ liệu không tin cậy; cân nhắc rate limit riêng cho `/mcp`.
- Effort: M
- Breaking change: No
- Verification: test tool `ReadOnly:true` gọi `module.Write` → lỗi.

### [SEC-11] Tài liệu SECURITY-REVIEW không phủ các bề mặt mới (human_tx, MCP, rotate-keys, storage, integrations)
- Severity: Info · Priority: P2 · Confidence: High · Status: Confirmed
- File: `docs/SECURITY-REVIEW.md` · Lines: 1 ("2026-12-11") · Component: security docs
- Evidence: review G3 ngày 2026-12-11; các tính năng trên vào sau (migration `202612290503/504`, `go/webkit/rotate.go`, `core/mcp`). Review ngoài (`review-ext/*`) cũng dừng trước human_tx.
- Recommendation: cập nhật threat model ngắn (bảng trust boundary ở mục 6 dưới đây có thể làm khung), ghi rõ mục "chấp nhận rủi ro". Effort: S · Breaking: No · Verification: tài liệu có mục cho từng bề mặt.

### [SEC-12] Image `kubeconform` trong CI không ghim tag/digest
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed
- File: `.github/workflows/ci.yml` · Lines: 96 · Evidence: `docker run --rm … ghcr.io/yannh/kubeconform -strict …` (không tag). Mọi action và service image khác đều ghim SHA/digest.
- Recommendation: ghim `@sha256:`. Effort: XS · Breaking: No · Verification: grep CI không còn image không digest.

### [SEC-13] NetworkPolicy egress mặc định cho Postgres/Redis là `10.0.0.0/8`
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed
- File: `deploy/helm/webkit/values.yaml` · Lines: 209-221 · Evidence: `postgres: cidrs: [10.0.0.0/8]`, `redis: cidrs: [10.0.0.0/8]`.
- Impact: pod bị chiếm mở được kết nối 5432/6379 tới mọi máy trong 10/8. Recommendation: `NOTES.txt`/check-chart cảnh báo khi giữ mặc định; ví dụ dùng CIDR /32 hoặc podSelector. Effort: XS · Breaking: No.

## 5. Bản đồ trust boundary (tóm tắt)

| Ranh giới | Từ → Tới | Kiểm soát chính | Ghi chú |
|---|---|---|---|
| Internet → SPA/API | Trình duyệt → ingress → app | TLS, CSP, NoCORS, Origin+CSRF, `__Host-` cookie, rate limit fail-closed | `trusted_proxies` mặc định dải private (M7 đã sửa) |
| Machine → API | API token / SA token | hash token, giao quyền token trong `Check`, cấm `/auth` `/me` | token super admin vẫn bị giới hạn bởi token perms |
| IdP → app | OIDC, BCL, SCIM | PKCE S256, iss/azp/aud, jti một lần, SCIM giới hạn nguồn + rate 300/phút/token | còn thiếu cột `source` cho groups (K1 M4 "một phần") |
| AI agent → MCP | user API token | read-only tool, schema chặt, audit mỗi call | SEC-10 |
| Core → DB | app role (không DDL), migrate role riêng, privacy role | verify-full TLS ở production | |
| Plugin (in-process) → core | Go `Deps`, DB role `webkit_plugin_<id>`, core_api `SECURITY DEFINER` | approval (git/UI), pluginlint, egress allowlist, secrets khai báo | không phải sandbox (đã ghi); SEC-02, SEC-09 |
| Plugin → human session | `human_tx` proof gắn txid | SQL kiểm lại quyền/phiên/elevation trong cùng tx | thử nghiệm, chưa kế thừa scope cha (fail-closed) |
| Ops → secrets | K8s Secret → env | map từng key, không envFrom, migrate URL tách | SEC-03, SEC-04 |
| Prod → staging | `anonymize-copy` | từ chối production | SEC-01, SEC-06 |
| CI → artefact | GitHub Actions | SHA-pin, scanners, cosign/SBOM theo tag | SEC-05, SEC-12 |

## 6. Trạng thái các mục review trước (kiểm mẫu)

| Mục | Kết luận kiểm lại | Bằng chứng |
|---|---|---|
| SECREV H1 (envFrom) | Đã sửa | không còn `envFrom` trong `templates/*.yaml`; `values.yaml:150-175` |
| SECREV H2 (token trong job) | Đã sửa | `jobs/redact.go:10` ẩn `notify.send_email`; seal bằng `WEBKIT_KEYS_JOB_SEAL`/HKDF (`defaults.go:181-222`) |
| SECREV M1 (idempotency lưu secret) | Đã sửa cho route lõi | `idempotency.go:302-317`; còn SEC-07 cho route module |
| SECREV M7 (trusted_proxies) | Đã sửa | `values.yaml:400-408` |
| SECREV L1 (page token prod) | Đã sửa một phần | bắt buộc ở production (`config.go:529-532`), nhưng không kiểm độ mạnh (SEC-04) |
| SECREV L4 (webauthn challenge) | Đã sửa | `auth/login.go:354` xoá `webauthn_login` |
| SECREV L8 (BCL jti) | Đã sửa | `sso/sso.go:781-794` |
| EXT M7 (anonymize xoá credential) | Đã sửa cho từng user; **chưa** cho bản copy | `privacy.sql:114-125` vs SEC-01 |
| EXT M4 / SECREV H4 (SCIM nguồn) | Một phần (như tài liệu ghi) | `SECURITY-REVIEW.md:164` |

## 7. Đề xuất điểm hạng mục: 8/10

- Lý do đạt: secure-by-default thật sự (fail-closed env, secret ngoài yaml, TLS bắt buộc), auth/authz được review nhiều vòng với test hồi quy theo mã review, migration `SECURITY DEFINER` kỷ luật, plugin có nhiều lớp (DB role, approval, lint, egress), supply chain CI ở mức cao, tài liệu nêu rõ giới hạn (in-process không phải sandbox).
- Lý do trừ: PRIV-06 thực chất chưa đạt (SEC-01, High); quản lý khoá có lệch tài liệu và một khoá gốc yếu/đa dụng (SEC-03, SEC-04); một lỗ namespace giữa plugin (SEC-02); quy trình cho phép bypass gate (SEC-05).
- Confidence: Medium-High (đọc mã trọng tâm, không chạy test).
- Điều kiện nâng lên 9: sửa SEC-01 kèm test phủ bảng, SEC-02, SEC-04, sửa runbook SEC-03, bật branch protection (SEC-05), cập nhật threat model (SEC-11).

## 8. Checklist hardening theo ưu tiên

1. **P0** — Viết lại `AnonymizeCopy`: xoá credential/MFA/recovery/one-time links/known devices/scim tokens/idempotency/import rows/export chunks/notifications, thu hồi API token, ẩn `identities`, gọi `AnonymizeProvider` cho mọi user; test "mọi bảng core đã phân loại" (SEC-01).
2. **P1** — Bật branch protection `master` (required checks + Code Owners + không bypass); thêm CODEOWNER thứ hai (SEC-05).
3. **P1** — Chặn va chạm env plugin (`_DB_PASSWORD`/`_DB_URL`, id-prefix) (SEC-02).
4. **P1** — Bắt buộc `WEBKIT_KEYS_PAGE_TOKEN` ≥32 byte ở production; tách khoá download (SEC-04).
5. **P1** — Sửa runbook §2.2: PAGE_TOKEN không phải keyring; cảnh báo recovery code khi gỡ khoá TOTP; mô tả `AUDIT_HMAC_PREVIOUS`; lưu version cho recovery code để `rotate-keys --dry-run` báo được (SEC-03).
6. **P2** — Áp guard TLS/khoá cho `staging` (SEC-06).
7. **P2** — Route option để module/plugin loại response khỏi idempotency store (SEC-07).
8. **P2** — Redact token trong access log cho `/files/{token}` (SEC-08).
9. **P2** — Gate `publish_event`/`enqueue_job` theo trạng thái active hoặc ghi quyết định (SEC-09).
10. **P2** — Cập nhật SECURITY-REVIEW / threat model cho human_tx, MCP, storage, integrations, rotate-keys (SEC-11).
11. **P3** — Ép read-only kỹ thuật cho MCP tool; rate limit riêng `/mcp` (SEC-10).
12. **P3** — Ghim digest `kubeconform`; thu hẹp CIDR egress mặc định (SEC-12, SEC-13).

## 9. Những gì chưa xác minh được

- Cấu hình GitHub branch protection / required reviews (SEC-05) — cần `gh api`, ngoài phạm vi lệnh được phép.
- Nội dung SQL từng hàm `audit_append`/`publish_event`/`enqueue_job` về kiểm trạng thái (SEC-09 dựa trên tài liệu ma trận).
- Hành vi runtime của OIDC/SCIM, WebAuthn (user verification "preferred" mặc định của thư viện) và các test `TestSECREV_*` — không chạy test.
- Mức entropy thực của `WEBKIT_KEYS_PAGE_TOKEN` ở các môi trường đã triển khai (SEC-04 là điều kiện).
- Liệu có module/plugin nào hiện cấp secret qua POST (SEC-07) — trong repo chỉ có `inventory`, chưa thấy.
