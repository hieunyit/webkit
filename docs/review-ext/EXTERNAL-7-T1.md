# EXTERNAL-7 - T1: kết luận

Kết luận dựa trên đọc code; test viết sau khi sửa, không chạy trên code cũ để thấy lỗi trước.

| Điểm | Kết luận | Bằng chứng | Cách sửa | Test |
|---|---|---|---|---|
| 2.1 lời mời kích hoạt user khoá, mở phiên khi SSO enforced | ĐÚNG | go/internal/core/auth/login.go:652 AcceptInvitation; auth/queries/users.sql UserActivate | UserActivate đòi `status='invited'`; SSO enforced trả `local_login_disabled` (trừ break-glass); khoá/vô hiệu hoá và lần đăng nhập SSO đầu huỷ lời mời | TestT_1_InvitationOnlyForInvitedUsers, TestT_1_FirstSSOLogin, TestT_1_LockVoidsLinks |
| 2.2 phiên của user không active, race khoá/đăng nhập | ĐÚNG | go/internal/core/auth/queries/sessions.sql:1,10; auth/session.go:104,169,209 | SessionInsert chỉ chèn khi user active và khoá dòng user; SessionGet trả status; xoay phiên đòi phiên cũ còn | TestT_1_SessionNeedsActiveUser, TestT_1_LoginRacingLock, TestT_1_ParallelLogins |
| 2.3 token khoá scope trả lời 'ở bất kỳ đâu' | ĐÚNG | go/internal/core/rbac/service.go:631,654,800 | tokenScopeReaches; fallback binding thô lọc theo quyền và scope của token (nhánh fallback chưa có test riêng) | TestT_1_TokenScopeAnywhere |
| 2.4 token service account dài hơn quyền người tạo | ĐÚNG phần thời hạn; CHẤP NHẬN phần khoá scope | go/internal/core/iam/service_accounts.go:502 handleCreateServiceAccountToken | tokenTermCap: vượt hạn quyền của người tạo là 422 out_of_range. Khoá scope: token là credential của service account (IAM-08), xem phương án 1 | TestT_1_ServiceAccountTokenTerm |
| 2.5 export/import không kiểm lại quyền | ĐÚNG | go/internal/core/dataio/dataio.go:912 recheckAuthority; dataio/http.go canReadImport, canReadExport | Job export và validate kiểm lại người tạo, token, quyền; đọc/tải/liệt kê cần quyền hiện tại; job của service account chạy đúng chủ thể | TestT_1_ExportRechecksAuthority, TestT_1_ServiceAccountExport, TestT_1_ExportDownloadNeedsPermission, TestT_1_ImportNeedsPermission |
| 2.6 tự liên kết SSO theo email | ĐÚNG | go/internal/core/sso/sso.go:295 mayLinkByEmail, :344, :418 | Chỉ user invited, hoặc active do SCIM quản lý và không phải super admin, chưa có mật khẩu/identity; kiểm lại dưới khoá | TestT_1_NoSilentLinkAfterMFAReset, TestT_1_FirstSSOLogin |
| 2.7 gỡ identity của super admin | ĐÚNG | go/internal/core/sso/admin.go:258 checkUnlinkTarget | Đích là super admin (mọi trạng thái, kể cả qua nhóm) thì người gọi phải là super admin đang active | TestT_1_UnlinkSuperAdminGuard |
| 2.8 trusted proxy: IP đơn, IPv4-mapped | ĐÚNG | go/internal/platform/middleware/middleware.go:113,129,146; go/internal/core/auth/component.go; sso/config.go:134 | ParseTrustedProxies, AddrIn, ResolveClientIP dùng chung cho auth, log, rate limit, back-channel logout | TestT_1_TrustedProxies, TestT_1_BackchannelIPMapped |
| 2.9a idempotency trước phân quyền, thiếu token id | ĐÚNG | go/webkit/router.go:122,127; go/webkit/serve.go:119; go/platform/idempotency/idempotency.go defaultCallerKey | Middleware nằm trong guard của route; khoá gồm hash của Authorization | TestT_1_ReplayIsBehindTheGuard, TestT_1_TokenIdentityInKey |
| 2.9b race MFA, xoá factor cuối | ĐÚNG | go/internal/core/auth/session.go:261 TakeMFAAttempt; auth/mfa.go:167 | Giữ lượt bằng UPDATE có điều kiện trước khi kiểm mã; DeleteFactor khoá dòng user | TestT_1_ParallelMFAGuesses, TestT_1_LastFactorRace, TestT_1_ConfirmLinkParallelGuesses |
| 2.9c ResetPassword / ConfirmEmailChange | ĐÚNG | go/internal/core/auth/login.go:577,752; auth/session.go:239 | Đòi user active; khoá, vô hiệu hoá, reset MFA, SCIM disable huỷ mọi link | TestT_1_OneTimeLinksAndStatus, TestT_1_LockVoidsLinks, TestT_1_SCIMDeactivateVoidsLinks |
| 2.9d gán super_admin | ĐÚNG | go/internal/core/rbac/handlers.go handleCreateBinding; iam/users.go (lời mời) | Chỉ super admin là người dùng mới gán được | TestT_1_OnlySuperAdminGrantsSuperAdmin, TestT_1_InviteSuperAdmin |
| 2.9e admin role của nhóm không huỷ phiên | ĐÚNG | go/internal/core/rbac/handlers.go revokeSubjectSessions | Gán/gỡ admin role trên nhóm kết thúc phiên của thành viên hiện tại | TestT_1_GroupAdminRoleEndsSessions |
| 2.9f accept_amr/accept_acr | ĐÚNG | go/internal/core/sso/oidc.go:122 mfaSatisfied | Dùng danh sách của provider, không có thì dùng danh sách chung | TestT_1_ProviderMFAValues |
| 2.9g SCIM với nhóm local | ĐÚNG MỘT PHẦN | go/internal/core/sso/scim.go:732,757 | Đổi tên/xoá chỉ với nhóm `source='scim'`. Thêm thành viên trong scim_grantable_permissions là quyết định đã có, giữ nguyên | TestT_1_SCIMLeavesLocalGroups |
| 2.9h VerifyChain | ĐÚNG | go/internal/core/audit/audit.go:764,838 | Sửa đổi 12:56 đã đọc lại và giữ: snapshot REPEATABLE READ, chấp nhận khoá cũ. T1 chỉ sửa comment và viết test | TestT_1_VerifyChainKeyRotation, TestT_1_VerifyChainDuringWrites |
| 2.9i audit sso.provision | ĐÚNG | go/internal/core/sso/sso.go:410 | Tạo user, identity, phiên và audit trong một transaction | TestT_1_JITProvisionAudited |
| 4.4 goroutine gửi mail trong login.go | ĐÚNG | go/internal/core/auth/login.go:145 sendAlert | Xếp hàng đồng bộ, tối đa 5 s, lỗi được ghi log | TestT_1_AlertQueuedBeforeLoginReturns |
| 4.5 Argon2id, BlockedState/Fail | ĐÚNG | go/internal/core/auth/password.go:37; auth/throttle.go:73; auth/queries/throttle.sql | Giới hạn 2-4 phép băm, chờ tối đa 5 s rồi 503; giữ lượt bằng một UPSERT có điều kiện trước khi kiểm | TestT_1_PasswordSlots, TestT_1_ParallelPasswordGuesses, TestT_1_FactorConfirmedWhileLoginWaits |
| 4.6 idempotency kẹt khoá sau SIGKILL, đệm không giới hạn | ĐÚNG | go/platform/idempotency/idempotency.go leaseStore, keepLease, captureWriter | Lease 90 s có gia hạn và fencing; phản hồi trên 1 MiB được stream, gửi lại nhận 422 | TestT_1_DeadProcessFreesKey, TestT_1_SlowRequestKeepsKey, TestT_1_LeaseFencing, TestT_1_ResponseCap |

