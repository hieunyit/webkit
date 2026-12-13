package upload_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
	"github.com/hieunyit/webkit/go/platform/upload"
)

// memStorage is a Storage that keeps the last Put in memory and can fail with a given error.
type memStorage struct {
	module.Storage
	key  string
	data []byte
	opts module.PutOptions
	fail error
}

func (m *memStorage) Put(_ context.Context, key string, r io.Reader, o module.PutOptions) (module.ObjectInfo, error) {
	if m.fail != nil {
		return module.ObjectInfo{}, m.fail
	}
	lim := o.MaxSize
	if lim == 0 {
		lim = 1 << 30
	}
	b, err := io.ReadAll(io.LimitReader(r, lim+1))
	if err != nil {
		return module.ObjectInfo{}, err
	}
	if o.MaxSize > 0 && int64(len(b)) > o.MaxSize {
		return module.ObjectInfo{}, module.ErrObjectTooLarge
	}
	m.key, m.data, m.opts = key, b, o
	return module.ObjectInfo{Key: key, Size: int64(len(b)), ContentType: o.ContentType, Filename: o.Filename}, nil
}

var png = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 100)...)

func req(field, name string, data []byte, fields map[string]string) *http.Request {
	body, ct := upload.MultipartForm(field, name, data, fields)
	r := httptest.NewRequest(http.MethodPost, "/x", body)
	r.Header.Set("Content-Type", ct)
	return r
}

func code(err error) string {
	if e, ok := apierr.As(err); ok {
		return e.Code
	}
	return "<" + err.Error() + ">"
}

// TestR_3_UploadStore: the file is streamed to Storage with the sniffed type (not the client's), a sanitized name,
// the route limit and the scan flag; fields before the file are returned.
func TestR_3_UploadStore(t *testing.T) {
	st := &memStorage{}
	r := req("file", "..\\..\\evil\u202egpj.exe", png, map[string]string{"note": "hi"})
	r.Header.Set("X-Ignored", "1")
	got, err := upload.Store(r, st, "a/b", upload.Options{MaxBytes: 1 << 20, Allowed: upload.Images, Scan: true})
	if err != nil {
		t.Fatal(err)
	}
	if st.key != "a/b" || !bytes.Equal(st.data, png) || st.opts.ContentType != "image/png" || !st.opts.Scan || st.opts.MaxSize != 1<<20 {
		t.Fatalf("put %q %d %+v", st.key, len(st.data), st.opts)
	}
	if got.Filename != "evilgpj.exe" || got.Fields["note"] != "hi" || got.Object.Size != int64(len(png)) {
		t.Fatalf("stored %+v", got)
	}
}

// TestR_3_UploadRejects: wrong media type, missing file, type outside the allowlist (the extension and the declared
// type are ignored), active content under a wildcard, too large, storage errors mapped to problem codes.
func TestR_3_UploadRejects(t *testing.T) {
	st := &memStorage{}
	o := upload.Options{MaxBytes: 64, Allowed: []string{"image/*", "application/pdf"}}

	r := httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{}`))
	r.Header.Set("Content-Type", "application/json")
	if _, err := upload.Store(r, st, "k", o); code(err) != apierr.CodeUnsupportedMediaType {
		t.Fatalf("json body: %v", err)
	}
	if _, err := upload.Store(req("other", "a.png", png[:20], nil), st, "k", o); code(err) != apierr.CodeValidationFailed {
		t.Fatalf("no file field: %v", err)
	}
	if _, err := upload.Store(req("file", "doc.pdf", []byte("MZ\x90\x00 windows exe"), nil), st, "k", o); code(err) != apierr.CodeFileTypeNotAllowed {
		t.Fatalf("exe named .pdf: %v", err)
	}
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if _, err := upload.Store(req("file", "x.svg", svg, nil), st, "k", upload.Options{Allowed: []string{"image/*", "text/*"}}); code(err) != apierr.CodeFileTypeNotAllowed {
		t.Fatalf("svg under image/*: %v", err)
	}
	html := []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")
	if _, err := upload.Store(req("file", "x.txt", html, nil), st, "k", upload.Options{}); code(err) != apierr.CodeFileTypeNotAllowed {
		t.Fatalf("html with an empty allowlist: %v", err)
	}
	if _, err := upload.Store(req("file", "a.png", append(png, bytes.Repeat([]byte{1}, 100)...), nil), st, "k", o); code(err) != apierr.CodePayloadTooLarge {
		t.Fatalf("too large: %v", err)
	}
	for want, fail := range map[string]error{
		apierr.CodeStorageQuotaExceeded: module.ErrStorageQuota,
		apierr.CodeFileInfected:         module.ErrInfected,
		apierr.CodeUnavailable:          module.ErrScanUnavailable,
		apierr.CodeInternal:             errors.New("disk on fire"),
	} {
		st := &memStorage{fail: fail}
		if _, err := upload.Store(req("file", "a.png", png[:20], nil), st, "k", o); code(err) != want {
			t.Errorf("%v: got %v want %s", fail, err, want)
		}
	}
	// The global body limit (http.MaxBytesReader) is reported as 413 too.
	body, ct := upload.MultipartForm("file", "a.png", bytes.Repeat(png, 50), nil)
	r = httptest.NewRequest(http.MethodPost, "/x", body)
	r.Header.Set("Content-Type", ct)
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 1000)
	if _, err := upload.Store(r, &memStorage{}, "k", upload.Options{Allowed: upload.Images}); code(err) != apierr.CodePayloadTooLarge {
		t.Fatalf("body over the server limit: %v", err)
	}
}

// TestR_3_Sniff: magic bytes decide, with OOXML/CSV refined by extension only on top of matching magic.
func TestR_3_Sniff(t *testing.T) {
	cases := []struct {
		head []byte
		name string
		want string
	}{
		{[]byte("%PDF-1.7\n"), "x.bin", "application/pdf"},
		{png, "x.jpg", "image/png"},
		{[]byte("PK\x03\x04rest-of-zip"), "report.docx", upload.DocxType},
		{[]byte("PK\x03\x04rest-of-zip"), "report.xlsx", upload.XlsxType},
		{[]byte("PK\x03\x04rest-of-zip"), "report.zip", "application/zip"},
		{[]byte("not a zip"), "report.docx", "text/plain; charset=utf-8"},
		{[]byte("a,b\n1,2\n"), "data.csv", "text/csv"},
		{[]byte(`<?xml version="1.0"?><svg>`), "a.png", "image/svg+xml"},
	}
	for _, c := range cases {
		if got := upload.Sniff(c.head, c.name); got != c.want {
			t.Errorf("Sniff(%q, %q) = %q, want %q", c.head, c.name, got, c.want)
		}
	}
	for in, want := range map[string]string{
		"a/b/c.txt": "c.txt", `C:\x\y.pdf`: "y.pdf", "..": "", "  name\x00.txt ": "name.txt", `q"uote`: "quote",
		strings.Repeat("é", 150): strings.Repeat("é", 100),
		// Review PSR3 #7: every bidi mark/override and other format (Cf) or line separator character goes.
		"a\u200eb\u200fc\u061cd\u202ee\u2066f\u2069.txt": "abcdef.txt", "x\u200b\u00ad\ufeff\U000e0041\u2028\u0085y.pdf": "xy.pdf",
	} {
		if got := upload.SanitizeFilename(in); got != want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}
