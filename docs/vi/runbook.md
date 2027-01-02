# Runbook vận hành webkit

Tham chiếu: spec mục 3.11, 9.4, 9.5. Mọi lệnh dưới đây dùng binary của image (`/webkit <lệnh>`).

## 1. Thành phần và cổng
| Cổng | Dùng cho | Ai vào được |
|---|---|---|
| 8080 (`http`) | `/api/v1`, SPA, `/healthz`, `/api/docs` | Ingress |
| 9090 (`ops`) | `/metrics`, `/readyz`, `/healthz` | Chỉ Prometheus + kubelet (NetworkPolicy); Ingress không route tới |

Lệnh CLI: `serve` (mặc định), `migrate`, `partitions [--drop]`, `create-admin EMAIL [TÊN]` (hoặc `--name TÊN`), `reset-mfa EMAIL`, `anonymize-copy --confirm-database=TÊN_DB [--allow-quarantine-left]`, `maintenance on|off|status`, `audit-verify [--json] [--anchor SEQ:HASH] [--legacy-before SEQ] [--first-seq SEQ] [--accept-gap PREV:NEXT] [--accept-unchained N]` ([kiểm chuỗi hash audit](guides/audit-hash-chain.md#kiểm-chuỗi), chỉ đọc), `budget [--offline] [--json]` (kế hoạch kết nối, [mục 10.1](#kiểm-ngân-sách-kết-nối-trước-khi-triển-khai)), `routes`.
Đổi cổng ops bằng `WEBKIT_SERVER_OPS_ADDR` (`-` = gộp vào cổng chính, chỉ dùng khi dev).

**Chế độ bảo trì (`core.maintenance`):** khi bật, mọi request ghi trả 503 `is_maintenance: true`, trừ super admin đã đăng nhập. Request đọc (GET, HEAD, dataset query) **không** bị chặn, kể cả của user thường đang có phiên. Chỉ super admin đăng nhập được trong lúc bảo trì. Các bước đăng nhập và đăng xuất được middleware cho qua để super admin chưa có phiên đăng nhập được: `POST /auth/sessions`, `POST /auth/sessions/current:verifyMfa|enrollMfa|confirmMfa|webauthnChallenge`, `DELETE /auth/sessions/current`, `POST /auth/sso/{id}/backchannel-logout`. Danh sách so khớp đúng method và path đã escape, phân biệt hoa thường. Cách viết khác (mã hoá `%xx`, chữ hoa, `//`) không được miễn. Sau khi mật khẩu đúng, user không phải super admin nhận 503 `is_maintenance`. Sai mật khẩu vẫn trả 401 như thường, nên câu trả lời không lộ ai là super admin. User bị từ chối không được tạo phiên, không ghi `login_events`, `last_login_at` hay MFA factor. Các bước MFA kiểm cùng quy tắc. SSO callback (`GET /auth/sso/{id}/callback`) cũng chỉ cho super admin: user khác về `/login?error=unavailable`, không tạo tài khoản JIT, không tạo phiên hay liên kết danh tính. Mọi đường `/auth` khác vẫn bị chặn: đặt lại mật khẩu, lời mời, đổi email, reauthenticate, xác nhận liên kết SSO, machine enrollment/renewal.
- Bật, tắt hoặc xem trạng thái mà không cần API: `webkit maintenance on|off|status`. Lệnh ghi thẳng vào DB bằng `WEBKIT_DB_URL`, tăng phiên bản settings và ghi audit `settings.update` (actor system, reason `cli: maintenance on|off (os_user=… host=…)` ghi user hệ điều hành và host chạy lệnh). Không có audit thì lệnh dừng và không đổi gì. Lệnh giữ nguyên thông điệp bảo trì. Instance đang chạy thấy thay đổi sau tối đa 5 giây (TTL cache settings). Lệnh exit khác 0 khi sai tham số, DB không kết nối được hoặc login DB không đủ quyền ghi.

## 2. Triển khai và rollback
1. Argo CD áp values; Helm hook `pre-install,pre-upgrade` chạy Job `migrate` (role DDL, `WEBKIT_DB_MIGRATE_URL`). Chỉ migration mở rộng trong bản minor (spec 7).
2. Deployment rolling `maxUnavailable: 0`, tối thiểu 2 replica, PDB `minAvailable: 1`.
3. Rollback: đưa `image.tag` về bản trước (`helm rollback` hoặc đổi tag); schema được giữ nguyên. Không chạy `goose down` trên production. Phạm vi hỗ trợ và giới hạn: mục 2.0b.
4. Dừng êm: sau SIGTERM, `/readyz` trả 503 nhưng pod vẫn phục vụ thêm `server.shutdown_delay` (Helm `shutdownDelaySeconds`, 5 s) để Service và ingress kịp bỏ pod. Sau đó: chờ request tối đa 15 s (quá hạn thì cắt), worker và chờ đóng pool plugin dùng chung 15 s (nếu worker để lại dưới 5 s thì pool plugin được đóng cùng pool chính), rồi ghi bộ đếm, đóng pool, đóng trace (mỗi bước tối đa 5 s). `terminationGracePeriodSeconds` (60) phải >= `shutdownDelaySeconds` + 45, chart tự kiểm.
5. Migration chạy không có `statement_timeout`; DDL chờ khoá tối đa `db.migrate_lock_timeout` (5 s) rồi lỗi, Job tự chạy lại (`backoffLimit` 3). Giới hạn duy nhất là `migrate.activeDeadlineSeconds` (1800). Bản có migration dài thì tăng cả `helm upgrade --timeout` (mặc định 5 phút). Job bị giết giữa `CREATE INDEX CONCURRENTLY` để lại index INVALID: `DROP INDEX CONCURRENTLY` rồi chạy lại.
6. `/tmp` của pod app chứa file spool của upload; vượt `sizeLimit` thì kubelet **đuổi pod**. Chart tính từ config (MiB):
   - `storage.backend: db`: `16 + tmp.concurrentUploads × (upload_max_mb + 1)`. Mặc định 16 + 16 × 11 = 192.
   - `storage.backend: s3`: cộng thêm `tmp.concurrentUploads × (upload_max_mb + 1)` (file spool thứ hai của mỗi upload) và `jobs.concurrency × storage.max_object_mb` (job ghi object). Mặc định 768.
   - `tmp.concurrentUploads` là số upload cùng lúc trên **một** pod (16). App không chặn vượt số này: tải cao hơn thì tăng nó, hoặc đặt thẳng `tmp.sizeLimit`.

### 2.0b Nâng cấp, rollback và nhiều replica
Nội dung dưới đây do test chạy trong CI kiểm (tên test ghi cạnh từng điểm); chỗ nào chưa kiểm thì nói rõ.

**Nâng cấp.** Đường được cam kết là từ schema tại tag `v1.0.0` lên bản hiện tại. Test nâng cấp (`go/internal/platform/pluginiso/schema_upgrade_test.go`) bắt đầu từ một schema cũ hơn tag này, chưa có plugin (mọi migration trước `202612201000_plugins.sql`; chưa từng phát hành): nó dựng schema đó, ghi người dùng, nhóm, thành viên, cấu hình hệ thống, rồi thêm plugin với ba tình huống duyệt (đủ, một phần, đang chờ duyệt), nâng lên bản hiện tại và kiểm: dữ liệu, các dòng `core.plugins` (bản duyệt, trạng thái, hash), `core.plugin_grants` và quyền của role plugin trên `core_api` giữ nguyên; chạy lại lần hai không đổi gì. Bản duyệt plugin không bị mất khi nâng cấp. Chưa kiểm: dữ liệu cỡ production, schema riêng của plugin (migration của plugin chạy bằng role plugin, được kiểm ở test của `pluginiso`).

**Rollback được hỗ trợ.** Chỉ rollback **image** (`helm rollback`, hoặc đặt lại `image.tag`), khi bản mới chỉ có migration mở rộng (`docs/vi/COMPATIBILITY.md`, "Thế nào là thay đổi phá vỡ"). Schema ở lại bản mới. Job `migrate` của bản cũ (hook `pre-upgrade` của `helm rollback`) thấy database đã đi trước nó và không làm gì, không lỗi, không đổi dữ liệu, bản duyệt hay quyền (test nâng cấp, bước cuối).

**Điều kiện quay về v1.0.0 khi dùng `machine_tx` (thử nghiệm).** Migration `202612291601` giữ cột cũ nhưng runner có ID hoàn toàn mới được cấp trên bản mới không có service account và owner mà v1.0.0 cần. Rollback image giữ nguyên dữ liệu này. Bảng dưới là kỳ vọng khi diễn tập với credential còn hiệu lực, đủ quyền và plugin đang active. Script rolling-upgrade kiểm cả hai hàng và chạy thêm một lượt trên database thử riêng với công tắc đăng ký của fixture đang tắt. Công tắc đó là mã của fixture thử, không kiểm cách ứng dụng của bạn tạm dừng đăng ký.

| Thời điểm cấp | Trước migration | Chạy song song sau migration | Chỉ còn v1.0.0 sau rollback |
|---|---|---|---|
| Trên v1.0.0, còn liên kết cũ hợp lệ | Bản cũ nhận | Cả hai bản nhận | Bản cũ nhận |
| ID mới trên bản mới, chỉ tạo trong môi trường thử riêng | Chưa có | Bản mới nhận, bản cũ từ chối | Bản cũ từ chối |

1. **Trước migration**, chủ plugin tạm dừng mọi đường đăng ký mới và đăng ký lại gọi `Machines.CreateEnrollmentInTx` trên mọi replica, kể cả tác vụ nền. Dùng cơ chế kiểm soát của ứng dụng, chờ giao dịch đang chạy kết thúc và giữ khả năng thu hồi. Không tắt plugin hoặc rút grant để thay thế vì thao tác đó có thể thu hồi credential. Nếu không kiểm soát được các đường cấp, dừng triển khai.
2. **Trong cửa sổ rollback**, người trực đối chiếu tập ID theo plugin với mốc trước migration và kiểm nhật ký cấp thành công, gồm cả đăng ký lại. Kiểm lại trước khi chuyển traffic hoặc quay lui. Không chỉ so tổng số, không ghi token vào biên bản. Nếu có lần cấp mới hoặc thiếu bằng chứng, không quay về tag. Giữ traffic runner trên bản tương thích và triển khai bản vá tiến.
3. **Kết thúc**, nếu quay lui, giữ tạm dừng đến khi kiểm tra runner cũ trên toàn bộ pod cũ và xác nhận đường cấp hoạt động với schema mới trong môi trường thử. Nếu đi tiếp, loại hết pod cũ và đóng cửa sổ quay về v1.0.0. Chỉ người phụ trách phát hành cùng chủ plugin mới cho mở lại sau khi ghi nhận phiên bản, kết quả đối chiếu và quyết định.

**Kiểm tra binary cũ trên schema mới.** Chạy `tools/contract/rolling-upgrade.sh` từ gốc repo với lịch sử Git đầy đủ, Go theo go.mod, Docker, Bash, jq, curl, OpenSSL và hai cổng trống 18081, 18082. Job CI `rolling-upgrade` dùng cùng lệnh.

Mốc so sánh là tag phát hành mới nhất, hiện là `v1.1.0`; gắn tag mới thì đổi `baseline` sang tag đó. `ROLLING_BASELINE` ghi đè tạm thời. Script so version migration core mới nhất của mốc với của cây mã: `migrate` cũ phải tới version của mốc, `migrate` mới tới version của cây mã, rollback không đổi schema. Khi không có migration core mới, hai pod chạy chung schema của mốc. Khi đổi mốc, bảo đảm `tools/contract/testdata/rolling-server` (lõi, inventory và một plugin fixture có một route máy, một job) biên dịch được trên mốc: script chép thư mục này vào cây mã cũ.

Script tạo PostgreSQL 16 và Redis 7.2 tạm, tách role migrate và app theo `deploy/db-roles.sql`, chạy cả hai server với TLS trực tiếp và CA máy, rồi kiểm:

- Nhóm: hai bản đọc được nhóm do nhau tạo.
- Request máy với credential đã cấp trước migration (mTLS và token runner): bản cũ trước và sau khi migrate, bản mới, và bản cũ sau rollback.
- Job: pod cũ bị kill giữa chừng thì pod mới nhận lại lease; lease đang sống không bị pod khác lấy; 40 job với hai pod chạy đúng một lần.
- `Idempotency-Key` trên route trả secret (tạo token service account): key dùng lần đầu ở pod mới thì retry ở pod nào cũng không tạo token thứ hai. Key dùng lần đầu ở pod cũ (mốc không có `NoReplayStore`) thì retry có thể chạy lại và tạo token mới, nhưng không trả lại token đầu.
- Rollback image: chỉ chạy lại server cũ trên schema mới.

Kết quả chỉ áp dụng cho cặp bản này và các luồng trên. Chưa kiểm lưu lượng trong lúc DDL, các API khác hay dữ liệu riêng của plugin.

**Lint expand-only.** `go test ./go/internal/migrations` từ chối phần Up của migration `core` mới nếu có: xoá bảng, schema, cột hoặc ràng buộc; đổi tên; đổi kiểu cột; `SET NOT NULL` không backfill; `ADD COLUMN NOT NULL` không `DEFAULT`; `TRUNCATE`; `DELETE` không `WHERE`; `DROP` hàm hoặc view của `core_api`. Các file trong `expand_baseline.txt` được miễn và danh sách này không thêm được. Ngoại lệ có chủ đích: dòng đầu file là `-- expand-exception: <lý do>`, cần chủ repo duyệt (CODEOWNERS), và bản có migration đó không rollback bằng image. Lint không thấy ràng buộc hay unique index mới mà binary cũ có thể vi phạm: tự kiểm phần đó.

**Không hỗ trợ.**
- `goose down` (hay file `-- +goose Down`) trên database đã phát hành: các file Down chỉ để dev; không được kiểm, không có cam kết, và webkit không viết Down mới cho migration đã phát hành. Cần quay về trạng thái cũ thì khôi phục từ bản sao lưu hoặc PITR (mục 8).
- Rollback image qua bản có migration **không** chỉ mở rộng (xoá/đổi bảng, cột trong `core`): dùng khôi phục dữ liệu, không rollback image. Bản MINOR không được chứa loại migration này.
- Với các cặp bản khác, cần kiểm riêng. Các migration từ bản 1.0 đến nay chỉ thêm bảng, cột, hàm, view và đổi index (có bỏ vài index, ví dụ `users_name_last_idx` ở `202612281300`: bản cũ vẫn chạy nhưng truy vấn danh bạ chậm hơn), và `202612251200_reports_core` chép dashboard sang lõi: dashboard sửa sau nâng cấp không quay lại plugin `reports` cũ (mục 2.1d). Đọc danh sách migration giữa hai bản trước khi rollback.

**Nhiều replica trên một database** (mọi điểm dưới đây có test, trong `go/webkit/replicas_test.go` và `go/internal/platform/workspace/shared_volume_test.go`):
- *Migrate đồng thời*: hai migrator (Job và pod có `migrate.on_start`, hay Job chạy lại) lấy cùng khoá dòng `core.locks`; chỉ một chạy, bên kia chờ rồi thấy mọi thứ đã áp. Lỗi đã sửa ở đây: migrator chờ khoá giữ một câu lệnh có snapshot, còn `CREATE INDEX CONCURRENTLY` của migrator đang giữ khoá chờ mọi snapshot cũ kết thúc, nên cả hai treo tới hạn Job (Postgres không thấy vòng chờ vì là hai session). Nay bên chờ thử khoá theo từng lần ngắn (`lock_timeout` 200 ms) và không giữ snapshot cũ.
- *Trạng thái plugin giữa các pod*: đổi trạng thái ở một pod tới pod khác qua `LISTEN webkit_plugins` (không phải TTL 30 s; test đặt TTL một giờ). Khởi động đồng thời chỉ ghi và audit duyệt một lần.
- *Plugin thiếu trên một pod* (rolling update, hoặc rollback sang bản không có plugin): pod thiếu plugin đánh dấu dòng `core.plugins` của nó là `missing` cho cả cụm, giữ nguyên dòng và bản duyệt. Pod còn plugin vẫn coi nó chạy (trạng thái theo kiểm tra khi khởi động của chính pod đó); pod thiếu báo `missing`. Pod bản mới khởi động lại thì dòng về `active`. Lưu ý: trong lúc dòng ở `missing`, hàm DB `core.plugin_may_read` (định nghĩa ở `202612281000`) chỉ cho đọc các view danh bạ với dòng không `active`, nên một plugin đọc view thống kê qua `core_api` bị từ chối ở phía DB cho tới khi một pod bản mới khởi động lại. Rolling update xong thì hết; rollback sang bản thiếu plugin thì dòng giữ `missing` cho tới khi nâng lại.
- *Job và event mà pod không đăng ký* (rolling update thêm loại job hay subscription mới, plugin thiếu trên một pod, rollback image): pod nhận phải job hay delivery mà bản build của nó không có handler thì trả lại hàng đợi (bounce), không tốn lượt thử. Việc đó tới hạn lại sau 30 s, càng bounce lâu thì càng giãn (tối đa 5 phút, có jitter), để pod có handler nhận nó ở các lượt poll sau. Thứ tự FIFO giữa các pod không được giữ cho việc bị bounce. Mỗi lần bounce trả lại dòng đã nhận cùng tối đa 500 dòng tới hạn khác cùng tên job (hay cùng subscription) trong một transaction, và dòng bị bounce không phát wake-up `webkit_jobs`/`webkit_events` (nó chưa tới hạn trong 30 s), nên backlog lớn chỉ tốn vài transaction và không đánh thức worker rảnh. Pod bounce ghi cảnh báo `queued jobs left for another replica` (khoá `job`, `count`) hoặc `event deliveries left for another replica` (khoá `subscription`, `count`), mỗi tên tối đa một lần mỗi 10 phút. Mỗi lần bounce cập nhật dòng job nên `ETag` đổi: `:cancel` kèm `If-Match` cho job đang bounce có thể nhận `etag_mismatch`, khi đó `GET` lại rồi thử lại. Cột `unregistered_since` ghi lần bounce đầu và được xoá khi một pod bắt đầu chạy việc đó. Việc bị bounce liên tục quá `jobs.unregistered_fail_after` (mặc định 24h, tối thiểu 1h) mà không pod nào chạy (loại job đã bỏ ở bản sau, subscription của plugin đã gỡ còn dòng trong `core.event_subscriptions`, tên gõ sai khi `Enqueue`: hàm này không kiểm tên) bị chuyển sang `failed` với mã `unregistered_job` (job, log `job failed: no worker registered its handler`) hoặc `unregistered_subscription` (delivery). Ngoại lệ: việc của plugin còn dòng trong `core.plugins` (đã cài, chỉ bị tắt hay thiếu trên một số pod; job theo cột `module`, delivery theo phần trước dấu chấm đầu tiên của tên subscription) thì tiếp tục bounce, không bị fail. Trước đó nó làm tăng `webkit_job_queue_oldest_seconds`. Rolling update hay rollback kéo dài hơn giá trị này thì tăng nó lên trước. Dọn sớm hơn: huỷ job qua API. Với delivery kẹt của plugin đã gỡ hẳn, chạy `UPDATE core.event_deliveries SET status='failed', last_error='unregistered_subscription' WHERE subscription='<tên>' AND status='pending';` rồi `DELETE FROM core.event_subscriptions WHERE subscription='<tên>';` để event mới không tạo thêm delivery. Retention xoá event khi không còn delivery `pending`/`running`. Test: `go/internal/core/jobs/unknown_work_test.go`.
- *Workspace trên volume dùng chung*: mặc định `plugins.workspace.dir` nằm trong `/tmp` của từng pod nên không chia sẻ gì. Nếu gắn một volume dùng chung (RWX) cho nhiều pod cùng `plugins.workspace.deployment`, các pod chấp nhận file đánh dấu của nhau và **dùng chung thư mục plugin**: một lần dọn hay xoá của pod này (plugin bị tắt ở đó, hoặc pod chạy bản build không có plugin đó) xoá file mà pod kia đang dùng. Khuyến nghị: **một volume cho mỗi pod** (emptyDir, hay PVC theo pod của StatefulSet). Quota tính theo từng pod, không theo cả volume.

### 2.0 Cài lần đầu
1. Tạo database rỗng `webkit`, rồi tạo hai login ít quyền bằng `deploy/db-roles.sql` (chạy một lần bằng superuser). `WEBKIT_DB_MIGRATE_URL` dùng `webkit_migrate` (DDL), `WEBKIT_DB_URL` dùng `webkit_login` (chỉ đọc/ghi dữ liệu, không sửa hay xoá được audit). Script cũng cho `webkit_login` chuyển sang role `webkit_privacy` (không kế thừa quyền) để chạy job ẩn danh audit khi không đặt `WEBKIT_DB_PRIVACY_URL`; database cài bằng bản script cũ thì DBA chạy `GRANT webkit_privacy TO webkit_login WITH INHERIT FALSE, SET TRUE;`. Không cho app chạy bằng superuser.
2. Production bắt buộc `sslmode=verify-full`. Nếu Postgres dùng CA riêng (CloudNativePG: Secret `<cluster>-ca`, khoá `ca.crt`; RDS: bundle của AWS), gắn CA bằng `extraVolumes`/`extraVolumeMounts` và thêm `&sslrootcert=/etc/webkit-db-ca/ca.crt` vào cả hai URL (mẫu trong `values.yaml`). Secret CA phải có trước `helm install` vì Job migrate là hook.
3. Redis là bắt buộc: đặt `WEBKIT_REDIS_URL` (`rediss://`) trong `webkit-secrets` và sửa `networkPolicy.egress.redis` cho đúng máy chủ (docs/vi/guides/redis.md).
4. Tạo `webkit-secrets` và `webkit-migrate-secrets`, `helm install ... --wait`, rồi tạo quản trị viên: `kubectl exec deploy/<release> -- /webkit create-admin EMAIL`.

### 2.0c Cảnh báo cấu hình lúc khởi động
`config.strict` mặc định `true`: app từ chối khởi động với lỗi `invalid config: ...` khi cấu hình có thứ nó bỏ qua: key lạ trong `webkit.yaml` hoặc biến `WEBKIT_*` lạ (thường là gõ sai, xem gợi ý `did you mean`), giá trị không đúng kiểu, key không có tác dụng, hoặc khoá page token quá ngắn (mục 2.2). Lỗi liệt kê mọi key kèm dòng `webkit.yaml` hoặc tên env, đánh dấu `(config.strict)`, không in giá trị. Key của riêng dự án đặt dưới `modules.<name>` để không bị coi là lạ; nếu vẫn ồn thì đặt `config.warn_unknown: false` (khi đó key lạ không được kiểm, kể cả ở chế độ strict).

Đường lùi tạm thời trong giai đoạn chuyển: `config.strict: false` (env `WEBKIT_CONFIG_STRICT=false`) chỉ ghi log `WARN` bắt đầu bằng `config <key>:` và app vẫn khởi động (trừ khoá page token ngắn ở production, mục 2.2). Dùng nó để triển khai trong lúc sửa cấu hình, rồi bỏ đi; sau mỗi lần triển khai với `false`, rà các dòng này.

Dòng `config audit.tamper_evidence: ...` là lời nhắc: production đang chạy không có chuỗi hash audit vì chưa ai chọn. `config.strict` không biến nó thành lỗi. Cách chọn: [chuỗi hash audit](guides/audit-hash-chain.md).

### 2.1 Nâng cấp lên bản có Secret migrate riêng
1. Trước `helm upgrade`, tạo Secret `webkit-migrate-secrets` (đổi tên bằng `secrets.migrateSecret`) chỉ có khoá `WEBKIT_DB_MIGRATE_URL` (URL role DDL): `kubectl -n <ns> create secret generic webkit-migrate-secrets --from-literal=WEBKIT_DB_MIGRATE_URL='postgres://...'`. Thiếu Secret này thì Job migrate không chạy được.
2. Chạy `helm upgrade`. Chỉ Job migrate và CronJob partitions mount Secret này; pod app không dùng `envFrom` và không thấy URL migrate.
3. Sau khi rollout xong, xoá khoá `WEBKIT_DB_MIGRATE_URL` khỏi Secret `webkit-secrets` cũ.
4. Khoá mã hoá payload job: đặt `WEBKIT_KEYS_JOB_SEAL` (dạng `1:<base64 32 byte>`, thêm vào `secrets.appKeys` nếu dùng danh sách tuỳ chỉnh). Nếu không đặt, app dẫn xuất bằng HKDF từ `WEBKIT_KEYS_TOTP` với nhãn `job-seal`: khoá TOTP không bao giờ mã hoá trực tiếp payload job, nhưng xoay TOTP cũng xoay khoá job. Job email xếp hàng trước nâng cấp (mã hoá trực tiếp bằng TOTP) vẫn mở được.
5. Production bắt buộc `WEBKIT_KEYS_PAGE_TOKEN` (thiếu thì app từ chối khởi động).
6. Chuỗi hash audit (khi `audit.tamper_evidence: hash_chain`): từ migration `202612111300` mỗi sự kiện mới trong chuỗi có `event_hash` là HMAC bằng `WEBKIT_KEYS_AUDIT_HMAC`, phủ các cột của sự kiện trừ `id`; sự kiện đã vào chuỗi trước đó vẫn kiểm theo SHA-256 cũ. Không thay khoá này một mình: khi xoay, giữ khoá cũ trong `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` ([xoay khoá](guides/audit-hash-chain.md#xoay-khoá)). Kiểm chuỗi bằng `webkit audit-verify` hoặc CronJob `auditVerify` ([kiểm chuỗi](guides/audit-hash-chain.md#kiểm-chuỗi)). Lưu `next_anchor` của mỗi lần kiểm ra SIEM hoặc kho object lock và truyền lại bằng `--anchor`, để phát hiện việc sửa cả đuôi chuỗi lẫn bảng đầu chuỗi.
7. SMTP: mật khẩu chỉ ở `WEBKIT_SMTP_URL`. Nếu `core.smtp` (host, port hoặc username) khác URL này thì app gửi không xác thực, không dùng mật khẩu env. Muốn đổi máy chủ SMTP có xác thực, đổi `WEBKIT_SMTP_URL` rồi để `core.smtp.host` rỗng hoặc trùng.

### 2.1b Plugin: login role riêng cho từng plugin
Mỗi plugin biên dịch vào image đăng nhập Postgres bằng role riêng `webkit_plugin_<id>`, có pool riêng và không có quyền gì trên `core.*`. Chi tiết mô hình ở docs/vi/guides/plugin-isolation.md.
1. **Role migrate cần `CREATEROLE`** và là chủ (owner) của database; **không cần superuser** (đã kiểm trên PG16). Lý do: Job migrate tạo và cập nhật role, đặt mật khẩu, cấp quyền trên `core_api`, và giao quyền sở hữu object trong schema `<id>` cho role plugin. Ví dụ: `ALTER ROLE webkit_migrate CREATEROLE; ALTER DATABASE webkit OWNER TO webkit_migrate;`. Pod app vẫn không có DDL và không bao giờ tạo role. Trên PG16+, role migrate tự thành thành viên (INHERIT, SET) của role plugin để migration sau còn ALTER được bảng của plugin. Chiều ngược lại không có: role plugin không là thành viên của role nào.
   - **Role plugin đã có sẵn** (do DBA hoặc role migrate cũ tạo): trên PG16+, `CREATEROLE` chỉ quản lý được role mà nó có ADMIN OPTION. Job migrate dừng và in đúng lệnh cần chạy một lần bằng superuser: `GRANT webkit_plugin_<id> TO <role migrate> WITH ADMIN OPTION;`.
   - Role migrate không phải superuser thì không đặt lại `SUPERUSER/REPLICATION/BYPASSRLS/CREATEDB` (PG từ chối cả khi chỉ bỏ); bước tự kiểm (mục 5) vẫn làm Job lỗi nếu role plugin có một trong các thuộc tính đó.
   - Lúc giao object cho role plugin, Job cấp tạm `CREATE` trên schema `<id>` và thu hồi trước khi commit (cùng transaction), nên role plugin không bao giờ giữ quyền này.
2. **Mật khẩu:** đặt ở `WEBKIT_PLUGIN_<ID>_DB_PASSWORD`, tối thiểu 16 ký tự ASCII in được. Cả Job migrate và pod app đều đọc biến này.
   - Helm: khai `pluginDB.ids: [inventory, ...]` (chart mặc định `[inventory]`, vì image tham chiếu `cmd/server` có sẵn plugin inventory). Mặc định chart tự sinh Secret `<release>-plugin-db`: mỗi plugin một mật khẩu ngẫu nhiên. Lần upgrade sau không đụng tới Secret này; chỉ khi thêm id mới nó mới được tạo lại, giữ nguyên mật khẩu cũ.
   - Muốn tự quản thì đặt `pluginDB.existingSecret`, Secret phải có đủ khoá `WEBKIT_PLUGIN_<ID>_DB_PASSWORD`.
   - **Argo CD (và mọi công cụ dùng `helm template`): bắt buộc đặt `pluginDB.existingSecret`.** Ở đó chart không đọc được cluster nên không biết mật khẩu đã có hay chưa; chart cũ sinh mật khẩu mới ở mỗi lần sync và làm pod đang chạy mất kết nối, chart mới từ chối render. Release đang chạy: đặt `pluginDB.existingSecret` bằng tên Secret sẵn có (`<release>-webkit-plugin-db`, xem `kubectl get secret -l app.kubernetes.io/component=plugin-db`). Cài mới: tạo Secret trước. Flux (helm-controller) và `helm upgrade` trực tiếp không cần. Xem trước thì dùng `--dry-run=server`.
   - Có thể thay bằng DSN đầy đủ `WEBKIT_PLUGIN_<ID>_DB_URL` qua `extraEnv`. DSN này bắt buộc đăng nhập bằng `webkit_plugin_<id>`. Trong production, `WEBKIT_PLUGIN_<ID>_DB_URL` và `WEBKIT_DB_PRIVACY_URL` phải dùng `sslmode=verify-full`.
   - Dev (`app.deploy_env` là dev, development, local, test hoặc ci): không có biến thì mật khẩu dẫn xuất từ id plugin. Mật khẩu này không bí mật, chỉ dùng cho DB local.
   - Production (kể cả khi deploy_env rỗng): thiếu biến thì migrate báo lỗi. Ở pod app, plugin chuyển sang `failed` (deps_failed), còn lõi vẫn chạy.
3. **Xoay mật khẩu:** đổi giá trị trong Secret, chạy lại Job migrate (`helm upgrade`, Job này ALTER ROLE ... PASSWORD), rồi rollout pod. Kết nối cũ vẫn sống tới khi pool tái tạo (`max_conn_lifetime`).
4. **Kết nối:** mỗi pod mở tối đa `min(limits.db_pool, plugins.max_db_pool)` kết nối cho mỗi plugin. Role có `CONNECTION LIMIT = db_pool × plugins.max_pods + 2`. Cộng số này vào bảng sizing (10.1). Metric: `webkit_plugin_db_pool_{acquired,idle,max}{plugin}` và `webkit_db_pool_*{plugin="<id>"}`. Pool plugin mặc định theo `tier` (`standard` 4, `light` 2), trần `plugins.max_db_pool` 8; role plugin có thêm `statement_timeout`, `lock_timeout`, `idle_in_transaction_session_timeout` đặt lúc migrate.
5. **Kiểm tra cách ly:** mỗi lần provision đều tự kiểm. Nếu role plugin có thuộc tính đặc quyền, là thành viên role khác, hoặc có quyền trên `core` thì migrate lỗi. Pool plugin cũng tự kiểm lúc mở. Kiểm tay: `SELECT has_schema_privilege('webkit_plugin_<id>','core','USAGE')` phải trả `f`.
6. **Gỡ plugin:** gỡ khỏi build không xoá role, schema hay dữ liệu (trạng thái `missing`). Muốn xoá hẳn thì xử lý tay sau khi đã xuất hoặc xoá dữ liệu theo chính sách: `DROP SCHEMA <id> CASCADE; DELETE FROM core.plugin_grants WHERE plugin_id='<id>'; DROP ROLE webkit_plugin_<id>;`.
7. **Nghĩa vụ dữ liệu qua pool plugin**: chuyển người phụ trách khi vô hiệu hoá user (`iam.transfer_plugin_ownership`) và ẩn danh (`privacy.anonymize_plugin`) là job nghĩa vụ chạy trên pool của plugin, kể cả khi plugin tắt hoặc ngắt; job tự thử lại khi pool chưa có. Job tồn đọng lâu: kiểm role/mật khẩu plugin (`deps_failed`).
8. **Migration của plugin chạy bằng role plugin**: Job migrate tạo role và schema, cấp tạm `CREATE` trên schema `<id>` và quyền ghi bảng `goose_db_version`, rồi **đăng nhập bằng `webkit_plugin_<id>`** (mật khẩu ở mục 2) để chạy migration; xong thì thu hồi. pg_hba phải cho role plugin đăng nhập từ Job migrate (giống pod app). Migration plugin bị từ chối nếu có `DO`, `EXECUTE`, `$$`, `SECURITY DEFINER`, `GRANT/REVOKE`, `SET/RESET ROLE`, tham chiếu `core.*`.
9. **Bí mật của plugin** (`Deps.Secrets`): thêm `WEBKIT_PLUGIN_<ID>_<TÊN>` qua `extraEnv` hoặc `secrets.appKeys`, và khai tên trong `capabilities.secrets`. Plugin không đọc được `_DB_PASSWORD`/`_DB_URL` của chính nó.

### 2.1d Nâng cấp lên bản có Báo cáo trong lõi
Migration `202612251200_reports_core` chép dashboard từ `reports.reports` sang `core.reports`, xoá plugin `reports` khỏi danh sách và tắt đăng nhập của role `webkit_plugin_reports`. Schema `reports` được giữ lại để rollback.
- Nếu role migrate không có ADMIN OPTION trên `webkit_plugin_reports` (role do DBA tạo), migration vẫn chạy xong và ghi cảnh báo `cannot disable the login of the retired role`. Khi đó DBA chạy bằng superuser: `ALTER ROLE webkit_plugin_reports NOLOGIN;`
- Xoá hẳn schema và role sau khi chắc không rollback: `DROP SCHEMA reports CASCADE; DROP ROLE webkit_plugin_reports;`

### 2.1c Plugin: quyền PUBLIC mặc định và watchdog
- Role migrate là **superuser**: provision tự thu hồi khỏi PUBLIC quyền `TEMPORARY` trên database, các hàm advisory lock (`pg_advisory_*`, `pg_try_advisory_*`) và tạo large object (`lo_create`, `lo_creat`, `lo_from_bytea`), rồi cấp lại cho `webkit_app`, `webkit_privacy` và role migrate. Role đăng nhập khác cần các quyền này thì cấp thêm bằng tay.
- Role migrate **không phải superuser** nhưng là owner database: chỉ thu hồi được `TEMPORARY`. Muốn thu hồi nốt phần hàm, DBA chạy một lần bằng superuser: `REVOKE EXECUTE ON FUNCTION pg_advisory_lock(bigint), pg_try_advisory_lock(bigint), lo_create(oid), lo_from_bytea(oid, bytea) /* ... danh sách trong pluginiso.publicFuncs */ FROM PUBLIC;` rồi `GRANT EXECUTE ... TO webkit_app, <role migrate>;`. Không làm thì watchdog vẫn ngắt phiên plugin giữ advisory lock quá `plugins.watchdog.advisory_hold` (mặc định 30s).
- **Watchdog** (`plugins.watchdog.enabled`, mặc định bật; `interval` 5s): mỗi pod gọi `core.plugin_backends()` và `pg_terminate_backend` phiên của role `webkit_plugin_*` khi idle trong transaction quá `plugins.max_idle_in_transaction_timeout`, một câu lệnh chạy quá `max(2 × db.statement_timeout, 30s)`, chặn phiên của lõi quá `plugins.max_lock_timeout`, hoặc giữ advisory lock quá `plugins.watchdog.advisory_hold`. Hai hàm này thuộc role migrate (là thành viên của mọi role plugin) và chỉ cấp EXECUTE cho `webkit_app`.
- **Audit của plugin** được xếp hàng ở `core.audit_plugin_pending` rồi lõi nối vào chuỗi (`webkit_audit_plugin_pending` phải gần 0). Hàng đợi tăng mãi: xem log `plugin audit entries not chained yet`.
- Hàng đợi audit không bao giờ kẹt vì một dòng: dòng MAC sai, trùng id (replay) hay ghi lỗi được chuyển sang `core.audit_plugin_quarantine` (cột `quarantine_reason`), không xoá. Xoay khoá audit: đặt khoá cũ vào `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (phân cách dấu phẩy) để không cách ly nhầm. Với hàng đợi, khoá cũ chỉ cần tới khi mọi pod có khoá mới; để kiểm chuỗi thì phải giữ chừng nào còn giữ sự kiện ký bằng nó ([xoay khoá](guides/audit-hash-chain.md#xoay-khoá)). Mỗi plugin xếp hàng tối đa `plugins.audit_max_pending` (10000) dòng.
- Watchdog còn ngắt transaction plugin mở quá `plugins.watchdog.max_transaction_age` (5m), và tính thời gian giữ advisory lock/chặn lõi theo **role** plugin (không lách được bằng hai kết nối thay nhau giữ).
- Migration lõi và module khoá bằng hàng `core.locks` (`migrate.<schema>`), không dùng advisory lock của goose, nên plugin không chặn được migration kể cả khi role migrate không phải superuser.
- `plugins.init_timeout` (mặc định 30s): Init của plugin quá hạn thì plugin `failed` (`init_failed`), lõi vẫn khởi động.
- `plugins.approval.dev_auto_approve` (mặc định false): chỉ cho dev/test; bật thì lần cài đầu của plugin `isolated` không có mục trong `plugins.capabilities.json` được duyệt từ manifest. Production từ chối khởi động khi bật. Không bật thì plugin mới không có mục khớp ở `pending_approval` tới khi super admin duyệt (System › Plugin).
- **TLS trực tiếp và CA máy (`machine_tx`, thử nghiệm):** `tls.cert_file`, `tls.key_file`, `machine_ca.file` (CA kiểm chứng chứng chỉ client) và `machine_ca.key_file` (khoá ký của CA riêng cho runner), env `WEBKIT_TLS_CERT_FILE`, `WEBKIT_TLS_KEY_FILE`, `WEBKIT_MACHINE_CA_FILE`, `WEBKIT_MACHINE_CA_KEY_FILE`; chỉ là đường dẫn tệp, không đặt nội dung khoá. Bỏ trống cả bốn thì giữ listener HTTP như cũ. Đặt một phần hoặc trỏ tới tệp không đọc được thì app từ chối khởi động (`config.Validate`) thay vì hạ xuống HTTP. TLS tối thiểu 1.3, xác thực client là tuỳ chọn (`VerifyClientCertIfGiven`). Cùng CA ký trên mọi replica. Xem `docs/architecture/human-transaction-authorization.md`.

### 2.2 Xoay khoá
Khoá nằm trong env dạng `<phiên bản>:<base64 32 byte>[,...]`; phiên bản cao nhất dùng để mã hoá/ký, phiên bản cũ vẫn giải mã/xác minh được. Mục này áp dụng cho các khoá theo keyring; `WEBKIT_KEYS_PAGE_TOKEN` là ngoại lệ (bước 6). Áp dụng cho `WEBKIT_KEYS_TOTP` (secret TOTP trong `core.mfa_factors`, và khoá dẫn xuất cho payload job nếu không đặt `WEBKIT_KEYS_JOB_SEAL`) và `WEBKIT_KEYS_JOB_SEAL` (payload job email đã seal trong `core.jobs`).
1. Sinh khoá mới (`openssl rand -base64 32`), thêm vào Secret như phiên bản kế tiếp và GIỮ khoá cũ: `1:<cũ>,2:<mới>`. Rollout lại các pod: pod mới mã hoá bằng v2, vẫn mở được dữ liệu v1.
2. Chạy thử: `webkit rotate-keys --dry-run` (cùng env với pod, ví dụ `kubectl exec` hoặc Job dùng cùng Secret). In số bản ghi theo từng khoá, ví dụ `totp:v1 found=120 rotated=0`.
3. Chạy thật: `webkit rotate-keys [--batch 500]`. Lệnh xử lý theo lô keyset, mỗi UPDATE có điều kiện theo giá trị cũ nên an toàn khi app đang chạy; có thể chạy lại (idempotent), lần sau báo `rotated=0`. `failed>0` nghĩa là có bản ghi không mở được bằng khoá nào trong keyring (kiểm tra thiếu khoá cũ).
4. Kiểm tra `rotate-keys --dry-run` không còn `found` dưới khoá cũ (trừ `job_seal:v<cũ>` của job đã xong chờ retention).
5. Sau khi hết thời hạn của phiên cũ mới gỡ khoá cũ khỏi Secret và rollout lại. Không gỡ khoá cũ trước bước 4.

   > **Cảnh báo, mã khôi phục MFA:** `rotate-keys` KHÔNG xử lý mã khôi phục (recovery code) và `--dry-run` không đếm chúng. Mỗi mã được lưu dưới dạng HMAC dẫn xuất từ phiên bản khoá `WEBKIT_KEYS_TOTP` lúc tạo, và server chỉ thử các phiên bản còn trong keyring. Gỡ một phiên bản TOTP cũ làm mất mã khôi phục (và secret TOTP chưa xoay) tạo bằng phiên bản đó. Đây là thiết kế có chủ đích ([DECISIONS: mã khôi phục MFA lưu bằng HMAC có khoá](../DECISIONS.md#2026-12-22-review-4-mã-khôi-phục-mfa-lưu-bằng-hmac-có-khoá)). Chỉ gỡ phiên bản cũ sau khi người dùng đã tạo lại mã khôi phục, hoặc khi chấp nhận để họ mất mã.

6. `WEBKIT_KEYS_PAGE_TOKEN` **không** theo keyring: giá trị là một chuỗi thô duy nhất (không có tiền tố phiên bản, không có danh sách), dùng làm secret ký cursor phân trang, nối sau tiền tố tên module (`module:<giá trị>`, ví dụ `iam:` và `rbac:`; `go/platform/pagination/offset.go`, `go/internal/core/{rbac,iam}/component.go`) và cho `Deps.Pages` của module/plugin (`go/module/deps.go`) và, qua dẫn xuất HMAC, khoá ký link tải xuống của storage (`go/webkit/storage.go`). Giá trị phải dài tối thiểu 32 byte; tạo bằng `openssl rand -base64 32`. Ngắn hơn thì app từ chối khởi động ở mọi môi trường (`invalid config: keys.page_token: WEBKIT_KEYS_PAGE_TOKEN is <n> bytes, use at least 32 ...`, chỉ nêu độ dài, không nêu giá trị), vì `config.strict` mặc định `true` (mục 2.0c). Khi đang chạy bằng khoá ngắn: tạo khoá mới, đặt vào Secret rồi triển khai, theo đúng các hệ quả dưới đây. Ở production, `WEBKIT_CONFIG_STRICT=false` không hạ được lỗi này: phải đổi khoá. Ngoài production, nó tạm hạ lỗi này (và mọi lỗi strict khác) thành cảnh báo. Đổi giá trị này không có giai đoạn chồng gối:
   - mọi `page_token` đã phát ra bị từ chối `400 invalid_request`; client phải quay về trang đầu;
   - mọi link tải xuống đã ký trước đó ngừng hợp lệ;
   - khi rollout cuốn chiếu, pod cũ và pod mới không xác minh được token của nhau. Đổi trong giờ thấp điểm hoặc chấp nhận lỗi tạm thời.
   - **Nghi ngờ lộ khoá thì xoay NGAY và chấp nhận lỗi tạm thời, không chờ giờ thấp điểm.** Khoá lộ cho phép giả mạo link tải xuống tới bất kỳ object nào trong storage (`go/webkit/storage.go`) và giả mạo cursor phân trang.

   Không có dữ liệu trong DB bị ảnh hưởng nên không cần `rotate-keys`. Các khoá `WEBKIT_KEYS_CSRF` và `WEBKIT_KEYS_SSO_COOKIE` thì theo keyring `<phiên bản>:<base64>`: chỉ thêm phiên bản mới và rollout, khoá cũ chỉ dùng để xác minh tới khi token/cookie hết hạn. `WEBKIT_KEYS_AUDIT_HMAC` không theo keyring này: xoay theo [chuỗi hash audit](guides/audit-hash-chain.md#xoay-khoá).

### 2.3 Nén response và ingress
App không nén response API (không gzip on-the-fly; lý do BREACH, streaming export, CPU/RSS trong `docs/adr/ADR-response-compression.md`). Ingress/CDN phải làm việc này:
1. Chỉ nén asset tĩnh: `text/html`, `text/css`, `application/javascript`, `image/svg+xml`. KHÔNG thêm `application/json` vào `gzip-types` của ingress-nginx (nén theo MIME toàn cục, không loại trừ được theo path nếu không dùng snippet, mặc định tắt, CVE-2021-25742); nén API chỉ ở CDN/proxy có allow-list theo path. Mẫu ingress-nginx (ConfigMap của controller): `use-gzip: "true"`, `gzip-types`, `enable-brotli: "true"`. Mẫu comment nằm ở `ingress.annotations` trong `values.yaml`, không bật mặc định.
2. KHÔNG nén route trả secret một lần hoặc `csrf_token`: `/api/v1/auth/*`, `POST /api/v1/me/api-tokens`, `/api/v1/me/mfa-factors`, `/api/v1/me/recovery-codes:regenerate`, `POST /api/v1/service-accounts/*/tokens`, `POST /api/v1/scim-tokens`. Danh sách đầy đủ và lệnh tái sinh nằm trong ADR.
3. App tự terminate TLS hoặc không có ingress: build web sinh sẵn `.br`/`.gz` cho `index.html` và `/assets/*` (`web/scripts/precompress.mjs`), app chọn theo `Accept-Encoding`; thiếu biến thể thì trả file gốc. API vẫn không nén. Mỗi file có biến thể kèm `.sha256`; sửa hoặc thay file sau build thì biến thể bị bỏ qua (trả file gốc). Đường dẫn kết thúc bằng `.br`/`.gz` trả 404.
4. Cache proxy: asset nén phải có `Vary: Accept-Encoding`.

Checklist xác minh (thay `<host>` và `<file>`):
```
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip,br' https://<host>/assets/<file>.js | grep -iE 'content-encoding|vary'   # phải có content-encoding
# GET thật có phiên (HEAD không đại diện cho response thật). Cookie phiên lấy sau khi đăng nhập:
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip,br' -b '<cookie phiên>' https://<host>/api/v1/auth/sessions/current | grep -i content-encoding   # route trong danh sách: KHÔNG được có dòng nào
curl -s -o /dev/null -D - -H 'Accept-Encoding: gzip,br' -b '<cookie phiên>' https://<host>/api/v1/users | grep -i content-encoding               # mặc định ingress-nginx: không có (JSON không nén)
```
Chưa chạy trên môi trường thật (ghi vào bước xác minh của việc nén).

## 3. SLO
- Khả dụng mặc định 99,5%/tháng (ngân sách lỗi ~3 giờ 36 phút/tháng); chỉnh qua `metrics.prometheusRule.slo.availability`.
- Độ trễ p95: đọc một đối tượng <= 100 ms, danh sách và ghi <= 300 ms (spec 9.2).
- Cảnh báo (PrometheusRule): `WebkitSLOErrorBudgetFastBurn` (đốt 14,4x trong 1 giờ và 5 phút, trực ngay), `WebkitSLOErrorBudgetSlowBurn` (6x trong 6 giờ), cùng 5xx, p95, backlog job, đăng nhập thất bại tăng vọt. Ba cảnh báo theo tỉ lệ 5xx còn đòi ít nhất `thresholds.error5xxMinCount` (mặc định 5) request lỗi trong cửa sổ (1 giờ với FastBurn, 6 giờ với SlowBurn), để một lỗi đơn lẻ lúc vắng tải không gọi người trực.
- Khi ngân sách lỗi cạn: đóng băng phát hành tính năng, chỉ nhận bản sửa lỗi.

## 4. Sao lưu và khôi phục
- Mục tiêu: RPO <= 15 phút, RTO <= 4 giờ. Bản sao lưu mã hoá, nằm ngoài cluster.
- Postgres bật `archive_mode=on`, `archive_command` đẩy WAL lên kho đối tượng ngoài cluster (pgBackRest hoặc WAL-G; `archive_timeout=300`).
- Base backup hằng ngày (CronJob/Operator): `pgbackrest --stanza=webkit --type=full backup` (hoặc incr).
- Khôi phục tới thời điểm (PITR):
  1. Scale Deployment về 0 (hoặc bật maintenance: `webkit maintenance on`).
  2. Dựng instance mới: `pgbackrest --stanza=webkit --type=time "--target=2026-01-01 10:00:00+07" --target-action=promote restore`.
  3. Trỏ `WEBKIT_DB_URL` và `WEBKIT_DB_MIGRATE_URL` về instance mới, chạy `migrate`, scale lên, kiểm `/readyz`.
  4. Kiểm chuỗi audit và số bản ghi quan trọng; ghi lại RPO/RTO thực tế.
  5. **Trước khi mở lại cho người dùng:** mọi thay đổi sau mốc khôi phục đã mất, kể cả việc khoá người dùng, thu hồi token, gỡ quyền và ẩn danh hoá. Đối chiếu bản audit đã chuyển ra ngoài (`audit.forward`) để làm lại các việc đó, và xoá phiên cũ: `DELETE FROM core.sessions;`.
- Biên bản diễn tập: `docs/vi/drills.md`.
- Diễn tập khôi phục mỗi quý trên môi trường staging; lưu biên bản. Bản sao staging dùng `anonymize-copy` (từ chối chạy khi `app.deploy_env=production`). Cách chạy ở mục dưới.
- **Ẩn danh hoá bản sao staging (`anonymize-copy`):**
  1. Chỉ chạy trên bản sao đã tách khỏi production, với `app.deploy_env` khác production. Bắt buộc ghi tên DB: `anonymize-copy --confirm-database=<tên DB bản sao>`. Lệnh so tên này với `current_database()` trước khi ghi bất cứ gì; sai tên hoặc thiếu cờ thì dừng, exit khác 0, không đổi gì.
  2. Lệnh dựng app như `serve` (`Start`, không migrate) để có hook ẩn danh của module và pool plugin. Hệ quả: đồng bộ plugin ghi vào `core.plugins`, và `Init` của module, plugin chạy trên dữ liệu thật **trước** khi ẩn danh hoá. Không trỏ SMTP, webhook hay dịch vụ ngoài thật vào môi trường chạy lệnh.
  3. Lệnh vô hiệu mật khẩu (status user giữ nguyên), xoá MFA, recovery code, link một lần, token API/SCIM/machine, proof human_tx/machine_tx, import/export, hàng đợi job/event/notification, rồi ẩn danh hoá email, tên, liên kết SSO và audit PII. Sau đó tạo admin staging bằng `create-admin`.
  4. Login không có quyền DELETE trên `core.audit_plugin_quarantine` (role `webkit_app`) làm lệnh dừng và rollback. Chạy bằng login chủ sở hữu DB, hoặc thêm `--allow-quarantine-left` nếu chấp nhận để lại các hàng đó (có tên và email người thao tác).
  5. Trạng thái ghi ở `core.system_settings`, key `anonymize_copy.state`: `partial` khi phần lõi đã commit nhưng hook của plugin lỗi (thông báo nêu tên plugin), `complete` khi mọi bước xong. **Chạy lại cho tới khi lệnh exit 0** và `SELECT value FROM core.system_settings WHERE key = 'anonymize_copy.state'` trả `complete`; chưa `complete` thì không mở bản sao cho người dùng. Chạy lại không gây hại.
  6. Không xoá, **phải kiểm tay** trước khi mở bản sao:
     - Object ở storage ngoài DB.
     - Cột audit chỉ ghi thêm (chuỗi hash): `audit_events.changes` và `audit_events.reason`. `changes` có thể chứa email cũ và mới (đổi email, sửa user) cùng các giá trị trước và sau khác.
     - Lý do khoá hoặc vô hiệu do admin gõ tay: `users.lock_reason`, `users.disable_reason`, `service_accounts.disable_reason`, `anonymization_requests.reason`.
     - Tên và nội dung bộ lọc, báo cáo đã lưu: `saved_filters`, `reports`.
     Test `go/internal/platform/ops` giữ danh sách này (ghi chú `manual-review`). Bảng hoặc cột nhạy cảm mới chưa phân loại làm test đỏ.
- Partition audit: CronJob `<release>-partitions` hằng ngày chạy `partitions` bằng role migrate (tạo partition tháng tới, tách partition quá hạn lưu trữ). Theo dõi Job thất bại; nếu lỡ, chạy tay `kubectl create job --from=cronjob/<release>-partitions p-manual`.

## 5. Sự cố bảo mật
1. Cô lập: bật chế độ bảo trì (`webkit maintenance on`), chặn nguồn tấn công ở ingress/WAF. Bảo trì chỉ chặn thao tác ghi, không chặn đọc: user đang có phiên vẫn đọc được dữ liệu. Muốn cắt cả quyền đọc thì thu hồi phiên và token (bước 2) hoặc chặn ở ingress.
2. Thu hồi: khoá user (IAM), thu hồi phiên và token; `reset-mfa EMAIL` để cấp lại MFA khi cần.
3. Đổi khoá: xoay khoá ký/mã hoá (mục 2.2, khoá có số phiên bản; khoá cũ chỉ để xác minh), đổi mật khẩu DB và `WEBKIT_SMTP_URL`, secret SSO.
4. Giữ bằng chứng: xuất audit theo khoảng thời gian (AUD export), không sửa/xoá; sao snapshot DB.
5. Báo cáo theo quy định (72 giờ với dữ liệu cá nhân) và họp rút kinh nghiệm trong 5 ngày làm việc.
6. Thời hạn vá: nghiêm trọng 48 giờ, cao 7 ngày, trung bình 30 ngày.
- Liên hệ lỗ hổng: `/.well-known/security.txt` (`app.security_contact`).

## 6. Sự cố thường gặp
| Triệu chứng | Kiểm tra |
|---|---|
| Pod không Ready | `kubectl logs`, `/readyz` trên cổng 9090 (DB, migration), Job migrate có thành công không |
| 503 `unavailable` ở API ghi | Chế độ bảo trì đang bật (super admin vẫn vào được) |
| Nghi rò rỉ goroutine/bộ nhớ, CPU cao không rõ nguyên nhân | Lấy profile, xem "Lấy profile (pprof)" bên dưới |
| Pod bị `OOMKilled`, hoặc CPU cao vì GC khi heap sát limit | Env `GOMEMLIMIT` của pod. Helm mặc định đặt 80% `resources.limits.memory` (chưa đo dưới tải), ghi đè bằng `runtime.goMemLimit`, `off` để tắt. Đây là ngưỡng mềm: nếu GC chạy liên tục thì tăng memory limit |
| Backlog job | `webkit_job_queue_depth`, `webkit_jobs_running`; kiểm worker log, kết nối SMTP |
| Request chậm, pool DB đầy | `webkit_db_pool_wait_*`, alert WebkitDBPoolWaiting; xem mục 10.1 |
| Không tạo được admin đầu tiên | `kubectl exec deploy/<release> -- /webkit create-admin EMAIL`; lệnh in liên kích hoạt dùng một lần |
| Audit không xoá được dữ liệu cũ | CronJob `partitions` chưa chạy / thiếu quyền role migrate |

### Lấy profile (pprof)

Tắt mặc định ([ADR](../adr/ADR-pprof-ops.md)). Profile không chứa nội dung bộ nhớ, nhưng có stack, kích thước cấp phát và đối số hàm dạng hex; có thể lộ thông tin qua pprof label, `trace.Log` (không được đưa PII vào đó) và tên đường mã/plugin trong stack. Chỉ bật trong lúc chẩn đoán, lưu file như dữ liệu nội bộ rồi xoá. Helm chỉ cho bật khi `service.type: ClusterIP` và `networkPolicy.enabled: true`; thu hẹp `networkPolicy.prometheus.podSelector` còn mỗi Prometheus trước khi bật.

1. Bật: Helm `config.observability.pprof=true` (hoặc env `WEBKIT_OBSERVABILITY_PPROF=true`). Pod khởi động lại, nên trạng thái đang lỗi trong bộ nhớ sẽ mất.
2. Mở đường tới đúng pod: `kubectl port-forward pod/<pod> 9090:9090`.
3. Lấy dữ liệu:
   - `go tool pprof http://127.0.0.1:9090/debug/pprof/heap`
   - `curl -s 'http://127.0.0.1:9090/debug/pprof/goroutine?debug=2' > goroutines.txt`
   - `go tool pprof 'http://127.0.0.1:9090/debug/pprof/profile?seconds=30'` (CPU; tốn thêm CPU khi đang chạy, tối đa 300 giây; `trace` tối đa 30 giây)
   - Mỗi lúc chỉ một request pprof; request khác nhận 429.
4. Tắt lại và triển khai.

Chỉ có trên cổng ops riêng (`server.ops_addr`). Khi ops dùng chung cổng chính, production từ chối khởi động với `pprof=true`, môi trường khác bỏ qua và log `pprof_ignored_no_ops_listener`.

## 7. Quan sát và SIEM
- Log JSON stdout có `request_id`, `user_id`, `module`; thu thập bằng agent của cluster. Audit chuyển tiếp theo `audit.forward`.
- Cảnh báo bắt buộc gửi SIEM: gán super admin, dùng tài khoản khẩn cấp (break-glass), tắt MFA, xuất dữ liệu bất thường, đăng nhập thất bại tăng vọt. Có sẵn dưới dạng PrometheusRule (mục 10.2) và luật mẫu cho SIEM (docs/vi/guides/siem.md).
- Link tải file presigned (`/api/v1/files/<token>`) là credential cho tới khi hết hạn (tối đa 1 giờ). Log của app, span OTel và thân problem ghi `/api/v1/files/[redacted]`, response tải file gửi `Referrer-Policy: no-referrer`. Access log của ingress/load balancer/CDN thì vẫn ghi đủ URI, nên cần che ở đó. Mẫu cho ingress-nginx (ConfigMap của controller; giữ các trường khác của `log-format-upstream` theo format bạn đang dùng):

  ```yaml
  http-snippet: |
    map $request_uri $webkit_log_uri {
      ~^/api/v1/files/  "/api/v1/files/[redacted]";
      default           $request_uri;
    }
  log-format-upstream: '$remote_addr - $remote_user [$time_local] "$request_method $webkit_log_uri $server_protocol" $status $body_bytes_sent "$http_referer" "$http_user_agent" $request_length $request_time [$proxy_upstream_name] $upstream_addr $upstream_status $req_id'
  ```

  Kiểm tra: tải một file rồi `kubectl logs` controller, dòng tương ứng không còn token. Load balancer của cloud hay CDN có cấu hình che riêng; nếu không che được thì giới hạn quyền đọc và thời gian giữ access log đó.
- CI chạy DAST (OWASP ZAP baseline) trên bản build, SAST/quét phụ thuộc/bí mật, SBOM SPDX gắn cosign.

## 8. Sao lưu và PITR bằng CloudNativePG hoặc DB managed (khuyến nghị)
- Khuyến nghị: CloudNativePG (CNPG) trên Kubernetes, hoặc Postgres managed (RDS, Cloud SQL, Azure Flexible Server) bật PITR. Cả hai đều lưu WAL liên tục ra kho đối tượng ngoài cluster, đáp ứng RPO <= 15 phút (mục 4). Với DB managed, đặt retention PITR >= 7 ngày và bật mã hoá, sao lưu chéo vùng.
- Cấu hình mẫu CNPG (thay bucket, secret theo môi trường):

```yaml
apiVersion: postgresql.cnpg.io/v1
kind: Cluster
metadata:
  name: webkit-db
spec:
  instances: 3
  storage: { size: 50Gi }
  backup:
    retentionPolicy: "14d"
    barmanObjectStore:
      destinationPath: s3://webkit-backups/webkit-db
      s3Credentials:
        accessKeyId: { name: backup-s3, key: ACCESS_KEY_ID }
        secretAccessKey: { name: backup-s3, key: SECRET_ACCESS_KEY }
      wal: { compression: gzip, encryption: AES256 }
      data: { compression: gzip, encryption: AES256 }
---
apiVersion: postgresql.cnpg.io/v1
kind: ScheduledBackup
metadata:
  name: webkit-db-daily
spec:
  schedule: "0 0 2 * * *"   # 6 trường (có giây): 02:00 hằng ngày
  backupOwnerReference: self
  cluster: { name: webkit-db }
```

- Khôi phục PITR bằng cách tạo Cluster mới từ bản sao lưu:

```yaml
apiVersion: postgresql.cnpg.io/v1
kind: Cluster
metadata:
  name: webkit-db-restored
spec:
  instances: 3
  storage: { size: 50Gi }
  bootstrap:
    recovery:
      source: webkit-db
      recoveryTarget:
        targetTime: "2026-01-01 10:00:00+07"
  externalClusters:
    - name: webkit-db
      barmanObjectStore:
        destinationPath: s3://webkit-backups/webkit-db
        s3Credentials:
          accessKeyId: { name: backup-s3, key: ACCESS_KEY_ID }
          secretAccessKey: { name: backup-s3, key: SECRET_ACCESS_KEY }
```

  Sau đó làm theo bước 1, 3, 4 của mục 4 (scale app về 0, trỏ `WEBKIT_DB_URL`/`WEBKIT_DB_MIGRATE_URL` sang service `webkit-db-restored-rw`, chạy `migrate`, kiểm `/readyz` và chuỗi audit).
- Theo dõi: cảnh báo khi `ScheduledBackup` thất bại hoặc WAL archiving chậm (CNPG có PodMonitor và metric `cnpg_pg_stat_archiver_*`). Diễn tập khôi phục mỗi quý.

## 9. Dashboard Grafana
- Chart có sẵn dashboard "webkit - Tổng quan vận hành" (uid `webkit-overview`) tại `deploy/helm/webkit/files/dashboard.json`.
- Cách 1, Grafana sidecar (kube-prometheus-stack, `sidecar.dashboards.enabled=true`, `label: grafana_dashboard`): `helm upgrade ... --set monitoring.grafanaDashboard.enabled=true` (tuỳ chọn `monitoring.grafanaDashboard.folder`). Cần cho sidecar quét namespace của release (`sidecar.dashboards.searchNamespace=ALL`).
- Cách 2, thủ công: Grafana > Dashboards > New > Import > tải `dashboard.json`, chọn datasource Prometheus.
- Biến: `datasource` (Prometheus) và `namespace` (lấy từ `label_values(webkit_up, namespace)`; cần ServiceMonitor gắn nhãn namespace, mặc định có).
- Panel: uptime, pod up, request đang xử lý, phiên bản Go; request rate; error rate 5xx/4xx; latency p50/p95/p99 theo route; job queued/running/failed, tuổi job chờ lâu nhất và p95 handler duration; pool DB; đăng nhập thất bại và 429; sự kiện audit.
- Metric app xuất: `webkit_http_*`, `webkit_db_pool_*`, `webkit_up`, `webkit_uptime_seconds`, `webkit_build_info`, `webkit_client_errors_total`, `webkit_job_queue_depth`, `webkit_job_queue_oldest_seconds`, `webkit_job_handler_duration_seconds`, `webkit_handler_timeouts_total`, `webkit_jobs_running`, `webkit_jobs_failed_total`, `webkit_audit_events_total`, `webkit_auth_login_failures_total`. Audit ghi cùng transaction nên không có outbox.

## 10. Ý nghĩa cảnh báo (PrometheusRule)
Bật bằng `metrics.prometheusRule.enabled=true`.
| Alert | Mức | Ý nghĩa và hành động |
|---|---|---|
| WebkitHigh5xxRate | critical | Tỉ lệ 5xx > ngưỡng 5 phút. Xem log theo `request_id`, kiểm DB và bản phát hành mới nhất, cân nhắc rollback. |
| WebkitHighP95Latency | warning | p95 > ngưỡng 10 phút. Kiểm pool DB, truy vấn chậm, CPU/throttling. |
| WebkitJobQueueBacklog | warning | Hàng đợi job ứ đọng. Kiểm worker, job thất bại, tăng replica. |
| WebkitJobQueueDelayed | warning | Job đến hạn chờ trên 15 phút liên tục. Kiểm worker health/concurrency, Redis errors, PostgreSQL pool và job failed; xem queue metrics trong Grafana. Ngưỡng chỉnh tại `metrics.prometheusRule.thresholds.jobQueueAgeSeconds`. |
| WebkitFailedLoginSpike | critical | Đăng nhập thất bại tăng vọt, có thể brute force. Xem mục 5, khoá IP/tài khoản, kiểm rate limit. |
| WebkitSLOErrorBudgetFastBurn | critical | Đốt ngân sách lỗi 14,4x (1 giờ và 5 phút). Trực ngay. |
| WebkitSLOErrorBudgetSlowBurn | warning | Đốt 6x trong 6 giờ. Xử lý trong giờ làm việc, cân nhắc đóng băng phát hành. |
| WebkitDBPoolWaiting | warning | Một pod có request chờ kết nối DB (pool đầy) kéo dài 10 phút; nhãn `plugin` rỗng là pool core, có giá trị là pool của plugin đó. Xem mục 10.1. |
| WebkitDBConnectionBudgetHigh | warning | Kế hoạch kết nối (replica × (max_conns + LISTEN + pool privacy + Σ pool plugin) + dự phòng) vượt 80% `max_connections` hoặc CONNECTION LIMIT của role app. Trên 100% pod không khởi động (log "db connection budget exceeded"). Xem mục 10.1. |
| WebkitRedisFailing | warning | Redis lỗi liên tục 10 phút. App vẫn chạy bằng PostgreSQL nhưng chậm hơn; khoá tài khoản hay thu hồi quyền có thể trễ tối đa 5 giây với request đọc. Xem docs/vi/guides/redis.md. |
| WebkitPluginTripped (warning) / WebkitPluginTrippedRepeatedly, WebkitPluginBreakerExhausted (critical) / WebkitPluginFailed / WebkitPluginBacklog | critical / warning / warning | Plugin bị ngắt cầu dao, lỗi lúc khởi động, hoặc tồn đọng event/job khi tắt. Xem mục "Plugin bị ngắt hoặc lỗi". |
| WebkitPluginPendingApproval | warning | Một plugin đã biên dịch chờ duyệt đã 5 phút và đang bị chặn (không route, job hay sự kiện). Xem mục "Plugin bị ngắt hoặc lỗi". |
| WebkitPluginWatchdogTerminations / WebkitAuditPluginForged / WebkitAuditPluginPending | warning / critical / warning | Watchdog ngắt phiên DB của plugin; audit plugin có MAC sai; hàng đợi audit của plugin tồn đọng. Xem mục "Plugin bị ngắt hoặc lỗi". |
| WebkitBreakGlassUsed | critical | Có người dùng tài khoản khẩn cấp. Xem mục 10.3. |
| WebkitSuperAdminGranted | warning | Vừa gán vai trò super_admin. Xem mục 10.4. |
| WebkitMFADisabled | warning | MFA của một tài khoản bị tắt hoặc reset. Xem mục 10.5. |
| WebkitBulkRead | warning | Một tài khoản đọc quá 20.000 bản ghi trong 1 giờ. Xem mục 10.6. |
| WebkitExportRateHigh | warning | Số lượt tạo/tải export trong 1 giờ vượt ngưỡng. Xem mục 10.7. |
| WebkitIDTokenInvalidSignature | critical | ID token SSO không hợp lệ hoặc sai chữ ký vượt ngưỡng trong 10 phút. Xem mục 10.8. |
| WebkitAuditForwardBacklog / WebkitAuditForwardFailing / WebkitAuditForwardDeadLetter | warning / warning / critical | Audit không tới được SIEM. Xem mục 10.9. |

### Job queue bị trễ
`webkit_job_queue_oldest_seconds{module}` đo tuổi của job đến hạn cũ nhất theo module; mỗi pod đọc cùng PostgreSQL nên dashboard/alert dùng `max`, không cộng giữa pod. Metric được cache 10 giây. `WebkitJobQueueDelayed` cảnh báo mặc định khi tuổi vượt 900 giây trong 5 phút; chỉnh ngưỡng bằng `metrics.prometheusRule.thresholds.jobQueueAgeSeconds`.

1. So sánh `queued`, `running`, `failed` và tuổi job theo module trong Grafana.
2. Kiểm log `job Redis dispatcher` / `job Redis worker`, `webkit_redis_errors_total`, và trạng thái consumer group Redis.
3. Kiểm `webkit_db_pool_wait_duration_seconds_total`, kết nối PostgreSQL và số worker `core.jobs.concurrency`; tăng concurrency chỉ khi DB pool còn dư.
4. Job pending có thể xử lý lại sau khi worker khởi động. Job failed cần xem `last_error`, rồi retry qua giao diện quản trị sau khi xử lý nguyên nhân.

### 10.1 Pool DB chờ kết nối
Metric (lấy từ pgxpool Stat, cộng dồn từ lúc pod chạy):
- `webkit_db_pool_wait_count_total`: số lần lấy kết nối phải chờ vì pool rỗng (thành công sau khi chờ cộng bị huỷ khi đang chờ).
- `webkit_db_pool_wait_duration_seconds_total`: tổng thời gian chờ. `rate(...)` bằng số request chờ trung bình.
- `webkit_db_pool_canceled_acquire_total`: request hết hạn hoặc client ngắt khi đang chờ. Tăng đều nghĩa là người dùng đã thấy lỗi.
- `webkit_db_pool_empty_acquire_total`: số lần chờ thành công (EmptyAcquireCount của pgx).

Xử lý `WebkitDBPoolWaiting`:
1. Xem panel "Pool DB" trên dashboard. Nếu in-use gần 100% và wait > 0 thì pool đang nghẽn.
2. Tìm nguyên nhân giữ kết nối lâu trước khi tăng pool:
   - truy vấn chậm hoặc khoá: `pg_stat_activity` (`state`, `wait_event`, `now()-xact_start`);
   - job nền: `jobs.concurrency` chiếm tối đa bấy nhiêu kết nối mỗi pod;
   - export/import lớn;
   - migration hoặc ANALYZE đang chạy (xem docs/PERF.md).
3. Nếu tải thật sự tăng: tăng `config.db.max_conns` hoặc `replicaCount`. Tổng kết nối là `(replicaCount + 1) x (max_conns + LISTEN + pool privacy + Σ pool plugin) + db.reserved_conns`, phải nhỏ hơn `max_connections` của Postgres (hoặc pool PgBouncer), chừa khoảng 20%. Server tự tính lúc khởi động (`webkit_db_connection_budget_ratio`, alert WebkitDBConnectionBudgetHigh) và từ chối chạy khi vượt 100% trừ khi `db.allow_overcommit`. Xem docs/PERF.md mục "Sizing"; quá trần thì dùng PgBouncer (docs/en/guides/pgbouncer.md).
4. Nếu chỉ pool của một plugin chờ (`webkit_db_pool_wait_*{plugin="<id>"}`): tăng `limits.db_pool` trong plugin.yaml (trần `plugins.max_db_pool`) hoặc tối ưu truy vấn của plugin; tải DB theo role xem trong `pg_stat_statements` (docs/en/guides/pgbouncer.md mục Observability).
5. `canceled_acquire` tăng mà DB vẫn rảnh: kiểm `statement_timeout` và mạng tới DB (health check `db.health_check_period`).

#### Kiểm ngân sách kết nối trước khi triển khai
`webkit budget` in đúng kế hoạch mà `serve` kiểm lúc khởi động, theo cấu hình của bản mới (`webkit.yaml`, env và các
plugin được biên dịch vào), để bắt được lần triển khai sẽ không khởi động nổi trước khi rollout:

```sh
webkit budget            # đọc max_connections và CONNECTION LIMIT của role app, chỉ đọc
webkit budget --offline  # không kết nối: chỉ in tổng dự kiến
webkit budget --json     # một object JSON: per_pod, total, server_limit, role_total, ratio, result
```

Lệnh trả lỗi khi kế hoạch vượt 100% và `db.allow_overcommit` tắt, giống `serve`; trên 80% thì in cảnh báo và thoát 0.
Đặt `db.expected_replicas` (env `WEBKIT_DB_EXPECTED_REPLICAS`) bằng số pod lớn nhất có thể chạy cùng lúc. Chart Helm đặt nó bằng
`replicaCount + 1` (pod tăng thêm khi rolling update) nếu không đặt `config.db.expected_replicas`; khi bật autoscaling, đặt
giá trị đó bằng `maxReplicas + 1`.

Pool mặc định của mỗi plugin theo `tier` (`limits.db_pool` trong `plugin.yaml` ghi đè; cả hai bị kẹp ở
`plugins.max_db_pool`, mặc định 8). Plugin `remote` không mở pool trong app:

| `tier` | `db_pool` mặc định |
|---|---|
| `light` | 2 |
| `standard` (mặc định) | 4 |
| `heavy` | `plugins.max_db_pool` (8) |

Mỗi pod: `db.max_conns` (10) + LISTEN (1, hoặc 2 khi có plugin) + pool privacy (khi đặt `db.privacy_url`) + pool của các
plugin. Ví dụ: 3 pod, pool lõi mặc định và hai plugin `standard` cho 3 × (10 + 2 + 4 + 4) + `db.reserved_conns` (3) = 63
kết nối, tức 65% của một Postgres có `max_connections` 100 và 3 kết nối dành cho superuser.

### Plugin bị ngắt hoặc lỗi
Trạng thái plugin xem ở trang Quản trị › Hệ thống › Plugin, hoặc gọi `GET /api/v1/plugins`. Metric nằm ở hàng "Plugin" của dashboard. Lõi luôn tiếp tục chạy; plugin chỉ bị chặn (route trả 404 `plugin_disabled`, job và event được giữ lại).

- **WebkitPluginTripped / WebkitPluginTrippedRepeatedly / WebkitPluginBreakerExhausted:** (cháy lại ở mỗi lần ngắt lại sau tự phục hồi) quá `plugins.breaker.threshold` (mặc định 20) lần panic hoặc 5xx trong `plugins.breaker.window` (mặc định 1 phút). Audit `plugin.tripped` ghi nguyên nhân.
  1. Tìm log có `plugin=<id>` (panic có kèm stack).
  2. Sửa lỗi hoặc rollback bản phát hành.
  3. Cầu dao tự đóng sau thời gian chờ (`GET /plugins/{id}` trả `tripped_until`; mặc định 5 phút, gấp đôi mỗi lần ngắt lại liên tiếp tới tối đa 1 giờ, audit `plugin.recovered`). Muốn dùng ngay: `POST /plugins/{id}:enable` (cần phiên nâng cấp). Muốn giữ tắt: `POST /plugins/{id}:disable` (không bao giờ tự bật lại).
  4. Sau `plugins.breaker.max_recoveries` (mặc định 5) lần ngắt liên tiếp trong vòng `plugins.breaker.reset_after` (30 phút) kể từ lần tự phục hồi trước, `state_reason` là `breaker_exhausted`, `tripped_until` là null và chỉ `:enable` mới gỡ. Đặt `plugins.breaker.auto_recover: false` để quay về kiểu chỉ-bật-tay. Cảnh báo: `WebkitPluginTripped` (warning) mỗi lần ngắt; `WebkitPluginTrippedRepeatedly` (critical) từ 3 lần ngắt trong 30 phút; `WebkitPluginBreakerExhausted` (critical) khi plugin bị ngắt mà không có hạn tự phục hồi; `WebkitPluginGrantApplyFailed` (critical) khi không áp lại được `plugin_read`/`core_api` sau khi ngắt hoặc phục hồi (pod tự thử lại mỗi 5 giây; xem log `grants were not re-applied`, thường là DB từ chối hàm `core.plugin_read_apply()`).
  5. Hai route khác nhau trong lúc ngắt: route admin/UI trả 404 `plugin_disabled` (kèm `state: tripped`). Runner `machine_tx` nhận 401: `authenticateMachine` (và `core_api.machine_require`) chỉ chấp nhận credential của plugin `active`. Credential không bị thu hồi (chỉ `:disable` hay mất duyệt mới thu hồi), nên dùng lại được ngay khi plugin tự phục hồi; client của runner nên thử lại có backoff khi plugin đang `tripped`, không enroll lại.
- **WebkitPluginPendingApproval:** hash duyệt của plugin khác với bản đã duyệt: lần cài đầu không có mục khớp trong `plugins.capabilities.json`, hoặc bản nâng cấp đổi một trường mà hash bao gồm (capability như egress, secrets, core_read, notify, audit, và cả limits, `requires`, service, `csv_lists`, `webkit_compat`). `pending_approval` bị chặn như `disabled`: route của plugin trả 404 `plugin_disabled` (kèm `state: pending_approval`), job (trừ job obligation) và xử lý sự kiện phải chờ, runner `machine_tx` nhận 401. Plugin được nâng cấp sẽ không dùng được cho tới khi duyệt, chứ không chạy tiếp với bản duyệt cũ. Xem chênh lệch ở Hệ thống › Plugin rồi duyệt ở đó (super admin), hoặc triển khai bản build có snapshot đã commit khớp; bản duyệt có hiệu lực không cần khởi động lại. Để tránh gián đoạn, commit snapshot mới (`webkit-plugin sync`, code owner review) trong cùng thay đổi với manifest. Đây là cảnh báo, không làm readiness thất bại: với một replica, pod không sẵn sàng thì không còn ai vào duyệt được. Cổng lúc build là `webkit-plugin check`, lệnh này báo lỗi khi snapshot cũ.
- **WebkitPluginFailed:** lỗi lúc khởi động. `GET /plugins/{id}` trả `state_reason`:
  - `init_failed`, `deps_failed`: DB hoặc mật khẩu role plugin (mục 2.1b), hoặc cấu hình sai;
  - `capability_violation`: plugin đăng ký vượt khai báo, `violations[]` liệt kê;
  - `incompatible`: sai `webkit_compat`;
  - `dependency_missing`: thiếu plugin trong `requires`.
  
  Sửa rồi deploy lại; trạng thái được tính lại mỗi lần khởi động. Plugin có `critical: true` thì server dừng thay vì chuyển `failed`.
- **WebkitPluginWatchdogTerminations**: watchdog đã ngắt phiên DB của plugin; nhãn `reason` là `idle_in_transaction`, `statement_timeout`, `advisory_lock` hoặc `blocking_core`. Mỗi lần ngắt cũng tính vào cầu dao. Tìm log `plugin watchdog terminated a DB backend` với `plugin=<id>`; lặp lại thì tắt plugin và báo tác giả (giữ transaction mở, tự gỡ guard bằng `SET`).
- **WebkitAuditPluginQuarantined**: dòng audit plugin bị cách ly vì trùng id (replay/gửi hai lần) hoặc ghi lỗi. Xem `SELECT quarantine_reason, count(*) FROM core.audit_plugin_quarantine GROUP BY 1`; replay là dấu hiệu plugin cố ý, xử lý như sự cố bảo mật.
- **WebkitAuditPluginForged** (critical): có dòng audit của plugin xếp hàng bằng SQL thô với MAC sai (không qua `Deps.Audit`). Dòng đó bị cách ly ở `core.audit_plugin_quarantine`, không vào chuỗi. Nếu đang xoay khoá mà pod chưa có `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` thì đây là báo động giả: thêm khoá cũ. Coi là sự cố bảo mật (mục 5): tắt plugin, rà soát code và dependency của nó.
- **WebkitAuditPluginPending:** `webkit_audit_plugin_pending` (số dòng ở `core.audit_plugin_pending` chưa được nối vào chuỗi, mọi plugin; vòng drain đo ít nhất mỗi 15 giây) vượt `thresholds.auditPluginPending` (mặc định 2000) trong 10 phút. Khi một plugin chạm `core.plugin_grants.audit_max_pending` (mặc định 10000) thì mọi thao tác ghi có audit của plugin đó bị từ chối cho tới khi hàng đợi giảm. Không mất dữ liệu: dòng còn trong hàng đợi được nối ở lượt sau.
  1. Xem plugin nào đang dồn: `SELECT plugin_id, count(*), min(queued_at) FROM core.audit_plugin_pending GROUP BY 1 ORDER BY 2 DESC`.
  2. Tìm log `plugin audit entries not chained yet` (lỗi của lượt drain: khoá đầu chuỗi bị giữ, DB chậm, pool lõi cạn). Kiểm `pg_stat_activity` cho transaction lõi giữ lâu và `WebkitDBPoolWaiting`.
  3. Nếu không có lỗi mà hàng đợi vẫn tăng: plugin ghi audit nhanh hơn tốc độ nối chuỗi (một lượt nối tối đa 200 dòng mỗi plugin). Request runner của plugin đó đã tự chậm lại khi tồn quá 200 dòng; giảm tải của plugin (số runner, tần suất) hoặc thêm replica.
  4. Dòng bị cách ly không nằm trong số này; xem `WebkitAuditPluginQuarantined`.
- **WebkitPluginBacklog:** event và job của plugin đang tắt vượt `thresholds.pluginBacklog`. Bật lại plugin để xử lý hết. Nếu muốn bỏ hẳn plugin thì dọn các delivery `pending` của subscription đó.
- **pending_approval:** năng lực trong manifest đổi so với lần duyệt trước. Super admin xem phần khác biệt trên trang Plugin rồi duyệt (`:approveCapabilities`).

### Kiểm chuỗi hash audit thất bại
Ba cảnh báo, chỉ khi `auditVerify.enabled`, đều cần kube-state-metrics: `WebkitAuditChainInvalid` (critical: một Job của CronJob kiểm chuỗi thoát với mã 3), `WebkitAuditVerifyFailed` (warning: Job thất bại vì lý do khác) và `WebkitAuditVerifyStale` (warning: không lần chạy nào thành công trong `auditVerify.staleAfterSeconds`).
1. `kubectl logs job/<tên job>`: dòng JSON có `result`. `invalid` (mã thoát 3) là có dấu hiệu bị sửa; `empty`, `prefix_missing`, `unexplained_gap`, `legacy_unconfirmed`, `anchor_retired` và `error` (mã thoát 1) là chưa kiểm được hoặc chưa chứng minh được. Pod đã mất thì chạy `kubectl exec deploy/<release> -- /webkit audit-verify`. Với `WebkitAuditVerifyStale`, xem thêm CronJob có bị treo không và có tạo Job không.
2. Xử lý theo bảng [kết quả](guides/audit-hash-chain.md#kết-quả), và [khi kiểm thất bại](guides/audit-hash-chain.md#khi-kiểm-thất-bại) với chuỗi sai: giữ bằng chứng trước, rồi mục 5.
3. `WebkitAuditChainInvalid` còn cho tới khi Job thất bại bị xoá (`kubectl delete job <tên job>`) hoặc bị CronJob dọn khi có thêm Job thất bại (giữ 3); lần chạy thành công sau đó không tắt nó. `WebkitAuditVerifyFailed` còn tắt khi lần thành công gần nhất của CronJob mới hơn lúc Job thất bại bắt đầu. Cảnh báo stale tắt ở lần chạy thành công kế tiếp.
4. `prefix_missing`, `unexplained_gap` hoặc `unchained_unconfirmed` đã giải thích được thì xác nhận bằng `--first-seq`, `--accept-gap` hoặc `--accept-unchained` trong `auditVerify.args` ([thiếu phần đầu](guides/audit-hash-chain.md#thiếu-phần-đầu), [chấp nhận một lỗ](guides/audit-hash-chain.md#chấp-nhận-một-lỗ), [sự kiện ngoài chuỗi](guides/audit-hash-chain.md#sự-kiện-ngoài-chuỗi)). Khi tắt chuỗi, đặt `auditVerify.enabled=false`.

### 10.2 Cảnh báo bảo mật
Nhóm `webkit.security` dựa trên counter `webkit_security_events_total{action}`. Counter này tăng cùng lúc ghi audit, nên mỗi cảnh báo luôn có bản ghi audit tương ứng (trang Audit, lọc theo action và thời điểm).
- Bật hoặc tắt bằng `metrics.prometheusRule.securityAlerts.enabled`, mặc định bật khi PrometheusRule bật.
- Cảnh báo theo sự kiện có `for: 0m`: chỉ một sự kiện là đã kêu. Cảnh báo giữ trạng thái firing trong `eventWindow` (mặc định 10m), sau đó tự hết.
- Mọi alert có label `category: security`. Alertmanager nên route label này tới kênh trực bảo mật.
- Luật SIEM tương đương, chạy trên audit được chuyển tiếp: docs/vi/guides/siem.md.

| Giá trị `action` | Alert | Ngưỡng (values.yaml) |
|---|---|---|
| `sso.break_glass` | WebkitBreakGlassUsed (critical) | 1 sự kiện |
| `rbac.super_admin_granted` | WebkitSuperAdminGranted (warning) | 1 sự kiện |
| `mfa.disabled`, `mfa.reset` | WebkitMFADisabled (warning) | 1 sự kiện |
| `security.bulk_read` | WebkitBulkRead (warning) | 1 sự kiện. App tự phát sinh khi một actor nhận > 20.000 dòng/giờ; đếm số dòng thật trả về, không đếm page_size |
| `export.created`, `export.downloaded` | WebkitExportRateHigh (warning) | `exportsPerHour` (20) trên toàn hệ thống trong 1 giờ |
| `sso.id_token_invalid` | WebkitIDTokenInvalidSignature (critical) | `idTokenInvalidPer10m` (5) |

Bước chung khi nhận cảnh báo:
1. Mở Audit, lọc theo `action` và khoảng thời gian. Ghi lại actor, IP, User-Agent, `request_id`.
2. Liên hệ người thực hiện qua kênh độc lập (điện thoại, chat công ty), không trả lời qua email trong cảnh báo.
3. Nếu không xác nhận được người thực hiện, làm theo mục 5 (cô lập, thu hồi, giữ bằng chứng).

### 10.3 Break-glass
`sso.break_glass` nghĩa là có người đăng nhập bằng mật khẩu cục bộ trong khi SSO bắt buộc (`sso.break_glass_users`).
1. Kiểm tra đang có sự cố IdP thật không. Nếu không có, coi như tài khoản bị chiếm.
2. Nếu đúng người và đúng lý do: ghi lý do vào phiếu sự cố. Sau khi IdP hoạt động lại, đổi mật khẩu break-glass và niêm phong lại.
3. Nếu không đúng: khoá user, thu hồi phiên và token (mục 5), đổi mật khẩu, rồi rà toàn bộ audit của actor đó từ thời điểm đăng nhập.

### 10.4 Gán super admin
1. Xác định người gán và người được gán: audit `role_binding.created` có `changes.role_code="super_admin"`.
2. Đối chiếu với phiếu yêu cầu đã duyệt. Không có phiếu thì thu hồi binding ngay (trang RBAC) và xử lý như sự cố.
3. Binding super_admin nên có `expires_at`.

### 10.5 Tắt hoặc reset MFA
- `mfa.reset` (audit `user.mfa_reset` hoặc `auth.mfa_reset`): admin reset MFA trên trang IAM, hoặc dùng lệnh CLI `reset-mfa`. Kiểm tra có phiếu hỗ trợ không, và người dùng đã tự đăng ký lại chưa.
- `mfa.disabled` (audit `auth.mfa_factor_removed`): người dùng tự gỡ một yếu tố MFA. Nếu đó là yếu tố cuối cùng mà `policies.mfa_required=true` thì là bất thường.
- Không xác nhận được: khoá tài khoản, thu hồi phiên (mục 5).

### 10.6 Đọc hàng loạt
`security.bulk_read` ghi actor và số bản ghi (`changes.records`). App đếm số dòng thật mà các API danh sách trả về, kể cả xuất CSV trực tiếp (`Accept: text/csv`); mỗi actor bị cảnh báo tối đa một lần mỗi giờ trên mỗi pod.
1. Service account đồng bộ dữ liệu có thể đọc nhiều hợp lệ. Nếu là SA quen thuộc, ghi lại làm baseline.
2. Với user: xem đã đọc những đường dẫn nào (access log theo `user_id`, `request_id`). Có dấu hiệu thu thập dữ liệu thì thu hồi token và phiên.

### 10.7 Xuất dữ liệu bất thường
Đếm trên toàn hệ thống trong 1 giờ: lượt tạo export (`export.created`, gồm audit `dataio.export.create` và CSV trực tiếp `dataio.export.sync`) và lượt tải file export (`export.downloaded`, audit `dataio.export.download` ở `GET /exports/{id}/file`).
1. Xem ai tạo hoặc tải, loại dữ liệu (`changes.kind`), và có tải từ IP lạ không.
2. Nếu đây là mẫu sử dụng bình thường của dự án (ví dụ báo cáo định kỳ), nâng `securityAlerts.exportsPerHour`.
3. Nếu bất thường: thu hồi token và phiên của actor. Link tải đã cấp hết hạn theo cấu hình export.

### 10.8 ID token sai chữ ký
`sso.id_token_invalid` tăng khi ID token (callback) hoặc logout token (back-channel) sai chữ ký, sai `iss`/`aud`, hết hạn, hoặc sai nonce. Audit ghi actor `system`, `result=failure`, `changes{provider, stage, reason}`. Counter đếm mọi lần lỗi, còn audit giới hạn 10 bản ghi/phút cho mỗi provider trên mỗi pod, nên con số chính xác phải lấy từ metric.
1. Nhiều lỗi cùng lúc ngay sau khi IdP xoay khoá: thường là JWKS cache cũ. Kiểm tra cấu hình `issuer`; pod tự tải lại JWKS khi gặp `kid` lạ.
2. Lỗi từ một vài IP và không có thay đổi gì phía IdP: có thể là token giả mạo. Chặn IP ở ingress/WAF và báo đội bảo mật.
3. Lệch đồng hồ: kiểm tra NTP trên node.

### 10.9 Chuyển audit sang SIEM
Metric của forwarder (gap #3). Mọi pod đọc cùng một bảng outbox, nên gauge dùng `max`, không dùng `sum`:
- `webkit_audit_outbox_pending` (gauge): số sự kiện audit đang chờ chuyển.
- `webkit_audit_outbox_oldest_pending_seconds` (gauge): tuổi của sự kiện cũ nhất chưa chuyển, tức độ trễ của SIEM.
- `webkit_audit_outbox_dead_letter` (gauge): số sự kiện đã bỏ cuộc sau khi hết lượt thử lại.
- `webkit_audit_forward_failures_total{reason}` (counter): lần gửi lỗi, sẽ thử lại. `reason` gồm `network`, `timeout`, `http_4xx`, `http_5xx`, `disabled`, `load`.
- `webkit_audit_forwarded_total` (counter): số sự kiện đã chuyển.

| Alert | Điều kiện (values.yaml `securityAlerts`) |
|---|---|
| WebkitAuditForwardBacklog | `max(oldest_pending_seconds) > auditOutboxLagSeconds` (900) hoặc `max(pending) > auditOutboxPending` (1000), kéo dài `auditOutboxBacklogFor` (10m) |
| WebkitAuditForwardFailing | `rate(failures_total{reason!="disabled"}[10m]) > 0` kéo dài `auditForwardFailingFor` (15m) |
| WebkitAuditForwardDeadLetter | `max(dead_letter) > 0`, `for: 0m` (critical) |

Xử lý:
1. Xem `reason` của `webkit_audit_forward_failures_total` và log pod. `network`/`timeout`: kiểm tra DNS, TLS và NetworkPolicy egress tới đích `audit.forward`. `http_4xx`: token hoặc định dạng bị đích từ chối. `http_5xx`: SIEM đang lỗi. `load`: lỗi đọc sự kiện từ DB.
2. Backlog tăng nhưng không có lỗi: worker job đang dừng hoặc quá tải. Xem `webkit_job_queue_depth` và mục 10.1.
3. Có dead-letter: audit vẫn còn đủ trong DB (`core.audit_events`); chỉ SIEM bị thiếu. Sau khi sửa đích, xuất lại khoảng thời gian bị thiếu (Audit, export) rồi nạp tay vào SIEM. Ghi lại vào phiếu sự cố, vì SIEM đã bị mù trong khoảng đó.

Giới hạn tần suất: `limits.rate_limit_store` mặc định `redis`. Các giới hạn cho search, nhập/xuất, client-errors và SSO dùng chung giữa các pod. Redis lỗi thì đếm trong `core.rate_limits` (log `redis rate limiter failed`); DB cũng lỗi thì đếm theo từng pod (log `pg rate limiter failed`) thay vì chặn request. `memory` chỉ dùng khi chạy một pod.

Cảnh báo chứng chỉ TLS (cần cert-manager, bật `metrics.prometheusRule.enabled=true` và `monitoring.certManagerAlerts.enabled=true`; ngưỡng `warnDays` 21, `criticalDays` 7):
| Alert | Mức | Ý nghĩa và hành động |
|---|---|---|
| WebkitCertificateExpiringSoon | warning | Chứng chỉ hết hạn trong < `warnDays` ngày mà chưa được gia hạn. Kiểm `kubectl describe certificate`, Issuer/ACME, rate limit. |
| WebkitCertificateExpiryCritical | critical | Hết hạn trong < `criticalDays` ngày. Gia hạn ngay (`cmctl renew <name>`) hoặc cấp tay. |
| WebkitCertificateNotReady | warning | Certificate ở trạng thái not Ready 15 phút; thường do challenge/issuer lỗi. |
