# EXTERNAL-7 mục 4: kết quả kiểm chứng (T2)

Ngoài phạm vi: 4.5 Argon2id, goroutine mail trong `auth/login.go`, idempotency (T1); S3 timeout (R3); giới hạn reporting (R2).
Cây làm việc đã có sẵn bản vá không rõ nguồn cho phần lớn mục 4, không kèm test. T2 đã đọc lại từng chỗ, cột "cách sửa" ghi trạng thái cuối.

| Điểm | Kết luận | Bằng chứng | Cách sửa | Test |
|---|---|---|---|---|
| 4.1a migrate/partitions chịu `statement_timeout` 10 s, không có `lock_timeout` | ĐÚNG | `webkit/cli.go` gọi `Connect` (pool của request) | `App.ddlOptions`: statement_timeout 0, lock_timeout `db.migrate_lock_timeout` (5 s); áp cho `migrate`, `partitions` và cả `migrate.on_start` (`migrateOnStart`). File `NO TRANSACTION` có `CONCURRENTLY` được bỏ lock_timeout (`migrations/concurrent.go`), vì CIC chờ mà không chặn ai; nếu giữ, một pg_dump là đủ để lại index INVALID | `TestT_2_MigrateIgnoresStatementTimeout`, `TestT_2_MigrateLockTimeout` |
| 4.1b `DETACH` không `CONCURRENTLY` | ĐÚNG hiện trạng, cách sửa đề xuất SAI | Postgres từ chối CONCURRENTLY khi có DEFAULT partition; `audit_events_default` giữ theo DECISIONS 2026-12-21 | Bỏ nhánh CONCURRENTLY (luôn lỗi) của bản vá có sẵn. Rút ngắn thời gian khoá: `VACUUM (ANALYZE)` trước DETACH, ngoài khoá. Đo 2,1M event: 4,97 s xuống 0,43-0,54 s. DETACH và DROP chung một transaction, nên lần chạy bị ngắt không để lại bảng mồ côi | `TestT_2_DetachVacuumsFirst`, `TestT_2_RetentionInterruptedRecovers` |
| 4.1c `DELETE` trọn tháng trên `audit_pii` | ĐÚNG | `audit.sql` DeletePIIRange | Xoá theo lát 1 giờ, mỗi lát một transaction. Không dùng `LIMIT n`: index là BRIN nên mỗi lô đọc lại các dòng đã chết | `TestT_2_RetentionInterruptedRecovers` |
| 4.1d `rowLocker` idle in transaction | ĐÚNG MỘT PHẦN | `migrations/locker.go`. Transaction không giữ snapshot nên không chặn CIC; rủi ro thật là `idle_in_transaction_session_timeout` của server giết nó, mất khoá âm thầm | `SET LOCAL` ba timeout = 0 cho khoá, cả `pluginiso/migrate.go`. Không chuyển sang advisory lock (P7: role plugin lấy được khoá đó) | `TestT_2_MigrateLockerSurvivesSessionTimeouts` |
| (phát hiện thêm) hai lần migrate chồng nhau lỗi `tuple concurrently updated` | LỖI THẬT, không có trong review | khoá của goose chỉ bao từng lần chạy; role, GRANT và `plugin_read_apply` nằm ngoài khoá | `App.Migrate` giữ một khoá cho cả lượt (`migrations.Exclusive`, dòng `migrations` trong `core.locks`, kết nối riêng) | `TestT_2_MigrateRunsOneAtATime` |
| 4.2a job chết theo tiến trình được xếp lại vô hạn | ĐÚNG | `jobs.sql` ReclaimExpiredLeases | `failed` khi `attempt >= max_attempts`, có metric, log và thông báo (`ReclaimLeases`; bản vá có sẵn thiếu phần báo) | `TestT_2_PoisonJobStopsAtMaxAttempts` |
| 4.2b thiếu fencing | ĐÚNG | MarkJobSucceeded/Failed/Requeue/ExtendJobLease | Điều kiện `worker_id` và `attempt` | `TestT_2_StaleWorkerCannotFinishJob` |
| 4.2c job đã huỷ vẫn báo thành công | ĐÚNG | `jobs.go` bỏ qua số dòng cập nhật | Chỉ báo khi cập nhật được dòng; heartbeat thấy mất lease thì huỷ ctx của handler | `TestT_2_CancelledJobNotReportedSucceeded` |
| 4.2d đánh dấu delivery bằng ctx đã huỷ | ĐÚNG | `DispatchEventsOnce`, `dispatchBatch` | `WithoutCancel` + hạn 10 s | `TestT_2_DeliveryMarkedDuringShutdown` |
| 4.6b forwarder N+1, quét mọi partition | ĐÚNG | `forward.go` GetEvent theo id | `EventsForForward`: một câu cho cả lô, có `occurred_at` để cắt partition | `TestT_2_ForwardBatchOneQuery` |
| 4.6d LISTEN chết ngầm | ĐÚNG với jobs; MỘT PHẦN với plugin | jobs không có kiểm tra; plugin vẫn Refresh theo TTL 30 s nên gate đúng, chỉ chậm. pgx có TCP keepalive 5 phút, cần khoảng 50 phút để phát hiện | `pglisten.Wait` dùng chung: hết 25 s (plugin: 30 s) im lặng thì `Ping` hạn 5 s, lỗi thì nối lại | `TestT_2_ListenDetectsDeadConnection` (proxy TCP nuốt gói) |
| 4.6h retention của jobs: một DELETE lớn, nuốt lỗi | ĐÚNG | `jobs.go` RunRetention | Theo lô 5000, lỗi từng bảng được log và trả về | `TestT_2_RetentionBatchesAndReportsErrors` |
| 4.3a hook của ConfigMap và Secret plugin; mật khẩu mới ở mỗi lần sync Argo CD | ĐÚNG với Argo CD, SAI với Flux | `lookup` rỗng dưới `helm template`; Flux dùng Helm SDK nối cluster nên lookup có dữ liệu. Cách sửa đề xuất (bỏ hook, cũng là bản vá có sẵn trong cây) SAI: Job migrate chạy pre-install nên lần cài đầu không có ConfigMap/Secret để mount | Pod và CronJob dùng ConfigMap thường `<fullname>-app-config`; Job dùng bản sao dạng hook. Secret plugin chỉ render khi còn thiếu mật khẩu (giữ mật khẩu cũ khi thêm id) và chart từ chối render khi không đọc được cluster | `deploy/helm/check-chart.sh` (bước CI mới); thử trên API server thật, xem dưới |
| 4.3b `/tmp` 64Mi | ĐÚNG | idempotency và `s3.go` mỗi nơi spool một file | `tmp.*`: tính từ config, công thức ở runbook mục 2.6 (mặc định 192Mi, s3 768Mi) | `check-chart.sh` |
| 4.3c 502 khi rolling, SIGKILL | ĐÚNG | một hạn 30 s chung, grace 30 s; `pool.Close` và otel không có hạn | `server.shutdown_delay` (readyz 503, vẫn phục vụ), hạn riêng từng bước, cắt stream quá hạn, `App.Close` tối đa 5 s; grace >= delay + 45 do chart kiểm. Bỏ `preStop.sleep` của bản vá có sẵn (cần k8s 1.30, chart cho 1.26). Tổng tối đa 50 s trong grace 60 s | `TestT_2_ShutdownDrainsThenCuts`, `check-chart.sh` |
| 4.3d `tamper_evidence: none` nhưng bắt buộc Secret HMAC | CHẤP NHẬN | người dùng đã chọn `none`; `pii_digest` vẫn dùng khoá HMAC, và bật chain sau này cần khoá ổn định | không đổi | - |
| 4.4 SMTP treo giữ worker, rò FD | ĐÚNG | `mail.go` chỉ đặt deadline khi ctx có; `Quit` không đóng socket khi server không trả lời | Hạn = min(ctx, 30 s), huỷ ctx thì thoát ngay, luôn đóng kết nối | `TestT_2_SMTPHangingServer` |
| 4.6a khoá đơn `audit_chain_head` | ĐÚNG khi `hash_chain`, KHÔNG xảy ra ở mặc định | `audit.go` chỉ khoá khi TamperEvidence; mặc định chart `none` đi `InsertPlainEvent` | không đổi, xem Phương án 1 | - |
| 4.6c truy vấn audit thiếu `scope_module` | ĐÚNG, nặng hơn mô tả | không chỉ trượt index: người có quyền trên `inv.customer` đọc được sự kiện của module khác cùng kind và id | lọc theo {module, kind} ở quyền và ở truy vấn | `TestT_2_ScopedReadKeepsModulesApart` |
| 4.6e MemoryLimiter không có trần | ĐÚNG | `ratelimit.go` | trần 50.000 khoá, bỏ khoá hết hạn trước, rồi nửa cũ hơn | `TestT_2_MemoryLimiterBounded` |
| 4.6f breaker, rate limit, trần báo cáo tính theo pod | ĐÚNG hiện trạng, là thiết kế | `plugins.go` (20 lỗi/60 s mỗi pod), `reporting.go` MaxConcurrent 8 mỗi pod | không đổi, xem Phương án 2, 3 | - |
| 4.6g digest tuần nạp toàn bộ vào RAM | ĐÚNG | `RunWeeklyDigest`. Bản vá có sẵn phân trang toàn bảng nhưng vẫn gom không giới hạn cho một user, và một user lỗi làm dừng cả đợt | mỗi user một transaction, tối đa 100 dòng và "... and N more", lỗi được gộp lại | `TestT_2_DigestBoundedAndIsolated` |
| 4.7a `make lint` không bắt gofmt | ĐÚNG | dash: `read: arg count` trả 2, đảo thành 0 | `read -r _` | chạy Makefile cũ và mới trên bản sao, xem dưới |
| 4.7b `check-gen-api` trả 0 khi model cũ | ĐÚNG với models; SAI với server (nhánh cuối vẫn báo lỗi) | `Makefile:19` dùng `;` | `set -e` và `&&` | như trên |
| 4.7c tag ảnh 7 ký tự, Trivy/SBOM dùng 40 | ĐÚNG | `ci.yml` metadata-action | `format=long`. Vòng chờ DAST/contract nay lỗi khi app không lên | `actionlint` sạch; workflow chưa chạy thật |

