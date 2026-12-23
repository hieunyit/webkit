# Comprehensive Framework Technical Audit — webkit (lần chạy 2)

- **Phạm vi:** `origin/master` = HEAD `2a0e09e` ("Merge pull request #88"). Working tree sạch, master local trùng hoàn toàn với origin.
- **Ngày:** 2026-12-23.
- **Phương pháp:** 11 agent chuyên môn chạy song song (Phase 1), Reality Checker độc lập (Phase 2), rồi điều phối tổng hợp (Phase 3–5).
- **Audit trước:** snapshot cũ `f349a55`, chậm 241 commit, lưu ở [`archive/2026-12-23-f349a55/`](archive/2026-12-23-f349a55/README.md).

Audit này **không sửa mã nguồn, cấu hình, dependency hay lockfile**. Sau audit, `git status` chỉ thêm `docs/audit/`, ngoài các thư mục
untracked đã có từ trước (`.claude/`, `docs/plans/v2.md`).

## Danh mục báo cáo

| # | File | Agent (model) | Điểm agent |
|---|---|---|---|
| 00 | [00-project-overview.md](00-project-overview.md) | Điều phối (opus) | — |
| 01 | [01-architecture.md](01-architecture.md) | Software Architect (sonnet) | 7.5 |
| 02 | [02-framework-core.md](02-framework-core.md) | Backend Architect (sonnet) | 8.0 |
| 03 | [03-code-quality.md](03-code-quality.md) | Code Reviewer (sonnet) | 7.5 |
| 04 | [04-security.md](04-security.md) | Security Architect (opus) | 8.0 |
| 05 | [05-performance.md](05-performance.md) | Performance Benchmarker (sonnet) | 7.7 |
| 06 | [06-api-design.md](06-api-design.md) | API Platform Engineer (sonnet) | 7.0 |
| 07 | [07-testing.md](07-testing.md) | Test Automation Engineer (sonnet) | 7.0 |
| 08 | [08-devops.md](08-devops.md) | DevOps Automator (haiku) | 6.5 |
| 09 | [09-documentation.md](09-documentation.md) | Technical Writer (haiku) | 5.0 |
| 10 | [10-developer-experience.md](10-developer-experience.md) | DX Engineer (sonnet) | 6.5 |
| 11 | [11-comparison.md](11-comparison.md) | Research Synthesist (sonnet) | 6.0 (tham khảo) |
| 12 | [12-reality-check.md](12-reality-check.md) | Reality Checker (opus) | — |
| 13 | [13-scorecard.md](13-scorecard.md) | Điều phối | **70.3/100** |
| 14 | [14-improvement-roadmap.md](14-improvement-roadmap.md) | Điều phối | — |

## 1. Executive Summary

webkit là framework Go + React dạng modular monolith cho ứng dụng quản trị nội bộ. Lõi enterprise khá đầy đủ (auth/MFA/WebAuthn/SSO/SCIM,
IAM/RBAC, audit, jobs/outbox, privacy, import/export, reports, MCP) cùng một hệ plugin có cô lập và duyệt capability.

- **Điểm tổng:** **70.3/100, Good**, vừa chạm ngưỡng dưới. Lần trước là 69.8; chênh +0,5 nằm trong sai số chấm.
- **Mức độ đánh giá:** khoảng 80% (chưa chạy test cần DB, e2e, `-race`; chưa đo end-to-end).
- **Phát hiện sau xác minh:** **0 Critical, 2 High** (N-01 `anonymize-copy` bỏ sót credential/token; N-02 commit vào thẳng master ngoài cổng PR/CI), 13 Medium.
- **Từ lần audit trước:** 241 commit mới chủ yếu thêm tính năng (human_tx, storage sealing, MCP, reports, CRUD scaffold) và hardening. Chỉ **3/21** vấn đề cũ được sửa; 17 còn nguyên.
- **Kết luận:** **BETA READY**, dùng nội bộ có điều kiện, chưa gắn tag 1.0.

## 2. Framework Overview

