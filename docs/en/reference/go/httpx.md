# `go/platform/httpx`

Tier: stable. Source: [facade](../../../../go/platform/httpx/httpx.go), [implementation](../../../../go/internal/platform/httpx/httpx.go). Example: [example_test.go](../../../../go/platform/httpx/example_test.go).

Reads and writes JSON in handlers.

## API

```go
func Decode(r *http.Request, v any) error
func DecodeOptional(r *http.Request, v any) error  // an empty body leaves v unchanged
func DecodeMergePatch(r *http.Request, v any) error
func JSON(w http.ResponseWriter, status int, v any) // nil v: no body
func Created(w http.ResponseWriter, location string, v any) // 201 + Location
func NoContent(w http.ResponseWriter)                       // 204
func Fail(w http.ResponseWriter, r *http.Request, err error)
func RequireActor(r *http.Request) (module.Actor, error)    // 401 when there is none
func ValidateLabels(labels map[string]string) error
func ValidateURL(raw string) error
```

Limits: `MaxBody` 1 MiB, `MaxJSONDepth` 20, `MaxArrayLen` 200, `MaxURLLen` 2048.

| Error from `Decode` | Response |
|---|---|
| `Content-Type` is not `application/json` | 415 |
| Body over 1 MiB | 413 |
| Unknown field | 422, `errors[].code = unknown_field` |
| Broken JSON, trailing data, deeper than 20, array over 200 | 400 |

- `DecodeMergePatch` differs only on PATCH: it accepts `application/merge-patch+json` (and `application/json` if the route does not declare `MergePatch()`). Other methods behave like `Decode`.
- `ValidateLabels`: keys `[a-z0-9_.-]{1,63}`, values up to 255.
- `ValidateURL`: only `http`/`https` with a host. It checks the form and does **not** block internal addresses; use `Deps.HTTP` for outbound calls.

## Example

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

To validate declared fields, use [validate.Decode](validate.md).
