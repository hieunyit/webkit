# Công bố báo cáo tổng hợp

`inventory.resources` đếm tài nguyên theo loại, trạng thái và môi trường. Dùng mô hình dataset cho báo cáo tương tác cần giới hạn theo quyền của từng người xem.

1. Chốt metric, dimension, bộ lọc, quyền đọc và giới hạn dòng. Viết `module.DatasetSpec` với ID dạng `<plugin>.<name>` và nhãn song ngữ. Đăng ký provider trong [`Extensions.Datasets`](../../../plugins/inventory/backend/module.go) và khai báo ID trong [`capabilities.datasets`](../../../plugins/inventory/plugin.yaml).
2. Trong provider `Query`, lấy scope bằng `Deps.Authz.ScopeFilter` và áp dụng vào `dataset.Source` trước khi tổng hợp. Dùng biểu thức SQL cố định, tham số hóa giá trị lọc và chạy `dataset.Run` trên pool của plugin. Đối chiếu [provider inventory](../../../plugins/inventory/backend/ext.go), gồm cách xử lý tài nguyên không gắn khách hàng và tập scope rỗng.
3. Kiểm tra từ giao diện báo cáo hoặc qua `GET /datasets` rồi `POST /datasets/{dataset_id}:query`. Khi plugin khác cần đọc số liệu bằng SQL, xem [exported view và quyền `plugin_read`](../../guides/reporting.md). Quyền view cấp theo DB role của plugin đọc. Dataset áp dụng quyền của từng người xem.
4. Chạy `make plugin-sync` và `make plugin-preflight`. Dùng PostgreSQL test riêng để chạy `go test -count=1 ./plugins/inventory/backend -run '^TestR_2_InventoryDataset$'` cho mẫu. Khi thêm dataset, kiểm tra tài khoản toàn hệ thống, từng khách hàng, người không có quyền và nhóm không có dữ liệu. Xem [test mẫu](../../../plugins/inventory/backend/reporting_dataset_test.go).
