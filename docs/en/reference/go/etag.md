# `go/platform/etag`

Tier: stable. Source: [etag.go](../../../../go/platform/etag/etag.go). Tests: [etag_test.go](../../../../go/platform/etag/etag_test.go), [example_test.go](../../../../go/platform/etag/example_test.go).

Optimistic locking on the `version` column. ETags look like `"v12"`.

```go
func Format(version int64) string
func Parse(raw string, allowWeak bool) (int64, bool)
func Set(w http.ResponseWriter, version int64)
func CheckIfMatch(r *http.Request, currentVersion int64) error // 428 missing; 412 wrong or weak; "*" passes
func ParseIfMatch(r *http.Request) (int64, error)              // for WHERE id = $1 AND version = $2
func CheckIfNoneMatch(w http.ResponseWriter, r *http.Request, currentVersion int64) bool // true: 304 already written
func RequireIfMatch(next http.Handler) http.Handler
```

`CheckIfNoneMatch` always sets the `ETag` header; when it returns `true`, return at once.

```go
row, err := m.q.GetResource(r.Context(), id)
if err != nil {
	httpx.Fail(w, r, db.NotFound(err))
	return
}
if etag.CheckIfNoneMatch(w, r, row.Version) {
	return
}
httpx.JSON(w, http.StatusOK, row)
```

On a module route, prefer the option [`module.RequireIfMatch()`](module.md#routes-and-permissions) and compare the version inside the transaction ([crud.Rows](crud.md)).

## Pitfalls

Comparing the version outside the transaction that locks the row is a race. Use `FOR UPDATE` or `WHERE version = $n`.
