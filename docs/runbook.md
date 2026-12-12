# Runbook vận hành webkit

Tham chiếu: spec mục 3.11 (OPS-01..10), 9.4, 9.5, SEC-27/29/30. Mọi lệnh dưới đây dùng binary của image (`/webkit <lệnh>`).

## 1. Thành phần và cổng
| Cổng | Dùng cho | Ai vào được |
|---|---|---|
| 8080 (`http`) | `/api/v1`, SPA, `/healthz`, `/api/docs` | Ingress |
| 9090 (`ops`) | `/metrics`, `/readyz`, `/healthz` | Chỉ Prometheus + kubelet (NetworkPolicy); Ingress không route tới (OPS-01) |

Lệnh CLI: `serve` (mặc định), `migrate`, `partitions [--drop]`, `create-admin EMAIL [TÊN]`, `reset-mfa EMAIL`, `anonymize-copy`, `routes`.
Đổi cổng ops bằng `WEBKIT_SERVER_OPS_ADDR` (`-` = gộp vào cổng chính, chỉ dùng khi dev).

## 2. Triển khai và rollback
1. Argo CD áp values; Helm hook `pre-install,pre-upgrade` chạy Job `migrate` (role DDL, `WEBKIT_DB_MIGRATE_URL`). Chỉ migration mở rộng trong bản minor (spec 7).
2. Deployment rolling `maxUnavailable: 0`, tối thiểu 2 replica, PDB `minAvailable: 1`.
3. Rollback: đưa `image.tag` về bản trước (schema tương thích vì chỉ mở rộng). Không chạy `goose down` trên production.
4. Dừng êm (OPS-04): SIGTERM -> ngừng nhận request, chờ tối đa 30 giây (`terminationGracePeriodSeconds`).

### 2.1 Nâng cấp lên bản có Secret migrate riêng (SECREV H1/H2/M5)
1. Trước `helm upgrade`, tạo Secret `webkit-migrate-secrets` (đổi tên bằng `secrets.migrateSecret`) chỉ có khoá `WEBKIT_DB_MIGRATE_URL` (URL role DDL): `kubectl -n <ns> create secret generic webkit-migrate-secrets --from-literal=WEBKIT_DB_MIGRATE_URL='postgres://...'`. Thiếu Secret này thì Job migrate không chạy được.
2. Chạy `helm upgrade`. Chỉ Job migrate và CronJob partitions mount Secret này; pod app không dùng `envFrom` và không thấy URL migrate.
3. Sau khi rollout xong, xoá khoá `WEBKIT_DB_MIGRATE_URL` khỏi Secret `webkit-secrets` cũ.
4. Khoá mã hoá payload job: đặt `WEBKIT_KEYS_JOB_SEAL` (dạng `1:<base64 32 byte>`, thêm vào `secrets.appKeys` nếu dùng danh sách tuỳ chỉnh). Nếu không đặt, app dẫn xuất bằng HKDF từ `WEBKIT_KEYS_TOTP` với nhãn `job-seal`: khoá TOTP không bao giờ mã hoá trực tiếp payload job, nhưng xoay TOTP cũng xoay khoá job. Job email xếp hàng trước nâng cấp (mã hoá trực tiếp bằng TOTP) vẫn mở được.
5. Production bắt buộc `WEBKIT_KEYS_PAGE_TOKEN` (thiếu thì app từ chối khởi động).
6. Chuỗi hash audit: từ migration `202612111300` mỗi sự kiện mới có `event_hash` là HMAC bằng `WEBKIT_KEYS_AUDIT_HMAC` và phủ mọi cột; sự kiện cũ vẫn kiểm theo SHA-256 cũ. Không đổi khoá này sau khi đã dùng. Kết quả verify có `head_seq/head_hash`: định kỳ ghi ra SIEM hoặc kho object lock để phát hiện sửa cả đuôi chuỗi lẫn bảng chain head.
7. SMTP: mật khẩu chỉ ở `WEBKIT_SMTP_URL`. Nếu `core.smtp` (host, port hoặc username) khác URL này thì app gửi không xác thực, không dùng mật khẩu env. Muốn đổi máy chủ SMTP có xác thực, đổi `WEBKIT_SMTP_URL` rồi để `core.smtp.host` rỗng hoặc trùng.

