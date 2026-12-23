# 11 — So sánh framework (CMP) — Framework Researcher

Ngày truy cập mọi nguồn ngoài: **2026-12-23**. Phạm vi nội bộ: `origin/master` 2a0e09e (chỉ đọc 00-project-overview.md, ARCHITECTURE.md, DECISIONS.md, spec.md, ADR-redis.md; không đọc docs/audit khác).

## 1. Phạm vi & phương pháp

- Câu hỏi: webkit (Go + React, modular monolith cho back-office nội bộ, có sẵn auth/MFA/SSO/SCIM, IAM/RBAC, audit, jobs, import/export, reports, privacy, MCP, plugin cô lập, authorization gắn transaction) so với các lựa chọn thay thế thực tế thì khác gì, thiếu gì, có dựng lại thứ đã có sẵn không.
- Nguồn: trang chính thức (docs/GitHub/pricing) qua WebFetch. WebFetch dùng mô hình nhỏ tóm tắt nên số liệu "Releases" trống trên GitHub = **chưa xác minh**. Không có benchmark công bố so sánh được => mục hiệu năng ghi "not comparable".
- Tìm trong repo: **không có tài liệu "alternatives considered"** so với ABP/Django/Directus/Refine (grep docs/ không thấy so sánh nào ngoài Keycloak làm IdP và "River hoặc tương đương" ở spec.md:73). Đây là một khoảng trống tài liệu, xem CMP-01.
- Chọn 4 đối tượng (lý do): **ABP Framework** (gần nhất về triết lý: modular monolith, module Identity/Permission/Audit/Jobs/Tenant dựng sẵn, "enterprise opinionated"); **Django + Django Admin** (chuẩn de-facto cho internal admin, hệ sinh thái lớn nhất, điểm đối chứng "batteries included"); **Directus** (backend + admin app dựng sẵn từ DB, có RBAC/SSO/flows, đối thủ trực tiếp cho "không viết code CRUD"); **Refine** (React framework cho admin/internal tools, đối chứng riêng cho tầng frontend). Không đưa vào: PocketBase, Encore.go (không phải admin framework hướng IAM/enterprise; **chưa khảo sát**), Laravel+Filament (**chưa khảo sát**, nhiều khả năng tương tự Django về vị trí).
- Giới hạn: không chạy/benchmark đối thủ; không đánh giá chất lượng mã của họ; một số trường (số release, ngày phát hành mới nhất) không lấy được.

## 2. Tóm tắt

- webkit không cạnh tranh trực diện với một sản phẩm đơn: nó ghép **(a) khung admin kiểu ABP/Django-admin, (b) IAM/IdP-client đầy đủ kiểu Keycloak-client, (c) lớp plugin cô lập có phê duyệt capability**. Tổ hợp này là điểm khác biệt, không từng thành phần riêng lẻ.
- Khác biệt mạnh nhất và khó sao chép: **plugin cô lập + capability approval + authorization gắn transaction + MCP tích hợp** trên nền Go một binary. Không đối thủ nào trong 4 nhóm công bố tính năng tương đương (xem bảng; "không thấy trong tài liệu đã đọc" khác với "không có").
- So với ABP: webkit trống về **multi-tenancy, UI theme/template, hệ sinh thái module thương mại, cộng đồng**; bù lại là Go/Postgres, không phí license, bảo mật theo thiết kế (SCIM, WebAuthn, privacy đã có sẵn thay vì module Pro).
- So với Django: Django mạnh hơn rất nhiều về ecosystem/tài liệu/độ chín, nhưng tài liệu auth mặc định không nêu MFA/SSO/SCIM (cần gói ngoài) -> đó là khoảng webkit lấp.
- So với Directus/Refine: Directus là data-first (từ schema DB), Refine là chỉ frontend và "access control" là phía client; webkit enforce phía server theo guard bắt buộc ở Build.
- Rủi ro lớn nhất không phải kỹ thuật mà là **chấp nhận/bền vững**: private, chưa tag, chưa publish, một maintainer chính (suy ra từ lịch sử/ADR, **Likely**), phạm vi cực rộng (Go ~92k dòng non-test) => chi phí bảo trì và bus factor.
- Khả năng "dựng lại thứ đã có": hàng đợi job tự viết (`go/internal/core/jobs` ~3.5k dòng kể cả test; `river` không có trong go.mod), SSO/OIDC, SCIM, MFA là các thành phần đã có thư viện/dịch vụ chuẩn (go-oidc, go-webauthn đã dùng). Chi tiết ở CMP-03.

