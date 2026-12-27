# Làm việc trong `plugins/`

Một plugin là một thư mục: manifest, backend Go, OpenAPI, migration và frontend.

```
plugins/<id>/
  plugin.yaml            capability, cách ly, tier
  api/<id>.openapi.yaml  hợp đồng HTTP (nguồn)
  backend/               module Go và migrations/
  frontend/              index.ts, pages/, i18n/, api/ (sinh)
  manifest.go            sinh, không sửa tay
```

## Quy trình

1. Trên checkout mới: `(cd web && npm ci)`. CLI cần `yaml` và `openapi-typescript` trong `web/node_modules`.
2. Plugin mới: `node tools/webkit-plugin/bin/webkit-plugin.mjs new <id> --crud` ([ví dụ](../docs/ai/examples/simple-crud.md)). Không viết từ trang trắng, không chép cả [Inventory](inventory/README.md): nó mang nghiệp vụ và capability riêng. Chỉ tra từng chức năng.
3. Sửa hợp đồng (OpenAPI, `plugin.yaml`) cùng handler.
4. `make plugin-sync`, đọc diff của mã sinh và `plugins.capabilities.json`.
5. `webkit-plugin preflight <id> --fast` khi đang sửa; preflight đầy đủ trước khi bàn giao.

`_e2edep` và `_evil` là fixture kiểm thử.

## Luật (và vì sao)

| Luật | Vì sao |
|---|---|
| Khai đúng capability đang dùng trong `plugin.yaml` | Người vận hành duyệt đúng cái đó; dùng thiếu khai báo thì bị chặn |
| Migration trong schema của plugin, truy vấn qua `Deps.DB` | Plugin isolated chỉ có role của mình |
| Dữ liệu core lấy qua SDK hoặc view được cấp | Không JOIN bảng `core.*` trực tiếp |
| Quyền và scope gắn ở lúc đăng ký route | Guard chạy trước handler |
| Ghi dữ liệu và audit bằng [`module.Write`](../go/module/write.go) | Cùng transaction |
| Bản ghi có `version` thì sửa bằng `If-Match` | Không ghi đè việc của người khác |
| Chữ hiển thị có cả `vi` và `en` | CI kiểm |
| Không import plugin khác | Plugin phải bật/tắt độc lập |

Đọc thêm: [hướng dẫn plugin](../docs/vi/guides/plugins.md), [API module](../docs/vi/guides/module-authoring.md), [cách ly](../docs/vi/guides/plugin-isolation.md).

## Test

```bash
go test -count=1 ./plugins/<id>/backend/...   # cần WEBKIT_TEST_DB
npm --prefix web run typecheck
npm --prefix web test -- plugins/<id>
node tools/webkit-plugin/bin/webkit-plugin.mjs preflight <id>
make plugin-preflight
```

[testkit](../go/testkit/testkit.go) xoá và tạo lại schema của module, nên `WEBKIT_TEST_DB` phải là DB dành riêng cho test. Nếu plugin dùng sqlc, chạy `(cd plugins/<id>/backend && sqlc generate)` sau khi đổi schema hoặc query. `make plugin-check` là gate toàn repo.

Ví dụ đầu cuối: [CRUD](../docs/ai/examples/simple-crud.md) · [gán người dùng](../docs/ai/examples/user-assignment.md) · [phê duyệt](../docs/ai/examples/approval.md) · [báo cáo](../docs/ai/examples/reporting.md).