## Bằng chứng chạy tay
- **Helm trên API server thật** (k3s v1.30.6 trong docker, không có kubelet; trạng thái Job được đánh dấu xong bằng tay):
  - `helm install --create-namespace`: lúc Job xuất hiện đã có `w-webkit-config`, Secret plugin và ServiceAccount.
  - `helm upgrade`: Secret plugin cùng uid và dữ liệu. Thêm id `crm`: mật khẩu inventory không đổi, có thêm khoá mới.
  - `--dry-run=client` bị từ chối với thông báo rõ; `--dry-run=server` chạy được.
  - Chưa thử: pod chạy thật, Argo CD thật, `helm rollback`.
- **Makefile cũ / mới** (mã thoát): file chưa gofmt 0 / 2; models cũ 0 / 2; server cũ 2 / 2; đầu vào tốt 0 / 0.
- **Thử bỏ từng bản vá:** mọi test `TestT_2_*` nhắm tới đều đỏ ở đúng phần kiểm. Riêng `TestT_2_MigrateLockTimeout` khi bỏ `lock_timeout` thì treo tới hết hạn của `go test`, không dừng ở một assertion. `TestT_2_ForwardBatchOneQuery` chưa thử bằng cách này. `check-chart.sh` đỏ với cả 5 biến thể hỏng.

