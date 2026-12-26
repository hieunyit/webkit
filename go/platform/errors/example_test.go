package errors_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

func ExampleValidation() {
	err := apierr.Validation(apierr.Field("/name", apierr.FieldRequired, "Required field"))

	w := httptest.NewRecorder()
	apierr.Write(w, httptest.NewRequest(http.MethodPost, "/api/v1/items", nil), err)
	fmt.Println(w.Code, w.Header().Get("Content-Type"))
	fmt.Print(w.Body.String())
	// Output:
	// 422 application/problem+json
	// {"code":"validation_failed","detail":"1 invalid field(s)","errors":[{"code":"required","message":"Required field","pointer":"/name"}],"instance":"/api/v1/items","status":422,"title":"Validation failed","type":"/errors/validation_failed"}
}

func ExampleRegisterI18n() {
	apierr.RegisterI18n("item.locked", http.StatusConflict, "Mục đang bị khoá", "Item is locked")
	err := apierr.New("item.locked")
	fmt.Println(err.Status, err.Code, apierr.HasCode(err, "item.locked"))
	// Output: 409 item.locked true
}
