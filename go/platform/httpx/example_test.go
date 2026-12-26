package httpx_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/hieunyit/webkit/go/platform/httpx"
)

func ExampleDecode() {
	h := func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name string `json:"name"`
		}
		if err := httpx.Decode(r, &body); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.Created(w, "/api/v1/items/1", body)
	}
	for _, in := range []string{`{"name":"a"}`, `{"title":"a"}`} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/items", strings.NewReader(in))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h(w, r)
		fmt.Println(w.Code)
	}
	// Output:
	// 201
	// 422
}
