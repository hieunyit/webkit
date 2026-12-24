# @hieunyit/create-webkit-app

Sinh repo dự án mới dùng webkit (backend Go, web, module đầu tiên, CI).

> **Chưa publish**, và webkit chưa có git tag nào. Chạy từ checkout, kèm `--webkit-path` hoặc `--webkit-ref`.

```sh
node tools/create-webkit-app/index.mjs my-app --webkit-path . --dir ../my-app
node tools/create-webkit-app/index.mjs --help
```

| Cờ | Ý nghĩa |
|---|---|
| `--module <tên>` | module đầu tiên (mặc định `items`) |
| `--dir`, `--go-module`, `--base-url`, `--primary`, `--owner` | thư mục đích, Go module path, URL, màu thương hiệu, chủ sở hữu trong CODEOWNERS |
| `--webkit-path <dir>` | dùng checkout local (`replace` trong `go.mod`, dependency `file:`); `--absolute-paths` ghi đường dẫn tuyệt đối |
| `--webkit-ref <commit>` | dùng một commit chưa gắn tag |
| `--webkit-version <tag>` | tag webkit cần dùng (mặc định `v1.0.0`) |
| `--allow-unpublished` | vẫn sinh khi tag chưa tồn tại |

Yêu cầu Node >= 20. Test: `node --test tools/create-webkit-app/test.mjs`.
