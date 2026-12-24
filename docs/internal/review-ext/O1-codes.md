# O1: danh sách mã lỗi API chốt cho i18n phía web (O2)

API chỉ trả tiếng Anh (`title`, `detail`, `errors[].message`). UI dịch theo `code` (kèm `pointer` hoặc `parameter`).
File này là nguồn để O2 viết key i18n. Mọi thay đổi sau sẽ ghi thêm ở cuối file.

## 1. Mã cấp problem (`code`, không đổi so với trước)
| code | status |
|---|---|
| invalid_request | 400 |
| unauthenticated, mfa_required, session_expired, invalid_credentials, account_locked | 401 |
| csrf_failed, permission_denied, reauthentication_required, local_login_disabled, privacy_notice_required | 403 |
| not_found | 404 |
| method_not_allowed | 405 |
| already_exists, invalid_state_transition, in_use, immutable, last_super_admin, self_action_forbidden, idempotency_key_in_progress, not_ready, idp_managed | 409 |
| **etag_mismatch** | 412 |
| payload_too_large | 413 |
| unsupported_media_type | 415 |
| validation_failed, idempotency_key_reused, batch_too_large, batch_failed, weak_password, breached_password, invalid_token | 422 |
| if_match_required | 428 |
| rate_limited | 429 |
| internal | 500 |
| unavailable | 503 |
| inventory.already_archived (module mẫu) | 409 |

## 2. Thống nhất mã "phiên bản cũ"
- Chỉ dùng **`etag_mismatch`**: cả 412 của endpoint đơn lẻ và mã từng mục (`errors[].code` / `results[].code`) của thao tác hàng loạt.
- `precondition_failed` **bị bỏ**. Server không trả mã này nữa. UI nên coi `precondition_failed` là alias của `etag_mismatch` trong một bản phát hành để an toàn (tuỳ chọn).

## 3. Mã lỗi trường (`errors[].code` trong 422 validation_failed)
required, invalid_format, too_short, too_long, out_of_range, not_in_enum, unknown_field, read_only_field, duplicate,
not_found_reference, not_allowed_parent, not_allowed_type, invalid_token, weak_password, breached_password, forbidden.

Quy ước vị trí:
- Lỗi trường trong body: `pointer` theo RFC 6901 (ví dụ `/email`). Lỗi ở gốc body: `pointer: ""`.
- Lỗi tham số query hoặc path: `parameter` (ví dụ `parameter: "q"`), không dùng `pointer`.
- Luồng chấp nhận lời mời (`POST /auth/invitations:accept` và tương đương) báo lỗi mật khẩu tại `/password`. Đổi mật khẩu (`PUT /me/password`, reset) báo tại `/new_password`.

## 4. Mã từng mục của thao tác hàng loạt (`errors[].code` của batch_failed, `results[].code` của per_item)
Giống mã của endpoint đơn lẻ tương ứng: not_found, permission_denied, etag_mismatch, invalid_state_transition,
self_action_forbidden, last_super_admin, immutable, idp_managed, already_exists, validation_failed, internal.

## 5. Trường mở rộng của problem
- `required_permission`: luôn là mã permission (ví dụ `user:manage`). Không bao giờ chứa mã vai trò.
- **Mới:** `required_role` (403 permission_denied): mã vai trò cần có khi thao tác đòi vai trò chứ không đòi permission. Hiện chỉ có giá trị `super_admin`. UI dịch bằng key riêng, ví dụ "Cần vai trò super admin".
- Giữ nguyên: `conflicting_id` (409 already_exists), `violating_count` (409 in_use), `count`/`max` (batch_too_large).
