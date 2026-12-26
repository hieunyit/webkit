# Webkit cho coding agent

Webkit là khung ứng dụng nội bộ: Go modular monolith và shell React. Nghiệp vụ mới nằm trong plugin `plugins/<id>/`.

## Làm theo thứ tự

1. **Đọc [luật cứng hay vấp](docs/ai/RULES.md#luật-cứng-hay-vấp).** Vài lỗi trong đó làm hỏng migration hoặc CI.
2. **Mở [bảng tra theo nhiệm vụ](docs/ai/INDEX.md)**, chọn một hàng, đọc đúng trang và tệp nguồn của nó. Nếu đã cài dependency cho [Context CLI và Developer MCP](docs/ai/DEVELOPER-MCP.md), dùng `node tools/webkit-plugin/bin/webkit-plugin.mjs context list` hoặc gọi `webkit_context`. Chỉ lấy chủ đề liên quan.
3. Đọc test gần nhất trước khi sửa. Đừng đoán chữ ký: [tra cứu trực tiếp](docs/ai/LOOKUP.md).
4. `git status --short` trước và sau khi sinh mã. Giữ nguyên thay đổi ngoài phạm vi.
5. Sửa, chạy kiểm tra sát thay đổi, rồi chạy bước chốt.

Lệnh chạy từ gốc repo trừ khi ghi rõ khác. CLI không có trên `PATH`; `webkit-plugin` nghĩa là `node tools/webkit-plugin/bin/webkit-plugin.mjs`.

## Chọn phạm vi

| Bạn đang làm | Đọc |
|---|---|
| Nghiệp vụ mới | [plugins/AGENTS.md](plugins/AGENTS.md). Tạo bằng `webkit-plugin new <id> --crud` |
| Sửa nền tảng Go | [go/AGENTS.md](go/AGENTS.md) |
| Sửa thư viện hoặc shell web | [web/AGENTS.md](web/AGENTS.md) |
| Thay đổi qua nhiều lớp | [Bản đồ kiến trúc](docs/ai/ARCHITECTURE.md) |

Tài liệu trong `docs/` có cả kế hoạch. Chỉ coi một chức năng là có khi thấy nó trong mã.

## Khi thay đổi hợp đồng

1. Sửa nguồn trước (OpenAPI, `plugin.yaml`, catalog), rồi chạy [lệnh đồng bộ tương ứng](docs/ai/TASKS.md). Đọc diff của mã sinh, quyền, lockfile và migration.
2. Tách ba thứ: capability của plugin, permission của người dùng, scope dữ liệu. Test cả trường hợp bị từ chối.
3. Chạy test sát thay đổi rồi mở rộng theo phạm vi ảnh hưởng ([vòng lặp nhanh và bước chốt](docs/ai/TASKS.md#vòng-lặp-nhanh-và-bước-chốt)).

## Báo cáo khi xong

Nêu lệnh đã chạy, kết quả, bước bị bỏ qua (kể cả test `SKIP` vì thiếu DB) và rủi ro chưa kiểm chứng. Khi giao việc cho agent khác, gửi đường dẫn, symbol và lỗi cụ thể thay vì toàn bộ log.
