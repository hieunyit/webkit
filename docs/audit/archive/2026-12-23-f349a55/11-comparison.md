# 11 — So sánh với framework/nền tảng tương đương (Agent 11 — Framework Researcher)

Ngày truy cập nguồn ngoài: 2026-12-23. Prefix finding: CMP. Chỉ đọc repo + tra cứu nguồn chính thức (trang dự án, GitHub, docs). Không gửi nội dung repo, tên người hay URL repo ra ngoài; chỉ tìm theo tên framework công khai.

## 1. Phạm vi & phương pháp

- Đọc: `docs/audit/00-project-overview.md`, `docs/spec.md` (đầu tài liệu, mục 1-2), `docs/ARCHITECTURE.md`, `docs/PERF.md` (đầu), grep `docs/DECISIONS.md`/`docs/adr` tìm tên framework khác.
- Tra cứu web: 5 đối tượng so sánh (bảng 1). Công cụ fetch trả về tóm tắt do mô hình nhỏ sinh ra; các trang GitHub trả "Releases trống" nên **không xác minh được số phiên bản/ngày phát hành** cho ABP, Directus, Refine (ghi "chưa xác minh").
- Giới hạn: không chạy/benchmark framework nào; không đọc mã nguồn các đối tượng so sánh; không tìm hiểu IdP ngoài (Keycloak, Zitadel...) và các framework Go admin (GoAdmin, Encore) — nằm ngoài các ứng viên đã chọn.

### Vì sao chọn 5 đối tượng (webkit = modular monolith nội bộ có auth/MFA/SSO/RBAC/audit/jobs/privacy + shell React)

| Đối tượng | Lý do chọn |
|---|---|
| **ABP Framework** (.NET) | Gần nhất về mục tiêu: modular monolith enterprise, multi-tenancy, audit, permission, background job, settings, localization dựng sẵn |
| **Django + Django Admin** | Chuẩn thực tế cho back-office nội bộ "batteries included"; docs tự định vị cho "internal management tool" |
| **Directus** (Node/Vue) | Nền tảng backend-có-Studio trên SQL (Postgres...), RBAC/policy, flows, extension — hướng "platform" |
| **PocketBase** (Go) | Cùng ngôn ngữ Go, 1 binary, auth + admin UI + extend bằng Go — đối trọng "nhẹ" |
| **Refine** (React) | Phía frontend: meta-framework React cho admin/internal tool, có authProvider/accessControl/auditLog |

Loại: GoAdmin/Pagoda/Encore.go/Strapi/Filament/React-Admin — không đủ độ phủ tính năng hoặc trùng vai với đối tượng đã chọn (lựa chọn chủ quan, nêu rõ).

## 2. Tóm tắt

- webkit **không** thuộc nhóm "web framework thuần": cạnh tranh trực diện nhất với ABP (open-source phần lõi, nhiều module quản trị là Pro/trả phí) và Django+Admin (+ package bên thứ ba cho MFA).
- Điểm khác biệt có thật: một binary Go + SPA React nhúng, MFA/WebAuthn/SSO/IAM/audit/privacy/jobs **trong lõi miễn phí**, hợp đồng OpenAPI 3.1 hai chiều với route + quyền (`TestRBAC07_...`), cách ly plugin theo DB role. Phần "cách ly plugin" không thấy ở 5 đối tượng trong các trang đã đọc (chỉ là "không thấy", chưa chứng minh vắng mặt).
- Điểm yếu cạnh tranh: **không có cộng đồng, release, tài liệu công khai, hay bằng chứng sử dụng thực tế**; repo private, chưa có tag. Mọi đối tượng so sánh đều có cộng đồng/phát hành công khai.
- Docs của repo **không** có so sánh/lý do "không dùng X" (grep: không có kết quả cho pocketbase/directus/django/abp/refine/keycloak...) → lý do tự xây chưa được ghi lại.
- Hiệu năng: **không so sánh được** (xem CMP-06).
- Khuyến nghị: giữ định vị "lõi quản trị nội bộ + compliance, Go một binary"; đóng băng/đơn giản hoá phần ít bằng chứng giá trị (xem mục 6).