- **Backend:** Go 1.26, chi, pgx, sqlc, goose, Redis bắt buộc, OTel/Prometheus.
- **Frontend:** React, TanStack, Radix, Vite; 4 gói npm `@hieunyit/webkit-{core,ui,app,testkit}`.
- **Kích thước:** khoảng 92k dòng Go non-test, 50k dòng test Go, 43k dòng TS; 63 migration.
- **Bề mặt public:** 20 gói Go trong allowlist `apisurface`.
- **Core:** 19 module đăng ký (17 thư mục core, cộng plugins và coreExports).
- **Plugin mẫu:** `plugins/inventory`.
- **Công cụ:** `create-webkit-app`, `webkit-plugin` (new/sync/doctor/context/Developer MCP), `core-api-bench`.
- **Triển khai:** Dockerfile distroless, Helm chart hardened.
- **Phát hành:** chưa có tag nào; phát hành đang tạm dừng (`docs/RELEASING.md`).

Chi tiết ở [00](00-project-overview.md).

## 3. Architecture Diagram

```mermaid
graph TD
  main[cmd/server] --> kernel[go/webkit: composition root, Build, Serve, CLI]
  kernel --> core
  kernel --> host[go/internal/plugins: host + state]
  kernel --> iplat[go/internal/platform: middleware, pluginiso, plugingate...]
  subgraph core[go/internal/core: 19 component]
    audit
    auth --> audit
    rbac --> auth
    iam --> rbac
    iam --> audit
    sso --> rbac
    dataio --> audit
    storage --> dataio
    privacy --> audit
    mcp --> search
    jobs
  end
  core --> sdk[go/module SDK]
  core --> pub[go/platform/* public]
  pub -. batch imports .-> audit
  plug[plugins/id backend] --> sdk
  sdk --> contracts[contracts/core-api]
  core -. schema core.* dùng chung .-> pg[(PostgreSQL core)]
  plug -. role + schema riêng, core_api views .-> pg2[(schema plugin)]
  wcore[webkit-core] --> wui[webkit-ui] --> wapp[webkit-app]
  pfe[plugins/id frontend] --> wapp
```

`go list` không tìm thấy import cycle. Coupling chủ yếu đi qua schema `core` dùng chung: 42/81 bảng bị nhiều component truy vấn ([01](01-architecture.md)).

## 4. Overall Score

**70.3 / 100, Good (70–79).** Đây là điểm tạm tính ở mức đánh giá khoảng 80%. Readiness do Critical/High quyết định, không do điểm tổng
([13](13-scorecard.md)).

## 5. Điểm từng hạng mục

| Hạng mục | Trọng số | Điểm | Lần trước |
|---|---|---|---|
| Architecture | 15% | 7.5 | 7.5 |
| Framework Core | 15% | 7.5 | 7.5 |
| Code Quality | 10% | 7.0 | 7.0 |
| Security | 10% | 7.0 | 7.5 |
| Performance | 10% | 7.5 | 7.0 |
| API Design | 10% | 7.0 | 7.0 |
| Testing | 10% | 7.0 | 7.0 |
| Developer Experience | 10% | 6.5 | 6.0 |
| Documentation | 5% | 5.5 | 6.0 |
| DevOps & Release | 5% | 6.0 | 5.5 |
| **Tổng** | | **70.3** | **69.8** |

## 6. Top 10 điểm mạnh

1. Mặc định an toàn và fail-closed:
   - startup từ chối `deploy_env` lạ hoặc rỗng, từ chối secret nằm trong yaml;
   - route thiếu guard làm Build lỗi;
   - router deny mặc định.
2. Auth vững:
   - cookie `__Host-`, CSRF + kiểm Origin, CSP không có `unsafe-inline`;
   - Argon2id;
   - recovery code HMAC gắn user;
   - SECURITY DEFINER luôn đặt `search_path` ([04](04-security.md)).
3. Biên public được test cưỡng chế (allowlist 20 gói); `go/module` chỉ phụ thuộc `contracts/core-api`; không có import cycle.
4. Hợp đồng HTTP chặt:
   - 12 rule Spectral `wk-*`, RFC 9457;
   - sunset ≥6 tháng, metric gọi API deprecated;
   - oasdiff, core-api-compat, Schemathesis chặn merge.
5. Supply chain CI tốt: mọi action pin SHA; gosec/govulncheck/OSV/Trivy/gitleaks; cosign + SBOM.
6. Test thực sự xanh khi đo:
   - Go 59 package ok, 0 FAIL;
   - vitest 544/544;
   - Spectral 11/11;
   - coverage gate Go 75%;
   - assertion auth/RBAC chính xác.
