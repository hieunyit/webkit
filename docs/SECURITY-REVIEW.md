# Security review (G3), 2026-12-11

Phạm vi: go/internal/core, go/platform, go/webkit, web/, deploy/helm. Đối chiếu với docs/spec.md mục 6 "Chuẩn bảo mật bắt buộc" (SEC-xx, đến hết 6.1) và tab Chuẩn API mục 6 (Lỗi) đến bảng giới hạn tốc độ ở mục 7.
Chỉ đọc code. Có một lần truy vấn quyền trên DB test sẵn có (webkit_f3). Không sửa code.
Review logic và luồng, không review cách viết SQL (đang chuyển sang sqlc). Số dòng tính tại thời điểm review; các file đang được sửa song song có thể lệch vài dòng.

Tổng: Critical 0, High 4, Medium 7, Low 8.

## High

### H1. Helm đưa URL DB của role migrate (DDL) vào pod app
- Trạng thái: ĐÃ SỬA (G7a). Bỏ envFrom, map từng key (secrets.appKeys); URL migrate nằm ở Secret riêng secrets.migrateSecret, chỉ Job migrate và CronJob partitions đọc. CI và deploy/helm/check-secrev.sh bắt cả envFrom.
- Vị trí: deploy/helm/webkit/templates/deployment.yaml:84-86 (`envFrom: secretRef: existingSecret`) và values.yaml:116-121 (cùng secret `webkit-secrets` chứa `WEBKIT_DB_MIGRATE_URL`). Comment ở deployment.yaml:79 nói biến này "intentionally NOT given", nhưng `envFrom` nạp mọi key của secret.
- Kịch bản: kẻ tấn công có RCE, SSRF tới /proc hoặc đọc được env của pod app sẽ lấy được thông tin đăng nhập role migrate. Role này là owner của schema, nên có DDL và có UPDATE/DELETE/TRUNCATE trên audit_events. Như vậy SEC-14 (app không có DDL) và tính chỉ-ghi-thêm của audit (AUD-07) đều mất tác dụng.
- Sửa: bỏ `envFrom`. Chỉ map tường minh các key app cần (`WEBKIT_DB_URL`, `WEBKIT_KEYS_*`, `WEBKIT_SMTP_URL`...). Hoặc tách URL migrate sang một Secret riêng, chỉ Job migrate và CronJob partitions được mount.
- Độ chắc chắn: đã xác minh bằng đọc template và values.

### H2. Link dùng một lần (reset, mời, kích hoạt lại MFA, đổi email) lưu dạng rõ trong core.jobs và đọc được qua API
- Trạng thái: ĐÃ SỬA (G7a). Payload job chỉ còn to/template/sealed (AES-GCM; từ G7c dùng khoá riêng WEBKIT_KEYS_JOB_SEAL, nếu chưa đặt thì dẫn xuất HKDF nhãn `job-seal` từ WEBKIT_KEYS_TOTP; payload cũ mã hoá trực tiếp bằng TOTP vẫn mở được, test TestSECREV_G7c_JobSealKey); worker giải mã khi gửi. GET /jobs ẩn payload của notify.send_email. Job cũ trước khi nâng cấp còn payload rõ cần được dọn (TTL 30 ngày).
- Vị trí: go/webkit/defaults.go:113-133 (`queuedMailer.Send` đưa `data["link"]` và `BodyText` có token vào payload job notify.send_email). go/internal/core/jobs/http.go:72-96 (`Get` trả `payload`). jobs.go:674-675 (`GET /jobs` cho system:manage, `GET /jobs/{id}` cho người tạo hoặc system:manage). jobs.go:507 (job chỉ bị xoá sau 30 ngày).
- Kịch bản:
  - Một admin chỉ có system:manage (không phải super admin) mở `GET /jobs?kind=notify.send_email`. Từ đó đọc được link mời của các lời mời đang chờ, kể cả lời mời gán super admin (iam/users.go:388-397). Admin này nhận lời mời (AuthCardShell /invite), tự đặt mật khẩu và đăng ký MFA của mình, rồi trở thành super admin.
  - Cách tương tự: gọi `POST /auth/password-reset-requests` cho một user bất kỳ, sau đó đọc link reset trong job. Với user không có MFA, cách này chiếm được tài khoản ngay.
  - Ai đọc được DB cũng thấy token dạng rõ, trái với AUTH-06/AUTH-15 (chỉ lưu hash) và SEC-11.
