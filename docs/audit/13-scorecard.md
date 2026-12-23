# 13 — Framework Scorecard (Phase 3, lần chạy 2)

Phạm vi chấm: `origin/master` = HEAD `2a0e09e` (2026-12-23), working tree sạch. Điểm hạng mục lấy từ báo cáo chuyên môn 01–10
**sau hiệu chỉnh của Reality Checker** (12-reality-check.md). Mã vấn đề N-01…N-22 là danh sách hợp nhất ở 12 §4.

## 1. Bảng điểm

| Hạng mục | Trọng số | Agent đề xuất | Điểm chốt (0–10) | Đóng góp | Confidence | Nguồn |
|---|---|---|---|---|---|---|
| Architecture | 15% | 7.5 | 7.5 | 11.25 | Medium–High | 01, 12 |
| Framework Core | 15% | 8.0 | 7.5 | 11.25 | Medium | 02, 12 |
| Code Quality | 10% | 7.5 | 7.0 | 7.00 | Medium | 03, 12 |
| Security | 10% | 8.0 | 7.0 | 7.00 | Medium | 04, 12 |
| Performance | 10% | 7.7 | 7.5 | 7.50 | Medium (micro) / Low (end-to-end) | 05 |
| API Design | 10% | 7.0 | 7.0 | 7.00 | Medium | 06, 12 |
| Testing | 10% | 7.0 | 7.0 | 7.00 | Medium | 07, 12 |
| Developer Experience | 10% | 6.5 | 6.5 | 6.50 | Medium | 10, 12 |
| Documentation | 5% | 5.0 | 5.5 | 2.75 | Medium | 09, 12 |
| DevOps & Release | 5% | 6.5 | 6.0 | 3.00 | Medium | 08, 12 |
| **Tổng** | **100%** | | | **70.25 ≈ 70.3 / 100** | | |

**Xếp loại tham khảo: Good (70–79), vừa chạm ngưỡng dưới.** Điểm giảm 1 bậc ở bất kỳ hạng mục trọng số 10–15% sẽ kéo về Needs
Improvement, nên con số này **không** có nghĩa là chất lượng đã khác hẳn lần trước (69,8). Không có hạng mục N/A. Competitive Position
(11-comparison, 6/10, Confidence Medium–Low) chỉ để tham khảo, **không** tính trọng số.

**Điểm tạm tính.** Tỷ lệ đánh giá hoàn thành ước khoảng **80%**. Chưa làm:
- test tích hợp cần Postgres/Redis (452/1024 test Go bị skip);
- Playwright, Schemathesis, `-race`, coverage;
- startup, RSS, latency HTTP/DB end-to-end;
- branch protection và lịch sử CI trên GitHub.

Các phần này ghi **Unknown** trong từng hạng mục, không quy về 0 hay 10.

**Readiness không do điểm quyết định:** sau xác minh có **0 Critical, 2 High** (N-01 `anonymize-copy`, N-02 push thẳng master). Kết luận ở README.md.

### Lý do điểm chốt khác điểm agent

- **Core 8.0 → 7.5:** 12 xác nhận thêm N-07 (maintenance khoá đăng nhập super admin, đường mã rõ). N-06 (job khoá user không hoạt động) cả 12 báo cáo đều bỏ sót. Agent điều phối đã tự kiểm lại: `go/internal/core/iam/queries/users.sql:154` chọn ứng viên khoá **không** cần `inactive_warned_at`, và `iam/service.go:384` đánh dấu đã cảnh báo trước khi gửi, lỗi gửi bị `_ =`.
- **Code 7.5 → 7.0:** nhóm nuốt lỗi (N-10) vẫn còn nguyên như audit trước (R-14), gồm 32 `_ = json.Unmarshal` trong `go/internal`.
- **Security 8.0 → 7.0:** 12 đề xuất 7.0–7.5. Chọn 7.0 vì:
  - N-01 nâng lên High;
  - thêm N-11 mới (va chạm env giữa plugin);
  - N-06 (khoá tài khoản không báo trước) vẫn còn;
  - commit bảo mật (human_tx, storage sealing) vào thẳng master ngoài cổng review (N-02).
- **Performance 7.7 → 7.5:** làm tròn nửa bậc. Phần đo được chỉ là micro-benchmark trên máy dùng chung, tải cao.
- **Docs 5.0 → 5.5:** 12 hạ DOC-01 và DOC-03 từ High xuống Medium với đối tượng nội bộ. Nếu chấm như open-source thì khoảng 3.5–4.
- **DevOps 6.5 → 6.0:** trạng thái phát hành (N-03) vẫn chưa trung thực. Nhánh release/SemVer agent chấm 2/10.

## 2. Chi tiết từng hạng mục

