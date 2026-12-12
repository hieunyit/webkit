// Package errors implements the RFC 9457 problem+json error of the API (tab API, section 6).
// Framework code imports it as apierr "github.com/hieunyit/webkit/go/internal/platform/errors"; modules use the public
// facade go/platform/errors, which re-exports the module-facing subset.
package errors

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/hieunyit/webkit/go/module"
	"github.com/jackc/pgx/v5/pgconn"
)

// Stable API error codes (tab API, section 6.2).
const (
	CodeInvalidRequest           = "invalid_request"
	CodeUnauthenticated          = "unauthenticated"
	CodeMFARequired              = "mfa_required"
	CodeSessionExpired           = "session_expired"
	CodeInvalidCredentials       = "invalid_credentials"
	CodeAccountLocked            = "account_locked"
	CodeCSRFFailed               = "csrf_failed"
	CodePermissionDenied         = "permission_denied"
	CodeReauthenticationRequired = "reauthentication_required"
	CodeLocalLoginDisabled       = "local_login_disabled"
	CodePrivacyNoticeRequired    = "privacy_notice_required"
	CodeNotFound                 = "not_found"
	CodeMethodNotAllowed         = "method_not_allowed"
	CodeAlreadyExists            = "already_exists"
	CodeInvalidStateTransition   = "invalid_state_transition"
	CodeInUse                    = "in_use"
	CodeImmutable                = "immutable"
	CodeLastSuperAdmin           = "last_super_admin"
	CodeSelfActionForbidden      = "self_action_forbidden"
	CodeIdempotencyKeyInProgress = "idempotency_key_in_progress"
	CodeNotReady                 = "not_ready"
	CodeIdPManaged               = "idp_managed"
	CodeETagMismatch             = "etag_mismatch"
	CodePayloadTooLarge          = "payload_too_large"
	CodeUnsupportedMediaType     = "unsupported_media_type"
	CodeValidationFailed         = "validation_failed"
	CodeIdempotencyKeyReused     = "idempotency_key_reused"
	CodeIfMatchRequired          = "if_match_required"
	CodeRateLimited              = "rate_limited"
	CodeInternal                 = "internal"
	CodeUnavailable              = "unavailable"
	CodeBatchTooLarge            = "batch_too_large" // 422: more than 200 ids, or a filter matching more than 200 (extensions count, max)
	CodeBatchFailed              = "batch_failed"    // 422: all-or-nothing batch rolled back; errors[] = {id, code, message} per failing id
)

// Stable field error codes for 422 validation_failed (tab API, section 6.2).
const (
	FieldRequired          = "required"
	FieldInvalidFormat     = "invalid_format"
	FieldTooShort          = "too_short"
	FieldTooLong           = "too_long"
	FieldOutOfRange        = "out_of_range"
	FieldNotInEnum         = "not_in_enum"
	FieldUnknownField      = "unknown_field"
	FieldReadOnlyField     = "read_only_field"
	FieldDuplicate         = "duplicate"
	FieldNotFoundReference = "not_found_reference"
	FieldNotAllowedParent  = "not_allowed_parent"
	FieldNotAllowedType    = "not_allowed_type"
	FieldInvalidToken      = "invalid_token"
	FieldWeakPassword      = "weak_password"
	FieldBreachedPassword  = "breached_password"
)

// Stable SSO redirect error codes (/login?error=<code>).
const (
	SSOStateMismatch    = "sso_state_mismatch"
	SSOInvalidToken     = "sso_invalid_token"
	SSOEmailNotVerified = "sso_email_not_verified"
	SSONotProvisioned   = "sso_not_provisioned"
	SSODomainNotAllowed = "sso_domain_not_allowed"
	SSOMFANotSatisfied  = "sso_mfa_not_satisfied"
	SSOLinkFailed       = "sso_link_failed"
	SSOIdPError         = "sso_idp_error"
)