- Sửa: không đưa token vào payload job. Có hai cách: lưu `ciphertext` mã hoá bằng khoá ngoài DB rồi render khi gửi; hoặc gửi đồng bộ cho các email auth. Ngoài ra ẩn `payload` của notify.send_email trong API jobs, và xoá payload ngay khi job thành công.
- Độ chắc chắn: đã xác minh bằng đọc luồng (Enqueue ghi created_by = actor; payload được trả nguyên).

### H3. Thêm thành viên nhóm bỏ qua kiểm tra chống leo thang quyền (RBAC-04, IAM-09)
- Trạng thái: ĐÃ SỬA (G7c). iam/escalation.go: thêm thành viên (POST /groups/{id}/members) và `group_ids` khi mời (POST /users, :batchInvite) qua `checkGroupGrantable`: với mọi binding còn hạn của nhóm, người gọi phải có member:manage và mọi quyền của role tại đúng scope; tự thêm mình vào nhóm có binding bị chặn (self_action_forbidden); `group_ids` cần thêm group:manage; role super_admin trong nhóm bị chặn. SCIM do G7b xử lý. Test TestSECREV_H3_GroupMembershipAntiEscalation.
- Vị trí:
  - go/internal/core/iam/users.go:321-329 (`validateInviteInput` chỉ kiểm nhóm tồn tại) và :417-421 (insert `group_members`): người có user:manage gán được nhóm bất kỳ khi mời user.
  - go/internal/core/iam/groups.go:447-500 (`handleAddGroupMember`): không kiểm người gọi có giữ các quyền của role đang gắn với nhóm hay không, và không chặn tự thêm chính mình.
- Kịch bản:
  - User có custom role chứa group:manage tự thêm mình vào nhóm "Admins". Nhóm này có binding toàn hệ thống tới role chứa user:manage, role:manage, system:manage hoặc Owner. User đó nhận ngay các quyền này.
  - Với user:manage: mời một email khác của chính mình với `group_ids` là nhóm quản trị.
  - Trong khi đó, gán binding trực tiếp lại bị chặn chống leo thang (rbac/handlers.go:906-912). Đường qua nhóm là lối vòng.
- Sửa:
  - Khi thêm thành viên (cả manual, invite và SCIM), lấy các binding của nhóm. Với mỗi binding, yêu cầu người gọi qua `Check(member:manage, scope)` và `Check(p, scope)` cho mọi quyền của role.
  - Chặn tự thêm vào nhóm có binding.
  - Bắt `group_ids` khi mời phải qua cùng kiểm tra đó và cần thêm group:manage.
- Độ chắc chắn: đã xác minh bằng đọc luồng.

### H4. Token SCIM có quyền gần như toàn hệ thống
- Trạng thái: ĐÃ SỬA (G7b). SCIM từ chối sửa/vô hiệu super admin và thêm super admin vào nhóm; từ chối thêm thành viên vào nhóm có vai trò chứa quyền *:manage hoặc Owner; kiểm domain khi đổi userName; active=false và active=true đều gỡ binding và thành viên nhóm (IAM-03, có audit). Chưa làm: giới hạn theo nguồn (cột source cho groups/users). Test TestSECREV_H4_SCIMScope.
- Vị trí: go/internal/core/sso/scim.go:548-566 (`addMembers` vào nhóm bất kỳ, kể cả nhóm manual có binding quản trị), :250-290 (`applyUser` đổi email hoặc vô hiệu hoá user bất kỳ, kể cả super admin và tài khoản local không do SCIM cấp), :260-264 (đổi `userName` không kiểm `allowed_domains`), :265-283 (disable không gọi `checkNotLastSuperAdmin`, không gỡ binding và thành viên nhóm như IAM-03; `active=true` khôi phục nguyên quyền cũ, trái câu "kích hoạt lại không còn quyền nào").
- Kịch bản: lộ token SCIM (token sống 365 ngày, nằm ở cấu hình IdP). Kẻ tấn công thực hiện các bước sau:
  - `POST /scim/v2/Users` với email do mình kiểm soát (user được tạo ở trạng thái active, không có mật khẩu).
  - Gọi `POST /auth/password-reset-requests` để đặt mật khẩu cho user đó.
  - Đăng ký MFA của mình.
  - `PATCH /scim/v2/Groups/{admin_group}` để thêm user này vào nhóm quản trị.
  - Kết quả: có quyền quản trị (khi SSO không ở chế độ enforced).
  - Hoặc đơn giản: disable mọi super admin để khoá hệ thống.
