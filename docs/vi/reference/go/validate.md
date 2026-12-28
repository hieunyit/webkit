# `go/platform/validate`

Tier: stable. Nguồn: [validate.go](../../../../go/platform/validate/validate.go), [email.go](../../../../go/platform/validate/email.go). Test: [validate_tags_test.go](../../../../go/platform/validate/validate_tags_test.go), [example_test.go](../../../../go/platform/validate/example_test.go).

Kiểm struct request bằng tag và trả 422 chuẩn.

```go
func Decode(r *http.Request, v any) error           // httpx.Decode + Struct
func DecodeMergePatch(r *http.Request, v any) error // trường vắng là con trỏ nil, được bỏ qua
func Struct(v any) error                            // nil hoặc 422 liệt kê mọi trường lỗi
func Fields(v any) []apierr.FieldError              // để gộp thêm kiểm tra riêng
func Columns(errs []apierr.FieldError) map[string]string // cho ImportRowPlan.Errors
func IsEmail(s string) bool
func NormalizeEmail(raw string) (string, bool)      // trim, chữ thường, rồi IsEmail
```

## Luật trong tag `validate`

Phân cách bằng dấu phẩy, áp theo thứ tự. Con trỏ `nil` bỏ qua mọi luật trừ `required`.

| Luật | Kiểu | Lỗi |
|---|---|---|
| `trim` | `string`, `*string` (sửa tại chỗ) | |
| `required` | chuỗi khác rỗng sau trim; con trỏ, map, slice khác nil | `required` |
| `runes=MIN..MAX` | số ký tự, được bỏ một đầu | `too_short` / `too_long` |
| `oneof=a\|b` | chuỗi | `not_in_enum` |
| `labels` | `map[string]string` hoặc `map[string]*string` | theo `ValidateLabels` |

Tag `code` và `msg` thay mã và thông báo của trường (không áp cho `labels`). `pointer` là `/` + tên json. Chỉ kiểm trường export ở cấp một, không đi vào struct lồng.

```go
type resourceInput struct {
	Name string `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
	Kind string `json:"kind" validate:"oneof=server|database|cluster"`
}
```

Luật phụ thuộc DB hoặc người gọi:

```go
errs := validate.Fields(&body)
if body.OwnerUserID == nil {
	errs = append(errs, apierr.Field("/owner_user_id", apierr.FieldRequired, "owner_user_id is required"))
}
if len(errs) > 0 {
	httpx.Fail(w, r, apierr.Validation(errs...))
	return
}
```

## Bẫy

Tag sai, hoặc `v` không phải con trỏ tới struct, làm `Fields` **panic**. Test mỗi route ít nhất một lần.