7. Công cụ plugin xuất sắc: `webkit-plugin new --crud` sinh 19 file trong 0,4 s; `doctor` có mã lỗi, hint và link docs; `context` CLI và Developer MCP cho agent.
8. Hiệu năng micro tốt (đo thật):
   - validate request thêm khoảng 24–46 µs;
   - Argon2 khoảng 5 ms;
   - initial JS 146,7/152 KB gzip;
   - có perf gate CI cho SQL đọc.
9. Helm hardened: PSS restricted, non-root, read-only rootfs, NetworkPolicy default-deny; có diễn tập rolling-upgrade và DR.
10. Plugin isolation: role DB và schema riêng, capability approval có hash, egress, human-transaction authorization. Trong các trang chính thức đã đọc, không thấy đối thủ nào mô tả tính năng này ([11](11-comparison.md)).

## 7. Top 10 điểm yếu

1. **N-01:** `anonymize-copy` để lại password hash, MFA, recovery code, token API/SA/SCIM còn hiệu lực và email thật.
2. **N-02:** 32/111 commit first-parent kể từ 2026-12-14 vào thẳng master, gồm commit bảo mật ngày 2026-12-21. CI chỉ phát hiện sau push.
3. **N-03:** không có tag nào nhưng CHANGELOG/Helm/scaffold mặc định trỏ `1.0.0`, nên scaffold mặc định không resolve được.
4. **N-04:** lời hứa SemVer không được cưỡng chế cho Go/TS (không có gate chữ ký); 4/20 gói nằm ngoài định nghĩa breaking change.
5. **N-05:** config im lặng dùng default khi giá trị sai; key lạ không bị báo; không có config reference cho khoảng 124 key.
6. **N-06:** job khoá user không hoạt động khoá mà không cần đã cảnh báo, và đánh dấu "đã cảnh báo" trước khi gửi. **Cả 12 báo cáo lần này và lần trước đều bỏ sót**; Reality Checker phát hiện, điều phối kiểm lại.
7. **N-07:** maintenance mode chặn đăng nhập của super admin chưa có phiên, và không có CLI để tắt.
8. **N-08:** handler job/event không có timeout; một dispatcher duy nhất làm cả việc thu hồi delivery bị kẹt.
9. **N-13/N-15:** tài liệu lệch mã (`spec.txt` "không dùng Redis", 13 so với 19 component, 16/18/20 gói); thiếu LICENSE, SECURITY, CONTRIBUTING, UPGRADING; ID nội bộ lọt vào tài liệu người dùng.
10. **N-14:** test DB có `DROP SCHEMA core CASCADE` không guard, hai tên biến env, `make test` skip auth/sso/me; 44% test Go skip mà CI không kiểm.

## 8. Các vấn đề Critical và High

| ID | Mức | Vấn đề | Bằng chứng | Task |
|---|---|---|---|---|
| — | Critical | **Không có** | — | — |
| N-01 | High | `anonymize-copy` chỉ có 5 bước, bỏ sót credential, MFA, recovery code, link dùng một lần, token API/SA/SCIM, `identities.email_at_link`; không gọi `AnonymizeProvider` | `go/internal/core/privacy/privacy.go:193-231`, `queries/privacy.sql:114-125` | ST-01 |
| N-02 | High (quy trình) | master nhận commit thẳng, không có cổng PR/CI bắt buộc. Branch protection không kiểm lại được qua API | `git log --first-parent --no-merges`, các commit `c4076cc`, `6731ddc`, `6043815` (2026-12-21) | QW-01 |

## 9. Technical Debt Summary

- **Code:**
  - nuốt lỗi trên đường nhạy cảm (mail mời, audit sau export/MFA); 32 `_ = json.Unmarshal`;
  - 37 hàm trên 100 dòng; `iam/users.go` 1601 dòng; `DataTable` khoảng 840 dòng trong một hàm ([03](03-code-quality.md)).
- **Kiến trúc:**
  - coupling qua schema `core` dùng chung, không có lint biên core↔core;
  - hợp đồng audit qua type assertion vô danh;
  - logic quyền human_tx nằm ở cả Go và SQL.
- **Quy trình:** trong 241 commit kể từ lần audit trước, gần như không commit nào xử lý roadmap cũ. Nợ tích luỹ trong khi tính năng tăng.

## 10. Performance Summary

**Đã đo** trên Xeon E5-2696 v4, Go 1.26.12, Node 24.22.1, máy dùng chung với load 2–11, `-count 5`:

| Hạng mục | Kết quả |
|---|---|
| reqvalidate POST | 58,5 µs có validate, 12,1 µs không validate |
| reqvalidate GET | 35,8 µs có validate, 12,0 µs không validate |
| Argon2 verify | 5,06 ms, 20 MB mỗi lần |
| Binary | 67,2 MiB, còn 48,8 MiB sau khi strip |
| Initial JS | 146,69 KB gzip, budget 152 KB |

**Chưa đo:** startup, RSS, latency/RPS HTTP+DB. Các số trong PERF.md chưa được tái đo.

**Rủi ro:** không nén ở app, không pprof/GOMEMLIMIT, perf gate chỉ phủ SQL đọc ([05](05-performance.md)).

## 11. Security Summary

Nền bảo mật tốt hơn mức thường thấy, và các mục H1, H2, M1, M7, L4, L8 của review cũ đã sửa. Rủi ro chính:
- N-01 (High);
- N-11: va chạm prefix env, plugin `inv` đọc được `WEBKIT_PLUGIN_INV_X_DB_PASSWORD` sau khi được duyệt;
- N-09: khoá PAGE_TOKEN không có độ dài tối thiểu mà ký cả presigned link, runbook rotation sai;
- N-06;
- quy trình: commit bảo mật đi ngoài cổng review;
- nhóm Low: idempotency lưu response chứa secret, access log ghi token presigned, MCP `ReadOnly` tự khai.

Danh sách hardening 12 bước theo thứ tự ưu tiên ở [04](04-security.md).

## 12. Developer Experience Summary

- **Tốt:** công cụ plugin và `doctor` xuất sắc; testkit không cần DB; hello world 56 dòng.
- **Kém:**
  - luồng mặc định hỏng (tag `v1.0.0` không tồn tại);
  - sau `new` phải `go mod tidy` mà `doctor` không báo;
  - lỗi config chứa mã ticket, phải thử ít nhất 3 vòng;
  - `module-authoring.md` là nhật ký theo ticket;
  - không có UPGRADING, không hot reload;
  - hướng dẫn tự mâu thuẫn giữa module và plugin.
- **Ước lượng thời gian** (giả định, chưa có session thật): đến khi server chạy và đăng nhập được mất 20–40 phút; hello world không cần DB khoảng 10 phút ([10](10-developer-experience.md)).

## 13. Competitive Position

So với ABP, Django + Admin, Directus, Refine ([11](11-comparison.md), tham khảo 6/10):
- **Khác biệt:** plugin isolation có duyệt capability, authorization gắn transaction, guard kiểm lúc build; MFA/SSO/SCIM/privacy miễn phí trong lõi.
- **Thiếu:** multi-tenancy, SAML trực tiếp (trade-off có ghi nhận), bản phát hành, cộng đồng, ứng dụng tham chiếu ngoài inventory.
- **Chưa có ADR build-vs-buy** cho job queue, SCIM, MFA/SSO.

## 14. Quick Wins

Đều có effort XS–S ([14](14-improvement-roadmap.md) Giai đoạn 1):
- QW-01: branch protection;
- QW-02: trạng thái phát hành trung thực;
- QW-03: inactivity lock;
- QW-04: thoát maintenance;
- QW-05: PAGE_TOKEN;
- QW-06: env plugin;
- QW-07: danh sách gói public;
- QW-08: tài liệu lệch;
- QW-09: cách ly DB test;
- QW-10: thông điệp lỗi/CLI;
- QW-11: dependabot/pin;
- QW-12: gate bundle.

## 15. Recommended Roadmap

Bốn giai đoạn, có DoD và dependency graph Mermaid trong [14](14-improvement-roadmap.md):
1. **Quick Wins** (tuần 1–2).
2. **Stabilization** (tuần 2–6): ST-01 anonymize-copy, ST-02 gate chữ ký Go/TS (phương án nhẹ), ST-03 config strict + reference, ST-04 không nuốt lỗi, ST-05 lint expand-only, ST-06 timeout handler, ST-07 LICENSE/UPGRADING.
3. **Architecture Improvement** (tuần 6–12): chỉ những phần đã chứng minh lợi ích.
4. **Ecosystem** (sau tag): EC-01 phát hành thật.

## 16. Production Readiness