- Sửa:
  - Giới hạn SCIM chỉ quản lý user có identity hoặc nguồn SCIM, và chỉ nhóm do SCIM tạo (thêm cột nguồn hoặc owner cho groups).
  - Không cho SCIM sửa super admin.
  - Áp dụng `disableUserTx` của IAM (gỡ binding, kiểm super admin cuối) cho `active=false`.
  - Kiểm domain khi đổi email.
- Độ chắc chắn: đã xác minh bằng đọc luồng.

## Medium

### M1. Bí mật nằm dạng rõ trong bảng idempotency 24 giờ
- Trạng thái: ĐÃ SỬA (G7a). Middleware idempotency không lưu response của route cấp bí mật hoặc response Cache-Control: no-store (retry sẽ chạy lại handler).
- Vị trí: go/platform/idempotency/idempotency.go:337-344 (lưu toàn bộ response body) và web/packages/webkit-core/src/api/client.ts:159 (SPA tự gắn Idempotency-Key cho mọi POST ngoài /auth/).
- Kịch bản: những response sau được lưu dạng rõ trong `core.idempotency_keys.response_body`:
  - `POST /me/api-tokens`, `/service-accounts/{id}/tokens`, `/scim-tokens`: chứa token gốc.
  - `POST /me/mfa-factors`: chứa secret TOTP và otpauth_uri.
  - `POST /me/recovery-codes:regenerate`: chứa mã khôi phục.

  Ai đọc được DB hoặc bản backup trong 24 giờ sẽ có token API và secret MFA. Điều này phá SEC-19 (secret TOTP mã hoá bằng khoá ngoài DB) và quy tắc chỉ lưu hash.
- Sửa: không cache response có `Cache-Control: no-store`, hoặc có danh sách route loại trừ. Nếu vẫn cần cache thì mã hoá body bằng khoá ngoài DB.
- Độ chắc chắn: đã xác minh bằng đọc luồng.

### M2. Dò mã MFA không giới hạn bằng cách đăng nhập lại
- Trạng thái: ĐÃ SỬA (G7b). Bộ đếm lỗi MFA theo user trong auth_throttle (scope mfa_user), 5 lần đầu miễn phí, sau đó trễ tăng dần 30 s đến 15 phút, kiểm ở VerifyMFA/ConfirmMFA, xoá khi MFA thành công. Chưa làm: cảnh báo SEC-27. Test TestSECREV_M2_MFAFailuresPerUser.
- Vị trí: go/internal/core/auth/login.go:99 (`Clear` bộ đếm acct_ip ngay khi mật khẩu đúng, trước bước MFA), session.go:200-210 (chỉ huỷ phiên chờ sau 5 lần sai), login.go:68 (giới hạn 20 lần đăng nhập/phút/IP).
- Kịch bản: kẻ có mật khẩu đăng nhập lại liên tục. Mỗi phiên chờ cho 5 lần đoán TOTP, tức khoảng 100 lần đoán/phút/IP. TOTP chấp nhận 3 bước thời gian, nên với khoảng 10 IP có thể dò trúng trong vài giờ. Không có bộ đếm lỗi MFA theo tài khoản.
- Sửa: thêm throttle MFA theo user_id (ví dụ trễ tăng dần và trần N lần/giờ), lưu trong auth_throttle. Không `Clear` acct_ip cho tới khi phiên chuyển sang active. Cảnh báo SEC-27 khi lỗi MFA tăng đột biến.
- Độ chắc chắn: đã xác minh bằng đọc luồng.

