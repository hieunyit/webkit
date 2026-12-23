# 05 — Performance (Agent 05-perf) — phân tích tĩnh, pass 1

## 1. Phạm vi & phương pháp
- Phạm vi `origin/master` = `2a0e09e`. **Chỉ đọc tĩnh**; không chạy benchmark/build/test (pass này bị cấm). Đã đọc: `docs/PERF.md`, `tools/perf/*`, `tools/core-api-bench/{README,budgets}`, `.github/workflows/{ci,perf-nightly,perf-large}.yml`, `web/scripts/check-budget.mjs`, `go/webkit/{serve,app,cli}.go`, `go/internal/platform/middleware`, `go/internal/core/{auth/password.go,jobs}`, `deploy/{Dockerfile,helm/webkit/values.yaml}`.
- Pass 1 chỉ đọc tĩnh; pass 2 (mục "Đo đạc") đã chạy 2 benchmark Go, build binary và build web trên `2a0e09e`. Số trong PERF.md vẫn là **số tài liệu, chưa tái đo** (máy dev dùng chung, 16 vCPU, chính tài liệu ghi là điểm tham chiếu, không phải cam kết).
- Phân loại: Measured-by-doc (từ PERF.md), Measured-now (dist gzip), Assumed (suy luận từ code).

## 2. Tóm tắt
- Nền hiệu năng backend **tốt cho một framework chưa release**: pool pgx `jit=off` + `force_custom_plan`, keyset pagination mặc định, budget SQL/request có test, connection-budget tính lúc khởi động, argon2 có semaphore, soak 2 giờ không rò rỉ (theo PERF.md).
- CI có 3 tầng gate hiệu năng (smoke mỗi PR, nightly Standard, Large thủ công) nhưng **chỉ đo tầng SQL đọc (`core_api` views qua role plugin)**, không đo HTTP stack/middleware/serialization; k6 (`tools/perf`) là thủ công, không nằm trong CI.
- **Bundle budget còn headroom hẹp**: initial JS gzip đo trên build mới của HEAD = **146,69 KB / 152 KB** (còn 5,31 KB, ~3,5%). (Số 151,56 KB ở bản nháp đầu lấy từ dist cũ, không khớp commit, đã thay.) Gate 200 KB trong ci.yml gần như vô hiệu (chỉ đo `index-*.js`).
- **Không có nén response trong app** (không gzip/brotli middleware; SPA phục vụ bằng `http.FileServer`) và **không tài liệu hoá yêu cầu nén ở ingress**; Helm ingress annotations không có gì về compression.
- **Không có pprof, không có `GOMEMLIMIT`/`debug.SetMemoryLimit`**; chính PERF.md đã đề xuất pprof sau soak nhưng chưa làm.
- Write path có audit `hash_chain` serialized: trần ~200–245 ghi/s/máy (đã tài liệu hoá, chọn có chủ đích).

