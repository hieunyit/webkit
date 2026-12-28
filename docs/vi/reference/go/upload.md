# `go/platform/upload`

Tier: stable. Nguồn: [upload.go](../../../../go/platform/upload/upload.go). Test: [upload_test.go](../../../../go/platform/upload/upload_test.go), [example_test.go](../../../../go/platform/upload/example_test.go). Mẫu: [inventory attachments](../../../../plugins/inventory/backend/attachments.go).

Nhận một file từ `multipart/form-data` theo luồng.

```go
func Store(r *http.Request, st module.Storage, key string, o Options) (*Stored, error)
func Receive(r *http.Request, o Options, fn func(*Part) error) error
func Problem(err error, o Options) error // lỗi Storage -> problem+json
func Sniff(head []byte, filename string) string
func SanitizeFilename(name string) string
func MultipartForm(field, filename string, data []byte, fields map[string]string) (body *bytes.Buffer, contentType string) // test
```

| `Options` | Mặc định và ý nghĩa |
|---|---|
| `Field` | `"file"` |
| `MaxBytes` | Trần file; 0 thì theo `max_object_mb` của namespace. `limits.upload_max_mb` giới hạn cả body. |
| `Allowed` | Kiểu được nhận (`"application/pdf"`, `"image/*"`). Rỗng là mọi kiểu trừ nội dung chủ động (HTML, SVG, XML, JavaScript): chúng chỉ khớp khi liệt kê đích danh. |
| `Scan` | Chạy antivirus, không trả lời thì thất bại. |
| `MaxFields` | 16 trường text đứng **trước** file, mỗi trường tối đa 64 KiB. |

Có sẵn `Images`, `Documents`, `DocxType`, `XlsxType`, `PptxType`. Kiểu file đoán từ 512 byte đầu (Office và CSV thêm đuôi file); `Content-Type` client gửi bị bỏ qua.

| Tình huống | Response |
|---|---|
| Không phải multipart | 415 `unsupported_media_type` |
| Thiếu file | 422, `errors[].code = required` |
| Quá lớn | 413 `payload_too_large` (`max_bytes`) |
| Kiểu không được nhận | 415 `file_type_not_allowed` (`detected_type`, `allowed_types`) |
| Hết quota | 409 `storage_quota_exceeded` |
| Nhiễm mã độc / scanner chết | 422 `file_infected` / 503 |

```go
f, err := upload.Store(r, m.deps.Storage, key, upload.Options{MaxBytes: 5 << 20, Allowed: upload.Images, Scan: true})
if err != nil {
	httpx.Fail(w, r, err)
	return
}
// ghi f.Object vào bảng của module
```

Route upload nên có `module.WithTimeout(2*time.Minute)`.

## Bẫy

- `fn` của `Receive` phải đọc hết `Part`.
- Tự đặt `key` (UUID); không dùng tên file của client.
- `Store` xong rồi mới ghi DB mà crash thì object mồ côi: dùng [twophase](twophase.md) hoặc `OrphanCollector`.
