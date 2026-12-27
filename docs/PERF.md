# Hiệu năng (G6)

Đo trên một máy dev: Postgres 16 (docker compose), server `cmd/server` chạy trực tiếp, k6 0.54.0 cùng máy, pool 10 kết nối (mặc định `db.max_conns`).
Dữ liệu: 50k users, 200k audit events, 50k jobs, 50k resources (200 customer scope), 200 nhóm. Số đo là điểm tham chiếu cùng-máy, không phải cam kết; spec 9.2 coi các ngưỡng là "đích đề xuất, chốt sau lần đo đầu".

> Nén response: app **không** nén on-the-fly (kể cả API JSON); số đo bên dưới là không nén. Ingress/CDN nén, asset tĩnh tiền nén ở build. Xem `docs/adr/ADR-response-compression.md`.
## Bundle budget (PRF-05)
`npm run check:budget` (web/) là gate duy nhất: tổng gzip các file JS nạp ở `index.html`, ngưỡng 152 KB trong `web/scripts/check-budget.mjs`. CI ghi bảng chunk và headroom vào job summary. Đo trên `725e3a8`: 146,69 KB, headroom 5,31 KB (3,5%). PRF-06 (`createApp` nạp lười `AppShell`): 147,64 KB → 141,99 KB, headroom 10,01 KB (6,6%); chunk `AppShell` chỉ tải khi vào route sau đăng nhập. Nâng ngưỡng cần mục trong `docs/DECISIONS.md`.

## k6 nightly (PRF-10)
Workflow `perf-http-nightly.yml` (nightly trên master, hoặc chạy tay) chạy `tools/perf/ci-run.sh`: DB tạm `webkit_perf_ci`, server `cmd/server`, k6 `users,user_get,write,login`, 3 lần mỗi kịch bản 60 s, lấy trung vị. Kết quả ở job summary và artifact `perf-http-<run id>` (30 ngày).

Giai đoạn 1 (hiện tại): chỉ ghi nhận, không có ngưỡng và không chặn PR. Run đỏ nghĩa là phép đo hỏng (seed, server không lên, kịch bản không có số): xem log trong 3 ngày làm việc. Ngưỡng p95 chỉ đặt sau ít nhất 10 đêm có số, theo `max(2 x trung vị p95 của 10 lần, sàn theo spec)`, ghi kèm ID các run.

## Chạy lại
```
tools/perf/setup.sh          # tạo DB webkit_g6 (PERF_DB=...), migrate, seed, build server -> .orch/g6/
(cd .orch/g6 && . ./env.sh && ./server serve &)      # :28080, ops :29090, rate limit API nâng lên 100000/phút
DUR=15 tools/perf/run.sh <nhãn>                      # k6 qua grafana/k6:0.54.0; ONLY=users,write để chọn kịch bản
ONLY=user_get tools/perf/run.sh <nhãn>               # P5: GET /users/{id} (p95 <= 100 ms); PERF_DB/PERF_OUT chọn DB và thư mục khác
SOAK_DUR=10m SOAK_RPS=100 tools/perf/soak.sh <nhãn>  # P5: soak, lấy mẫu go_goroutines/RSS mỗi phút -> $OUT/soak-<nhãn>.csv
tools/perf/explain.sh <nhãn>                         # EXPLAIN (ANALYZE, BUFFERS) cho ~75 truy vấn danh sách/lọc/sắp xếp/keyset/tra cứu
tools/perf/startup.sh <nhãn>                         # PRF-07: 10 lần khởi động lạnh (exec -> /readyz 200) + RSS; chạy khi server chưa bật
```
Kịch bản k6 (`tools/perf/k6.js`, chạy lần lượt, mỗi kịch bản DUR giây): login (4 VU), users (tìm kiếm + lọc status, order_by=name, keyset mặc định, đi 2-3 trang), resources (lọc kind/status + keyset, order_by + total, label + expand), resources_scoped (token chỉ có quyền ở 5 customer), search, write (POST /resources). 10 VU, trừ search 25 VU.
Giới hạn spec phải tôn trọng: search 60 req/phút mỗi actor (script dùng 25 actor, mỗi VU 1 req/1,05 s nên search tối đa ~24 RPS); đăng nhập 20/phút mỗi IP (server tin proxy 127.0.0.0/8, script đổi X-Forwarded-For).

## Kết quả (sau tối ưu, DUR=15)
| API | RPS (mọi request) | p50 ms | p95 ms | p99 ms | SLO spec 9.2 |
|---|---|---|---|---|---|
| POST /auth/sessions (argon2id) | 42 | 87 | 147 | 249 | không có (4 VU, bị chặn bởi CPU argon2) |
| GET /users (q+status, order_by, keyset) | 771 | 9,8 | 20,9 | 98,6 | danh sách p95 <= 300: đạt |
| GET /resources (lọc, keyset, total, label, expand) | 551 | 15,4 | 34,6 | 44,7 | đạt |
| GET /resources, token giới hạn scope | 446 | 19,2 | 40,0 | 51,4 | đạt (lọc quyền) |
| GET /search | 23 (trần do rate limit) | 56 | 179 | 235 | không có |
| POST /resources | 623 | 15,0 | 21,5 | 28,6 | ghi p95 <= 300: đạt |
Lỗi 0% ở mọi kịch bản (G6b: bảng trên là G6; xem thêm bảng G6b bên dưới). "API đọc một đối tượng" (p95 <= 100) chưa đo riêng.

Trước/sau (cùng dữ liệu, bỏ 8 index mới và đặt lại `jit=on`, `plan_cache_mode=auto`): users p50 285 / p95 397 ms (44 RPS) -> 9,8 / 20,9 ms (771 RPS); resources p95 154 -> 35 ms (209 -> 551 RPS).

## EXPLAIN trước/sau (ms, 50k users / 200k audit / 50k jobs / 50k resources)
| Truy vấn | Trước | Sau | Thay đổi |
|---|---|---|---|
| users mặc định, trang 1 (có Seq Scan + Sort) | 246 (lạnh) / 38 | 0,6 | index users_created_idx |
| users keyset sâu | 38 | 0,11 | index + cận `created_at <=` |
| users order_by=name / email / -last_login_at | 85 / 104 / 39 | 0,3 / 0,3 / 0,8 | users_name_sort_idx, users_email_sort_idx, users_last_login_sort_idx |
| users lọc status=active, inactive_days | 57 / 36 | 0,13 / 0,19 | users_created_idx |
| resources keyset sâu | 20 | 0,13 | cận leading column trong KeysetCondition |
| resources order_by=name / kind / updated_at | 78 / 48 / 47 | 0,27 / 0,14 / 0,22 | resources_{name,kind,updated}_sort_idx |
| resources export (ORDER BY created_at DESC, id) | 62 (Sort chặn dòng đầu) | 43 (stream, không Sort) | dùng resources_created_idx |
| jobs lọc module | 26 | 4,6 | jobs_module_idx |
| audit lọc target_id không kèm target_type | 127 (quét mọi partition) | 0,27 | audit_events_target_id thay audit_events_target |
Còn chậm (ngoài vùng G6, xem Đề xuất): users lọc role_id 511 ms (nested loop Join Filter), audit count (include_total, 30 ngày) 170 ms, count(*) include_total ~10-25 ms ở 50k dòng.

## Thay đổi chính
- Migration `202612111350_perf_indexes.sql` (core) và `202612111351_resources_sort_indexes.sql` (inventory).
- Seek keyset kiểu OR không dùng được index range: thêm cận `c0 >= v` / `c0 <= v` cho cột đầu (platform/pagination.KeysetWhere, platform/query.KeysetCondition) -> trang sâu O(trang).
- Pool pgx: `jit=off` (JIT tốn 100-400 ms/truy vấn danh sách), URL có thể ghi đè. G6 còn đặt `plan_cache_mode=force_custom_plan` cho mọi phiên (bộ lọc "(@x IS NULL OR col=@x)" + cursor bị generic plan quét O(offset): jobs trang sâu 62 ms, custom 0,5 ms); từ 2026-12-24 bỏ, chỉ các truy vấn catch-all xin custom plan qua `db.CustomPlans` (mục "plan_cache_mode và xác thực máy" cuối file).
- Export stream: dataio.RunExport ghi từng khối 256 KB vào `core.exports.file_data` (AppendExportChunk), tải về đọc từng khối (ReadExportChunk), không còn bytes.Buffer / `[]record`; inventory `streamResources` đọc từng dòng bằng pgx (sqlc `:many` nạp cả bảng - hồi quy của G1c). Export 50k dòng (6,0 MB CSV): RSS đỉnh của server giữ 67 MB (= mức nền trước export), tức không tăng theo số dòng.
- Giới hạn: `pagination.SetMaxPageSize` (limits.page_size_max, trần cứng 200); `limits.page_size_max` hợp lệ 1..200.

## G6b - phần lõi (authz memo, xác thực 1 truy vấn, cache settings, login/ghi <= 10 truy vấn)
Đo lại cùng dữ liệu, DB webkit_g6bperf, `DUR=15 tools/perf/run.sh g6b`:
| API | RPS trước -> sau | p50 trước -> sau | p95 trước -> sau | p99 trước -> sau |
|---|---|---|---|---|
| POST /auth/sessions | 42 -> 41 | 87 -> 87 | 147 -> 174 | 249 -> 242 |
| GET /users | 771 -> 707 | 9,8 -> 10,1 | 20,9 -> 26,6 | 98,6 -> 119,7 |
| GET /resources | 551 -> 682 | 15,4 -> 12,4 | 34,6 -> 28,2 | 44,7 -> 38,2 |
| GET /resources (token scope) | 446 -> 684 | 19,2 -> 13,5 | 40,0 -> 22,1 | 51,4 -> 27,6 |
| GET /search | 23 -> 23 | 56 -> 32 | 179 -> 126 | 235 -> 164 |
| POST /resources | 623 -> 632 | 15,0 -> 14,7 | 21,5 -> 22,6 | 28,6 -> 27,4 |
| token sai (`Bearer undefined`), kịch bản mới `badtoken` | - -> 9314 | - -> 0,7 | - -> 2,0 | - -> 3,4 |
Login bị chặn bởi argon2id (CPU) nên không đổi; users/login chênh nhỏ là nhiễu (users vốn đã 1 truy vấn danh sách). Cải thiện nằm ở resources/scoped (bớt 3-5 truy vấn mỗi request).

Số truy vấn mỗi request (log statement Postgres, không tính BEGIN/COMMIT; trạng thái ấm):
| Request | Trước | Sau |
|---|---|---|
| Xác thực token | 3 (TokenByHash, UserStatus, UserIsSuper) | 1 (JOIN users, kèm super + tên/email cho audit) |
| GET /resources (admin) | 6 + settings | 4 (TokenByHash, TokenTouch*, UserHasGlobalPerm x1, danh sách) |
| GET /resources (token scope) | 9 | 6 |
| POST /auth/sessions | 12 (có 4x GetSettingValue) | 6 (+ BEGIN/COMMIT = 8; lạnh 2x GetSettingValue = 10) |
| POST /resources | 11 | 7 (+ BEGIN/COMMIT = 9; TokenTouch chỉ mỗi phút) |
Cả hai nay <= 10 theo spec 9.2 kể cả tính BEGIN/COMMIT và cache settings nguội.

Thay đổi:
- `module.RequestMemo` (go/module/memo.go): auth middleware tạo memo mới cho MỖI request, rbac memo hoá Check/ScopeFilter/HasAnyScopePermission theo (chủ thể, token, quyền, phạm vi). Chỉ lưu kết quả allow/deny (lỗi hạ tầng không lưu), xoá khi rbac ghi (withTx), không có bộ nhớ chung giữa các request; test `TestG6b_AuthzMemoNeverCrossesRequests` thu hồi binding rồi chứng minh request kế tiếp thấy ngay.
- `TokenByHash` JOIN users (trạng thái, is_super_admin, name, email); audit dùng `audit.WithActorInfo` thay vì `GetUserRef` mỗi lần ghi.
- settings: cache giá trị `GetSettingValue` TTL 5 s trong bộ nhớ từng instance, xoá ngay sau PATCH /settings ở instance xử lý; instance khác hội tụ trong tối đa 5 s (không Redis; LISTEN/NOTIFY không cần cho mức trễ này). Giá trị mô tả chính sách (idle timeout, MFA, password policy) nên chấp nhận trễ <= 5 s.
- Login: bỏ `SessionGet` sau `SessionInsert` (dựng Session từ dữ liệu vừa ghi).
- `db.statement_timeout` nay được nối vào pool (`db.ConnectWithOptions`), `limits.page_size_max` gọi `pagination.SetMaxPageSize` ở `Start` (test: go/webkit/perf_wiring_test.go).
- users `role_id`: `u.id IN (subjects UNION thành viên nhóm)` thay EXISTS tương quan: 511 -> 12 ms qua API (EXPLAIN 191/451 -> 0,3-0,6 ms).
- Audit `include_total` (~90-175 ms ở 200k dòng, 30 ngày): giữ đếm chính xác. Spec (dòng ~1424) định nghĩa `total_size` chỉ trả khi `include_total=true` và ghi rõ "đếm tốn chi phí"; ước lượng sẽ sai nghĩa `total_size` nên không dùng. Chi phí giới hạn bởi cửa sổ 30 ngày mặc định và `statement_timeout`.
- Token sai trả 401 nhanh: không tái hiện được treo 30 s. Đường token sai (sai tiền tố/độ dài) từ chối trước khi chạm DB; token đúng định dạng nhưng không có = 1 truy vấn index; không có throttle/khoá/rate-limit DB ở đó (rate limit là bộ nhớ). 3000 request song song 60 luồng: max 12 ms; k6 `badtoken` p99 3,4 ms. Nghi do lần chạy đầu trùng lúc seed/ANALYZE/khởi động server (không phải khoá auth). Test `TestG6b_GarbageBearerFast401` (60 request đồng thời, < 100 ms mỗi cái, đúng 401).
- H3 (đã điều tra tiếp): `Bearer undefined`/rỗng vẫn 401 trong 2 ms (k6 340k request, max 414 ms, song song ANALYZE/CREATE INDEX). Số 30 s = `RequestTimeout`/`WriteTimeout` của server (k6 mặc định 60 s). Cơ chế tái hiện được: khoá bảng giữ lâu làm 10 conn pool bị giữ hết, request cần DB (kể cả token đúng định dạng nhưng không tồn tại) chờ slot 7-10 s, ghi dính khoá chờ `statement_timeout` 10 s. Nguyên nhân gốc lần G6 đầu: seed/ANALYZE/index lúc chạy tranh pool. `statement_timeout`/`lock_timeout` nay trả 503 + Retry-After thay 500. Chi tiết docs/internal/progress/H3.md.