type FieldError struct {
	Pointer   string `json:"pointer,omitempty"`
	Parameter string `json:"parameter,omitempty"`
	Code      string `json:"code"`
	Message   string `json:"message,omitempty"`
}

// Error is the API error. Extra holds extension members (required_permission, conflicting_id, violating_count).
type Error struct {
	Status int
	Code   string
	Title  string
	Detail string
	Fields []FieldError
	Extra  map[string]any
	Cause  error
	Header http.Header

	customTitle bool
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return e.Code + ": " + e.Detail
	}
	return e.Code
}
func (e *Error) Unwrap() error { return e.Cause }

func (e *Error) With(k string, v any) *Error {
	if e.Extra == nil {
		e.Extra = map[string]any{}
	}
	e.Extra[k] = v
	return e
}
func (e *Error) WithTitle(t string) *Error  { e.Title = t; e.customTitle = true; return e }
func (e *Error) WithDetail(d string) *Error { e.Detail = d; return e }
func (e *Error) WithCause(c error) *Error   { e.Cause = c; return e }
func (e *Error) WithHeader(k, v string) *Error {
	if e.Header == nil {
		e.Header = http.Header{}
	}
	e.Header.Set(k, v)
	return e
}

type def struct {
	status  int
	titleVI string
	titleEN string
}

var (
	mu      sync.RWMutex
	catalog = map[string]def{
		CodeInvalidRequest:           {400, "Yêu cầu không hợp lệ", "Invalid request"},
		CodeUnauthenticated:          {401, "Chưa đăng nhập", "Unauthenticated"},
		CodeMFARequired:              {401, "Cần xác thực MFA", "MFA verification required"},
		CodeSessionExpired:           {401, "Phiên đã hết hạn", "Session expired"},
		CodeInvalidCredentials:       {401, "Thông tin đăng nhập không đúng", "Invalid credentials"},
		CodeAccountLocked:            {401, "Tài khoản bị khoá", "Account is locked"},
		CodeCSRFFailed:               {403, "CSRF không hợp lệ", "CSRF validation failed"},
		CodePermissionDenied:         {403, "Không đủ quyền", "Permission denied"},
		CodeReauthenticationRequired: {403, "Cần xác thực lại", "Reauthentication required"},
		CodeLocalLoginDisabled:       {403, "Đăng nhập bằng mật khẩu đã bị tắt", "Password login is disabled"},
		CodePrivacyNoticeRequired:    {403, "Cần xác nhận thông báo dữ liệu cá nhân", "Privacy notice acknowledgement required"},
		CodeNotFound:                 {404, "Không tìm thấy", "Not found"},
		CodeMethodNotAllowed:         {405, "Phương thức không được hỗ trợ", "Method not allowed"},
		CodeAlreadyExists:            {409, "Đã tồn tại", "Already exists"},
		CodeInvalidStateTransition:   {409, "Chuyển trạng thái không hợp lệ", "Invalid state transition"},
		CodeInUse:                    {409, "Đang được sử dụng", "Resource is in use"},
		CodeImmutable:                {409, "Đối tượng hệ thống không được sửa", "System resource is immutable"},
		CodeLastSuperAdmin:           {409, "Không thể bỏ super admin cuối cùng", "Cannot remove the last active super admin"},
		CodeSelfActionForbidden:      {409, "Không thể tự thực hiện thao tác này", "Self action is forbidden"},
		CodeIdempotencyKeyInProgress: {409, "Yêu cầu cùng khoá idempotency đang xử lý", "Idempotency key is currently in progress"},
		CodeNotReady:                 {409, "Tài nguyên nền chưa sẵn sàng", "Background resource is not ready"},
		CodeIdPManaged:               {409, "Dữ liệu do IdP hoặc SCIM quản lý", "Resource is managed by IdP or SCIM"},
		CodeETagMismatch:             {412, "Đối tượng đã bị sửa", "ETag mismatch"},
		CodePayloadTooLarge:          {413, "Dữ liệu quá lớn", "Payload too large"},
		CodeUnsupportedMediaType:     {415, "Content-Type không được hỗ trợ", "Unsupported media type"},
		CodeValidationFailed:         {422, "Dữ liệu không hợp lệ", "Validation failed"},
		CodeIdempotencyKeyReused:     {422, "Khoá idempotency bị dùng lại với nội dung khác", "Idempotency key reused with different payload"},
		CodeIfMatchRequired:          {428, "Thiếu If-Match", "If-Match header required"},
		CodeRateLimited:              {429, "Vượt giới hạn yêu cầu", "Rate limit exceeded"},
		CodeInternal:                 {500, "Lỗi hệ thống", "Internal server error"},
		CodeUnavailable:              {503, "Hệ thống đang bảo trì", "Service unavailable"},
		CodeBatchTooLarge:            {422, "Lô quá lớn", "Batch too large"},
		CodeBatchFailed:              {422, "Lô bị từ chối", "Batch rejected"},
	}
	baseURL string
)