### M3. Đăng nhập SSO bỏ qua yêu cầu MFA bắt buộc cho admin (SEC-05) và bỏ qua cài đặt trên DB
- Trạng thái: ĐÃ SỬA (G7b). SSO và confirmLink dùng auth.MFARequiredFor (DB + super admin + admin); mfa_source=idp vẫn tin amr/acr theo SSO-07. Test TestSECREV_M3_*.
- Vị trí: go/internal/core/sso/sso.go:353-359 dùng `s.Cfg.MFARequired` (giá trị tĩnh từ yaml) thay vì `mfaRequiredFor` (cài đặt core.session trên DB, super admin, IsAdmin). Ngoài ra sso.go:461-504 (`confirmLink`): user chưa có MFA chỉ cần mật khẩu là được phiên active, không bị buộc đăng ký MFA.
- Kịch bản:
  - `policies.mfa_required=false` trong yaml. Admin có user:manage chưa đăng ký MFA đăng nhập qua SSO với `mfa_source=app` và nhận phiên active ở AAL1.
  - Nếu trang Hệ thống bật lại mfa_required trên DB, SSO vẫn không hỏi MFA.
- Sửa: dùng `s.mfaRequiredFor(ctx, u.id, super)` (export ra cho gói sso) ở cả hai chỗ. Trong `confirmLink`, chuyển sang `StateEnrollment` nếu chưa có factor và MFA là bắt buộc.
- Độ chắc chắn: đã xác minh bằng đọc luồng.

### M4. Lịch sử audit của nhóm và vai trò mở cho mọi user và mọi API token
- Trạng thái: ĐÃ SỬA (G7c). /groups/{id}/history cần audit:read hoặc group:manage, /roles/{id}/history cần audit:read hoặc role:manage (đều toàn hệ thống; OpenAPI x-permission đã đổi). Chỉ audit:read thấy ip, user_agent, actor_name, actor_email; quyền quản lý chỉ thấy nội dung thay đổi. Test TestSECREV_M4_HistoryAccessAndMasking.
- Vị trí: go/internal/core/audit/audit.go:645-646 (route `Authenticated`, perm ""), http.go:288-312 (`scopeAccess{Global:true}`), dynamic.go:259-265 (join audit_pii, trả về ip, user_agent, actor_name, actor_email).
- Kịch bản: một user thường, hoặc một API token không có quyền nào (giao quyền của token chỉ áp dụng trong Authz.Check, ở đây không gọi), gọi `GET /groups/{id}/history` hoặc `/roles/{id}/history`. Kết quả lộ IP, trình duyệt, email của admin và danh sách user được thêm hoặc gỡ. Trái AUD-06 (đọc audit cần audit:read), SEC-11 và PRIV-05.
- Sửa: yêu cầu `group:manage` hoặc `role:manage`, hoặc `audit:read`. Bỏ các cột PII nếu người gọi không có audit:read.
- Độ chắc chắn: đã xác minh bằng đọc luồng (OpenAPI cũng khai `x-permission: authenticated`).

### M5. Chống sửa audit yếu: partition đầu cho app quyền UPDATE/DELETE, và chuỗi hash không có khoá
- Trạng thái: ĐÃ SỬA (G7a phần quyền; G7c phần còn lại). Migration 202612111300 thêm core.audit_hash_epoch (app chỉ SELECT): từ seq epoch, `event_hash` là HMAC-SHA256 (WEBKIT_KEYS_AUDIT_HMAC) phủ mọi cột (kể cả reason, scope, request_id, batch_id, module, session_id_hash), sự kiện cũ vẫn kiểm bằng SHA-256 cũ. VerifyChain so bản ghi cuối với chain head (chain_head_mismatch khi mất đuôi) và trả head_seq/head_hash để neo ra SIEM/object lock (neo ngoài là việc vận hành, xem runbook 2.1). Test TestSECREV_M5_KeyedChainCoversAllColumnsAndHead.
- Vị trí:
  - go/internal/migrations/core/202612111100_audit_initial_partitions.sql:14 tạo 4 partition nhưng không REVOKE. Default privileges ở 202612010009_db_roles.sql:22 cấp UPDATE/DELETE cho webkit_app.
  - Đã kiểm trên DB webkit_f3: `audit_events_2026_12..2027_03` có ACL `webkit_app=arwd`.
  - Chỉ khi `EnsurePartitions` chạy lại (dynamic.go:41-45) thì quyền mới bị thu.
  - audit.go:165-193: `event_hash` là SHA-256 không khoá, không phủ reason, scope, request_id, batch_id.
  - audit.go:455-499: `VerifyChain` không đối chiếu bản ghi cuối với chain head.
