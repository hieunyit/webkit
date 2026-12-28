# `go/platform/upload`

Tier: stable. Source: [upload.go](../../../../go/platform/upload/upload.go). Tests: [upload_test.go](../../../../go/platform/upload/upload_test.go), [example_test.go](../../../../go/platform/upload/example_test.go). Sample: [inventory attachments](../../../../plugins/inventory/backend/attachments.go).

Receives one file from `multipart/form-data` as a stream.

```go
func Store(r *http.Request, st module.Storage, key string, o Options) (*Stored, error)
func Receive(r *http.Request, o Options, fn func(*Part) error) error
func Problem(err error, o Options) error // Storage error -> problem+json
func Sniff(head []byte, filename string) string
func SanitizeFilename(name string) string
func MultipartForm(field, filename string, data []byte, fields map[string]string) (body *bytes.Buffer, contentType string) // test
```

| `Options` | Default and meaning |
|---|---|
| `Field` | `"file"` |
| `MaxBytes` | File ceiling; 0 uses the namespace's `max_object_mb`. `limits.upload_max_mb` limits the whole body. |
| `Allowed` | Accepted types (`"application/pdf"`, `"image/*"`). Empty means every type except active content (HTML, SVG, XML, JavaScript), which matches only when listed by name. |
| `Scan` | Runs the antivirus; fails when it does not answer. |
| `MaxFields` | 16 text fields placed **before** the file, at most 64 KiB each. |

`Images`, `Documents`, `DocxType`, `XlsxType` and `PptxType` are provided. The file type is detected from the first 512 bytes (Office and CSV also use the file extension); the `Content-Type` sent by the client is ignored.

| Situation | Response |
|---|---|
| Not multipart | 415 `unsupported_media_type` |
| File missing | 422, `errors[].code = required` |
| Too large | 413 `payload_too_large` (`max_bytes`) |
| Type not accepted | 415 `file_type_not_allowed` (`detected_type`, `allowed_types`) |
| Quota used up | 409 `storage_quota_exceeded` |
| Malware found / scanner down | 422 `file_infected` / 503 |

```go
f, err := upload.Store(r, m.deps.Storage, key, upload.Options{MaxBytes: 5 << 20, Allowed: upload.Images, Scan: true})
if err != nil {
	httpx.Fail(w, r, err)
	return
}
// write f.Object to the module's table
```

An upload route should have `module.WithTimeout(2*time.Minute)`.

## Pitfalls

- The `fn` of `Receive` must read the whole `Part`.
- Choose the `key` yourself (a UUID); do not use the client's file name.
- If the app crashes after `Store` and before the DB write, the object is orphaned: use [twophase](twophase.md) or an `OrphanCollector`.
