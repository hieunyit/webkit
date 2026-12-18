# Object storage và upload

Dùng `d.Storage` cho object thuộc namespace module/plugin. Plugin khai báo `capabilities.storage` với quota và giới hạn kích thước. Key dài 1–512 ký tự, dùng chữ ASCII, số, `._/-`, chia segment không rỗng và bỏ segment `.`/`..`. [Storage](../../../go/module/storage.go), [manifest Inventory](../../../plugins/inventory/plugin.yaml).

- Upload multipart bằng `upload.Store(r, d.Storage, key, opts)` để stream, giới hạn dung lượng và kiểm tra loại tệp theo options. Với reader có sẵn, dùng `d.Storage.Put(ctx, key, reader, module.PutOptions{MaxSize: maxBytes, Scan: true})`. `Get(ctx, key)` trả reader cần đóng. [Upload helper](../../../go/platform/upload/upload.go).
- Kiểm quyền truy cập bản ghi trước khi gọi `PresignGet(ctx, key, opts)`. URL cùng origin tải được khi chưa hết hạn mà không cần session. Thay hoặc xóa object làm token của version cũ trả 404. `List` dùng `NextPageToken`.
- Khi object có metadata trong DB, theo mẫu Inventory với pending row, bước object bên ngoài transaction, commit metadata trong transaction và reconcile khi bị ngắt. Xóa metadata kèm event rồi cleanup object bằng handler idempotent. Đăng ký `Extensions.OrphanCollectors` nếu cần dọn object rơi rớt theo tuổi. [Attachments](../../../plugins/inventory/backend/attachments.go), [twophase](../../../go/platform/twophase/twophase.go).

Kiểm tra file vượt giới hạn, quota hoặc lỗi scan và luồng retry sau ngắt. Chạy `go test ./go/platform/upload ./go/platform/twophase`.
