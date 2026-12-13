// Package upload is the server side of file uploads for modules and plugins (R3): it streams one file out of a
// multipart/form-data request (never buffering it whole), enforces a per-route size limit, sniffs the real type from
// the magic bytes and checks it against the route's allowlist (the client's Content-Type and file extension are
// ignored), sanitizes the file name, optionally runs the antivirus, and stores the bytes with Deps.Storage.
//
// Errors are problem+json ready (go/platform/errors): write them with apierr.Write. Idempotency-Key works on upload
// routes like on any POST (the global middleware spools the multipart body and replays the stored response).
//
//	r.POST("/items/{id}/files", m.upload, module.Require("item:write"), module.WithTimeout(2*time.Minute))
//
//	func (m *Module) upload(w http.ResponseWriter, r *http.Request) {
//		key := "items/" + id.String() + "/" + uuid.NewString()
//		f, err := upload.Store(r, m.deps.Storage, key, upload.Options{MaxBytes: 5 << 20, Allowed: upload.Images, Scan: true})
//		if err != nil {
//			apierr.Write(w, r, err)
//			return
//		}
//		// record f.Object in the module's own table (see go/platform/twophase for crash safety)
//	}
package upload

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hieunyit/webkit/go/module"
	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// Common allowlists.
var (
	Images    = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
	Documents = []string{"application/pdf", "text/plain", "text/csv", DocxType, XlsxType, PptxType}
)

// Office Open XML types, recognized from the zip magic plus the file extension.
const (
	DocxType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	XlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	PptxType = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
)

// Options configure one upload route.
type Options struct {
	// Field is the multipart field that carries the file (default "file").
	Field string
	// MaxBytes caps the file (default and ceiling: the namespace's max_object_mb, and limits.upload_max_mb for the
	// whole body). Larger is 413 payload_too_large with max_bytes.
	MaxBytes int64
	// Allowed are the accepted sniffed types: exact ("application/pdf") or "type/*" ("image/*"). Active content
	// (text/html, image/svg+xml, XML) only matches an exact entry. Empty = every type except active content.
	Allowed []string
	// Scan runs the configured antivirus (storage.scan.clamav_addr) before the file becomes visible; fail-closed.
	Scan bool
	// MaxFields bounds the small text fields read before the file part (default 16, 64 KB each).
	MaxFields int
}

// Part is the file being received.
type Part struct {
	Filename    string // sanitized base name ("" when the client sent none)
	ContentType string // sniffed from the first 512 bytes (parameters stripped, except text charset)
	// Fields are the text fields that came before the file part in the form.
	Fields map[string]string
	r      io.Reader
}

// Read streams the file bytes (the sniffed head first).
func (p *Part) Read(b []byte) (int, error) { return p.r.Read(b) }

// Stored is the result of Store.
type Stored struct {
	Key         string
	Filename    string
	ContentType string
	Fields      map[string]string
	Object      module.ObjectInfo
}

// Store receives the file of r and puts it at key in st. See the package doc.
func Store(r *http.Request, st module.Storage, key string, o Options) (*Stored, error) {
	var out *Stored
	err := Receive(r, o, func(p *Part) error {
		info, err := st.Put(r.Context(), key, p, module.PutOptions{ContentType: p.ContentType, Filename: p.Filename,
			MaxSize: o.MaxBytes, Scan: o.Scan})
		if err != nil {
			return Problem(err, o)
		}
		out = &Stored{Key: key, Filename: p.Filename, ContentType: p.ContentType, Fields: p.Fields, Object: info}
		return nil
	})
	return out, err
}

// Receive streams the file part of r to fn after the checks (size header, type allowlist, file name). fn must
// consume the Part; its error is returned as is. Other errors are problem+json errors.
func Receive(r *http.Request, o Options, fn func(*Part) error) error {
	if o.Field == "" {
		o.Field = "file"
	}
	if o.MaxFields <= 0 {
		o.MaxFields = 16
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" {
		return apierr.UnsupportedMediaType().WithDetail("expected multipart/form-data")
	}
	if o.MaxBytes > 0 && r.ContentLength > o.MaxBytes+(1<<20) {
		return tooLarge(o)
	}
	mr, err := r.MultipartReader()
	if err != nil {
		return apierr.InvalidRequest("malformed multipart body")
	}
	fields := map[string]string{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return apierr.Validation(apierr.Field("/"+o.Field, apierr.FieldRequired, "a file is required"))
		}
		if err != nil {
			return readErr(err, o)
		}
		if part.FormName() != o.Field {
			if part.FileName() != "" || len(fields) >= o.MaxFields {
				_ = part.Close()
				continue
			}
			v, rerr := io.ReadAll(io.LimitReader(part, 64<<10))
			_ = part.Close()
			if rerr != nil {
				return readErr(rerr, o)
			}
			fields[part.FormName()] = string(v)
			continue
		}
		defer func() { _ = part.Close() }()
		br := bufio.NewReaderSize(part, 512)
		head, perr := br.Peek(512)
		if perr != nil && !errors.Is(perr, io.EOF) && !errors.Is(perr, bufio.ErrBufferFull) {
			return readErr(perr, o)
		}
		name := SanitizeFilename(part.FileName())
		ct := Sniff(head, name)
		if !allowed(ct, o.Allowed) {
			return apierr.New(apierr.CodeFileTypeNotAllowed).WithDetail("file type "+ct+" is not allowed").
				With("detected_type", ct).With("allowed_types", o.Allowed)
		}
		return fn(&Part{Filename: name, ContentType: ct, Fields: fields, r: &errReader{r: br, o: o}})
	}
}

