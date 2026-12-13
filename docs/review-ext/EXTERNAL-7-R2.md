# EXTERNAL-7 - R2: kết luận

Phạm vi: `plugins/reports/frontend` (mục 5.4) và câu về reporting trong mục 4.6.

| Điểm | Kết luận | Bằng chứng (bản 55e7535) | Cách sửa | Test |
|---|---|---|---|---|
| 5.4 ReportBuilder mất filter 2..N khi sửa | ĐÚNG, rộng hơn mô tả | `ReportBuilder.tsx:19` chỉ lấy `filters?.[0]`; `toSource` dựng lại query chỉ từ metrics, group_by và filter đó. PATCH thay cả `definition`, nên `start_at`, `end_at`, `limit`, `order_by`, `is_row_level` cũng mất. Sửa một filter `in` nhiều giá trị chỉ còn một giá trị | Bản nháp giữ mọi filter và các trường không hiển thị; giao diện sửa, thêm, bỏ từng filter (tối đa 20 như server); bỏ một cột thì bỏ luôn `order_by` theo cột đó | `editing a report keeps filters 2..N…`, `filters are edited, added and removed one by one` |
| 5.4 ReportChart kẹt `asTable` | ĐÚNG | `useState(chart === 'table')` chỉ chạy lúc mount; phần xem trước giữ component khi đổi loại biểu đồ | Đổi loại thì về chế độ mặc định của loại mới; trang báo cáo đặt `key` theo id báo cáo để không mang lựa chọn sang báo cáo khác | `the table view does not stick when the chart type changes` |
| 5.4 số âm bị ép về 0 | ĐÚNG | `Math.max(0, v)` trong `y()`, cột có `h <= 0` không được vẽ | Trục có cả phần dưới 0, vạch 0 đậm hơn, cột âm vẽ xuống dưới | `a bar/line chart draws negative values below the zero line…` |
| 5.4 `role="img"` bọc phần tử focusable | ĐÚNG | `<svg role="img">` chứa các `<g tabIndex=0>`; con của `img` là presentational | `role="graphics-document"`; bỏ `aria-pressed` ở nút có nhãn tự đổi | cùng test trên (axe không có vi phạm) |
| 4.6 `MaxConcurrent`/`MaxPerActor` nhân N replica | ĐÚNG | `reporting.go`: cả hai là channel trong process. 10 pod = 80 truy vấn cùng lúc, một actor tối đa 20 | Không đổi code (cần chọn phương án). Đã ghi trần thật và 4 phương án trong `docs/guides/reporting.md`, "Cluster-wide ceiling" | không có |

## Ghi chú cho 4.6
- Rate limit 60 lần/phút mỗi actor là chung cho cả cụm khi `limits.rate_limit_store: postgres` (mặc định của chart). Nó
  chỉ phủ `/datasets` và `:query`; chạy báo cáo qua `/reports/*` chỉ bị chặn bởi hai trần đồng thời.
- Dataset lõi chạy trên pool lõi. Với `db.max_conns: 10`, 8 truy vấn dataset có thể chiếm 8/10 kết nối của một pod.
- Đề xuất: làm phương án 1 trước (trần mỗi pod = tổng / `db.expected_replicas`, cấu hình được); nếu cần trần cứng thì
  phương án 2 (role đọc riêng có `CONNECTION LIMIT`, giải quyết luôn việc dùng chung pool lõi). Không cần Redis.

## Rà soát các sửa đổi lúc 12:55-12:57 (không rõ tác giả)

| File | Kết luận |
|---|---|
| `plugins/reports/api/reports.openapi.yaml` | Giữ. Chỉ bổ sung mô tả: 409/429/503, Idempotency-Key cho POST (middleware toàn cục đã xử lý), `additionalProperties: false`, `Timestamp` |
| `plugins/reports/backend/handlers.go` | Giữ. Thông điệp `range_days` "0 and 366" khớp spec (`minimum: 0`) |
| `ReportBuilder.tsx`, `ReportChart.tsx` | Giữ, sửa nhãn trục (xem dưới) |
| `plugins/inventory/backend/attachments.go` | Ý đúng (spec đã khai `page_size`/`page_token` nhưng handler bỏ qua), cách làm sai: gọi `pagination.KeyFor`, hàm trả khoá ký token và bị analyzer cấm trong plugin. Thay bằng `pagination.WriteSlice`. Test: thêm phần phân trang vào `TestR_3_InventoryAttachmentsPlugin` |
| `ResourceAttachmentsDialog.tsx` | Giữ hộp xác nhận xoá. Sửa `safeDownloadUrl`: `/\host` lọt qua và trỏ ra ngoài; bỏ toast trùng với lỗi trong hộp. Test: `web/apps/demo/src/attachments.r2.test.tsx`; e2e `r3-attachments.spec.ts` thêm bước xác nhận (spec này đã hỏng vì hộp xác nhận mới) |
| `CustomerSwitcher.tsx`, i18n inventory | Giữ. Nhãn lấy từ i18n thay cho chữ cứng |

## Sửa thêm ngoài mô tả của review
- Không chọn được cùng một chiều hai lần; giá trị không hữu hạn không làm hỏng biểu đồ; nhãn trục rút gọn (1,25K).
  Phần này do một phiên khác thêm vào cây lúc 12:55, R2 đã đọc lại và sửa một lỗi: nhãn trục của số nhỏ bị làm tròn
  trùng nhau (test `axis labels of small values stay distinct`).
- Còn lại: giá trị null của chỉ số vẫn được vẽ là 0 trên biểu đồ (bảng hiện "—").

Các test nằm ở `web/apps/demo/src/reports.r2.test.tsx`. Đã chạy chúng với hai file trang của bản 55e7535: 7 test mới đều
thất bại, 3 test cũ pass.
