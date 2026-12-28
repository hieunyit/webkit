# `go/platform/errors`

Tier: stable. Import: `apierr "github.com/hieunyit/webkit/go/platform/errors"`. Source: [facade](../../../../go/platform/errors/errors.go), [implementation](../../../../go/internal/platform/errors/errors.go). Example: [example_test.go](../../../../go/platform/errors/example_test.go).

Every API error is `application/problem+json`:

```json
{"code":"validation_failed","detail":"1 invalid field(s)","errors":[{"code":"required","message":"Required field","pointer":"/name"}],"instance":"/api/v1/items","status":422,"title":"Validation failed","type":"/errors/validation_failed"}
```

`type` is `app.base_url` + `/errors/<code>`; `request_id` is added when the request has one. Messages are always in English; the UI translates by `code` and `pointer`/`parameter`.

## Constructors

| Function | Status / code |
|---|---|
| `InvalidRequest(detail)` | 400 `invalid_request` |
| `Unauthenticated()` | 401 `unauthenticated` |
| `PermissionDenied(perm)`, `RoleRequired(role)` | 403 `permission_denied` (with `required_permission` or `required_role`) |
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
| `Internal(cause)` | 500 `internal` (503 when the DB is overloaded) |
| `Unavailable(sec)` | 503 `unavailable` + `Retry-After` |

`Field(pointer, code, message)` is for a body field (JSON pointer), `Param(name, code, message)` for query/path. Field codes: `FieldRequired`, `FieldInvalidFormat`, `FieldTooShort`, `FieldTooLong`, `FieldOutOfRange`, `FieldNotInEnum`, `FieldUnknownField`, `FieldReadOnlyField`, `FieldDuplicate`, `FieldNotFoundReference`, `FieldNotAllowedParent`, `FieldNotAllowedType`. The `Code*` constants also include `CodeBatchTooLarge`, `CodeBatchFailed`, `CodeStorageQuotaExceeded`, `CodeFileTypeNotAllowed`, `CodeFileInfected`.

## Module codes

```go
func Register(code string, status int, title string)
func RegisterI18n(code string, status int, titleVI, titleEN string)
func New(code string) *Error
```

Register in `Init` or `init`, then use `apierr.New("item.locked")`. `*Error` has `With(k, v)`, `WithTitle`, `WithDetail`, `WithCause`, `WithHeader`.

```go
apierr.RegisterI18n("item.locked", http.StatusConflict, "Mục đang bị khoá", "Item is locked")
```

## Reading and writing errors

- `As(err)`, `HasCode(err, code)`.
- `From(err)`: an `*Error` stays as it is; `module.PermissionError`/`ErrPermissionDenied` → 403, `module.ErrNotFound` → 404, `ErrReauthenticationRequired` → 403; deadline, statement/lock timeout, deadlock, serialization → 503; everything else → 500. **DB constraint violations are not mapped**, the module handles them ([db](db.md)).
- `Write(w, r, err)` (in a handler prefer `httpx.Fail`). Statuses from 500 up drop `detail`; `Cause` is never sent to the client.
- `RequestID(ctx)`, `LocaleFromRequest(r)` (`vi` or `en`).

## Pitfalls

- `New` with an unregistered code is not a valid error for clients; always call `Register` first.
- Do not put internal error strings in `WithDetail`.