- Kịch bản: kẻ có quyền app trên DB (SQLi, lộ URL DB app) sửa `changes` hoặc `action` trong partition tháng hiện tại, giữ nguyên `pii_digest` rồi tính lại SHA-256 cho đoạn chuỗi phía sau. Bộ kiểm tra vẫn báo hợp lệ. Xoá phần đuôi chuỗi cũng không bị phát hiện.
- Sửa:
  - Thêm REVOKE vào migration (hoặc gọi `EnsurePartitions` ngay trong Job migrate).
  - Đổi `event_hash` thành HMAC bằng WEBKIT_KEYS_AUDIT_HMAC và phủ mọi cột.
  - Trong Verify, so sánh `last_seq/last_hash` với chain head, và định kỳ neo hash ra ngoài (SIEM hoặc object lock).
- Độ chắc chắn: phần quyền đã xác minh trên DB; phần sửa chuỗi đã xác minh bằng đọc code.

### M6. system:manage chuyển hướng SMTP và lấy mật khẩu SMTP trong env
- Trạng thái: ĐÃ SỬA (G7c). Không lưu mật khẩu SMTP trong DB (SEC-06). notify.bindSMTPCredentials: username/password từ WEBKIT_SMTP_URL chỉ được dùng khi host, port (và username nếu setting có) trùng với URL env; khác thì gửi không xác thực. PATCH /settings đã đòi phiên elevated và ghi audit settings.update kèm host mới. Test TestSECREV_M6_SMTPCredentialsBoundToServer, TestSECREV_M6_SMTPChangeElevatedAndAudited.
- Vị trí: go/internal/core/notify/notify.go:345-356. Host lấy từ setting core.smtp, còn Username và Password lấy từ WEBKIT_SMTP_URL.
- Kịch bản: admin có system:manage (cần phiên nâng cấp) đặt `core.smtp.host` thành `mail.attacker.tld` với STARTTLS và chứng chỉ hợp lệ của kẻ tấn công. App sẽ AUTH bằng mật khẩu SMTP lấy từ Vault và gửi mọi email (kể cả link reset) tới máy chủ đó. Trái SEC-06 và SEC-25.
- Sửa: khi host trong setting khác host trong WEBKIT_SMTP_URL thì không gửi credential từ env. Hoặc chỉ cho chọn host trong một allowlist cấu hình qua yaml hoặc Helm.
- Độ chắc chắn: đã xác minh bằng đọc luồng (NetworkPolicy egress có thể giảm thiểu nếu khai đúng).

### M7. Mặc định Helm `trusted_proxies: []` sau ingress làm throttle theo IP thành toàn cục
- Trạng thái: ĐÃ SỬA (G7a). Helm mặc định trusted_proxies = dải private; helm fail khi ingress bật mà danh sách trống; app cảnh báo khi khởi động trong cluster mà danh sách trống.
- Vị trí: deploy/helm/webkit/values.yaml:235. go/internal/core/auth/middleware.go:51-82 (ClientIP), login.go:68-77.
- Kịch bản: sau ingress, mọi client đều có IP của pod ingress.
  - Giới hạn 20 lần đăng nhập/phút/IP trở thành 20 lần/phút cho toàn hệ thống, nên chỉ một người cũng làm nghẽn đăng nhập của tất cả.
  - Trễ tăng dần theo (email, IP) trở thành theo email. Kẻ tấn công nhập sai liên tục cho email nạn nhân và khoá nạn nhân tới 15 phút mỗi lần, trái AUTH-04 (không khoá cứng).
