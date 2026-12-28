# `go/platform/errors`

Tier: stable. Import: `apierr "github.com/hieunyit/webkit/go/platform/errors"`. Nguồn: [facade](../../../../go/platform/errors/errors.go), [cài đặt](../../../../go/internal/platform/errors/errors.go). Ví dụ: [example_test.go](../../../../go/platform/errors/example_test.go).

Mọi lỗi API là `application/problem+json`:

```json
{"code":"validation_failed","detail":"1 invalid field(s)","errors":[{"code":"required","message":"Required field","pointer":"/name"}],"instance":"/api/v1/items","status":422,"title":"Validation failed","type":"/errors/validation_failed"}
```

`type` là `app.base_url` + `/errors/<code>`; có thêm `request_id` khi request có. Thông báo luôn tiếng Anh; UI dịch theo `code` và `pointer`/`parameter`.

## Hàm tạo lỗi

| Hàm | Status / code |
|---|---|
| `InvalidRequest(detail)` | 400 `invalid_request` |
| `Unauthenticated()` | 401 `unauthenticated` |
| `PermissionDenied(perm)`, `RoleRequired(role)` | 403 `permission_denied` (kèm `required_permission` hoặc `required_role`) |
| `NotFound()` | 404 `not_found` |
| `AlreadyExists(conflictingID)` | 409 `already_exists` + `conflicting_id` |
| `InvalidStateTransition(detail)` | 409 `invalid_state_transition` |
| `InUse(violatingCount)` | 409 `in_use` + `violating_count` |
| `Immutable()` | 409 `immutable` |
| `ETagMismatch()` | 412 `etag_mismatch` |
| `IfMatchRequired()` | 428 `if_match_required` |
| `PayloadTooLarge()` | 413 `payload_too_large` |
| `UnsupportedMediaType()` | 415 `unsupported_media_type` |
| `Validation(fields...)` | 422 `validation_failed` |
| `RateLimited(sec)` | 429 `rate_limited` + `Retry-After` |
| `Internal(cause)` | 500 `internal` (quá tải DB thì 503) |
| `Unavailable(sec)` | 503 `unavailable` + `Retry-After` |

`Field(pointer, code, message)` cho trường body (JSON pointer), `Param(name, code, message)` cho query/path. Mã trường: `FieldRequired`, `FieldInvalidFormat`, `FieldTooShort`, `FieldTooLong`, `FieldOutOfRange`, `FieldNotInEnum`, `FieldUnknownField`, `FieldReadOnlyField`, `FieldDuplicate`, `FieldNotFoundReference`, `FieldNotAllowedParent`, `FieldNotAllowedType`. Hằng `Code*` gồm cả `CodeBatchTooLarge`, `CodeBatchFailed`, `CodeStorageQuotaExceeded`, `CodeFileTypeNotAllowed`, `CodeFileInfected`.

## Mã riêng của module

```go
func Register(code string, status int, title string)
func RegisterI18n(code string, status int, titleVI, titleEN string)
func New(code string) *Error
```

Đăng ký trong `Init` hoặc `init`, rồi `apierr.New("item.locked")`. `*Error` có `With(k, v)`, `WithTitle`, `WithDetail`, `WithCause`, `WithHeader`.

```go
apierr.RegisterI18n("item.locked", http.StatusConflict, "Mục đang bị khoá", "Item is locked")
```

## Đọc và ghi lỗi

- `As(err)`, `HasCode(err, code)`.
- `From(err)`: `*Error` giữ nguyên; `module.PermissionError`/`ErrPermissionDenied` → 403, `module.ErrNotFound` → 404, `ErrReauthenticationRequired` → 403; deadline, statement/lock timeout, deadlock, serialization → 503; còn lại → 500. **Vi phạm ràng buộc DB không được map**, module tự xử lý ([db](db.md)).
- `Write(w, r, err)` (trong handler ưu tiên `httpx.Fail`). Status từ 500 trở lên bỏ `detail`; `Cause` không bao giờ gửi cho client.
- `RequestID(ctx)`, `LocaleFromRequest(r)` (`vi` hoặc `en`).

## Bẫy

- `New` với mã chưa đăng ký không phải lỗi hợp lệ cho client; luôn `Register` trước.
- Đừng đưa chuỗi lỗi nội bộ vào `WithDetail`.