## Cấu hình pool / timeout / page_size (đối chiếu spec)
- statement_timeout mặc định 10 s (spec dòng 824): `db.ConnectWithOptions` đặt qua RuntimeParams. `db.statement_timeout` nay được nối vào pool (G6b).
- `db.max_conns` mặc định 10. Từ P1 có thêm `db.min_conns` (0), `db.max_conn_lifetime` (30m, jitter 10%), `db.max_conn_idle_time` (5m), `db.health_check_period` (1m) và metric chờ pool `webkit_db_pool_wait_*` (xem mục Sizing). Với 10 VU không thấy chờ pool.
- page_size: mặc định 50, tối đa 200 (kẹp im lặng, đã kiểm users/resources/jobs/groups/audit-events với page_size=100000 -> 200 dòng). `limits.page_size_max` trước đây không có tác dụng; nay có `SetMaxPageSize`, go/webkit gọi lúc khởi động (G6b).

## Đề xuất cho vùng G7c (không tự sửa)
1. Cache authz theo request (rbac): mỗi request danh sách gọi `UserHasGlobalPerm` 2 lần (Require ở router + `ScopeFilter` trong handler): GET /resources, /audit-events, /role-bindings, /groups/{id}/members; token scoped: UserHasGlobalPerm x2 + UserScopeIDs x2. Memo hoá `ScopeFilter`/`Check` theo (actor, perm, scope) trong context request (xoá cuối request) bỏ 1-3 truy vấn/request.
2. Gộp TokenByHash + UserStatus + UserIsSuper (3 truy vấn mỗi request xác thực) bằng một truy vấn JOIN, hoặc cache ngắn (<=5 s) theo token_hash.
3. `settings` đọc `GetSettingValue` mỗi lần (login: 4 lần, POST /resources: 1) - cache trong bộ nhớ có TTL ngắn, xoá khi ghi. Login hiện 12 truy vấn (> trần 10 của spec 9.2); POST /resources 11 (có thêm GetUserRef để lấy tên actor ghi audit - truyền tên qua context).
4. go/webkit/app.go: dùng `db.ConnectWithOptions(ctx, url, db.Options{MaxConns: cfg.DB.MaxConns, StatementTimeout: cfg.DB.StatementTimeout})`; và gọi `pagination.SetMaxPageSize(cfg.Limits.PageSizeMax)` lúc khởi động.
5. iam.queryUsers với `role_id`: viết lại EXISTS thành `u.id IN (SELECT subject_id ... subject_type='user') OR u.id IN (SELECT gm.user_id FROM group_members gm WHERE gm.group_id IN (SELECT subject_id ... subject_type='group'))` để tránh Join Filter 50k x bindings (511 ms).
6. audit: `include_total` đếm 30 ngày ~170 ms (quét cả partition); chỉ tính khi được yêu cầu (đã vậy) và cân nhắc cận trên/ước lượng khi dữ liệu lớn.

## K2 - S1 audit hash chain (ghi đồng thời)
Đo `ONLY=write` (POST /resources, mỗi request ghi 1 audit event trong cùng tx), DB webkit_k2 (50k users, 200k audit events), pool 10 kết nối, k6 DUR=20.
| Kịch bản | RPS trước -> sau | p50 ms | p95 ms | p99 ms |
|---|---|---|---|---|
| 10 VU | 629 -> 663 | 14,6 -> 13,8 | 23,5 -> 22,2 | 30,2 -> 28,5 |
| 40 VU | 679 -> 659 | 56,7 -> 57,4 | 76,3 -> 82,3 | 107,2 -> 115,3 |
Thay đổi: sự kiện `core.audit.recorded` publish trước khi khoá; INSERT event + INSERT audit_pii + UPDATE chain head gộp một câu lệnh sau `LockChainHead` (khoá dòng đầu chuỗi giữ một round trip + commit thay vì 4 câu lệnh); `VerifyChain` đọc theo trang keyset 2000 dòng (RAM O(trang)), danh sách user đã ẩn danh hoá lấy bằng truy vấn riêng. Số đo không đổi trong sai số: ở 10 kết nối pool và một máy dev, nút cổ chai là CPU/pool chứ không phải khoá chain (khoá serial hoá chỉ ~1 commit/lần, hàng nghìn commit/giây). Thiết kế vẫn tuần tự hoá mọi ghi; trần lý thuyết ~1/(thời gian commit). Hướng tiếp theo nếu cần > vài nghìn ghi/giây: sealer bất đồng bộ theo lô hoặc chain theo shard (cần cho phép UPDATE hash từ role sealer, trái AUD-05 hiện tại, nên chưa làm).

## P1 - EXTERNAL-3 (cookie auth, CSV import, batchInvite, pool, LISTEN/NOTIFY)
Máy đo: Xeon E5-2696 v4 2,2 GHz, 16 vCPU, Postgres 16 (docker compose). Máy có container khác chạy cùng lúc (load average 7–12), nên số đo chỉ để tham chiếu, không phải cam kết.

Số câu SQL mỗi request (testkit `TestSpec92_SQLPerRequestBudget`, đã ấm, không tính BEGIN/COMMIT):
| Request (cookie) | Trước | Sau |
|---|---|---|
| POST /resources | 10 (SessionGet, UserIsSuper, …, GetUserRef cho audit) | 8 (SessionGet JOIN users; WithActorInfo) |
| GET /me | 3 | 2 |
is_super_admin vẫn đọc mới ở mỗi request: nó nằm trong JOIN của SessionGet, không có cache giữa các request.

CSV import 5.000 dòng (`TestP_P3a_Import5000Rows`, 3 lần mỗi bên, DB webkit_p1):
| Bước | Trước (INSERT/UPDATE từng dòng) | Sau (CopyFrom + 1 UPDATE unnest) |
|---|---|---|
| POST /imports (parse + stage + enqueue, 1 tx) | 4,6 / 5,0 / 4,8 s | 0,69 / 0,71 / 0,63 s |
| ValidateImport (validate + ghi trạng thái, 1 tx) | 4,4 / 8,3 / 8,8 s | 0,25 / 0,25 / 0,19 s |

users:batchInvite, 200 user, mỗi user 1 nhóm và 1 role:
- Trước: khoảng 1.600 round trip, chưa kể audit:
  - 200 UserEmailExists;
  - 200 × (GetRoleCode, InsertInvitedUser, AddManualGroupMember, InsertInvitedBinding, InvitationRevokeOpen, InvitationInsert);
  - 200 GetUserView.
- Sau: khoảng 6 round trip cộng audit. Mỗi user vẫn có 1 audit event, vì đó là một mắt xích chain.
- Đính chính (N6, EXTERNAL-4 mục 7a): con số 6 ở trên chỉ tính phần ghi. Bước validate khi đó vẫn chạy cho từng dòng GroupExists, GroupBindingGrants (kiểm leo thang H3), GetRoleInviteInfo và các Authz.Check; phần ghi chạy GroupsGrantSuperAdmin (SEC-27) cho từng dòng. Tức là ít nhất 4 câu SQL mỗi dòng, khoảng 800+ câu cho 200 dòng.
- Sau N6 (`TestN6_5_BatchInviteRoundTrips`, đếm bằng testkit.QueryCounter, 200 dòng, mỗi dòng 1 nhóm và 1 role, không tính audit và BEGIN/COMMIT): 12 câu SQL với super admin, 13 câu với manager không phải super admin; với 1 dòng cũng là 12/13 câu.
  - Validate: GroupsInviteInfo 1 (nhóm tồn tại + binding của nhóm), GetRolesInviteInfo 1, UserHasGlobalPerm 4 (Authz.Check memo theo request), UserEffectiveGrants 1 (grantCap, chỉ khi không phải super admin), UsersByEmails 1.
  - Ghi: GetRoleCode 1, InsertInvitedUsers 1, AddManualGroupMembers 1, SuperAdminGroupIDs 1 (thay 200 × GroupsGrantSuperAdmin), ListUserViewsByIDs 1. InsertInvitedBindings là một pgx batch (1 round trip, không hiện trong QueryCounter). Invitation: auth.Service.IssueInvitations ghi theo lô; AuthOps giả trong test ghi từng user (400 câu, đã loại khỏi số trên).
  - Mỗi user vẫn có 1 audit event (mắt xích chain), nên tổng round trip của request vẫn tăng theo số dòng ở phần audit.

Job và event (LISTEN/NOTIFY): khi rảnh, worker chờ tới 30 s (fallback) hoặc tới hàng đến hạn kế tiếp. Job hoặc event commit sẽ được xử lý sau 9–17 ms (`TestP_P4b_…`, fallback đặt 1 phút). Trước P4b, độ trễ khi rảnh là 0,5–5 s, và mỗi worker poll mỗi 5 s.

GET /users/{id} (kịch bản k6 `user_get`, 10 VU, dữ liệu seed 50k users, DB webkit_p1_perf). SLO spec 9.2 cho đọc một đối tượng là p95 ≤ 100 ms: đạt.
| Lần | RPS | p50 ms | p95 ms | p99 ms | lỗi |
|---|---|---|---|---|---|
| DUR=20 (chạy cùng users, write) | 1207 | 7,6 | 11,4 | 14,7 | 0% |
| DUR=30 | 1177 | 7,8 | 11,9 | 14,7 | 0% |

Soak 10 phút (`SOAK_DUR=10m SOAK_RPS=100 tools/perf/soak.sh`):
- Tải: 60% GET /users/{id}, 25% GET /users, 10% GET /resources, 5% POST /resources.
- 60.001 request, 100 RPS, lỗi 0%, không bỏ iteration.
- Độ trễ: p50 8,6 ms, p95 13,7 ms, p99 16,3 ms, max 37 ms.

Lấy mẫu từ cổng ops (:29090/metrics) mỗi phút:
| Thời điểm | go_goroutines | process_resident_memory_bytes |
|---|---|---|
| đầu (trước tải) | 19 | 51,1 MiB |
| phút 1 → 10 (đang tải) | 39–41 | 50,6–51,7 MiB |
| cuối (5 s sau tải) | 19 | 50,6 MiB |
- Không thấy rò rỉ: goroutine trở về 19, RSS không tăng.
- Pool sau toàn bộ đợt đo: wait_count 97 (đa số lúc khởi động, khi pool rỗng), tổng thời gian chờ 0,26 s, canceled 0.
- Giới hạn của lần đo: 10 phút là ngắn. Leak chậm (vài MiB mỗi giờ) cần soak hàng giờ trên staging.

## Sizing
### Đăng nhập bằng mật khẩu (Argon2id)
- Tham số production AUTH-03: m = 19 MiB, t = 2, p = 1.
- `BenchmarkP_P5_Argon2idVerify` (go/internal/core/auth/login_perf_test.go), mỗi lần là một VerifyPassword thật:
  - `-cpu 1`: 39–45 ms CPU mỗi lần, tức khoảng 22–25 lần đăng nhập/giây trên mỗi vCPU.
  - `-cpu 4`: 15–16 ms mỗi lần, tức khoảng 65/giây trên 4 vCPU (16/vCPU). Băng thông bộ nhớ làm hiệu suất giảm khi chạy song song.
- Mỗi lần verify cấp phát khoảng 20 MB. Số lần băm chạy đồng thời bị chặn ở 4 mỗi tiến trình (`go/internal/core/auth/password.go`), nên đỉnh do Argon2 khoảng 80 MB mỗi pod.
- Helm đặt `GOMEMLIMIT` bằng 80% `resources.limits.memory` (409MiB với limit 512Mi; ghi đè hoặc tắt bằng `runtime.goMemLimit`). Tỷ lệ 80% **chưa đo** dưới tải; cần đối chiếu với RSS và heap thực tế rồi chỉnh.
- Tài khoản không tồn tại vẫn tốn đúng một lần hash (AUTH-05), nên dò mật khẩu cũng tốn CPU như đăng nhập thật. Rate limit 20 lần/phút/IP là chặn chính.
- Ví dụ ước lượng:
  - Pod mặc định (limit 1 vCPU) chịu khoảng 20 lần đăng nhập/giây, chưa tính phần việc khác.
  - 2.000 người đăng nhập trong 5 phút đầu ca là khoảng 7/giây: 1–2 pod đủ.
  - 2.000 người đăng nhập trong 1 phút là khoảng 33/giây: cần khoảng 2 vCPU chỉ cho hash.
- Khuyến nghị: tổ chức có đỉnh đăng nhập (đầu ca, sau sự cố) nên dùng SSO OIDC (`sso.mode: enforced` hoặc `optional`). Khi đó app không chạy Argon2: chi phí đăng nhập là một lần đổi code và xác minh ID token. Đăng nhập mật khẩu chỉ còn cho tài khoản break-glass. Không nên hạ tham số Argon2 để chịu tải.

### Pool DB và số replica
- Mỗi pod mở tối đa `db.max_conns` (mặc định 10) cộng 1 kết nối LISTEN riêng (P4b, không lấy từ pool).
- Tổng kết nối Postgres = replicas × (max_conns + 1) + Job migrate (1) + CronJob partitions (1) + superuser_reserved_connections (3).
- Ví dụ:
  - 2 replica × 11 = 22, ổn với `max_connections = 100` mặc định.
  - 8 replica × 11 = 88: sát trần, nên dùng PgBouncer (transaction mode không dùng được cho LISTEN, nên kết nối LISTEN phải đi thẳng tới Postgres hoặc qua pool session mode) hoặc giảm max_conns.
- Kích thước pool mỗi pod theo định luật Little: kết nối cần ≈ RPS × thời gian DB trung bình mỗi request.
  - GET /users/{id}: khoảng 1.200 RPS trên 10 kết nối mà không thấy chờ (wait_count không tăng trong lúc đo).
  - Job: `jobs.concurrency` (4) worker, mỗi worker giữ 1 kết nối khi chạy. max_conns phải lớn hơn concurrency ít nhất vài kết nối cho request.
- Tăng `max_conns` khi `rate(webkit_db_pool_wait_duration_seconds_total)` > 0 kéo dài (alert WebkitDBPoolWaiting, runbook 10.1) và DB còn dư CPU. Nếu DB đã bão hoà, thêm kết nối chỉ làm tăng độ trễ.
- `min_conns: 0` là mặc định an toàn khi có nhiều replica: không giữ kết nối nhàn rỗi.
- `max_conn_lifetime: 30m` có jitter 10%, giúp phân phối lại kết nối sau failover hoặc khi đổi PgBouncer.

### Audit include_total
- Đo trên 200k event (169k event trong cửa sổ 30 ngày mặc định), GET /audit-events?page_size=50, đã ấm:
  - không include_total: 11–16 ms;
  - include_total=true: 88–105 ms (lần đầu 274 ms).
- Chi phí tăng tuyến tính theo số event trong cửa sổ lọc. Với vài triệu event mỗi tháng, mức này có thể tới hàng giây và chạm `statement_timeout` (10 s → 503).
- UI không gửi include_total cho audit: AuditSection dùng next_page_token. Chỉ tab users, groups, service-accounts đếm bằng page_size=1, và các bảng đó nhỏ.
- Client API nên chỉ bật include_total khi thật cần, và thu hẹp khoảng thời gian (`occurred_after`/`occurred_before`) hoặc bộ lọc.