## 3. Điểm mạnh (có bằng chứng)
- **Pool & planner**: PERF.md ("Pool pgx: `jit=off` ... `plan_cache_mode=force_custom_plan`"; trang sâu jobs 62 ms → 0,5 ms). `statement_timeout` mặc định 10 s nối vào pool (`db.ConnectWithOptions`), test `go/webkit/perf_wiring_test.go`.
- **Capacity guard**: server tính `pods × (max_conns + LISTEN + pool privacy + Σ pool plugin) + reserved` và từ chối khởi động nếu >100% `max_connections` (`checkConnBudget`, `serve.go:~150`); metric `webkit_db_connection_budget_*`, alert `WebkitDBConnectionBudgetHigh`. Cùng metric chờ pool `webkit_db_pool_wait_*`.
- **Argon2id bị chặn đồng thời**: `password.go:32` `passwordSlots = make(chan struct{}, min(max(GOMAXPROCS,2),4))`, chờ tối đa 5 s rồi 503+Retry-After (`:35`) → trần bộ nhớ ~4×19 MiB, an toàn với limit 512Mi.
- **Rate limit không làm ghi DB mỗi request**: `BulkReadBatcher` gộp UPSERT 5 s (`serve.go:~125`); PERF.md: ghi `core.rate_limits` 14.591 → 10 trong cùng kịch bản.
- **N+1/SQL budget**: test `TestSpec92_SQLPerRequestBudget` (PERF.md mục P1) và batch pgx (`InsertInvitedBindings`) — đúng hướng.
- **Timeout theo tầng**: `ReadHeaderTimeout/Read/Write` cấu hình (`app.go:306`), `IdleTimeout 120s`, request timeout theo route, `BodyLimitByContentType` (`middleware.go:503`). Shutdown theo pha, flush batcher trước khi đóng pool.
- **Frontend**: 93 file chunk trong dist, 32 điểm `lazy(` ; `manualChunks` tách react/router/i18n; asset `immutable` 1 năm, `index.html` `no-cache` (`serve.go:~262`).
- **Binary**: `CGO_ENABLED=0 -trimpath -ldflags "-s -w"`, distroless static nonroot (`deploy/Dockerfile`) → image nhỏ, khởi động nhanh (giả định, chưa đo).
- **Soak** (PERF.md): RSS 67→64 MiB/2 giờ, goroutine 47–48 khi có tải, về 28 khi hết tải. Measured-by-doc, 1 tiến trình, 100 RPS, trước vài thay đổi lớn (chính tài liệu ghi).

## 4. Findings

### [PERF-01] Initial JS gzip còn 5,31 KB headroom so với budget 152 KB
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed (build mới trên HEAD, 1 lần)
- File: `web/scripts/check-budget.mjs` · Lines: 28 · Component: web/apps/demo
- Evidence: `npm run check:budget`: index 46,44 + router 40,31 + react 42,21 + i18n 17,72 = 146,69 KB gzip; `const limitBytes = 152 * 1024;` (check-budget.mjs:28) → dư 5,31 KB.
- Root cause: budget đặt sát hiện trạng; mọi import mới vào shell sẽ làm CI đỏ. Gate vẫn blocking (`npm run check:budget` trong job test-web).
- Impact: PR vô hại cũng fail gây áp lực "nâng budget"; hoặc ngược lại dev ép code vào lazy chunk một cách vội. Chưa phải lỗi runtime.
- Recommendation: ghi rõ policy (nâng budget chỉ kèm ADR/PR giải trình); tìm 5–10 KB dễ lấy: `i18n` (55 KB raw) — nạp namespace theo route thay vì trong initial; kiểm tra `index` có kéo `schemas-*.js` (78 KB) hay không (nó đang lazy). Chạy `vite-bundle-visualizer` một lần.
- Effort: S · Breaking change: No
- Verification: `npm run build && npm run check:budget` in headroom; theo dõi trend (xuất số gzip vào job summary).

### [PERF-02] Gate "JS shell gzip ≤ 200 KB" trong ci.yml gần như vô hiệu và mâu thuẫn với gate 152 KB
- Severity: Low · Priority: P2 · Confidence: High · Status: Confirmed
- File: `.github/workflows/ci.yml` · Lines: ~441–447
- Evidence: `find .../assets -name 'index-*.js' -exec gzip -c {} + | wc -c` → chỉ đo `index-*.js` (52,8 KB hiện tại, dư ~150 KB), không tính react/router/i18n; ngoài ra bọc trong `if [ -d ... ]` nên im lặng bỏ qua nếu thiếu thư mục.
- Root cause: bước cũ (Spec 9.2) không được cập nhật khi `check-budget.mjs` (đọc `index.html`, 152 KB) ra đời.
- Impact: hai con số budget (152/200) gây hiểu nhầm; không có lỗi thật vì gate 152 KB đã chặn.
- Recommendation: xoá bước 200 KB hoặc đổi thành gọi lại `check-budget.mjs`; thống nhất con số với Spec 9.2.
- Effort: XS · Breaking change: No · Verification: CI vẫn đỏ khi thêm 10 KB vào shell.