### Architecture — 7.5
- **Đạt:**
  - `go list` không có import cycle;
  - `go/module` chỉ import `contracts/core-api`;
  - core component là DAG nông;
  - biên public được test cưỡng chế (`go/internal/apisurface/apisurface_test.go:17-36`, 20 gói);
  - frontend một chiều core→ui→app→demo;
  - 01 tự loại microservices.
- **Trừ:**
  - không có test hay lint cho biên core↔core và quyền sở hữu bảng; 42/81 bảng bị nhiều component truy vấn, `core.users` bởi 11 component (N-18);
  - hợp đồng audit `RecordOutcome`/`RecordDenied` qua type assertion vô danh ở ≥5 nơi (Low theo 12);
  - logic quyền human_tx nằm ở cả Go và SQL (N-22);
  - tài liệu kiến trúc lệch mã: 13 component trong tài liệu, 19 module trong mã (N-13).
- **Unknown:** tải của worker chạy chung process API.
- **Nâng điểm:** allowlist import giữa core component, bảng table-ownership, interface audit có tên kiểm lúc Build.

### Framework Core — 7.5
- **Đạt:**
  - Build theo pha;
  - route thiếu guard làm Build lỗi;
  - startup fail-closed với `deploy_env` lạ hoặc rỗng (`config.go:589-606`, R-11 đã sửa);
  - request trace và bảng bất biến đầy đủ trong 02;
  - jobs `FOR UPDATE SKIP LOCKED` + lease.
- **Trừ:**
  - getter `Int`/`Bool`/`Duration` im lặng rơi về default, key lạ không báo, có key chết (N-05, `go/platform/config/config.go:756-782`);
  - handler job/event không có timeout; một goroutine dispatcher làm cả việc thu hồi delivery bị kẹt (N-08, `jobs.go:645-690,1119`);
  - maintenance mode chặn `/auth/login`, không có CLI để tắt (N-07, `middleware.go:532-540`);
  - job khoá user không hoạt động (N-06);
  - `rotate-keys` thoát 0 dù có dòng không giải mã được.
- **Nâng điểm:** config strict, miễn `/auth/*` khỏi maintenance và thêm lệnh CLI tắt, timeout handler, sửa N-06.

### Code Quality — 7.0
- **Đạt:**
  - 0 TODO/FIXME;
  - 7 panic, đều ở init hoặc lỗi lập trình;
  - 219/405 `fmt.Errorf` dùng `%w`;
  - TS chỉ có 18 `any`;
  - `plugins/inventory` sạch;
  - `go build`/`go vet`/`gofmt`/eslint đều EXIT 0 (08 đã chạy).
- **Trừ:**
  - lỗi gửi mail mời/reset/MFA-reset bị nuốt (`iam/users.go:492,570,870,1366,1420`);
  - ghi audit sau export dữ liệu cá nhân, export CSV, thêm MFA bị `_ =` (`privacy.go:723`, `dataio.go:653`, `me.go:619`) (N-10);
  - 37 hàm trên 100 dòng; `iam/users.go` 1601 dòng; `DataTable` khoảng 840 dòng trong một hàm (N-21).
- **Nâng điểm:** helper best-effort có log và metric; tách file theo trách nhiệm.

### Security — 7.0
- **Đạt:**
  - cookie `__Host-` + CSRF + kiểm Origin; CSP không có `unsafe-inline`;
  - Argon2id; recovery code HMAC gắn user;
  - mọi hàm SECURITY DEFINER đặt `search_path`; `human_require` thiết kế tốt;
  - CI pin SHA cho mọi action, chạy gosec/govulncheck/OSV/Trivy/gitleaks/cosign/SBOM;
  - Helm theo PSS restricted, NetworkPolicy default-deny;
  - review cũ H1, H2, M1, M7, L4, L8 đã sửa.
- **Trừ:**
  - **N-01 (High):** `anonymize-copy` chỉ có 5 bước, bỏ sót password hash, MFA, recovery code, link dùng một lần, API/SA/SCIM token, `identities.email_at_link`, và không gọi `AnonymizeProvider` (`go/internal/core/privacy/privacy.go:193-231`);
  - N-11: va chạm prefix env giữa plugin (`go/module/plugin.go:430-435`);
  - N-09: khoá PAGE_TOKEN không có độ dài tối thiểu, lại ký cả presigned link; runbook rotation sai;
  - N-06;
  - nhóm Low SEC-07…10 (idempotency lưu response chứa secret, access log ghi token presigned, MCP `ReadOnly` tự khai).
- **Unknown:** kết quả scanner thực tế, branch protection.
- **Nâng điểm:** N-01, N-09, N-11, N-06, bật branch protection.

