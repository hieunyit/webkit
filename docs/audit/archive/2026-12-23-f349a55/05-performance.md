# 05 - Đánh giá Hiệu năng (Performance) - AGENT 05-perf

Ngày: 2026-12-23 · Commit HEAD `f349a55` · Pass 1: phân tích tĩnh (mục 1-6); Pass 2: đo đạc (mục 7-9, host có tải nền, xem giới hạn). Các số định lượng ở mục 1-6 là số tự công bố trong docs/PERF.md; số đo của audit nằm ở mục 7.

## 1. Phạm vi & phương pháp
- Đã đọc: `docs/PERF.md` (toàn bộ), `go/webkit/serve.go`, `go/internal/platform/middleware/middleware.go` (StandardPreAuth), `go/internal/platform/ratelimit/ratelimit.go`, `go/internal/core/auth/password.go`, `go/internal/core/settings/cache.go`, `go/internal/core/reporting/reporting.go` (cache), `go/internal/core/jobs/jobs.go` (header), `go/internal/core/dataio/http.go`, `web/scripts/check-budget.mjs`, `deploy/Dockerfile`, `deploy/helm/webkit/values.yaml`, `tools/perf/*` (liệt kê), `web/apps/demo/dist` (du/ls, build cũ ngày 2026-12-17), `.github/workflows/*.yml` (grep).
- Không đọc docs/audit khác. Đã đối chiếu DECISIONS.md: các đánh đổi có tài liệu (audit chain tuần tự, `include_total` đếm chính xác, settings cache TTL 5s) được coi là INTENTIONAL.
- Giới hạn: không có profile/pprof, không đo startup, không đo binary size; dist demo có thể lệch HEAD (build 12-17, HEAD sau đó có commit UI).

## 2. Tóm tắt
- Nền tảng hiệu năng **được xử lý có chủ đích và có tài liệu hơn mức trung bình**: keyset pagination có cận cột đầu, index sort, `jit=off` + `force_custom_plan`, memo authz theo request, batch import bằng CopyFrom, export stream theo chunk, ngân sách số query/request có test (`TestSpec92_SQLPerRequestBudget`).
- Tài nguyên được chặn trên: semaphore Argon2id, `cacheMax=512` cho reporting, `maxBuckets` + evict cho rate limiter bộ nhớ, `page_size` trần 200, body limit, `statement_timeout` 10s, pool 10 kết nối có metric chờ.
- Khoảng trống chính: **(a)** không thấy nén HTTP (gzip/br) trong Go server cho SPA/API, **(b)** không có kiểm soát hồi quy hiệu năng trong CI (không k6/bench trong workflow), **(c)** không có pprof / `GOMEMLIMIT`, **(d)** chỉ 2 hàm `Benchmark*` cho toàn repo ~83k dòng Go, **(e)** số đo đều từ 1 máy dev dùng chung, p99 nhiễu.
- Không phát hiện N+1 hay O(n^2) mới trong phạm vi đọc; N+1 cũ (batchInvite ~1600 round trip) đã được sửa và có test đếm query.
- Không có bottleneck nào ở trạng thái "Confirmed bằng đo trong audit" ở pass này.