### [PERF-03] Không có nén response ở app và không có yêu cầu tài liệu hoá cho ingress
- Severity: Medium · Priority: P1 · Confidence: Medium · Status: Likely
- File: `go/webkit/serve.go` (`spaHandler` ~255–275), `deploy/helm/webkit/values.yaml:60-63`, `docs/runbook.md`
- Evidence: grep trong `go/` chỉ thấy gzip ở `core/system/docs.go:115-118` (redoc embed). `spaHandler` dùng `http.FileServer` không `Content-Encoding`; build ghi `.js` thô (dist ~1,7 MB, initial JS thô ~420 KB vs 155 KB gzip). Annotations ingress chỉ có ssl-protocols/force-ssl-redirect; grep `gzip|compress` trong runbook/ARCHITECTURE/DECISIONS không thấy yêu cầu.
- Root cause: app giả định reverse proxy nén, nhưng giả định này không được ghi lại. ingress-nginx mặc định có thể bật gzip (assumption; phụ thuộc ConfigMap cụm) — **không xác minh được**; các ingress khác (Traefik/ALB/không ingress) không nén mặc định.
- Impact: nếu không có nén, tải shell ~2,7x lớn hơn (ước tính từ số gzip ở trên), JSON danh sách 200 dòng cũng không nén. Hầu hết ảnh hưởng người dùng mạng chậm/VPN.
- Recommendation: (a) tối thiểu: ghi vào runbook/Helm NOTES "ingress phải nén text/js/css/json" kèm annotation/ConfigMap mẫu; (b) tuỳ chọn: phục vụ file `.gz`/`.br` tiền nén từ dist (`vite-plugin-compression`) trong `spaHandler` — chi phí thấp, không phải nén on-the-fly. Không khuyến nghị gzip middleware cho JSON API trước khi có số đo (CPU, BREACH với response chứa secret).
- Alternative: nén ở ingress/CDN, tài liệu hoá.
- Effort: S · Breaking change: No · Verification: `curl -H 'Accept-Encoding: gzip,br' -sI /assets/index-*.js` có `Content-Encoding`.

### [PERF-04] Không có pprof / GOMEMLIMIT; chẩn đoán goroutine/heap không thể làm trên production
- Severity: Medium · Priority: P1 · Confidence: High · Status: Confirmed
- File: `go/webkit/serve.go` (ops mux ~148–160), `deploy/helm/webkit/values.yaml:71-77`, `docs/PERF.md:232-233`
- Evidence: ops mux chỉ có `/healthz,/readyz,/metrics`; grep `pprof|GOMEMLIMIT|SetMemoryLimit` trong `go/ cmd/ deploy/` = 0 kết quả (ngoài docs). PERF.md: "Chưa xác nhận được nguyên nhân bằng goroutine dump, vì binary không mở pprof... Đề xuất: thêm `/debug/pprof` trên cổng ops, sau `observability.pprof` (mặc định tắt)". Helm limit memory 512Mi, không đặt `GOMEMLIMIT`.
- Root cause: chưa triển khai đề xuất của chính PERF.md.
- Impact: sự cố bộ nhớ/goroutine không điều tra được; không `GOMEMLIMIT` → GC không biết limit cgroup, rủi ro OOMKill khi đỉnh (argon2 80 MB + import/export + response lớn) sát 512Mi (assumed, chưa tái hiện).
- Recommendation: thêm `observability.pprof` (mặc định tắt) trên ops listener (đã NetworkPolicy chỉ Prometheus/kubelet — nhưng cần auth/kín hơn vì pprof lộ dữ liệu; chỉ bật qua cấu hình); Helm đặt `GOMEMLIMIT` ≈ 80–90% limit (hoặc `env: resourceFieldRef`). Ghi ADR ngắn.
- Effort: S · Breaking change: No (thêm cấu hình, mặc định tắt) · Verification: `curl :9090/debug/pprof/goroutine?debug=1` khi bật; soak so sánh heap đầu/cuối.