### Performance — 7.5
- **Đạt (đo thật, 05; Xeon E5-2696 v4, Go 1.26.12, Node 24.22.1, load 2–11, `-count 5`):**
  - validate request thêm khoảng 24 µs (GET) đến 46 µs (POST), 76–83 alloc;
  - Argon2 khoảng 5,1 ms và 20 MB mỗi lần verify, khớp PERF.md;
  - binary 67,2 MiB, còn 48,8 MiB sau khi strip;
  - initial JS 146,69 KB gzip với budget 152 KB, dư 5,31 KB;
  - có perf gate CI (smoke, nightly, large) cho SQL đọc của `core_api` (R-20 đã sửa).
- **Trừ:**
  - không nén ở app và chưa ghi yêu cầu nén ở ingress; không pprof/GOMEMLIMIT (N-19, Low);
  - perf gate không phủ HTTP, middleware, đường ghi;
  - ngưỡng 200 KB trong `ci.yml` chỉ đo `index-*.js` (N-20).
- **Unknown:** startup (cần DB), RSS, latency/RPS HTTP+DB, Core Web Vitals.
- **Nâng điểm:** đo lại PERF.md end-to-end; gate HTTP; ghi yêu cầu nén.

### API Design — 7.0
- **Đạt:**
  - hợp đồng HTTP có 12 rule Spectral `wk-*`;
  - RFC 9457 Problem bắt buộc;
  - sunset ≥6 tháng, có metric gọi API deprecated theo client;
  - `oasdiff` và `core-api-compat` trong CI;
  - hello khoảng 30–56 dòng.
- **Trừ:**
  - không có gate chữ ký Go/TS (N-04, Medium, thành High khi tag);
  - số gói public lệch nhau: 20 trong mã, 18/16/15 trong tài liệu; 4 gói nằm ngoài lời hứa SemVer (N-13);
  - không phân tầng Stable/Experimental;
  - `go/module` rộng, thêm method vào interface làm vỡ người implement;
  - npm dùng `export *`.
- **Nâng điểm:** snapshot `go doc -all` + `.d.ts` trong CI; một nguồn sự thật cho danh sách gói; nhãn Experimental.

### Testing — 7.0
- **Đạt (đã chạy):**
  - Go: 59 package ok, 0 FAIL, 572 pass, 452 skip;
  - vitest 544/544, 73 file (R-21 đã sửa);
  - Spectral 11/11;
  - webkit-plugin 142/143; 1 lỗi do thiếu dependency `@modelcontextprotocol/sdk` trong môi trường audit, không phải lỗi mã;
  - contract test kin-openapi/oasdiff/Schemathesis chặn merge; gate coverage Go 75%;
  - assertion auth/RBAC chính xác.
- **Trừ:**
  - test cách ly DB kém: `DROP SCHEMA` không có guard, hai tên biến env, `make test` skip auth/sso/me, không có `-p 1` (N-14);
  - 44% test Go skip khi thiếu hạ tầng mà CI không kiểm số skip;
  - không coverage frontend, không fuzz, không goleak; 45 `time.Sleep`.
- **Unknown:** coverage thực tế, tỷ lệ flake, e2e.
- **Nâng điểm:** N-14; CI fail khi skip > 0 ở job có DB; coverage FE; fuzz parser.

### Developer Experience — 6.5
- **Đạt (đã chạy):**
  - `webkit-plugin new --crud` sinh 19 file, 1459 dòng trong 0,4 s;
  - `doctor` có mã lỗi, hint và link docs;
  - `context` chạy ngay;
  - testkit không cần DB;
  - scaffold với `--webkit-path` build/vet sạch;
  - lỗi config gom nhiều lỗi một lượt.
- **Trừ:**
  - scaffold mặc định hỏng (`unknown revision v1.0.0`); `--webkit-path` ghi đường dẫn tuyệt đối (N-03);
  - sau `new` cần `go mod tidy` mà `doctor` báo OK (Likely);
  - lỗi config chứa mã ticket nội bộ, in hai lần, phải thử ít nhất 3 vòng;
  - `module-authoring.md` dạng nhật ký; không có UPGRADING; không hot reload; mâu thuẫn module hay plugin (N-17).
- **Nâng điểm:** N-03, N-17, thông điệp lỗi có hành động cụ thể.

### Documentation — 5.5 (đối tượng nội bộ; khoảng 3.5–4 nếu chấm như open-source)
- **Đạt:**
  - mọi make target và npm script trong README đều tồn tại;
  - CLI đủ 8 lệnh;
  - 19/20 gói public có package doc tiếng Anh;
  - 0 link tương đối hỏng trong tài liệu người đọc.
- **Trừ:**
  - `docs/spec.txt:75` ghi "Không dùng Redis", trái với ADR và mã; ARCHITECTURE.md trỏ tới file này (N-13);
  - không có config reference cho khoảng 124 key (N-05);
  - không có upgrade guide, LICENSE, SECURITY.md, CONTRIBUTING (N-15);
  - 117/192 file `.md` trong `docs/` là progress/review; ID nội bộ lọt vào tài liệu người dùng;
  - OpenAPI có 187 operation mà 0 example; khoảng 79% mô tả bằng tiếng Việt.