// Register adds a module-specific code (call from init or Module.Init).
func Register(code string, status int, title string) {
	RegisterI18n(code, status, title, title)
}

// RegisterI18n registers a code with localized Vietnamese and English titles.
func RegisterI18n(code string, status int, titleVI, titleEN string) {
	if titleEN == "" {
		titleEN = titleVI
	}
	mu.Lock()
	catalog[code] = def{status: status, titleVI: titleVI, titleEN: titleEN}
	mu.Unlock()
}

// SetBaseURL sets app.base_url used to build the problem `type`.
func SetBaseURL(u string) { mu.Lock(); baseURL = strings.TrimRight(u, "/"); mu.Unlock() }

// New builds an error for a catalogued code; unknown codes become 500.
func New(code string) *Error {
	mu.RLock()
	d, ok := catalog[code]
	mu.RUnlock()
	if !ok {
		d = def{status: 500, titleVI: "Lỗi hệ thống", titleEN: "Internal server error"}
	}
	return &Error{Status: d.status, Code: code, Title: d.titleVI}
}

func InvalidRequest(detail string) *Error { return New(CodeInvalidRequest).WithDetail(detail) }
func Unauthenticated() *Error {
	return New(CodeUnauthenticated).WithHeader("WWW-Authenticate", "Bearer")
}
func MFARequired() *Error    { return New(CodeMFARequired).WithHeader("WWW-Authenticate", "Bearer") }
func SessionExpired() *Error { return New(CodeSessionExpired).WithHeader("WWW-Authenticate", "Bearer") }
func InvalidCredentials() *Error {
	return New(CodeInvalidCredentials).WithHeader("WWW-Authenticate", "Bearer")
}
func AccountLocked() *Error            { return New(CodeAccountLocked).WithHeader("WWW-Authenticate", "Bearer") }
func CSRFFailed() *Error               { return New(CodeCSRFFailed) }
func ReauthenticationRequired() *Error { return New(CodeReauthenticationRequired) }
func LocalLoginDisabled() *Error       { return New(CodeLocalLoginDisabled) }
func PrivacyNoticeRequired() *Error    { return New(CodePrivacyNoticeRequired) }
func NotFound() *Error                 { return New(CodeNotFound) }
func MethodNotAllowed(allow ...string) *Error {
	e := New(CodeMethodNotAllowed)
	if len(allow) > 0 {
		e = e.WithHeader("Allow", strings.Join(allow, ", "))
	}
	return e
}
func PermissionDenied(perm string) *Error {
	e := New(CodePermissionDenied)
	if perm != "" {
		e = e.With("required_permission", perm)
	}
	return e
}
func AlreadyExists(conflictingID string) *Error {
	e := New(CodeAlreadyExists)
	if conflictingID != "" {
		e = e.With("conflicting_id", conflictingID)
	}
	return e
}
func InvalidStateTransition(detail string) *Error {
	return New(CodeInvalidStateTransition).WithDetail(detail)
}
func InUse(violatingCount int) *Error { return New(CodeInUse).With("violating_count", violatingCount) }
func Immutable() *Error               { return New(CodeImmutable) }
func LastSuperAdmin() *Error          { return New(CodeLastSuperAdmin) }
func SelfActionForbidden() *Error     { return New(CodeSelfActionForbidden) }
func IdempotencyKeyInProgress() *Error {
	return New(CodeIdempotencyKeyInProgress)
}
func NotReady() *Error             { return New(CodeNotReady) }
func IdPManaged() *Error           { return New(CodeIdPManaged) }
func ETagMismatch() *Error         { return New(CodeETagMismatch) }
func PayloadTooLarge() *Error      { return New(CodePayloadTooLarge) }
func UnsupportedMediaType() *Error { return New(CodeUnsupportedMediaType) }
func IdempotencyKeyReused() *Error { return New(CodeIdempotencyKeyReused) }
func IfMatchRequired() *Error      { return New(CodeIfMatchRequired) }
func Internal(cause error) *Error {
	if isDBOverload(cause) {
		return Unavailable(1).WithCause(cause)
	}
	return New(CodeInternal).WithCause(cause)
}

