# `go/platform/validate`

Tier: stable. Source: [validate.go](../../../../go/platform/validate/validate.go), [email.go](../../../../go/platform/validate/email.go). Tests: [validate_tags_test.go](../../../../go/platform/validate/validate_tags_test.go), [example_test.go](../../../../go/platform/validate/example_test.go).

Validates a request struct by its tags and returns the standard 422.

```go
func Decode(r *http.Request, v any) error           // httpx.Decode + Struct
func DecodeMergePatch(r *http.Request, v any) error // a missing field is a nil pointer and is skipped
func Struct(v any) error                            // nil, or a 422 that lists every bad field
func Fields(v any) []apierr.FieldError              // to combine with checks of your own
func Columns(errs []apierr.FieldError) map[string]string // for ImportRowPlan.Errors
func IsEmail(s string) bool
func NormalizeEmail(raw string) (string, bool)      // trim, lower case, then IsEmail
```

## Rules in the `validate` tag

Separated by commas and applied in order. A `nil` pointer skips every rule except `required`.

| Rule | Type | Error |
|---|---|---|
| `trim` | `string`, `*string` (changed in place) | |
| `required` | a string that is not empty after trimming; a non-nil pointer, map or slice | `required` |
| `runes=MIN..MAX` | number of characters, one end may be left out | `too_short` / `too_long` |
| `oneof=a\|b` | string | `not_in_enum` |
| `labels` | `map[string]string` or `map[string]*string` | as `ValidateLabels` |

The tags `code` and `msg` replace the field's code and message (not for `labels`). `pointer` is `/` + the json name. Only top-level exported fields are checked; nested structs are not.

```go
type resourceInput struct {
	Name string `json:"name" validate:"trim,runes=1..120" code:"invalid_format" msg:"Name must be 1-120 characters"`
	Kind string `json:"kind" validate:"oneof=server|database|cluster"`
}
```

Rules that depend on the DB or the caller:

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

## Pitfalls

A bad tag, or a `v` that is not a pointer to a struct, makes `Fields` **panic**. Test every route at least once.
