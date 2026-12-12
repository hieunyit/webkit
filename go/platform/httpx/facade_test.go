package httpx_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/httpx"
)

func TestL_X8_FacadeHelpers(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"a","extra":1}`))
	r.Header.Set("Content-Type", "application/json")
	var v struct {
		Name string `json:"name"`
	}
	if err := httpx.Decode(r, &v); !apierr.HasCode(err, apierr.CodeValidationFailed) {
		t.Fatalf("unknown field must be 422, got %v", err)
	}
	if _, err := httpx.RequireActor(httptest.NewRequest(http.MethodGet, "/", nil)); !apierr.HasCode(err, apierr.CodeUnauthenticated) {
		t.Fatalf("no actor must be 401, got %v", err)
	}
	w := httptest.NewRecorder()
	httpx.Created(w, "/x/1", map[string]string{"id": "1"})
	if w.Code != http.StatusCreated || w.Header().Get("Location") != "/x/1" {
		t.Fatalf("created = %d %v", w.Code, w.Header())
	}
	if err := httpx.ValidateURL("javascript:alert(1)"); err == nil {
		t.Fatal("javascript: URL must be rejected")
	}
}