## 3. Bảng so sánh

Mọi cột "ngoài" dẫn nguồn ở mục 7. "N/S" = không nêu trong trang đã đọc (không có nghĩa là không có). Ghi chú về webkit lấy từ repo.

| Tiêu chí | webkit | ABP Framework | Django + Django Admin | Directus | Refine |
|---|---|---|---|---|---|
| Phiên bản/ngày (23/12/2026) | 1.0.0 trong README, chưa tag, private | docs "11.0 (latest)", 11.1 preview [A1] | Django 6.1.4 là mới nhất theo download page; trang releases ghi 6.1.5 (hai trang lệch nhau, **chưa xác minh**); 5.2 LTS hỗ trợ mở rộng đến 04/2028 [D1,D2] | GitHub: không lấy được release (chưa xác minh) [R1] | MIT; release không lấy được (chưa xác minh) [F1] |
| Giấy phép | Private | LGPL-3.0 (core), module Pro thương mại [A2,A3] | N/S (không đọc trang license; BSD theo hiểu biết chung, **chưa xác minh**) | Monospace Sustainable Core License 1.0 (source-available; miễn phí dưới 5M USD doanh thu & 50 nhân viên theo trang GitHub) [R1] | MIT [F1] |
| Kiến trúc | Modular monolith Go, kernel + core component + plugin; Postgres bắt buộc, Redis bắt buộc (ADR-redis, sửa đổi 2026-12-14) | Modular, `AbpModule` + `[DependsOn]`, .NET/ASP.NET Core [A1] | MTV monolith Python, app mô-đun | Backend Node/TS dựng API từ schema DB, Studio Vue [R1] | Chỉ frontend React, headless, 15+ connector backend [F1] |
| Triết lý | Opinionated, secure-by-default, build-fail nếu route thiếu guard | Opinionated enterprise architecture [A2] | "Admin chỉ dành cho công cụ quản lý nội bộ, không dùng làm toàn bộ front end" [D3] | Data-first headless | Headless, bring-your-own-backend |
| Auth/MFA/SSO | OIDC SSO, WebAuthn, MFA, SCIM tích hợp | Module Account/Identity/OpenIddict (một số bản Pro) [A1] | Tài liệu auth mặc định không nêu MFA/OIDC/SAML/SCIM; trỏ tới giải pháp cộng đồng [D4] | OpenID, OAuth2, LDAP, SAML; SCIM N/S; 2FA có endpoint [R2,R3] | Provider phía client; server do bạn lo [F2] |
| RBAC/authorization | RBAC + scope, guard bắt buộc, SQL-level gate cho plugin | Permission Management module [A1] | Quyền theo model; theo instance qua hook `ModelAdmin` [D4] | Policy + role + item rule + field permission, cộng dồn [R4] | `can()` phía client; "won't enforce access control by itself" [F2] |
| Audit | Có sẵn (audit trong cùng transaction) | Audit Logging (+ Pro) [A1] | LogEntry của admin: chưa xác minh trong phần đã đọc | N/S (activity/revisions không xác nhận) | "audit logs & document versioning" nêu ở mức mô tả [F1] |
| Jobs/background | Tự viết, outbox | Background Jobs module [A1] | Cần Celery/khác (ngoài lõi, **chưa xác minh trong trang đã đọc**) | Flows (chưa đọc chi tiết) | Không áp dụng |
| Privacy/GDPR | Core (anonymize-copy, role riêng) | GDPR (Pro) [A1] | N/S | N/S | N/S |
| Plugin/extension | Plugin cô lập, capability approval, egress allowlist, workspace | Module dạng assembly (cùng process, không cô lập theo nội dung tìm được) | Reusable apps (cùng process) | Extensions (chưa đọc) | Tuỳ UI kit |
| Multi-tenancy | Không thấy trong tài liệu đã đọc (Unverified) | Tenant Management module [A1] | N/S | N/S | N/S |
| MCP/AI | MCP server + Developer MCP + docs/ai cho agent | ABP có "AI Agent subscription" bán riêng [A3]; MCP riêng **chưa xác minh** | N/S | Có rate-limit cho MCP OAuth => hỗ trợ MCP tồn tại [R5] | N/S |
| Hiệu năng | docs/PERF.md số riêng của webkit (không so sánh được) | not comparable | not comparable | not comparable | not comparable |
| Chi phí | Chi phí vận hành tự thân | Community $0; Team $2,999, Business $5,999, Enterprise $9,999 một lần [A3] | Miễn phí | Miễn phí dưới ngưỡng, trả phí trên ngưỡng (giá chưa xác minh) | Miễn phí (core) |
| Độ chín/cộng đồng | 311 commit trong 12 ngày, chưa phát hành | ~14.5k star [A2] | Không lấy số; nhiều năm, 5.2 LTS [D2] | ~39.3k star [R1] | ~36.2k star [F1] |
| Switching cost từ webkit | — | Cao (đổi ngôn ngữ/ORM/UI) | Cao | Trung bình-cao (đổi mô hình dữ liệu) | Thấp-trung bình (chỉ UI, nhưng mất guard server) |