### [PERF-05] CI gate hiệu năng chỉ phủ tầng SQL; không có regression gate cho HTTP/middleware/serialization và chỉ 2 `Benchmark*`
- Severity: Medium · Priority: P2 · Confidence: High · Status: Confirmed
- File: `.github/workflows/ci.yml:265-313`, `go/internal/core/auth/p1_perf_test.go:58`, `go/internal/platform/reqvalidate/reqvalidate_test.go:212`
- Evidence: `perf-smoke` chạy `tools/core-api-bench/run.sh small --check budgets/small.txt` — `corebench` truy vấn `core_api` dưới role plugin, 31 truy vấn, ngân sách ≈ 5× p95 máy dev (comment đầu `small.txt`). Chỉ có `BenchmarkP_P5_Argon2idVerify` và `BenchmarkM_8_Overhead`; CI không chạy `-bench` (`go test -p 1 -count=1 -race ...`, ci.yml:246). k6 `tools/perf/*` chạy tay (PERF.md "Chạy lại").
- Root cause/Hiện trạng: lựa chọn có chủ đích theo R-09 (3 tầng); smoke dùng ngưỡng rộng nên "bắt lỗi lớn, không bắt sai lệch nhỏ" (PERF.md).
- Impact: regression ở handler/JSON/middleware/rate-limit/audit write (đường ghi, hash chain) không bị bắt tự động; nightly (Standard) cũng chỉ đo SQL.
- Recommendation: (P2) thêm 1 job nightly chạy k6 `ONLY=users,user_get,write` với ngưỡng p95 từ PERF.md ×2–3 và lưu artifact; hoặc bench Go cho `AccessLog+RequestID+SecurityHeaders` chain & `pagination` encode/decode, so bằng `benchstat` (non-blocking). Smoke giữ nguyên, nhưng nên ghi rõ phạm vi này trong PERF.md.
- Effort: M · Breaking change: No · Verification: PR cố ý thêm `time.Sleep(20ms)` vào handler bị nightly bắt.

### [PERF-06] Smoke gate: ngưỡng 5× và kết quả chưa đo trên runner GitHub; `perf-nightly` fail chỉ "thông báo watcher", không chặn
- Severity: Low · Priority: P2 · Confidence: Medium · Status: Likely
- File: `tools/core-api-bench/budgets/small.txt:1-6`, `docs/PERF.md` (bảng R-09: "Chưa đo trên runner GitHub"), `.github/workflows/perf-nightly.yml`
- Evidence: comment small.txt "about 5x the p95 measured on a 16-core dev host"; PERF.md nêu smoke chưa đo trên runner 2 vCPU; nightly `timeout-minutes: 90`, thời gian đo 28,6 phút trên máy dev song song seed Large. Smoke `timeout-minutes: 15` (ci.yml) trong khi đo trên máy dev 2 phút 18 giây kể cả build.
- Impact: nguy cơ flake (nếu runner chậm hơn ~5× — không chắc) hoặc ngược lại vẫn lọt regression 3–4×; nightly Standard trên runner 4 vCPU có thể vượt budget "sản phẩm" (budget = spec 8.1, không nới), tạo run đỏ thường trực. `perf-large.yml` comment đã nêu rõ rủi ro tương tự và quy trình (chạy lại trên máy tham chiếu).
- Recommendation: sau vài lần chạy CI thực tế, ghi p95 runner vào PERF.md và hiệu chỉnh `small.txt`; nightly: lưu trend (artifact đã có) và đặt hạn xử lý run đỏ.
- Effort: S · Breaking change: No · Verification: 10 run PR liên tiếp, đếm số lần flake.

