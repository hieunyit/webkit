package upload_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/upload"
)

func ExampleReceive() {
	png := []byte("\x89PNG\r\n\x1a\n....")
	for _, o := range []upload.Options{{Allowed: upload.Images}, {Allowed: []string{"application/pdf"}}} {
		body, ct := upload.MultipartForm("file", `../dir/photo.png`, png, map[string]string{"note": "hello"})
		r := httptest.NewRequest(http.MethodPost, "/api/v1/items/1/files", body)
		r.Header.Set("Content-Type", ct)
		err := upload.Receive(r, o, func(p *upload.Part) error {
			n, err := io.Copy(io.Discard, p)
			fmt.Println(p.Filename, p.ContentType, p.Fields["note"], n)
			return err
		})
		if e, ok := apierr.As(err); ok {
			fmt.Println(e.Status, e.Code)
		}
	}
	// Output:
	// photo.png image/png hello 12
	// 415 file_type_not_allowed
}
