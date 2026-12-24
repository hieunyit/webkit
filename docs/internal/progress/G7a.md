# G7a, sửa lỗi bảo mật (deploy, platform, webkit, migrations)
- H1: bỏ envFrom ở deployment; secrets.appKeys map từng key (optional). URL migrate ở Secret riêng `secrets.migrateSecret` (mặc định webkit-migrate-secrets), chỉ job-migrate và cronjob-partitions dùng. CI grep thêm envFrom; deploy/helm/check-secrev.sh. helm lint --strict, template, kubeconform sạch.
  - Nâng cấp: người vận hành phải tạo Secret webkit-migrate-secrets (key WEBKIT_DB_MIGRATE_URL) và bỏ key này khỏi webkit-secrets. NOTES.txt chưa cập nhật nội dung này.
- M7: values trusted_proxies mặc định 10/8, 172.16/12, 192.168/16, fc00::/7; configmap.yaml fail nếu ingress bật mà rỗng; serve.go cảnh báo (warnNoTrustedProxies).
- H2: go/platform/keys/seal.go (Seal/Open AES-GCM, khoá dẫn xuất theo purpose). go/webkit/defaults.go: queuedMailer chỉ đưa `sealed` vào payload. Sửa nhỏ go/core/notify/notify.go (field Sealed, SealedContent, Service.Opener, giải mã trong HandleSendEmail). go/core/jobs/redact.go: JobRecord.MarshalJSON ẩn payload notify.send_email.
- M1: go/platform/idempotency: carriesSecret() bỏ qua lưu (Abort) cho /api-tokens, /scim-tokens, /tokens, /mfa-factors, /recovery-codes:regenerate và Cache-Control no-store.
- M5 (quyền): migration 202612111200_audit_partitions_revoke.sql. Sửa nhỏ go/core/audit/dynamic.go: ensurePartition thêm GRANT INSERT, SELECT cho webkit_app. Chưa làm: HMAC chain và chain head (thuộc go/core/audit).
- Test: TestSECREV_M1_*, TestSECREV_H2_* (keys, webkit, jobs), TestSECREV_M5_*, TestSECREV_M7_*, check-secrev.sh (H1/M7 chart).
- Low trong vùng: L1 chưa làm (cần sửa rbac/iam).