## 3. Bảng so sánh (nguồn ở mục 7)

Ký hiệu: "cvx" = chưa xác minh.

| Tiêu chí | webkit (repo, HEAD f349a55) | ABP | Django + Admin | Directus | PocketBase | Refine |
|---|---|---|---|---|---|---|
| Ngôn ngữ/runtime | Go 1.26 + React/TS | .NET/ASP.NET Core | Python; bản stable docs: 6.1.5 | TS/Node + Vue (suy từ trang GitHub; cvx đầy đủ) | Go; docs v0.43.3 | React/TS (frontend) |
| Kiến trúc | modular monolith, 1 binary + SPA, Postgres bắt buộc + Redis bắt buộc | modular monolith + DDD, multi-tenancy; có template microservice (trả phí) | monolith MVC; admin sinh từ model | backend bọc SQL DB + Studio; REST+GraphQL | 1 file, SQLite nhúng, realtime | headless, nối backend qua data provider |
| Triết lý | chuẩn hoá có kiểm tra tự động (RFC2119 trong spec; CI chặn) | opinionated enterprise architecture | batteries-included; admin "chỉ dùng nội bộ, không xây toàn bộ front end quanh nó" | "flexible backend", non-tech có Studio | đơn giản, 1 file | tách logic nghiệp vụ khỏi UI |
| Auth/MFA/SSO | trong lõi (TOTP, WebAuthn, OIDC) | Identity/OpenIddict/Account là module **Pro** (trả phí) | core admin không có 2FA; phải thêm django-otp / django-two-factor-auth | có 2FA (hàm `users_me_tfa_enable`); SSO cvx | OAuth2, OTP email, MFA (từ v0.23); không mô tả RBAC | cung cấp authProvider (hợp đồng), không phải backend |
| Phân quyền | RBAC + binding theo phạm vi, permission `đối_tượng:hành_động` | Permission management (module) | permission theo model; docs cảnh báo lọc queryset thủ công | field-level, policy-based | API rules theo collection; superuser bỏ qua | accessControlProvider (hợp đồng) |
| Audit | lõi, append-only (cvx độ bền — thuộc agent khác) | module Audit Logging | LogEntry/history_view trong admin (chi tiết cvx — trang bị cắt) | activity/revisions cvx | cvx | auditLogProvider (hợp đồng) |
| Jobs/Privacy | jobs/outbox, privacy (DSAR, anonymize) trong lõi | Background jobs (Hangfire/Quartz...), **GDPR là Pro** | cần Celery/khác (cvx, không tra) | Flows (sự kiện/lịch/webhook) | job scheduling trong Go/JS | không có |
| API | REST, OpenAPI 3.1 làm nguồn chân lý, codegen | cvx | tuỳ dự án (DRF ngoài core) | REST + GraphQL tự sinh | REST-style + SDK JS/Dart | tiêu thụ API ngoài |
| Mở rộng | Module Go; plugin 3 mức cô lập (đang tạm dừng) | module + plug-in modules | app/ModelAdmin hooks | custom endpoints, hooks, interfaces, modules | Go framework hooks / JS VM | provider + UI kit |
| Performance (số công bố so sánh được) | docs/PERF.md: 1 máy dev, k6, dữ liệu tổng hợp | cvx | cvx | cvx | cvx | N/A | **Không so sánh được** |
| Tài liệu/hệ sinh thái | docs nội bộ tiếng Việt dày; chưa công khai | docs chính thức; hệ module/theme; 14.5k sao | docs chính thức rất đầy đủ | docs chính thức; 39.3k sao | 61.6k sao | 36.2k sao |
| Bảo trì/tương thích | SemVer cam kết, nhưng chưa phát hành; [Unreleased] có breaking | repo ghi 48.7k commit; docs mới nhất 11.0 (preview 11.1) | chính sách LTS công khai (5.2 LTS đến 4/2028 — số này từ chính sách Django, không từ trang đã fetch, cvx) | cvx | docs: "chưa đảm bảo tương thích ngược trước v1.0.0"; không khuyến nghị cho ứng dụng production quan trọng | cvx |
| Giấy phép | cvx (private) | LGPL-3.0 core; module Pro trả phí | cvx (không tra trong phiên này) | MSCL 1.0 (dẫn xuất Fair Core License); doanh nghiệp >5M USD doanh thu & >50 nhân sự dùng tính năng nâng cao/enterprise cần giấy phép thương mại | MIT | MIT |
| Learning curve | cao với người ngoài (spec dài, nhiều quy tắc PHẢI) — nhận định, cvx | cao (DDD) — nhận định | thấp-trung | thấp cho non-dev | thấp | trung |
| Chi phí chuyển đổi | rất cao: schema riêng mỗi module, contract OpenAPI, quyền `x-permission` gắn route | cao | cao | cao | thấp-trung | thấp (thay lớp UI) |