- **Nâng điểm:** N-13, N-15, config reference sinh từ mã, tách tài liệu nội bộ.

### DevOps & Release — 6.0
- **Đạt:**
  - `go build`/`go vet`/`gofmt`/eslint EXIT 0;
  - CI rộng, action pin SHA, quyền workflow read-only;
  - Dockerfile digest-pinned, distroless;
  - có diễn tập rolling-upgrade và DR.
- **Trừ:**
  - không có tag nào, trong khi Helm mặc định image `1.0.0`, scaffold mặc định `v1.0.0`/`^1.0.0` (N-03);
  - push thẳng master (N-02);
  - expand-only không có gate (N-12);
  - 9/29 alert không có test promtool;
  - dependabot không phủ gomod/npm; tag nổi ở kubeconform/promtool (N-16);
  - Helm tắt observability theo mặc định; chỉ một lần diễn tập DR.
- **Unknown:** branch protection, CI trên origin có xanh không (07 thấy 3 failure và 6 cancelled trong 15 run gần nhất; 12 không kiểm lại được).
- **Nâng điểm:** N-03, N-02, N-12, N-16.

## 3. Bảng phát hiện sau xác minh theo mức độ (N-ID, 12 §4)

| Mức | Số | Mục |
|---|---|---|
| Critical | 0 | — |
| High | 2 | N-01, N-02 |
| Medium | 13 | N-03, N-04, N-05, N-06, N-07, N-08, N-09, N-10, N-11, N-12, N-13, N-14, N-15 |
| Low–Medium | 3 | N-16, N-17, N-18 |
| Low | 4 | N-19, N-20, N-21, N-22 |
| Intentional design | 3 | thiếu machine path của human_tx; một phần SEC-06; mất recovery code khi gỡ khoá TOTP cũ (`DECISIONS.md:677`) |

## 4. So sánh với audit trước (`f349a55`, 69,8/100)

| Hạng mục | Lần 1 | Lần 2 | Thay đổi chính |
|---|---|---|---|
| Architecture | 7.5 | 7.5 | Không đổi về bản chất; thêm human_tx (logic quyền nằm ở 2 nơi) |
| Framework Core | 7.5 | 7.5 | R-11 đã sửa; thêm N-07 mới; N-08 nâng lên Medium |
| Code Quality | 7.0 | 7.0 | R-14, R-19 còn nguyên |
| Security | 7.5 | 7.0 | Có hardening (HMAC recovery code), nhưng N-01 lên High, thêm N-11 mới, N-06 còn |
| Performance | 7.0 | 7.5 | Có perf gate CI (R-20); bundle dư 5,3 KB thay vì 0,02 KB |
| API Design | 7.0 | 7.0 | Có `contracts/core-api` và `core-api-compat`; gate Go/TS vẫn thiếu |
| Testing | 7.0 | 7.0 | vitest xanh (R-21); vẫn chưa xử lý cách ly DB (nâng lên Medium) |
| DX | 6.0 | 6.5 | Có `webkit-plugin new --crud`, `doctor`, `context` |
| Documentation | 6.0 | 5.5 | Tài liệu tăng nhưng lệch nhiều hơn (spec.txt, số gói, ID nội bộ) |
| DevOps & Release | 5.5 | 6.0 | Có perf workflow, diễn tập; trạng thái phát hành chưa đổi |
| **Tổng** | **69.8** | **70.3** | **+0,5**, nằm trong sai số chấm |

Trong 21 mục R của lần trước: **3 đã sửa** (R-11, R-20, R-21), 1 sửa một phần (R-13), **17 còn nguyên**. 241 commit mới chủ yếu là tính năng
mới (human_tx, storage sealing, MCP, reports, CRUD scaffold) và hardening, gần như không nhắm vào roadmap của audit trước.

R-21 do agent điều phối xác nhận từ lần chạy của 07 (vitest 544/544). 12 ghi R-21 là "chưa kiểm lại" vì nó không chạy test.

## 5. Điều kiện để nâng xếp loại

- **Giữ chắc Good (≥72):**
  - N-01 (Security +0.5);
  - N-02 (DevOps +0.5, Testing +0.5 nhờ CI trở thành cổng thật);
  - N-03 (DevOps +0.5, DX +0.5).
- **Lên Very Good (≥80):** thêm
  - N-04, N-13 (API);
  - N-05, N-06, N-07, N-08 (Core/Security);
  - N-10 (Code);
  - N-14, coverage FE, fuzz (Testing);
  - N-15, config reference (Docs);
  - N-17 (DX);
  - đo end-to-end (Performance);
  - bằng chứng runtime từ test tích hợp chạy được.