## 3. Điểm mạnh (có bằng chứng)
1. **Giới hạn đồng thời Argon2id** tránh OOM khi login storm: `password.go:31` `passwordSlots = make(chan struct{}, min(max(GOMAXPROCS,2),4))`, chờ tối đa 5s rồi 503 + Retry-After (`:34,:50`). Benchmark `BenchmarkP_P5_Argon2idVerify` có sizing tài liệu hóa (~20 MB/lần verify, 39-45 ms/vCPU).
2. **Keyset pagination không O(offset)**: PERF.md "Seek keyset kiểu OR ... thêm cận c0 >= v" (tự công bố: users keyset sâu 38 -> 0,11 ms). OFFSET chỉ còn ở SCIM (`go/internal/core/sso/queries/scim.sql:9,45`), nơi giao thức SCIM quy định `startIndex`/`count`.
3. **Pool DB tinh chỉnh**: `jit=off`, `plan_cache_mode=force_custom_plan` (PERF.md; `go/platform/db/db.go:136`), lifetime 30m+jitter, health check, metric `webkit_db_pool_wait_*`, statement_timeout nối vào pool, lỗi timeout trả 503 thay 500 (`errors.go:330`).
4. **Ngân sách số query/request** có test và số trước/sau (login 12 -> 6, POST /resources 11 -> 7); authz memo mỗi request không rò giữa request (`go/module/memo.go`, test `TestG6b_AuthzMemoNeverCrossesRequests`).
5. **Cache có chặn trên**: reporting `const cacheMax = 512` (`reporting.go:50,390`); rate limiter bộ nhớ `evictLocked` + hard cap `maxBuckets` (`ratelimit.go:72-93`); settings cache TTL 5s (`cache.go:10`) với key space hữu hạn.
6. **Streaming/batch thay vì nạp toàn bộ**: export ghi chunk 256 KB (RSS giữ 67 MB, tự công bố), `VerifyChain` đọc trang 2000, import CopyFrom 4,6 s -> 0,69 s (tự công bố).
7. **Soak 3 giờ** 100 RPS (1,08 M request, lỗi 0%) với goroutine/RSS lấy mẫu mỗi phút, RSS không tăng (tự công bố, PERF.md "Soak 3 giờ").
8. **Frontend code splitting thực tế**: dist demo có 95 file trong `assets/`, các trang admin/section tách chunk (`AdminIamPage-*.js`, `AuditSection-*.js`, ...), `lazy(` dùng ở AppShell/AdminSystemPage...; `index.html` chỉ modulepreload router/react/i18n; có budget script (152 KB gzip initial JS).
9. **Build binary**: `-trimpath -ldflags="-s -w"` (`deploy/Dockerfile:44-45`), distroless nonroot.
10. Ghi `core.rate_limits` giảm từ 14.591 xuống 10 câu lệnh nhờ batcher bulk-read (tự công bố, Q2).

## 4. Findings

### [PERF-01] Không có nén HTTP cho SPA và API ở tầng Go
- Severity: Medium · Priority: P1 · Confidence: Medium · Status: Likely
- File: `go/webkit/serve.go` · Lines: 243-266 (spaHandler), 56-61 (chain) · Component: serve / static
- Evidence: `grep -rniE "gzip|compress|brotli" go --include=*.go` (loại test/generated) chỉ trả `go/internal/core/system/docs.go` (redoc nhúng). `spaHandler` dùng `http.FileServer(http.Dir(dir))` (`serve.go:249`) không có gzip/br và không có file `.gz`/`.br` pre-compressed; `StandardPreAuth` (`middleware.go:489-506`) không có middleware nén. `deploy/` và docs không đề cập compression/ingress compression. Tổng `dist/assets` của demo = 1.540.693 byte (`ls -la | awk`, đo trong audit trên build cũ), trong khi `check-budget.mjs` đo **gzip** (`zlib.gzipSync`, giới hạn 152 KB) - tức ngân sách giả định client nhận bản nén.
- Root cause: giả định (không ghi trong DECISIONS) rằng reverse proxy/ingress nén; hoặc bị bỏ sót.
- Impact: nếu triển khai không có proxy nén, người dùng tải ~5-6x lượng JS thực so với con số budget (hypothesis, cần đo); JSON danh sách lớn cũng không nén. Với app nội bộ qua LAN/VPN, ảnh hưởng thấp hơn.
- Recommendation: (1) ghi rõ trong docs/runbook yêu cầu nén ở ingress, hoặc (2) thêm middleware gzip/br tùy chọn cho `spaChain` và phục vụ `.br/.gz` precompressed từ bước build Vite. Hạng mục (1) là XS.
- Alternative: chỉ nén SPA (tĩnh, ít rủi ro BREACH) và để API cho proxy.
- Effort: S · Breaking change: No
- Verification: `curl -H 'Accept-Encoding: br,gzip' -sI /assets/index-*.js` có `Content-Encoding`; so transfer size.