Dùng **nội bộ** do chính đội framework vận hành được, với các điều kiện:
- không dùng `anonymize-copy` cho tới khi xong ST-01;
- không bật `core.maintenance` khi không còn phiên super admin nào;
- kiểm cấu hình bằng tay, vì getter im lặng dùng default;
- bật nén ở ingress;
- bật observability trong Helm (mặc định đang tắt);
- biết rằng job inactivity có thể khoá user mà không cảnh báo (mặc định 90 ngày).

Cho đội khác hoặc bên ngoài thì **chưa**.

## 17. Open-source Readiness

**Chưa.** Còn thiếu:
- LICENSE, SECURITY.md, CONTRIBUTING, CODE_OF_CONDUCT;
- bản phát hành và tag;
- gate tương thích Go/TS.

Ngoài ra, tài liệu người đọc toàn tiếng Việt, khoảng 79% mô tả OpenAPI bằng tiếng Việt, và 117/192 file docs là nhật ký nội bộ. Repo đang private; phát hành đang tạm dừng theo quyết định của chủ dự án.

## 18. Enterprise Readiness

Tính năng enterprise có đủ trong lõi: SSO OIDC, SCIM, MFA/WebAuthn, audit, RBAC theo scope, privacy, Helm hardened, runbook, diễn tập DR.

Còn thiếu để đạt mức enterprise vận hành bởi nhiều đội:
- quy trình thay đổi có kiểm soát (N-02);
- phát hành có phiên bản (N-03);
- lời hứa tương thích được cưỡng chế (N-04);
- `anonymize-copy` đúng (N-01);
- config strict có reference (N-05);
- test promtool cho alert SLO;
- hơn một lần diễn tập DR.

## 19. Những thông tin chưa thể xác minh

- Branch protection và lịch sử CI trên GitHub. 07 nhận 404 từ API và thấy 3 failure, 6 cancelled trong 15 run; 12 không gọi lại được.
- 452 test Go cần Postgres/Redis, Playwright e2e, Schemathesis, `-race`, coverage thực tế.
- Startup, RSS, latency HTTP+DB end-to-end, Core Web Vitals.
- Hành vi runtime của N-07 và N-08; chỉ đọc mã, không chạy.
- DX-03 chỉ được 10-dx chạy một lần; 12 không chạy lại.
- Từng mục SEC-07…10, OPS-09…15, DOC-05…13, CMP-*: giữ nguyên severity của agent, đều ≤ Medium.
- Dữ kiện về đối thủ ghi "chưa xác minh" trong 11 (ngày phát hành, license Django, MCP ở đối thủ).

## 20. Kết luận cuối cùng

webkit có **kiến trúc và nền bảo mật vững**, cùng bộ công cụ plugin rất tốt. Nhưng **quản trị thay đổi và phát hành chưa theo kịp tốc độ
thêm tính năng**: 241 commit kể từ lần audit trước chủ yếu là tính năng mới, trong khi 17/21 vấn đề cũ vẫn còn. Nên giữ kiến trúc hiện tại,
tạm ưu tiên đóng các vấn đề N-01…N-15 trước khi thêm tính năng.

### Trả lời trực tiếp

1. **Đã đủ tốt để dùng thực tế chưa?** Có, cho ứng dụng nội bộ do chính đội framework vận hành, với các điều kiện ở §16. Chưa, cho đội khác hoặc bên ngoài.
2. **Sẵn sàng phát hành 1.0 chưa?** Chưa. Trước khi gắn tag cần xong:
   - N-01 (ST-01);
   - N-02 (QW-01);
   - N-03 (QW-02);
   - N-04 (ST-02);
   - N-13 (QW-07);
   - tối thiểu UPGRADING và LICENSE (ST-07).
3. **Có module nào cần viết lại không?** Không có bằng chứng cần viết lại. Chỉ cần sửa có phạm vi:
   - `privacy` anonymize-copy (ST-01);
   - job inactivity trong `iam` (QW-03);
   - maintenance middleware (QW-04);
   - parse config (ST-03);
   - timeout và reclaim trong dispatcher `jobs` (ST-06);
   - tách `iam/users.go`, `DataTable`, `createApp` mà không đổi API (AR-03).
