> Nguồn chuẩn duy nhất của webkit. Bản `.txt` cũ đã chuyển sang `docs/archive/spec-2026-12-12.txt` (OBSOLETE). Trích dẫn theo số mục/tiêu đề, không theo số dòng.

Bộ chuẩn khung
Bộ chuẩn khung web webkit
Dec 11, 2026 · @FCI SRE
1. Giới thiệu
Tài liệu này là bộ chuẩn chung cho mọi web quản trị nội bộ xây trên khung webkit. Nó gom vào một chỗ: khung gồm những tính năng gì, module nghiệp vụ cắm vào khung ra sao, giao diện, bảo mật, dữ liệu, cấu hình, chất lượng, phiên bản, và (ở tab Chuẩn API) toàn bộ quy ước API cùng danh mục endpoint lõi. Dự án đầu tiên dùng khung là Inventory tài nguyên hạ tầng; tài liệu đề xuất Inventory chỉ còn mô tả phần nghiệp vụ riêng và dẫn chiếu về đây.
Phạm vi
Áp dụng cho: mọi dự án dùng webkit, và chính repo webkit.
Không gồm: nghiệp vụ của từng dự án (loại tài nguyên, quy trình riêng). Những phần đó nằm trong tài liệu của dự án, nhưng phải tuân theo chuẩn ở đây.
Phiên bản chuẩn: bản này mô tả webkit 1.0. Chuẩn đổi theo cùng quy tắc phiên bản với khung (mục 10).
Mức yêu cầu
Các từ in hoa dùng theo nghĩa của RFC 2119:
Từ
Nghĩa
PHẢI / KHÔNG ĐƯỢC
Bắt buộc. CI hoặc khung kiểm tra được thì chặn tự động; không kiểm được thì chặn ở review
NÊN / KHÔNG NÊN
Mặc định đúng; làm khác phải ghi lý do trong ADR của dự án
CÓ THỂ
Tuỳ dự án
Thuật ngữ
Thuật ngữ
Nghĩa trong tài liệu này
Khung (webkit)
Phần dùng chung: lõi, nền tảng kỹ thuật, giao diện, công cụ. Phát hành có số phiên bản
Lõi
Các tính năng nền mọi dự án đều có: xác thực, user, phân quyền, audit, thông báo, job, cài đặt
Module
Một khối nghiệp vụ cắm vào khung qua hợp đồng Module (Go) và defineModule (frontend). Ví dụ: Inventory
Dự án
Một ứng dụng triển khai được: khung + một hoặc nhiều module + cấu hình
Phạm vi
Đối tượng do module định nghĩa để giới hạn nơi một vai trò có hiệu lực (vd. khách hàng trong Inventory). Khung không có cây tổ chức riêng; không có phạm vi nghĩa là toàn hệ thống
Binding
Gán một vai trò cho một chủ thể (user, nhóm, service account) trên toàn hệ thống hoặc trong một phạm vi do module định nghĩa, có thể kèm hạn
Permission
Quyền nguyên tử dạng đối_tượng:hành_động, ví dụ user:manage
Phiên nâng cấp
Khoảng 15 phút sau khi user nhập lại MFA, cho phép thao tác nhạy cảm
Slot
Điểm mở rộng có tên trên giao diện, nơi module chèn thành phần của mình
Mã tính năng
Mã như AUTH-03 ở mục 3, dùng để dẫn chiếu trong yêu cầu, test và changelog
2. Kiến trúc tổng thể
Mỗi dự án là một ứng dụng modular monolith: một binary Go phục vụ cả API lẫn file tĩnh của React, đóng gói thành một image. Backend KHÔNG ĐƯỢC giữ trạng thái trong bộ nhớ (trừ bộ đếm giới hạn tần suất của API thường), nên PHẢI chạy được từ 2 replica.

kiến trúc một dự án dùng webkit
Công nghệ chuẩn
Lớp
Chọn
Ghi chú
Backend
Go, router chi, pgx + sqlc, goose
SQL tường minh, dễ review phân quyền và audit
Frontend
React + TypeScript + Vite, SPA
Công cụ nội bộ, không cần SSR
UI
Tailwind + shadcn/ui (Radix), TanStack Table, Query, Router
Router khai báo bằng mã để module tự đăng ký route
Form
react-hook-form + zod
Schema zod sinh từ OpenAPI
Đa ngôn ngữ
i18next
Tiếng Việt mặc định, tiếng Anh
API
REST, OpenAPI 3.1 làm nguồn chân lý
oapi-codegen cho Go, openapi-typescript cho frontend
Database
PostgreSQL 16+ với ltree, pg_trgm
Mỗi module một schema
Việc nền
Bảng job trong Postgres (River hoặc tương đương)
Không thêm broker
Cache
Redis 7+ (bắt buộc, theo docs/adr/ADR-redis.md); PostgreSQL vẫn là nguồn dữ liệu gốc
Bộ đếm đăng nhập và MFA nằm trong Postgres
Email
SMTP nội bộ
Gửi qua hàng đợi job
Quan sát
Prometheus, log JSON (slog), OpenTelemetry
Khớp hạ tầng giám sát sẵn có
Triển khai
Kubernetes, Helm chart gốc của khung, Argo CD
Dự án chỉ cung cấp values
Thư viện bảo mật
coreos/go-oidc + golang.org/x/oauth2 (SSO), go-webauthn (passkey), golang.org/x/crypto/argon2, pquerna/otp (TOTP)
KHÔNG ĐƯỢC tự viết mã hoá, kiểm chữ ký token hay giao thức xác thực; chỉ dùng thư viện được duy trì rộng rãi
Dự án KHÔNG ĐƯỢC thay công nghệ trong bảng (ví dụ thêm broker, đổi ORM) mà không có ADR được người duy trì khung duyệt.
Các lớp và trách nhiệm
Lớp
Thuộc
Trách nhiệm
Giao diện khung
@org/webkit-*
App shell, trang chuẩn, mẫu trang, design system, gọi API, quyền phía giao diện
Middleware
webkit/go/platform
Mọi kiểm tra chung trước handler; module không tự viết lại
Lõi
webkit/go/core
Các tính năng ở mục 3, kèm API lõi ở tab Chuẩn API
Nền tảng kỹ thuật
webkit/go/platform
DB, migration, job, sự kiện, CSV, email, phân trang, lỗi, ETag, idempotency, quan sát
Module
Repo dự án
Nghiệp vụ; chỉ dùng khung qua hợp đồng ở mục 4
Cấu hình
Repo dự án
webkit.yaml, giá trị Helm, brand, seed (mục 8)
Cấu trúc repo dự án
my-app/├─ cmd/server/main.go          # webkit.New(cfg).Use(modules...).Run()├─ modules/&lt;tên&gt;/              # backend của từng module├─ web/src/main.tsx            # createApp({ modules, brand })├─ web/src/modules/&lt;tên&gt;/      # giao diện của từng module├─ api/&lt;tên&gt;.openapi.yaml      # spec của module; spec lõi lấy từ khung├─ brand/, seed/├─ webkit.yaml└─ deploy/values.yaml          # values cho Helm chart gốc
Repo dự án KHÔNG ĐƯỢC chứa bản sao mã của khung. Repo dự án được sinh bằng create-webkit-app.
3. Danh mục tính năng của khung
Đây là danh sách đầy đủ những gì khung cung cấp sẵn. Mỗi tính năng có một mã để dẫn chiếu trong yêu cầu, test và changelog. Cột cuối cho biết tính năng luôn có hay bật/tắt được bằng khoá trong webkit.yaml (mục 8). Tính năng mới thêm vào khung PHẢI có mã và dòng trong bảng này.
3.1 Xác thực và phiên (AUTH)
Mã
Tính năng
Quy định chính
Bật/tắt
AUTH-01
Đăng nhập hai bước
Email + mật khẩu, sau đó bước MFA riêng; sai thì chỉ báo chung &quot;Email hoặc mật khẩu không đúng&quot;
Luôn có
AUTH-02
MFA TOTP
RFC 6238; bắt đăng ký ở lần đăng nhập đầu; 10 mã khôi phục dùng một lần; secret mã hoá bằng khoá ngoài DB; chặn dùng lại mã trong cửa sổ 30 giây; nhiều thiết bị, không gỡ được thiết bị cuối
policies.mfa_required (mặc định bật)
AUTH-03
Chính sách mật khẩu
Argon2id m = 19 MiB, t = 2, p = 1, tham số nằm trong chuỗi hash; dài tối thiểu 8 khi user có MFA (khuyến nghị 15), 15 khi không có (SEC-05), tối đa ít nhất 64, cho phép Unicode; không ép ký tự đặc biệt, không ép đổi định kỳ; chặn khoảng 1 triệu mật khẩu phổ biến (bloom filter nhúng sẵn), tên hệ thống, email của chính user
Tham số chỉnh trên trang Hệ thống
AUTH-04
Chống dò mật khẩu và MFA
Trễ tăng dần theo cặp (tài khoản, IP), 20 lần/phút/IP; không tự khoá cứng tài khoản; sai MFA 5 lần thì huỷ phiên chờ; bộ đếm lưu trong Postgres
Luôn có
AUTH-05
Không lộ tài khoản
Sai email hay sai mật khẩu trả cùng lỗi, cùng thời gian (vẫn tính Argon2 trên hash giả); account_locked chỉ trả sau khi mật khẩu đúng
Luôn có
AUTH-06
Phiên phía server
DB chỉ giữ hash của ID; cookie __Host-, HttpOnly, Secure, SameSite=Lax; đổi ID khi qua MFA; nghỉ 30 phút, tuyệt đối 12 giờ; request có Background-Request: true không gia hạn
Thời hạn chỉnh được
AUTH-07
Phiên nâng cấp
Nhập lại MFA để được 15 phút làm thao tác nhạy cảm: đổi email, MFA, tạo token, reset MFA người khác, gán super admin, sửa cài đặt hệ thống; tối đa 5 lần/15 phút
Luôn có
AUTH-08
CSRF
Token cho mọi request ghi, kể cả các bước đăng nhập; kiểm tra Origin; không bật CORS
Luôn có
AUTH-09
Quên mật khẩu
Link một lần hạn 30 phút; luôn trả 202; đặt xong vẫn phải qua MFA; huỷ mọi phiên cũ
Luôn có
AUTH-10
Nhận lời mời
Link một lần hạn 72 giờ; đặt mật khẩu rồi đăng ký MFA
Luôn có
AUTH-11
Khôi phục khi mất MFA
Admin bấm &quot;Đặt lại MFA&quot; (cần phiên nâng cấp): mật khẩu và MFA cũ cùng bị vô hiệu, user nhận link kích hoạt hạn 24 giờ để đặt lại cả hai
Luôn có
AUTH-12
Cảnh báo thiết bị lạ
Email khi đăng nhập từ IP hoặc trình duyệt chưa từng thấy
Luôn có
AUTH-13
Thu hồi tức thì
Khoá, đổi mật khẩu, reset MFA, đổi vai trò quản trị thì huỷ mọi phiên của user ngay
Luôn có
AUTH-14
Lệnh khẩn cấp
CLI create-admin (super admin đầu tiên, nhận link kích hoạt, không có mật khẩu mặc định) và reset-mfa, chỉ chạy được từ trong cluster, có audit
Luôn có
AUTH-15
API token
Tiền tố theo dự án (&lt;prefix&gt;_), server chỉ lưu hash; token cá nhân hạn tối đa 90 ngày, của service account tối đa 365 ngày; quyền hiệu lực là phần giao giữa quyền ghi trên token và quyền hiện tại của chủ; không gọi được /auth và /me (trừ GET /me)
features.api_tokens
AUTH-16
Đăng nhập một lần (SSO)
OpenID Connect với IdP của công ty; ba chế độ tắt / tuỳ chọn / bắt buộc; liên kết tài khoản có sẵn, ánh xạ nhóm, đăng xuất từ IdP, SCIM; bảng identities(issuer, subject) có từ đầu. Chi tiết ở 3.13
sso.mode
AUTH-17
Passkey (WebAuthn)
Passkey hoặc khoá bảo mật FIDO2 làm yếu tố MFA chống phishing, dùng song song TOTP; NÊN bắt buộc cho super admin; mỗi user tối đa 10 thiết bị, không gỡ được yếu tố MFA cuối cùng
features.webauthn
3.2 User, nhóm, service account (IAM)
Mã
Tính năng
Quy định chính
Bật/tắt
IAM-01
Vòng đời user
invited → active → locked / disabled; không bao giờ xoá cứng để audit luôn trỏ được về người thực hiện
Luôn có
IAM-02
Mời user
Một hoặc nhiều (dán email hoặc CSV), gán sẵn nhóm và vai trò; gửi lại, thu hồi lời mời
Luôn có
IAM-03
Khoá và vô hiệu hoá
Khoá: huỷ phiên, token bị từ chối, quyền giữ nguyên. Vô hiệu hoá: huỷ phiên và token, xoá binding và thành viên nhóm (audit từng mục); hẹn ngày tự vô hiệu hoá; kích hoạt lại không còn quyền nào
Luôn có
IAM-04
Chuyển giao
Trước khi vô hiệu hoá, liệt kê thứ user đang sở hữu (service account, token, và mục của module qua hook) để chuyển cho người khác
Luôn có
IAM-05
Đổi email
Cần phiên nâng cấp; link xác nhận gửi email mới, báo cho email cũ; email là duy nhất trong user còn hoạt động
Luôn có
IAM-06
Quyền hiệu lực
Gộp quyền trực tiếp, qua nhóm và kế thừa theo phạm vi của module (nếu có); mỗi dòng ghi nguồn
Luôn có
IAM-07
Nhóm
Tập user để gán quyền một lần; thành viên có hạn; người có member:manage nhận email khi nhóm có quyền thêm người; chỉ người có group:manage được sửa thành viên
Luôn có
IAM-08
Service account
Có chủ là người thật, chỉ xác thực bằng token, được gán vai trò như user; chủ bị vô hiệu hoá thì hiện trong danh sách cần xử lý. Chống leo thang: sửa, vô hiệu hoá, đổi chủ, tạo hoặc thu hồi token của một service account cần member:manage ở mọi phạm vi mà service account đó có binding (binding toàn hệ thống thì cần member:manage toàn hệ thống), và token mới chỉ mang được quyền người tạo đang có ở các phạm vi đó. Vì vậy Owner của khách hàng A không tạo được token cho service account có quyền ở khách hàng B; danh sách service account chỉ trả những cái người gọi quản lý được
features.service_accounts
IAM-09
Ràng buộc an toàn
Không tự nâng quyền, không tự khoá hay vô hiệu hoá chính mình; luôn còn ít nhất 1 super admin hoạt động (cảnh báo khi dưới 2), kiểm tra trong cùng transaction; super admin chỉ gán trực tiếp cho user, toàn hệ thống, không có hạn
Luôn có
IAM-10
Danh bạ
Người không có user:manage vẫn tìm được người để gán quyền: phải gõ ít nhất 3 ký tự, nhận tối đa 20 kết quả rút gọn
Luôn có
IAM-11
Khoá tài khoản không dùng
User không đăng nhập quá N ngày (mặc định 90) bị khoá tự động, có email báo trước 7 ngày. Miễn trừ: tài khoản trong sso.break_glass_users, và super admin mà khoá sẽ làm không còn super admin nào hoạt động (kiểm trong cùng transaction như IAM-09); với các tài khoản này hệ thống cảnh báo thay vì khoá, và runbook yêu cầu đăng nhập thử tài khoản khẩn cấp mỗi 90 ngày. Token không dùng quá N ngày đưa vào danh sách cần xử lý
policies.inactive_lock_days
3.3 Phân quyền (RBAC)
Mã
Tính năng
Quy định chính
Bật/tắt
RBAC-01
Binding vai trò
Chủ thể + vai trò, kèm hạn tuỳ chọn; mặc định có hiệu lực toàn hệ thống. Module có đối tượng cần chia quyền (vd. khách hàng) đăng ký ScopeProvider; khi đó binding có thể gắn một phạm vi và quyền kế thừa theo phạm vi cha module khai báo. Mặc định từ chối, chỉ cộng dồn
Luôn có
RBAC-02
Danh mục permission
Dạng đối_tượng:hành_động; lõi có member:manage, audit:read, audit:export (gán được theo phạm vi) và user:manage, group:manage, role:manage, system:manage (chỉ toàn hệ thống); module đăng ký thêm quyền của mình
Luôn có
RBAC-03
Vai trò mặc định
Super admin (chỉ toàn hệ thống), Owner, Editor, Auditor, Viewer; không sửa được; mỗi quyền của module khai báo nó thuộc vai trò mặc định nào
Luôn có
RBAC-04
Vai trò tuỳ chỉnh
Tạo, sửa, xoá khi không còn binding; người gán chỉ gán được vai trò nằm trong quyền mình đang có
features.custom_roles
RBAC-05
Hạn binding
Binding và thành viên nhóm hết hạn bị loại ngay trong câu truy vấn quyền, không chờ job dọn
Luôn có
RBAC-06
Lọc theo quyền trong SQL
Danh sách, tìm kiếm, xuất đều lọc theo quyền ngay trong SQL (module có phạm vi cung cấp điều kiện lọc qua ScopeProvider); đối tượng ngoài quyền trả 404 và chỉ được đếm (hidden_count), không lộ tên
Luôn có
RBAC-07
Một cửa kiểm quyền
Mọi route khai báo x-permission hoặc x-public: true; thiếu thì CI báo lỗi và khung không khởi động; handler kiểm tại đúng phạm vi của đối tượng qua Authz.Check
Luôn có
RBAC-08
Quyền cho giao diện
GET /me/permissions để ẩn/hiện; server vẫn kiểm mọi request
Luôn có
Ma trận vai trò mặc định với quyền lõi:
Quyền lõi
Super admin
Owner
Editor
Auditor
Viewer
member:manage
✓
✓