- Sửa: đặt mặc định là CIDR của ingress controller, và để kiểm tra cấu hình (config validation) báo lỗi khi `ingress.enabled=true` mà danh sách trống.
- Độ chắc chắn: đã xác minh bằng đọc luồng (phụ thuộc cách triển khai).

## Low

- L1 [ĐÃ SỬA G7c: config.Validate từ chối khởi động khi app.deploy_env=production mà thiếu WEBKIT_KEYS_PAGE_TOKEN; test TestSECREV_L1_PageTokenKeyRequiredInProduction]. go/platform/pagination/offset.go:28-33, rbac/component.go:148, iam/component.go:191: thiếu `WEBKIT_KEYS_PAGE_TOKEN` thì dùng khoá hằng `webkit-<module>-page-key`, nên giả mạo được page token. Ảnh hưởng thấp vì giá trị trong token đều được bind tham số và vẫn lọc theo scope. Sửa: bắt buộc biến này khi chạy production. Đã xác minh.
- L2 [ĐÃ SỬA G7c: PATCH role-binding chạy lại vòng chống leo thang như lúc tạo; test TestSECREV_L2_PatchBindingAntiEscalation]. go/internal/core/rbac/handlers.go:1014-1036 (PATCH role-binding): chỉ kiểm member:manage. Có thể bỏ hạn (`expires_at=null`) của binding mang quyền mà người gọi không có. Kiểm tra tự sửa chỉ so subject trực tiếp, nên binding của nhóm mà mình là thành viên vẫn sửa được. Sửa: chạy lại vòng chống leo thang như lúc tạo binding. Đã xác minh.
- L3 [ĐÃ SỬA G5: apierr.Public chỉ giữ code + detail 4xx; lỗi gốc vào log kèm id; test TestSECREV_L3_JobErrorsDoNotLeakDriverText]. go/internal/core/dataio/dataio.go:199,244,282,362 và jobs/jobs.go:313: `err.Error()` thô (có thể chứa tên bảng hoặc constraint của Postgres) bị ghi vào `last_error` và trả cho user, trái SEC-10. Sửa: chỉ lưu mã lỗi, log chi tiết kèm request_id. Đã xác minh.
- L4 [ĐÃ SỬA G7b, TestSECREV_L4_WebAuthnChallengeCleared]. go/internal/core/auth/handlers.go:201-206 và login.go:362: challenge WebAuthn dùng cho reauth nằm trong `pending` và không bị xoá sau khi dùng. Với authenticator có signCount=0, một assertion bị bắt được có thể dùng lại để mở phiên nâng cấp. Sửa: xoá `webauthn_login` sau khi Verify. Mới là nghi ngờ.
- L5 [ĐÃ SỬA G5: SearchUsers chỉ so và xếp hạng theo email khi with_email; test TestSECREV_L5_EmailNotMatchedWithoutPermission]. go/internal/core/search/search.go:176-182: user chỉ có user:read không thấy email nhưng vẫn dò được email qua `email ILIKE` (oracle từng ký tự). Sửa: chỉ match email khi `canSeeEmail`. Đã xác minh.
- L6 [ĐÃ SỬA G5: migration 202612111450 lưu token_restriction (quyền + scope) vào imports/exports, job áp lại qua auth.WithToken; test TestSECREV_L6_JobKeepsAPITokenRestriction]. go/internal/core/dataio/dataio.go:166: job import và export chạy với `Actor{ID: created_by}` mà không mang hạn chế của API token tạo ra nó. Các kiểm tra theo dòng và scope của kind dùng toàn quyền user. Sửa: lưu permissions và scope của token vào bản ghi import, rồi áp lại khi chạy job. Mới là nghi ngờ (tuỳ kind).
- L7 [ĐÃ SỬA G7b, TestSECREV_L7_ChangePasswordThrottled]. go/internal/core/auth/login.go:424-452 (`PUT /me/password`): không throttle việc thử `current_password` và không cần phiên nâng cấp. Phiên bị chiếm có thể dò mật khẩu ở tốc độ API rồi đổi mật khẩu, khoá chủ tài khoản ra ngoài. Sửa: dùng Hit theo user như reauth. Đã xác minh.
- L8 [ĐÃ SỬA G7b: bucket theo IP, jti dùng một lần; chưa bắt buộc ip_ranges. Test TestSSO09 (đoạn replay, nhãn TestSECREV_L8)]. go/internal/core/sso/sso.go:550-557: back-channel logout dùng chung một bucket `sso_bcl/all` 60 lần/phút. Khi `ip_ranges` trống, ai cũng làm cạn bucket này để chặn đăng xuất từ IdP. Không có chống phát lại theo `jti`. Sửa: bucket theo IP, bắt buộc `ip_ranges` hoặc kiểm chữ ký trước khi đếm, lưu jti. Đã xác minh.

