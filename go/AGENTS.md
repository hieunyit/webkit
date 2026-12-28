# Backend Webkit (`go/`)

## Đọc theo việc

[CRUD](../docs/ai/backend/crud.md) · [PostgreSQL](../docs/ai/backend/database.md) · [Directory](../docs/ai/backend/directory.md) · [Quyền](../docs/ai/backend/permissions.md) · [Audit](../docs/ai/backend/audit.md) · [Jobs](../docs/ai/backend/jobs.md) · [Notify](../docs/ai/backend/notifications.md) · [Events](../docs/ai/backend/events.md) · [Storage](../docs/ai/backend/storage.md) · [Datasets](../docs/ai/backend/datasets.md) · [Duyệt plugin và plugin_read](../docs/ai/backend/plugin-lifecycle.md) · [Route và lỗi](../docs/ai/backend/routes-and-errors.md) · [Batch và idempotency](../docs/ai/backend/batch-and-idempotency.md) · [Config](../docs/ai/backend/config.md) · [HTTP ra ngoài](../docs/ai/backend/http-egress.md) · [Workspace](../docs/ai/backend/workspace.md) · [Extensions](../docs/ai/backend/extensions.md) · [Kiểm thử](../docs/ai/backend/testing.md) · [SDK Go](../docs/vi/reference/go/README.md)

## Bản đồ

| Thư mục | Là gì |
|---|---|
| [module](module/module.go) | Hợp đồng công khai của module: [Deps](module/deps.go), [Extensions](module/ext.go), [Write](module/write.go) |
| `platform` | Gói công khai dùng trong handler: `errors`, `httpx`, `validate`, `etag`, `pagination`, `query`, `batch`, `dataset`, `db` |
| `internal` | Core. Module và plugin **không** import được; đọc để hiểu hành vi |
| `testkit`, `module/moduletest` | Test có DB thật, và bản giả không cần DB |
| `webkit` | Dựng app |

Danh sách gói công khai và mức ổn định: [public-api](../docs/vi/guides/public-api.md). Đổi symbol công khai là đổi hợp đồng với người dùng khung.

## Luật (và vì sao)

- Nhận dependency qua `Init(ctx, d)`. Không tự mở pool: plugin isolated chỉ có quyền của role trong `Deps.DB`.
- Lấy actor bằng `module.ActorFrom(ctx)`. Không tin id người dùng trong body.
- Kiểm scope **trước** khi lộ dữ liệu, kể cả đếm, tìm, export và báo cáo.
- Ghi dữ liệu và audit trong một transaction (`module.Write`): không có thay đổi nào thiếu dấu vết.
- Lỗi trả qua `apierr` với `code` ổn định, message tiếng Anh; UI dịch theo `code`.
- Migration đã phát hành là bất biến. Thêm file mới.

## Kiểm tra

Khi đổi route hoặc shape HTTP, đối chiếu [hợp đồng OpenAPI](../api) và test route.

```bash
go test -count=1 ./go/<gói đang sửa>/...   # trước
make test PKG=./go/...                       # rộng hơn
make lint                                    # gofmt, vet, golangci-lint
```

Test cần DB đọc `WEBKIT_TEST_DB` và **xoá schema** nên chỉ trỏ vào DB test riêng (tên chứa `test` là một từ, ví dụ `webkit_test`; nếu không, đặt `WEBKIT_TEST_ALLOW_DROP=1`). Thiếu DB thì test skip: dùng `go test -v` để thấy.

Đặt tên tệp test theo hành vi được kiểm (`listen_reconnect_test.go`, `session_revoke_test.go`), không theo mã đợt, mã task hay vòng review. Không đổi tên hàng loạt tệp cũ.
