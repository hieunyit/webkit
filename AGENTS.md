# Webkit cho coding agent

Nếu đã cài dependency cho [Context CLI và Developer MCP](docs/ai/DEVELOPER-MCP.md), dùng `node tools/webkit-plugin/bin/webkit-plugin.mjs context list` hoặc gọi `webkit_context`. Chỉ lấy chủ đề liên quan.

Đọc [luật cứng hay vấp](docs/ai/RULES.md#luật-cứng-hay-vấp) trước khi sửa. Bắt đầu từ [bảng tra theo nhiệm vụ](docs/ai/INDEX.md). Chọn một hàng và mở đúng tệp nguồn liên quan. Với thay đổi nhỏ, đọc test gần nhất trước khi mở thêm tài liệu. Các lệnh trong bộ hướng dẫn chạy từ gốc repo trừ khi ghi rõ thư mục khác.

## Chọn phạm vi

- Nghiệp vụ mới dùng [plugin](plugins/AGENTS.md). Backend và frontend của plugin cùng nằm trong `plugins/<id>/`. Tham khảo [Inventory](plugins/inventory/plugin.yaml) theo từng chức năng.
- Khi sửa nền tảng, đọc hướng dẫn [Go](go/AGENTS.md) hoặc [web](web/AGENTS.md) gần mã đang sửa. [Bản đồ kiến trúc](docs/ai/ARCHITECTURE.md) dùng khi thay đổi qua nhiều lớp.
- Kiểm tra `git status --short` trước và sau khi sinh mã. Giữ nguyên thay đổi ngoài phạm vi. Phân biệt kế hoạch trong docs với chức năng có trong checkout bằng [tra cứu trực tiếp](docs/ai/LOOKUP.md).

## Khi thay đổi hợp đồng

1. Sửa nguồn OpenAPI, manifest hoặc catalog trước, rồi dùng [lệnh đồng bộ tương ứng](docs/ai/TASKS.md). Kiểm tra diff của mã sinh, quyền, lockfile và migration.
2. Tách quyền kỹ thuật của plugin khỏi quyền và scope của người dùng. Kiểm cả trường hợp bị từ chối. Xem [quy tắc chung](docs/ai/RULES.md) cho thao tác ghi, PII và API.
3. Chạy test sát thay đổi rồi mở rộng theo phạm vi ảnh hưởng ([vòng lặp nhanh và bước chốt](docs/ai/TASKS.md#vòng-lặp-nhanh-và-bước-chốt)). Báo lệnh đã chạy, kết quả, bước bị bỏ qua và rủi ro chưa kiểm chứng. Khi chia việc, chuyển đường dẫn, symbol và lỗi cụ thể thay vì toàn bộ log.