## M5 - kiểm request theo OpenAPI lúc chạy (api.validate_requests)
- Benchmark: `go test -run XXX -bench BenchmarkM_8_Overhead -benchtime=2s -count=3 ./go/internal/platform/reqvalidate/` (spec lõi thật, chi router + handler rỗng, so với cùng handler không bọc). Xeon E5-2696 v4, 16 luồng, Go 1.26:

| Request | Không kiểm | Có kiểm | Thêm mỗi request |
|---|---|---|---|
| POST /users (body JSON 3 trường) | 12–14 µs, 18 alloc, 6,1 KB | 39–44 µs, 94 alloc, 11,4 KB | ≈ 28 µs, 76 alloc, 5,3 KB |
| GET /audit-events (3 tham số query) | 11–12 µs, 16 alloc, 5,8 KB | 38–44 µs, 99 alloc, 9,4 KB | ≈ 29 µs, 83 alloc, 3,6 KB |

- Số alloc và KB đo lại ngày 2026-12-25 tại commit `3433d0d` (cùng máy, khớp `tools/perf/bench/baseline.txt`). Cột thời gian là số của lần đo đầu: lần đo lại chạy trên máy đang tải (40–65 µs) nên không thay.
- Phần "không kiểm" đã gồm httptest + chi, nên chi phí riêng của bước kiểm là khoảng 25–30 µs CPU mỗi request. So với thời gian một request API thật (1–15 ms, phần lớn là DB), đây là dưới 3%; ở 1.200 RPS mỗi pod là khoảng 3–4% một vCPU.
- Hai điều làm chi phí nhỏ: (1) validator JSON Schema 2020-12 (spec 3.1) được biên dịch một lần mỗi schema nhờ `openapi3.JSONSchema2020Cache`; thiếu cache, kin-openapi biên dịch lại schema body ở mỗi request (đắt hơn nhiều lần). (2) Bỏ phần kiểm security của kin-openapi (đã xác thực ở middleware trước; phần đó đọc lại toàn bộ body vào bộ nhớ).
- Tài liệu spec được nạp một lần lúc Build (vài chục ms) và dùng chung theo hash giữa các app trong cùng process (test dựng nhiều app).

## Soak 3 giờ (2026-12-12)

| Thông số | Giá trị |
|---|---|
| Kịch bản | k6 `soak`, 100 RPS cố định trong 3 giờ |
| Dữ liệu mồi | 50k user, 50k resource, 200k audit event (`tools/perf/setup.sh`) |
| Server | `serve`, chạy trên DB `webkit_soak` |
| Công cụ | `SOAK_DUR=3h tools/perf/soak.sh long3h` |

Máy chạy chung với các container khác và các agent khác chạy test song song, nên các số dưới đây chỉ dùng để tham khảo.

### Kết quả tải
- Tổng 1.079.916 request, đúng 100,0 RPS, lỗi 0%.
- Độ trễ: p50 9,1 ms, p95 17,9 ms, p99 27,4 ms, max 1,06 s (một lần, cùng lúc máy bận).

### Goroutine và RSS, lấy mẫu mỗi phút

| Giờ | Goroutine (min–max, tb) | RSS MiB (min–max, tb) |
|---|---|---|
| 1 | 39–45, tb 41,7 | 57,6–61,3, tb 59,4 |
| 2 | 39–58, tb 46,3 | 41,4–63,0, tb 54,1 |
| 3 | 52–58, tb 54,5 | 40,7–44,1, tb 42,4 |

### Nhận định
- **RSS** giảm dần, nên không có rò rỉ bộ nhớ.
- **Goroutine** tăng một bậc lúc 05:54Z, từ khoảng 45 lên khoảng 58, rồi giữ phẳng trong suốt giờ thứ 3 mà không tăng tuyến tính.
- Bậc tăng này trùng lúc máy chạy test nặng song song. Cách giải thích hợp lý: độ trễ tăng làm k6 mở thêm VU và kết nối keep-alive, mỗi kết nối giữ một goroutine. Đây không phải dấu hiệu rò rỉ.
- Chưa xác nhận được nguyên nhân bằng goroutine dump, vì binary không mở pprof.
- **Đã thêm (PRF-01):** `/debug/pprof` trên cổng ops, sau cấu hình `observability.pprof` (mặc định tắt, [runbook](vi/runbook.md)). Lần soak sau so dump đầu và cuối; nguyên nhân của lần đo này vẫn chưa được xác nhận.

## Q — DBA: Q2 (vận hành DB, ngân sách kết nối, PgBouncer, plugin)

### Điều kiện đo
- Máy: Xeon E5-2696 v4, 16 vCPU, chạy chung với container và agent khác (load average 20–50 lúc đo). Số đo chỉ để so sánh giữa các cấu hình trong cùng đợt, không phải cam kết.
- Postgres 16.15 riêng cho đợt đo (container `q2-pg`, `max_connections=100`, `shared_buffers=512MB`, `pg_stat_statements`), DB `webkit_q2perf` seed bằng `tools/perf/seed.sql` (50k users, 50k resources, 200k audit, 50k jobs) cộng 20k dòng cho mỗi plugin lt1..lt5.
- Server: 1 pod, `db.max_conns` 10, `limits.rate_limit_store=postgres` (để đo bộ đếm bulk-read dùng chung), build từ cây tạm có 5 plugin tổng hợp (mục dưới).
- Tải: `tools/perf/k6-plugins.js`, tốc độ đến cố định 500 req/s trong 45 s (22.507 request), 1 actor (token admin). Trộn: core 40% (GET /users 20, GET /users/{id} 5, GET /resources 10, POST /resources 5), plugin 60% (mỗi plugin: list 7, get 3, create kèm audit 2).
- Mỗi cấu hình chạy 3 lần, bảng ghi trung vị. Lệnh: `OUT=<dir> DUR=45 RATE=500 tools/perf/plugins-run.sh <nhãn>`.
- Kết nối = max `pg_stat_activity` của DB (lấy mẫu 1 s), trong ngoặc là phần của role plugin. CPU DB = `usage_usec` cgroup của container Postgres (chỉ Postgres này). WAL = `pg_current_wal_lsn()` chênh lệch. Chờ pool = tăng của `webkit_db_pool_wait_count_total` (core `plugin=""` / tổng các pool plugin).

### 5 plugin tổng hợp
`tools/perf/plugins-lt.sh` chép repo vào thư mục tạm, chạy `webkit-plugin new lt1..lt5` (sinh skeleton, sync `cmd/server/plugins_gen.go` trong cây tạm), thêm route `GET /ltN/{id}` và `POST /ltN` (INSERT + audit trong một transaction, qua `Deps.Tx`/`Deps.Audit`), index `created_at`, rồi build server. Repo thật không bị đổi. Script xoá và tạo lại DB `$DB` (mặc định `webkit_perf_q2`) nên chỉ nhận tên DB tạm theo `tools/perf/guard.sh`. Mỗi plugin có role và pool riêng như production (`webkit_plugin_ltN`), `rate_limit: 500` để giới hạn 50 req/s mặc định của plugin không cắt tải đo.

### Kết quả (trung vị 3 lần)
| Cấu hình | Kết nối (plugin) | Chờ pool core / plugin | p95 core đọc / ghi (ms) | p95 plugin đọc / ghi (ms) | CPU DB s/s (ms/req) | WAL MB/s (KB/req) | Ghi `core.rate_limits` |
|---|---|---|---|---|---|---|---|
| A. Mặc định cũ: pool plugin 4, mỗi request danh sách UPSERT 1 lần | 37 (24) | 1285 (tổng) | 30,3 / 38,0 | 19,9 / 30,7 | 2,26 (4,87) | 0,22 (0,46) | 14.591 |
| B. Mặc định Q2: pool plugin 2, bộ đếm bulk-read gộp 5 s | 27 (14) | 305 / 64 | 25,6 / 38,8 | 16,0 / 28,4 | 1,64 (3,58) | 0,16 (0,35) | 10 |
| C. B + PgBouncer 1.25 transaction, `cache_describe`, `max_prepared_statements=0` | 24 phía server | 504 / 38 | 27,3 / 34,5 | 17,1 / 27,6 | 2,31 (5,06) | 0,19 (0,41) | 10 |
| D. B + PgBouncer 1.25 transaction, `cache_statement`, `max_prepared_statements=200` | 23 phía server | 1686 / 94 | 31,2 / 39,7 | 19,7 / 32,0 | 1,80 (3,87) | 0,17 (0,35) | 10 |
| E. B + `db.max_conns` 16 (tinh chỉnh) | 33 (14) | 3 / 115 | 30,4 / 42,5 | 18,9 / 33,1 | 1,64 (3,54) | 0,16 (0,34) | 10 |

Lỗi 0% ở mọi lần đo hợp lệ. Lần đo A đầu tiên có 7,9% lỗi 503: giới hạn mặc định 50 req/s mỗi plugin (`limits.rate_limit`) chứ không phải DB; đã loại và đo lại với `rate_limit: 500`.

Nhận xét:
- **Bộ đếm bulk-read** (A → B): ghi vào `core.rate_limits` từ 14.591 dòng (1 UPSERT cho mỗi request danh sách) xuống 10 câu lệnh (1 UPSERT nhiều dòng mỗi 5 s mỗi pod). CPU DB mỗi request giảm khoảng 25% (4,87 → 3,58 ms) và WAL mỗi request giảm khoảng 25% (0,46 → 0,35 KB): đây là phần lớn chênh lệch giữa A và B. Test `TestQ2_BulkReadBatcherSharedAndBatched`: 6.000 lượt đọc của 2 pod → 6 câu UPSERT, đúng một cảnh báo.
- **Pool plugin 2** (A → B): 10 kết nối ít hơn ở 1 pod với 5 plugin, p95 plugin không xấu đi (16,0 so với 19,9 ms đọc). Pool plugin vẫn có chờ ngắn (64 lần/22.507 request) nhưng không làm tăng p95. Nhân theo replica, đây là mục chính của bảng sizing dưới.
- **Chờ pool core** dao động mạnh giữa các lần (44–1.900) vì máy dùng chung; `max_conns` 16 (E) gần như xoá chờ core nhưng p95 không tốt hơn: nút cổ chai lúc đo là CPU máy chứ không phải pool. Không đổi mặc định 10.
- **PgBouncer** (C, D): số kết nối server bị chặn ở `max_db_connections` (24) bất kể số pod. `cache_describe` gửi lại toàn bộ SQL mỗi lần (Parse không tái dùng plan) nên tốn CPU DB hơn khoảng 40% so với B; `cache_statement` với PgBouncer ≥ 1.21 và `max_prepared_statements` gần như ngang B. Với 1 pod, PgBouncer không có lợi; lợi ích nằm ở bảng sizing khi replica × pool vượt `max_connections`.

### PgBouncer: tương thích (Go integration qua PgBouncer 1.25.2, transaction mode)
Gói: `internal/core/auth`, `internal/core/rbac`, `internal/core/jobs`, `internal/core/iam`, `internal/platform/pluginiso`, `webkit`, `plugins/inventory/backend` (`WEBKIT_TEST_DB` trỏ vào PgBouncer, migrate đã chạy thẳng vào Postgres trước). Chi tiết và cấu hình mẫu: docs/guides/pgbouncer.md.
| `default_query_exec_mode` | PgBouncer | Kết quả |
|---|---|---|
| `cache_statement` (mặc định) | `max_prepared_statements=0` | Hỏng: `prepared statement "stmtcache_…" does not exist` (phần lớn test auth, rbac) |
| `cache_statement` | `max_prepared_statements=200` (≥ 1.21) | Đạt |
| `cache_describe` | `max_prepared_statements=0` | Đạt |
| `describe_exec` | `max_prepared_statements=0` | Gần đạt: 1 test auth hỏng do unnamed statement đổi kết nối server giữa 2 round trip |
| `exec`, `simple_protocol` | bất kỳ | Hỏng: tham số jsonb truyền dạng `[]byte` (sqlc) bị mã hoá thành bytea (`invalid input syntax for type json`) |
Lỗi còn lại ở mọi chế độ là có chủ đích: `TestP_P4b_*` và `TestP_P1_DBNotifyAcrossPods` LISTEN qua DSN của pool (qua PgBouncer thì không nhận NOTIFY; server dùng `db.listen_url`, test `TestQ2_ListenURLBypassesPooler` đạt), `TestDBStatementTimeoutWired` (PgBouncer bỏ startup parameter; đặt bằng `ALTER ROLE ... SET`, server ghi log ERROR khi phát hiện).

### Sizing: replicas × plugins → kết nối Postgres
Công thức (server tính lúc khởi động, metric `webkit_db_connection_budget_*`): `pods × (db.max_conns + LISTEN + pool privacy + Σ pool plugin) + db.reserved_conns`, LISTEN = 1 (+1 khi có plugin), pool privacy = 1 nếu đặt `WEBKIT_DB_PRIVACY_URL` (0 nếu bỏ trống), pods = `db.expected_replicas` (Helm: `replicaCount + 1` surge). Mặc định Q2: max_conns 10, pool plugin 2, reserved 3. Trong ngoặc: mặc định cũ (pool plugin 4).
| pods \ plugins | 0 | 1 | 5 | 10 | 20 |
|---|---|---|---|---|---|
| 2 | 25 (25) | 31 (35) | 47 (67) | 67 (107) | 107 (187) |
| 4 | 47 (47) | 59 (67) | 91 (131) | 131 (211) | 211 (371) |
| 8 | 91 (91) | 115 (131) | 179 (259) | 259 (419) | 419 (739) |
| 16 | 179 (179) | 227 (259) | 355 (515) | 515 (835) | 835 (1475) |
So với `max_connections` 100 (97 dùng được): trên 80% server cảnh báo (alert `WebkitDBConnectionBudgetHigh`), trên 100% server từ chối khởi động trừ khi `db.allow_overcommit: true`. Quá ngưỡng thì: giảm `db.max_conns` hoặc `limits.db_pool` của plugin ít dùng, tăng `max_connections` (mỗi kết nối ~10 MB + work_mem), hoặc đặt PgBouncer (khi đó số kết nối server = `max_db_connections` của PgBouncer, đặt `db.allow_overcommit: true`).

### Các thay đổi khác của Q2
- `core.rate_limits`: job `jobs.rate_limits_cleanup` mỗi 5 phút xoá cửa sổ hết hạn theo lô 1.000 dòng (`FOR UPDATE SKIP LOCKED`, quét `rate_limits_window_start_idx` theo thứ tự, không cần index mới). Test: `TestQ2_RateLimitCleanupBatches`, `TestQ2_RateLimitCleanupUsesIndex`, `TestQ2_RateLimitsCleanupJob`.
- Bộ đếm bulk-read gộp: độ trễ cảnh báo tối đa `limits.bulk_read_flush_interval` (5 s), cảnh báo vẫn đúng một lần mỗi actor mỗi giờ trên cả cụm; actor vượt ngưỡng chỉ trên một pod được flush ngay. Flush khi tắt pod (graceful). `0s` = hành vi cũ.
- Role plugin: `statement_timeout`, `lock_timeout`, `idle_in_transaction_session_timeout` đặt bằng `ALTER ROLE` lúc migrate (manifest `limits.*` kẹp bởi trần core), cùng `CONNECTION LIMIT`.
- Pool plugin: mặc định 2 (trần `plugins.max_db_pool` 8), `min_conns` 0, đóng kết nối rảnh sau 2 phút, lifetime 30 phút + jitter 20%. Metric `webkit_db_pool_*{plugin}`.