Biến động nguồn: PocketBase — docs ghi v0.43.3, trang releases GitHub ghi v0.40.6 và banner "archived by the owner on Oct 26, 2026, read-only", ghi bản mới sẽ lấy từ ganigeorgiev.com. Hai nguồn không khớp; **không kết luận được** trạng thái bảo trì (cvx). Nó cũng cảnh báo: phụ thuộc một maintainer là rủi ro thật cho mọi dự án nhỏ, kể cả webkit.

## 4. Điểm mạnh cạnh tranh (có bằng chứng)

1. **Lõi compliance miễn phí, đóng gói sẵn**: ABP để Identity, GDPR... ở tầng Pro (abp.io/docs, abp.io/pricing, truy cập 2026-12-23); Django không có 2FA trong core (django-otp docs). webkit có `go/internal/core/{auth,sso,iam,rbac,audit,privacy,...}` (`ls go/internal/core`).
2. **Kỷ luật hợp đồng API↔quyền kiểm tự động**: `docs/DECISIONS.md:108` — test hai chiều mọi route có trong spec và ngược lại, kèm `x-permission`. Các đối tượng so sánh chỉ cung cấp hợp đồng provider (Refine) hoặc API sinh tự động (Directus); chưa thấy cơ chế tương đương trong trang đã đọc.
3. **Một binary + SPA nhúng, stateless ≥2 replica, cổng ops riêng** (`docs/spec.md` mục 2; `docs/ARCHITECTURE.md:47`) — triển khai đơn giản hơn ABP/Django+Celery+...; gần PocketBase nhưng PocketBase dùng SQLite.
4. **Cách ly plugin theo DB role + watchdog** (`docs/DECISIONS.md:315-352`) — không thấy ở 5 đối tượng (chưa chứng minh vắng mặt).

## 5. Findings

### [CMP-01] Không ghi lại lý do tự xây so với giải pháp sẵn có
- Severity: Medium · Priority: P1 · Confidence: Medium · Status: Confirmed (về việc thiếu tài liệu)
- File: docs/DECISIONS.md, docs/ARCHITECTURE.md, docs/spec.md, docs/adr/ · Lines: n/a · Component: docs/định vị
- Evidence: `grep -i -E 'pocketbase|directus|django|abp|refine|react-admin|keycloak|casbin|ory|zitadel' docs/DECISIONS.md docs/ARCHITECTURE.md docs/spec.md docs/adr/*` chỉ trả các khớp chuỗi ngẫu nhiên (vd. "ory" trong từ khác) — không có phần so sánh/"alternatives considered" nào.
- Root cause: docs viết cho nội bộ đã đồng thuận định hướng.
- Impact: người ngoài (và chính đội sau này) không thể đánh giá khi nào nên dùng webkit thay vì ABP/Django/Directus; khó bảo vệ trước câu hỏi "sao không dùng IdP có sẵn".
- Recommendation: viết 1 ADR "Positioning & alternatives" (≤2 trang): 4-5 phương án, tiêu chí, kết luận, điều kiện xem lại.
- Alternative: ghi ngay trong README mục "Khi nào KHÔNG nên dùng webkit".
- Effort: S · Breaking change: No
- Verification: ADR tồn tại, được duyệt, README dẫn chiếu.