### [PERF-02] Không có cổng chặn hồi quy hiệu năng trong CI
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `.github/workflows/*.yml` · Component: CI
- Evidence: `grep -n "perf\|k6\|bench" .github/workflows/*.yml` -> không có kết quả. Chỉ có bundle budget (web). `tools/perf/{k6.js,run.sh,soak.sh,explain*.sh}` tồn tại nhưng chạy thủ công.
- Root cause: hạ tầng đo có sẵn nhưng không nối vào CI; SLO spec 9.2 (list p95 <= 300 ms, read p95 <= 100 ms, <= 10 query/request) chỉ được bảo vệ phần "số query/request" nhờ test Go (`TestSpec92_SQLPerRequestBudget`, cần DB nên chạy trong CI có Postgres).
- Impact: hồi quy latency/throughput (index bị bỏ, plan đổi) không bị phát hiện trước release; số trong PERF.md sẽ cũ dần.
- Recommendation: job nightly (không chặn PR) chạy `tools/perf/run.sh` ở dữ liệu seed nhỏ hơn + so sánh với baseline p95 ±X%; PR gate chỉ giữ budget query và bundle. Bắt đầu bằng `go test -bench` cho 2 benchmark hiện có với `benchstat`.
- Alternative: chỉ chạy trước mỗi release tag (thủ công có checklist trong RELEASING.md).
- Effort: M · Breaking change: No
- Verification: workflow nightly xuất artifact k6 summary; thử cố ý bỏ một index và thấy job đỏ.

### [PERF-03] Thiếu công cụ chẩn đoán runtime: không pprof, không GOMEMLIMIT
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- File: `docs/PERF.md` ("Chưa xác nhận được nguyên nhân bằng goroutine dump, vì binary không mở pprof"), `deploy/helm/webkit/values.yaml:71-77` · Component: ops
- Evidence: `grep -rn pprof go --include=*.go` (loại test) rỗng; `grep GOMEMLIMIT deploy docs` rỗng; Helm limit memory 512Mi, CPU 1000m. Dự án tự đề xuất `observability.pprof` nhưng chưa làm.
- Impact: goroutine tăng bậc (45 -> 58 trong soak) không giải thích được bằng dữ liệu; với pod 512Mi và GC mặc định (GOGC=100) nhiều verify Argon2 + import 10 MB có thể gần OOMKill; `GOMEMLIMIT` giúp GC chủ động (hypothesis, chưa đo).
- Recommendation: pprof trên cổng ops `:9090` sau cờ cấu hình mặc định tắt (+ yêu cầu auth/mạng nội bộ); đặt `GOMEMLIMIT` ~ 80-90% limit qua Helm env (`resourceFieldRef`).
- Effort: S · Breaking change: No
- Verification: lấy goroutine/heap profile trong soak; không còn OOMKill khi test 20 login đồng thời + import 10 MB.

### [PERF-04] Độ phủ benchmark Go rất thấp
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- Evidence: `grep -rn "func Benchmark" --include=*_test.go` chỉ trả 2: `go/internal/core/auth/p1_perf_test.go:58 BenchmarkP_P5_Argon2idVerify` và `go/internal/platform/reqvalidate/reqvalidate_test.go:212 BenchmarkM_8_Overhead`.
- Impact: các hot path per-request (middleware chain, `RequestMemo`, keyset builder, JSON encode/decode envelope, audit redact) không có micro-benchmark; hiệu năng chỉ được xem qua k6 end-to-end (khó khoanh vùng).
- Recommendation: thêm benchmark cho StandardPreAuth chain với handler rỗng, `KeysetWhere`, `httpx` encode, `audit` redact; lưu baseline benchstat. Không đề xuất tối ưu trước khi đo.
- Effort: S · Breaking change: No
- Verification: `go test -bench . -benchmem` chạy được trong CI nightly.

