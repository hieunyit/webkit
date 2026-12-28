# Object storage và upload

`Deps.Storage` lưu tệp bền trong namespace riêng của plugin, có quota, quét virus (khi có scanner) và link tải ký sẵn. Tệp tạm để xử lý dùng [Workspace](workspace.md). Đừng ghi tệp bền ra đĩa cục bộ.

## Khai báo

```yaml
capabilities:
  storage: {quota_mb: 1024, max_object_mb: 10, max_objects: 20000}
```

Trần do vận hành đặt (`storage.max_quota_mb`, …).

## API

```go
Put(ctx, key, r, module.PutOptions{ContentType, Filename, MaxSize, Scan}) (module.ObjectInfo, error)
Get(ctx, key) (io.ReadCloser, module.ObjectInfo, error)
Stat(ctx, key) (module.ObjectInfo, error)
Delete(ctx, key) error            // không có thì vẫn nil; có audit storage.object.delete
List(ctx, prefix, pageToken, limit) (module.ObjectPage, error) // limit mặc định 100, tối đa 1000
PresignGet(ctx, key, module.PresignOptions{TTL, Inline}) // link /api/v1/files/<token>
Usage(ctx) (module.StorageUsage, error)
```

`key` dài 1-512, chỉ `A-Za-z0-9._/-`. `PresignGet` cùng origin, TTL mặc định 5 phút, tối đa 1 giờ; `Inline` chỉ cho ảnh và PDF. Đối tượng bị thay hoặc xoá thì link cũ trả 404.

## Upload từ HTTP: `platform/upload`

```go
_, err := upload.Store(r, m.deps.Storage, key, upload.Options{
	Field:    "file",      // mặc định
	MaxBytes: 10 << 20,
	Allowed:  []string{"image/*", "application/pdf"}, // kiểu được đánh hơi từ nội dung
	Scan:     true,
})
```

Route upload đặt `module.WithTimeout(2*time.Minute)`. Nội dung chủ động (HTML, SVG, …) chỉ nhận khi ghi đúng kiểu trong `Allowed`. Có `upload.Images`, `upload.Documents`. `Receive` cho xử lý nhiều phần; `upload.SanitizeFilename`, `upload.Sniff`. Test dùng `upload.MultipartForm`.

## Ghi nhất quán với database

Put xong rồi commit dòng là hai bước: tiến trình chết ở giữa sẽ để lại tệp mồ côi hoặc dòng trỏ tệp không có. Hai cách:

- `platform/twophase` (thử nghiệm): dòng `pending` và thao tác trong một tx, Put, rồi commit; job reconciler hoàn tất hoặc hoàn tác. Xem [`attachments.go`](../../../plugins/inventory/backend/attachments.go) và [hướng dẫn](../../vi/guides/module-authoring.md#nhất-quán-qua-nhiều-bước-platformtwophase-pending--committed).
- Xoá: đánh dấu `deleting` và phát event trong một tx, subscriber xoá đối tượng rồi xoá dòng.

Lưới an toàn: `Extensions.OrphanCollectors` (tên bắt đầu `<id>.`, `MinAge` mặc định 1h), chạy theo `storage.orphan_gc` mỗi 15 phút. Sealed key (`module.SealAndDelete`) chặn ghi lại key đã xoá.

## Lỗi

| Lỗi | HTTP |
|---|---|
| Không phải multipart | 415 `unsupported_media_type` |
| Quá `MaxBytes` | 413 `payload_too_large` |
| Kiểu không cho phép | 415 `file_type_not_allowed` |
| Thiếu phần `file` | 422 `validation_failed`, pointer `/file` |
| Hết quota | 409 `storage_quota_exceeded` |
| Phát hiện mã độc | 422 `file_infected` |
| Scanner lỗi | 503 `unavailable` |

Lỗi của SDK: `ErrStorageNotDeclared`, `ErrStorageQuota`, `ErrObjectTooLarge`, `ErrInvalidObjectKey`, `ErrInfected`, `ErrScanUnavailable`, `ErrStorageUnavailable`, `ErrNotFound`. `upload.Problem(err, opts)` đổi sang problem. Không cấu hình `storage.scan.clamav_addr` thì không quét.

## Test

Fake `ObjectStorage` qua `app.SetDeps`, hoặc DB và storage thật như test inventory. Kiểm kiểu bị cấm, quá cỡ, và tải của người không có quyền.

## Sai lầm hay gặp

- Tin `Content-Type` của client. `Allowed` đánh hơi nội dung.
- Đặt tên key từ tên tệp người dùng.
- Trả link tải mà không kiểm quyền đối tượng trước.

## Nguồn

[`upload`](../../../go/platform/upload), [`twophase`](../../../go/platform/twophase), [hướng dẫn](../../vi/guides/module-authoring.md#lưu-trữ-file-depsstorage), [UploadField](../../../web/packages/webkit-ui/src/components/UploadField.tsx).