### [CMP-02] Có thể đang dựng lại IAM/SSO mà chưa chứng minh giá trị cộng thêm so với IdP ngoài (giả thuyết)
- Severity: Low · Priority: P2 · Confidence: Low · Status: Unverified (không tìm hiểu IdP ngoài trong phiên này)
- File: go/internal/core/{auth,sso,iam} · Component: auth/IAM
- Evidence: spec mục 1-2 bắt buộc dùng thư viện chuẩn (go-oidc, go-webauthn, argon2) — tức tự tích hợp nhưng không tự viết giao thức; đó là cách làm hợp lý. Chưa thấy tài liệu so với Keycloak/Zitadel.
- Root cause/Impact: nếu khách hàng enterprise đã có IdP, webkit vẫn tự quản MFA, user, session → trùng lặp quản trị. webkit đã có SSO OIDC (giảm một phần).
- Recommendation: không đổi kiến trúc. Chỉ xác nhận (trong ADR của CMP-01) kịch bản "IdP bên ngoài là nguồn user duy nhất" được hỗ trợ đến đâu (JIT provisioning, tắt đăng nhập cục bộ). Chưa đủ dữ liệu để đề xuất gỡ.
- Effort: S · Breaking change: No · Verification: tài liệu hoá + test e2e SSO-only.

### [CMP-03] Không có đa tenant / cây tổ chức — khoảng trống so với ABP (ý định thiết kế)
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed
- Evidence: `docs/spec.md` thuật ngữ "Phạm vi": "Khung không có cây tổ chức riêng; không có phạm vi nghĩa là toàn hệ thống". ABP có hạ tầng multi-tenancy (abp.io/docs).
- Impact: không phù hợp SaaS đa tenant; phù hợp mục tiêu "app nội bộ" nên **không phải lỗi**.
- Recommendation: ghi rõ non-goal trong README/ADR. Không thêm tính năng.
- Effort: XS · Breaking change: No

### [CMP-04] Frontend: shell tự xây song song với hệ sinh thái headless đã có (Refine)
- Severity: Low · Priority: P2 · Confidence: Low · Status: Unverified (chưa so sánh chất lượng shell)
- Evidence: Refine (MIT, github.com/refinedev/refine, 36.2k sao) cung cấp authProvider/accessControlProvider/auditLogProvider, UI kit AntD/MUI/Mantine/Chakra/Tailwind. webkit có `web/packages/webkit-{core,ui,app,testkit}` ~41k dòng TS/TSX (overview).
- Impact: chi phí bảo trì UI shell + design system riêng; bù lại là tích hợp chặt với hợp đồng OpenAPI/quyền/slot plugin mà Refine không có sẵn. Không có bằng chứng Refine thay thế được các phần đó (chưa thử).
- Recommendation: không đổi. Tập trung vào phần Refine không làm (trang chuẩn IAM/audit/jobs/privacy, slot). Cân nhắc không mở rộng thêm thành phần UI chung chung.
- Effort: n/a · Breaking change: Unknown

### [CMP-05] Thiếu "bằng chứng cộng đồng/tin cậy" so với mọi đối tượng so sánh
- Severity: Medium · Priority: P1 (nếu mục tiêu mở nguồn/ngoài tổ chức) · Confidence: High · Status: Confirmed
- Evidence: overview mục 1, 9: repo private, 0 tag, publish đang tạm dừng; đối tượng so sánh có sao/commit công khai (PocketBase 61.6k, Directus 39.3k, Refine 36.2k, ABP 14.5k sao theo GitHub 2026-12-23).
- Impact: với enterprise bên ngoài, rủi ro "bus factor" và hỗ trợ dài hạn là lý do từ chối đầu tiên; docs 70 commit/6 ngày do agent sinh (overview mục 11) chưa có lịch sử vận hành thực tế.
- Recommendation: mục tiêu nội bộ thì bỏ qua; mục tiêu mở rộng thì cần phát hành bản đầu, 1-2 case study vận hành thật, và chính sách hỗ trợ.
- Effort: L · Breaking change: No · Verification: có tag phát hành, tài liệu hỗ trợ, ≥1 deployment ngoài dev.