// isDBOverload reports statement_timeout / lock_timeout / deadline errors: the database is busy, not broken, so the
// client gets 503 + Retry-After instead of 500 (H3: a held table lock used to surface as 500 after statement_timeout).
func isDBOverload(err error) bool {
	if stderrors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var pe *pgconn.PgError
	// 57014 statement timeout, 55P03 lock timeout, 40P01 deadlock, 40001 serialization failure (J1): all safe to
	// retry, answered 503 with Retry-After instead of 500.
	return stderrors.As(err, &pe) && (pe.Code == "57014" || pe.Code == "55P03" || pe.Code == "40P01" || pe.Code == "40001")
}
func RateLimited(retryAfterSeconds int) *Error {
	if retryAfterSeconds < 1 {
		retryAfterSeconds = 1
	}
	return New(CodeRateLimited).WithHeader("Retry-After", strconv.Itoa(retryAfterSeconds))
}
func Unavailable(retryAfterSeconds int) *Error {
	e := New(CodeUnavailable)
	if retryAfterSeconds > 0 {
		e = e.WithHeader("Retry-After", strconv.Itoa(retryAfterSeconds))
	}
	return e
}

// Validation builds a 422 with per-field errors.
func Validation(fields ...FieldError) *Error {
	e := New(CodeValidationFailed)
	e.Fields = fields
	e.Detail = strconv.Itoa(len(fields)) + " trường không hợp lệ"
	return e
}

// Field is a shorthand for a body field error (pointer like "/email").
func Field(pointer, code, message string) FieldError {
	return FieldError{Pointer: pointer, Code: code, Message: message}
}

// Param is a shorthand for a query parameter error.
func Param(parameter, code, message string) FieldError {
	return FieldError{Parameter: parameter, Code: code, Message: message}
}

// From converts any error to *Error (unknown errors become internal, details hidden).
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if stderrors.As(err, &e) {
		return e
	}
	var pe *module.PermissionError
	if stderrors.As(err, &pe) {
		return PermissionDenied(pe.Permission).WithCause(err)
	}
	if stderrors.Is(err, module.ErrPermissionDenied) {
		return PermissionDenied("").WithCause(err)
	}
	if stderrors.Is(err, module.ErrNotFound) {
		return NotFound().WithCause(err)
	}
	return Internal(err)
}

type ridKey struct{}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ridKey{}, id)
}
func RequestID(ctx context.Context) string { s, _ := ctx.Value(ridKey{}).(string); return s }

