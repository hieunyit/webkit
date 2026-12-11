package errors

import (
	"encoding/json"
	stderrors "errors"
	"net/http/httptest"
	"testing"

	"github.com/hieunyit/webkit/go/module"
)

func TestWriteProblem(t *testing.T) {
	SetBaseURL("https://app.test/")
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/v1/users", nil)
	Write(w, r, PermissionDenied("user:write"))
	if w.Code != 403 || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("got %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	if m["code"] != "permission_denied" || m["required_permission"] != "user:write" || m["type"] != "https://app.test/errors/permission_denied" {
		t.Fatalf("%v", m)
	}
}

func TestInternalHidesCause(t *testing.T) {
	w := httptest.NewRecorder()
	Write(w, httptest.NewRequest("GET", "/x", nil), Internal(stderrors.New("secret sql error")))
	if w.Code != 500 || !json.Valid(w.Body.Bytes()) {
		t.Fatal(w.Code)
	}
	var m map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &m)
	if _, hasDetail := m["detail"]; hasDetail {
		t.Fatalf("internal error must hide detail, got %v", m)
	}
}

func TestPLT03_ErrorCatalogStatusesAndI18n(t *testing.T) {
	cases := []struct {
		code   string
		status int
	}{
		{CodeInvalidRequest, 400},
		{CodeUnauthenticated, 401},
		{CodeMFARequired, 401},
		{CodeSessionExpired, 401},
		{CodeInvalidCredentials, 401},
		{CodeAccountLocked, 401},
		{CodeCSRFFailed, 403},
		{CodePermissionDenied, 403},
		{CodeReauthenticationRequired, 403},
		{CodeLocalLoginDisabled, 403},
		{CodePrivacyNoticeRequired, 403},
		{CodeNotFound, 404},
		{CodeMethodNotAllowed, 405},
		{CodeAlreadyExists, 409},
		{CodeInvalidStateTransition, 409},
		{CodeInUse, 409},
		{CodeImmutable, 409},
		{CodeLastSuperAdmin, 409},
		{CodeSelfActionForbidden, 409},
		{CodeIdempotencyKeyInProgress, 409},
		{CodeNotReady, 409},
		{CodeIdPManaged, 409},
		{CodeETagMismatch, 412},
		{CodePayloadTooLarge, 413},
		{CodeUnsupportedMediaType, 415},
		{CodeValidationFailed, 422},
		{CodeIdempotencyKeyReused, 422},
		{CodeIfMatchRequired, 428},
		{CodeRateLimited, 429},
		{CodeInternal, 500},
		{CodeUnavailable, 503},
	}
	for _, tc := range cases {
		e := New(tc.code)
		if e.Status != tc.status {
			t.Errorf("%s: got status %d, want %d", tc.code, e.Status, tc.status)
		}
	}

	// Accept-Language: en vs vi
	rEN := httptest.NewRequest("GET", "/api/v1/users", nil)
	rEN.Header.Set("Accept-Language", "en-US,en;q=0.9,vi;q=0.5")
	wEN := httptest.NewRecorder()
	Write(wEN, rEN, Validation(Field("/email", FieldInvalidFormat, "Invalid email")))
	var mEN map[string]any
	_ = json.Unmarshal(wEN.Body.Bytes(), &mEN)
	if mEN["title"] != "Validation failed" || mEN["detail"] != "1 invalid field(s)" {
		t.Fatalf("en localization failed: %v", mEN)
	}

	// Module error mapping
	if e := From(&module.PermissionError{Permission: "asset:delete"}); e.Code != CodePermissionDenied || e.Extra["required_permission"] != "asset:delete" {
		t.Fatalf("permission mapping failed: %+v", e)
	}
	if e := From(module.ErrNotFound); e.Code != CodeNotFound || e.Status != 404 {
		t.Fatalf("not found mapping failed: %+v", e)
	}

	// 401 WWW-Authenticate, 405 Allow, 429 Retry-After
	w401 := httptest.NewRecorder()
	Write(w401, httptest.NewRequest("GET", "/x", nil), SessionExpired())
	if w401.Header().Get("WWW-Authenticate") == "" {
		t.Fatal("401 missing WWW-Authenticate")
	}
	w405 := httptest.NewRecorder()
	Write(w405, httptest.NewRequest("POST", "/x", nil), MethodNotAllowed("GET", "HEAD"))
	if w405.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("405 Allow = %q", w405.Header().Get("Allow"))
	}
	w429 := httptest.NewRecorder()
	Write(w429, httptest.NewRequest("GET", "/x", nil), RateLimited(15))
	if w429.Header().Get("Retry-After") != "15" {
		t.Fatalf("429 Retry-After = %q", w429.Header().Get("Retry-After"))
	}
}