## 4. Findings

### [CMP-01] Không có tài liệu "alternatives considered" / định vị so với đối thủ
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: docs/DECISIONS.md, docs/adr/ (chỉ ADR-redis.md) · Component: Tài liệu chiến lược
- Evidence: `grep -il "ABP\|Directus\|Django\|Refine\|PocketBase"` trong docs/ chỉ trả về các file không phải so sánh; docs/adr chỉ có một ADR. spec.md:73 "River hoặc tương đương" nhưng go.mod không có river.
- Root cause: Quyết định "tự xây" nhiều thành phần chưa được ghi kèm lý do và phương án thay thế.
- Impact: Người đánh giá/đội mới không biết vì sao không dùng ABP/Django/Keycloak; khó bảo vệ trước câu hỏi "build vs buy".
- Recommendation: Viết 1 ADR "Positioning & build-vs-buy" với bảng ở mục 3, nêu rõ khán giả mục tiêu (đội Go, back-office nội bộ, yêu cầu bảo mật cao, UI tiếng Việt).
- Effort: S · Breaking change: No
- Verification: ADR có trong docs/adr, được README link.

### [CMP-02] Giá trị khác biệt (plugin cô lập + capability approval + tx-bound authz) chưa có đối chứng bên ngoài
- Severity: Info · Priority: P2 · Confidence: Medium · Status: Likely
- Evidence: Trong các trang chính thức đã đọc, không thấy ABP/Django/Directus/Refine mô tả cô lập plugin có phê duyệt capability hay authorization gắn transaction. Kết luận này chỉ phản ánh phạm vi đã đọc, không phải khảo sát toàn diện.
- Impact: Đây là lý do chọn webkit mạnh nhất nhưng nếu không có người dùng cần "bên thứ ba/AI-agent viết plugin chạy không tin cậy" thì chi phí phức tạp không bù lại (xem CMP-04).
- Recommendation: Định nghĩa 1-2 kịch bản bắt buộc (ví dụ: plugin do đội khác/agent sinh ra, cần phê duyệt trước khi đọc dữ liệu IAM) và đưa vào README như lý do cốt lõi.
- Effort: XS · Breaking change: No

