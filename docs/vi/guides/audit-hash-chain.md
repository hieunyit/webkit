# Chuỗi hash audit (`audit.tamper_evidence`)

Bật chuỗi hash, mỗi sự kiện audit mới mang một HMAC phủ mọi cột của nó và nối với sự kiện trước. Người sửa được bảng nhưng không có khoá thì không tính lại được chuỗi.

Mặc định là `none` (tắt): chuỗi cần một khoá, và mọi thao tác ghi có audit phải xếp hàng trên đầu chuỗi ([thông lượng](postgres-tuning.md#thông-lượng-của-chuỗi-hash-audit)).

## Bật

1. Tạo khoá: `openssl rand -base64 32`, đặt vào env `WEBKIT_KEYS_AUDIT_HMAC`. Khoá không được nằm trong `webkit.yaml`.
2. Đặt `audit.tamper_evidence: hash_chain` (hoặc env `WEBKIT_AUDIT_TAMPER_EVIDENCE=hash_chain`). Với Helm: `config.audit.tamper_evidence: hash_chain`; chart đọc khoá từ Secret (`secrets.auditHmacKey`).
3. Triển khai lại.

Không đổi khoá sau khi đã dùng: sự kiện cũ sẽ không kiểm được nữa. Bật chuỗi mà thiếu khoá thì app từ chối khởi động.

## Cảnh báo lúc khởi động

Khi `app.deploy_env=production` và `audit.tamper_evidence` chưa được đặt ở cả `webkit.yaml` lẫn env, app ghi một dòng `WARN` bắt đầu bằng `config audit.tamper_evidence:`. Cảnh báo này không chặn khởi động, kể cả khi `config.strict=true`.

| Giá trị | Chuỗi | Cảnh báo ở production |
|---|---|---|
| không đặt | tắt | có |
| `none` | tắt | không: bạn đã chọn tắt |
| `hash_chain` | bật | không |

Với Helm, `config.audit.tamper_evidence: ""` (mặc định của chart) là "chưa đặt": khoá không được ghi vào `webkit.yaml`, và ghi chú sau `helm install` hoặc `helm upgrade` nói chuỗi chưa bật. Values cũ có `none` (chép từ mặc định trước đây, hoặc giữ lại bởi `helm upgrade --reuse-values`) được tính là đã chọn, nên không có cảnh báo: kiểm `helm get values <release> --all` nếu bạn chưa từng chủ động chọn.