## Đánh đổi và phương án chưa làm

1. Token service account: có thể thêm trường scope tuỳ chọn khi tạo token. Đổi API công khai nên chưa làm.
2. Idempotency: sau SIGKILL, hoặc khi ghi kết quả thất bại, gửi lại sau 90 s sẽ chạy lại thao tác. Phát lại đi qua guard của route nhưng không qua kiểm tra theo đối tượng bên trong handler.
3. Khoá audit cũ còn trong WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS có thể dùng để giả mạo lịch sử; phải giữ bí mật như khoá hiện tại.
4. Thêm/bớt thành viên của nhóm có admin role chưa huỷ phiên của người đó.
5. platform/config vẫn tự phân tích trusted_proxies; địa chỉ mapped được chuẩn hoá khi so khớp.

## TestNTF01_MailpitPasswordResetRetryAndLink

Không phải hồi quy: RequestPasswordReset không đổi, test đạt 15/15 lần. Test không cô lập: job cũ đến hạn trong cùng DB làm lỗi dòng 83; lần chạy khác xoá hộp thư Mailpit chung làm lỗi dòng 114 hoặc 158. Cả hai đã tái hiện. Đề xuất: bỏ lệnh DELETE /messages và gọi ProcessOnce tới khi đúng jobID đã chạy.
