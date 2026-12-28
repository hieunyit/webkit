# Biên bản diễn tập vận hành

## 2026-12-14: cụm thử cục bộ
Môi trường: k3s v1.30.6 một node trong Docker trên máy dev; `app.deploy_env=production`; Postgres 16 bật TLS với CA riêng, `sslmode=verify-full`; role theo `deploy/db-roles.sql`; 2 pod app. Một pod khác gọi API liên tục qua Service (khoảng 10 yêu cầu/giây) để đếm lỗi. Dữ liệu rất nhỏ, nên thời gian khôi phục dưới đây **không** đại diện cho production.

| Bài | Kết quả |
|---|---|
| Cài mới | Job migrate xong, 2 pod sẵn sàng sau 15 giây |
| Nâng cấp, `helm rollback`, nâng cấp lại | 773/773 yêu cầu trả 200. Hai bản có cùng schema, nên chưa kiểm được rollback qua một migration |
| Xoá cưỡng bức một pod | 265/265 yêu cầu trả 200, pod mới lên sau vài giây |
| CronJob `partitions` chạy tay | Đạt |
| Mất database khoảng 40 giây | Pod chuyển sang không sẵn sàng rồi tự phục hồi; không pod nào khởi động lại |
| Khôi phục tới thời điểm (PITR) | Đúng mốc: 3 bản ghi bị xoá sau mốc có lại, bản ghi thêm sau mốc biến mất. 25 giây từ lúc dựng instance mới tới lúc app phục vụ |
| Bật/tắt `migrate.enabled` trên bản đang chạy | Đạt sau khi sửa ServiceAccount |

Lỗi tìm được và đã sửa: chart không gắn được CA riêng của Postgres; `webkit_app` thiếu quyền khoá dòng ở `core.audit_plugin_pending` nên audit của plugin kẹt trong hàng đợi; đổi `migrate.enabled` làm `helm upgrade` bị từ chối.

Chưa diễn tập: cụm nhiều node, ingress thật, Argo CD, CloudNativePG/pgBackRest với kho đối tượng ngoài cụm, dữ liệu cỡ production, rollback qua migration.