### 2.2 Xoay khoá (OPS-06)
Khoá nằm trong env dạng `<phiên bản>:<base64 32 byte>[,...]`; phiên bản cao nhất dùng để mã hoá/ký, phiên bản cũ vẫn giải mã/xác minh được. Áp dụng cho `WEBKIT_KEYS_TOTP` (secret TOTP trong `core.mfa_factors`, và khoá dẫn xuất cho payload job nếu không đặt `WEBKIT_KEYS_JOB_SEAL`) và `WEBKIT_KEYS_JOB_SEAL` (payload job email đã seal trong `core.jobs`).
1. Sinh khoá mới (`openssl rand -base64 32`), thêm vào Secret như phiên bản kế tiếp và GIỮ khoá cũ: `1:<cũ>,2:<mới>`. Rollout lại các pod: pod mới mã hoá bằng v2, vẫn mở được dữ liệu v1.
2. Chạy thử: `webkit rotate-keys --dry-run` (cùng env với pod, ví dụ `kubectl exec` hoặc Job dùng cùng Secret). In số bản ghi theo từng khoá, ví dụ `totp:v1 found=120 rotated=0`.
3. Chạy thật: `webkit rotate-keys [--batch 500]`. Lệnh xử lý theo lô keyset, mỗi UPDATE có điều kiện theo giá trị cũ nên an toàn khi app đang chạy; có thể chạy lại (idempotent), lần sau báo `rotated=0`. `failed>0` nghĩa là có bản ghi không mở được bằng khoá nào trong keyring (kiểm tra thiếu khoá cũ).
4. Kiểm tra `rotate-keys --dry-run` không còn `found` dưới khoá cũ (trừ `job_seal:v<cũ>` của job đã xong chờ retention).
5. Sau khi hết thời hạn của page token/phiên cũ (page token ký bằng khoá cũ hết hạn trong vài giờ) mới gỡ khoá cũ khỏi Secret và rollout lại. Không gỡ khoá cũ trước bước 4.
6. Khoá ký `WEBKIT_KEYS_PAGE_TOKEN`, `WEBKIT_KEYS_CSRF`, `WEBKIT_KEYS_SSO_COOKIE`: chỉ thêm phiên bản mới và rollout; dữ liệu không lưu DB nên không cần `rotate-keys`, khoá cũ chỉ dùng để xác minh tới khi token/cookie hết hạn. `WEBKIT_KEYS_AUDIT_HMAC` không được đổi.

## 3. SLO (OPS-08)
- Khả dụng mặc định 99,5%/tháng (ngân sách lỗi ~3 giờ 36 phút/tháng); chỉnh qua `metrics.prometheusRule.slo.availability`.
- Độ trễ p95: đọc một đối tượng <= 100 ms, danh sách và ghi <= 300 ms (spec 9.2).
- Cảnh báo (PrometheusRule): `WebkitSLOErrorBudgetFastBurn` (đốt 14,4x trong 1 giờ và 5 phút, trực ngay), `WebkitSLOErrorBudgetSlowBurn` (6x trong 6 giờ), cùng 5xx, p95, backlog job, đăng nhập thất bại tăng vọt.
- Khi ngân sách lỗi cạn: đóng băng phát hành tính năng, chỉ nhận bản sửa lỗi.

## 4. Sao lưu và khôi phục (OPS-07, OPS-09)
- Mục tiêu: RPO <= 15 phút, RTO <= 4 giờ. Bản sao lưu mã hoá, nằm ngoài cluster.
- Postgres bật `archive_mode=on`, `archive_command` đẩy WAL lên kho đối tượng ngoài cluster (pgBackRest hoặc WAL-G; `archive_timeout=300`).
- Base backup hằng ngày (CronJob/Operator): `pgbackrest --stanza=webkit --type=full backup` (hoặc incr).
- Khôi phục tới thời điểm (PITR):
  1. Scale Deployment về 0 (hoặc bật maintenance `core.maintenance`).
  2. Dựng instance mới: `pgbackrest --stanza=webkit --type=time "--target=2026-01-01 10:00:00+07" --target-action=promote restore`.
  3. Trỏ `WEBKIT_DB_URL` và `WEBKIT_DB_MIGRATE_URL` về instance mới, chạy `migrate`, scale lên, kiểm `/readyz`.
  4. Kiểm chuỗi audit và số bản ghi quan trọng; ghi lại RPO/RTO thực tế.
- Diễn tập khôi phục mỗi quý trên môi trường staging; lưu biên bản. Bản sao staging dùng `anonymize-copy` (từ chối chạy khi `app.deploy_env=production`).
- Partition audit: CronJob `<release>-partitions` hằng ngày chạy `partitions` bằng role migrate (tạo partition tháng tới, tách partition quá hạn lưu trữ). Theo dõi Job thất bại; nếu lỡ, chạy tay `kubectl create job --from=cronjob/<release>-partitions p-manual`.

## 5. Sự cố bảo mật (SEC-30)
1. Cô lập: bật chế độ bảo trì (`core.maintenance`), chặn nguồn tấn công ở ingress/WAF.
2. Thu hồi: khoá user (IAM), thu hồi phiên và token; `reset-mfa EMAIL` để cấp lại MFA khi cần.
3. Đổi khoá: xoay khoá ký/mã hoá (OPS-06, khoá có số phiên bản; khoá cũ chỉ để xác minh), đổi mật khẩu DB và `WEBKIT_SMTP_URL`, secret SSO.
4. Giữ bằng chứng: xuất audit theo khoảng thời gian (AUD export), không sửa/xoá; sao snapshot DB.
5. Báo cáo theo quy định (72 giờ với dữ liệu cá nhân) và họp rút kinh nghiệm trong 5 ngày làm việc.
6. Thời hạn vá: nghiêm trọng 48 giờ, cao 7 ngày, trung bình 30 ngày.
- Liên hệ lỗ hổng: `/.well-known/security.txt` (`app.security_contact`).