### [PERF-05] Import CSV nạp toàn bộ file vào RAM (đến 10 MB x số import đồng thời)
- Severity: Low · Priority: P2 · Confidence: Low · Status: Unverified
- File: `go/internal/core/dataio/http.go` · Lines: 129, 145 · Component: dataio
- Evidence: `raw, err := io.ReadAll(io.LimitReader(file, MaxImportBytes+1))` rồi `records, err := cr.ReadAll()`; `MaxImportBytes = 10 << 20` (`dataio.go:39`).
- Impact (hypothesis): mỗi import giữ `raw` + `[][]string` (thường gấp vài lần kích thước file do header của slice/string) -> có thể hàng chục MB mỗi request; có rate limit route (spec 7) và trần 10 MB nên rủi ro thấp; chưa kiểm tra có semaphore đồng thời cho import hay không.
- Recommendation: đo RSS đỉnh khi import 10 MB / 5 song song; chỉ đổi sang stream parse nếu số đo xấu. Không thay đổi trước khi có số đo.
- Effort: M (nếu cần) · Breaking change: No
- Verification: `TestP_P3a_Import5000Rows` + đo RSS (xem mục Đo đạc).

### [PERF-06] Audit hash chain tuần tự hóa mọi ghi (INTENTIONAL, ghi nhận trần)
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed (documented trade-off)
- Evidence: PERF.md K2 "Thiết kế vẫn tuần tự hóa mọi ghi; trần lý thuyết ~1/(thời gian commit)"; đo 40 VU: p95 76-82 ms, ~660 RPS ghi. `batchInvite` vẫn 1 audit event/user nên round trip audit tăng tuyến tính.
- Impact: không phải lỗi; chỉ là giới hạn mở rộng ghi khi > vài nghìn ghi/s. Dự án đã nêu hướng (sealer async / shard) và lý do chưa làm (xung đột AUD-05). Không đề xuất đổi kiến trúc.
- Recommendation: giữ nguyên; theo dõi metric chờ khóa chain khi có tải thật.

### [PERF-07] `include_total` audit đếm chính xác, tuyến tính theo cửa sổ
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed (documented trade-off)
- Evidence: PERF.md "Audit include_total": 88-105 ms ở 169k event/30 ngày (tự công bố), có thể chạm `statement_timeout` ở vài triệu event/tháng; UI không gửi `include_total` cho audit. Spec định nghĩa `total_size` chính xác.
- Impact: người dùng API tự bật `include_total` ở dữ liệu lớn có thể nhận 503. Đã có giới hạn 30 ngày mặc định.
- Recommendation: giữ; cân nhắc cảnh báo trong tài liệu API (đã có trong PERF.md).

## 5. Đề xuất điểm: Hiệu năng **7.0 / 10** (Confidence: Medium)
- Lý do đạt: thiết kế hiệu năng có chủ đích ở DB (index, keyset, pool, plan cache), có ngân sách query, giới hạn tài nguyên, soak 3 giờ, tài liệu sizing (Argon2, pool, replica) hiếm thấy ở framework cùng giai đoạn; code splitting + budget frontend.
- Lý do trừ: chưa tái xác nhận độc lập số đo; không CI gate hiệu năng (PERF-02); không nén HTTP ở tầng ứng dụng (PERF-01); thiếu pprof/GOMEMLIMIT (PERF-03); benchmark micro rất ít (PERF-04); số đo trên máy dùng chung, kích thước dữ liệu 50k-200k (chưa có số ở >1M audit/>500k users).
- Điều kiện nâng điểm: số đo audit tái lập được (mục 7) khớp PERF.md trong ±30%; thêm nightly perf; xử lý PERF-01 (ít nhất tài liệu hóa) và PERF-03.

## 6. Chưa xác minh được (pass này)
- Toàn bộ số liệu latency/RPS/RSS (chỉ trích từ PERF.md).
- Thời gian khởi động, kích thước binary, kích thước bundle hiện tại so với budget 152 KB gzip (dist là build cũ).
- Chi phí OTel + Prometheus + AccessLog trên mỗi request (chưa có benchmark chain), chi phí reqvalidate đã có số (28 µs/request, tự công bố).
- Hiệu năng trên dữ liệu lớn hơn (>1M audit, partition), hành vi jobs workers dưới tải (`jobs.concurrency=4` + pool 10).
- `WriteTimeout` 30s mặc định (`config.go:235`) với route streaming: `router.go:188` có `SetWriteDeadline(time.Time{})` nên có vẻ đã xử lý; chưa kiểm tra mọi đường export.
- Frontend runtime (render, INP/LCP): không có RUM/Lighthouse trong repo; chưa đo.