4. **Tiếp tục kiến trúc hiện tại hay cải tổ?** Tiếp tục. Không có đề xuất cải tổ nào chứng minh được lợi ích lớn hơn chi phí: microservices đã bị chính 01 loại; plugin thứ hai và thu hẹp phạm vi được hoãn ([12](12-reality-check.md) §6).
5. **Điểm yếu lớn nhất?** Quản trị thay đổi và phát hành: master nhận commit thẳng (kể cả commit bảo mật), nhãn 1.0.0 không có thật làm hỏng luồng cài đặt mặc định, lời hứa SemVer chưa được cưỡng chế cho Go/TS.
6. **Lợi thế lớn nhất?** Lõi enterprise đầy đủ, mặc định an toàn và fail-closed có test, trong một binary, cùng plugin isolation có duyệt capability và công cụ `webkit-plugin` hàng đầu.
7. **5 việc quan trọng nhất cần làm ngay:**
   1. QW-01: bật branch protection;
   2. ST-01: hoàn thiện anonymize-copy;
   3. QW-02: trạng thái phát hành trung thực;
   4. QW-03, QW-04, QW-05, QW-06: inactivity lock, thoát maintenance, PAGE_TOKEN, env plugin;
   5. QW-07 + ST-02: một nguồn danh sách gói public và gate chữ ký Go/TS.
8. **Nếu chỉ có 30 ngày?**
   - Tuần 1: QW-01, QW-02, QW-07, QW-08, QW-11, QW-12, QW-03.
   - Tuần 2: QW-04, QW-05, QW-06, QW-09, QW-10; bắt đầu ST-01.
   - Tuần 3: hoàn tất ST-01; ST-02, ST-04, ST-05.
   - Tuần 4: ST-03, ST-07, ST-08, AR-05; chạy lại audit rút gọn theo N-ID.
9. **Có nên dùng cho dự án enterprise không?** Với dự án enterprise **nội bộ** do chính đội nắm framework: có, theo điều kiện ở §16. Với dự án của đội hoặc khách hàng khác: chưa, cho tới khi có bản phát hành, gate tương thích, UPGRADING, LICENSE và N-01 được sửa.

### Kết luận readiness

- [ ] READY FOR PRODUCTION
- [ ] READY WITH CONDITIONS
- [x] **BETA READY**: dùng nội bộ có điều kiện; không gắn tag 1.0 hay phát hành cho bên ngoài
- [ ] ALPHA READY
- [ ] NOT READY
- [ ] INSUFFICIENT EVIDENCE

## Phụ lục — Điều phối và môi trường

- **Agent:**
  - Phase 1 gồm 11 agent chạy song song: opus cho Security; sonnet cho Architect, Core, Code, Perf, API, QA, DX, Research; haiku cho DevOps và Docs.
  - Phase 2: Reality Checker (opus).
  - Mỗi agent ghi một file riêng. Agent DX không ghi được file `.md` trong môi trường của nó, nên điều phối lưu nguyên văn thay.
  - Agent Phase 1 không đọc thư mục archive.
- **Kỷ luật lệnh:** chỉ agent QA chạy test suite. Performance đo sau khi mọi agent khác xong (máy vẫn có tải từ session khác). Agent DevOps tự báo đã chạy `git fetch origin` một lần, trái với brief; lệnh này chỉ cập nhật remote-tracking ref. Điều phối đã kiểm: `origin/master` vẫn là `2a0e09e`, trùng HEAD, nên phạm vi không đổi.
- **Lệnh đã chạy:**
  - `go build`/`go vet`/`gofmt` qua Docker `golang:1.26`; eslint;
  - `go test` không DB; vitest; `node --test` (webkit-plugin, spectral);
  - 2 benchmark Go `-count 5`;
  - build `cmd/server` vào scratch;
  - `npm run build` + `check:budget`, ghi vào `dist/` (đã gitignore);
  - scaffold `create-webkit-app` và `webkit-plugin new` vào scratch.
  - Không dùng DB dev, không docker compose, không publish hay deploy, không đổi dependency hay lockfile.
- **Chuẩn bị trước audit (điều phối):**
  - fast-forward master lên `origin/master`;
  - cất 2 thay đổi local chưa commit (`README.md` là README của dự án khác, `web/packages/webkit-app/src/pages/admin/audit/AuditSection.tsx` là WIP) vào `git stash` (`stash@{0}`), có bản patch dự phòng;
  - `npm ci` trong `web/` để node_modules khớp lockfile mới. Lockfile không đổi.
