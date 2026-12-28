# `go/platform/etag`

Tier: stable. Nguồn: [etag.go](../../../../go/platform/etag/etag.go). Test: [etag_test.go](../../../../go/platform/etag/etag_test.go), [example_test.go](../../../../go/platform/etag/example_test.go).

Khoá lạc quan dựa trên cột `version`. ETag dạng `"v12"`.

```go
func Format(version int64) string
func Parse(raw string, allowWeak bool) (int64, bool)
func Set(w http.ResponseWriter, version int64)
func CheckIfMatch(r *http.Request, currentVersion int64) error // 428 thiếu; 412 sai hoặc yếu; "*" qua
func ParseIfMatch(r *http.Request) (int64, error)              // cho WHERE id = $1 AND version = $2
func CheckIfNoneMatch(w http.ResponseWriter, r *http.Request, currentVersion int64) bool // đã ghi 304
func RequireIfMatch(next http.Handler) http.Handler
```

`CheckIfNoneMatch` luôn đặt header `ETag`; trả `true` thì return ngay.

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

Trên route của module, ưu tiên option [`module.RequireIfMatch()`](module.md#route-và-quyền) và so version trong transaction ([crud.Rows](crud.md)).

## Bẫy

So version ngoài transaction khoá dòng là race. Dùng `FOR UPDATE` hoặc `WHERE version = $n`.