### [CMP-06] Hiệu năng không thể so sánh
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed
- Evidence: `docs/PERF.md`: "Đo trên một máy dev... cùng máy... không phải cam kết" (50k users, k6, pool 10). Không tìm số công bố tương đương (cùng workload CRUD+audit+RBAC) cho ABP/Django/Directus/PocketBase.
- Impact: mọi so sánh hiệu năng sẽ là suy đoán → không đưa ra.
- Recommendation: không dùng PERF.md làm luận điểm marketing; nếu cần, benchmark tự chạy cùng kịch bản (chưa làm).
- Effort: n/a · Breaking change: No

### [CMP-07] Điểm khác biệt chính (cách ly plugin) đang tạm dừng — lợi thế chưa thành giá trị thực tế
- Severity: Info · Priority: P3 · Confidence: Medium · Status: Likely
- Evidence: overview mục 7: plugin dừng từ 2026-12-14; `docs/DECISIONS.md:315-352` mô tả watchdog/role-isolation tinh vi. Chưa có plugin bên thứ ba nào ngoài `plugins/inventory` (tham chiếu).
- Impact: độ phức tạp lớn (migration bằng role plugin, watchdog `pg_terminate_backend`) cho nhu cầu chưa được chứng minh bởi người dùng thật.
- Recommendation: giữ đóng băng như quyết định hiện tại; không mở rộng đến khi có ít nhất một nhu cầu plugin bên ngoài thực.
- Effort: n/a · Breaking change: No

### [CMP-08] Độ rộng tính năng lõi lớn so với bằng chứng sử dụng
- Severity: Medium · Priority: P2 · Confidence: Low · Status: Unverified (không có dữ liệu sử dụng)
- Evidence: 17 core component (`ls go/internal/core`): gồm mcp, reports/reporting, search, dataio, storage, privacy; dự án đầu tiên duy nhất là Inventory (spec mục 1). Đối tượng như Django/PocketBase giữ lõi nhỏ và để hệ sinh thái bổ sung.
- Impact: bề mặt bảo trì (≈83k dòng Go) lớn so với 1 dự án dùng; rủi ro chậm ổn định. Không đánh giá cao chỉ vì nhiều tính năng.
- Recommendation: dùng tiêu chí "có ≥2 dự án/chủ sở hữu thật cần" trước khi thêm; xem xét đưa `mcp`, `reports/datasets` thành module tuỳ chọn (cần phân tích chi phí/migration trước — chưa đủ dữ liệu để đề xuất gỡ).
- Alternative: đo mức dùng thật (route hit, bật/tắt) trước khi quyết.
- Effort: M · Breaking change: Có thể (nếu đổi thành tuỳ chọn)

## 6. Trả lời trực tiếp

