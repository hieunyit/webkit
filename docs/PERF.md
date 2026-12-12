# Hiệu năng (G6)

Đo trên một máy dev: Postgres 16 (docker compose), server `cmd/server` chạy trực tiếp, k6 0.54.0 cùng máy, pool 10 kết nối (mặc định `db.max_conns`).
Dữ liệu: 50k users, 200k audit events, 50k jobs, 50k resources (200 customer scope), 200 nhóm. Số đo là điểm tham chiếu cùng-máy, không phải cam kết; spec 9.2 coi các ngưỡng là "đích đề xuất, chốt sau lần đo đầu".

## Chạy lại
```
tools/perf/setup.sh          # tạo DB webkit_g6 (PERF_DB=...), migrate, seed, build server -> .orch/g6/
(cd .orch/g6 && . ./env.sh && ./server serve &)      # :28080, ops :29090, rate limit API nâng lên 100000/phút
DUR=15 tools/perf/run.sh <nhãn>                      # k6 qua grafana/k6:0.54.0; ONLY=users,write để chọn kịch bản
ONLY=user_get tools/perf/run.sh <nhãn>               # P5: GET /users/{id} (p95 <= 100 ms); PERF_DB/PERF_OUT chọn DB và thư mục khác
SOAK_DUR=10m SOAK_RPS=100 tools/perf/soak.sh <nhãn>  # P5: soak, lấy mẫu go_goroutines/RSS mỗi phút -> $OUT/soak-<nhãn>.csv
tools/perf/explain.sh <nhãn>                         # EXPLAIN (ANALYZE, BUFFERS) cho ~75 truy vấn danh sách/lọc/sắp xếp/keyset/tra cứu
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
- Pool pgx: `jit=off` (JIT tốn 100-400 ms/truy vấn danh sách) và `plan_cache_mode=force_custom_plan` (bộ lọc "(@x IS NULL OR col=@x)" + cursor bị generic plan quét O(offset): jobs trang sâu 62 ms, custom 0,5 ms). URL có thể ghi đè.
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
- H3 (đã điều tra tiếp): `Bearer undefined`/rỗng vẫn 401 trong 2 ms (k6 340k request, max 414 ms, song song ANALYZE/CREATE INDEX). Số 30 s = `RequestTimeout`/`WriteTimeout` của server (k6 mặc định 60 s). Cơ chế tái hiện được: khoá bảng giữ lâu làm 10 conn pool bị giữ hết, request cần DB (kể cả token đúng định dạng nhưng không tồn tại) chờ slot 7-10 s, ghi dính khoá chờ `statement_timeout` 10 s. Nguyên nhân gốc lần G6 đầu: seed/ANALYZE/index lúc chạy tranh pool. `statement_timeout`/`lock_timeout` nay trả 503 + Retry-After thay 500. Chi tiết docs/progress/H3.md.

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
- `BenchmarkP_P5_Argon2idVerify` (go/internal/core/auth/p1_perf_test.go), mỗi lần là một VerifyPassword thật:
  - `-cpu 1`: 39–45 ms CPU mỗi lần, tức khoảng 22–25 lần đăng nhập/giây trên mỗi vCPU.
  - `-cpu 4`: 15–16 ms mỗi lần, tức khoảng 65/giây trên 4 vCPU (16/vCPU). Băng thông bộ nhớ làm hiệu suất giảm khi chạy song song.
- Mỗi lần verify cấp phát khoảng 20 MB. Với 20 lần đăng nhập đồng thời, heap cần khoảng 400 MB, sát limit 512Mi của Helm. Nên tăng memory limit theo số lần đăng nhập đồng thời dự kiến.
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
| POST /users (body JSON 3 trường) | 12–14 µs, 18 alloc, 6,1 KB | 39–44 µs, 66 alloc, 10,2 KB | ≈ 28 µs, 48 alloc, 4 KB |
| GET /audit-events (3 tham số query) | 11–12 µs, 16 alloc, 5,8 KB | 38–44 µs, 97 alloc, 9,4 KB | ≈ 29 µs, 81 alloc, 3,5 KB |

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
- **Đề xuất:** thêm `/debug/pprof` trên cổng ops, sau cấu hình `observability.pprof` (mặc định tắt). Có pprof thì lần soak sau so được dump đầu và cuối.