### [PERF-07] Ghi có audit `hash_chain` serialized — trần ~200–245 ghi/s/instance (INTENTIONAL, ghi nhận để lập kế hoạch dung lượng)
- Severity: Info · Priority: P3 · Confidence: High · Status: Confirmed (theo PERF.md; chưa tái đo)
- File: `docs/PERF.md` (mục "Hash chain: ghi đồng thời") · Component: core/audit
- Evidence: "Trần ghi khi `hash_chain` bật: khoảng 200–245 ghi có audit mỗi giây ... Khi tắt chain, 600–710/giây (giới hạn bởi pool)". Đã nằm trong DECISIONS (tamper evidence).
- Impact: không đổi theo số pod nếu chain là một chuỗi toàn cục (**suy luận**: cần xác minh chain có khoá toàn cục/advisory lock). Không phải lỗi, vì là trade-off tamper-evidence.
- Recommendation: ghi vào bảng sizing "tải ghi tối đa/hệ thống"; cân nhắc chain theo shard nếu cần > vài trăm ghi/s (chi phí: đổi mô hình xác minh, breaking với verifier hiện có).
- Effort: n/a (tài liệu) · Breaking change: Yes nếu đổi mô hình chain.

### [PERF-08] Số liệu PERF.md có phần lỗi thời so với code hiện tại
- Severity: Low · Priority: P2 · Confidence: Medium · Status: Likely
- File: `docs/PERF.md` (mục argon2: "20 lần đăng nhập đồng thời, heap ~400 MB, sát limit 512Mi"; soak "trước thay đổi bắt buộc Redis")
- Evidence: `password.go:32` giới hạn ≤4 evaluation đồng thời (EXTERNAL-7 4.5) → cảnh báo 400 MB không còn đúng; soak ghi rõ "không có Redis" và build trước nhiều thay đổi lớn (hash chain, human-tx, storage sealing).
- Impact: người lập kế hoạch dung lượng đọc số cũ; các thay đổi gần đây (AccessLog, otel, Redis limiter, idempotency PG store) có thể đổi hồ sơ độ trễ.
- Recommendation: chạy lại soak 1–2 giờ và k6 chuẩn trên `2a0e09e`, thêm ngày/commit vào mỗi bảng số. Xem mục "Đo đạc".
- Effort: S

### [PERF-09] Rate-limit và hot path phụ thuộc Redis (bắt buộc) — độ trễ thêm mỗi request chưa có số đo riêng
- Severity: Low · Priority: P2 · Confidence: Low · Status: Unverified
- File: `go/webkit/serve.go` (`routeLimiter`, `redisLimiter` + fallback PG), `docs/PERF.md` bảng "Có Redis (req/s)"
- Evidence: bảng PERF.md Redis vs PG (count 5.310 vs 2.599 req/s ở 100 VU) cho thấy Redis có lợi; fallback chuỗi redis→pg→memory chống outage. Không thấy số đo độ trễ khi Redis chậm/timeout (thời gian chờ fallback).
- Recommendation: kiểm tra timeout client Redis và circuit-breaking của fallback, đo p99 khi Redis có chủ đích trễ 200 ms (fault injection).
- Effort: S

## 5. Đề xuất điểm hạng mục: **7,7/10** (confidence: Medium; +0,2 vì headroom bundle tốt hơn ước tính ban đầu)
- Đạt: thiết kế hiệu năng DB chín (planner, pool, keyset, SQL budget, connection budget), kiểm soát tài nguyên (argon2, body limit, timeouts, batcher), tầng CI R-09, tài liệu PERF.md rất chi tiết và trung thực về giới hạn, frontend code-split.
- Trừ: không pprof/GOMEMLIMIT (-0,7), nén response không được xử lý/tài liệu hoá (-0,5), gate 200 KB lệch và headroom bundle hẹp (-0,2), CI gate chỉ SQL, không HTTP (-0,6), số đo cũ/chưa tái xác minh trên HEAD (-0,3).
- Điều kiện nâng điểm lên ≥ 8,5: pprof + GOMEMLIMIT; tài liệu/hỗ trợ nén; k6 nightly có ngưỡng; tái đo soak/k6 trên HEAD.