## 7. Đo đạc (Measurements) - ĐÃ CHẠY 2026-12-23

**Giới hạn môi trường (quan trọng):** host 16 vCPU (`nproc`=16), Intel Xeon E5-2696 v4 @ 2.20GHz, Go `go1.26.12 linux/amd64` (container golang:1.26). Máy **không rảnh**: một session khác (container postgres cronhub) dùng CPU. Load average (1/5/15 phút): trước benchmark 1,52/16,18/14,83; sau benchmark 11,37/14,71/14,45; trước build 10,62/14,50/14,39; sau build 10,58/13,83/14,23; trước/sau startup 9,89 -> 9,69; trước/sau web build 9,07 -> 9,49. Do đó số đo CPU-bound **chỉ mang tính tham khảo, nhiễu cao**, không phải baseline. Mỗi benchmark chạy `-count 5`. Chưa chạy k6, tools/perf, DB, Redis (không được phép).

### 7.1 Go benchmark (`-run '^$' -bench . -benchmem -count 5`)
`BenchmarkM_8_Overhead` (reqvalidate; 5 mẫu, trung vị [min-max]):
| Request | Baseline | Có validate | Thêm mỗi request |
|---|---|---|---|
| POST /users | 13,5 us [12,6-14,0], 6087 B, 18 allocs | 64,4 us [61,5-68,7], ~11,4 KB, 94 allocs | ~51 us, +76 allocs, +5,3 KB |
| GET /audit-events | 12,6 us [10,9-13,4], 5831 B, 16 allocs | 41,9 us [41,4-43,6], 9356 B, 97 allocs | ~29 us, +81 allocs, +3,5 KB |

So với PERF.md (POST: 39-44 us, 66 alloc, +28 us): **GET khớp** (29 us), **POST lệch rõ**: đo hôm nay 61-69 us/94 allocs so với 39-44 us/66 allocs tự công bố (~+50% thời gian, +42% allocs). Allocs là đại lượng không phụ thuộc tải máy, nên việc tăng 66 -> 94 allocs cho POST là dấu hiệu thay đổi thực của mã (hoặc của input benchmark) từ lúc công bố số, không chỉ nhiễu; chưa điều tra nguyên nhân (Likely, chưa xác minh bằng git bisect). Chi phí tuyệt đối vẫn nhỏ (<0,1 ms so với request 1-15 ms).

`BenchmarkP_P5_Argon2idVerify` (auth; không đặt `-cpu`, chạy -16): trung vị 5,91 ms/op [5,42-6,55], 20,0 MB/op, 35 allocs/op. **Lưu ý cách đọc:** benchmark chạy song song trên 16 luồng nên 5,9 ms/op là thông lượng tổng (~170 verify/s trên 16 luồng ở tải máy ~10), không phải độ trễ một lần verify; PERF.md mới là số theo `-cpu 1`/`-cpu 4` (39-45 ms / 15-16 ms). Số 20,0 MB/op **khớp** tài liệu (~20 MB mỗi verify). Chưa chạy `-cpu 1,4` để đối chiếu trực tiếp (ngoài danh mục cho phép).

### 7.2 Binary size & thời gian build (`cmd/server`, linux/amd64, Go 1.26.12)
| Cách build | Kích thước | Wall clock |
|---|---|---|
| `go build` (mặc định) | 69.404.955 B (~66,2 MiB) | 1m24s |
| `-trimpath -ldflags='-s -w'` (như deploy/Dockerfile) | 50.282.761 B (~48,0 MiB) | 1m21s |
Build thời gian gồm khởi động container và tải/biên dịch cache module lạnh trong volume `webkit-gomod`; thời gian chủ yếu không phản ánh build tăng dần. Binary 48 MiB là lớn do bundle nhiều dependency (pgx, OTel, go-webauthn, MCP SDK, oidc, kin-openapi, aws s3...) + migration/OpenAPI nhúng; chưa phân tích top symbol (không có `go tool nm` trong phạm vi cho phép). Không có baseline trước đó để so sánh -> chỉ là dữ kiện, không coi là lỗi.

