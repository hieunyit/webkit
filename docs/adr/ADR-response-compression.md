# ADR: Nén response (không gzip on-the-fly cho API)

- **Trạng thái:** Chấp nhận 2026-12-23 (owner giữ mặc định PRF-Q1). Danh sách route bên dưới vẫn cần Security rà soát trước khi merge.
- **Ngày:** 2026-12-23

## Bối cảnh

Lõi hiện không nén response. Từ PR #89 app có thể tự terminate TLS (`tls.cert_file`/`tls.key_file`), nên có triển khai không có ingress. API trả một số secret một lần (token API, secret TOTP, mã khôi phục, credential máy) và `csrf_token` của phiên, trong cùng body JSON với dữ liệu do client điều khiển. Pod có giới hạn 512Mi bộ nhớ và 1000m CPU, cùng chia với argon2 và mã hoá JSON.

## Phương án

1. **Nén ở ingress/CDN.** Ingress nén chỉ asset tĩnh (`text/html`, `text/css`, `application/javascript`, `image/svg+xml`). Ưu: không tốn CPU/RSS của app, có brotli. Nhược: ingress-nginx nén theo MIME toàn cục (gzip/brotli trong ConfigMap), không loại trừ theo path nếu không dùng snippet (mặc định tắt, CVE-2021-25742); vì vậy KHÔNG đưa `application/json` vào danh sách. Nén API JSON chỉ làm được ở CDN/proxy có allow-list theo path. Không có khi app tự terminate TLS.
2. **Middleware gzip on-the-fly trong app.** Ưu: bật mặc định ở mọi nơi. Nhược: (a) BREACH: trộn dữ liệu kẻ tấn công kiểm soát (query phản chiếu, từ khoá tìm kiếm) với secret cùng body cho phép đoán dần qua kích thước; (b) export CSV/NDJSON cần flush theo chunk, middleware phải giữ `http.Flusher`, `Content-Length`, `Range`, và buffer làm tăng RSS; (c) CPU nén tranh với argon2/JSON; (d) khó loại trừ route an toàn hơn ingress.
3. **Tiền nén tĩnh (build time).** Sinh `.gz`/`.br` cho asset web một lần lúc build, app chọn theo `Accept-Encoding`. An toàn BREACH vì nội dung tĩnh không chứa secret; không tốn CPU lúc chạy. Triển khai ở PRF-04.

## Quyết định

- **Không thêm gzip middleware on-the-fly cho API JSON** trong lõi (loại phương án 2).
- Tài liệu hoá yêu cầu ingress/CDN (phương án 1): chỉ nén asset tĩnh (html, css, js, svg); **không nén `application/json`** ở ingress-nginx. Nén API chỉ ở CDN/proxy có allow-list theo path, và không bao giờ cho các route trong danh sách dưới. Mẫu annotation nằm dạng comment trong `deploy/helm/webkit/values.yaml`, không bật mặc định. `NOTES.txt` nhắc người triển khai.
- App terminate TLS trực tiếp hoặc không có ingress: dùng nén tĩnh (PRF-04) cho asset. API vẫn không nén.
- Không đổi hành vi runtime trong PR này.

## Route không nén (sinh từ `api/core.openapi.yaml`)

Body chứa secret một lần hoặc token chống CSRF:

| Route | Secret trong response |
|---|---|
| `POST /auth/sessions` | `csrf_token` |
| `GET /auth/sessions/current` | `csrf_token` |
| `POST /auth/sessions/current:verifyMfa` | `csrf_token` |
| `POST /auth/sessions/current:enrollMfa` | `secret`, `otpauth_uri` (TOTP) |
| `POST /auth/sessions/current:confirmMfa` | `recovery_codes`, `csrf_token` |
| `POST /auth/sessions/current:confirmLink` | `csrf_token` |
| `POST /auth/password-resets`, `POST /auth/invitation-acceptances` | `csrf_token` (phiên mới) |
| `POST /me/mfa-factors` | `secret`, `otpauth_uri` |
| `POST /me/recovery-codes:regenerate` | `recovery_codes` |
| `POST /me/api-tokens` | token API vừa tạo |
| `POST /service-accounts/{service_account_id}/tokens` | token API vừa tạo |
| `POST /scim-tokens` | `token` (SCIM, trả một lần) |
| `POST /auth/machine-enrollments`, `POST /auth/machine-renewals` | `token`, `certificate_pem` |

Quy tắc đơn giản cho ingress: không nén mọi response của `/api/v1/auth/*` và `POST /api/v1/me/{api-tokens,mfa-factors,recovery-codes:regenerate}`, `POST /api/v1/service-accounts/*/tokens`, `POST /api/v1/scim-tokens`. `GET /me/personal-data` (DSAR) chứa PII, không phải secret xác thực; để theo chính sách của người vận hành.

Tái sinh danh sách khi OpenAPI đổi (người sau chạy lại và so với bảng):

```
awk '/^  \/[^ ]*:$/{p=$1} /^    (get|post|put|patch|delete):/{m=$1}
     /(ApiTokenCreated|ScimToken|token:|csrf_token|recovery_codes|otpauth|MachineCredential|certificate_pem)/{print p, m}' \
  api/core.openapi.yaml | sort -u
```

(Awk liệt kê cả schema dùng chung; lọc tay các dòng thuộc schema không nằm trong response.)

## Hệ quả

- API trả JSON không nén khi không có ingress nén. Chấp nhận được với payload hiện tại (trang mặc định 50 dòng); đo lại ở PRF-07.
- Người vận hành phải cấu hình ingress; runbook có checklist xác minh.
- Cache proxy phải gửi `Vary: Accept-Encoding` cho asset tĩnh.
- Route mới trả secret phải được thêm vào bảng trên trong cùng PR.

## Điều kiện xem lại

Xem lại (gồm việc nén API JSON, chỉ ở CDN/proxy có allow-list theo path) khi có số đo CPU/RSS thật (PRF-07) cho thấy payload JSON lớn là điểm nghẽn băng thông, **và** có danh sách route an toàn được Security xác nhận. Khi đó cân nhắc nén có lựa chọn route (allow-list), không bật toàn cục.
