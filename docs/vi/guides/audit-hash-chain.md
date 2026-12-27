# Chuỗi hash audit (`audit.tamper_evidence`)

Bật chuỗi hash, mỗi sự kiện audit mới mang một HMAC nối với sự kiện trước. HMAC phủ các cột của sự kiện trong `core.audit_events`, trừ `id` (và chính `event_hash`); IP, user agent, tên và email người thực hiện được phủ qua `pii_digest`. Người sửa được bảng nhưng không có khoá thì không tính lại được chuỗi.

Hai giới hạn cần biết trước khi bật:

- Chuỗi chỉ gồm sự kiện ghi lúc đang bật. Sự kiện có sẵn (hoặc ghi lúc tắt) nằm ngoài chuỗi và không được kiểm.
- Bật chuỗi không tự phát hiện gì. Hàm kiểm chuỗi (`VerifyChain`) hiện chỉ được gọi trong test: chưa có lệnh hay API nào để người vận hành chạy nó.

Mặc định là `none` (tắt): chuỗi cần một khoá, và mọi thao tác ghi có audit phải xếp hàng trên đầu chuỗi ([thông lượng](postgres-tuning.md#thông-lượng-của-chuỗi-hash-audit)).

## Bật

1. Tạo khoá: `openssl rand -base64 32`, đặt vào env `WEBKIT_KEYS_AUDIT_HMAC`. Khoá không được nằm trong `webkit.yaml`.
2. Đặt `audit.tamper_evidence: hash_chain` (hoặc env `WEBKIT_AUDIT_TAMPER_EVIDENCE=hash_chain`). Với Helm: `config.audit.tamper_evidence: hash_chain`; chart đọc khoá từ Secret (`secrets.auditHmacKey`).
3. Triển khai lại.

Không thay khoá một mình; xem [xoay khoá](#xoay-khoá). Bật chuỗi mà thiếu khoá thì app từ chối khởi động. `audit.tamper_evidence` được đặt nhưng rỗng (`""` hoặc null trong `webkit.yaml`, hay env `WEBKIT_AUDIT_TAMPER_EVIDENCE` rỗng) cũng bị từ chối: ghi `none` hoặc `hash_chain`, hoặc bỏ hẳn khoá và env.

## Xoay khoá

Đặt khoá mới vào `WEBKIT_KEYS_AUDIT_HMAC` và khoá cũ vào `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` (nhiều khoá phân cách bằng dấu phẩy; chỉ đặt qua env). Giữ mỗi khoá cũ chừng nào còn giữ sự kiện ký bằng nó, và bảo vệ như khoá hiện tại: app vẫn chấp nhận hash tính bằng khoá cũ. Thiếu khoá cũ thì các sự kiện đó không qua được kiểm chuỗi.

Với Helm, chart không map sẵn biến này. Thêm khoá vào Secret, rồi khai qua `extraEnv`:

```yaml
extraEnv:
  - name: WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS
    valueFrom:
      secretKeyRef:
        name: webkit-secrets  # secrets.existingSecret
        key: WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS
```

Cách khác là thêm tên biến vào `secrets.appKeys` (Helm thay cả danh sách, nên giữ lại các tên mặc định).

Khi có plugin ghi audit, pod chưa biết khoá mới sẽ cách ly entry plugin do pod đã đổi khoá xếp hàng. Để tránh, xoay qua hai lần rollout: lần đầu thêm khoá mới vào `WEBKIT_KEYS_AUDIT_HMAC_PREVIOUS` và giữ nguyên khoá hiện tại; lần sau đổi chỗ hai khoá.

## Cảnh báo lúc khởi động

Khi `app.deploy_env=production` và `audit.tamper_evidence` chưa được đặt ở cả `webkit.yaml` lẫn env, app ghi một dòng `WARN` bắt đầu bằng `config audit.tamper_evidence:`. Cảnh báo này không chặn khởi động, kể cả khi `config.strict=true`.

Dòng này, và việc từ chối giá trị rỗng, xảy ra khi app khởi tạo đầy đủ: `serve` (pod app) và các lệnh `create-admin`, `reset-mfa`, `maintenance`, `rotate-keys`, `routes`. Lệnh `migrate` và `partitions` (Job và CronJob của Helm) không kiểm khoá này.

| Giá trị | Chuỗi | Cảnh báo ở production |
|---|---|---|
| không đặt | tắt | có |
| `none` | tắt | không: bạn đã chọn tắt |
| `hash_chain` | bật | không |
| đặt nhưng rỗng | app từ chối khởi động | |

Với Helm, `config.audit.tamper_evidence: ""` (mặc định của chart) là "chưa đặt": khoá không được ghi vào `webkit.yaml`, và ghi chú sau `helm install` hoặc `helm upgrade` nói chuỗi chưa bật. Values cũ có `none` (chép từ mặc định trước đây, hoặc giữ lại bởi `helm upgrade --reuse-values`) được tính là đã chọn, nên không có cảnh báo: kiểm `helm get values <release> --all` nếu bạn chưa từng chủ động chọn.
