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

## 3. SLO (OPS-08)
- Khả dụng mặc định 99,5%/tháng (ngân sách lỗi ~3 giờ 36 phút/tháng); chỉnh qua `metrics.prometheusRule.slo.availability`.
- Độ trễ p95: đọc một đối tượng <= 100 ms, danh sách và ghi <= 300 ms (spec 9.2).
- Cảnh báo (PrometheusRule): `WebkitSLOErrorBudgetFastBurn` (đốt 14,4x trong 1 giờ và 5 phút, trực ngay), `WebkitSLOErrorBudgetSlowBurn` (6x trong 6 giờ), cùng 5xx, p95, backlog job, backlog outbox audit, đăng nhập thất bại tăng vọt.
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
| Backlog job / outbox audit | `webkit_job_queue_depth`, `webkit_audit_outbox_pending`; kiểm worker log, kết nối SMTP/forward |
| Không tạo được admin đầu tiên | `kubectl exec deploy/<release> -- /webkit create-admin EMAIL`; lệnh in liên kích hoạt dùng một lần |
| Audit không xoá được dữ liệu cũ | CronJob `partitions` chưa chạy / thiếu quyền role migrate |

## 7. Quan sát và SIEM (SEC-27, SEC-29)
- Log JSON stdout có `request_id`, `user_id`, `module`; thu thập bằng agent của cluster. Audit chuyển tiếp theo `audit.forward`.
- Cảnh báo bắt buộc gửi SIEM: gán super admin, dùng tài khoản khẩn cấp (break-glass), tắt MFA, xuất dữ liệu bất thường, đăng nhập thất bại tăng vọt.
- CI chạy DAST (OWASP ZAP baseline) trên bản build, SAST/quét phụ thuộc/bí mật, SBOM SPDX gắn cosign.