## 6. Chưa xác minh được (pass này)
- Mọi số trong PERF.md trên `2a0e09e`; thời gian khởi động; RSS/goroutine thực tế (binary size và bundle đã đo ở mục Đo đạc).
- ingress-nginx của người dùng có nén không (PERF-03).
- Hash chain có khoá toàn cục không (PERF-07); chi phí AccessLog/otel/RequestID/CSP per-request (chưa có benchmark nào — `BenchmarkM_8_Overhead` là reqvalidate, không phải cả chain).
- Cấp phát từ JSON encode/decode, `reflect` ngoài `build.go` (chỉ kiểm tra startup wiring; runtime request path không thấy reflect nặng trong `reqvalidate`/`httpx` theo grep nhanh, chưa đọc kỹ).
- Hiệu năng jobs workers (concurrency 4, poll 500 ms backoff tới IdleMax, wake qua LISTEN/NOTIFY) chỉ đọc cấu hình, chưa đọc vòng lặp; dispatcher outbox chưa xét sâu.
- Hiệu năng frontend thực tế (LCP/INP) chưa đo; chỉ có bundle size.

## Đo đạc (Measurements)
**Môi trường**: CPU Intel Xeon E5-2696 v4 @ 2,20 GHz (16 luồng), Linux 6.8; Go 1.26.12 linux/amd64 (container `golang:1.26`); Node v24.22.1. Commit `2a0e09e`. Không DB/k6/compose/`routes`. Log: `/tmp/claude-1000/s/543029975273/scratchpad/05-perf/` (bench.txt, webbuild.txt).
**Điều kiện (nhiễu cao)**: máy dùng chung, load average 1 phút trước/sau từng bước: bench 2,20 → 6,28; build binary 5,94 → 11,61; web build 10,76 → 4,98 (15 phút ~10–12). Số đo chỉ là chỉ báo; không dùng làm baseline.

| Benchmark (`-count 5`, 5 lần) | trung bình ns/op | min | max | B/op | allocs/op |
|---|---|---|---|---|---|
| `BenchmarkP_P5_Argon2idVerify` | 5.057.649 (~5,1 ms) | 4.653.135 | 5.420.909 | ~20,0 MB | 35 |
| `M_8_Overhead/POST_users/baseline` | 12.115 | 10.347 | 13.549 | 6.087 | 18 |
| `M_8_Overhead/POST_users/validated` | 58.545 | 54.435 | 61.568 | ~11.400 | 94 |
| `M_8_Overhead/GET_audit_events/baseline` | 11.962 | 11.221 | 12.726 | 5.831 | 16 |
| `M_8_Overhead/GET_audit_events/validated` | 35.770 | 32.752 | 40.235 | 9.386 | 99 |

- Argon2: 5,1 ms/lần ≈ 20 MB/lần khớp PERF.md ("~20 MB mỗi lần verify"); với trần 4 slot, đỉnh ≈ 80 MB. Mỗi verify tốn CPU ~5 ms trên 1 lõi, nên 200 login/s/lõi là trần lý thuyết.
- Validate request (reqvalidate, OpenAPI) thêm ~+46 µs (POST users) và ~+24 µs (GET audit) và +76–83 allocs/request so với baseline: nhỏ so với p50 API 10–15 ms (PERF.md) nhưng là phần cấp phát đáng kể nhất trong 2 bench chain; ~0,3–0,5% độ trễ — không phải bottleneck.
- Binary `cmd/server` (CGO=0, `-trimpath`): **70.505.961 B = 67,2 MiB**; `-ldflags='-s -w'`: **51.179.682 B = 48,8 MiB** (strip giảm 27%). Một lần build mỗi loại, không đo thời gian khởi động.
- Web (`npm run build`, 1 lần, 65 s wall): dist `1,7M`, check:budget **thành công**: index 46,44 + router 40,31 + react 42,21 + i18n 17,72 = **146,69 KB gzip / 152 KB** (headroom 5,31 KB ≈ 3,5%). Build chỉ ghi vào `web/**/dist`; `git status --short` sau cùng chỉ còn `.claude/`, `docs/audit/`, `docs/plans/v2.md` (untracked).
- Giới hạn: không đo startup, RSS, HTTP latency, SQL; không tái đo PERF.md; bench bị nhiễu bởi load 2–12.

