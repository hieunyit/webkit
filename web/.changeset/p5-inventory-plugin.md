---
---

Đợt P5: inventory thành plugin. Như các changeset chưa phát hành khác, frontmatter rỗng (gộp vào 1.0.0, không bump).

- `apps/demo`: inventory không còn là module trong `src/modules/inventory`; app lấy nó từ `plugins_gen.ts`
  (`@webkit-plugin/inventory`, workspace `../plugins/inventory/frontend`) và chỉ mount khi plugin đang bật. Trang
  `/showcase` (chỉ cho demo) chuyển sang module `src/modules/showcase`.
- `@hieunyit/webkit-core`: thêm `loadPlugins(loaders)` và kiểu `PluginLoader`. `plugins_gen.ts` giờ liệt kê plugin dạng
  chunk lười (`() => import('@webkit-plugin/<id>')`); entry của app gọi `loadPlugins(plugins)` rồi mới `createApp`.
  Thêm plugin không làm tăng bundle tải đầu (150,43/152 KB, trước 151,86).
- `@webkit-plugin/inventory`: dòng kết quả Ctrl+K nạp lười sau Suspense riêng.
- `@hieunyit/webkit-app`: hộp xác nhận bật/tắt plugin không tự đóng trong lúc request đang chạy (hộp xác thực lại có
  thể mở chồng lên).
