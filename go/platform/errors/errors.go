// Package errors is the public, module-facing view of the API error model (RFC 9457 problem+json, tab API section 6).
// Import as: apierr "github.com/hieunyit/webkit/go/platform/errors".
//
// It re-exports the implementation in go/internal/platform/errors (same types, so errors.As and apierr.As work
// across both). Framework-only wiring (base URL, request id injection) and constructors for core-only codes
// (login, MFA, CSRF, SSO, last super admin...) are deliberately not exported here: see docs/en/guides/public-api.md.
package errors

import (
	"context"
	"net/http"

	impl "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// Error is the API error. Extra holds extension members (required_permission, conflicting_id, violating_count).
type Error = impl.Error

// FieldError is one entry of errors[] in a 422 validation_failed (Pointer for body fields, Parameter for query/path).
type FieldError = impl.FieldError

// Stable API error codes a module may return or test for (tab API, section 6.2).
const (
	CodeInvalidRequest         = impl.CodeInvalidRequest
	CodeUnauthenticated        = impl.CodeUnauthenticated
	CodePermissionDenied       = impl.CodePermissionDenied
	CodeNotFound               = impl.CodeNotFound
	CodeAlreadyExists          = impl.CodeAlreadyExists
	CodeInvalidStateTransition = impl.CodeInvalidStateTransition
	CodeInUse                  = impl.CodeInUse
	CodeImmutable              = impl.CodeImmutable
	CodeETagMismatch           = impl.CodeETagMismatch
	CodeIfMatchRequired        = impl.CodeIfMatchRequired
	CodePayloadTooLarge        = impl.CodePayloadTooLarge
	CodeUnsupportedMediaType   = impl.CodeUnsupportedMediaType
	CodeValidationFailed       = impl.CodeValidationFailed
	CodeRateLimited            = impl.CodeRateLimited
	CodeInternal               = impl.CodeInternal
	CodeUnavailable            = impl.CodeUnavailable
	CodeBatchTooLarge          = impl.CodeBatchTooLarge
	CodeBatchFailed            = impl.CodeBatchFailed
	// R3: storage and uploads (module.Storage, go/platform/upload).
	CodeStorageQuotaExceeded = impl.CodeStorageQuotaExceeded
	CodeFileTypeNotAllowed   = impl.CodeFileTypeNotAllowed
	CodeFileInfected         = impl.CodeFileInfected
)

// Stable field error codes for 422 validation_failed (tab API, section 6.2).
const (
	FieldRequired          = impl.FieldRequired
	FieldInvalidFormat     = impl.FieldInvalidFormat
	FieldTooShort          = impl.FieldTooShort
	FieldTooLong           = impl.FieldTooLong
	FieldOutOfRange        = impl.FieldOutOfRange
	FieldNotInEnum         = impl.FieldNotInEnum
	FieldUnknownField      = impl.FieldUnknownField
	FieldReadOnlyField     = impl.FieldReadOnlyField
	FieldDuplicate         = impl.FieldDuplicate
	FieldNotFoundReference = impl.FieldNotFoundReference
	FieldNotAllowedParent  = impl.FieldNotAllowedParent
	FieldNotAllowedType    = impl.FieldNotAllowedType
)

// New returns an error for a registered code (built-in or added with Register/RegisterI18n).
func New(code string) *Error { return impl.New(code) }

// Register adds a module-specific code with its HTTP status and title (call from init or Module.Init).
func Register(code string, status int, title string) { impl.Register(code, status, title) }

// RegisterI18n is Register with Vietnamese and English titles (chosen per request Accept-Language).
func RegisterI18n(code string, status int, titleVI, titleEN string) {
	impl.RegisterI18n(code, status, titleVI, titleEN)
}

// As reports whether err wraps an *Error and returns it.
func As(err error) (*Error, bool) { return impl.As(err) }

// From converts any error to an *Error: module.PermissionError/ErrPermissionDenied become 403, ErrNotFound 404,
// ErrReauthenticationRequired 403; a context deadline and the Postgres statement/lock timeout, deadlock and
// serialization failures become 503; every other error becomes 500 internal. Constraint violations are not mapped.
func From(err error) *Error { return impl.From(err) }

// HasCode reports whether err wraps an *Error with the given code.
func HasCode(err error, code string) bool { return impl.HasCode(err, code) }

// Write renders err as problem+json (prefer httpx.Fail in handlers).
func Write(w http.ResponseWriter, r *http.Request, err error) { impl.Write(w, r, err) }

// RequestID returns the request id of ctx (X-Request-Id), or "".
func RequestID(ctx context.Context) string { return impl.RequestID(ctx) }

// LocaleFromRequest returns the response locale ("vi" or "en") negotiated from Accept-Language.
func LocaleFromRequest(r *http.Request) string { return impl.LocaleFromRequest(r) }

// Field builds a body FieldError (JSON pointer, e.g. "/name").
func Field(pointer, code, message string) FieldError { return impl.Field(pointer, code, message) }

// Param builds a query/path FieldError (parameter name).
func Param(parameter, code, message string) FieldError { return impl.Param(parameter, code, message) }

// Validation is 422 validation_failed with the given field errors.
func Validation(fields ...FieldError) *Error { return impl.Validation(fields...) }

// InvalidRequest is 400 invalid_request.
func InvalidRequest(detail string) *Error { return impl.InvalidRequest(detail) }

// Unauthenticated is 401 unauthenticated.
func Unauthenticated() *Error { return impl.Unauthenticated() }

// PermissionDenied is 403 permission_denied with required_permission=perm.
func PermissionDenied(perm string) *Error { return impl.PermissionDenied(perm) }

// RoleRequired is 403 permission_denied with required_role=role, for an action that needs a role rather than a
// permission. required_permission always holds a permission code, never a role.
func RoleRequired(role string) *Error { return impl.RoleRequired(role) }

// NotFound is 404 not_found.
func NotFound() *Error { return impl.NotFound() }

// AlreadyExists is 409 already_exists with conflicting_id.
func AlreadyExists(conflictingID string) *Error { return impl.AlreadyExists(conflictingID) }

// InvalidStateTransition is 409 invalid_state_transition.
func InvalidStateTransition(detail string) *Error { return impl.InvalidStateTransition(detail) }

// InUse is 409 in_use with violating_count.
func InUse(violatingCount int) *Error { return impl.InUse(violatingCount) }

// Immutable is 409 immutable (system object).
func Immutable() *Error { return impl.Immutable() }

// ETagMismatch is 412 etag_mismatch.
func ETagMismatch() *Error { return impl.ETagMismatch() }

// IfMatchRequired is 428 if_match_required.
func IfMatchRequired() *Error { return impl.IfMatchRequired() }

// PayloadTooLarge is 413 payload_too_large.
func PayloadTooLarge() *Error { return impl.PayloadTooLarge() }

// UnsupportedMediaType is 415 unsupported_media_type.
func UnsupportedMediaType() *Error { return impl.UnsupportedMediaType() }

// RateLimited is 429 rate_limited with Retry-After.
func RateLimited(retryAfterSeconds int) *Error { return impl.RateLimited(retryAfterSeconds) }

// Internal is 500 internal; cause is logged, never shown to the client.
func Internal(cause error) *Error { return impl.Internal(cause) }

// Unavailable is 503 unavailable with Retry-After.
func Unavailable(retryAfterSeconds int) *Error { return impl.Unavailable(retryAfterSeconds) }