## Q — DBA: Q1 (review mọi truy vấn, index, khoá, sức khoẻ bảng, include_total, search)
**Điều kiện đo.**
- Máy: Xeon E5-2696 v4, 16 vCPU, Postgres 16 (docker compose, cấu hình mặc định của image: `shared_buffers` 128 MB, `random_page_cost` 4).
- Máy dùng chung với các agent khác: load average 8–35 trong lúc đo. Mỗi số tải là trung vị 3 lần chạy, mỗi lần ghi kèm load.
- DB webkit_q1perf: `tools/perf/setup.sh` cộng `tools/perf/seed_scale.sql`:
  - 50k user, 50k resource, 50k job;
  - 2M audit event trên 5 partition tháng (08–12/2026), mỗi event có 1 dòng audit_pii;
  - 50k session, 200k notification, 300k login_events, 30k idempotency key, 100k outbox/delivery, 20k auth_throttle, 20k invitation.
- Server: `server.before` (build trước Q1) và `server.after`. Pool 10 kết nối. `audit.tamper_evidence=hash_chain`, trừ dòng "none".

**Chạy lại:**
```
PERF_DB=webkit_q1perf PERF_OUT=.orch/q1 PERF_HTTP_PORT=28580 PERF_OPS_PORT=29590 tools/perf/setup.sh
docker compose exec -T db psql -U webkit webkit_q1perf -v audit_rows=1800000 < tools/perf/seed_scale.sql
PERF_DB=webkit_q1perf PERF_OUT=.orch/q1 tools/perf/explain-all.sh <nhãn>   # 1) GENERIC_PLAN cho cả 428 truy vấn sqlc, 2) ANALYZE ~130 dạng
PERF_DB=webkit_q1perf RUNS=3 tools/perf/explain-median.sh A10 Q-X5b ...    # trung vị N lần cho từng mục của explain.sql
PERF_DB=... PERF_OUT=... BASE=http://localhost:28580 tools/perf/chain-bench.sh <nhãn>   # ghi có audit 10/40/80 VU x3
PERF_OUT=... BASE=... tools/perf/chain-batch.sh <nhãn>   # write_core + batchInvite 200 user chạy song song
```

### Kiểm kê (pass 1, GENERIC_PLAN, 428 truy vấn)
- Truy vấn có seq scan trên bảng ≥ 5.000 dòng: 24 trước Q1, 17 sau.
- 17 truy vấn còn lại đều chấp nhận được:
  - đếm toàn bảng mà spec bắt buộc (CountJobs, ScimUsersCount);
  - retention hoặc privacy chạy hằng ngày, hoặc theo yêu cầu;
  - VerifyChain, vốn phải đọc toàn bộ chain;
  - CountActiveOwned của inventory: seq scan chỉ vì seed gán mọi resource cho 1 owner.
- Không truy vấn nào lỗi khi lập kế hoạch.

### EXPLAIN (ANALYZE) trước → sau (ms)
Chỉ liệt kê dòng thay đổi do Q1. Dòng có ‡ là trung vị 3 lần đo bằng `explain-median.sh`.

| Truy vấn | Trước | Sau | Thay đổi |
|---|---|---|---|
| Super admin FOR UPDATE (chốt chặn admin cuối, Lock/List…ForUpdate) | 32,8 (seq scan users) | 0,9 ‡ | `IN (cờ UNION binding)` + `users_super_admin_idx` |
| SuperAdminEmails | 7,5 | 0,4 ‡ | index partial |
| InvitationRevokeOpen / RevokeInvitations | 14,3 (seq scan) | 0,3 ‡ | `invitations_user_open_idx` |
| ForwardOutboxStats (mỗi lần scrape metrics, mỗi pod) | 197 | 43 ‡ | chỉ đọc delivery mở/failed; seed có 2.007 dead-letter, bình thường gần 0 |
| SearchUsers "an nguyen" (10k user khớp) | 135 (GIN; 152–277 khi máy bận) | 12 ‡ | GiST(siglen=64) KNN, tối đa 50 ứng viên mỗi nhánh |
| SearchUsers "user7" | 13,5 | 5,0 ‡ | như trên |
| SearchGroups (bảng 51k nhóm, lúc đo có rác bench) | 495 (seq scan, `name %` không dùng được index `lower(name)`) | 1,5–3 | truy vấn dùng `lower(name)` |
| Retention login_events (1 ngày quá hạn, trạng thái ổn định) | 113–190 (seq scan) | 21–37 | BRIN `login_events_at_brin` |
| DeletePIIRange (1 tuần) | seq scan toàn audit_pii | 800 (BRIN, 101k dòng) | BRIN `audit_pii_occurred_brin`; xoá cả tháng (22% bảng) vẫn seq scan, đúng lựa chọn |
| Audit `include_total`, kết quả vừa một trang (lọc target/request/batch) | 1 câu đếm | 0 câu | tổng = số dòng của trang (audit + `pagination.RunList`) |
| Audit count 7 ngày / 92 ngày (index-only, 0 heap fetch) | 119 / 513 | 94 / 412 ‡ | không đổi về bản chất: ~0,35 µs mỗi event khớp, xem DECISIONS |

Ghi chú về số đo:
- Số "trước" của search đo bằng GIN. Bản GiST mặc định (siglen 12) chậm với chuỗi không khớp (30–45 ms cho 'zzqx' hoặc 'res-4' trên users), nên chọn siglen=64.
- Giữ cả GIN lẫn GiST không giúp được: planner chọn GiST cho bitmap.
- Danh sách `GET /users?q=` dùng GiST (siglen=64): 'user1234' 2,6–3,9 ms, 'an nguyen' 1,6–2,5, 'phuc' 2,6, không khớp 'zzz' 16–26 ms. Với GIN trước đó: 3,3–4,6, 1,1–2,9, 1,7–5,5, 23–28. Hai loại index tương đương cho bộ lọc.

### Hash chain: ghi đồng thời (POST /groups, 1 audit event mỗi request, pool 10)
| VU | none: RPS / p95 | hash_chain trước: RPS / p95 | hash_chain sau: RPS / p95 | Backend chờ khoá / active (trung bình) |
|---|---|---|---|---|
| 10 | 600 / 26 | 211 / 118 | 222 / 105 | 3,6–4,2 / 5,5 |
| 40 | 650 / 82 | 243 / 251 | 204 / 288 | 3,3–4,2 / 5,8 |
| 80 | 711 / 141 | 203 / 511 | 207 / 556 | 3,4–4,0 / 5,5 |

- **Trần ghi khi `hash_chain` bật: khoảng 200–245 ghi có audit mỗi giây trên máy này.** Con số không phụ thuộc số VU. Khi tắt chain, cùng kịch bản đạt 600–710/giây (giới hạn bởi pool).
- Một lần ghi giữ khoá dòng đầu chuỗi trong thời gian: LockChainHead (1 round trip), append (INSERT event với 9 index + audit_pii + UPDATE head), rồi COMMIT (fsync). Tổng khoảng 4–5 ms trên máy này.
- Không rút ngắn thêm được nếu vẫn giữ AUD-05:
  - Hash dùng khoá HMAC chỉ có trong app. Tính hash trong SQL thì phải gửi khoá vào câu lệnh, và khoá sẽ lộ qua log tham số.
  - Không UPDATE được audit_events sau khi đã ghi.
- Với một lần ghi đơn, thứ tự đã tối ưu sẵn: audit là câu cuối trước COMMIT. Q1 đổi thêm `module.Deps.Record` để publish event trước rồi mới ghi audit.
- Ước lượng production: với COMMIT dưới 1 ms (NVMe, cùng AZ), trần sẽ nằm khoảng 600–1.000 ghi/giây.

**Ghi hàng loạt không còn chặn người khác.**
- Đo A/B xen kẽ, cùng DB, 3 cặp. Tải: write_core 10 VU, chạy song song với vòng lặp `users:batchInvite` 200 user.
- Trước Q1: batch giữ chain head từ event đầu tới COMMIT, 2 round trip cho mỗi event.
- Sau Q1: `audit.Deferred.Flush` khoá một lần và gửi một pgx batch. Import commit và batchInvite dùng cơ chế này.

| | write_core RPS | p95 ms | p99 ms | batchInvite trung vị ms | số batch / 30 s |
|---|---|---|---|---|---|
| trước | 153,6 | 138,6 | 600,8 | 1.323 | 22 |
| sau | 197,2 | 131,2 | 278,8 | 1.016 | 28 |

### Khoá, transaction dài
- **Job worker:** claim bằng FOR UPDATE SKIP LOCKED trong transaction ngắn, chạy handler ngoài transaction và dùng lease.
- **Event batch:** commit trước khi gọi mạng.
- **Export:** audit đọc theo trang keyset 200 dòng. Riêng `streamResources` của inventory là một SELECT dài: giữ snapshot suốt thời gian xuất và chạm `statement_timeout` 10 s khi bảng rất lớn. Đây là vùng của P5, chỉ ghi nhận.
- **Advisory lock:** chỉ có loại `pg_advisory_xact_lock` lúc đồng bộ khởi động.
- **Import commit:** trước Q1 giữ chain head suốt vòng lặp các dòng; nay giữ trong một batch.
- **DDL partition:** dùng `lock_timeout` 2 s và thử lại. DETACH một partition 450k event giữ ACCESS EXCLUSIVE 1,6 s, do phải kiểm FK từ audit_pii.

### Sức khoẻ bảng
- Migration `202612211001_q1_table_health.sql`: autovacuum và fillfactor riêng cho từng bảng; lý do ghi trong file.
- Retention bổ sung: login_events 90 ngày, auth_throttle cũ hơn 48 giờ, token một lần quá hạn 24 giờ.
- Retention đo bằng EXPLAIN với dữ liệu seed:
  - sessions: 23 ms;
  - auth_throttle: 34 ms;
  - delivered outbox: 500 ms;
  - notifications: 200 ms.
- Partition audit:
  - Partition mới được tạo kèm autovacuum theo lượng insert.
  - Có thêm metric coverage và alert `WebkitAuditPartitionMissing`.

### pg_stat_user_indexes sau tải k6 (reset trước khi chạy)
- `users_last_login_idx`: 0 scan, và không truy vấn nào dùng được, vì bộ lọc là `COALESCE(last_login_at, created_at)`. Đã bỏ.
- Các index 0 scan khác chỉ là phần k6 không chạm tới (notifications, sessions, jobs, label…). Không có index nào thừa theo prefix (đã kiểm bằng truy vấn trên `pg_index`).
- `users_status_idx` được giữ: đếm status=disabled mất 22–39 ms khi không có index, 2–5 ms khi có.

### k6 toàn bộ (DUR=15): không dùng để so sánh trước/sau
- Load lúc chạy dao động từ 7 đến 27, và inventory bị chặn ở 200 req/s bởi `limits.rate_limit` của plugin (503 ở `resources`, 88%).
- Thay đổi DB được đánh giá bằng EXPLAIN trung vị và A/B xen kẽ ở trên.

## T2: DETACH partition audit (EXTERNAL-7 4.1)
Schema thử riêng, partition 2,1 triệu event, `audit_pii` 4 triệu dòng (không phân vùng), đã xoá PII của partition. Cột đo là thời gian câu `DETACH PARTITION`, tức thời gian giữ ACCESS EXCLUSIVE trên `audit_events`.

| Trước DETACH | Kế hoạch kiểm FK | Thời gian giữ khoá |
|---|---|---|
| không làm gì | hash join qua hai heap | 4,97 s |
| ép merge join | merge join | 2,49 s |
| `VACUUM (ANALYZE)` hai bảng | index-only | 0,43-0,54 s |

VACUUM tốn 3,9 s + 1,5 s nhưng chạy ngoài khoá. Số đo trên máy dev dùng chung; tỷ lệ đáng tin hơn giá trị tuyệt đối.

## Redis: cache phiên và quyền (2026-12-14)
`tools/perf`, k6 12 giây mỗi API, 1.000 phiên khác nhau, 20.000 user, Redis 7.2 cùng máy. Trong lúc đo, cache bị xoá toàn bộ khoảng 6 lần mỗi giây; tỷ lệ trúng 87-92%. Không có request lỗi.

| VU | API | PostgreSQL (req/s) | Có Redis (req/s) | p95 trước | p95 sau |
|---|---|---|---|---|---|
| 100 | count | 2.599 / 2.759 | 5.310 / 5.779 | 50 / 46 ms | 30 / 27 ms |
| 100 | user_get | 937 / 1.056 | 1.544 / 1.470 | 127 / 116 ms | 116 / 105 ms |
| 100 | users | 746 / 759 | 1.198 / 1.012 | 168 / 181 ms | 138 / 160 ms |
| 10 | count | 1.808 | 2.976 | 8,1 ms | 5,6 ms |
| 10 | user_get | 892 | 967 | 15,2 ms | 17,8 ms |
| 10 | users | 571 | 750 | 23,9 ms | 20,8 ms |

Hai số cách nhau bằng "/" là hai cặp chạy xen kẽ. Ở tải thấp lợi ích nhỏ, và p95 của `user_get` không giảm (một lần chạy). Ở lần `count` đầu, p99 tăng từ 58 lên 72 ms. Máy dev dùng chung; k6, app, PostgreSQL và Redis giành CPU của nhau, và PostgreSQL đi qua port mapping của Docker còn Redis thì không, nên tỷ lệ này có phần lợi cho Redis.

## Soak 2 giờ của đợt ổn định nền (2026-12-14)
`SOAK_DUR=2h SOAK_RPS=100 tools/perf/soak.sh`, 1 tiến trình, 50.000 user, không có Redis, máy dev dùng chung.

| Chỉ số | Kết quả |
|---|---|
| Lỗi | 0% |
| Độ trễ p50 / p95 / p99 | 9,2 / 21,5 / 35,5 ms |
| RSS trung bình mỗi 20 phút | 67,0 → 64,5 → 64,2 → 63,4 → 63,9 → 64,4 MiB |
| Goroutine khi có tải | 47-48, về 28 khi hết tải |

Không thấy rò rỉ. Giới hạn: tải đều 100 RPS, một tiến trình; bản build có trước thay đổi bắt buộc dùng Redis và trước hai bản sửa khoá do không hoạt động và passkey.

## R-09: ba tầng đo hiệu năng trong CI (2026-12-19)
Bộ đo là `tools/core-api-bench` (bộ đọc `core_api` dưới role plugin thật), ngân sách ở `tools/core-api-bench/budgets/{small,standard,large}.txt` (p95 ms, mỗi dòng một truy vấn). `corebench check` hỏng khi một truy vấn vượt ngân sách, lỗi, trả kết quả khác bản tham chiếu, hoặc ngân sách trỏ tới truy vấn không còn.

