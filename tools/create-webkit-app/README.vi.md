# @hieunyit/create-webkit-app

[English](https://github.com/hieunyit/webkit/blob/master/tools/create-webkit-app/README.md) · **Tiếng Việt**

Sinh repo dự án mới dùng webkit (backend Go, web, module đầu tiên, CI).

> **Chưa publish** (npm đang tạm dừng, kể cả sau khi có git tag). Chạy từ checkout, kèm `--webkit-path`. Không có cờ này
> công cụ từ chối (mã thoát 2) vì `web/package.json` cần gói npm chưa có, trừ khi thêm `--allow-unpublished` (khi đó bạn
> tự cung cấp bản phát hành).

```sh
node tools/create-webkit-app/index.mjs my-app --webkit-path . --dir ../my-app
node tools/create-webkit-app/index.mjs --help
```

| Cờ | Ý nghĩa |
|---|---|
| `--module <tên>` | module đầu tiên (mặc định `items`) |
| `--dir`, `--go-module`, `--base-url`, `--primary`, `--owner` | thư mục đích, Go module path, URL, màu thương hiệu, chủ sở hữu trong CODEOWNERS |
| `--webkit-path <dir>` | dùng checkout local (`replace` trong `go.mod`, dependency `file:`); `--absolute-paths` ghi đường dẫn tuyệt đối |
| `--webkit-ref <commit>` | dùng một commit chưa gắn tag (chỉ ghim `go.mod`; phần web vẫn cần gói npm, nên hiện phải kèm `--allow-unpublished`) |
| `--webkit-version <tag>` | tag webkit cần dùng (mặc định `v1.0.0`) |
| `--allow-unpublished` | vẫn sinh khi tag hoặc gói npm chưa tồn tại |

Yêu cầu Node >= 20. Test: `node --test tools/create-webkit-app/test.mjs`.
