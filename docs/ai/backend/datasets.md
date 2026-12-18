# Dataset báo cáo

Đăng ký provider trong `Extensions().Datasets`. Provider có `Dataset() module.DatasetSpec` và `Query(ctx context.Context, q module.DatasetQuery) (*module.DatasetResult, error)`. Khai báo ID dạng `<module>.<name>`, metrics, dimensions, filters, quyền, và trần thời gian/số dòng. Plugin khai báo ID được cung cấp trong `capabilities.datasets`. [Hợp đồng dataset](../../../go/module/dataset.go), [Extensions](../../../go/module/ext.go).

- Registry chuẩn hóa query và kiểm quyền theo actor từ context. Với `DatasetSpec.Scoped`, provider gọi `d.Authz.ScopeFilter` và thu hẹp mọi truy vấn xuống scope cho phép. Dùng pool của chính module/plugin. `RowLevelPermission` là quyền toàn hệ thống riêng nếu dataset cho phép đọc từng dòng.
- Gọi `dataset.Run(ctx, pool, spec, q, src)` cho aggregate SQL. Điền biểu thức tĩnh của provider vào `dataset.Source.Columns`, `Metrics` và `From`. Truyền tham số scope qua `Where`/`Args`. Với time dimension, `Source.Time` là cột thời gian gốc dùng cho khoảng `[From, To)`. [SQL helper](../../../go/platform/dataset/dataset.go).
- Module tiêu thụ dùng `d.Datasets.Catalog(ctx)` hoặc `d.Datasets.Query(ctx, id, q)`. Plugin tiêu thụ cần `capabilities.datasets_read` khớp ID. [Reporting](../../guides/reporting.md).

Đối chiếu [provider Inventory](../../../plugins/inventory/backend/ext.go). Kiểm tra scope, query sai field/filter, timeout và kết quả `Truncated` khi dư số hàng. Chạy `go test ./go/platform/dataset ./plugins/inventory/backend`.