audit:read
✓
✓

✓

audit:export
✓


✓

Quyền chỉ toàn hệ thống (user, group, role, system:manage)
✓




3.4 Audit (AUD)
Mã
Tính năng
Quy định chính
Bật/tắt
AUD-01
Ghi cùng transaction
Bản ghi audit và thay đổi cùng commit hoặc cùng rollback (Audit.InTx); chỉ ghi thêm, tách khỏi log ứng dụng
Luôn có
AUD-02
Phạm vi ghi
Đăng nhập thành công/thất bại, đăng xuất, MFA, mã khôi phục, đặt lại mật khẩu, đổi email; mọi thay đổi dữ liệu; thao tác ghi bị từ chối quyền; mọi lần xuất dữ liệu. Đọc bị từ chối chỉ vào log và metric
Luôn có
AUD-03
Cấu trúc chuẩn
actor, action (đối_tượng.hành_động), target, scope_ref (nếu đối tượng thuộc phạm vi của module), result, changes trước/sau, batch_id, request_id, IP, user agent, hash của ID phiên
Luôn có
AUD-04
Che dữ liệu
Dùng danh sách trường được phép ghi; không bao giờ ghi mật khẩu, token, secret, mã MFA
Luôn có
AUD-05
Bảo vệ và lưu trữ
Audit tách hai bảng: audit_events (bất biến, không chứa dữ liệu cá nhân trực tiếp) và audit_pii (IP, user agent, tên và email lúc ghi). Tài khoản DB của app chỉ có INSERT, SELECT trên cả hai; chỉ role webkit_privacy của job ẩn danh hoá được UPDATE các cột của audit_pii; không role nào của ứng dụng được UPDATE, DELETE audit_events. Partition theo tháng, do role migrate tạo (mục 7.3); giữ online theo cấu hình (mặc định 12 tháng); đẩy bản sao ra kho log ngoài qua outbox
audit.retention_months, audit.forward
AUD-06
Tra cứu
Lọc theo thời gian (tối đa 92 ngày mỗi truy vấn), người, hành động, kết quả, phạm vi; tab &quot;Lịch sử&quot; chuẩn trên mọi trang chi tiết; người có audit:read trong một phạm vi chỉ thấy audit của phạm vi đó
Luôn có
AUD-07
Chống sửa mức tuân thủ
Hash chain trên audit_events; mỗi bản ghi mang pii_digest (HMAC của phần dữ liệu cá nhân lúc ghi) chứ không mang dữ liệu đó, nên ẩn danh hoá (PRIV-04) không sửa bản ghi nào trong chuỗi. Bộ kiểm tra báo khớp chuỗi; pii_digest lệch chỉ được chấp nhận khi audit_pii có anonymized_at và chuỗi có sự kiện privacy.anonymize tương ứng, còn lại là bị sửa. Hoặc archive trên object storage có object lock, trong đó dữ liệu cá nhân mã hoá bằng khoá riêng từng user (user_privacy_keys) để ẩn danh hoá bằng cách huỷ khoá
audit.tamper_evidence (tuỳ chọn)
3.5 Thông báo (NTF)
Mã
Tính năng
Quy định chính
Bật/tắt
NTF-01
Email
Gửi qua hàng đợi job, thử lại khi lỗi; mẫu email vi/en, sửa được trên trang Hệ thống
Luôn có
NTF-02
Loại thông báo
Lõi và module đăng ký loại thông báo; user bật/tắt từng loại; cảnh báo bảo mật (đăng nhập lạ, đổi mật khẩu, MFA, email, token) không tắt được
Luôn có
NTF-03
Thông báo trong ứng dụng
Chuông trên thanh trên, số chưa đọc, đánh dấu đã đọc, giữ 90 ngày
features.inbox
NTF-04
Bản tin tổng hợp
Gom thông báo ít khẩn thành email hàng tuần
Luôn có
3.6 Job và sự kiện (JOB)
Mã
Tính năng
Quy định chính
Bật/tắt
JOB-01
Hàng đợi job
Bảng job trong Postgres; thử lại có giãn cách; tiến độ; huỷ; lịch định kỳ dạng cron; mỗi job chạy đúng một worker dù có nhiều replica
Luôn có
JOB-02
Sự kiện qua outbox
Sự kiện ghi cùng transaction với thay đổi, giao ít nhất một lần; module đăng ký nghe (ví dụ user.disabled, group.member_added); handler PHẢI idempotent
Luôn có
JOB-03
API thao tác dài
Thao tác dài trả 202 kèm Location tới /jobs/{job_id} hoặc tài nguyên có trạng thái riêng (import, export)
Luôn có
JOB-04
Quản trị hàng đợi
Trang xem job đang chạy, lỗi, chạy lại, huỷ
Luôn có
3.7 Nhập và xuất dữ liệu (CSV)
Mã
Tính năng
Quy định chính
Bật/tắt
CSV-01
Nhập hai bước
Kiểm tra (không ghi gì, báo tạo/cập nhật/lỗi theo từng dòng) rồi :commit; file tối đa 10 MB, UTF-8, ghi tối đa 5.000 dòng mỗi lần trong một transaction; chế độ create_only / upsert; bị từ chối nếu dữ liệu đổi giữa hai bước; file xóa sau 24 giờ. Module đăng ký loại nhập (ánh xạ cột, kiểm tra nghiệp vụ)
features.csv_import
CSV-02
Xuất
Xuất nền CSV hoặc JSON, giữ 24 giờ; xuất nhỏ (tới 5.000 dòng) lấy thẳng bằng Accept: text/csv; cả hai cần quyền export và đều ghi audit
Luôn có
CSV-03
Chống chèn công thức
Ô chữ bắt đầu bằng =, +, -, @, tab hoặc xuống dòng được thêm &apos; đằng trước theo OWASP; cột số giữ nguyên; escape_formulas=false cho file máy đọc; nhập lại thì bỏ dấu &apos;
Luôn có
CSV-04
Audit theo lô
Một bản ghi tổng cho lần nhập và bản ghi chi tiết cho từng đối tượng bị đổi, nối bằng batch_id
Luôn có
3.8 Tìm kiếm và bộ lọc (SRCH)
Mã
Tính năng
Quy định chính
Bật/tắt
SRCH-01
Tìm toàn cục Ctrl+K
GET /search gộp kết quả từ lõi (user, nhóm) và từ nhà cung cấp tìm kiếm của module; mọi kết quả lọc theo quyền
Luôn có
SRCH-02
Bộ lọc đã lưu
Lưu, đổi tên, xóa, chia sẻ; chia sẻ chỉ chia sẻ điều kiện, người mở vẫn chỉ thấy dữ liệu trong quyền của họ; module đăng ký target
features.saved_filters
SRCH-03
Tìm gần đúng
pg_trgm cho tên, mã; có index
Luôn có
3.9 Cài đặt (SET)
Mã
Tính năng
Quy định chính
Bật/tắt
SET-01
Cài đặt cá nhân
6 tab: Hồ sơ, Bảo mật, Giao diện, Thông báo, Bộ lọc đã lưu, API token; lưu theo tài khoản; module thêm tab qua slot
Luôn có
SET-02
Cài đặt hệ thống
Chính sách mật khẩu, thời hạn phiên, SMTP (không trả mật khẩu), banner, mẫu email; module thêm mục có schema; sửa cần system:manage và phiên nâng cấp
Luôn có
SET-03
Cảnh báo cấu hình nới lỏng
Trang Hệ thống và banner cảnh báo khi một mặc định bảo mật bị tắt (ví dụ mfa_required: false)
Luôn có
3.10 Nền tảng API (PLT)
Mã
Tính năng
Quy định chính
Bật/tắt
PLT-01
Chuỗi middleware chuẩn
Theo thứ tự: Request-Id, log, bắt panic, header bảo mật, xác thực, CSRF, giới hạn tần suất, quyền theo spec, kiểm schema, handler, chuẩn hoá lỗi
Luôn có
PLT-02
Phân trang token
Token ký HMAC, page_size mặc định 50, tối đa 200
Luôn có
PLT-03
Lỗi problem+json
RFC 9457, mã lỗi ổn định, thông điệp theo Accept-Language
Luôn có
PLT-04
Chống ghi đè
ETag từ cột version, If-Match bắt buộc khi sửa
Luôn có
PLT-05
Idempotency-Key
Lưu 24 giờ, trả lại kết quả cũ khi gửi lại
Luôn có
PLT-06
Giới hạn tần suất
Theo nhóm endpoint, header RateLimit, Retry-After
Luôn có
PLT-07
OpenAPI-first
Spec là nguồn chân lý, sinh mã server và client, lint Spectral, chặn thay đổi phá vỡ, trang tài liệu /api/docs (cần đăng nhập)
Luôn có
3.11 Vận hành (OPS)
Mã
Tính năng
Quy định chính
Bật/tắt
OPS-01
Kiểm tra sức khoẻ
/healthz (còn sống), /readyz (DB, migration), chỉ trong cluster; GET /api/v1/meta cho phiên bản, module, tính năng đang bật
Luôn có
OPS-02
Quan sát
Log JSON có request_id, user_id, module; metric theo route mẫu; trace OpenTelemetry; dashboard và cảnh báo mẫu đi kèm Helm chart
Trace: observability.tracing
OPS-03
Migration an toàn
Chạy bằng Kubernetes Job trước khi rollout, role DB riêng; chỉ mở rộng trong bản minor (mục 7)
Luôn có
OPS-04
Dừng êm
Ngừng nhận request mới, chờ request đang chạy và job đang giữ, rồi thoát
Luôn có
OPS-05
Chế độ bảo trì
API ghi trả 503 unavailable, giao diện hiện banner; super admin vẫn vào được
Luôn có
OPS-06
Xoay khoá
Khoá ký page token, khoá mã hoá secret TOTP có số phiên bản; khoá mới dùng để ký, khoá cũ vẫn dùng để xác minh tới khi hết hạn; lệnh CLI rotate-keys
Luôn có
OPS-07
Sao lưu
Hướng dẫn và Job mẫu: backup hằng ngày, diễn tập khôi phục mỗi quý
Thuộc vận hành
OPS-08
Mục tiêu dịch vụ (SLO)
Mặc định khả dụng 99,5% mỗi tháng và độ trễ theo 9.2; dashboard SLO và cảnh báo theo ngân sách lỗi (error budget) đi kèm Helm chart; dự án chỉnh mức theo cam kết với người dùng
Thuộc vận hành
OPS-09
Khôi phục sau sự cố
Postgres bật WAL archiving để khôi phục tới một thời điểm (PITR); mục tiêu mặc định RPO không quá 15 phút, RTO không quá 4 giờ; bản sao lưu mã hoá và nằm ngoài cluster
Thuộc vận hành
OPS-10
Báo lỗi phía trình duyệt
Giao diện gửi lỗi JavaScript chưa bắt về POST /client-errors (đã che dữ liệu, có giới hạn tần suất), để thấy lỗi người dùng gặp mà không cần họ báo
Luôn có
3.12 Giao diện (UI)
Mã
Tính năng
Quy định chính
Bật/tắt
UI-01
App shell
Thanh trên, thanh bên, breadcrumb, banner, nhãn môi trường triển khai (mục 5)
Luôn có
UI-02
Trang chuẩn
Truy cập, cài đặt cá nhân, quản trị, lỗi
Luôn có
UI-03
Mẫu trang
ListPage, DetailPage, FormDialog/FormPage, Wizard, SettingsLayout
Luôn có
UI-04
Bốn trạng thái
Đang tải, rỗng, lỗi, không có quyền cho mọi vùng dữ liệu
Luôn có
UI-05
Design system
Token CSS, sáng/tối, brand theo dự án; màu tier dev/staging/prod cố định cho module nào có khái niệm môi trường
Luôn có
UI-06
Bảng dữ liệu
Cột cấu hình được và nhớ theo user, lọc/sắp xếp ở server, chọn nhiều, hành động hàng loạt, xuất CSV
Luôn có
UI-07
Form
Gắn lỗi 422 vào trường, xử lý 412, chống gửi đúp
Luôn có
UI-08
Xử lý lỗi chung
401 → đăng nhập lại rồi quay về đúng trang; 403 reauthentication_required → hộp nhập lại MFA rồi tự gửi lại; 429 → chờ theo Retry-After; 503 → trang bảo trì
Luôn có
UI-09
Đa ngôn ngữ
vi mặc định, en; namespace theo module
locales
UI-10
Trợ năng và phím tắt
WCAG 2.1 AA; / tìm trong trang, Ctrl+K tìm toàn cục, ? danh sách phím tắt
Luôn có
3.13 Đăng nhập một lần (SSO)
SSO dùng OpenID Connect với IdP của công ty (Keycloak, Microsoft Entra ID, Google Workspace hoặc IdP bất kỳ hỗ trợ OIDC). Khung chỉ đóng vai bên nhận (relying party), không phát hành token cho hệ thống khác. SAML 2.0 không làm trực tiếp trong khung; IdP chỉ có SAML thì đi qua Keycloak làm cầu nối. Luồng SSO PHẢI theo RFC 9700 (OAuth 2.0 Security BCP).
Mã
Tính năng
Quy định chính
Bật/tắt
SSO-01
Ba chế độ
off: chỉ tài khoản local. optional: có cả nút SSO và form local. enforced: chỉ SSO; form local chỉ mở cho tài khoản khẩn cấp (SSO-11)
sso.mode
SSO-02
Luồng đăng nhập
Authorization Code + PKCE (S256); state, nonce, code_verifier ngẫu nhiên, lưu trong cookie tạm __Host-sso đã mã hoá, hạn 10 phút; không dùng implicit flow; kiểm tham số iss (RFC 9207) để chống nhầm IdP khi có nhiều IdP; redirect_uri khớp chính xác; return_to chỉ nhận đường dẫn tương đối trong ứng dụng
Khi bật SSO
SSO-03
Kiểm ID token
Chữ ký theo JWKS của IdP, chỉ nhận RS256, ES256, PS256 (từ chối none và HS*); kiểm iss, aud, azp, exp, iat (lệch giờ tối đa 60 giây), nonce; cache JWKS, tải lại khi gặp kid lạ (tối đa 1 lần/phút)
Khi bật SSO
SSO-04
Định danh
User gắn với cặp (issuer, sub), không gắn theo email; IdP đổi email không làm đổi người
Khi bật SSO
SSO-05
Liên kết tài khoản có sẵn
Lần đầu đăng nhập SSO mà đã có user local trùng email: chỉ liên kết khi IdP trả email_verified=true và email thuộc tên miền cho phép; user xác nhận một lần bằng mật khẩu và MFA local. Gỡ liên kết chỉ admin làm, cần phiên nâng cấp
Khi bật SSO
SSO-06
Cấp tài khoản
invite_only (mặc định): chỉ user đã được mời hoặc đã có mới vào. jit: tạo user ở lần đăng nhập đầu, không có quyền nào, chỉ cho tên miền trong sso.allowed_domains
sso.provisioning
SSO-07
MFA khi dùng SSO
idp: tin MFA của IdP khi claim amr hoặc acr khớp cấu hình, không khớp thì từ chối. app: vẫn hỏi TOTP hoặc passkey của khung sau SSO. Mặc định app cho tới khi xác nhận IdP trả đúng claim
sso.mfa_source
SSO-08
Ánh xạ nhóm
Claim nhóm của IdP ánh xạ sang nhóm của ứng dụng, đồng bộ ở mỗi lần đăng nhập; thành viên do IdP cấp mang nguồn idp, không sửa tay; không bao giờ cấp super admin qua ánh xạ
features.sso_group_mapping
SSO-09
Đăng xuất
Đăng xuất trong ứng dụng huỷ phiên và (tuỳ chọn) chuyển tới end_session_endpoint của IdP; nhận OIDC Back-Channel Logout để huỷ phiên khi IdP đăng xuất user
sso.rp_logout
SSO-10
Thu hồi qua SCIM 2.0
Endpoint SCIM cho IdP đẩy tạo, khoá, vô hiệu hoá user và nhóm; vô hiệu qua SCIM có cùng tác dụng IAM-03; token SCIM riêng, chỉ lưu hash
features.scim
SSO-11
Tài khoản khẩn cấp
Ở chế độ enforced, 1–2 tài khoản local trong sso.break_glass_users vẫn đăng nhập bằng mật khẩu + MFA; mỗi lần dùng cảnh báo tới mọi super admin và ghi audit
Khi enforced
SSO-12
Phiên và token
Phiên ứng dụng độc lập với phiên IdP, vẫn theo AUTH-06; khung không lưu access token hay refresh token của IdP; API token không phụ thuộc SSO nhưng bị thu hồi khi user bị vô hiệu hoá
Khi bật SSO
Luồng đăng nhập SSO:
User bấm “Đăng nhập bằng &lt;IdP&gt;” → GET /api/v1/auth/sso/{provider_id}/authorize?return_to=/resources.
Khung sinh state, nonce, code_verifier, ghi cookie __Host-sso, chuyển hướng tới IdP.
IdP xác thực user rồi chuyển về GET /api/v1/auth/sso/{provider_id}/callback?code=...&amp;state=...&amp;iss=....
Khung kiểm state, iss; đổi code lấy token qua kênh server–server (client_secret_basic, client_secret_post hoặc private_key_jwt với assertion theo RFC 7523); kiểm ID token; tìm user theo (issuer, sub).
Cần liên kết thì phiên ở trạng thái pending_link; cần MFA của khung thì pending_mfa; xong thì phiên active, đổi ID phiên, ghi audit sso.login, chuyển về return_to.
Lỗi trong luồng chuyển về /login?error=&lt;mã&gt; (mã ở mục 6.2 tab Chuẩn API); giao diện chỉ hiện thông điệp chung kèm request_id, chi tiết kỹ thuật chỉ nằm trong log.
3.14 Dữ liệu cá nhân (PRIV)
Khung xử lý dữ liệu cá nhân của nhân viên: tên, email, IP, user agent, lịch sử đăng nhập. Từ 1/1/2026 việc này thuộc phạm vi Luật Bảo vệ dữ liệu cá nhân số 91/2025/QH15 và Nghị định 356/2025/NĐ-CP. Khung cung cấp công cụ; nghĩa vụ pháp lý (thông báo, đánh giá tác động, người phụ trách) thuộc đơn vị chủ quản hệ thống.
Mã
Tính năng
Quy định chính
Bật/tắt
PRIV-01
Thông báo xử lý dữ liệu
Nội dung do đơn vị chủ quản soạn, sửa trên trang Hệ thống, có số phiên bản; user xem khi kích hoạt tài khoản và khi có phiên bản mới; khung ghi thời điểm và phiên bản đã xem
privacy.notice
PRIV-02
Tối thiểu hoá
Chỉ thu tên, email, ngôn ngữ, múi giờ; IP và user agent chỉ dùng cho bảo mật và audit; lõi không có trường ảnh, số điện thoại, giấy tờ tùy thân
Luôn có
PRIV-03
Quyền của chủ thể dữ liệu
User xem và tải dữ liệu cá nhân của mình (GET /me/personal-data); sửa qua hồ sơ; yêu cầu khác (xoá, hạn chế xử lý) đi qua quy trình của đơn vị chủ quản, admin thực hiện bằng PRIV-04
Luôn có
PRIV-04
Ẩn danh hoá
User đã vô hiệu hoá có thể ẩn danh hoá: tên, email thay bằng giá trị giả; ID giữ nguyên để audit vẫn nối được; không hoàn tác được. Với audit cũ: không sửa audit_events; chỉ sửa bảng audit_pii (IP rút gọn về /24 với IPv4, /48 với IPv6; user agent, tên và email lúc ghi bị xoá) bằng job chạy role webkit_privacy; bản archive bị vô hiệu bằng cách huỷ khoá dữ liệu cá nhân của user (AUD-07); bản sao ở kho log ngoài hết hạn theo chính sách giữ của kho đó, ghi rõ trong thông báo xử lý dữ liệu (PRIV-01)
Luôn có
PRIV-05
Hạn chế hiển thị
Email, IP, lịch sử đăng nhập của người khác chỉ hiện cho người có user:manage hoặc audit:read; mọi lần xuất danh sách user ghi audit
Luôn có
PRIV-06
Dữ liệu ngoài production
Bản sao dữ liệu thật dùng thử migration ở staging PHẢI ẩn danh hoá trước bằng lệnh CLI anonymize-copy
Luôn có
4. Hợp đồng module
Khung chỉ biết module qua hai hợp đồng dưới đây. Mọi thứ nằm ngoài hai hợp đồng này và ngoài điểm vào công khai của các gói là chi tiết nội bộ; module KHÔNG ĐƯỢC dùng.
4.1 Backend
package moduletype Module interface {    Name() string                  // [a-z][a-z0-9_]{1,30}: tên schema DB, namespace i18n, nhãn log    Permissions() []Permission     // quyền mới + vai trò mặc định được nhận quyền đó    Migrations() fs.FS             // goose, chỉ trong schema của module    Routes(r Router)               // gắn dưới /api/v1, sau chuỗi middleware chung    Jobs() []JobHandler            // job nền và lịch định kỳ    Events() []Subscription        // nghe sự kiện lõi và module khác    AuditActions() []AuditAction   // vd. resource.update, kèm nhãn vi/en    Settings() []SettingDef        // mục cài đặt hệ thống, có JSON Schema và mặc định    Extensions() Extensions        // các hook tuỳ chọn, bảng bên dưới    Init(ctx context.Context, d Deps) error}type Permission struct {    Code         string   // &quot;resource:write&quot;    Description  I18n    GlobalOnly   bool     // chỉ gán toàn hệ thống, không gán theo phạm vi    DefaultRoles []string // &quot;owner&quot;, &quot;editor&quot;...; super admin luôn có mọi quyền}type Deps struct {    DB     *pgxpool.Pool    Authz  rbac.Checker      // Check(ctx, perm, scope *ScopeRef); scope nil = toàn hệ thống    Audit  audit.Writer      // InTx(tx, action, target, changes)    Users  user.Reader    Jobs   jobs.Enqueuer    Events events.Publisher  // Publish(tx, event): ghi vào outbox cùng transaction    Notify notify.Sender    Config config.Section    Log    *slog.Logger}
Hook tuỳ chọn trong Extensions:
Hook
Module cài khi
Lõi dùng ở
SearchProvider
Có đối tượng cần hiện trong Ctrl+K
GET /search (SRCH-01)
OwnershipProvider
Đối tượng có người sở hữu hoặc phụ trách
Chuyển giao trước khi vô hiệu hoá user (IAM-04)
ScopeProvider
Có đối tượng dùng làm phạm vi phân quyền (vd. khách hàng): trả tên, phạm vi cha, điều kiện SQL lọc theo phạm vi
Gán vai trò theo phạm vi, kế thừa quyền, lọc danh sách (RBAC-01, RBAC-06), bộ chọn ngữ cảnh trên thanh trên
ImportKind, ExportKind
Có dữ liệu nhập/xuất
/imports, /exports (CSV-01, CSV-02)
NotificationType
Gửi thông báo riêng
Tab Thông báo của cài đặt cá nhân (NTF-02)
SavedFilterTarget
Có danh sách cho lưu bộ lọc
/me/saved-filters (SRCH-02)
main.go của dự án:
func main() {    app := webkit.New(webkit.MustLoadConfig())    app.Use(inventory.Module())    app.Run() // kiểm cấu hình, migrate (hoặc chờ Job migrate), HTTP, worker, dừng êm}
Quy tắc:
Module PHẢI có schema Postgres riêng; migration KHÔNG ĐƯỢC đụng schema khác. Khoá ngoại tới core.users được phép; đọc dữ liệu lõi chỉ qua Deps.
Module KHÔNG ĐƯỢC import mã của module khác; giao tiếp qua sự kiện hoặc interface công khai mà module kia đăng ký. Lõi không bao giờ phụ thuộc module.
Mọi route PHẢI khai báo quyền (module.Require(...)) hoặc module.Public(); thiếu thì khung từ chối khởi động. Kiểm tại đúng phạm vi của đối tượng làm trong handler qua Authz.Check.
Mọi thao tác ghi PHẢI gọi Audit.InTx trong cùng transaction.
Trùng tên quyền, hành động audit, khoá cài đặt, tên job, đường dẫn API giữa các module thì khung từ chối khởi động.
Handler sự kiện và job PHẢI idempotent vì được giao ít nhất một lần.
4.2 Frontend
export default defineModule({  id: &apos;inventory&apos;,                          // trùng Name() phía Go  routes: [    { path: &apos;/resources&apos;, page: () =&gt; import(&apos;./pages/ResourceList&apos;), permission: &apos;resource:read&apos; },  ],  nav: [    { section: &apos;main&apos;, label: &apos;nav.resources&apos;, icon: &apos;server&apos;, to: &apos;/resources&apos;, permission: &apos;resource:read&apos;, order: 20 },  ],  slots: {    &apos;home.widgets&apos;: [{ id: &apos;resources-summary&apos;, component: () =&gt; import(&apos;./slots/ResourcesSummary&apos;) }],  },  contextSwitcher: () =&gt; import(&apos;./slots/CustomerSwitcher&apos;),  // tuỳ chọn, chỉ khi module có ScopeProvider  search: { renderResult: ResourceSearchItem },  i18n: { vi: () =&gt; import(&apos;./i18n/vi.json&apos;), en: () =&gt; import(&apos;./i18n/en.json&apos;) },});createApp({ modules: [inventory], brand: { name: &apos;FCI Inventory&apos;, logo: &apos;/brand/logo.svg&apos; } }).mount(&apos;#root&apos;);
Slot có sẵn: topbar.actions, topbar.context (bộ chọn ngữ cảnh, chỉ một module được dùng), home.widgets, user.detail.tabs, settings.personal.tabs, settings.system.sections. Slot là API công khai: thêm slot là minor, đổi hoặc bỏ là major.
Quy tắc:
Mỗi trang PHẢI tải lười. Quyền PHẢI khai báo ở cả route và mục điều hướng; không có quyền thì mục ẩn và route hiện trang 403 chuẩn.
Module KHÔNG ĐƯỢC import đường dẫn sâu của gói khung hay mã của module khác (eslint-plugin-boundaries chặn).
Khoá i18n nằm trong namespace bằng id module; không đè khoá của khung.
Hai module trùng đường dẫn route thì build báo lỗi.
5. Chuẩn giao diện
Mockup của mục này nằm ở canvas Mockup giao diện chuẩn webkit: 8 màn chuẩn (đăng nhập và MFA, danh sách, chi tiết, form 412/422, nhập CSV, cài đặt cá nhân, trạng thái dữ liệu, trang lỗi), mỗi màn có theme sáng và tối. Khi mockup và văn bản khác nhau, văn bản trong mục này là bản đúng; sửa mockup cho khớp.
5.1 App shell
Thanh trên: logo và tên dự án; bộ chọn ngữ cảnh do module cung cấp qua slot topbar.context (không có thì không hiện); ô tìm Ctrl+K; chuông thông báo; menu user (cài đặt cá nhân, sáng/tối, đăng xuất).
Thanh bên: nhóm Chính, Quản trị; thu gọn được, nhớ theo user.
Banner: bảo trì, cấu hình bảo mật bị nới, phiên sắp hết hạn.
Nhãn môi trường triển khai: bản không phải production hiện nhãn (vd. “STAGING”) ở góc trên.
Ngữ cảnh trên URL: ngữ cảnh, bộ lọc, sắp xếp, trang PHẢI nằm trên URL để chia sẻ link là mở đúng chỗ.
5.2 Trang chuẩn
Nhóm
Trang
Đường dẫn
Truy cập
Đăng nhập, MFA, đăng ký MFA, quên và đặt lại mật khẩu, nhận lời mời, xác nhận email, kích hoạt lại, đăng nhập SSO, xác nhận liên kết tài khoản SSO, thông báo xử lý dữ liệu cá nhân
/login, /login/mfa, /login/enroll, /forgot, /reset/:token, /invite/:token, /email/:token
Cá nhân
Cài đặt cá nhân 6 tab, hộp thông báo
/settings/profile, /settings/security, /settings/appearance, /settings/notifications, /settings/filters, /settings/tokens, /inbox
Quản trị
Gộp thành 4 mục trên thanh bên: Người dùng và nhóm (user, nhóm, service account), Phân quyền (vai trò, gán quyền), Bảo mật (SSO và ánh xạ nhóm, token SCIM, audit), Hệ thống (cài đặt, hàng đợi job)
/admin/...
Lỗi
403, 404, 500, mất kết nối, bảo trì, phiên hết hạn
—
Module KHÔNG ĐƯỢC dùng tiền tố /login, /settings, /admin, /inbox.
5.3 Mẫu trang
ListPage: tiêu đề, mô tả, nút chính; thanh lọc với chip và bộ lọc đã lưu; DataTable; hành động hàng loạt; xuất CSV.
DetailPage: tên, badge trạng thái, hành động; các tab; tab “Lịch sử” chuẩn lấy từ audit.
FormDialog / FormPage: dialog cho tới khoảng 6 trường, trang riêng cho form dài; cảnh báo rời trang khi chưa lưu; 412 → hộp so sánh và tải bản mới.
Wizard: nhiều bước có tiến độ (nhập CSV: tải file, ánh xạ, kiểm tra, xác nhận).
SettingsLayout: menu trái, nội dung phải.
Trang nghiệp vụ NÊN dựng từ mẫu; dựng ngoài mẫu phải có lý do trong ADR.
5.4 Quy tắc hành vi
Quy tắc
Mức
Mọi vùng dữ liệu có đủ 4 trạng thái: đang tải (skeleton), rỗng (lần đầu có nút tạo; do lọc có nút xoá lọc), lỗi (kèm request_id, nút thử lại), không có quyền (thiếu quyền gì, ở đâu)
PHẢI
Không có quyền: ẩn mục menu; nút trong trang thì disable kèm lý do
PHẢI
Thao tác khó hoàn tác: hộp xác nhận nêu số lượng và đối tượng bị ảnh hưởng; xóa hẳn bắt gõ lại tên
PHẢI
Prod nhận ra ngay: badge và viền màu riêng, luôn kèm chữ “PROD”, không chỉ dựa vào màu
PHẢI
Thời gian hiện theo múi giờ của user; dạng tương đối kèm tooltip thời điểm đầy đủ
PHẢI
Không dùng spinner che cả trang; không dùng alert() của trình duyệt
PHẢI
Link ngoài mở với rel=&quot;noopener noreferrer&quot;; chỉ hiện link http/https
PHẢI
Giá trị như IP, ID, mã có nút sao chép và dùng font mono
NÊN
5.5 Design system
Nhóm token
Ví dụ
Dự án đổi được?
Màu ngữ nghĩa
--wk-bg, --wk-fg, --wk-muted, --wk-border, --wk-danger, --wk-warning, --wk-success
Không
Màu thương hiệu
--wk-primary, --wk-primary-fg
Có; build kiểm tương phản AA
Màu tier
--wk-env-dev, --wk-env-staging, --wk-env-prod
Không
Chữ
Cỡ 12/14/16/20/24, font mono
Không
Khoảng cách, bo góc, bóng
Thang 4px, 3 mức bo, 2 mức bóng
Không
Mật độ
Thoải mái / gọn
User chọn
Component KHÔNG ĐƯỢC ghi mã màu trực tiếp. Có sẵn theme tối; chuyển động tôn trọng prefers-reduced-motion; icon dùng một bộ duy nhất (lucide).
5.6 Bảng, form, ngôn ngữ, trợ năng
Bảng: ẩn/hiện, đổi thứ tự, đổi độ rộng, ghim cột, lưu theo id bảng trong cài đặt cá nhân; sắp xếp, lọc, phân trang ở server; chọn nhiều và hành động hàng loạt; sửa nhanh tại ô khi module cho phép.
Form: react-hook-form + zod sinh từ OpenAPI; lỗi 422 gắn theo pointer; lỗi không gắn được hiện ở đầu form; nút lưu khoá khi đang gửi; mỗi lần tạo gửi Idempotency-Key mới; sửa luôn gửi If-Match.
Ngôn ngữ: khoá cố định dạng nav.resources, không dùng câu làm khoá; số và ngày qua Intl; CI báo khoá thiếu bản dịch.
Trợ năng: WCAG 2.1 AA; mọi thao tác làm được bằng bàn phím; viền focus luôn thấy; axe trong Storybook và e2e.
6. Chuẩn bảo mật bắt buộc
Những mục dưới đây là mặc định của khung. Mục có cột “Nới được” là Không thì không có cấu hình nào tắt được; mục nới được thì khi nới sẽ hiện cảnh báo (SET-03).
Mã
Quy định
Nới được
SEC-01
Chỉ truy cập qua mạng nội bộ hoặc VPN khi chưa có SSO
Không
SEC-02
Header: CSP chặt (không unsafe-inline), HSTS, X-Content-Type-Options: nosniff, Referrer-Policy, frame-ancestors &apos;none&apos;; Cache-Control: no-store cho dữ liệu sau đăng nhập
Không
SEC-03
Không CORS; không lưu token trong localStorage; không dùng JWT cho phiên web
Không
SEC-04
Cookie phiên __Host-, HttpOnly, Secure, SameSite=Lax; CSRF và kiểm Origin cho mọi request ghi
Không
SEC-05
MFA bắt buộc cho mọi user. Nếu tắt bằng policies.mfa_required: user chưa đăng ký MFA phải có mật khẩu tối thiểu 15 ký tự; user có quyền quản trị (super admin, user:manage, group:manage, role:manage, system:manage) vẫn bắt buộc MFA; trang Hệ thống ghi rõ user không MFA chỉ đạt AAL1
Có (policies.mfa_required)
SEC-06
Bí mật (mật khẩu DB, SMTP, khoá ký, khoá mã hoá) chỉ từ biến môi trường lấy từ Vault hoặc External Secrets; khoá mã hoá secret TOTP không nằm trong DB
Không
SEC-07
Dữ liệu nghiệp vụ không chứa mật khẩu hay secret; kiểu trường “secret” bị cấm trong mọi định nghĩa do user cấu hình
Không
SEC-08
Trường URL chỉ nhận http/https, tối đa 2.048 ký tự; chặn javascript:, data:
Không
SEC-09
Đối tượng ngoài quyền xem trả 404, không lộ tên qua tìm kiếm, xuất, quan hệ, cảnh báo trùng; chỉ được đếm
Không
SEC-10
Không lộ stack trace, câu SQL, đường dẫn file trong phản hồi
Không
SEC-11
Log và audit không chứa mật khẩu, token, secret, mã MFA; dùng danh sách trường được phép
Không
SEC-12
Chỉ tin X-Forwarded-For từ proxy đã khai báo (server.trusted_proxies)
Không
SEC-13
File tải lên: giới hạn kích thước, kiểm loại theo nội dung, không bao giờ phục vụ lại như HTML; file xuất trả với Content-Disposition: attachment
Không
SEC-14
Truy vấn DB chỉ qua tham số (sqlc), không ghép chuỗi; tài khoản DB của app không có quyền DDL. DDL (migration, tạo và tách partition) chỉ chạy bằng role migrate trong Job và CronJob riêng của Helm, không chạy trong tiến trình app hay hàng đợi job
Không
SEC-15
Super admin đầu tiên tạo bằng CLI; không có tài khoản hay mật khẩu mặc định
Không
SEC-16
Quét trong CI: govulncheck, gosec, osv-scanner, quét image, gitleaks; SBOM cho mỗi image
Không
SEC-17
Lỗ hổng trong khung: khắc phục theo thời hạn chung ở mục 9.5 (nghiêm trọng 48 giờ, cao 7 ngày, trung bình 30 ngày) và thông báo cho mọi dự án
Không
SEC-18
TLS 1.2 trở lên (ưu tiên 1.3) cho mọi kết nối: ingress, ứng dụng tới Postgres (sslmode=verify-full), SMTP (STARTTLS bắt buộc), IdP
Không
SEC-19
Mã hoá lúc lưu: volume Postgres và bản sao lưu mã hoá; secret TOTP, client secret và khoá riêng của IdP mã hoá ở mức ứng dụng bằng khoá nằm ngoài DB
Không
SEC-20
Giới hạn đầu vào và thời gian: body JSON tối đa 1 MB (trừ tải file), mảng tối đa 200 phần tử, độ sâu JSON tối đa 20, chuỗi theo maxLength của schema; timeout đọc/ghi HTTP 30 giây; statement_timeout mặc định 10 giây
Không
SEC-21
Header bổ sung: Permissions-Policy tắt camera, micro, định vị; Cross-Origin-Opener-Policy: same-origin; Cross-Origin-Resource-Policy: same-origin
Không
SEC-22
Container: chạy bằng user không phải root, root filesystem chỉ đọc, bỏ mọi capability, seccomp RuntimeDefault, image distroless; namespace áp Pod Security Standards mức restricted
Không
SEC-23
Mạng: NetworkPolicy chặn mặc định cả chiều vào và ra. Chiều ra chỉ cho: Postgres, SMTP, IdP, Vault hoặc KMS, collector quan sát, kho log ngoài và SIEM (AUD-05, SEC-27), object storage lưu archive audit (khi bật AUD-07). Module cần gọi dịch vụ ngoài khai báo đích trong values Helm (networkPolicy.extraEgress), kèm danh sách đích cho phép theo SEC-25
Không
SEC-24
Chuỗi cung ứng: image ký bằng cosign và cụm kiểm chữ ký trước khi chạy; phụ thuộc khoá phiên bản (lockfile, go.sum); CI kiểm giấy phép phụ thuộc
Không
SEC-25
Chống SSRF: server không bao giờ gọi tới URL do user nhập; tính năng cần gọi ra ngoài phải qua danh sách đích cho phép và chặn dải IP nội bộ
Không
SEC-26
Email: tên miền gửi có SPF, DKIM, DMARC; link trong email chỉ trỏ về app.base_url; email không chứa mật khẩu, mã MFA hay token dùng lâu dài
Không
SEC-27
Cảnh báo bảo mật tới SIEM hoặc kênh trực ca trong 5 phút: đăng nhập thất bại hàng loạt, dùng tài khoản khẩn cấp, gán super admin, tắt MFA, đọc hoặc xuất dữ liệu bất thường, chữ ký ID token sai
Không
SEC-28
Đồng bộ thời gian NTP trên mọi node (TOTP, audit, hạn token đều phụ thuộc giờ)
Không
SEC-29
Kiểm thử bảo mật: DAST (OWASP ZAP baseline) trên staging mỗi bản phát hành; pentest độc lập trước lần lên production đầu tiên, hằng năm, và sau mỗi thay đổi lớn về xác thực
Không
SEC-30
Phản ứng sự cố: runbook cho lộ token, lộ tài khoản admin, lộ dữ liệu, IdP bị xâm nhập; đầu mối nhận báo lỗ hổng ghi trong README và /.well-known/security.txt
Không
Test bảo mật bắt buộc của mọi dự án: ma trận vai trò × endpoint; truy cập chéo phạm vi khi module có phạm vi (user phạm vi A không thấy đối tượng hay tên đối tượng phạm vi B qua mọi đường); nhập sai MFA lần thứ 6 bị chặn; URL javascript: bị từ chối; token của user bị khoá bị từ chối; thiếu CSRF bị từ chối.
6.1 Chuẩn tham chiếu và mức mục tiêu
Chuẩn
Mục tiêu của khung
Ghi chú
OWASP ASVS 5.0.0
Level 2 cho mọi dự án
Repo khung giữ bảng đối chiếu từng yêu cầu L1, L2 (dạng v5.0.0-x.y.z) với mã tính năng và test; dự án bổ sung phần nghiệp vụ
NIST SP 800-63B-4
AAL2 cho mọi user khi bật policies.mfa_required (mặc định); nếu tắt, user không MFA chỉ đạt AAL1, tài khoản quản trị vẫn AAL2 (SEC-05)
Mật khẩu + TOTP; passkey (AUTH-17) cho super admin để chống phishing
NIST SP 800-63C-4
Hướng tới FAL2 khi bật SSO
Assertion ký, giới hạn aud, chống tiêm assertion bằng nonce và PKCE
RFC 9700, RFC 9207
Áp dụng đầy đủ cho luồng SSO
PKCE, không implicit, kiểm iss, chống open redirect
TCVN 11930:2017, NĐ 85/2016/NĐ-CP, TT 12/2022/TT-BTTTT
Khung hỗ trợ phần yêu cầu kỹ thuật về an toàn ứng dụng và dữ liệu
Xác định cấp độ, hồ sơ đề xuất cấp độ và yêu cầu quản lý thuộc đơn vị chủ quản; khi lập hồ sơ cần đối chiếu từng mục với bảng này
Luật 91/2025/QH15, NĐ 356/2025/NĐ-CP
Công cụ ở mục 3.14
Nghĩa vụ pháp lý thuộc đơn vị chủ quản
ISO/IEC 27001:2022
Cung cấp bằng chứng kiểm soát
Audit, quản lý thay đổi qua PR và changelog
Bảng trên là mục tiêu thiết kế, không phải chứng nhận. Mức đạt thật của từng dự án do đợt đánh giá và pentest (SEC-29) xác nhận.
7. Chuẩn dữ liệu và migration
7.1 Quy ước bảng
Quy ước
Quy định
Schema
Lõi nằm trong core; mỗi module một schema trùng Name()
Tên
Bảng số nhiều, cột snake_case; khoá ngoại &lt;tên&gt;_id
Khoá chính
id uuid, UUIDv7 sinh ở app (sắp theo thời gian, không lộ số lượng)
Thời gian
timestamptz, lưu UTC; created_at, updated_at cho mọi bảng đối tượng
Phiên bản
version bigint tăng mỗi lần sửa trên mọi đối tượng sửa được qua API; là giá trị ETag
Trạng thái
text kèm CHECK, giá trị snake_case khớp enum của API
Xoá
Đối tượng có lịch sử (user, đối tượng nghiệp vụ chính) không xoá cứng, chuyển trạng thái; xoá cứng chỉ cho bảng nối (binding, quan hệ, thành viên, token)
JSON
jsonb cho nhãn và thuộc tính do user định nghĩa; kiểm bằng JSON Schema trước khi ghi; GIN index cho trường lọc
Phạm vi quyền
Module có phạm vi tự lưu đường dẫn phạm vi trên đối tượng (vd. cột ltree có GiST index) để lọc quyền trong một câu SQL
Duy nhất
Ràng buộc duy nhất chạy bằng index (partial index khi có trạng thái lưu trữ), không kiểm bằng code
Index
Mọi khoá ngoại có index; tìm gần đúng dùng pg_trgm
7.2 Bảng của lõi
-- danh tính và đăng nhậpusers, identities(user_id, issuer, subject, email_at_link, linked_at, last_login_at),credentials, mfa_factors, webauthn_credentials, recovery_codes, password_resets,email_changes, invitations, sessions, auth_throttle, known_devices, user_preferences-- SSO và SCIMidp_group_mappings(provider_id, idp_group, group_id), scim_tokens-- nhóm, máygroups, group_members(..., source: manual | idp | scim), service_accounts, api_tokens-- quyềnpermissions, roles, role_permissions,role_bindings(id, subject_type, subject_id, role_id, scope_module, scope_id, expires_at, ...)-- audit, sự kiện, jobaudit_events (partition theo tháng), audit_pii, user_privacy_keys, audit_outbox, event_outbox, jobs-- tiện ích, dữ liệu cá nhânnotifications, saved_filters, idempotency_keys, settings, uploads,import_jobs(kind, params jsonb, ...), import_rows, export_jobs(kind, ...),privacy_notices, privacy_acknowledgements
Chi tiết cột của từng bảng nằm trong migration của khung và được sinh thành trang tài liệu. Cấu trúc bảng lõi không thuộc API công khai, trừ khoá chính của core.users mà module được tham chiếu. role_bindings không có khoá ngoại tới bảng của module; khi module xoá hoặc lưu trữ một phạm vi, nó phát sự kiện để lõi vô hiệu các binding liên quan.
7.3 Migration
Dùng goose, file SQL, tên dạng YYYYMMDDHHMM_mo_ta.sql; mỗi schema một bảng phiên bản riêng; lõi chạy trước, module chạy sau theo thứ tự Use.
Chạy bằng Kubernetes Job trước khi rollout, với role DB riêng có quyền DDL; app dùng role không có DDL.
Expand/contract: bản minor chỉ thêm (bảng, cột cho phép null hoặc có mặc định, index). Đổi tên hoặc xoá cột đi qua hai lần phát hành: thêm cột mới và ghi cả hai, rồi bỏ cột cũ ở bản sau. Như vậy rolling update với 2 replica không lỗi giữa chừng.
Index trên bảng lớn tạo bằng CREATE INDEX CONCURRENTLY (migration đánh dấu không dùng transaction); KHÔNG ĐƯỢC có thao tác khoá bảng lâu.
Partition audit của 3 tháng tới được tạo trước, và partition quá hạn được tách ra để archive, bởi CronJob webkit partitions chạy mỗi ngày bằng role migrate. Việc này không đi qua hàng đợi job của app vì app không có quyền DDL (SEC-14). Thiếu partition cho tháng kế tiếp thì cảnh báo trước 7 ngày.
Migration PHẢI chạy được trên bản sao dữ liệu thật ở staging trước khi lên production.
7.4 Giữ và xoá dữ liệu
Dữ liệu
Giữ
Audit
Theo audit.retention_months (mặc định 12) rồi archive
Phiên hết hạn, khoá idempotency, file nhập, file xuất
24 giờ sau khi hết hạn
Thông báo trong ứng dụng
90 ngày
Job đã xong
30 ngày
User bị vô hiệu hoá
Giữ vĩnh viễn để audit trỏ về; có thể ẩn danh hoá tên và email theo yêu cầu, ID giữ nguyên
8. Cấu hình
Dự án khác nhau ở cấu hình, không ở mã khung. Thứ tự ưu tiên: mặc định của khung, rồi webkit.yaml, rồi biến môi trường WEBKIT_&lt;KHOÁ&gt; (dấu chấm thành _, viết hoa). Cấu hình được kiểm theo schema khi khởi động; sai thì dừng ngay và báo dòng sai.
Loại
Ở đâu
Ai đổi
Cấu hình triển khai
webkit.yaml trong repo dự án
Dev, qua PR
Bí mật
Biến môi trường từ Secret Kubernetes
Vận hành
Cài đặt lúc chạy
Bảng settings, sửa trên trang Hệ thống
Quản trị viên, có audit
8.1 Khoá trong webkit.yaml
Khoá
Mặc định
Ý nghĩa
app.name
bắt buộc
Tên hiển thị, tiêu đề email
app.base_url
bắt buộc
URL gốc, dùng cho link trong email, kiểm Origin, type của lỗi
app.deploy_env
production
Khác production thì hiện nhãn môi trường triển khai
app.token_prefix
3 chữ đầu của tên
Tiền tố API token, giúp quét secret nhận ra token lọt
brand.logo, brand.primary
logo khung, màu khung
Brand dự án
locales, default_locale
[vi, en], vi
Ngôn ngữ giao diện và lỗi
features.service_accounts
true
IAM-08
features.api_tokens
true
AUTH-15
features.custom_roles
true
RBAC-04
features.saved_filters
true
SRCH-02
features.csv_import
true
CSV-01
features.inbox
true
NTF-03
policies.mfa_required
true
Tắt sẽ hiện cảnh báo (SET-03)
policies.session_idle, policies.session_absolute
30m, 12h
Giá trị ban đầu; sửa sau trên trang Hệ thống
policies.personal_token_max_days, policies.sa_token_max_days
90, 365
Hạn tối đa của token
audit.retention_months
12
AUD-05
audit.forward
tắt
Đích đẩy bản sao audit (Fluent Bit, OpenSearch)
audit.tamper_evidence
none
none, hash_chain, object_lock
limits.import_max_mb, limits.import_max_rows
10, 5000
CSV-01
limits.page_size_max
200
PLT-02
limits.api_per_minute
600
PLT-06, cho API thường
server.trusted_proxies
rỗng
CIDR của ingress/proxy (SEC-12)
observability.tracing
tắt
Bật OpenTelemetry và địa chỉ collector
seed.roles
rỗng
File seed, chạy idempotent, không ghi đè thứ quản trị đã sửa
modules.&lt;tên&gt;.*
theo module
Cấu hình riêng, được kiểm theo schema module khai báo
sso.mode
off
off / optional / enforced (SSO-01)
sso.providers[]
rỗng
Mỗi IdP: id, tên nút, issuer, client_id, cách xác thực client client_secret_post (mặc định), client_secret_basic hoặc private_key_jwt, client_key_id (kid tùy chọn cho private_key_jwt), scopes, claim nhóm, amr/acr chấp nhận; cấu hình IdP nằm trong file để mọi thay đổi đi qua review
sso.provisioning, sso.allowed_domains
invite_only, rỗng
SSO-05, SSO-06
sso.mfa_source
app
SSO-07
sso.break_glass_users, sso.rp_logout
rỗng, true
SSO-11, SSO-09; danh sách khẩn cấp tối đa 2 email
features.sso_group_mapping, features.scim
false
SSO-08, SSO-10
features.webauthn
true
AUTH-17
policies.inactive_lock_days
90
IAM-11; 0 là tắt, khi tắt sẽ hiện cảnh báo (SET-03)
privacy.notice
true
PRIV-01
8.2 Biến môi trường bí mật
Biến
Dùng cho
WEBKIT_DB_URL, WEBKIT_DB_MIGRATE_URL
Kết nối Postgres của app và của Job migrate (hai role khác nhau)
WEBKIT_SMTP_URL
SMTP, kèm tài khoản
WEBKIT_KEYS_PAGE_TOKEN
Khoá HMAC ký page token, dạng danh sách có số phiên bản (OPS-06)
WEBKIT_KEYS_TOTP
Khoá mã hoá secret TOTP, dạng danh sách có số phiên bản
WEBKIT_KEYS_CSRF
Khoá ký CSRF token
WEBKIT_SSO_&lt;ID&gt;_CLIENT_KEY
Client secret cho client_secret_basic/post hoặc RSA PEM private key cho private_key_jwt của từng IdP
WEBKIT_KEYS_SSO_COOKIE
Khoá mã hoá cookie tạm __Host-sso, có số phiên bản
Bí mật KHÔNG ĐƯỢC nằm trong webkit.yaml hay bất kỳ file nào trong repo; khung từ chối khởi động nếu thấy khoá bí mật trong file.
9. Chất lượng, CI và vận hành
9.1 Kiểm thử
Tầng
Công cụ
Khung cung cấp
Dự án PHẢI làm
Unit backend
go test, Postgres thật qua testcontainers
testkit: DB tạm, fixture user, nhóm, quyền, client HTTP
Test nghiệp vụ, độ phủ dòng của module từ 70%
Hợp đồng API
Schemathesis
Job CI trên spec lõi và spec module
Giữ spec đúng với code
Quyền
Bộ test sinh từ x-permission
Mỗi route: chưa đăng nhập 401; thiếu quyền 403/404; đủ quyền 2xx; ngoài phạm vi 404
Khai báo dữ liệu mẫu cho route
Unit frontend
Vitest, Testing Library, MSW
Handler MSW cho API lõi, helper render có phiên và quyền
Test trang nghiệp vụ
E2E
Playwright
Fixture đăng nhập kèm TOTP, kịch bản trang lõi
Kịch bản cho luồng nghiệp vụ chính
Trợ năng, giao diện
axe, ảnh chụp Storybook
Chạy sẵn
Story cho component riêng
9.2 Ngân sách hiệu năng
Chỉ số
Ngưỡng
JS tải lần đầu của shell
Không quá 200 KB gzip; CI báo khi vượt
API đọc một đối tượng
p95 không quá 100 ms
API danh sách (100.000 bản ghi, có lọc quyền)
p95 không quá 300 ms
API ghi
p95 không quá 300 ms
Mỗi request
Không quá 10 câu SQL; không có N+1 (test đếm câu SQL trong testkit)
Các ngưỡng trên là đích đề xuất, chốt lại sau lần đo đầu trên Inventory.
9.3 CI mẫu
Lint: golangci-lint, eslint (kèm luật ranh giới), Spectral cho OpenAPI, kiểm khoá i18n.
oasdiff breaking so với nhánh chính.
Test các tầng ở 9.1.
Quét bảo mật (SEC-16).
Build một image, đẩy lên registry, cập nhật phiên bản cho Argo CD.
Dự án nhận CI này từ template; chỉ được thêm bước, không được bỏ bước.
9.4 Vận hành
Helm chart gốc: Deployment từ 2 replica, PodDisruptionBudget, Job migrate, probe theo /healthz và /readyz, NetworkPolicy chỉ cho ingress và Prometheus vào.
Metric bắt buộc: request theo route mẫu và mã trạng thái, độ trễ, pool DB, độ dài hàng đợi job, số lần đăng nhập thất bại, số bản ghi outbox chưa đẩy.
Cảnh báo mẫu: tỉ lệ 5xx, độ trễ p95, hàng đợi job ứ đọng, outbox audit ứ đọng, đăng nhập thất bại tăng vọt, chứng chỉ TLS sắp hết hạn.
Backup Postgres hằng ngày, diễn tập khôi phục mỗi quý.
9.5 Quy trình an toàn trong vòng đời phát triển
Giai đoạn
Việc bắt buộc
Ai làm
Thiết kế module mới
Mô hình hoá mối đe doạ (STRIDE) trên luồng dữ liệu và quyền; kết quả ghi thành ADR
Dev của module + người phụ trách bảo mật của nhóm
Mỗi PR
Review có checklist bảo mật (quyền, audit, dữ liệu nhạy cảm, đầu vào); SAST, quét phụ thuộc, quét bí mật tự động
Người review
Mỗi bản phát hành
DAST trên staging; kiểm lại bảng đối chiếu ASVS cho phần thay đổi
CI + người phát hành
Trước production lần đầu, hằng năm
Pentest độc lập; lỗi mức cao phải đóng trước khi mở cho người dùng
Đơn vị kiểm thử độc lập
Khi có lỗ hổng
Thời hạn khắc phục, áp cho cả khung và dự án: nghiêm trọng (CVSS từ 9.0) 48 giờ, cao (CVSS 7.0–8.9) 7 ngày, trung bình 30 ngày, thấp theo kế hoạch; lỗ hổng trong khung thì báo mọi dự án
Người duy trì khung
Khi có sự cố
Theo runbook (SEC-30): cô lập, thu hồi phiên và token, đổi khoá, giữ bằng chứng từ audit, báo cáo theo quy định, họp rút kinh nghiệm
Đội trực + người phụ trách bảo mật
Định kỳ
Diễn tập khôi phục (OPS-09), xoay khoá (OPS-06), cập nhật phụ thuộc
Chủ dự án
10. Phiên bản và quản trị khung
10.1 Phân phối
Go module &lt;git-host&gt;/platform/webkit/go, thẻ go/vX.Y.Z; gói npm @org/webkit-*; Helm chart trên registry OCI; registry khối giao diện kiểu shadcn cho những khối dự án chép về rồi tự sở hữu.
Một số phiên bản cho cả khung: Go, mọi gói npm và Helm chart phát hành cùng số.
10.2 Semver và API công khai
Patch là sửa lỗi; minor là thêm tính năng, vẫn tương thích; major là có thay đổi phá vỡ. API công khai của khung gồm:
package Go ngoài internal/, interface Module, Deps, các hook;
export của gói npm, tên slot, tên token CSS;
khoá trong webkit.yaml và biến môi trường;
HTTP API lõi (tab Chuẩn API);
mã tính năng và hành vi đã mô tả ở mục 3.
10.3 Ngừng hỗ trợ và nhịp phát hành
Đánh dấu ngừng hỗ trợ ở bản minor (// Deprecated:, @deprecated, cảnh báo log khi chạy), giữ ít nhất 3 tháng, chỉ xoá ở major kế tiếp.
Minor khoảng mỗi tháng; major tối đa 6 tháng một lần, kèm hướng dẫn chuyển đổi và codemod khi làm được; major trước nhận bản vá bảo mật thêm 6 tháng.
Repo khung: mỗi PR kèm changeset; Changesets sinh PR “Version Packages” và CHANGELOG, phát hành khi PR đó được merge; chế độ nhóm fixed giữ cùng số.
Repo dự án: Renovate tự mở PR nâng webkit; patch tự merge khi CI xanh; minor và major cần người duyệt.
Mỗi bản phát hành ghi ma trận tương thích: Go, Node, PostgreSQL, Kubernetes tối thiểu.
10.4 Quy trình thay đổi khung
Nhu cầu mới ghi thành issue trên repo khung, nêu ít nhất một dự án cần.
Thay đổi hợp đồng (Module, slot, khoá cấu hình, API lõi) cần ADR và duyệt của người duy trì khung.
Tính năng vào khung khi là năng lực nền hoặc có hai dự án cần; còn lại ở lại dự án.
Mọi tính năng mới có mã ở mục 3, test, story (nếu là giao diện) và changeset.
examples/hello trong repo khung PHẢI build và qua e2e trên mỗi PR.
11. Checklist tuân thủ cho dự án
Dùng khi tạo dự án mới và trước mỗi lần lên production.
Khởi tạo
☐ Repo sinh bằng create-webkit-app; không chứa bản sao mã khung
☐ webkit.yaml đủ khoá bắt buộc; bí mật chỉ nằm trong Secret
☐ Mỗi module có schema DB riêng và namespace i18n trùng tên
☐ Brand chỉ đổi --wk-primary và logo; build qua kiểm tương phản
API và quyền
☐ Mọi endpoint có trong spec module, qua Spectral, không có thay đổi phá vỡ chưa duyệt
☐ Mọi route có x-permission hoặc x-public; handler kiểm tại đúng phạm vi
☐ Quyền mới đã khai báo vai trò mặc định nhận nó
☐ Danh sách, tìm kiếm, xuất đều lọc quyền trong SQL; đối tượng ngoài quyền chỉ được đếm
Dữ liệu và audit
☐ Mọi thao tác ghi có audit cùng transaction, đã che trường nhạy cảm
☐ Đối tượng sửa được có cột version; PATCH/PUT/DELETE yêu cầu If-Match
☐ Migration chỉ mở rộng; đã chạy thử trên bản sao dữ liệu thật
☐ Handler sự kiện và job idempotent
Giao diện
☐ Trang dựng từ mẫu; đủ 4 trạng thái; quyền khai báo ở route và menu
☐ Không ghi mã màu trực tiếp; prod luôn kèm chữ “PROD”
☐ Không còn khoá i18n thiếu; axe không báo lỗi mức nghiêm trọng
Lên production
☐ CI mẫu đủ bước và xanh; test bảo mật bắt buộc ở mục 6 đã qua
☐ Trang Hệ thống không còn cảnh báo cấu hình nới lỏng (hoặc có ADR giải thích)
☐ Dashboard, cảnh báo, backup đã bật; đã diễn tập khôi phục ít nhất một lần
☐ Super admin đầu tiên tạo bằng CLI; ít nhất 2 super admin đang hoạt động
SSO, truy cập và dữ liệu cá nhân
☐ SSO: IdP đăng ký redirect_uri chính xác; đã thử đăng nhập, liên kết, đăng xuất từ IdP, user bị khoá ở IdP
☐ Ở chế độ enforced có đúng 1–2 tài khoản khẩn cấp, đã thử cảnh báo khi dùng
☐ Super admin dùng passkey
☐ Thông báo xử lý dữ liệu cá nhân đã được đơn vị chủ quản duyệt và đưa lên
☐ Pentest độc lập đã xong, không còn lỗi mức cao; DAST xanh
☐ Container, NetworkPolicy, TLS, mã hoá lúc lưu đạt SEC-18 đến SEC-23; WAL archiving và bản sao lưu mã hoá đã bật
☐ Hồ sơ đề xuất cấp độ an toàn hệ thống thông tin đã được đơn vị chủ quản lập (nếu thuộc diện)
Chuẩn API
Tab này là chuẩn API bắt buộc cho lõi webkit và mọi module. Nền tảng: Zalando RESTful API Guidelines, Google AIP (136 custom method, 158 phân trang), RFC 9457 cho lỗi, RFC 7396 cho PATCH. Mức PHẢI/NÊN theo mục 1 của tab Bộ chuẩn khung.
1. Nguyên tắc
API là REST, OpenAPI 3.1 là nguồn chân lý: spec được review và merge trước code; code server và client sinh từ spec, không viết tay struct request/response.
Mọi endpoint là thao tác chuẩn (list, get, create, update, delete) trên tài nguyên danh từ số nhiều. Việc không diễn đạt được bằng thao tác chuẩn mới dùng custom method.
Lõi và module chung một base path /api/v1 và chung một không gian tên tài nguyên; đường dẫn trùng giữa module thì khung không khởi động.
1.1 Đặt tên
Thành phần
Quy ước
Đúng
Sai
Base path
/api/v1, chỉ version chính
/api/v1/users
/api/v1.2/users
Path segment
Danh từ số nhiều, chữ thường, kebab-case, không / cuối
/role-bindings
/roleBinding/, /getRoles
Lồng cấp
Tối đa 2 cấp, chỉ khi con không tồn tại ngoài cha
/groups/{group_id}/members
3 cấp trở lên
Tham số path
snake_case, hậu tố _id (hoặc _code cho khoá tự nhiên)
{user_id}, {role_id}
{userId}, {id2}
Query param, trường JSON
snake_case; mảng dùng danh từ số nhiều
owner_user_id, labels
ownerUserId, label_list
Enum
Chuỗi snake_case chữ thường
&quot;pending_mfa&quot;
&quot;PENDING&quot;, 1
Boolean
Tiền tố is_ / has_, không bao giờ null
&quot;is_system&quot;: false
&quot;system&quot;: null
Header
Hyphenated-Pascal-Case
Idempotency-Key
x_request_id
operationId
camelCase, động từ + danh từ
listUsers, resetUserMfa
users_get
Quyền
đối_tượng:hành_động
user:manage
UserManage
Hành động audit
đối_tượng.hành_động
role_binding.create
CreateBinding
Hai điểm lệch Zalando có chủ đích: giữ tiền tố /api vì API và SPA dùng chung một domain; enum viết thường để khớp giá trị lưu trong Postgres.
1.2 Phương thức HTTP
Phương thức
Dùng cho
Idempotent
Thành công
GET
Đọc một đối tượng hoặc danh sách; không có tác dụng phụ
Có
200
POST (collection)
Tạo mới
Có khi gửi Idempotency-Key
201 + Location
PATCH
Sửa một phần theo JSON Merge Patch
Có
200 + đối tượng sau khi sửa
PUT
Thay toàn bộ một tập nhỏ có nghĩa thay thế (vd. mật khẩu)
Có
200 hoặc 204
DELETE
Xoá thật; chỉ cho đối tượng không cần giữ lịch sử (binding, thành viên, token, quan hệ)
Có
204
POST {path}:{verb}
Custom method
Ghi trong spec
200 hoặc 202
Đối tượng có lịch sử (user, nhóm, service account, đối tượng nghiệp vụ chính của module) KHÔNG ĐƯỢC có DELETE; “xoá” là custom method chuyển trạng thái (:disable, :archive, :retire) để audit luôn trỏ về được.
1.3 PATCH
Content-Type: application/merge-patch+json. Trường không gửi là giữ nguyên; gửi null là xoá giá trị (chỉ với trường cho phép rỗng).
Object lồng (labels, attrs) merge theo khoá: {&quot;labels&quot;: {&quot;sla&quot;: null}} chỉ xoá nhãn sla. Mảng luôn bị thay cả.
Gửi trường chỉ đọc trả 422 read_only_field; gửi trường lạ trả 422 unknown_field. Ngược lại, client PHẢI bỏ qua trường lạ trong phản hồi để server thêm trường mà không tăng version.
1.4 Custom method (AIP-136)
Dùng khi thao tác là chuyển trạng thái có tác dụng phụ, cần quyền riêng, hoặc không ứng với một trường. Chỉ sửa một trường bình thường thì dùng PATCH.
Cú pháp : + động từ camelCase sau ID hoặc collection: POST /users/{user_id}:disable, POST /users/{user_id}:resetMfa.
Luôn POST; method chỉ đọc dùng GET. Body là object JSON (có thể {}), phản hồi là tài nguyên sau thao tác. Thay đổi đối tượng đã có thì cần If-Match.
Thao tác có hậu quả rộng (:move, :archive) PHẢI hỗ trợ dry_run: true để xem trước.
Nếu bước thử ở tuần 1 cho thấy oapi-codegen hoặc router không xử lý được dấu :, khung đổi toàn bộ sang POST /{tài_nguyên}/{id}/actions/{verb} cho mọi dự án cùng lúc, giữ nguyên tên động từ.
1.5 Ngoại lệ có chủ đích
Hai nhóm endpoint theo chuẩn giao thức riêng, không theo quy ước REST ở trên, và được đánh dấu trong spec để lint bỏ qua:
Luồng trình duyệt của SSO (/auth/sso/{provider_id}/authorize, /callback, /backchannel-logout), đánh dấu x-browser-flow: true: dùng GET có tác dụng phụ và trả 302 theo OpenID Connect; không cần CSRF token vì được bảo vệ bằng state, nonce, PKCE; lỗi trả bằng chuyển hướng về /login?error=&lt;mã&gt; thay vì problem+json.
SCIM 2.0 (/scim/v2/*), đánh dấu x-protocol: scim: theo RFC 7643 và RFC 7644 (tên trường camelCase, lỗi theo schema lỗi của SCIM, phân trang startIndex/count) để IdP nào hỗ trợ SCIM cũng nối được.
2. Định dạng dữ liệu
Loại
Quy định
Ví dụ
Mã hoá
JSON UTF-8; Content-Type: application/json

ID
Chuỗi UUIDv7; tham chiếu = tên quan hệ + _id; khoá tự nhiên (mã quyền, loại đối tượng) dùng code
&quot;owner_user_id&quot;: &quot;0193b5c2-...&quot;
Thời điểm
Hậu tố _at, RFC 3339, UTC có Z
&quot;created_at&quot;: &quot;2026-12-10T02:15:00Z&quot;
Ngày
Hậu tố _on, YYYY-MM-DD
&quot;expires_on&quot;: &quot;2027-03-01&quot;
Khoảng thời gian
Số giây nguyên, hậu tố _seconds
&quot;ttl_seconds&quot;: 900
Số tiền, số lớn
Chuỗi thập phân khi vượt 2^53 hoặc cần chính xác
&quot;amount&quot;: &quot;1250000.00&quot;
Chuỗi đa ngôn ngữ
Object theo mã ngôn ngữ
{&quot;vi&quot;: &quot;Máy chủ&quot;, &quot;en&quot;: &quot;Server&quot;}
Nhãn
Object chuỗi–chuỗi; khoá [a-z0-9_.-]{1,63}, giá trị tối đa 255 ký tự
{&quot;region&quot;: &quot;hn&quot;}
URL
Chỉ http/https, tối đa 2.048 ký tự

Trường vắng và null
Trường tuỳ chọn chưa có giá trị thì vắng mặt; null chỉ dùng khi “rỗng” có nghĩa riêng (vd. PATCH disable_at: null để gỡ lịch vô hiệu hoá)

Dạng tóm tắt
Khi tham chiếu được expand, trả kiểu *Ref (id, tên và vài trường nhận dạng)
&quot;owner_user&quot;: {&quot;id&quot;: &quot;...&quot;, &quot;name&quot;: &quot;...&quot;}
Trường do server điền (id, created_at, updated_at, status của đối tượng có vòng đời, đường dẫn) đánh dấu readOnly trong spec.
3. Xác thực và header
3.1 Hai cách xác thực
Cách
Dùng cho
Cách gửi
CSRF
Cookie phiên
Giao diện web
__Host-session, HttpOnly, Secure, SameSite=Lax
Bắt buộc với mọi request ghi, kể cả các bước đăng nhập: header Csrf-Token lấy từ POST /auth/sessions hoặc GET /auth/sessions/current; server kiểm thêm Origin
API token
Script, CI, service account
Authorization: Bearer &lt;prefix&gt;_&lt;32 ký tự&gt;
Không cần
Gửi cả hai trong một request trả 400 invalid_request.
API token KHÔNG ĐƯỢC gọi /auth/* và /me/* (trừ GET /me), nên token lộ không tự sinh thêm token hay đổi MFA được.
Quyền hiệu lực của token là phần giao giữa quyền ghi trên token và quyền hiện tại của chủ, tính lại ở mỗi request; chủ bị khoá hoặc vô hiệu hoá thì mọi token trả 401.
Không bật CORS: API không trả Access-Control-Allow-Origin.
401 luôn kèm WWW-Authenticate.
3.2 Header request
Header
Bắt buộc khi
Ghi chú
Content-Type
Có body
application/json; PATCH dùng application/merge-patch+json; tải file dùng multipart/form-data
Csrf-Token
Request ghi bằng cookie phiên

If-Match
PATCH, PUT, DELETE, custom method thay đổi đối tượng đã có
Thiếu trả 428, lệch trả 412
If-None-Match
Không
GET trả 304 nếu chưa đổi
Idempotency-Key
Không (giao diện luôn gửi khi tạo; script NÊN gửi)
UUID do client sinh
Accept-Language
Không
vi (mặc định) hoặc en, áp cho thông điệp lỗi
Accept
Không
text/csv trên endpoint danh sách hỗ trợ xuất nhỏ
Request-Id
Không
Client tự gửi để nối log; không gửi thì server sinh
Background-Request
Không
true cho request tự động của giao diện (hỏi trạng thái job, đếm thông báo); không gia hạn phiên
3.3 Header response
Header
Khi nào
Request-Id
Mọi response
ETag
GET, PATCH, PUT một đối tượng; dạng &quot;v12&quot; theo cột version
Location
201, 202
Retry-After
429, 503
RateLimit-Policy, RateLimit
Mọi response có giới hạn
Idempotent-Replayed: true
Trả lại kết quả cũ của cùng Idempotency-Key
Deprecation, Sunset
Endpoint sắp bỏ
Cache-Control: no-store
Mọi response có dữ liệu sau đăng nhập
Allow
405
4. Danh sách: phân trang, lọc, sắp xếp
Mọi endpoint danh sách PHẢI phân trang bằng token ngay từ đầu (AIP-158), vì thêm phân trang sau này là thay đổi phá vỡ.
{  &quot;items&quot;: [ { &quot;id&quot;: &quot;0193b5c2-...&quot;, &quot;name&quot;: &quot;prod&quot; } ],  &quot;next_page_token&quot;: &quot;eyJrIjoi...&quot;,  &quot;total_size&quot;: 1284}
Tham số
Quy tắc
page_size
Mặc định 50, tối đa 200; lớn hơn thì tự hạ về 200, không báo lỗi
page_token
Chuỗi mờ, ký HMAC, chứa khoá sắp xếp cuối + id + checksum bộ lọc. Token bị sửa, hoặc đổi bộ lọc mà vẫn gửi token cũ, trả 400 invalid_request
next_page_token
Vắng mặt là trang cuối
include_total
true mới trả total_size (đếm tốn chi phí)
order_by
Danh sách trường, tiền tố - là giảm dần: order_by=-updated_at,name; chỉ trường liệt kê trong spec; server luôn thêm id làm khoá phụ
fields
Chọn trường trả về: fields=id,name,attrs.ip_address; id luôn có
expand
Nhúng dạng tóm tắt của đối tượng tham chiếu: expand=owner_user
items dùng chung cho mọi danh sách (thay vì tên theo tài nguyên như AIP) để giao diện dùng một hàm phân trang chung.
4.1 Cú pháp lọc
Kiểu
Cú pháp
Ví dụ
Bằng
trường=giá_trị
status=active
Một trong nhiều
Phẩy
status=active,locked
Khoảng thời gian
&lt;trường&gt;_after / &lt;trường&gt;_before
updated_after=2026-12-01T00:00:00Z
Nhãn
label=key:value, lặp lại là AND; label=key là có nhãn
label=region:hn&amp;label=sla:gold
Thuộc tính động
attrs.&lt;tên&gt;=giá_trị, chỉ trường đánh dấu lọc được
attrs.engine=postgresql
Theo phạm vi của module
Chỉ có khi module đăng ký ScopeProvider. scope=&lt;module&gt;.&lt;type&gt;:&lt;id&gt; gồm cả phạm vi con nếu module khai báo cha – con; recursive=false là chỉ phạm vi đó
scope=inventory.environment:0193...
Tìm tự do
q, tối thiểu 2 ký tự
q=10.10.20.15
Mọi danh sách tự động bị giới hạn trong phạm vi người gọi có quyền xem; bộ lọc chỉ thu hẹp thêm, không bao giờ mở rộng. Endpoint trả về đồ thị hoặc quan hệ PHẢI trả hidden_count cho phần ngoài quyền thay vì tên.
5. Ghi: chống ghi đè, idempotency, thao tác dài
5.1 ETag và If-Match
Mọi đối tượng sửa được có ETag lấy từ cột version. Thay đổi đối tượng đã có PHẢI gửi If-Match. Hai người cùng mở một đối tượng thì người lưu sau nhận 412 etag_mismatch thay vì âm thầm ghi đè; giao diện hiện bản mới và cho sửa lại.
5.2 Idempotency-Key
Server lưu khoá cùng dấu vân tay (SHA-256 của người gọi, method, path, body) trong 24 giờ.
Tình huống
Kết quả
Gửi lại cùng khoá, cùng body
Trả đúng response cũ, kèm Idempotent-Replayed: true
Cùng khoá, khác body
422 idempotency_key_reused
Request trước chưa xong
409 idempotency_key_in_progress
Áp cho: POST tạo mới, POST /imports, :commit, và custom method có tác dụng phụ không idempotent tự nhiên (gửi email, tạo token).
Việc ghi nhận hoàn tất chỉ là best-effort: nếu ghi vào kho lỗi sau khi handler đã commit, lần gửi lại cùng khoá sau khi hết lease có thể chạy lại, nên route không bao giờ được phép chạy lặp phải dùng module.TransactionalReplay.
5.3 Thao tác dài
Thao tác có thể chạy quá khoảng 2 giây PHẢI chạy nền:
Trả 202 Accepted kèm Location tới tài nguyên theo dõi: tài nguyên có trạng thái riêng (/imports/{id}, /exports/{id}) hoặc job chung /jobs/{job_id}.
Client hỏi trạng thái bằng GET, gửi Background-Request: true, giãn cách tăng dần (1 giây, 2, 4, tối đa 10).
Trạng thái kết thúc: succeeded, failed (kèm error dạng problem), cancelled, expired. Kết quả nằm trong result hoặc tài nguyên đích.
Người tạo nhận thông báo job_finished nếu đã bật.
Thao tác ghi nhiều đối tượng (:batchCreate, :batchUpdate) là tất cả hoặc không gì, tối đa 200 đối tượng; lỗi trả 422 kèm danh sách ID lỗi.
6. Lỗi
Mọi lỗi trả Content-Type: application/problem+json theo RFC 9457, kèm mã lỗi ổn định code. Client PHẢI rẽ nhánh theo code, KHÔNG ĐƯỢC đọc title hay detail để quyết định.
{  &quot;type&quot;: &quot;https://&lt;app.base_url&gt;/errors/validation_failed&quot;,  &quot;title&quot;: &quot;Dữ liệu không hợp lệ&quot;,  &quot;status&quot;: 422,  &quot;detail&quot;: &quot;2 trường không hợp lệ&quot;,  &quot;instance&quot;: &quot;/api/v1/users&quot;,  &quot;code&quot;: &quot;validation_failed&quot;,  &quot;request_id&quot;: &quot;01JF2Q8M4ZK9P7W3T6YV5R2N1C&quot;,  &quot;errors&quot;: [    { &quot;pointer&quot;: &quot;/email&quot;, &quot;code&quot;: &quot;invalid_format&quot;, &quot;message&quot;: &quot;Email không hợp lệ&quot; },    { &quot;parameter&quot;: &quot;page_size&quot;, &quot;code&quot;: &quot;out_of_range&quot;, &quot;message&quot;: &quot;Phải từ 1 đến 200&quot; }  ]}
type trỏ tới trang mô tả lỗi; code là phần cuối của type.
title, message theo Accept-Language.
pointer là JSON Pointer (RFC 6901) tới trường lỗi trong body; lỗi ở query param dùng parameter.
request_id trùng header Request-Id và log server.
Lỗi có thêm dữ liệu riêng gắn trường mở rộng: required_permission (403), conflicting_id (409 already_exists), violating_count (409 in_use).
6.1 Mã trạng thái
HTTP
Khi nào
200
GET, PATCH, PUT, custom method xong ngay
201
POST tạo mới, kèm Location
202
Việc chạy nền, kèm Location
204
DELETE, đăng xuất, thao tác không có nội dung trả về
304
GET có If-None-Match trùng ETag
400
JSON sai cú pháp, query sai kiểu, page token hỏng
401
Chưa đăng nhập, phiên hết hạn, chưa qua MFA; kèm WWW-Authenticate
403
Đã đăng nhập, xem được đối tượng nhưng không có quyền làm việc này; sai CSRF; cần phiên nâng cấp
404
Không tồn tại hoặc không có quyền xem
405
Phương thức không hỗ trợ; kèm Allow
409
Trùng khoá, chuyển trạng thái sai, đối tượng đang được dùng
412
If-Match không khớp
413
File vượt giới hạn
415
Sai Content-Type
422
Đúng cú pháp nhưng sai dữ liệu
428
Thiếu If-Match
429
Vượt giới hạn; kèm Retry-After
500, 503
Lỗi server, đang bảo trì; không lộ chi tiết nội bộ
6.2 Danh mục mã lỗi
code
HTTP
Ý nghĩa
invalid_request
400
JSON hỏng, query sai kiểu, page token sai hoặc không khớp bộ lọc, gửi cả cookie và token
unauthenticated
401
Chưa đăng nhập, token sai, chủ token bị khoá hoặc vô hiệu hoá
mfa_required
401
Phiên đang chờ bước MFA
session_expired
401
Quá thời gian nghỉ hoặc tuyệt đối, hoặc nhập sai MFA quá 5 lần
invalid_credentials
401
Sai email, mật khẩu hoặc mã MFA (không nói rõ cái nào)
account_locked
401
Tài khoản bị admin khoá; chỉ trả sau khi mật khẩu đúng
csrf_failed
403
Thiếu hoặc sai CSRF token, Origin
permission_denied
403
Thiếu quyền; kèm required_permission
reauthentication_required
403
Cần gọi :reauthenticate trước
not_found
404
Không tồn tại hoặc không được xem
method_not_allowed
405
Sai phương thức
already_exists
409
Trùng khoá duy nhất trong phạm vi người gọi xem được; kèm conflicting_id
invalid_state_transition
409
Chuyển trạng thái không hợp lệ
in_use
409
Đang được dùng (vai trò còn binding, nhóm còn quyền...)
immutable
409
Sửa hoặc xoá đối tượng hệ thống
last_super_admin
409
Thao tác sẽ làm hệ thống không còn super admin hoạt động
self_action_forbidden
409
Tự khoá, tự vô hiệu hoá, tự thu hồi phiên hiện tại
idempotency_key_in_progress
409
Request cùng khoá đang xử lý
not_ready
409
Tài nguyên nền chưa xong (vd. tải file xuất khi job chưa chạy xong)
etag_mismatch
412
Đối tượng đã bị sửa
payload_too_large
413
File vượt giới hạn
unsupported_media_type
415
Sai Content-Type
validation_failed
422
Có mảng errors theo trường
idempotency_key_reused
422
Cùng khoá nhưng body khác
if_match_required
428
Thiếu If-Match
rate_limited
429
Vượt giới hạn
internal
500
Lỗi không lường trước
unavailable
503
Đang bảo trì, DB không sẵn sàng
local_login_disabled
403
Đăng nhập bằng mật khẩu khi SSO ở chế độ enforced và tài khoản không thuộc danh sách khẩn cấp; chỉ trả sau khi mật khẩu đúng
idp_managed
409
Sửa dữ liệu do IdP hoặc SCIM quản lý (thành viên nhóm nguồn idp/scim, tên và email của user do SCIM cấp)
privacy_notice_required
403
User chưa xem phiên bản hiện tại của thông báo xử lý dữ liệu cá nhân (giao diện hiện thông báo rồi gửi lại)
Mã lỗi theo trường (errors[].code của 422): required, invalid_format, too_short, too_long, out_of_range, not_in_enum, unknown_field, read_only_field, duplicate, not_found_reference, not_allowed_parent, not_allowed_type, invalid_token, weak_password, breached_password.
Module CÓ THỂ thêm mã lỗi riêng, PHẢI có tiền tố tên module (inventory.cycle_detected) và PHẢI dùng một mã trạng thái HTTP ở bảng 6.1.
Mã lỗi của luồng SSO trả qua /login?error=&lt;mã&gt;: sso_state_mismatch, sso_invalid_token, sso_email_not_verified, sso_not_provisioned, sso_domain_not_allowed, sso_mfa_not_satisfied, sso_link_failed, sso_idp_error. Giao diện hiện thông điệp theo mã kèm request_id; mã không tiết lộ email hay tài khoản có tồn tại hay không.
7. Giới hạn tần suất
Nhóm
Giới hạn mặc định
POST /auth/sessions
Trễ tăng dần theo cặp (tài khoản, IP); 20 lần/phút/IP
:verifyMfa, :confirmMfa
5 lần sai mỗi phiên chờ, sau đó huỷ phiên (401 session_expired); tính chung bộ đếm với sai mật khẩu
:reauthenticate
5 lần/15 phút/tài khoản
POST /auth/password-reset-requests
3 lần/giờ/email
POST /auth/password-resets, /auth/invitation-acceptances, /auth/email-change-confirmations
10 lần/giờ/IP
API thường
600 request/phút/người dùng hoặc token (limits.api_per_minute)
Đọc danh sách
Cảnh báo bảo mật khi một người đọc quá 20.000 bản ghi/giờ
POST /imports, POST /exports
20 lần/giờ/người dùng
GET /search
60 lần/phút/người dùng
/auth/sso/*/authorize, /callback
30 lần/phút/IP
/auth/sso/*/backchannel-logout
60 lần/phút, chỉ nhận từ dải IP của IdP nếu đã khai báo
/scim/v2/*
300 request/phút/token SCIM
POST /client-errors
30 lần/phút/phiên; vượt thì bỏ qua im lặng
Bộ đếm của nhóm /auth lưu trong Postgres (auth_throttle) để đúng khi chạy nhiều replica và không mất khi pod khởi động lại; giới hạn API thường để trong bộ nhớ từng replica là chấp nhận được. Module khai báo giới hạn riêng bằng extension x-rate-limit trong spec.
8. Danh mục endpoint lõi
Toàn bộ endpoint khung cung cấp sẵn cho mọi dự án. Đường dẫn tính từ /api/v1 (trừ health check). Cột Quyền: permission cần có, toàn hệ thống hoặc tại phạm vi module nếu binding có phạm vi; “—” là chỉ cần đăng nhập; “công khai” là không cần; “nâng cấp” là cần phiên nâng cấp. Lỗi chung (401, 403, 404, 422 validation_failed, 429) không nhắc lại; thay đổi đối tượng đã có luôn cần If-Match và có thể trả 412, 428. Kiểu dữ liệu ở mục 9.
8.1 Xác thực /auth
Đăng nhập là tạo tài nguyên phiên, đăng xuất là xoá nó; không có /login, /logout.
Endpoint
Mô tả và body
Quyền
Kết quả
POST /auth/sessions
Bước 1: {email, password}; kiểm Origin; đặt cookie phiên chờ MFA
công khai
201 Session (pending_mfa hoặc mfa_enrollment_required, có csrf_token); 401 invalid_credentials, account_locked
POST /auth/sessions/current:verifyMfa
Bước 2: {code} hoặc {recovery_code}; đổi ID phiên; sai 5 lần huỷ phiên
phiên chờ MFA
200 Session; 401 invalid_credentials, session_expired
POST /auth/sessions/current:enrollMfa
Lần đầu: sinh secret TOTP, {}
phiên chờ đăng ký
200 {otpauth_uri, secret}
POST /auth/sessions/current:confirmMfa
{code}; kích hoạt phiên, trả mã khôi phục một lần duy nhất
phiên chờ đăng ký
200 Session + recovery_codes[10]
GET /auth/sessions/current
Phiên hiện tại kèm csrf_token
phiên bất kỳ
200 Session
POST /auth/sessions/current:reauthenticate
{code}; mở phiên nâng cấp 15 phút
—
200 {elevated_until}
DELETE /auth/sessions/current
Đăng xuất, xoá cookie
phiên bất kỳ
204
POST /auth/password-reset-requests
{email}; luôn trả 202 dù email có tồn tại hay không
công khai
202
POST /auth/password-resets
{token, new_password}; huỷ mọi phiên cũ; token loại reactivate dẫn sang đăng ký MFA
công khai
204, hoặc 201 Session (mfa_enrollment_required); 422 invalid_token, weak_password, breached_password
POST /auth/invitation-acceptances
{token, password, name?}
công khai
201 Session (mfa_enrollment_required)
POST /auth/email-change-confirmations
{token}
công khai
204
GET /auth/sso/providers
IdP đang bật để vẽ nút ở trang đăng nhập, kèm chế độ SSO
công khai
200 {mode, providers: [{id, name}]}
GET /auth/sso/{provider_id}/authorize
?return_to= (đường dẫn tương đối); sinh state, nonce, PKCE, đặt cookie __Host-sso
công khai
302 tới IdP
GET /auth/sso/{provider_id}/callback
?code=&amp;state=&amp;iss=; kiểm theo SSO-02, SSO-03; tạo phiên
cookie __Host-sso
302 về return_to, /login/link, /login/mfa hoặc /login?error=
POST /auth/sso/{provider_id}/backchannel-logout
logout_token (form) theo OIDC Back-Channel Logout; kiểm chữ ký, iss, aud, events, không có nonce; huỷ phiên theo sid hoặc sub
IdP (token ký)
200; 400 nếu token sai
POST /auth/sessions/current:confirmLink
{password, code}: xác nhận liên kết danh tính SSO với tài khoản local có sẵn (SSO-05); sai 5 lần huỷ phiên
phiên pending_link
200 Session; 401 invalid_credentials, session_expired
POST /auth/sessions/current:webauthnChallenge
Lấy challenge cho bước MFA bằng passkey; sau đó gửi :verifyMfa với {webauthn_assertion}
phiên chờ MFA
200 PublicKeyCredentialRequestOptions
8.2 Cá nhân /me
Endpoint
Mô tả và body
Quyền
Kết quả
GET /me
Hồ sơ của mình (token gọi được)
—
200 User
PATCH /me
{name?, locale?}
—
200 User
POST /me/email-changes
{new_email}; gửi link tới email mới, báo email cũ
nâng cấp
202; 409 already_exists
GET, PATCH /me/preferences
Cài đặt cá nhân; cảnh báo bảo mật không tắt được
—
200 UserPreferences + ETag
GET /me/permissions
Không tham số → quyền toàn hệ thống và các phạm vi mình có binding; ?scope= → quyền hiệu lực tại phạm vi đó
—
200 {scope?, permissions[], sources[]}
GET /me/sessions
Phiên đang hoạt động, có is_current
—
200 danh sách
DELETE /me/sessions/{session_id}
Đăng xuất một thiết bị khác
—
204; 409 self_action_forbidden nếu là phiên hiện tại
POST /me/sessions:revokeOthers
{}
—
200 {revoked_count}
GET /me/login-history
Lịch sử đăng nhập 30 ngày (từ audit)
—
200 danh sách
PUT /me/password
{current_password, new_password}; huỷ các phiên khác
—
204; 422 invalid_credentials, weak_password, breached_password
GET /me/mfa-factors
Thiết bị MFA
—
200 danh sách MfaFactor
POST /me/mfa-factors
{type: &quot;totp&quot;, label}; chưa hiệu lực tới khi xác nhận
nâng cấp
201 {id, otpauth_uri, secret}
POST /me/mfa-factors/{factor_id}:confirm
{code}
—
200 MfaFactor
DELETE /me/mfa-factors/{factor_id}
Gỡ thiết bị
nâng cấp
204; 409 in_use nếu là cái cuối
POST /me/recovery-codes:regenerate
Mã cũ hết hiệu lực
nâng cấp
200 {recovery_codes[10]}
GET /me/api-tokens
Token cá nhân (không có giá trị)
—
200 danh sách ApiToken
POST /me/api-tokens
{name, permissions[], scope?, expires_at}; không vượt quyền hiện tại; hạn tối đa 90 ngày
nâng cấp
201 ApiToken + token (chỉ hiện lần này)
DELETE /me/api-tokens/{token_id}
Thu hồi
—
204
GET, POST /me/saved-filters
Danh sách (của mình và được chia sẻ, lọc target); tạo {name, target, query, is_shared?}
—
200 danh sách / 201 SavedFilter; 409 trùng tên
PATCH, DELETE /me/saved-filters/{saved_filter_id}
Chỉ chủ bộ lọc
chủ
200 / 204
GET /me/notifications
Thông báo trong ứng dụng; lọc is_read, type
—
200 danh sách Notification
GET /me/notifications:count
Số chưa đọc (giao diện gửi Background-Request)
—
200 {unread_count}
POST /me/notifications:markRead
{ids[]} hoặc {all: true}
—
200 {updated_count}
8.3 User /users
Quản lý user cần user:manage ở gốc.
Endpoint
Mô tả và body
Quyền
Kết quả
GET /users
Lọc status, group_id, role_id, q, inactive_days; sắp xếp name, email, last_login_at. Người không có user:manage phải gửi q từ 3 ký tự và nhận tối đa 20 UserRef
— / user:manage
200 danh sách
POST /users
Mời: {email, name, locale?, group_ids?, role_bindings?: [{role_id, scope?}]}; email hạn 72 giờ
user:manage
201 User (invited); 409 already_exists
POST /users:batchInvite
{items[]} tối đa 200; tất cả hoặc không gì
user:manage
201 {items: User[]}
GET /users/{user_id}
Chi tiết
user:manage hoặc chính mình
200 User + ETag
PATCH /users/{user_id}
{name?, locale?, disable_at?}
user:manage
200 User
POST /users/{user_id}:resendInvitation
Link cũ hết hiệu lực
user:manage
200; 409 invalid_state_transition
POST /users/{user_id}:revokeInvitation
User chuyển disabled
user:manage
200; 409 invalid_state_transition
POST /users/{user_id}:lock
{reason}; huỷ phiên, token bị từ chối, quyền giữ nguyên
user:manage
200; 409 self_action_forbidden, last_super_admin
POST /users/{user_id}:unlock
{}
user:manage
200
POST /users/{user_id}:disable
{reason, transfer_to_user_id?}; huỷ phiên và token, xoá binding và thành viên nhóm
user:manage
200; 409 self_action_forbidden, last_super_admin
POST /users/{user_id}:enable
Kích hoạt lại, không có vai trò nào
user:manage
200
POST /users/{user_id}:resetMfa
{reason}; xoá MFA và vô hiệu mật khẩu, gửi link kích hoạt 24 giờ
user:manage, nâng cấp
200
POST /users/{user_id}:sendPasswordReset
{}
user:manage
202
GET /users/{user_id}/effective-permissions
Mỗi dòng ghi nguồn (trực tiếp hay qua nhóm); ?scope= để thu hẹp
user:manage
200 {items: [{role, scope?, via}]}
GET /users/{user_id}/sessions
Phiên đang hoạt động
user:manage
200 danh sách
POST /users/{user_id}/sessions:revokeAll
{}
user:manage
200 {revoked_count}
GET /users/{user_id}/ownerships
Thứ user đang sở hữu: service account, token, và mục của module (qua OwnershipProvider)
user:manage
200 {items: [{kind, ref, module}]}
8.4 Nhóm /groups
Endpoint
Mô tả và body
Quyền
Kết quả
GET /groups
Lọc q, member_user_id
—
200 danh sách Group
POST /groups
{name, description?}
group:manage
201 Group; 409 already_exists
GET, PATCH /groups/{group_id}
Chi tiết, sửa {name?, description?}
— / group:manage
200 Group + ETag
DELETE /groups/{group_id}
Chỉ khi không còn binding
group:manage
204; 409 in_use
GET /groups/{group_id}/members
Thành viên
group:manage, hoặc member:manage tại mọi phạm vi nhóm có binding
200 danh sách GroupMember
POST /groups/{group_id}/members
{user_id, expires_at?}; báo người quản lý nhóm
group:manage
201 GroupMember; 409 already_exists
PATCH /groups/{group_id}/members/{user_id}
{expires_at}
group:manage
200
DELETE /groups/{group_id}/members/{user_id}
Bỏ thành viên
group:manage
204
8.5 Service account /service-accounts
Endpoint
Mô tả và body
Quyền
Kết quả
GET /service-accounts
Lọc status, owner_user_id
member:manage; chỉ trả service account người gọi quản lý được (IAM-08)
200 danh sách
POST /service-accounts
{name, description?, owner_user_id}; quyền cấp qua role binding như user
member:manage; service account mới chưa có binding, gán quyền sau theo mục 8.6
201 ServiceAccount
GET, PATCH /service-accounts/{service_account_id}
Sửa {name?, description?, owner_user_id?}
member:manage ở mọi phạm vi service account có binding (IAM-08)
200 + ETag
POST /service-accounts/{service_account_id}:disable, :enable
{reason} / {}; vô hiệu hoá thì mọi token ngừng
member:manage ở mọi phạm vi service account có binding (IAM-08)
200
GET /service-accounts/{service_account_id}/tokens
Token (không có giá trị)
member:manage ở mọi phạm vi service account có binding (IAM-08)
200 danh sách ApiToken
POST /service-accounts/{service_account_id}/tokens
{name, permissions[]?, expires_at}; hạn tối đa 365 ngày
member:manage ở mọi phạm vi service account có binding, nâng cấp; permissions[] không vượt quyền người tạo ở các phạm vi đó, sai thì 403 kèm required_permission
201 ApiToken + token
DELETE /service-accounts/{service_account_id}/tokens/{token_id}
Thu hồi
member:manage ở mọi phạm vi service account có binding (IAM-08)
204
8.6 Phân quyền
Endpoint
Mô tả và body
Quyền
Kết quả
GET /permissions
Danh mục quyền của lõi và mọi module
—
200 danh sách Permission
GET /roles
Vai trò mặc định và tuỳ chỉnh
—
200 danh sách Role
POST /roles
{name, description?, permissions[]}
role:manage
201 Role; 422 nếu quyền không tồn tại
GET, PATCH /roles/{role_id}
permissions gửi lên là thay cả mảng; có dry_run để xem ai bị ảnh hưởng
— / role:manage
200 Role; 409 immutable
DELETE /roles/{role_id}
Chỉ vai trò tuỳ chỉnh không còn binding
role:manage
204; 409 in_use, immutable
GET /role-bindings
Lọc scope (+ include_inherited khi module có phạm vi cha – con; scope=global là chỉ binding toàn hệ thống), subject_type, subject_id, role_id, expires_before
member:manage (toàn hệ thống hoặc tại scope), hoặc binding của chính mình
200 danh sách RoleBinding
POST /role-bindings
{subject_type, subject_id, role_id, scope?, expires_at?}; scope vắng là toàn hệ thống; vai trò chứa quyền GlobalOnly chỉ gán toàn hệ thống; không vượt quyền người gán. Super admin: chỉ cho user, không hạn, cần nâng cấp
member:manage (tại scope của binding nếu có)
201 RoleBinding; 403 permission_denied; 409 already_exists
PATCH /role-bindings/{role_binding_id}
{expires_at} (không áp cho super admin)
member:manage
200
DELETE /role-bindings/{role_binding_id}
Gỡ vai trò
member:manage
204; 409 last_super_admin
8.7 Audit
Endpoint
Mô tả và body
Quyền
Kết quả
GET /audit-events
Lọc occurred_after / occurred_before (mặc định 7 ngày, tối đa 92 ngày), actor_id, action (hỗ trợ tiền tố user.*), module, target_type, target_id, scope, result, batch_id, request_id; chỉ sắp xếp -occurred_at
audit:read; binding có phạm vi chỉ thấy sự kiện thuộc phạm vi đó; sự kiện đăng nhập và user cần audit:read toàn hệ thống
200 danh sách AuditEvent; 400 nếu quá 92 ngày
GET /audit-events/{audit_event_id}
Chi tiết kèm changes
như trên
200 AuditEvent
GET /audit-actions
Danh mục hành động của lõi và module, kèm nhãn, cho bộ lọc
audit:read
200 danh sách {code, label, module}
GET /{tài_nguyên}/{id}/history
Mọi tài nguyên có trang chi tiết PHẢI có endpoint này (lõi sinh sẵn cho user, nhóm, vai trò, service account)
quyền đọc đối tượng
200 danh sách AuditEvent
Xuất audit dùng POST /exports với kind: &quot;core.audit_events&quot;; việc xuất cũng ghi audit.
8.8 Nhập, xuất, job
Endpoint
Mô tả và body
Quyền
Kết quả
POST /imports
multipart/form-data: file (tối đa 10 MB, UTF-8), kind (loại nhập do module đăng ký, vd. inventory.resources), scope (nếu loại nhập khai báo phạm vi), mode (create_only │ upsert), params (JSON theo loại). Bắt đầu kiểm tra, không ghi gì
quyền nhập mà loại khai báo, tại scope nếu có
202 Import (validating); 413; 422 thiếu cột bắt buộc
GET /imports
Lọc created_by, status, kind
quyền nhập
200 danh sách
GET /imports/{import_id}
Trạng thái và tổng kết {to_create, to_update, unchanged, errors}
người tạo hoặc quyền nhập
200 Import + ETag
GET /imports/{import_id}/rows
Từng dòng; lọc status
như trên
200 danh sách {line, status, target_id?, changes[], errors[]}
POST /imports/{import_id}:commit
{skip_errors?}; chỉ khi ready, tối đa 5.000 dòng thay đổi, một transaction
người tạo
202 Import (committing); 409 invalid_state_transition; 412 nếu dữ liệu đã đổi
POST /imports/{import_id}:cancel
Huỷ khi chưa commit
người tạo
200 Import
GET /import-kinds/{kind}/template
File CSV mẫu có dòng tiêu đề đúng
—
200 text/csv
POST /exports
{kind, format: &quot;csv&quot; │ &quot;json&quot;, filter: {...}}; bộ lọc cùng cú pháp với danh sách
quyền xuất mà loại khai báo
202 Export
GET /exports
File xuất của mình
—
200 danh sách
GET /exports/{export_id}
Trạng thái, số dòng
người tạo
200 Export
GET /exports/{export_id}/file
Tải file (giữ 24 giờ), Content-Disposition: attachment
người tạo
200; 409 not_ready; 404 khi hết hạn
GET /jobs/{job_id}
Trạng thái thao tác dài
người tạo hoặc system:manage
200 Job
POST /jobs/{job_id}:cancel
Huỷ job chưa xong (nếu loại job cho huỷ)
người tạo hoặc system:manage
200 Job; 409 invalid_state_transition
GET /jobs
Hàng đợi: lọc kind, status, module
system:manage
200 danh sách Job
POST /jobs/{job_id}:retry
Chạy lại job failed
system:manage
200 Job
8.9 Tìm kiếm, hệ thống, sức khoẻ
Endpoint
Mô tả và body
Quyền
Kết quả
GET /search
?q= (từ 2 ký tự), types=, scope=; gộp kết quả lõi và module, tối đa 20, lọc theo quyền
—
200 {items: SearchResult[]}
GET /meta
Phiên bản khung và module, commit, thời điểm build, tính năng đang bật, ngôn ngữ, loại nhập/xuất, deploy_env
—
200 Meta
GET /settings
Cài đặt hệ thống theo mục (core, từng module); không trả mật khẩu SMTP
system:manage
200 Settings + ETag
PATCH /settings
Merge-patch theo mục; kiểm theo schema mục; gồm chính sách mật khẩu, thời hạn phiên, SMTP, banner, chế độ bảo trì
system:manage, nâng cấp
200 Settings
POST /settings:testEmail
{to}; gửi thư thử qua SMTP đã cấu hình
system:manage
202
GET /healthz
Tiến trình còn sống (ngoài /api/v1)
công khai, chỉ trong cluster
200
GET /readyz
DB, migration sẵn sàng
công khai, chỉ trong cluster
200 / 503
GET /metrics
Metric Prometheus
chỉ trong cluster
200
GET /api/docs
Trang tài liệu API dựng từ spec
—
200 HTML
8.10 SSO, SCIM, passkey, dữ liệu cá nhân
Endpoint
Mô tả và body
Quyền
Kết quả
GET /sso-providers
IdP đã cấu hình trong webkit.yaml, trạng thái kết nối (discovery, JWKS), lần đăng nhập gần nhất; không trả bí mật
system:manage
200 danh sách SsoProvider
POST /sso-providers/{provider_id}:test
Kiểm discovery, JWKS, xác thực client với IdP
system:manage
200 {checks[]}
GET, POST /sso-group-mappings
Ánh xạ {provider_id, idp_group, group_id}; không nhận nhóm có binding super admin
group:manage; POST cần nâng cấp
200 / 201 IdpGroupMapping
DELETE /sso-group-mappings/{mapping_id}
Thành viên nguồn idp của ánh xạ này bị gỡ ở lần đăng nhập kế tiếp hoặc ngay nếu có SCIM
group:manage, nâng cấp
204
GET /users/{user_id}/identities
Danh tính SSO đã liên kết
user:manage
200 danh sách Identity
DELETE /users/{user_id}/identities/{identity_id}
Gỡ liên kết; huỷ phiên của user
user:manage, nâng cấp
204
GET /me/identities
Danh tính SSO của mình (tab Bảo mật)
—
200 danh sách Identity
POST /me/mfa-factors với type: &quot;webauthn&quot;
Đăng ký passkey: trả PublicKeyCredentialCreationOptions; :confirm nhận {attestation}
nâng cấp
201 {id, creation_options}
GET, POST /scim-tokens
Token cho IdP gọi SCIM; giá trị chỉ hiện một lần, hạn tối đa 365 ngày
system:manage, nâng cấp
200 / 201 ScimToken + token
DELETE /scim-tokens/{token_id}
Thu hồi
system:manage
204
/scim/v2/Users, /scim/v2/Groups, /scim/v2/ServiceProviderConfig, /scim/v2/Schemas, /scim/v2/ResourceTypes
Theo RFC 7644: tạo, sửa, active: false (= vô hiệu hoá theo IAM-03), nhóm và thành viên; không xoá cứng user
token SCIM
Theo SCIM
GET /privacy-notice
Phiên bản hiện tại của thông báo xử lý dữ liệu cá nhân
—
200 {version, content, published_at}
PUT /privacy-notice
Phát hành phiên bản mới {content}; mọi user phải xem lại
system:manage, nâng cấp
200
POST /me/privacy-notice:acknowledge
{version}
—
200 {acknowledged_at}
GET /me/personal-data
Toàn bộ dữ liệu cá nhân khung giữ về mình (hồ sơ, danh tính, phiên, lịch sử đăng nhập, quyền)
—
200 JSON, Content-Disposition: attachment
POST /users/{user_id}:anonymize
{reason}; chỉ user disabled; không hoàn tác
user:manage, nâng cấp
200 User; 409 invalid_state_transition
POST /client-errors
{message, stack?, url_path, app_version}; server che dữ liệu rồi ghi log
—
204
9. Kiểu dữ liệu lõi
Viết dạng TypeScript cho gọn; nguồn chân lý là components/schemas trong core.openapi.yaml. ? là có thể vắng; readonly là server tự điền, gửi lên bị từ chối.
// cơ bảntype Id = string;                        // UUIDv7type Timestamp = string;                 // RFC 3339 UTCtype Url = string;                       // http/https, tối đa 2.048 ký tựtype Labels = Record&lt;string, string&gt;;type I18n = { vi: string; en: string };interface Page&lt;T&gt; { items: T[]; next_page_token?: string; total_size?: number }interface Problem {  type: string; title: string; status: number; detail?: string; instance?: string;  code: string; request_id: string;  errors?: { pointer?: string; parameter?: string; code: string; message: string }[];  [extension: string]: unknown;          // required_permission, conflicting_id, violating_count...}// dạng tóm tắt khi expandinterface UserRef  { id: Id; name: string; email: string }interface ScopeRef { module: string; type: string; id: string; name: string; path?: string }   // phạm vi do module đăng ký qua ScopeProvider; trên query: scope=&lt;module&gt;.&lt;type&gt;:&lt;id&gt;// xác thực và cá nhâninterface Session {  readonly id: Id;  readonly status: &quot;pending_mfa&quot; | &quot;mfa_enrollment_required&quot; | &quot;pending_link&quot; | &quot;active&quot;;  readonly user?: UserRef;               // chỉ có khi active  readonly csrf_token: string;  readonly created_at: Timestamp; readonly idle_expires_at: Timestamp; readonly expires_at: Timestamp;  readonly elevated_until?: Timestamp;  readonly is_current?: boolean; readonly ip?: string; readonly user_agent?: string; readonly last_seen_at?: Timestamp;}interface User {  readonly id: Id; readonly email: string; name: string; locale: &quot;vi&quot; | &quot;en&quot;;  readonly status: &quot;invited&quot; | &quot;active&quot; | &quot;locked&quot; | &quot;disabled&quot;;  readonly is_mfa_enrolled: boolean;  disable_at?: Timestamp;  readonly last_login_at?: Timestamp; readonly created_at: Timestamp; readonly updated_at: Timestamp;}interface UserPreferences {  timezone: string;                      // IANA, mặc định &quot;Asia/Ho_Chi_Minh&quot;  date_format: &quot;dd/mm/yyyy&quot; | &quot;yyyy-mm-dd&quot;;  theme: &quot;system&quot; | &quot;light&quot; | &quot;dark&quot;;  table_density: &quot;comfortable&quot; | &quot;compact&quot;;  landing_page: string;                  // đường dẫn trang mở đầu, chỉ trong các route đã đăng ký  table_layouts: Record&lt;string, { columns: string[]; widths?: Record&lt;string, number&gt;; pinned?: string[] }&gt;;  notifications: Record&lt;string, boolean | &quot;off&quot; | &quot;weekly&quot;&gt;;   // khoá = loại thông báo; security_alerts luôn true  readonly updated_at: Timestamp;}interface MfaFactor { readonly id: Id; type: &quot;totp&quot; | &quot;webauthn&quot;; label: string; readonly confirmed_at?: Timestamp; readonly last_used_at?: Timestamp; readonly created_at: Timestamp }interface ApiToken {  readonly id: Id; name: string; readonly prefix: string;   // 8 ký tự đầu để nhận dạng  permissions: string[]; scope?: ScopeRef; expires_at: Timestamp;  readonly last_used_at?: Timestamp; readonly created_at: Timestamp;}interface SavedFilter { readonly id: Id; name: string; target: string; query: string; is_shared: boolean; readonly owner_user_id: Id }interface Notification {  readonly id: Id; readonly type: string;               // vd. &quot;core.access_changed&quot;, &quot;inventory.resource_expiring&quot;  readonly title: string; readonly body?: string; readonly link_path?: string;  readonly is_read: boolean; readonly created_at: Timestamp;}// user, nhóm, máyinterface Group { readonly id: Id; name: string; description?: string; readonly member_count: number; readonly created_at: Timestamp; readonly updated_at: Timestamp }interface GroupMember { readonly user: UserRef; expires_at?: Timestamp; readonly added_by: Id; readonly added_at: Timestamp }interface ServiceAccount {  readonly id: Id; name: string; description?: string; owner_user_id: Id;  readonly status: &quot;active&quot; | &quot;disabled&quot;; readonly created_at: Timestamp; readonly updated_at: Timestamp;}// quyềninterface Permission { code: string; description: I18n; module: string; is_global_only: boolean }interface Role { readonly id: Id; name: string; description?: string; permissions: string[]; readonly is_system: boolean }interface RoleBinding {  readonly id: Id; subject_type: &quot;user&quot; | &quot;group&quot; | &quot;service_account&quot;; subject_id: Id;  role_id: Id; scope?: ScopeRef; expires_at?: Timestamp;   // scope vắng = toàn hệ thống  readonly created_by: Id; readonly created_at: Timestamp;}// audit, job, nhập xuấtinterface AuditEvent {  readonly id: Id; readonly occurred_at: Timestamp;  readonly actor: { type: &quot;user&quot; | &quot;service_account&quot; | &quot;system&quot;; id?: Id; name: string };  readonly action: string; readonly module: string;  readonly target: { type: string; id: Id; name: string };  readonly scope?: ScopeRef;  readonly result: &quot;success&quot; | &quot;denied&quot; | &quot;failed&quot;;  readonly changes?: { field: string; before: unknown; after: unknown }[];  readonly batch_id?: Id; readonly request_id: string; readonly ip: string; readonly user_agent: string;}type JobStatus = &quot;queued&quot; | &quot;running&quot; | &quot;succeeded&quot; | &quot;failed&quot; | &quot;cancelled&quot; | &quot;expired&quot;;interface Job {  readonly id: Id; readonly kind: string; readonly module: string; readonly status: JobStatus;  readonly progress: { total: number; processed: number };  readonly result?: unknown; readonly error?: Problem;  readonly created_by?: Id; readonly created_at: Timestamp; readonly finished_at?: Timestamp;}interface Import {  readonly id: Id; readonly kind: string; readonly scope?: ScopeRef; readonly mode: &quot;create_only&quot; | &quot;upsert&quot;;  readonly status: &quot;validating&quot; | &quot;ready&quot; | &quot;committing&quot; | &quot;succeeded&quot; | &quot;failed&quot; | &quot;cancelled&quot; | &quot;expired&quot;;  readonly summary?: { to_create: number; to_update: number; unchanged: number; errors: number };  readonly created_by: Id; readonly created_at: Timestamp; readonly expires_at: Timestamp;}interface Export {  readonly id: Id; readonly kind: string; readonly format: &quot;csv&quot; | &quot;json&quot;;  readonly status: JobStatus; readonly row_count?: number;  readonly created_by: Id; readonly created_at: Timestamp; readonly expires_at: Timestamp;}// hệ thốnginterface SearchResult { type: string; module: string; id: Id; title: string; subtitle?: string; scope?: ScopeRef; link_path: string }interface Meta {  version: string; commit: string; built_at: Timestamp; deploy_env: string;  modules: { name: string; version: string }[];  features: Record&lt;string, boolean&gt;; locales: string[];  import_kinds: { kind: string; label: I18n; permission: string }[];  export_kinds: { kind: string; label: I18n; permission: string }[];}interface Settings { [section: string]: Record&lt;string, unknown&gt; }   // &quot;core&quot; và từng module, theo schema mục 8 của Bộ chuẩn khung
Kiểu cho SSO, SCIM, passkey:
interface SsoProvider {  readonly id: string; readonly name: string; readonly issuer: string;  readonly status: &quot;ok&quot; | &quot;discovery_failed&quot; | &quot;jwks_failed&quot;;  readonly last_checked_at?: Timestamp; readonly last_login_at?: Timestamp;}interface Identity {  readonly id: Id; readonly provider_id: string; readonly issuer: string; readonly subject: string;  readonly email_at_link: string; readonly linked_at: Timestamp; readonly last_login_at?: Timestamp;}interface IdpGroupMapping { readonly id: Id; provider_id: string; idp_group: string; group_id: Id; readonly created_by: Id; readonly created_at: Timestamp }interface ScimToken { readonly id: Id; name: string; readonly prefix: string; expires_at: Timestamp; readonly last_used_at?: Timestamp; readonly created_at: Timestamp }// GroupMember có thêm: readonly source: &quot;manual&quot; | &quot;idp&quot; | &quot;scim&quot;
10. Chuẩn API cho module và luật lint
10.1 Quy trình OpenAPI-first
Viết spec api/&lt;module&gt;.openapi.yaml (OpenAPI 3.1), tham chiếu kiểu lõi (Problem, Page, UserRef, ScopeRef...) từ core.openapi.yaml thay vì định nghĩa lại. Mỗi operation có operationId, x-permission (hoặc x-public: true), tags: [&lt;module&gt;].
Lint bằng Spectral với bộ luật của khung (bên dưới).
Chặn thay đổi phá vỡ: oasdiff breaking so với nhánh chính; có thay đổi phá vỡ thì CI fail, trừ khi PR được duyệt ra version mới.
Sinh code: oapi-codegen (strict server) cho Go, openapi-typescript và zod cho frontend.
Middleware đọc spec: kiểm x-permission trước handler, kiểm body theo schema, chuẩn hoá lỗi.
Kiểm thử hợp đồng: Schemathesis, cộng ma trận vai trò × endpoint sinh từ x-permission.
Tài liệu: spec lõi và module gộp thành một trang tại /api/docs, kèm changelog theo bản phát hành.
10.2 Bộ luật Spectral của khung
Luật
Kiểm tra
wk-path-kebab-plural
Segment là danh từ kebab-case; động từ chỉ xuất hiện sau :
wk-path-depth
Tối đa 2 cấp lồng
wk-snake-case
Trường, query param, tham số path là snake_case
wk-timestamp-suffix
Trường format: date-time có hậu tố _at; _at phải là date-time
wk-boolean-prefix
Boolean có tiền tố is_ hoặc has_, không nullable
wk-enum-snake
Giá trị enum là snake_case chữ thường
wk-permission
Mọi operation có x-permission hoặc x-public: true; quyền tồn tại trong danh mục
wk-list-pagination
List có page_size, page_token, trả schema Page
wk-problem
Mọi response 4xx/5xx tham chiếu Problem
wk-patch-merge
PATCH chỉ nhận application/merge-patch+json
wk-if-match
PATCH, PUT, DELETE và custom method thay đổi đối tượng khai báo If-Match, response 412, 428
wk-create-location
POST tạo trả 201 kèm Location; 202 kèm Location
wk-no-delete-history
Tài nguyên đánh dấu x-has-history: true không có DELETE
wk-error-code-prefix
Mã lỗi riêng của module có tiền tố tên module
wk-operation-id
operationId camelCase, duy nhất toàn dự án
wk-readonly
id, created_at, updated_at đánh dấu readOnly
wk-protocol-exception
Chỉ endpoint đánh dấu x-browser-flow hoặc x-protocol: scim được bỏ qua các luật REST; chúng phải nằm dưới /auth/sso/ hoặc /scim/v2/
10.3 Checklist khi thêm một endpoint
☐ Diễn đạt được bằng thao tác chuẩn chưa? Nếu chưa mới dùng custom method
☐ Quyền đúng; nếu module có phạm vi thì kiểm tại đúng phạm vi của đối tượng
☐ Danh sách có phân trang, lọc quyền trong SQL, order_by khai báo rõ
☐ Ghi có If-Match, audit cùng transaction, Idempotency-Key khi tạo
☐ Thao tác rộng có dry_run; thao tác dài trả 202
☐ Phản hồi không lộ đối tượng ngoài quyền (chỉ hidden_count)
☐ Có test quyền, test hợp đồng, và ví dụ trong spec
11. Phiên bản và ngừng hỗ trợ API
Không phá vỡ, không tăng version: thêm endpoint, thêm trường tuỳ chọn, thêm giá trị enum (client PHẢI chịu được giá trị enum lạ), thêm mã lỗi.
Phá vỡ: đổi tên hoặc bỏ trường, đổi kiểu, đổi ngữ nghĩa, thêm tham số bắt buộc, siết quyền của endpoint đang có. Phải ra /api/v2 cho những endpoint bị ảnh hưởng; v1 chạy song song ít nhất 6 tháng.
Ngừng hỗ trợ: endpoint sắp bỏ đánh dấu deprecated: true trong spec và trả header Deprecation cùng Sunset kèm ngày; khung ghi metric số lần gọi endpoint đã deprecated theo từng token để biết ai còn dùng.
API lõi theo phiên bản của khung: thay đổi phá vỡ API lõi chỉ có ở bản major của webkit và có hướng dẫn chuyển đổi.
Nguồn tham khảo
Zalando RESTful API Guidelines
Google AIP-136: Custom methods
Google AIP-158: Pagination
RFC 9457: Problem Details for HTTP APIs
RFC 7396: JSON Merge Patch
IETF draft: Idempotency-Key HTTP Header

