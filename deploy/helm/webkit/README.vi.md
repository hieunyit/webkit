# Helm chart webkit

[English](README.md) · **Tiếng Việt**

Chart triển khai một ứng dụng webkit: Deployment, Job migrate (hook `pre-install,pre-upgrade`), CronJob tạo/tách partition audit, NetworkPolicy, PodDisruptionBudget, và tuỳ chọn CronJob kiểm chuỗi hash audit, Ingress, ServiceMonitor, PrometheusRule, dashboard Grafana.

> **Chưa publish** lên OCI registry. Cài từ checkout của repo. Image xem ở [phát hành](../../../docs/vi/RELEASING.md).

## Cần có trước

- Kubernetes >= 1.26, PostgreSQL và Redis (chart không cài hai dịch vụ này).
- Secret `webkit-secrets` (`secrets.existingSecret`) cho pod ứng dụng: bắt buộc `WEBKIT_DB_URL`, `WEBKIT_REDIS_URL`; production cần thêm các khoá trong `secrets.appKeys`.
- Secret `webkit-migrate-secrets` (`secrets.migrateSecret`) chỉ có `WEBKIT_DB_MIGRATE_URL` (role DDL, cần `CREATEROLE` để tạo role cho plugin).
- Mật khẩu DB của từng plugin (`pluginDB`). Argo CD hoặc công cụ dùng `helm template` phải đặt `pluginDB.existingSecret`.

## Cài đặt

```sh
helm lint deploy/helm/webkit --strict
helm upgrade --install webkit deploy/helm/webkit -n <ns> -f my-values.yaml
```

Đặt ít nhất `config.app.base_url`, `image.tag` hoặc `image.digest`, `ingress`, và CIDR trong `networkPolicy.egress` (mặc định chặn mọi egress ngoài danh sách).

## Kiểm chuỗi hash audit

| Khoá | Mặc định | Ý nghĩa |
|---|---|---|
| `auditVerify.enabled` | `false` | CronJob chạy `audit-verify` (chỉ đọc) bằng Secret và ConfigMap của app. Bật cùng `config.audit.tamper_evidence: hash_chain`. |
| `auditVerify.schedule` | `47 3 * * *` | Đặt lệch `partitions.schedule`: trong lúc kiểm, DDL trên partition phải chờ. |
| `auditVerify.args` | `["audit-verify","--json"]` | Thêm `--anchor`, `<seq>:<hash>` để đối chiếu với neo giữ ngoài database. |
| `auditVerify.activeDeadlineSeconds` | `3600` | Chuỗi lớn kiểm không kịp thì Job thất bại. |

Job thất bại nghĩa là chuỗi sai hoặc không kiểm được ([cách xử lý](../../../docs/vi/guides/audit-hash-chain.md#khi-kiểm-thất-bại)). Cảnh báo `WebkitAuditVerifyFailed` cần `metrics.prometheusRule.enabled` và **kube-state-metrics** trong cluster.

## Tham chiếu

- [values.yaml](values.yaml) (có chú thích từng khoá), [values.schema.json](values.schema.json).
- Khoá dưới `config:` được render thành `webkit.yaml`: [tham chiếu cấu hình](../../../docs/vi/reference/config.md). Không đặt bí mật ở đây.
- [Runbook](../../../docs/vi/runbook.md) (cài đặt, nâng cấp, rollback) và [hướng dẫn nâng cấp](../../../docs/vi/guides/upgrading.md).
