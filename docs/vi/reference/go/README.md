# Tham chiếu SDK Go

Mỗi trang mô tả một gói public của module `github.com/hieunyit/webkit`: dùng để làm gì, chữ ký chính xác, giới hạn, lỗi trả ra, ví dụ và bẫy thường gặp. Danh sách gói, tầng ổn định và cam kết SemVer nằm ở [public-api.md](../../guides/public-api.md). Code ngoài cây `go/` không import được `go/internal/...`.

Xem doc comment tại chỗ: `cd go && go doc -all ./platform/pagination`.

## Bắt đầu từ đâu

| Bạn muốn | Trang |
|---|---|
| Dựng app, chạy CLI | [webkit](webkit.md) |
| Viết module: route, quyền, ghi + audit, job, event | [module](module.md) |
| Dùng dịch vụ trong `module.Deps` (Storage, Directory, Dataset, Workspace...) | [module-services](module-services.md) |
| Viết `plugin.yaml` | [module-plugin](module-plugin.md) |

## Gói

| Gói | Tier | Trang |
|---|---|---|
| `go/webkit` | stable | [webkit](webkit.md) |
| `go/module` | stable | [module](module.md), [dịch vụ](module-services.md), [plugin](module-plugin.md) |
| `go/platform/config` | stable | [config](config.md) |
| `go/platform/db` | stable | [db](db.md) |
| `go/platform/errors` | stable | [errors](errors.md) |
| `go/platform/httpx` | stable | [httpx](httpx.md) |
| `go/platform/validate` | stable | [validate](validate.md) |
| `go/platform/crud` | stable | [crud](crud.md) |
| `go/platform/etag` | stable | [etag](etag.md) |
| `go/platform/query` | stable | [query](query.md) |
| `go/platform/pagination` | stable | [pagination](pagination.md) |
| `go/platform/batch` | stable | [batch](batch.md) |
| `go/platform/idempotency` | stable | [idempotency](idempotency.md) |
| `go/platform/upload` | stable | [upload](upload.md) |
| `go/platform/dataset` | stable | [dataset](dataset.md) |
| `go/platform/twophase` | experimental | [twophase](twophase.md) |
| `go/module/moduletest` | test-support | [moduletest](moduletest.md) |
| `go/testkit`, `go/testkit/contract` | test-support | [testkit](testkit.md) |
| `go/api/coreapi` | stable | [coreapi](coreapi.md) |

Symbol Experimental (ví dụ `module.Human`, `module.Machines`, `module.CoreStats`) được liệt kê ở [public-api.md](../../guides/public-api.md#experimental). Chúng có thể đổi ở bản MINOR.

## Đường đi của một request ghi

Ví dụ `PATCH` một đối tượng, theo thứ tự:

1. Middleware chung (request id, log, xác thực, CSRF, rate limit).
2. Router kiểm quyền của route ([module](module.md#route-và-quyền)): 401 hoặc 403.
3. Tiền điều kiện của route: 415 (`MergePatch`), 428 (`RequireIfMatch`); rồi kiểm request theo OpenAPI.
4. Handler: [validate](validate.md) đọc body, [module.Write](module.md#ghi-audit-event) mở transaction, [crud](crud.md) khoá dòng và so [If-Match](etag.md).
5. Lỗi trả ra dạng [problem+json](errors.md).

Nhiều ví dụ trong các trang này là `Example...` chạy được trong `example_test.go` cạnh mã nguồn. Code mẫu đầy đủ nhất là plugin [inventory](../../../../plugins/inventory/backend/module.go).
