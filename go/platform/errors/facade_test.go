package errors_test

import (
	stderrors "errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	impl "github.com/hieunyit/webkit/go/internal/platform/errors"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// The facade shares types and state with the implementation: an error built by the framework is recognised by a
// module and vice versa, and codes registered through the facade render with their status.
func TestL_X8_FacadeSharesImplementation(t *testing.T) {
	if e, ok := apierr.As(fmt.Errorf("wrap: %w", impl.LastSuperAdmin())); !ok || e.Status != http.StatusConflict {
		t.Fatalf("facade As must see framework errors: %v %v", e, ok)
	}
	var target *impl.Error
	if !stderrors.As(apierr.NotFound(), &target) || target.Code != apierr.CodeNotFound {
		t.Fatalf("facade errors must be *impl.Error, got %#v", target)
	}
	apierr.RegisterI18n("x8_facade_teapot", http.StatusTeapot, "Ấm trà", "Teapot")
	w := httptest.NewRecorder()
	apierr.Write(w, httptest.NewRequest(http.MethodGet, "/", nil), apierr.New("x8_facade_teapot"))
	if w.Code != http.StatusTeapot {
		t.Fatalf("registered code status = %d", w.Code)
	}
	if v := apierr.Validation(apierr.Field("/name", apierr.FieldRequired, "")); v.Status != http.StatusUnprocessableEntity || !apierr.HasCode(v, apierr.CodeValidationFailed) {
		t.Fatalf("validation = %+v", v)
	}
}