- **Lợi thế cạnh tranh:** lõi bảo mật/compliance (MFA, SSO, IAM, audit, privacy) đóng gói miễn phí trong 1 binary Go; hợp đồng API/quyền kiểm tự động; vận hành đơn giản (Postgres + Redis). Đối thủ gần nhất (ABP) để nhiều module tương đương ở tầng trả phí (nguồn: abp.io/docs, abp.io/pricing).
- **Vì sao developer chọn:** nhóm đã dùng Go + React + Postgres cần back-office nội bộ có sẵn compliance và không muốn tự dựng lại; muốn kiểm tra tự động tuân thủ chuẩn. Không đủ bằng chứng cho lý do khác.
- **Còn thiếu:** cộng đồng/phát hành công khai (CMP-05), tài liệu định vị (CMP-01), multi-tenancy (CMP-03, ý định), hệ sinh thái module/theme, hỗ trợ ngoài tổ chức.
- **Có dựng lại thứ đã có mà không thêm giá trị không?** Chưa chứng minh được là có. Auth dùng thư viện chuẩn (không tự viết giao thức). Phần có rủi ro trùng lặp: shell UI so với Refine (CMP-04) và IAM so với IdP ngoài (CMP-02) — cả hai chưa đủ dữ liệu để kết luận.
- **Nên tập trung:** lõi IAM/RBAC/audit/auth, hợp đồng OpenAPI + test, trải nghiệm trang quản trị chuẩn, vận hành (Helm, runbook), tài liệu định vị.
- **Nên đơn giản hoá/loại bỏ (đề xuất có điều kiện, chưa phải kết luận):** không mở rộng plugin isolation (CMP-07); đánh giá lại mcp/reports/datasets thành tuỳ chọn (CMP-08); không thêm đa tenant (CMP-03).

## 7. Nguồn ngoài (truy cập 2026-12-23)

- ABP: https://github.com/abpframework/abp (14.5k sao, LGPL-3.0, phiên bản cvx); https://abp.io/docs/en/abp/latest/ (docs mới nhất 11.0, 11.1 preview; liệt kê module Pro: Identity, OpenIddict, GDPR, SaaS, v.v.); https://abp.io/pricing (Community/Team/Business/Enterprise).
- Django admin: https://docs.djangoproject.com/en/stable/ref/contrib/admin/ (docs 6.1.x; trích "recommended use is limited to an organization's internal management tool"); https://docs.djangoproject.com/en/stable/releases/ (6.1.5, ngày cvx); https://django-otp-official.readthedocs.io/ và https://django-two-factor-auth.readthedocs.io/ (2FA qua package ngoài).
- Directus: https://github.com/directus/directus (39.3k sao, MSCL 1.0, phiên bản cvx); https://directus.com/docs; https://directus.com/docs/configuration/security-limits (chỉ xác nhận 2FA gián tiếp).
- PocketBase: https://github.com/pocketbase/pocketbase (61.6k sao, MIT); https://pocketbase.io/docs/ (v0.43.3); https://pocketbase.io/docs/authentication/ (OAuth2, OTP, MFA); https://github.com/pocketbase/pocketbase/releases (v0.40.6; banner archived 2026-10-26) — mâu thuẫn giữa nguồn.
- Refine: https://github.com/refinedev/refine (36.2k sao, MIT); https://refine.dev/docs/ (hiển thị "5.xx.xx", không phải số cụ thể).

## 8. Đề xuất điểm hạng mục: Vị thế cạnh tranh — 6/10

- Đạt: lõi compliance trọn gói, hợp đồng kiểm tự động, triển khai gọn, khác biệt rõ so với ABP (phí) và Django (thiếu 2FA core).
- Trừ: không cộng đồng/phát hành/case study (CMP-05); không ghi lý do tự xây (CMP-01); độ rộng lõi chưa chứng minh (CMP-08); không so sánh hiệu năng được.
- Confidence: Thấp-Trung (so sánh dựa trên docs đối thủ qua công cụ tóm tắt; nhiều ô "cvx"; không chạy thử đối thủ).
- Điều kiện nâng điểm: ADR định vị, bản phát hành đầu + ≥1 deployment thực, số liệu sử dụng cho từng core component.

## 9. Chưa xác minh được

- Số phiên bản/ngày release của ABP, Directus, Refine, Django 6.1.5; giấy phép Django (không tra).
- Hỗ trợ SSO/audit/revisions của Directus và audit của PocketBase (trang đã đọc không nêu).
- Tình trạng bảo trì thật của PocketBase (nguồn mâu thuẫn).
- Hiệu năng đối thủ trên workload tương đương; mức độ so sánh learning curve (nhận định chủ quan).
- Có/không IdP bên ngoài (Keycloak/Zitadel...) và framework Go admin (GoAdmin, Encore.go) tốt hơn cho một số kịch bản — không khảo sát.