| Tầng | Chạy khi | Dữ liệu | Ngân sách | Thời gian đo |
|---|---|---|---|---|
| Smoke | mỗi PR, job `perf-smoke` | Small (5.000 user, 100.000 audit), 31 truy vấn, `-n 60 -min 30 -conc 0` | `small.txt`: khoảng 5 lần p95 trên máy dev (16 CPU) vì runner 2 vCPU chậm và nhiễu; bắt lỗi lớn, không bắt sai lệch nhỏ | đo 2 phút 18 giây trên máy dev kể cả build (seed 46 s); chạy cả 113 truy vấn mất 7 phút, nên smoke chỉ chạy truy vấn có ngân sách và bản tham chiếu của chúng. Chưa đo trên runner GitHub (2 vCPU, chậm hơn, kèm kéo image Go và Postgres) |
| Nightly | 20:17 UTC hằng đêm, `perf-nightly.yml` | Standard (50.000 user, 1 triệu audit, 500.000 bản ghi plugin) | `standard.txt` = ngân sách sản phẩm (spec 8.1) | 28,6 phút trên máy dev, đang chạy song song với seed Large (seed 383 s); artifact `perf-standard-<run>` giữ 30 ngày |
| Large | trước mỗi release, `perf-large.yml` (chỉ `workflow_dispatch`) | Large (500.000 user, 10 triệu audit, 5 triệu bản ghi plugin) | `large.txt` | seed khoảng 70 phút; runner GitHub có thể thiếu đĩa (cần khoảng 15 GB) hoặc chậm hơn máy tham chiếu: chạy lại trên máy tham chiếu nếu cần |

Khi chạy với `--check`, runner mở một kết nối riêng tới database thử nghiệm sau khi đo. Kết nối nạp `auto_explain` và chuyển sang `webkit_plugin_corebench` để chạy truy vấn audit 30 ngày. Cần có quyền nạp extension trên database tạm. Xem trường `method.audit_30d_partitions` trong `results.json`. Trên PostgreSQL 16 với Small, lần kiểm ngày 19/12/2026 đạt 31/31 ngưỡng và đọc 2/8 partition. Nếu thiếu kế hoạch bên trong hàm, không trả dữ liệu hoặc quét mọi partition, job thất bại.

### Hai truy vấn cần theo dõi

Bộ đo [PR-15B](../tools/core-api-bench/baselines/search-audit-pr15b/report.md) trên 500.000 user và 10 triệu sự kiện ghi nhận p95 tìm cụm từ “Văn An” là 16,4 ms (ngưỡng 15 ms). Audit 366 ngày đạt 2.437 ms, còn 63 ms dự phòng. Khi chạy Large, đối chiếu lại cả hai với ngân sách hiện hành và lưu kết quả cùng thông tin máy chạy.

## Kích thước binary (PRF-13)
`tools/perf/binary-size.sh` build `cmd/server` như `deploy/Dockerfile` (linux/amd64, `CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`) và so với số ghi trong `tools/perf/bench/binary-size.txt`. Ngày 2026-12-25, commit `3433d0d`, Go 1.26, Xeon E5-2696 v4: 51.843.234 byte (49,4 MiB). Job `bench` của `perf-bench.yml` chạy hằng đêm, ghi vào job summary và cảnh báo khi tăng quá 10%; không làm job đỏ, không chạy trên PR. Chấp nhận kích thước mới bằng `tools/perf/binary-size.sh --record`.

## Gate microbench (PRF-08)
`tools/perf/benchcmp.sh` chạy benchmark Go không cần DB (chuỗi pre-auth + rate limit memory, request bị 401, SecurityHeaders, AccessLog, JSON 200 dòng, cursor keyset, kiểm OpenAPI `BenchmarkM_8_Overhead`), mỗi cái 10 lần, rồi so với `tools/perf/bench/baseline.txt`. Workflow `perf-bench.yml` chạy hằng đêm và chạy tay; không chạy trên PR, không tự mở issue.

```
tools/perf/benchcmp.sh run /tmp/new.txt
tools/perf/benchcmp.sh check tools/perf/bench/baseline.txt /tmp/new.txt
tools/perf/benchcmp.sh run tools/perf/bench/baseline.txt   # cập nhật baseline sau khi chấp nhận thay đổi
```

- **Chặn:** trung vị allocs/op tăng quá 1% (số đếm này ổn định qua các lần chạy; dưới 100 allocs thì thêm một cũng hỏng) hoặc B/op tăng quá 10%; benchmark thiếu hoặc chưa có trong baseline.
- **Chỉ tham khảo:** ns/op và CV của nó. Baseline đo trên máy dev đang tải cao nên ns/op trong đó không so được với runner. Chỉ đặt ngưỡng ns/op (PR riêng, kèm số đo) khi CV trên runner GitHub dưới 10% qua ít nhất 10 lần.
- Baseline gắn với phiên bản Go: đổi Go (hoặc dependency trên đường request) mà gate đỏ thì xem diff rồi cập nhật baseline.

- **Smoke trên PR:** job `test-go` chạy mọi benchmark đúng một lần (`-benchtime=1x`, gói nào có `func Benchmark` thì tự được gồm), chỉ để bắt benchmark không còn chạy được; không kiểm số.
- **Chưa kiểm chứng (2026-12-23):** `perf-bench.yml` chưa có lượt chạy nào trên runner GitHub, nên chưa có CV của ns/op và chưa đếm được 10 lượt liên tiếp không báo động giả.

## PRF-07: đo lại end-to-end trên DB tạm (2026-12-23) - NHIỄU, CHỈ THAM KHẢO
**Không dùng số nào ở mục này làm ngưỡng gate (R-O1).** Máy đang tải rất cao (load 1 phút 26–64 trên 16 lõi, trần của guard là 4) nên đo với `PERF_ALLOW_LOAD=1`.

Môi trường: commit `6939195` (cây làm việc chỉ sửa `tools/perf`), Go 1.26.12, Linux 6.8.0-85, Xeon E5-2696 v4 2,2 GHz 16 vCPU, 32 GB RAM, governor không đọc được, Postgres 16.15 (`shared_buffers` 128MB, `max_connections` 100, `synchronous_commit` on) trong container dùng chung, k6 0.54.0 cùng máy, Redis có. Server: `webkit.yaml` như đã commit (`tamper_evidence: none`, `migrate.on_start: true`), pool 10, `api_per_minute` 100000. Dữ liệu `seed.sql` (50k users / 200k audit / 50k jobs / 50k resources), DB `webkit_perf_s2`, đã xoá sau khi đo.

Cách đo: warm-up một lượt `DUR=5` (bỏ), rồi 3 lượt `DUR=15` (lượt 2 đảo thứ tự kịch bản). Ít hơn phương pháp đích của PRF-07 (5 lượt, `DUR>=60`, warm-up 30 s) do giới hạn 20 phút. Trong bảng: trung vị 3 lượt, CV = độ lệch chuẩn / trung bình.

| API | RPS | p50 ms | p95 ms | p99 ms | CV p95 | p95 G6b / P1 | chênh p95 |
|---|---|---|---|---|---|---|---|
| POST /auth/sessions | 42 | 89,8 | 139,1 | 236,3 | 14% | 174 | -20% |
| GET /users | 390 | 20,3 | 43,4 | 181,6 | 16% | 26,6 | +63% |
| GET /resources | 417 | 21,3 | 47,6 | 60,6 | 7% | 28,2 | +69% |
| GET /resources (token scope) | 504 | 18,0 | 33,7 | 45,0 | 7% | 22,1 | +52% |
| GET /search | 23 (trần rate limit) | 30,8 | 171,3 | 265,9 | 10% | 126 | +36% |
| POST /resources | 212 | 45,0 | 74,1 | 94,3 | 24% | 22,6 | +228% |
| `badtoken` (401 là đúng) | 6130 | 0,7 | 4,2 | 8,1 | 19% | 2,0 | +110% |
| GET /users/{id} | 734 | 12,3 | 23,1 | 31,3 | 9% | 11,4 (P1) | +103% |

Lỗi 0% ở mọi kịch bản (trừ `badtoken`, cố ý 100%). p95 vẫn dưới SLO spec 9.2 (danh sách/ghi <= 300 ms, đọc một đối tượng <= 100 ms).

Khởi động (`tools/perf/startup.sh`, 10 lần, load khoảng 58–64; PERF.md trước đây chưa có số): exec -> `/readyz` 200 trung vị 1964 ms (1604–2262, CV 10%), gồm kiểm migration lúc boot. RSS lúc ready trung vị 93,0 MiB (78,8–94,1, CV 5%); RSS idle sau 30 s (một mẫu) 92,8 MiB.

Soak 5 phút, 100 RPS (`SOAK_DUR=5m`): lỗi 0%, p50 9,2 / p95 23,5 / p99 39,4 ms (P1, 10 phút: 8,6 / 13,7 / 16,3).

| Thời điểm | go_goroutines | RSS MiB |
|---|---|---|
| trước tải | 30 | 82,3 |
| phút 1 → 5 | 47–51 | 81,8–82,7 |
| 5 s sau tải | 27 | 82,6 |

Kết luận so với tiêu chí ±30% của PRF-07: **chưa kết luận được**. Chỉ login nằm trong khoảng. Độ trễ cao hơn không tách được khỏi tải máy (lần đo P1 có load 7–12). RSS (~51 -> ~82 MiB) và goroutine lúc rảnh (19 -> 27–30) cũng cao hơn P1; chưa điều tra nguyên nhân. Cần đo lại trên máy rảnh (load < 4, 5 lượt, `DUR>=60`, soak 1–2 giờ) trước khi cập nhật số chuẩn, mở issue hồi quy hoặc đặt ngưỡng cho PRF-08..PRF-10 và PRF-02.

## PRF-11: baseline worker job và dispatcher event (2026-12-23) - NHIỄU, CHỈ THAM KHẢO
**Không dùng số nào ở mục này làm ngưỡng.** Đây là mốc "trước" cho COR-10 (timeout handler) và COR-11 (nhiều dispatcher). Khi so trước/sau, chạy cả hai bên trên cùng máy, xen kẽ, cùng lúc; đừng so với bảng này nếu tải máy khác.

```
WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/webkit_perf_x?sslmode=disable' \
  go test -run '^$' -bench PRF11 -benchtime=1000x -count=5 -timeout 20m ./go/internal/core/jobs
```
Cần DB riêng: bench xoá (TRUNCATE) các bảng job/event, và từ chối DB không tên `webkit_perf_*`/`*test*` (trừ khi `WEBKIT_TEST_ALLOW_DROP=1`). Một lượt đầy đủ mất khoảng 8 phút trên máy đang tải. Bench đi qua API công khai và `Module.Run` (worker, dispatcher, LISTEN/NOTIFY như production, `jobs.go` không đổi).