// errReader turns a body read error (client gone, body over limits.upload_max_mb) into a problem.
type errReader struct {
	r io.Reader
	o Options
}

func (e *errReader) Read(b []byte) (int, error) {
	n, err := e.r.Read(b)
	if err != nil && !errors.Is(err, io.EOF) {
		return n, readErr(err, e.o)
	}
	return n, err
}

func readErr(err error, o Options) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return tooLarge(o)
	}
	if _, ok := apierr.As(err); ok {
		return err
	}
	return apierr.InvalidRequest("could not read the upload")
}

func tooLarge(o Options) error {
	e := apierr.PayloadTooLarge().WithDetail("the file is too large")
	if o.MaxBytes > 0 {
		e = e.With("max_bytes", o.MaxBytes)
	}
	return e
}

// Problem maps a Storage error to its problem+json error (already-mapped errors pass through).
func Problem(err error, o Options) error {
	if _, ok := apierr.As(err); ok {
		return err
	}
	switch {
	case errors.Is(err, module.ErrObjectTooLarge):
		return tooLarge(o)
	case errors.Is(err, module.ErrStorageQuota):
		return apierr.New(apierr.CodeStorageQuotaExceeded).WithCause(err)
	case errors.Is(err, module.ErrInfected):
		return apierr.New(apierr.CodeFileInfected).WithCause(err)
	case errors.Is(err, module.ErrScanUnavailable):
		return apierr.Unavailable(30).WithDetail("the antivirus is unavailable").WithCause(err)
	case errors.Is(err, context.Canceled):
		return apierr.InvalidRequest("the upload was cancelled")
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return tooLarge(o)
	}
	return apierr.Internal(err)
}

// activeTypes only pass an exact allowlist entry: a browser could run them from a same-origin download.
var activeTypes = map[string]bool{"text/html": true, "image/svg+xml": true, "text/xml": true, "application/xml": true,
	"application/xhtml+xml": true, "text/javascript": true, "application/javascript": true}

func allowed(ct string, list []string) bool {
	base := strings.TrimSpace(strings.SplitN(ct, ";", 2)[0])
	for _, a := range list {
		if a == base {
			return true
		}
	}
	if activeTypes[base] {
		return false
	}
	if len(list) == 0 {
		return true
	}
	for _, a := range list {
		if strings.HasSuffix(a, "/*") && strings.HasPrefix(base, strings.TrimSuffix(a, "*")) {
			return true
		}
	}
	return false
}

// Sniff returns the type of a file from its first bytes (http.DetectContentType, the WHATWG algorithm), refined
// for Office Open XML (zip magic + .docx/.xlsx/.pptx) and CSV (text + .csv). The client's declared type is never
// used.
func Sniff(head []byte, filename string) string {
	ct := http.DetectContentType(head)
	base := strings.SplitN(ct, ";", 2)[0]
	ext := strings.ToLower(path.Ext(filename))
	switch {
	case base == "application/zip" && bytes.HasPrefix(head, []byte("PK\x03\x04")):
		switch ext {
		case ".docx":
			return DocxType
		case ".xlsx":
			return XlsxType
		case ".pptx":
			return PptxType
		}
	case base == "text/plain" && ext == ".csv":
		return "text/csv"
	case base == "text/xml" && bytes.Contains(head, []byte("<svg")):
		return "image/svg+xml"
	}
	if strings.HasPrefix(ct, "text/plain") {
		return ct // keep the charset
	}
	return base
}

// MultipartForm is a convenience for tests: it builds a multipart body with one file and extra fields.
func MultipartForm(field, filename string, data []byte, fields map[string]string) (body *bytes.Buffer, contentType string) {
	body = &bytes.Buffer{}
	w := multipart.NewWriter(body)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	fw, _ := w.CreateFormFile(field, filename)
	_, _ = fw.Write(data)
	_ = w.Close()
	return body, w.FormDataContentType()
}

// SanitizeFilename keeps a client file name safe to store and to serve in Content-Disposition: the base name only
// (no directory, "/" or "\\"), no control characters or quotes, valid UTF-8, at most 200 bytes; "." and ".." are "".
func SanitizeFilename(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.ToValidUTF8(name, "")
	name = strings.Map(func(r rune) rune {
		if r == '"' || unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			return -1 // quotes, control and format characters: bidi marks and overrides ("gpj.exe" shown as "exe.jpg")
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	for len(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "." || name == ".." {
		return ""
	}
	return name
}