## Đã kiểm và không thấy lỗi đáng kể
- Cookie `__Host-`, HttpOnly, Secure, Lax. CSRF theo HMAC của phiên cộng kiểm Origin. Từ chối gửi đồng thời cookie và Bearer.
- Đăng nhập: thời gian Argon2 bằng nhau với email không tồn tại, `account_locked` chỉ trả sau khi mật khẩu đúng. Đổi ID phiên sau MFA. TOTP chống phát lại bằng last_used_step.
- OIDC: PKCE S256, state và nonce trong cookie mã hoá AES-GCM, kiểm iss theo RFC 9207, chỉ nhận RS256/ES256/PS256, kiểm azp, iat, aud. `SafeReturnTo` chặn `//`, `\` và scheme.
- Search, filter, keyset: identifier lấy từ allowlist, giá trị luôn bind tham số. Không thấy SQL injection.
- CSV: có `EscapeCell`, giới hạn 10 MB và 5.000 dòng. Xuất file có `Content-Disposition: attachment`, chỉ người tạo tải được.
- Lỗi 5xx không lộ chi tiết. Recover không trả stack trace.
- Web: không có `dangerouslySetInnerHTML`. localStorage chỉ giữ tuỳ chọn giao diện. return_to được kiểm `/` nhưng không phải `//`.
- Helm: runAsNonRoot, readOnlyRootFilesystem, drop ALL, seccomp RuntimeDefault, automountServiceAccountToken=false cho Job.

## G7c: định tuyến AnyScope
- 17 route rời knownGaps (xpermission_test): role-bindings x4, service-accounts x9, audit-events x2, audit-actions, groups/{id}/members. Router dùng `module.AnyScope(module.AnyScopeAll)`: pass khi actor có MỘT trong các quyền của Require ở toàn hệ thống hoặc ở bất kỳ scope nào (OR; handler vẫn kiểm đúng scope). Authz tuỳ biến không có HasAnyScopePermission thì không chặn sớm (handler vẫn chặn). Test TestSECREV_AnyScope (testkit) và TestSECREV_AnyScope_RoleBindingsServiceAccountsMembers (iam).
- Lưu ý hành vi: GET /role-bindings với subject_id là chính mình trước đây ai cũng gọi được; nay cần member:manage ở đâu đó (UI chỉ dùng ở trang quản trị). GET /groups/{id}/members đổi x-permission thành [group:manage, member:manage].

## Đánh giá ngoài (K1, 2026-12-11)
Chi tiết và bằng chứng ở docs/internal/review-ext/K1.md. Đánh giá gốc ở docs/internal/review-ext/EXTERNAL.md.

