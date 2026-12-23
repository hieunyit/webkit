# Chính sách bảo mật

## Báo lỗ hổng

**Không** mô tả lỗ hổng trong issue, pull request hay discussion công khai.

Dùng tính năng báo cáo riêng tư của GitHub trên repo này: tab **Security** → **Report a vulnerability**, hoặc
[mở trực tiếp](https://github.com/hieunyit/webkit/security/advisories/new). Chỉ bạn và người bảo trì đọc được báo cáo.

Nếu bạn không thấy nút **Report a vulnerability** (tính năng chưa được bật), mở một issue chỉ để xin kênh liên hệ riêng.
Không ghi chi tiết kỹ thuật, bước tái hiện hay đoạn mã khai thác vào issue đó.

Nên có trong báo cáo:

- commit hoặc nhánh bạn đã kiểm, và thành phần bị ảnh hưởng;
- bước tái hiện tối thiểu, kèm cấu hình liên quan;
- tác động bạn quan sát được (đọc dữ liệu nào, vượt quyền nào);
- cách khắc phục đề xuất, nếu có.

Đừng gửi bí mật thật, dữ liệu cá nhân thật hay bản dump database. Chỉ kiểm thử trên bản cài của chính bạn.

## Phiên bản được hỗ trợ

webkit **chưa phát hành bản nào** (chưa có git tag). Bản sửa bảo mật chỉ vào nhánh `master`; không có nhánh bảo trì
và không có bản vá cho commit cũ. Muốn nhận bản sửa, bạn cập nhật lên `master` mới nhất.

## Thời gian phản hồi

Chưa có cam kết thời gian phản hồi hay thời hạn sửa. Chủ dự án sẽ quyết định trước bản phát hành đầu tiên.

## Phạm vi

Trong phạm vi: mã trong `go/`, `cmd/`, `web/packages/`, `deploy/`, `tools/`, `plugins/inventory` và mã do
`create-webkit-app` sinh ra.

Ngoài phạm vi:

- fixture cố ý không an toàn phục vụ test (`plugins/_evil`, `plugins/_e2edep`), không nằm trong bản build;
- thông tin đăng nhập mẫu trong `docker-compose.yml`, chỉ dùng cho môi trường dev;
- hành vi của một plugin chạy cùng process mà vượt qua phân tích tĩnh: plugin là mã được tin cậy, **không phải
  sandbox** (xem [mô hình tin cậy](docs/guides/plugin-isolation.md#trust-model-read-this-first-p7)). Lỗ hổng trong các
  lớp phòng thủ (role database, `core_api`, egress, `webkit-plugin check`) vẫn nằm trong phạm vi.

## Báo lỗ hổng của một ứng dụng đã triển khai

Server webkit phục vụ `/.well-known/security.txt` để báo lỗ hổng cho **đơn vị vận hành ứng dụng đó**. Người vận hành đặt
địa chỉ liên hệ bằng `app.security_contact`; nếu bỏ trống, server dùng `mailto:security@<host của app.base_url>`, nên
hãy đặt giá trị này hoặc bảo đảm hộp thư đó tồn tại. Lỗ hổng trong chính framework thì báo theo mục đầu trang.

## Tài liệu liên quan

- [docs/SECURITY-REVIEW.md](docs/SECURITY-REVIEW.md): kết quả review và trạng thái từng phát hiện
- [docs/runbook.md](docs/runbook.md#5-sự-cố-bảo-mật-sec-30): xử lý sự cố khi vận hành