## 6. Sự cố thường gặp
| Triệu chứng | Kiểm tra |
|---|---|
| Pod không Ready | `kubectl logs`, `/readyz` trên cổng 9090 (DB, migration), Job migrate có thành công không |
| 503 `unavailable` ở API ghi | Chế độ bảo trì đang bật (super admin vẫn vào được) |
| Backlog job | `webkit_job_queue_depth`, `webkit_jobs_running`; kiểm worker log, kết nối SMTP |
| Request chậm, pool DB đầy | `webkit_db_pool_wait_*`, alert WebkitDBPoolWaiting; xem mục 10.1 |
| Không tạo được admin đầu tiên | `kubectl exec deploy/<release> -- /webkit create-admin EMAIL`; lệnh in liên kích hoạt dùng một lần |
| Audit không xoá được dữ liệu cũ | CronJob `partitions` chưa chạy / thiếu quyền role migrate |

## 7. Quan sát và SIEM (SEC-27, SEC-29)
- Log JSON stdout có `request_id`, `user_id`, `module`; thu thập bằng agent của cluster. Audit chuyển tiếp theo `audit.forward`.
- Cảnh báo bắt buộc gửi SIEM: gán super admin, dùng tài khoản khẩn cấp (break-glass), tắt MFA, xuất dữ liệu bất thường, đăng nhập thất bại tăng vọt.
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
- Panel: uptime, pod up, request đang xử lý, phiên bản Go; request rate; error rate 5xx/4xx; latency p50/p95/p99 theo route; job queued/running/failed; pool DB; đăng nhập thất bại và 429; sự kiện audit.
- Metric app xuất: `webkit_http_*`, `webkit_db_pool_*`, `webkit_up`, `webkit_uptime_seconds`, `webkit_build_info`, `webkit_client_errors_total`, `webkit_job_queue_depth`, `webkit_jobs_running`, `webkit_jobs_failed_total`, `webkit_audit_events_total`, `webkit_auth_login_failures_total`. Audit ghi cùng transaction nên không có outbox.

## 10. Ý nghĩa cảnh báo (PrometheusRule)
Bật bằng `metrics.prometheusRule.enabled=true`.
| Alert | Mức | Ý nghĩa và hành động |
|---|---|---|
| WebkitHigh5xxRate | critical | Tỉ lệ 5xx > ngưỡng 5 phút. Xem log theo `request_id`, kiểm DB và bản phát hành mới nhất, cân nhắc rollback. |
| WebkitHighP95Latency | warning | p95 > ngưỡng 10 phút. Kiểm pool DB, truy vấn chậm, CPU/throttling. |
| WebkitJobQueueBacklog | warning | Hàng đợi job ứ đọng. Kiểm worker, job thất bại, tăng replica. |
| WebkitFailedLoginSpike | critical | Đăng nhập thất bại tăng vọt, có thể brute force. Xem mục 5, khoá IP/tài khoản, kiểm rate limit. |
| WebkitSLOErrorBudgetFastBurn | critical | Đốt ngân sách lỗi 14,4x (1 giờ và 5 phút). Trực ngay. |
| WebkitSLOErrorBudgetSlowBurn | warning | Đốt 6x trong 6 giờ. Xử lý trong giờ làm việc, cân nhắc đóng băng phát hành. |
| WebkitDBPoolWaiting | warning | Một pod có request chờ kết nối DB (pool đầy) kéo dài 10 phút. Xem mục 10.1. |

### 10.1 Pool DB chờ kết nối
Metric (P4a, lấy từ pgxpool Stat, cộng dồn từ lúc pod chạy):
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
   - migration hoặc ANALYZE đang chạy (xem H3 trong docs/PERF.md).
3. Nếu tải thật sự tăng: tăng `config.db.max_conns` hoặc `replicaCount`. Tổng kết nối là `replicaCount x (max_conns + 1)` cộng các Job, phải nhỏ hơn `max_connections` của Postgres (hoặc pool PgBouncer), chừa khoảng 20%. Xem docs/PERF.md mục "Sizing".
4. `canceled_acquire` tăng mà DB vẫn rảnh: kiểm `statement_timeout` và mạng tới DB (health check `db.health_check_period`).

Cảnh báo chứng chỉ TLS (cần cert-manager, bật `metrics.prometheusRule.enabled=true` và `monitoring.certManagerAlerts.enabled=true`; ngưỡng `warnDays` 21, `criticalDays` 7):
| Alert | Mức | Ý nghĩa và hành động |
|---|---|---|
| WebkitCertificateExpiringSoon | warning | Chứng chỉ hết hạn trong < `warnDays` ngày mà chưa được gia hạn. Kiểm `kubectl describe certificate`, Issuer/ACME, rate limit. |
| WebkitCertificateExpiryCritical | critical | Hết hạn trong < `criticalDays` ngày. Gia hạn ngay (`cmctl renew <name>`) hoặc cấp tay. |
| WebkitCertificateNotReady | warning | Certificate ở trạng thái not Ready 15 phút; thường do challenge/issuer lỗi. |