| Mục | Kết luận | Đã sửa | Test |
|---|---|---|---|
| C1 | ĐÚNG | Tạo hoặc sửa custom role chỉ được dùng quyền người gọi đang giữ toàn hệ thống. Không sửa role đang gán cho chính mình, kể cả gán qua nhóm. Không thêm quyền is_global_only vào role đang có binding theo phạm vi. | TestEXT_C1_RoleAntiEscalation |
| H1 | ĐÚNG | Ánh xạ nhóm IdP dùng luật chống leo thang của nhóm. Người gọi đã liên kết với chính IdP đó thì không được ánh xạ. | TestEXT_H1_MappingAntiEscalation |
| H2 | ĐÚNG | Host SMTP chỉ được là host của WEBKIT_SMTP_URL hoặc nằm trong smtp.allowed_hosts. Chặn lúc dial: loopback, link-local và metadata. Dải private vẫn cho phép vì spec dùng "SMTP nội bộ". Kiểm SEC-26 trên mọi lần gửi, gồm cả link trong nội dung. PUT /email-templates cần phiên nâng cấp và ghi audit. | TestEXT_H2_* |
| H3 | ĐÚNG | PATCH thành viên nhóm chạy checkGroupGrantable. Thành viên đã hết hạn trả 404, không gia hạn được. | TestEXT_H3_PatchGroupMemberAntiEscalation |
| M1 | ĐÚNG | X-Forwarded-For được ghép từ tất cả các dòng header. | TestEXT_M1_XFFMultipleHeaderLines |
| M2/M3 | ĐÚNG | Gỡ super admin cần một super admin khác đang ở phiên nâng cấp. :resetMfa cho super admin chỉ do super admin khác thực hiện, không tự reset cho mình. | TestEXT_M2_*, TestEXT_M3_* |
| M4 | MỘT PHẦN | SCIM chỉ quản lý user do SCIM tạo hoặc đã liên kết IdP. Không đụng tới user đã ẩn danh hoá. Không thêm thành viên vào nhóm có quyền audit:*. Migration 202612111800 bổ sung lại cờ scim_managed. Còn thiếu: cột source cho groups. | TestEXT_M4_SCIMSourceScope |
| M5 | ĐÚNG | confirmLink gọi MFAGate và kiểm user còn active. | TestEXT_M5_ConfirmLinkGateAndStatus |
| M6 | ĐÚNG | Khi commit (cả HTTP lẫn job), kiểm lại quyền, trạng thái user và token. | TestEXT_M6_CommitRechecksAuthority |
| M7 | ĐÚNG | Ẩn danh hoá xoá credential, MFA, recovery code, link dùng một lần và thu hồi token. :enable từ chối user đã ẩn danh hoá. | TestEXT_M7_* |
| M8 | SAI | Spec mục 8.1 đặt mặc định tamper_evidence là none. Helm và config đã khớp. | |
| M9 | ĐÚNG | Escape `%`, `_` và `\` trong ILIKE ở các truy vấn IAM. | TestEXT_M9_DirectoryWildcardsEscaped |
| W6 | ĐÚNG | Sau lỗi 23505, tra conflicting_id trên pool vì tx đã abort (rbac, iam, inventory). | TestEXT_W6_* |

### Vòng 2 (K1)
| Mục | Kết luận | Đã sửa | Test |
|---|---|---|---|
| R2-S1 | ĐÚNG | Khoá, vô hiệu hoá hoặc hẹn vô hiệu hoá một super admin: chỉ super admin khác làm được, không áp cho chính mình. | TestEXT2_S1_SuperAdminLockDisableGuard |
| R2-S2 | ĐÚNG | Không được tự gia hạn binding mà mình đang hưởng qua nhóm. | TestEXT2_S2_NoSelfExtendViaGroup |
| R2-S3 | MỘT PHẦN | POST /roles và PATCH /roles (khi đổi permissions) cần phiên nâng cấp. Mục này siết thêm, bảng API của spec chưa ghi. Khi thay đổi quyền quản trị của role thì huỷ phiên của những người đang giữ role (AUTH-13). | TestEXT2_S3_RoleElevationAndSessionRevocation |
| R2-S4 | ĐÚNG | SCIM chỉ thêm user do SCIM cấp hoặc đã liên kết IdP, và user chưa ẩn danh hoá. Nhóm được thêm phải có toàn bộ binding nằm trong sso.scim_grantable_permissions (mặc định rỗng). | TestEXT2_S4_SCIMAddMembersScope |
| R2-S7 | ĐÚNG | Middleware auth không còn data race. CSRF chấp nhận token ký bằng khoá cũ khi xoay khoá. Escape ILIKE trong rbac và search. Search dùng quyền có thật thay cho user:read và group:read. | TestEXT2_S7_* |
