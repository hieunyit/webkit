# `go/module`: dịch vụ trong `Deps`

`Deps` là mọi thứ lõi đưa cho module tại `Init`. Nguồn: [deps.go](../../../../go/module/deps.go).

| Trường | Kiểu | Ghi chú |
|---|---|---|
| `DB`, `Tx` | `*pgxpool.Pool`, `TxRunner` | Pool của module (plugin isolated có role riêng). `Tx.WithTx(ctx, fn)` commit khi `nil`. |
| `Authz`, `Audit`, `Events`, `Jobs` | | Xem [module](module.md). |
| `Users` | `UserReader` | `Get` (`ErrNotFound`), `GetMany`. |
| `Notify` | `Notifier` | `Send(ctx, tx, Notification)`. Plugin cần `capabilities.notify`. |
| `Settings` | `Settings` | `Get`, `GetInto`: giá trị DB, không có thì `Default`. |
| `Config`, `Log`, `Clock` | | Section `modules.<name>`; logger đã gắn tên module; `Clock.Now()`. |
| `Pages` | `PageCodec` | Ký page token. Dùng với [pagination](pagination.md). |
| `Services` | `Services` | [Service registry](module.md#service-giữa-các-module). |
| `Storage`, `Datasets` | | Xem dưới. |
| `HTTP`, `Secrets`, `Integrations`, `Directory`, `Capabilities`, `Workspace` | | Chủ yếu cho plugin; `nil` hoặc rỗng với module thường (trừ `Capabilities` rỗng). |
| `Go` | `PluginGoFunc` | Chạy goroutine gắn vòng đời app, có recover. Plugin dùng nó thay cho `go`. |
| `Human`, `Machines`, `CoreStats` | | Experimental. |

## Storage

Nguồn: [storage.go](../../../../go/module/storage.go).

```go
type Storage interface {
	Put(ctx context.Context, key string, r io.Reader, opts PutOptions) (ObjectInfo, error)
	Get(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error)
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	Delete(ctx context.Context, key string) error
	List(ctx context.Context, prefix, pageToken string, limit int) (ObjectPage, error)
	PresignGet(ctx context.Context, key string, opts PresignOptions) (string, error)
	Usage(ctx context.Context) (StorageUsage, error)
}
```

- Mỗi module có namespace riêng. Khoá 1-512 ký tự `A-Za-z0-9._/-`, không có `/` đầu, đoạn rỗng, `.` hay `..`.
- `Put` thay object nguyên tử và idempotent theo khoá. `PutOptions{ContentType, Filename, MaxSize, Scan}`; `Scan` chạy antivirus, scanner không trả lời thì thất bại.
- `List`: `limit` 1-1000, mặc định 100. `Delete` ghi audit, xoá khoá không tồn tại không lỗi.
- `PresignGet` trả URL cùng origin, mặc định 5 phút, tối đa 1 giờ; `Put`/`Delete` sau đó làm URL thành 404.
- Plugin cần `capabilities.storage`, nếu không mọi lệnh trả `ErrStorageNotDeclared`.
- Lỗi (`errors.Is`): `ErrNotFound`, `ErrStorageNotDeclared`, `ErrStorageQuota`, `ErrObjectTooLarge`, `ErrInvalidObjectKey`, `ErrInfected`, `ErrScanUnavailable`, `ErrStorageUnavailable`. Đổi sang HTTP bằng [upload.Problem](upload.md).
- `SealableStorage` và `SealAndDelete(ctx, store, key)`: khoá dùng một lần, không ghi lại được. Store không hỗ trợ thì `ErrStorageSealUnsupported` (hoặc `ErrStorageKeySealed` khi ghi khoá đã niêm).

## Dataset

Nguồn: [dataset.go](../../../../go/module/dataset.go). Hướng dẫn: [reporting](../../../en/guides/reporting.md).

```go
type DatasetProvider interface {
	Dataset() DatasetSpec
	Query(ctx context.Context, q DatasetQuery) (*DatasetResult, error)
}
type DatasetRegistry interface {
	Catalog(ctx context.Context) ([]DatasetSpec, error)
	Query(ctx context.Context, id string, q DatasetQuery) (*DatasetResult, error)
}
```

- `DatasetSpec.ID` dạng `<module>.<name>`; khai `Metrics`, `Dimensions`, `Filters`, `Permissions`, `Scoped`, `TimeDimension`, `DrillDown`.
- Registry gọi `Spec.Normalize(q, now)` trước provider: điền metric, khoảng thời gian, limit; từ chối tên ngoài allowlist bằng `*DatasetQueryError` (422).
- `Query` của provider **phải** thu hẹp dữ liệu theo quyền của actor trong `ctx` (dataset `Scoped`).
- Trần: `MaxRows` mặc định 1000, tối đa 10000; khoảng mặc định 30 ngày, tối đa 731; timeout mặc định 5s, tối đa 15s.
- Toán tử lọc: `eq`, `ne`, `in`, `gte`, `lte`. `Ops` mặc định `eq`, `ne`, `in`.
- Dựng SQL bằng [platform/dataset](dataset.md). Plugin đọc dataset khác cần `capabilities.datasets_read`.

## Directory

Nguồn: [directory.go](../../../../go/module/directory.go). Chỉ có với plugin; kiểm `deps.Directory.Available()`.

- `Users`: `Get`, `GetMany`, `Search`, `Page`. `Groups`: `Get`, `GetMany`, `Search`, `Page`. `Memberships`: `MembersPage`, `UserGroupsPage`, `HasMember`.
- Phân trang keyset: `PageRequest{After, Limit}` → `Page[T]{Items, Next}`; không có tổng số.
- Giới hạn: mặc định 50, tối đa 100 (user/group) hoặc 200 (membership); `GetMany` tối đa 500 id, hơn thì `ErrInvalidArgument`. Nhiều id thì dùng `LoadUsers`, `LoadGroups`, `UserNames` hoặc `BatchLoad`, tránh gọi từng cái.
- Thiếu capability là `*PermissionError`, không phải danh sách rỗng. Timeout hoặc mất kết nối là `ErrUnavailable` (thử lại được).
- Trước khi đồng bộ coi danh bạ rỗng là "đã xoá hết", gọi `deps.Capabilities.Require(module.CapUsersDirectory)`.

## Capabilities

`CapabilitySet.Has(name)` và `Require(name)` trả trạng thái được duyệt **hiện tại**; chỉ báo cáo, không cấp quyền. Tên dạng `core_read:users_directory`, `notify`, `datasets_read:<id>`.

## Gọi ra ngoài: HTTP, Secrets, Integrations

- `Deps.HTTP` (`HTTPClient`): chỉ tới host trong `capabilities.egress`; địa chỉ riêng, link-local, metadata bị chặn khi dial. Thư viện cần `*http.Client` thì dùng `StdClient()`, không thay `Transport`.
- `Deps.Secrets.Get(name)`: env `WEBKIT_PLUGIN_<ID>_*` đã khai; tên ngoài danh sách là `ErrSecretNotDeclared`.
- `Deps.Integrations.Client(id)`: profile do operator cấu hình; credential do transport chèn. `ErrIntegrationNotDeclared`, `ErrIntegrationUnavailable`.

## Workspace

Thư mục tạm riêng của plugin ([workspace.go](../../../../go/module/workspace.go)): `Create`, `Append`, `Open`, `Stat`, `List`, `MkdirAll`, `Remove`, `Usage`. Có quota; file bị xoá sau TTL (mặc định 1 giờ, quét mỗi 10 phút). Lỗi: `ErrWorkspacePath`, `ErrWorkspaceQuota`, `ErrWorkspaceClosed`. Dữ liệu cần giữ thì để ở `Storage`.