Môi trường: mã sản phẩm ở `76cd015` (đã gồm #128, đổi `TickSchedules`; bench xoá `job_schedules` nên cron không chen vào), Go 1.26 (container), Xeon E5-2696 v4 2,2 GHz 16 vCPU, Postgres 16.15 trong container dùng chung (`fsync` on, `synchronous_commit` on, `shared_buffers` 128MB), pool 10. **Load 1 phút khoảng 50 lúc đầu và cuối lượt 1000, trung bình 5 phút lên tới 76** (trên 16 lõi).

`-benchtime=1000x -count=5`, trung vị (khoảng min–max của thông lượng). `claim` là thời gian câu `ClaimDueJob`/`ClaimDueDelivery` trả được một hàng. SQL/mục không tính BEGIN/COMMIT.

| Kịch bản | mục/s | claim p50 / p95 ms | SQL/mục |
|---|---|---|---|
| job, 1 worker, handler 0 | 170 (145–185) | 0,62 / 3,2 | 3,0 |
| job, 4 worker (mặc định), handler 0 | 422 (389–520) | 0,97 / 4,2 | 3,0 |
| job, 8 worker, handler 0 | 530 (464–615) | 1,31 / 6,0 | 3,0 |
| job, 4 worker, handler 10 ms | 193 (176–201) | 0,84 / 4,5 | 3,0 |
| event, handler 0 | 148 (138–170) | 0,86 / 3,8 | 3,0 |
| event, handler 10 ms | 54 (49–54) | 0,92 / 4,6 | 3,0 |
| event, batch 100, handler 10 ms/lô | 2534 (1983–2920) | 1,13 / 4,1 | 0,07 |

`-benchtime=10000x`, một lượt (load 1 phút 36–50): job 1/4/8 worker = 164 / 474 / 724 job/s; event handler 0 = 178 event/s; claim p95 2,8–4,5 ms. Backlog lớn hơn 10 lần không làm claim chậm đi.

| Kịch bản | Kết quả (trung vị 5 lượt) |
|---|---|
| `EventsBehindStalled`: một subscriber khác ngủ 1 s đến hạn trước | event lành đầu tiên chờ 1069 ms (1041–1111) |
| `IdleLatency/jobs`: commit -> handler bắt đầu, hàng đợi rỗng | p50 5,0 ms, p95 12,8 ms |
| `IdleLatency/events` | p50 4,4 ms, p95 9,7 ms |

Đọc số:
- Chỉ có một dispatcher event, nên trần là 1 / (chi phí ghi sổ + thời gian handler): handler 10 ms cho khoảng 54 event/s (~19 ms mỗi event), và một handler treo chặn mọi subscription. COR-11 với `events.concurrency` >= 2 phải đưa `first-fast-ms` từ ~1000 xuống cỡ độ trễ rảnh, và với mặc định 1 phải giữ thông lượng, 3 SQL/event.
- COR-10 không được thêm câu SQL nào trên đường thành công (đang là 3/mục). Kịch bản treo dùng handler tôn trọng `ctx`, nên khi có timeout ngắn hơn 1 s thì `first-fast-ms` giảm theo; handler bỏ qua `ctx` thì không bench nào ở đây bao phủ.
- Bench chưa đo phân bố thời gian handler thực tế; để chọn timeout mặc định (Phần C6) phải lấy `webkit_job_duration_seconds` ở môi trường chạy thật. Subscriber event hiện chưa có metric thời gian.

## PRF-09: đường ghi có audit (2026-12-24) - ns/op và ghi/s NHIỄU, CHỈ THAM KHẢO
`go/testkit/bench_write_test.go` (`BenchmarkPRF09_AuditedWrite`): một `POST /api/v1/groups` (phiên cookie, CSRF, `Idempotency-Key`, người ghi là super admin) qua toàn bộ chuỗi middleware của server thật, gọi handler trong cùng tiến trình (không tính HTTP client và socket), `audit.tamper_evidence` tắt và bật, 1/4/10 goroutine ghi, pool 10, không Redis. Mỗi chế độ tự tạo DB `webkit_perf_write_<ngẫu nhiên>` trên Postgres của `WEBKIT_TEST_DB` (cần quyền `CREATEDB`, host local) và xoá sau khi đo; không có biến này thì bỏ qua.

```
export WEBKIT_TEST_DB='postgres://webkit:webkit@localhost:5432/postgres?sslmode=disable'
BENCH_SET=write tools/perf/benchcmp.sh run /tmp/write.txt                              # 10 lượt, -cpu=2, -benchtime=200x
BENCH_SET=write tools/perf/benchcmp.sh check tools/perf/bench/baseline-write.txt /tmp/write.txt
go test -p 1 -run '^$' -bench PRF09 -benchmem -benchtime=1000x -count=5 ./go/testkit   # thông lượng, mọi lõi
```

**Số xác định (được gate)** - baseline `tools/perf/bench/baseline-write.txt`, lượt thứ hai cho cùng trung vị (lệch tối đa 1 alloc):

| Chế độ | SQL/request | allocs/op | B/op |
|---|---|---|---|
| chain tắt | 8 | ~755 | ~54,0 KB |
| chain bật | 8 | ~774 | ~55,7 KB |

SQL/request không tính BEGIN/COMMIT và câu của worker nền; đếm trên 5 lượt ghi sau khi làm nóng. allocs/op tính cả việc nền của server trong lúc đo, nên gate là **10%** (không phải 1% như gate microbench); B/op và sql/op cũng 10%. Job `write-path` của `perf-bench.yml` chạy hằng đêm và chạy tay, **chưa có lượt nào trên runner GitHub**. Đổi Go hoặc dependency trên đường ghi mà gate đỏ thì xem diff rồi ghi lại baseline.

**Thông lượng (tham khảo)**: ghi/s, trung vị 5 lượt `-benchtime=1000x` (khoảng min–max), 16 vCPU Xeon E5-2696 v4, Go 1.26, Postgres 16 trong container dùng chung, **load 1 phút 69–79**:

| goroutine ghi | chain tắt | chain bật |
|---|---|---|
| 1 | 65 (53–67) | 65 (53–72) |
| 4 | 161 (130–184) | 141 (106–178) |
| 10 | 313 (250–389) | 137 (122–159) |

Đọc số: khi tắt chain thông lượng tăng theo số goroutine; khi bật, từ 4 lên 10 goroutine không tăng nữa vì mọi lần ghi xếp hàng trên khoá dòng đầu chuỗi (PERF-07). Số tuyệt đối thấp hơn trần 200–245 ghi/s ở mục "Hash chain" nhưng hai phép đo khác tải máy và cách đo, nên **không kết luận hồi quy và không cập nhật sizing từ đây**; cần đo lại trên máy rảnh. ns/op có CV tới 22%, không đặt ngưỡng.
## plan_cache_mode và xác thực máy (2026-12-24)

Nguồn: profile DB của plugin CronHub (1000 runner, ~142 request máy/s): 74 % thời gian câu lệnh là *planning*, vì mọi pool
gửi `plan_cache_mode=force_custom_plan` nên mọi câu (cả 12 câu plpgsql trong `core_api.machine_require`) được plan lại
mỗi lần chạy. Đo lại trên máy dev, Postgres 16 (`webkit-db-1`, dùng chung với test khác nên có nhiễu), seed `tools/perf/seed.sql`
(50k users / 200k audit / 50k jobs / 50k resources). Số là điểm tham chiếu cùng máy.

Thay đổi:
- `platform/db`: không gửi `plan_cache_mode` nữa (mặc định server `auto`); `jit=off` giữ nguyên; tham số `plan_cache_mode` trong
  `db.url` vẫn áp cho mọi pool (pool plugin lấy DSN từ đó). `checkSessionParams` thôi đòi `force_custom_plan`.
- `db.CustomPlans(q)`: với exec mode mặc định `cache_statement`, chạy câu lệnh bằng `cache_describe` (statement không tên, Postgres
  plan theo giá trị mỗi lần, không thêm round trip); mode khác đã không tên nên giữ nguyên. Dùng cho truy vấn catch-all:
  `ListJobs`/`CountJobs`, `ClaimDueJob`, `ListNotifications`/`CountNotifications`, `ListImports`/`ListImportRows`/`ListExports`,
  `ListSavedFilters`, SCIM users/groups (list + count).
- Migration `202612290702`: `core.plugin_approved_list` viết lại bằng plpgsql chỉ gồm biểu thức đơn (thân SQL có `SET search_path`
  không inline được, bị plan lại mỗi lần gọi ở mọi mode; `core.plugin_caller()` gọi 5 lần). Test so khớp với thân cũ:
  `TestPluginApprovedListMatchesSQLBody`.
- Migration `202612290703`: `core.machine_tx_proofs` UNLOGGED (bằng chứng sống <= 15 s; crash/failover làm bảng rỗng, request
  đang chạy bị từ chối).

Danh sách không hồi quy (đi 60 trang x 200 dòng = 12k dòng sâu, 3 lượt, thời gian bind+execute phía DB từ
`log_min_duration_statement=0`, trung bình / max ms; "trước" = master với `force_custom_plan`, "sau" = nhánh này):

| Câu lệnh | Trước | Sau |
|---|---|---|
| `ListJobs` (catch-all + keyset, `CustomPlans`) | 2,30 / 14,2 | 1,73 / 6,2 |
| users keyset (builder động), 4 dạng | 3,3-3,6 / 6,8-8,5 | 3,4-4,7 / 7,8-11,5 |
| audit keyset (builder động), 3 dạng | 2,5-4,0 / 5,3-12,4 | 2,4-3,7 / 10,5-14,6 |
| resources (inventory, builder động), 3 dạng | 1,8-2,6 / 4,8-8,5 | 2,1-2,6 / 6,3-7,9 |
| groups | 2,31 / 4,8 | 2,10 / 3,5 |
| `TokenByHash` (mỗi request) | 0,95 / 9,6 | 0,27 / 10,3 |
| `UserHasGlobalPerm` (mỗi request) | 1,19 / 6,5 | 0,24 / 6,1 |
| `UserGroupsBatch` (list users) | 6,36 / 18,6 | 1,47 / 15,8 |

PREPARE + 7 lần EXECUTE rồi `EXPLAIN ANALYZE EXECUTE` ở trang sâu 40 000 dòng:
- `ListJobs` với `auto`: vẫn custom plan (0,2-0,8 ms) kể cả khi 5 lần đầu là trang 1, vì `LIMIT $6` là tham số: generic plan
  ước LIMIT = 10 % bảng (cost 607) so với custom 51-258. Ép generic (`force_generic_plan`) mới thấy lỗi G6: 32-62 ms,
  "Rows Removed by Filter: 40001". `CustomPlans` vì thế là phòng thủ chủ động, không phụ thuộc ước lượng cost.
- Builder động (users, audit, groups, resources) chỉ sinh điều kiện có mặt và cận keyset dạng sargable, nên generic plan
  (audit, groups, resources lọc kind) vẫn có Index Cond theo cận: 0,75-1,9 ms thực thi so với custom 0,7-1,4 ms (plan + thực thi).
  Không có trường hợp O(offset).

Request máy (harness `pluginiso`, tuần tự, một `RequireInTx` mỗi transaction, 480 request sau khởi động, ms trung bình
toàn request HTTPS):

| Biến thể (`plan_cache_mode`, `plugin_approved_list`, bảng proof) | ms, 3 lượt |
|---|---|
| `force_custom_plan`, thân SQL, logged (= master) | 16,2-16,3 |
| `force_custom_plan`, plpgsql, unlogged | 11,5-13,9 |
| `auto`, thân SQL, logged | 9,9-12,6 |
| `auto`, plpgsql, logged | 7,6-9,4 |
| `auto`, plpgsql, unlogged (= nhánh này) | 7,7-8,4 |

- `auto` bớt khoảng 4-6 ms mỗi request, thân plpgsql thêm 2-4 ms; tổng gần một nửa. UNLOGGED không đo ra được ở mức độ trễ một
  request tuần tự (fsync của máy dev nhanh, xem pgbench bên dưới). `plugin_approved_list` riêng lẻ, 20 000 lần gọi với tham số
  thay đổi: thân SQL 44-70 µs/lần, plpgsql 14-23 µs/lần (cả `auto` lẫn `force_custom_plan`); profile CronHub đo 0,15 ms
  planning/lần dưới tải.
- Proof insert (pgbench, 3000 insert autocommit, `synchronous_commit=on`): logged 0,497 ms, 3000 lần WAL sync, 1,12 MB WAL
  (`EXPLAIN (WAL)`: 3 record / 319 B mỗi insert, chưa kể commit); unlogged 0,362 ms, không WAL sync, 102 KB WAL (chỉ commit record).

Không đổi: `machine_require` vẫn gọi hai lần mỗi request máy của CronHub. Lần thứ hai là cổng cuối theo hợp đồng
(`module.Machines`), không thừa: khoá `FOR SHARE` của lần đầu chặn revoke/disable/re-enroll đến commit, nhưng không bao
hạn dùng (credential, binding, proof) hết giữa transaction, và kiểm Go phía host (request còn sống, plugin và plugin phụ thuộc
còn active theo trạng thái trong bộ nhớ) chỉ chạy lại ở lần gọi sau. Proof vẫn ghi trên kết nối của host: role plugin không
có quyền ghi `core.machine_tx_proofs`, và mọi hàm gọi được trong transaction của plugin đều do code plugin điều khiển.

Rủi ro còn lại: hàm plpgsql `core_api.*` khác (`human_require`, đọc directory) nay có thể dùng generic plan sau 5 lần gọi
trong một phiên; chưa đo dưới tải (đã đo tuần tự ở mục B8 ngay dưới). Builder động có thể chậm hơn ~0,5-1 ms mỗi trang ở vài
dạng (đo trên DB dùng chung, nhiễu).

### Hàm plpgsql `core_api` dưới `plan_cache_mode=auto` (B8, 2026-12-24)

Đo phần "rủi ro còn lại" ở trên. DB `webkit_perf_s8` trên `webkit-db-1` (Postgres 16.15, dùng chung, có nhiễu), seed
`tools/perf/seed.sql` cộng: plugin thử `b8p` (human_tx, machine_tx, core_read cho directory và stats), 1000 runner (service
account, binding `b8p:runner` theo scope, credential), role đọc gắn cho 100 nhóm và 2000 user, 200 user ở thêm 40 nhóm,
một session cho mỗi user active (28,6k), 30k sự kiện đăng nhập (audit 230k). Mỗi phiên psql gọi mỗi hàm 30-36 lần với tham
số thay đổi (user/runner khác nhau, có và không có cursor, khoảng ngày 1-365); hai phiên `auto`, hai phiên đặt
`SET plan_cache_mode = force_custom_plan` ở mức phiên. Thời gian là `\timing` phía client của cả câu `SELECT`, trung vị các
lần gọi thứ 6 trở đi, ms. Plan từng câu bên trong lấy bằng `LOAD 'auto_explain'` (`log_nested_statements=on`,
`log_analyze=on`, `log_level=notice`): generic plan nhận ra qua tham số `$n` trong điều kiện.

| Hàm | `auto` | `force_custom_plan` | Plan sau lần gọi thứ 5 (`auto`) |
|---|---|---|---|
| `human_require` | 1,41 / 1,46 | 3,12 / 3,19 | generic cho 10/11 câu; tra theo khoá (`group_members_user_idx`, `sessions_user`, `users_pkey`, `role_bindings_subject_idx`) hoặc bảng rất nhỏ |
| `machine_require` | 0,90 / 0,95 | 2,46 / 2,50 | generic; `machine_sa`, `role_bindings_scope_idx`, `users_pkey` |
| `users_page` | 0,84 / 1,02 | 1,36 / 2,01 | vẫn custom |
| `groups_page` | 0,61 / 0,57 | 2,38 / 2,36 | generic, Index Only Scan `groups_name_fold_idx` có cận keyset |
| `group_members_page` | 0,64 / 0,63 | 1,12 / 1,20 | generic, `group_members_pkey` (group_id, user_id > cursor) |
| `user_groups_page` | 0,47 / 0,42 | 1,03 / 0,96 | generic, `group_members_user_idx` |
| `group_has_member` | 0,33 / 0,32 | 0,85 / 0,84 | generic, `group_members_user_idx` |
| `users_search` | 0,78 / 0,83 | 0,75 / 0,85 | hàm đã đặt `force_generic_plan` (202612290500), không đổi |
| `stats_audit_range` | 127 / 125 | 110 / 106 | generic: cùng Parallel Index Only Scan theo `occurred_at`, mất pruning partition lúc plan |
| `stats_logins_range` | 84 / 66 | 36 / 38 | **generic chậm**: Index Only Scan theo `occurred_at` rồi lọc action, "Rows Removed by Filter: 200000" cho 30k dòng; custom dùng `(action, occurred_at)` |

- Các hàm tra theo khoá nhanh hơn 1,7-4 lần dưới `auto` (bỏ planning mỗi lần gọi); không generic plan nào quét theo kích
  thước bảng (Rows Removed by Filter tối đa 35, ở `group_has_member` là số membership khác của user). Không cần sửa.
- `stats_logins_range` theo khoảng ngày (trung vị, lần gọi 6+): `auto` 34-61 ms ở 1-3 ngày và 59-141 ms từ 5 ngày; custom
  31-51 ms ở mọi khoảng. Chi phí generic plan tăng theo toàn bộ audit trong khoảng chứ không theo số lần đăng nhập.
- Sửa: migration `202612290800` đặt `plan_cache_mode = force_custom_plan` trên `stats_logins_range` và `stats_audit_range`
  (`ALTER FUNCTION ... SET`, thiết lập của hàm thắng thiết lập của phiên). Planning dưới 2 % thời gian một lần gọi. Sau sửa,
  `auto_explain` thấy custom plan ở mọi lần gọi; `stats_logins_range` 36 / 51 ms (33-52 ms ở mọi khoảng), `stats_audit_range`
  102 / 111 ms. Test: `TestB8_StatsRangeFunctionsPlanPerCall`.
- Chưa đo: `groups_search` (mọi truy vấn qua `EXECUTE`, plan lại mỗi lần gọi ở mọi mode), các hàm ghi theo khoá
  (`audit_append`, `enqueue_job`, `notify_send`, `publish_event`), và tải đồng thời.

### Sau COR-11 (2026-12-24, cùng điều kiện nhiễu)

`EventsBehindStalled`, `-benchtime=50x -count=3`: `dispatchers=1` cho `first-fast-ms` 1050-1095; `dispatchers=2/unordered` (`events.concurrency=2`, subscriber nhanh khai `Unordered`) cho 71-140. Với mặc định 1, một handler treo vẫn chặn mọi subscription như trước.


## Xác thực máy: khoá, WAL và commit (2026-12-24, S9)

Nguồn: load test CronHub (1000 runner, poll 5 s, ~280 request máy/s): Postgres 2,2-2,5 core, ~8 ms CPU DB và 7,4 commit mỗi
request; `core_api.machine_require` 33-35 % thời gian câu lệnh (~460 B WAL, 8 bản ghi WAL mỗi lần gọi), tra scope
`core_api.groups_public ... UNION ALL` 17-18 % (~2 lần/request), audit append ~11 %, ~60 % CPU nằm ngoài thời gian câu lệnh.

Đo trên `webkit_perf_s9` (`webkit-db-1`, Postgres 16, dùng chung với các lane khác nên độ trễ và thông lượng nhiễu nhiều;
WAL và số commit thì ổn định). Harness: `go/internal/platform/pluginiso/machine_perf_test.go`
(`WEBKIT_MACHINE_PERF=1`, `WEBKIT_TEST_DB` trỏ DB perf). Tuần tự: 480 request HTTPS, mỗi request một `RequireInTx` (có
và không có một dòng audit plugin), có nối `SetAuditDrain` như webkit. Đồng thời: 4 worker, 200 runner dùng chung owner,
role và plugin, chỉ phần DB của `RequireInTx` (INSERT proof trên pool host + `machine_require` trong transaction plugin).
WAL tính bằng `pg_waldump` lọc theo xid của các transaction máy (không lẫn DB khác); commit là chênh lệch
`pg_stat_database.xact_commit` của DB perf. "Trước" = master `b7b7318`, "sau" = nhánh này; mỗi bên 2-3 lượt.

| Chỉ số | Trước | Sau |
|---|---|---|
| WAL mỗi transaction máy (chỉ `RequireInTx`) | 466 B, 9 bản ghi (8 `Heap/LOCK` 432 B + commit) | 88 B, 2 bản ghi (1 `Heap/LOCK` + commit) |
| WAL mỗi transaction máy có 1 dòng audit | 938-945 B, 13 bản ghi | 565-600 B, 6 bản ghi |
| Đồng thời 4 worker: `MultiXact/CREATE_ID` mỗi lần gọi | 0,77 | 0,03 |
| Đồng thời 4 worker: WAL mỗi lần gọi | 510-512 B | 89-90 B |
| Đồng thời 4 worker: lần gọi/s (nhiễu) | 418-717 | 472-1014 |
| Commit mỗi request tuần tự, không audit | 3,86-3,99 | 2,98-3,08 |
| Commit mỗi request tuần tự, 1 dòng audit | 4,07 | 3,99-4,15 |
| ms mỗi request HTTPS tuần tự, không audit / có audit (nhiễu, mỗi request bắt tay TLS mới) | 20,5-25,0 / 29,8-41,7 | 18,3-21,7 / 28,1-35,6 |
| Lần gọi `ScopeProvider.Get` mỗi `Check` có token scope (scope có 1 cha) | 4 | 2 |

### 1. WAL của `machine_require`: khoá dòng

`pg_waldump` xác nhận toàn bộ WAL của hàm là 8 bản ghi `Heap/LOCK` (54 B mỗi bản): `FOR SHARE` trên plugin, grant,
credential, service account, owner, binding, role permission và permission. DELETE proof không ghi WAL (bảng UNLOGGED từ
#159); không có ghi last-seen/usage nào trong đường máy của host (`runners.last_seen_at` là ghi của CronHub). Năm trong tám
dòng (plugin, grant, owner, role permission, permission) là dòng chung của mọi runner trong plugin, nên dưới tải mỗi khoá
gặp khoá của transaction khác và tạo multixact mới (0,77 lần mỗi lần gọi ở 4 worker; 1000 runner thì nhiều hơn).

Đã làm (migration `202612290930`): nhánh `require` chỉ khoá dòng credential `FOR SHARE`, đặt khoá này **trước** mọi đọc
khác, rồi đọc plugin, grant, service account, owner, binding, quyền ở các câu lệnh sau (READ COMMITTED: mỗi câu thấy mọi
transaction đã commit trước khi nó chạy). Mọi thay đổi làm credential bị từ chối đều phải khoá dòng credential đó:
- disable plugin, bỏ duyệt `machine_tx`, bỏ hay xoá grant `machine_tx`, disable service account hay đổi owner, owner không
  còn active: trigger `core.machine_retire` có sẵn đã UPDATE (thu hồi) credential;
- xoá plugin, service account: `ON DELETE CASCADE` xoá credential (owner không xoá được khi còn sở hữu service account);
- trạng thái plugin rời `active` (tripped, failed, pending_approval), đổi `role_name`/`plugin_id` của grant, sửa hay xoá
  binding của service account, sửa hay xoá role permission hoặc permission `<plugin>:runner`: trigger mới
  `fence_machine_*` (`core.machine_fence`) khoá `FOR NO KEY UPDATE` các credential còn sống của plugin hay service account
  đó, không thu hồi;
- TRUNCATE các bảng này chờ khoá ACCESS SHARE mà transaction máy giữ do đã đọc bảng.

Nên bảo đảm cũ giữ nguyên: một thay đổi như vậy hoặc đã commit trước câu đọc (và bị thấy), hoặc chờ transaction máy kết
thúc. Nếu thay đổi đang mở khi `machine_require` chạy thì hàm chờ trên dòng credential rồi đọc lại và từ chối. Nhánh
`enroll`/`revoke` giữ nguyên khoá (hiếm). Test: `TestMachineChangeWaitsForOpenMachineTransaction` (21 điều kiện, thay đổi
phải đứng chờ trên khoá trong khi transaction máy mở, request đó vẫn 200, request sau bị từ chối) và
`TestMachineRequireWaitsForUncommittedChange` (20 điều kiện, `machine_require` phải chờ thay đổi chưa commit rồi trả 403,
và hồi phục khi điều kiện được trả lại). Đã thử bỏ từng nhóm trigger fence (plugin, binding, role permission, permission, grant): đúng các điều kiện dựa vào chúng hỏng ở cả hai test (10 điều kiện fence, kể cả đổi scope hay role của binding, chuyển `:runner` sang role khác, đổi `module` của permission, đổi `role_name` của grant).

Đã cân nhắc và bỏ:
- `FOR KEY SHARE`: revoke, disable, đổi binding là UPDATE không đổi khoá (`FOR NO KEY UPDATE`), không xung đột với `KEY
  SHARE`, nên mất bảo đảm; WAL vẫn y như cũ (mỗi khoá vẫn một bản ghi).
- Advisory lock thay khoá dòng (không WAL): role plugin gọi được `pg_advisory_lock_shared` với bất kỳ khoá nào, nên một
  plugin có thể giữ khoá vô hạn để chặn thu hồi; thêm vào đó một thao tác hàng loạt cần một advisory lock mỗi dòng.

### 2. Commit mỗi request máy

Bản đồ một request runner của CronHub (đọc code host và `plugins/cronhub/backend/control_machine.go`):

| # | Câu lệnh | Pool, kiểu | Ghi chú |
|---|---|---|---|
| 1 | `machineAuthSQL` (xác thực credential) | host, autocommit chỉ đọc | bắt buộc mỗi request |
| 2 | `ScopeProvider.Get` của CronHub (tra scope) | plugin, autocommit chỉ đọc | trước: 2 lần (token scope rồi binding), nay 1 |
| 3 | `SubjectHasPermInScopes` | core, autocommit chỉ đọc | guard của route |
| 4 | transaction plugin: `txid_current`, `machine_require`, ghi domain, `audit_append` | plugin, 1 commit | |
| 5 | INSERT proof | host, autocommit | ghi bảng UNLOGGED: có commit record, không chờ flush WAL |
| 6 | drain audit sau commit (`DrainPlugin`) | core, 1+ transaction | trước: sau **mọi** transaction `Deps.Tx`; nay chỉ khi transaction đã xếp dòng audit |

Ước tính cho CronHub: bớt 1 commit (tra scope) mỗi request, và thêm 1 commit cho mỗi request không ghi audit (heartbeat,
claim rỗng: CronHub chỉ audit khi có `evidence`). Không đo trực tiếp CronHub ở đây; harness đo được phần 6: 3,9-4,0 -> 3,0
commit mỗi request không audit.

Không gộp được:
- INSERT proof vào transaction plugin: proof phải do host ghi; role plugin không có quyền ghi `core.machine_tx_proofs`, và
  một hàm SECURITY DEFINER cho plugin tự ghi chính là cho plugin tự đúc proof.
- Proof ký HMAC thay bảng: cần khoá mà database kiểm được nhưng plugin không đọc được, và tính dùng-một-lần vẫn cần trạng
  thái; không làm.
- `machineAuthSQL` với INSERT proof: proof cần txid của transaction plugin, chỉ có sau khi transaction mở.

Xem lại ở S11 (mục "Gộp transaction của request máy" bên dưới): proof không cần txid nếu là vé dùng-một-lần do câu xác thực
của host ghi và chỉ được gửi trên transaction host mở; INSERT proof riêng không còn trên đường request.

### 3. Tra scope `groups_public ... UNION ALL`

Câu này nằm trong `ScopeProvider.Get` của CronHub (`plugins/cronhub/backend/scope.go`), không ở core. Host gọi nó qua
`rbac.resolveScopeAncestors` hai lần trong cùng một `Check` khi token có scope (mọi request máy: `MachineRoute` giới hạn
token vào scope của credential): một lần cho token, một lần cho binding. Đã làm: kết quả ancestors memo trong
`module.RequestMemo` của request (khoá gồm chủ thể, token và scope; xoá khi rbac ghi; lỗi của provider không memo). Quyền
đọc của plugin không đổi (cùng câu, cùng role). Test `TestScopeAncestorsResolvedOncePerRequest` (đỏ trước sửa: 4 lần gọi,
xanh sau: 2; request kế tiếp gọi lại). Phía CronHub còn có thể bỏ nhánh `NOT EXISTS` lặp lại `groups_public` (mỗi nhánh tính
lại `plugin_may_read`); việc đó thuộc repo plugin.

### 4. Audit append

Audit của plugin đã đi qua hàng đợi từ P7: `core_api.audit_append` chỉ INSERT vào `core.audit_plugin_pending`, core nối
chuỗi theo lô trên pool của nó (MAC kiểm từng dòng, khoá đầu chuỗi chỉ core giữ). Dòng audit domain mỗi request là yêu cầu
hợp đồng `machine_tx`, nên không bỏ. Đã làm thêm:
- Migration `202612290931`: `audit_append` thôi `pg_notify`. Transaction đã NOTIFY lấy một khoá toàn cluster lúc commit
  và giữ qua commit record và flush WAL. pgbench 16 client, `INSERT + COMMIT`: 11 050 / 10 793 tps, trễ 1,45 ms; thêm
  `pg_notify` trong transaction: 2 174 / 2 099 tps, trễ 7,4-7,6 ms. Dòng xếp qua `Deps.Tx` vẫn được nối ngay sau commit
  (read-your-writes), dòng khác trong vòng một giây (vòng drain); MAC, hash chain, cách ly khoá giữ nguyên.
- `DrainingTx` chỉ drain khi transaction đã xếp dòng qua `Deps.Audit` (`auditport.NoteQueued`); test
  `TestDrainingTxDrainsOnlyAfterQueuedEntries`. Dòng được đánh dấu ngay chỗ xếp hàng (`audit.Service.appendPlugin`, nên
  gồm cả dòng batch ghi cuối lô) và theo connection của transaction, nên savepoint của transaction host cũng tính. Dòng
  xếp trên transaction riêng của plugin do vòng drain nối trong vòng một giây.
- Không đổi: chặn tràn hàng đợi đếm tối đa `audit_max_pending` dòng của plugin mỗi lần append (`EXPLAIN ANALYZE`: 1,07 ms
  ở 1 053 dòng chờ, ~1 µs mỗi dòng). Khi drain theo kịp, hàng đợi ngắn; một bộ đếm chính xác O(1) cần một dòng nóng (khoá
  tranh chấp), một phép đếm ước lượng thì nới giới hạn. Ghi lại để đo dưới tải thật.

## Gộp transaction của request máy (2026-12-25, S11)

Mục tiêu (owner duyệt): một request máy (runner của plugin isolated gọi `MachineRoute`, ví dụ poll hay claim của CronHub)
tốn tối đa 2 commit và ít round trip nhất. Load test downstream: CPU DB chủ yếu là chi phí mỗi câu lệnh và mỗi commit,
không phải thời gian chạy câu lệnh.

### Bản đồ trước (đo)

Harness `TestMachineRequestBudget` (`go/internal/platform/pluginiso/machine_budget_test.go`): middleware xác thực, guard
của router (`rbac.Service.Check` với scope provider đọc pool plugin một lần, như CronHub), handler `Deps.Tx.WithTx` có
`RequireInTx`, drain audit. Một `pgx.QueryTracer` trên mỗi pool đếm câu lệnh, câu autocommit, BEGIN/COMMIT; transaction =
câu autocommit + COMMIT (khớp `pg_stat_database.xact_commit`). Mỗi request (master `caa81e7`, 10 request tuần tự):

| # | Bước | Pool | Câu lệnh | Transaction | Round trip |
|---|---|---|---|---|---|
| 1 | `machineAuthSQL` (middleware) | host | 1 | 1 (chỉ đọc) | 1 |
| 2 | guard: `ScopeProvider.Get` (tổ tiên scope) | plugin | 1 | 1 (chỉ đọc) | 1 |
| 3 | guard: `SubjectHasPermInScopes` | host | 1 | 1 (chỉ đọc) | 1 |
| 4 | `BEGIN`, `txid_current()` + isolation | plugin | 1 | | 2 |
| 5 | INSERT proof | host | 1 | 1 (UNLOGGED, commit không chờ flush) | 1 |
| 6 | `machine_require`, `COMMIT` | plugin | 1 | 1 | 2 |
| | **Tổng** | | **6** | **5** | **8** |
| 7 | có 1 dòng audit: `audit_append` trong transaction plugin | plugin | +1 | | +1 |
| 8 | có 1 dòng audit: drain ngay sau commit, trên đường request | core | +8 | +1 | +10 |
| | **Tổng có audit** | | **15** | **6** | **19** |

Load test CronHub đo 7,4 commit mỗi request; phần còn lại là đọc của chính CronHub và drain cũ (trước S9).

### Thiết kế đã chọn

1. **Vé request ghi cùng câu xác thực** (migration `202612291000`). `machineTicketSQL` là `machineAuthSQL` trong một CTE,
   cộng INSERT một dòng `core.machine_tx_proofs` không có `transaction_id` (vé), id ngẫu nhiên, cùng credential, generation,
   scope, hạn 15 s. Không có dòng credential thì không có vé. `RequireInTx` gửi id vé cho `core_api.machine_require` trên
   transaction plugin, một câu, không có câu nào trên pool host, không cần đọc `txid_current()`. Hàm xoá vé (`transaction_id
   IS NULL AND action = 'require'`) rồi kiểm như cũ. Proof gắn transaction id vẫn được nhận (đường dự phòng, binary cũ).
2. **Chỉ gửi vé trên transaction host mở** (`go/internal/platform/hosttx`). `plugins.Manager.DrainingTx`, tức `Deps.Tx` của
   plugin isolated, đăng ký transaction nó đưa cho code plugin và chạy các hàm `hosttx.OnAbort` khi transaction không commit
   (lỗi, commit hỏng, panic). `RequireInTx` chỉ dùng vé khi `tx` đúng là giá trị đó, vé chưa dùng (cờ atomic) và chưa quá
   10 s. Mọi trường hợp khác (plugin bọc `pgx.Tx`, transaction riêng trên pool plugin, savepoint lồng, vé cũ) đi đường cũ:
   đọc transaction id, ghi proof gắn transaction id, và xoá vé chưa dùng trong cùng câu INSERT đó.
3. **Guard của route máy không tra lại binding trên scope của credential.** `MachineRoute` ghi `TokenInfo.MachineScope`;
   `rbac.Service.Check` trả cho phép ngay khi quyền thuộc token, scope bằng đúng scope đó và actor là chủ token. Câu xác
   thực của chính request vừa khớp đúng binding `(module, kind, id)` có quyền `<plugin>:runner`, hẹp hơn tra cứu theo tổ
   tiên mà guard làm (bảng Go/SQL trong `docs/architecture/human-transaction-authorization.md`). Scope khác vẫn tra như cũ.
   Hệ quả: trên scope đó, request máy chỉ được kiểm binding một lần, ở câu xác thực. Thu hồi commit sau câu xác thực mà
   trước guard thì guard không thấy; route máy không gọi `RequireInTx` (chỉ đọc) trả lời theo kết quả xác thực đó.
   `machine_require` trong transaction plugin vẫn là cổng cuối cho mọi thao tác ghi.
4. **Drain audit của request máy chạy trên vòng drain, có backpressure.** `DrainingTx` của request máy
   (`actorctx.MachineRequest`) đánh thức vòng drain (`Manager.RunAuditLoop`, kênh đệm 1) thay vì drain ngay trên đường
   request; request khác giữ read-your-writes. Khi không có vòng drain (harness không chạy `Run`) vẫn drain ngay như cũ.
   Vòng drain đo hàng đợi sau lượt còn để ước lượng dương (`audit.Service.PluginPending`, một `count(*)` trên core) và chạy tiếp ngay khi
   còn dòng chờ (một lượt `DrainPlugin` chỉ nối tối đa 200 dòng mỗi plugin). Khi ước lượng vượt `machineDrainLag` (200
   dòng; ước lượng cộng số dòng audit mỗi transaction đã xếp, cùng đơn vị với số dòng một lượt drain trừ đi), request
   máy chờ một lượt drain thay vì đánh thức (`drainBehind`). Request chờ lượt drain đang chạy trên pod (của vòng drain
   hoặc của request khác) hoặc tự chạy một lượt, không xếp hàng trên khoá đầu chuỗi, mỗi cái một lô riêng (bản đầu không
   có bước này: hàng đợi tăng đều ~100 dòng/giây ở tải bão hoà, rồi p99 3 s khi mọi request cùng drain). Lượt drain không
   nối được dòng nào trong khi ước lượng vẫn vượt ngưỡng (dòng cũ nhất đang bị drain của pod khác giữ, `SKIP LOCKED` trả
   về ngay) thì request nghỉ 50 ms rồi thử lại, tổng thời gian chờ tối đa 1 s mỗi request. Chờ trên channel trong
   process, không chờ khoá DB, nên không tạo vòng chờ với vòng drain.

Thêm: vé không được transaction nào lấy thì bị xoá khi request kết thúc (middleware), vé của transaction không commit bị
xoá ngay sau rollback (`OnAbort`). Cả hai chỉ chạy ở đường lỗi.

### Vì sao mỗi bảo đảm giữ nguyên

- **Thu hồi, disable, hết hạn có hiệu lực, kể cả chờ thay đổi chưa commit:** thân `machine_require` cho nhánh `require`
  giữ nguyên từ `202612290930` (khoá dòng credential trước, đọc mọi dòng khác sau, kiểm hạn credential, binding và vé).
  Thay đổi commit trước câu đọc thì bị thấy; thay đổi đang mở thì hàm chờ trên dòng credential. Vé chỉ thay cách tìm
  proof, không thay điều kiện. `READ COMMITTED` nay được kiểm trong hàm cho mọi proof (SQLSTATE 25004, map về
  `ErrMachineTxIsolation`), vì vé được ghi trước khi transaction plugin tồn tại. Test: `TestMachineRequireWaitsForUncommittedChange`
  (20 điều kiện), `TestMachineChangeWaitsForOpenMachineTransaction` (21), `TestMachineRequireRevalidatesBindingInTransaction`,
  `TestMachineAuthorizationConditionsAreRevalidatedPerRequest`, `TestMachineTicketDroppedWhenTransactionDoesNotCommit`
  (repeatable read bị từ chối). Cả bốn test cũ nay chạy qua đường vé (harness dùng `Deps.Tx` đã `Seal`).
- **Proof dùng một lần, gắn với transaction plugin:** vé bị xoá bởi `machine_require` trong transaction tiêu thụ nó; commit
  thì vé mất, không commit thì host xoá ngay sau rollback. Hai transaction cùng xoá một vé thì một bên chờ khoá dòng và
  không thấy gì. Kết quả kiểm (và khoá credential) chỉ thuộc transaction đã tiêu thụ vé. Khác biệt duy nhất so với proof
  gắn transaction id: trước khi được tiêu thụ, vé dùng được trong bất kỳ transaction nào của role plugin đó nếu biết id.
  Id chỉ rời host dưới dạng tham số bind của một câu trên transaction host mở: role plugin không đọc được bảng (không có
  USAGE trên schema `core`), `pg_stat_activity` chỉ hiện `$1`, và code Go của plugin không thấy câu đó nếu không đọc bộ
  nhớ (unsafe/reflect, pluginlint cấm). Code plugin là code tin cậy trong cùng process (mô hình đe doạ của
  `human-transaction-authorization.md`); ranh giới là role DB, và vé không nới ranh giới đó. Test:
  `TestMachineTicketPluginRoleCannotMintReadOrReuse`, `TestMachineTicketNeverSentOnPluginTransaction`,
  `TestMachineTicketReleasedWhenUnused`, `TestMachineTicketDroppedWhenTransactionDoesNotCommit`,
  `TestDrainingTxRunsAbortHooksUnlessCommitted`.
- **Plugin không đúc, giả hay dùng lại được proof; không có SECURITY DEFINER mới:** không thêm hàm nào; `machine_require`
  giữ chữ ký và quyền. Bảng chỉ role app ghi; `CHECK machine_tx_proofs_ticket` chỉ cho vé `require` không có human proof,
  nên vé không mở được nhánh enroll/revoke.
- **Cách ly plugin, `human_require`:** role, pool và kiểm phiên của pool plugin không đổi; host không đổi role trên kết nối
  plugin. Đường human không đổi (`TrackQueued` và drain ngay sau commit giữ nguyên cho request không phải máy).
- **Hash chain, MAC, khoá:** dòng audit domain vẫn ghi trong transaction plugin qua `audit_append`, core vẫn nối chuỗi theo
  lô (MAC từng dòng, khoá đầu chuỗi chỉ core giữ). Chỉ thời điểm nối của request máy đổi: vòng drain được đánh thức lúc
  commit, nối dòng của nhiều request trong một transaction core.

### Đã cân nhắc và bỏ

- **Host mở transaction plugin và ghi proof trong đó trước khi đưa cho plugin:** kết nối pool plugin đăng nhập thẳng bằng
  role plugin (`CheckSession`: `session_user` là role plugin, không membership, không USAGE trên `core`). Không có cách nâng
  quyền trên kết nối đó: `SET ROLE` cần membership, `SET SESSION AUTHORIZATION` cần superuser. Làm ngược lại (chạy code
  plugin trên kết nối host sau `SET LOCAL ROLE`) thì plugin `RESET ROLE` về role app. Hàm SECURITY DEFINER để plugin tự ghi
  proof là cho plugin tự đúc proof. Vé đạt cùng mục đích: phần ghi đặc quyền nằm ở câu xác thực của host.
- **Mở transaction plugin trước câu xác thực để có transaction id:** phải chiếm một kết nối pool plugin (mặc định 2) từ
  middleware đến hết handler; handler đọc pool trước `WithTx` thì hai request đồng thời chờ nhau tới timeout; request chưa
  xác thực chiếm kết nối plugin; middleware chưa biết plugin nào trước khi xác thực.
- **Proof ký HMAC:** vẫn cần trạng thái dùng-một-lần (ghi trong transaction plugin) và một khoá DB kiểm được mà plugin
  không đọc được; số transaction như vé, phức tạp hơn.
- **Gộp `machineAuthSQL` với INSERT proof gắn transaction id:** transaction id chỉ có sau khi transaction plugin mở; vé bỏ
  nhu cầu này thay vì gộp.
- **Dựa vào `xmax` của dòng vé sau một DELETE bị rollback để đánh dấu đã dùng:** VACUUM có thể xoá `xmax` của transaction
  đã abort (đóng băng tuple), nên đánh dấu biến mất theo chi tiết lưu trữ.
- **Xác thực lại bằng hash token trong transaction plugin (không bảng):** hash token là bí mật dùng được 24 giờ, không
  dùng-một-lần; plugin bọc `tx` sẽ đọc được.
- **Cache kết quả xác thực trong bộ nhớ:** request đến sau khi thu hồi vẫn vào được handler trước cổng cuối.
- **Dưới 2 transaction:** câu xác thực phải xong trước khi code plugin chạy, và phải chạy bằng role mà plugin không mạo
  danh được; transaction plugin chỉ mở sau đó. Hai transaction là sàn khi giữ các bảo đảm trên.

### Kết quả trước/sau

Đếm (harness ở trên, mỗi request):

| | Trước | Sau |
|---|---|---|
| Transaction, không audit | 5 | 2 (host 1 autocommit, plugin 1) |
| Câu lệnh, không audit | 6 | 2 |
| Round trip, không audit | 8 | 4 (`machineTicketSQL`, `BEGIN`, `machine_require`, `COMMIT`) |
| Transaction trên đường request, 1 dòng audit | 6 | 2 (+ drain trên vòng drain, gộp nhiều request khi đồng thời; request chỉ chờ drain khi vòng drain chậm hơn 200 dòng) |
| Round trip trên đường request, 1 dòng audit | 19 | 5 |

`TestMachineRequestBudget` khẳng định các số "sau" (đỏ trên master: 5 transaction, 8 round trip).

Tải (`TestMachinePerfClients`, `WEBKIT_MACHINE_PERF=1`): HTTPS keep-alive, mỗi client một runner và credential riêng (cùng
owner, role, plugin), qua guard như trên, pool plugin 4 kết nối, 10 s mỗi biến thể; `xact_commit` theo `pg_stat_database`
của DB test (gồm cả vòng drain). DB `webkit_test_s11m` trên `webkit-db-1` (Postgres 16) **dùng chung với các lane khác,
nhiễu lớn**; các lượt "trước" chạy trên worktree master với migration `202612291000` đã hạ.

Hai vòng xen kẽ trước/sau (cùng giờ, load average 9 đến 32 trên 16 nhân), mỗi ô "vòng 1 / vòng 2":

| Client | Audit | | req/s | p50 ms | p95 ms | p99 ms | xact_commit/req |
|---|---|---|---|---|---|---|---|
| 16 | không | trước | 382 / 513 | 39,0 / 30,3 | 66,5 / 42,0 | 79,2 / 49,6 | 5,03 / 5,02 |
| 16 | không | sau | 984 / 912 | 15,4 / 16,8 | 25,0 / 26,8 | 31,9 / 35,8 | 2,01 / 2,01 |
| 64 | không | trước | 527 / 486 | 114 / 131 | 182 / 165 | 207 / 173 | 5,07 / 5,07 |
| 64 | không | sau | 900 / 827 | 68,8 / 74,1 | 102 / 109 | 116 / 129 | 2,02 / 2,02 |
| 16 | 1 dòng | trước | 172 / 163 | 86,0 / 97,0 | 166 / 144 | 231 / 176 | 6,07 / 6,07 |
| 16 | 1 dòng | sau | 411 / 393 | 28,5 / 29,6 | 54,4 / 66,8 | 281 / 299 | 2,06 / 2,06 |
| 64 | 1 dòng | trước | 132 / 147 | 471 / 429 | 577 / 520 | 623 / 586 | 6,32 / 6,28 |
| 64 | 1 dòng | sau | 432 / 408 | 114 / 121 | 400 / 415 | 452 / 521 | 2,07 / 2,07 |

Với audit, "sau" tính cả thời gian nối hết hàng đợi sau tải: 405 / 388 và 411 / 390 req/s (hàng đợi lúc dừng 37 đến 191
dòng). p99 ở 16 client có audit tăng (176 đến 231 ms lên 281 đến 299 ms): khi vòng drain chậm hơn request, một số request
chờ một lượt drain (`drainBehind`) thay vì để hàng đợi tăng. Các lượt "sau" chỉ chạy audit, 40 s: hàng đợi giữ ở 122 đến
143 dòng, 424 req/s. `xact_commit/req` "sau" lớn hơn 2 một chút vì gồm transaction của vòng drain.

Thông lượng ở đây bị giới hạn bởi pool plugin 4 kết nối và máy dùng chung; số đáng tin là số transaction và round trip.

### Rủi ro còn lại

- Vé là bearer cho role plugin trong tối đa 15 s nếu id lộ (xem trên); id không bao giờ ra khỏi host trừ dạng tham số bind
  (câu `machine_require` luôn dùng `QueryExecModeExec`, kể cả khi `db.query_exec_mode` là `simple_protocol`).
- Rollback một savepoint bao quanh `RequireInTx` nhả khoá credential trước commit, trên cả hai đường (vé và proof gắn
  transaction id), và trả lại vé đã tiêu thụ. Hợp đồng (`module.Machines`, docs/architecture/human-transaction-authorization.md)
  yêu cầu gọi `RequireInTx` trên chính transaction, không trong savepoint có thể rollback. Vé trả lại không ai dùng được
  (host đã đánh dấu đã dùng, id không ra khỏi host), hết hạn sau 15 s và job dọn xoá. Không xoá vé đó ngay sau commit:
  mọi request máy sẽ tốn thêm một câu trên pool lõi. Test `TestMachineRequireInsideRolledBackSavepoint`.
- Vé ghi cho mọi request máy đã xác thực, kể cả request không tới `RequireInTx`; middleware xoá vé đó lúc request kết thúc
  (một câu, chỉ ở đường lỗi), phần còn sót (process chết) hết hạn sau 15 s và job dọn mỗi 15 phút.
- Drain của request máy không còn read-your-writes: dòng audit của runner vào `core.audit_events` sau commit, khi vòng
  drain chạy (đo: hàng đợi 100 đến 150 dòng ở tải bão hoà, kể cả lượt 40 s, nối hết trong 0,2 đến 0,4 s sau tải).
  Ước lượng độ trễ của vòng drain là theo pod, và có thể lệch:
  - Lệch thấp khi nhiều pod: mỗi pod chỉ cộng dòng do commit của chính nó, nhưng trừ mọi dòng nó nối (cả của pod khác),
    kẹp ở 0 và đo lại ít nhất mỗi 15 s, nên backpressure có thể bật trễ tới 15 s.
  - Lệch cao sau một savepoint bị rollback (dòng đã đếm nhưng không commit); vòng drain đo lại sau mỗi lượt khi ước lượng
    còn dương, nên chỉ kéo dài tới lượt kế tiếp.
- Handler chạy quá 10 s trước `RequireInTx` đi đường cũ (thêm một transaction host).
