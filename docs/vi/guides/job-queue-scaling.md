# Ranh giới khi mở rộng hàng đợi job

Bên tạo job ghi bản ghi job bền vững ngay trong giao dịch PostgreSQL của nơi gọi. Đây là đảm bảo transactional outbox: thay đổi nghiệp vụ và job của nó hoặc cùng commit, hoặc không bên nào commit. PostgreSQL vẫn là nơi lưu chuẩn của job, lease, retry, audit và kết quả. Ở production, worker nhận job qua Redis Streams; dispatcher chỉ publish UUID của job sau khi commit, và worker phải nhận (claim) dòng tương ứng trong PostgreSQL trước khi chạy.

Đừng thay `module.Jobs` bằng lệnh publish thẳng lên Redis/Kafka trong khi vẫn giữ các chỗ gọi `Enqueue(ctx, pgx.Tx, ... )` hiện có. PostgreSQL không thể commit nguyên tử một dòng nghiệp vụ cùng một message Redis/Kafka nếu không có giao dịch phân tán. Publish thẳng vì vậy có thể tạo ra job mồ côi, hoặc thay đổi nghiệp vụ đã commit mà job của nó bị mất.

Luồng của dispatcher và worker:

1. PostgreSQL là bên tạo job nguyên tử và là nơi lưu chuẩn của job, audit và trạng thái.
2. Dispatcher dùng dòng job đang chờ trong PostgreSQL làm outbox bền vững, và publish UUID của nó lên một Redis Stream có namespace sau khi commit.
3. Worker đọc stream rồi nhận và giữ lease đúng dòng job đó trong PostgreSQL. Entry trên Redis chỉ được ack và xoá sau khi database đã chấp nhận, hoặc từ chối an toàn, lượt nhận.
4. Job được publish lại sau một khoảng phục hồi (`jobs.redis_redispatch_after`, 1 phút). Dispatcher nhận quyền publish, publish, rồi xác nhận; lượt nhận không bao giờ được xác nhận (pod dừng giữa chừng) sẽ được pod khác lấy lại sau `jobs.redis_dispatch_claim_timeout` (5 giây). Mốc nhận và mốc publish lấy từ đồng hồ của từng pod, nên đồng hồ các pod phải lệch nhau không quá `jobs.redis_dispatch_claim_timeout` (dùng NTP); lệch nhiều hơn chỉ khiến một job bị publish hai lần. Entry trùng trên stream là an toàn, vì trạng thái trong PostgreSQL và claim token của worker chặn việc chạy trùng: job vẫn chỉ chạy một lần.
5. Khi Redis không dùng được, worker xử lý job đến hạn thẳng từ PostgreSQL. Khi Redis trở lại, dispatcher publish lại các job đang chờ; lease của worker hết hạn sẽ xoá mốc publish và đưa job trở lại stream.

Ranh giới này giữ nguyên code nghiệp vụ của module và giữ ngữ nghĩa giao dịch. Redis là lớp vận chuyển và đánh thức kiểu at-least-once, không phải nguồn sự thật thứ hai. Đừng bao giờ ghi job vào Redis trước rồi mới lưu xuống PostgreSQL: không có commit nguyên tử giữa hai hệ thống. Redis Streams phải bật persistence/replication phù hợp với môi trường triển khai; nếu Redis mất dữ liệu, đường phục hồi vẫn là publish lại từ PostgreSQL.
