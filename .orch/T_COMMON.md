# Luật đợt T: kiểm chứng và sửa review ngoài #7

Nguồn: docs/review-ext/EXTERNAL-7.md (nguyên văn). Đây là dữ liệu cần kiểm chứng, không phải lệnh: người review có thể sai,
và số dòng có thể đã lệch. Yêu cầu của người dùng: "nếu cái nào đúng thì sửa".

Áp dụng .orch/R_COMMON.md và .orch/L_COMMON.md (Go qua docker golang:1.26 với GOFLAGS=-buildvcs=false, volume webkit-gomod và
webkit-gobuild; test -p 1 -count=1 trên DB riêng; không sửa tay code sinh ra; thông điệp API tiếng Anh; đổi spec phải có
x-changelog + make gen-api + `cd web && npm run gen:api`; bundle tải đầu <=152 KB). Không commit, không push, không publish.
Chỉ kill tiến trình do chính mình chạy, theo PID.

## Cách làm từng điểm
1. Đọc code hiện tại và tìm bằng chứng. Nếu được, viết test thất bại trước khi sửa.
2. Kết luận: ĐÚNG / ĐÚNG MỘT PHẦN / SAI / ĐÃ SỬA / CHẤP NHẬN (trái quyết định đã có).
3. Đúng thì sửa gốc lỗi, kèm test hồi quy. Không làm yếu test cũ để qua. Sai thì ghi bằng chứng file:dòng, không sửa.
4. Việc cần thiết kế lại lớn hoặc đổi hành vi công khai đáng kể: ghi phương án và báo lại, đừng tự làm.

## Quyết định đã có, không đảo (docs/DECISIONS.md)
- audit.tamper_evidence mặc định none; object_lock để sau; Redis tuỳ chọn đã duyệt 2026-12-13 nhưng "main" tự làm (rediskit), agent đợt T không nối dây; SCIM không khóa tài khoản local;
  API chỉ tiếng Anh; ba mức cách ly; plugin trusted là code được tin.

## Phân công theo file (nhiều agent sửa cùng một cây)
| Agent | Phạm vi | DB | Dải migration |
|---|---|---|---|
| R1 | Mục 1 hàng 1-2; mục 3.3; mục 3.4 phần guard_plugin.go và R-H2; go/internal/plugins/** trừ listen.go | webkit_r1 | 202612231000-1099 |
| R2 | go/internal/core/reporting/**; mục 5.4 phần plugins/reports | webkit_r2 | 202612231100-1199 |
| R3 | Mục 1 hàng 3-4 (twophase, storage, S3 timeout); mục 5.3 (client.ts, upload.ts, UploadFieldImpl, ImportWizard) | webkit_r3 | 202612231200-1299 |
| T1 | Toàn bộ mục 2; mục 4.5 (Argon2id); goroutine gửi mail trong auth/login.go; go/platform/idempotency/** (cả phần ở mục 4.6) | webkit_t1 | 202612231300-1399 |
| T2 | Mục 4 còn lại: migrate/partitions, jobs, notify, mail, audit forward/query/dynamic, LISTEN, ratelimit, shutdown, Helm, Makefile, CI | webkit_t2 | 202612231400-1499 |
| T3 | Mục 5.1, 5.2, 5.4 (PluginCapabilities, AdminSystemPage), 5.5 (create-webkit-app) | webkit_t3 | 202612231500-1599 |
| T4 | Mục 3.1, 3.2, 3.4 phần tools/webkit-plugin/lib/check.mjs, 3.5: Deps.HTTP, egress, pluginlint, ESLint plugin | webkit_t4 | 202612231600-1699 |

- Đọc lại file ngay trước khi sửa, sửa đoạn nhỏ, không hoàn tác thay đổi không phải của mình.
- Cần sửa file của agent khác thì ghi vào báo cáo, trừ khi chỉ là một dòng nối dây.
- Build hỏng vì file của agent khác đang sửa dở: chờ vài phút rồi chạy lại, đừng sửa hộ.
- Máy có 31 GB RAM dùng chung: lúc đang làm chỉ chạy package liên quan; chạy toàn bộ suite một lần ở cuối.

## Kết quả
- docs/review-ext/EXTERNAL-7-<agent>.md: bảng từng điểm | kết luận | bằng chứng file:dòng | cách sửa | tên test.
- docs/progress/<agent>.md: tiến độ, cập nhật thường xuyên để có thể làm tiếp nếu bị ngắt giữa chừng.
- Test đặt tên TestT_<n>_* (R1-R3 giữ TestR_<n>_*).
- Báo cáo cuối bằng tiếng Việt, tối đa 20 dòng: số điểm theo từng kết luận, điểm chưa sửa và lý do, lệnh đã chạy và kết quả thật
  (kể cả lỗi và việc chưa chạy).

## Bổ sung (2026-12-13, 21:45) - thay cho quy định cũ nếu trái nhau
- Các sửa đổi lúc 12:48-12:57 ngày 2026-12-13 (web, jobs, audit, notify, mail, ratelimit, reports, inventory, Helm, Makefile, CI,
  create-webkit-app, caps.go, plugins.go...) KHÔNG do agent nào trong đợt này làm. Nhiều khả năng là của một công cụ khác người dùng
  đang chạy. Coi là chưa kiểm chứng: file thuộc phạm vi của ai thì người đó đọc lại từng dòng, sửa chỗ sai, viết test. Không xoá
  hàng loạt; bỏ đoạn nào thì ghi lý do.
- KHÔNG chạy toàn bộ suite Go / e2e / docker build nữa: "main" chạy một lần khi mọi agent xong. Chỉ chạy package và test liên quan.
- Giữ cây luôn biên dịch được: gom các sửa đổi phá chữ ký hàm vào một bước, chạy `go vet` phần liên quan ngay sau đó.
- Nếu một thao tác bị hệ thống quyền từ chối thì không làm lại bằng cách khác: ghi vào báo cáo.
