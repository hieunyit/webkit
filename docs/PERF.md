# Hiệu năng (G6)

Đo trên một máy dev: Postgres 16 (docker compose), server `cmd/server` chạy trực tiếp, k6 0.54.0 cùng máy, pool 10 kết nối (mặc định `db.max_conns`).
Dữ liệu: 50k users, 200k audit events, 50k jobs, 50k resources (200 customer scope), 200 nhóm. Số đo là điểm tham chiếu cùng-máy, không phải cam kết; spec 9.2 coi các ngưỡng là "đích đề xuất, chốt sau lần đo đầu".

## Chạy lại
```
tools/perf/setup.sh          # tạo DB webkit_g6 (PERF_DB=...), migrate, seed, build server -> .orch/g6/
(cd .orch/g6 && . ./env.sh && ./server serve &)      # :28080, ops :29090, rate limit API nâng lên 100000/phút
DUR=15 tools/perf/run.sh <nhãn>                      # k6 qua grafana/k6:0.54.0; ONLY=users,write để chọn kịch bản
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
- `db.max_conns` mặc định 10, chưa có min_conns/lifetime (mặc định pgx: MaxConnLifetime 1h, idle 30m). Metrics pool có sẵn (`webkit_db_pool_*`). Với 10 VU không thấy chờ pool.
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