### 7.3 Startup
`server routes` **không đo được nếu không có DB**: với `WEBKIT_DB_URL` trỏ cổng chết (127.0.0.1:1) và `WEBKIT_REDIS_URL` tương tự, tiến trình thoát rc=1 với `error: db: failed to connect ... connection refused`; không có dòng route nào được in. Lần thử đầu (không mount `webkit.yaml`) lỗi `invalid config: app.name: required`, tức lệnh cần `webkit.yaml` trong cwd. Năm lần chạy thất bại đo được 233-301 ms wall (gồm `sh`/`date`, nạp config, dial DB bị từ chối) - **đây không phải thời gian khởi động**, chỉ cận trên cho "đến lúc phát hiện DB không có". Kết luận: thời gian khởi động thực tế **chưa đo** (cần Postgres/Redis cô lập, cần chấp thuận riêng).

### 7.4 Frontend (`npm run build` ~ 1m05 wall, vite build 12,3 s; sau đó `npm run check:budget`)
Initial JS (index.html: entry + modulepreload), gzip do `check-budget.mjs` tính:
| Chunk | Gzip |
|---|---|
| index-DWSIj7cn.js (entry) | 51,75 KB |
| router-DV9AEBVa.js | 40,30 KB |
| react-e6U7fNiQ.js | 42,21 KB |
| i18n-9uO5HMUf.js | 17,72 KB |
| **Tổng initial JS** | **151,98 KB / budget 152 KB (đạt, dư 0,02 KB = 0,01%)** |
Raw initial JS = 477.473 B (~466 KB). Toàn bộ `dist/assets`: 93 file, 1.523.291 B; tổng JS 1.339.665 B raw, 444.907 B gzip (tính `gzip -9`, tất cả chunk, cả lazy); 1 file CSS chính 39,6 KB raw; 3 font woff2 (lớn nhất inter-latin-ext ~83 KB). Entry `index` gần như không đổi so với build cũ (164.769 -> 164.72 kB).

## 8. Điều chỉnh sau đo
- **Budget frontend sát trần (mới, [PERF-08], Low, Confirmed):** 151,98/152 KB nghĩa là mọi thay đổi thêm vài trăm byte vào đường khởi động sẽ làm CI (job bundle budget) đỏ; ngưỡng được đặt ngay trên mức hiện tại chứ không có đệm. Đây là dấu hiệu tốt (budget thực sự khóa kích thước) nhưng gây ma sát; khuyến nghị: ghi rõ quy trình nâng budget có lý do, hoặc theo dõi xu hướng; Effort XS.
- **PERF-01 củng cố:** initial JS 466 KB raw vs 152 KB gzip: nếu thiếu nén ở proxy, người dùng tải ~3,1x lượng này (số học từ đo, không phải đo mạng). Vẫn **Likely** vì chưa kiểm tra header thực tế của server chạy.
- **PERF-04 điều chỉnh:** ngoài việc ít benchmark, số đo POST validate chênh PERF.md (66 -> 94 allocs) cho thấy giá trị của benchmark có baseline lưu lại (benchstat) trong CI: sự lệch này đã không bị phát hiện. Nâng PERF-02/04 thêm cơ sở nhưng không đổi mức độ.
- PERF.md Argon2id (20 MB/verify) được xác nhận độc lập; số GET validate xác nhận trong sai số.
- **Điểm hiệu năng: giữ 7,0/10** (Confidence nâng lên Medium-High cho phần micro-level; phần HTTP/DB end-to-end vẫn chưa tái đo). Không có số đo nào làm giảm điểm; hồi quy POST validate là +28 us/request, không đáng kể ở mức 1-15 ms/request.

## 9. Vẫn chưa xác minh
Latency/RPS/RSS end-to-end (k6), startup thật, nén HTTP thực tế, pprof/heap dưới tải, Core Web Vitals, hành vi ở dữ liệu >1M dòng, nguyên nhân tăng allocs của POST validate.