### [CMP-03] Một số thành phần dựng lại thứ đã có giải pháp chuẩn (khả năng trùng lặp giá trị)
- Severity: Medium · Priority: P2 · Confidence: Medium · Status: Likely (chưa kiểm thử so sánh)
- File: go/internal/core/jobs (3509 dòng gồm test), go/internal/core/sso, go/internal/core/auth · Component: Core
- Evidence: spec.md:73 chấp nhận "River hoặc tương đương" nhưng go.mod không chứa river; spec.md:562 tự nhận SAML đi qua Keycloak (tức SSO RP tự viết + dựa IdP ngoài). Nội dung hàng đợi job tự viết chưa so với River/asynq trong audit này.
- Root cause/Impact: Hàng đợi job, SCIM server, MFA/WebAuthn flow, session là vùng tinh vi; tự duy trì làm tăng gánh bảo mật và bus factor. Điều này **không có nghĩa** là sai: transactional outbox gắn authz tx có thể là lý do chính đáng.
- Recommendation: Với từng mục (jobs, SCIM, MFA), ghi vào ADR lý do không dùng thư viện chuẩn; nếu lý do chỉ là "chưa cần", cân nhắc đổi sang thư viện. Không đề xuất đại tu ngay: lợi ích = giảm bề mặt bảo trì; chi phí = migration job table và test lại; rủi ro breaking cao nhưng chưa release nên thấp hơn bình thường.
- Effort: L · Breaking change: Yes (nội bộ)

### [CMP-04] Phạm vi quá rộng so với một nhóm bảo trì nhỏ
- Severity: Medium · Priority: P1 · Confidence: Medium · Status: Likely
- Evidence: overview: Go ~92k dòng non-test, 17 core component, 311 commit/12 ngày, chưa tag. Memory dự án: "Base first — plugin tạm dừng", trong khi AGENTS.md khuyến nghị plugin cho nghiệp vụ mới (overview mục 7).
- Impact: Đối thủ có hàng chục/trăm contributor (ABP, Django) hoặc đội thương mại (Directus). webkit phải bảo vệ lợi thế bằng độ chính xác bảo mật, không bằng độ rộng.
- Recommendation: Đặt "tier" cho tính năng: Core thiết yếu (auth, RBAC, audit, plugin gate) vs. tuỳ chọn (reports, search, MCP...) và công bố tính ổn định riêng; xem mục 6.
- Effort: M · Breaking change: No

### [CMP-05] Thiếu các tính năng mà đối thủ có/được kỳ vọng
- Severity: Low–Medium · Priority: P2 · Confidence: Medium · Status: Likely/Unverified
- Evidence: ABP có Tenant Management [A1]; Directus có SAML/LDAP [R3] trong khi spec.md:562 nói SAML không làm trực tiếp (documented trade-off, không phải lỗi); webkit không thấy multi-tenancy trong tài liệu đã đọc; không có theme/UI kit thương mại, scaffolder chỉ `create-webkit-app`.
- Recommendation: Ghi rõ non-goals (multi-tenancy, SAML trực tiếp, no-code schema builder) trong README để định vị đúng.
- Effort: XS

## 5. Câu hỏi được giao

**Lợi thế cạnh tranh (có căn cứ):** (1) tổ hợp sẵn có auth+MFA+SSO+SCIM+IAM+audit+privacy trong một binary Go, không cần mua module Pro hay ghép nhiều gói (ABP đặt GDPR/nhiều module ở Pro [A1]; Django auth mặc định không nêu MFA/SSO [D4]); (2) plugin cô lập có phê duyệt và authz gắn transaction; (3) guard bắt buộc lúc Build (Refine nói thẳng "won't enforce" [F2]); (4) giấy phép/chi phí: không phí như ABP [A3] và không ràng buộc doanh thu như Directus [R1]; (5) tài liệu/MCP cho coding agent là chủ đích.

**Vì sao chọn webkit:** đội Go, cần back-office nội bộ có kiểm soát truy cập chặt, audit theo transaction, và muốn nghiệp vụ mới (kể cả do agent sinh) chạy dưới plugin bị giới hạn. **Không nên chọn** khi: cần multi-tenant SaaS, hệ sinh thái module/theme sẵn có, cộng đồng lớn, hoặc đội không dùng Go.

**Còn thiếu:** release/tag/publish; cộng đồng; multi-tenancy; ví dụ thực tế ngoài `plugins/inventory`; đối chiếu độc lập (chưa ai ngoài nhóm dùng); số liệu hiệu năng so sánh được.

