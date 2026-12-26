package etag_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/etag"
)

func ExampleCheckIfMatch() {
	const version = 3
	fmt.Println(etag.Format(version))
	for _, header := range []string{"", `"v2"`, `"v3"`} {
		r := httptest.NewRequest(http.MethodPatch, "/api/v1/items/1", nil)
		if header != "" {
			r.Header.Set("If-Match", header)
		}
		if err := etag.CheckIfMatch(r, version); err != nil {
			e, _ := apierr.As(err)
			fmt.Println(e.Status, e.Code)
			continue
		}
		fmt.Println("ok")
	}
	// Output:
	// "v3"
	// 428 if_match_required
	// 412 etag_mismatch
	// ok
}
