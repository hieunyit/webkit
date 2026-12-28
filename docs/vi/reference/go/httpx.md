# `go/platform/httpx`

Tier: stable. Nguồn: [facade](../../../../go/platform/httpx/httpx.go), [cài đặt](../../../../go/internal/platform/httpx/httpx.go). Ví dụ: [example_test.go](../../../../go/platform/httpx/example_test.go).

Đọc và ghi JSON trong handler.

## API

```go
func Decode(r *http.Request, v any) error
func DecodeOptional(r *http.Request, v any) error  // body rỗng thì giữ nguyên v
func DecodeMergePatch(r *http.Request, v any) error
func JSON(w http.ResponseWriter, status int, v any) // v nil: không có body
func Created(w http.ResponseWriter, location string, v any) // 201 + Location
func NoContent(w http.ResponseWriter)                       // 204
func Fail(w http.ResponseWriter, r *http.Request, err error)
func RequireActor(r *http.Request) (module.Actor, error)    // 401 nếu không có
func ValidateLabels(labels map[string]string) error
func ValidateURL(raw string) error
```

Giới hạn: `MaxBody` 1 MiB, `MaxJSONDepth` 20, `MaxArrayLen` 200, `MaxURLLen` 2048.

| Lỗi của `Decode` | Response |
|---|---|
| `Content-Type` không phải `application/json` | 415 |
| Body quá 1 MiB | 413 |
| Trường lạ | 422, `errors[].code = unknown_field` |
| JSON hỏng, dữ liệu thừa, sâu quá 20, mảng quá 200 | 400 |

- `DecodeMergePatch` chỉ khác ở PATCH: nhận `application/merge-patch+json` (và `application/json` nếu route không khai `MergePatch()`). Method khác giống `Decode`.
- `ValidateLabels`: khoá `[a-z0-9_.-]{1,63}`, giá trị tối đa 255.
- `ValidateURL`: chỉ `http`/`https` có host. Nó kiểm hình thức, **không** chặn địa chỉ nội bộ; gọi ra ngoài dùng `Deps.HTTP`.

## Ví dụ

```go
var body struct {
	Name string `json:"name"`
}
if err := httpx.Decode(r, &body); err != nil {
	httpx.Fail(w, r, err)
	return
}
httpx.Created(w, "/api/v1/items/1", body)
```

Cần kiểm trường khai báo thì dùng [validate.Decode](validate.md).
