# Đánh giá hiệu năng từ bên ngoài (người dùng gửi, 2026-12-12), kèm kết quả xác minh sơ bộ của người điều phối

Lưu ý: đường dẫn trong bản đánh giá dùng go/core/...; sau đợt L5, code đã chuyển sang go/internal/core/...

1. **P2: đường xác thực bằng cookie session nặng hơn đường Bearer.**
   Kết quả: **ĐÚNG**. internal/core/auth/middleware.go:196 gọi isSuper bằng một query riêng và không gắn audit.WithActorInfo, nên mỗi thao tác ghi phải tra Users.Get thêm một lần.
2. **P3a: CSV import chèn từng dòng.**
   Kết quả: **ĐÚNG**. internal/core/dataio/http.go:190-201 INSERT từng dòng trong request; ValidateImport cũng UPDATE từng dòng.
   Riêng ý "timeout 30s" thì đã lỗi thời: đợt L1 đã chuyển sang hạn theo từng route.
3. **P3b: users:batchInvite chạy tuần tự từng user.**
   Kết quả: **MỘT PHẦN**. Mỗi lần tối đa 200 user. Mail được đưa vào hàng đợi sau commit. Việc kiểm email và insert có thể gộp lại thành ít query hơn.
4. **P3c: rbac chưa có BatchGet.**
   Kết quả: **ĐÃ SỬA TRƯỚC** (đợt L1). Xem internal/core/rbac/service.go:671-693, dùng module.GetScopes.
5. **P4a: cấu hình pool DB và metric chờ pool.**
   Kết quả: **ĐÚNG**. Chỉ cấu hình được max_conns, chưa có min_conns, max_conn_lifetime, max_conn_idle_time. Metric webkit_db_pool_wait_count_total chưa tồn tại, trong khi panel ở files/dashboard.json:733 đang vẽ theo metric đó.
6. **P4b: jobs.concurrency đọc sai key.**
   Kết quả: **ĐÃ SỬA TRƯỚC** (K2 R2-5, jobs.go:607 đọc root key).
   Phần còn lại ĐÚNG, mức thấp: DispatchEventsOnce chạy một luồng và dùng polling, chưa dùng LISTEN/NOTIFY.
7. **P5: sizing, gồm Argon2id, include_total và benchmark.**
   Kết quả: **ĐÚNG** ở phần tài liệu và benchmark. Còn thiếu:
   - mục sizing trong PERF.md;
   - benchmark GET /users/{id} (SLO ≤ 100 ms);
   - soak test.
   Về include_total trên UI: chỉ dùng cho số đếm trên tab users (page_size=1); cần kiểm thêm trang audit.