// LocaleFromRequest picks "vi" (default) or "en" from Accept-Language.
func LocaleFromRequest(r *http.Request) string {
	if r == nil {
		return "vi"
	}
	al := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language")))
	if al == "" {
		return "vi"
	}
	bestLang := "vi"
	bestQ := -1.0
	for _, part := range strings.Split(al, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag, params, _ := strings.Cut(part, ";")
		tag = strings.TrimSpace(tag)
		q := 1.0
		for _, p := range strings.Split(params, ";") {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "q=") {
				if parsed, err := strconv.ParseFloat(strings.TrimPrefix(p, "q="), 64); err == nil {
					q = parsed
				}
			}
		}
		if q <= 0 {
			continue
		}
		var cand string
		switch {
		case tag == "vi" || strings.HasPrefix(tag, "vi-"):
			cand = "vi"
		case tag == "en" || strings.HasPrefix(tag, "en-"):
			cand = "en"
		default:
			continue
		}
		if q > bestQ {
			bestQ = q
			bestLang = cand
		}
	}
	return bestLang
}

func localizedTitle(code, fallback, locale string) string {
	mu.RLock()
	d, ok := catalog[code]
	mu.RUnlock()
	if !ok {
		return fallback
	}
	if locale == "en" && d.titleEN != "" {
		return d.titleEN
	}
	if d.titleVI != "" {
		return d.titleVI
	}
	return fallback
}

type problem struct {
	Type      string         `json:"type"`
	Title     string         `json:"title"`
	Status    int            `json:"status"`
	Detail    string         `json:"detail,omitempty"`
	Instance  string         `json:"instance,omitempty"`
	Code      string         `json:"code"`
	RequestID string         `json:"request_id,omitempty"`
	Errors    []FieldError   `json:"errors,omitempty"`
	Extra     map[string]any `json:"-"`
}

// Write renders err as application/problem+json. Internal errors never leak the cause.
func Write(w http.ResponseWriter, r *http.Request, err error) {
	e := From(err)
	if o := outcomeFrom(r.Context()); o != nil {
		o.record(e)
	}
	rid := RequestID(r.Context())
	if rid == "" {
		rid = w.Header().Get("Request-Id")
	}
	locale := LocaleFromRequest(r)
	title := e.Title
	if !e.customTitle {
		title = localizedTitle(e.Code, e.Title, locale)
	}
	detail := e.Detail
	if e.Code == CodeValidationFailed && locale == "en" && len(e.Fields) > 0 && strings.HasSuffix(detail, "trường không hợp lệ") {
		detail = strconv.Itoa(len(e.Fields)) + " invalid field(s)"
	}
	mu.RLock()
	base := baseURL
	mu.RUnlock()
	p := problem{
		Type:      base + "/errors/" + e.Code,
		Title:     title,
		Status:    e.Status,
		Detail:    detail,
		Instance:  r.URL.Path,
		Code:      e.Code,
		RequestID: rid,
		Errors:    e.Fields,
	}
	if e.Status >= 500 {
		p.Detail = ""
	}
	m := map[string]any{}
	b, _ := json.Marshal(p)
	_ = json.Unmarshal(b, &m)
	for k, v := range e.Extra {
		m[k] = v
	}
	if e.Status == http.StatusUnauthorized && (e.Header == nil || e.Header.Get("WWW-Authenticate") == "") {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	for k, v := range e.Header {
		w.Header()[k] = v
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(e.Status)
	_ = json.NewEncoder(w).Encode(m)
}

// As returns the *Error carried by err (directly or wrapped), if any.
func As(err error) (*Error, bool) {
	var e *Error
	if stderrors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// HasCode reports whether err carries an *Error with the given code.
func HasCode(err error, code string) bool {
	e, ok := As(err)
	return ok && e.Code == code
}

// Public reduces err to the part that may be stored in a record or shown to a user (SEC-10): an *Error below 500
// keeps its code and detail; anything else (driver, constraint or table names) becomes code "internal" with no detail.
// The caller logs the full error next to the record id.
func Public(err error) (code, detail string) {
	if e, ok := As(err); ok && e.Status < 500 {
		return e.Code, e.Detail
	}
	return CodeInternal, ""
}
