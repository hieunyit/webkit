# `go/platform/idempotency`

Tier: stable. Nguồn: [idempotency.go](../../../../go/platform/idempotency/idempotency.go). Test: [idempotency_test.go](../../../../go/platform/idempotency/idempotency_test.go), [example_test.go](../../../../go/platform/idempotency/example_test.go).

Middleware cho header `Idempotency-Key`. App đã cài sẵn cho mọi route: **module không cần làm gì**. Import gói này khi tự lắp app hoặc viết test.

```go
func Middleware(store Store, opts ...Options) func(http.Handler) http.Handler
func NewPGStore(pool *pgxpool.Pool) *PGStore // core.idempotency_keys
func NewMemoryStore() *MemoryStore           // test/dev
func Fingerprint(caller, method, path string, body []byte) []byte
```

`Options`: `TTL` (24 giờ), `MaxBody` (JSON, 1 MiB), `MaxUploadBody` (11 MiB), `MaxResponse` (1 MiB), `Lease` (90 giây), `Now`, `CallerFn`.

## Hành vi

- Chỉ áp cho POST, PUT, PATCH, DELETE có header. Khoá phải là UUID (400).
- Bỏ qua khoá khi người gọi ẩn danh hoặc đường dẫn chứa `/auth/`.
- Fingerprint gồm người gọi (kể cả token), method, path + query, body. Multipart được băm theo từng part nên đổi boundary vẫn khớp.
- Gửi lại giống hệt: replay, header `Idempotent-Replayed: true`. Khác nội dung: 422 `idempotency_key_reused`. Đang chạy: 409 `idempotency_key_in_progress`.
- Không lưu (chạy lại được): 401, 403, 412, 415, 428, 429 và 5xx.
- Response quá `MaxResponse`: gửi lại nhận 422, không chạy lại thao tác. Route [`NoReplayStore`](module.md#route-và-quyền) cũng vậy sau 2xx.
- Body quá trần: 413. Chỉ một số header được lưu (`Content-Type`, `Location`, `ETag`, `Cache-Control`, `Allow`, `Retry-After`, `WWW-Authenticate`).

```go
h := idempotency.Middleware(idempotency.NewMemoryStore(), idempotency.Options{
	CallerFn: func(*http.Request) string { return "user:1" },
})(next)
```

`Store` tự viết (`Begin`, `Complete`, `Abort`, `Cleanup`) không có lease: khoá `in_progress` giữ suốt `TTL` nếu process chết.

## Bẫy

- `CallerFn` phải phân biệt các API token của cùng một chủ, nếu không token này nhận response của token kia.
- Đây không phải transaction: thao tác ghi nhiều hệ thống cần [twophase](twophase.md).
