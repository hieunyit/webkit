# Đẩy audit ra kho log ngoài (`audit.forward`)

Mỗi bản ghi audit, trong cùng transaction, sinh một event outbox `core.audit.recorded`. Subscription `audit.forward` (của component audit) đọc lại bản ghi đó rồi đẩy ra đích được cấu hình.

Chống sửa bản ghi audit ngay trong database là một cấu hình riêng: [chuỗi hash audit](audit-hash-chain.md).

## Cấu hình (`webkit.yaml` hoặc Helm `config.audit`)
| Khoá | Mặc định | Ý nghĩa |
|---|---|---|
| `audit.forward` | `""` (tắt) | `stdout`: JSON lines ra stdout, để agent log của node thu (Fluent Bit). `http://…`, `https://…`: POST từng lô NDJSON. |
| `audit.forward_include_pii` | `false` | Thêm dữ liệu `audit_pii` (tên, email người thực hiện, IP, user agent). Mặc định không gửi. |
| `audit.forward_batch_size` | `100` | Số event trong một lô (1..1000). |
| `audit.forward_timeout` | `10s` | Timeout của mỗi lần gọi HTTP. |
| `audit.forward_max_attempts` | `10` | Số lần thử qua outbox trước khi đưa vào dead-letter. |
| `audit.forward_tls_verify` | `true` | Kiểm chứng chỉ TLS. Chỉ tắt trong môi trường thử nghiệm. |
| `audit.forward_ca_file` | `""` | File PEM chứa CA bổ sung. |
| `audit.forward_auth_header` | `Authorization` | Tên header xác thực. |
| `audit.forward_auth_env` | `WEBKIT_AUDIT_FORWARD_AUTH` | Biến môi trường (secret) chứa giá trị header, ví dụ `Bearer …`. Không có thì không gửi header. |

Giá trị `audit.forward` không hợp lệ sẽ làm app từ chối khởi động. Với đích HTTP, mở egress `networkPolicy.egress.siem`.

## Định dạng
Mỗi event là một dòng JSON:

```json
{"schema":"webkit.audit.v1","source":"webkit","host":"<pod>","idempotency_key":"<audit event id>","event":{ AuditEvent như GET /audit-events/{id} }}
```

Khi `forward_include_pii=false`, các trường `event.actor.name`, `event.actor.email`, `event.ip` và `event.user_agent` để trống.

Với đích HTTP:
- Body có `Content-Type: application/x-ndjson`.
- Header `Idempotency-Key` là sha256 của danh sách id trong lô.
- Bên nhận dedupe theo `idempotency_key`.

## Bảo đảm giao nhận
- **Ít nhất một lần.** Lô thành công khi đích trả 2xx.
- **Thử lại trong cùng lần gọi.** Lỗi mạng, 408, 429 và 5xx được thử lại tối đa 3 lần, backoff 250 ms rồi 500 ms, cộng jitter.
- **Thử lại qua outbox.** Sau đó outbox thử lại cả lô với backoff luỹ thừa, tính từ `jobs` base backoff.
- **Dead-letter.** Hết `forward_max_attempts` lần thì delivery chuyển `status='failed'` trong `core.event_deliveries`, và được giữ 30 ngày.
- **Chạy lại dead-letter:** `UPDATE core.event_deliveries SET status='pending', attempt=0, next_attempt_at=now() WHERE subscription='audit.forward' AND status='failed';`
- **Tắt forward khi còn delivery tồn.** Các delivery còn lại sẽ lỗi `disabled`, rồi vào dead-letter. Chúng không bị bỏ âm thầm.

## Metric
- `webkit_audit_outbox_pending`: số delivery `audit.forward` đang chờ hoặc đang chạy.
- `webkit_audit_outbox_oldest_pending_seconds`: độ trễ, tức tuổi của event cũ nhất còn chờ.
- `webkit_audit_outbox_dead_letter`: số delivery đã bỏ cuộc.
- `webkit_audit_forward_failures_total{reason}`: reason gồm `network`, `timeout`, `http_4xx`, `http_5xx`, `disabled`, `load`.
- `webkit_audit_forwarded_total`.

Luật cảnh báo nằm trong `deploy/helm/webkit/templates/prometheusrule.yaml`.

## Sự kiện bảo mật
`webkit_security_events_total{action}` tăng khi ghi audit các action sau:

| Label | Action audit |
|---|---|
| `sso.break_glass` | `sso.break_glass` |
| `rbac.super_admin_granted` | `role_binding.created` có `changes.role_code=super_admin` |
| `mfa.reset` | `auth.mfa_reset`, `user.mfa_reset` |
| `mfa.disabled` | `auth.mfa_factor_removed` |
| `security.bulk_read` | `security.bulk_read` |
| `export.created` | `dataio.export.create`, `dataio.export.sync` |
| `export.downloaded` | `dataio.export.download` |
| `sso.id_token_invalid` | `sso.id_token_invalid` |

Riêng `sso.id_token_invalid`: metric đếm mọi lần ID token hoặc logout token sai. Bản ghi audit thì giới hạn 10 bản ghi mỗi phút cho mỗi provider trên mỗi pod.