**Có dựng lại thứ không thêm giá trị không:** nghi ngờ ở jobs/SCIM/MFA (CMP-03); không đủ bằng chứng để khẳng định. Phần được biện minh rõ: SSO RP chuẩn RFC 9700, plugin gate, tx-bound authz.

## 6. Nên tập trung / nên bỏ hoặc đơn giản hoá

- **Tập trung:** plugin isolation + capability approval + tx-bound authz (khác biệt thật); độ cứng bảo mật của auth/IAM/audit; DX plugin (`webkit-plugin`, moduletest); tài liệu "vì sao"; phát hành bản đầu có tag.
- **Giữ ổn định thay vì mở rộng:** reports/datasets, search, MCP — đánh dấu tier tuỳ chọn.
- **Cân nhắc đơn giản hoá (cần đo trước, không bắt buộc):** Redis bắt buộc (ADR-redis đã nêu Postgres vẫn là source of truth và Redis outage không dừng app — vậy tính "bắt buộc" khi khởi động là chi phí vận hành đáng xem lại; đây là quyết định của maintainer, ghi nhận không phải lỗi); hàng đợi job tự viết nếu không có lý do tx-bound đặc thù; hai kiểu mở rộng (module `Use` và plugin `UsePlugin`) cùng tồn tại làm tăng bề mặt API.
- **Không nên làm:** đuổi theo multi-tenancy/SAML/no-code builder để "bằng" ABP/Directus.

## 7. Nguồn (truy cập 2026-12-23)

- [A1] https://abp.io/docs/latest/framework/architecture/modularity/basics — ABP docs, hiển thị 11.0 latest, 11.1 preview
- [A2] https://github.com/abpframework/abp — LGPL-3.0, ~14.5k star; release không đọc được
- [A3] https://abp.io/pricing — các mức giá và license
- [D1] https://docs.djangoproject.com/en/stable/releases/ — nêu 6.1.5
- [D2] https://www.djangoproject.com/download/ — nêu 6.1.4, 5.2 LTS extended đến 04/2028, 6.2 LTS 04/2027 (lệch với D1, giữ cả hai)
- [D3] https://docs.djangoproject.com/en/stable/ref/contrib/admin/ — câu mô tả mục đích admin
- [D4] https://docs.djangoproject.com/en/stable/topics/auth/default/ — auth mặc định, phần cuối trang (2898 ký tự) chưa đọc
- [R1] https://github.com/directus/directus — MSCL 1.0, ~39.3k star
- [R2] https://directus.com/docs/configuration/security-limits — endpoint TFA
- [R3] https://directus.com/docs/guides/auth/sso — OpenID, OAuth2, LDAP, SAML; không nhắc SCIM
- [R4] https://directus.com/docs/guides/auth/access-control — policy/role/permission
- [R5] cùng R2 (rate-limit MCP OAuth) — suy luận, chưa kiểm chứng tính năng MCP
- [F1] https://github.com/refinedev/refine — MIT, ~36.2k star
- [F2] https://refine.dev/docs/authorization/access-control-provider/ — "won't enforce access control by itself"

## 8. Điểm đề xuất & chưa xác minh

- Điểm hạng mục "Định vị/khả năng cạnh tranh": **6/10** (Confidence: Medium-Low). Cộng: khác biệt kỹ thuật rõ (plugin isolation, tx-bound authz, secure-by-default, coverage bảo mật rộng). Trừ: không có ADR định vị, chưa phát hành/chưa có người dùng ngoài, phạm vi rộng so với năng lực bảo trì, thiếu multi-tenancy/hệ sinh thái. Nâng điểm khi: có ADR build-vs-buy, bản tag đầu tiên, ít nhất một ứng dụng thật ngoài inventory dùng plugin.
- Chưa xác minh: phiên bản/ngày release mới nhất của Directus, Refine, ABP (GitHub Releases trống khi fetch); giấy phép Django; Django LogEntry/audit; Celery cho Django; MCP của ABP/Django/Refine; tính năng Extensions/Flows của Directus; multi-tenancy trong webkit (không thấy trong tài liệu đã đọc); Laravel+Filament, PocketBase, Encore.go (không khảo sát); mọi benchmark so sánh (not comparable).