## Giới hạn còn lại
- Thêm id plugin: hook xoá rồi tạo lại Secret. Nếu `helm` chết giữa hai bước đó, lần sau sinh mật khẩu mới và Job migrate đặt lại cho role; pod cũ mất kết nối DB plugin tới khi rollout.
- Delivery và `UpdateJobProgress`/`SetJobResult` không có fencing: delivery là at-least-once, người nhận khử trùng theo event id.
- Digest và thông báo mail dùng chung hàng đợi job; một SMTP chậm (dưới 30 s) vẫn làm chậm worker.

## Phương án chờ quyết định
1. **Chain head** (chỉ khi bật `hash_chain`; trần đo được 200-245 ghi/s, docs/PERF.md): (a) giữ nguyên, (b) chia K chuỗi theo hash của module, verify từng chuỗi, (c) ghi event không hash rồi một worker nối chuỗi trễ vài giây, đổi lại có cửa sổ chưa được bảo vệ. Đề xuất (a) cho tới khi có nơi triển khai cần hơn 200 ghi/s.
2. **Breaker theo pod:** N pod cần tới N lần số lỗi trước khi mọi pod trip, nhưng trip đầu tiên đã ghi `state = tripped` vào DB và tắt plugin trên cả cụm. Trường hợp xấu nhất là N x 19 lỗi/phút không trip. Phương án: cộng dồn bằng một UPSERT mỗi pod mỗi 10 s vào `core.rate_limits` (đã có cơ chế gộp của bulk-read). Đề xuất làm nếu chạy từ 5 pod.
3. **Trần truy vấn báo cáo theo pod:** 8 mỗi pod. Phương án: chia trần cho `db.expected_replicas`, hoặc dùng advisory lock làm semaphore toàn cụm. Trần thật hiện nay là pool DB (`max_conns` 10 mỗi pod, có kiểm ngân sách kết nối lúc khởi động).
4. **Rate limit API thường theo pod:** giới hạn thực là N x `api_per_minute`. Đã có `rate_limit_store: postgres` cho các route nhạy cảm; đưa cả route thường vào tốn một UPSERT mỗi request. Đề xuất giữ.
