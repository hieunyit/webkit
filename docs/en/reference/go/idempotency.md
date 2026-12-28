# `go/platform/idempotency`

Tier: stable. Source: [idempotency.go](../../../../go/platform/idempotency/idempotency.go). Tests: [idempotency_test.go](../../../../go/platform/idempotency/idempotency_test.go), [example_test.go](../../../../go/platform/idempotency/example_test.go).

Middleware for the `Idempotency-Key` header. The app already installs it for every route: **a module does not need to do anything**. Import this package when you assemble an app yourself or write tests.

```go
func Middleware(store Store, opts ...Options) func(http.Handler) http.Handler
func NewPGStore(pool *pgxpool.Pool) *PGStore // core.idempotency_keys
func NewMemoryStore() *MemoryStore           // test/dev
func Fingerprint(caller, method, path string, body []byte) []byte
```

`Options`: `TTL` (24 hours), `MaxBody` (JSON, 1 MiB), `MaxUploadBody` (11 MiB), `MaxResponse` (1 MiB), `Lease` (90 seconds), `Now`, `CallerFn`.

## Behavior

- Applies only to POST, PUT, PATCH and DELETE that carry the header. The key must be a UUID (400).
- The key is ignored when the caller is anonymous or the path contains `/auth/`.
- The fingerprint covers the caller (including the token), method, path + query, and body. Multipart is hashed part by part, so a different boundary still matches.
- An identical resend: replayed, with the header `Idempotent-Replayed: true`. Different content: 422 `idempotency_key_reused`. Still running: 409 `idempotency_key_in_progress`.
- Not stored (can run again): 401, 403, 412, 415, 428, 429 and 5xx.
- A response over `MaxResponse`: a resend gets 422 and the operation does not run again. The same goes for a [`NoReplayStore`](module.md#routes-and-permissions) route after a 2xx.
- Body over the ceiling: 413. Only some headers are stored (`Content-Type`, `Location`, `ETag`, `Cache-Control`, `Allow`, `Retry-After`, `WWW-Authenticate`).

```go
h := idempotency.Middleware(idempotency.NewMemoryStore(), idempotency.Options{
	CallerFn: func(*http.Request) string { return "user:1" },
})(next)
```

A `Store` of your own (`Begin`, `Complete`, `Abort`, `Cleanup`) has no lease: an `in_progress` key stays for the whole `TTL` if the process dies.

## Pitfalls

- `CallerFn` must tell apart the API tokens of one owner; otherwise one token receives another token's response.
- This is not a transaction: an operation that writes to several systems needs [twophase](twophase.md).
