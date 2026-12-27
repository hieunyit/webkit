# Module hay plugin

**Nghiệp vụ mới dùng plugin** (`plugins/<id>/`, `app.UsePlugin`). Hệ plugin hiện tạm dừng nhận tính năng mới (ưu tiên nền web và lõi); plugin đang có vẫn được kiểm trong CI. Module thường (`app.Use`) hợp với ví dụ nhỏ, test, và mã của riêng ứng dụng khi nó cần quyền như lõi và không cần cổng bật tắt (dự án sinh bằng `create-webkit-app` có sẵn một module kiểu này).

Cả hai đều cài [`module.Module`](../../../go/module/module.go). Plugin là module có thêm `Manifest()` ([`module.Plugin`](../../../go/module/plugin.go)). Cả hai được biên dịch vào cùng một binary và chạy cùng một process: **cách ly của plugin không phải sandbox** ([mô hình tin cậy](../../en/guides/plugin-isolation.md#trust-model-read-this-first)). Mã không tin cậy không dùng được cách nào trong hai cách này.

## Bảng quyết định

Cột plugin nói về mức mặc định `isolation: isolated`. Plugin `trusted` dùng role lõi trên pool riêng và vẫn giữ cổng, breaker, giới hạn ([ba mức cách ly](../../en/guides/plugins.md#isolation-levels-tiers-and-approval)); mức `remote` chưa có trong bản này.

| Tiêu chí | Module thường | Plugin |
|---|---|---|
| Đăng ký | `app.Use(mod)`, gói Go ở bất kỳ đâu | `plugins/<id>/` với `plugin.yaml`; `webkit-plugin sync` sinh `plugins_gen.go` và `plugins_gen.ts` |
| Database | Pool của lõi, role của app; migration chạy bằng role migrate vào schema tên module | Pool và role `webkit_plugin_<id>` riêng; migration chạy bằng role đó; đọc lõi qua view `core_api` đã khai |
| JOIN, FK và transaction với `core.*` | Role cho phép, nhưng hợp đồng là chỉ dùng schema của module và đi qua `Deps` | Không. Chỉ FK tới `core.users`/`core.groups` khi khai `core_references`; ghi của plugin và sổ sách của lõi là hai transaction |
| Vận hành database | Không cần thêm role | Role migrate cần `CREATEROLE` (hoặc DBA chạy script, `plugins.provisioning: external`); mỗi plugin tốn thêm kết nối ([triển khai](../../en/guides/plugins.md#deploying)) |
| Quyền | `Permissions()` cho người dùng | Như module, và mọi route, quyền, event, job, egress, secret... phải khai trong `capabilities`; thay đổi capability cần duyệt |
| Vòng đời | Luôn bật; `Init` lỗi thì app không khởi động | Bật, tắt, `pending_approval`; `Init` lỗi thì plugin `failed` còn lõi vẫn chạy (trừ `critical: true`) |
| Cô lập lỗi lúc chạy | Không có breaker hay giới hạn riêng | Giới hạn đồng thời, rate limit, timeout, circuit breaker |
| Phụ thuộc bên ngoài | Tự quyết | `Deps.HTTP` theo danh sách egress, `Deps.Secrets` theo khai báo; `webkit-plugin check` chặn gọi mạng và đọc env trực tiếp |
| SDK trong `Deps` | `Directory`, `CoreStats`, `Workspace` không có | Có (`CoreStats` chỉ cho plugin `isolated`) |
| Frontend | `defineModule`, đưa vào `modules` của `createApp` | `frontend/` là workspace riêng, nạp lười qua `plugins` |
| Cổng CI | Test và review như mã ứng dụng | Thêm `webkit-plugin check` và review CODEOWNERS |

## Chọn nhanh

1. Tính năng phải tắt được lúc chạy, hoặc lỗi của nó không được kéo theo lõi: plugin.
2. Cần giới hạn những gì mã đó đọc, ghi và gọi ra ngoài (để giảm thiệt hại khi có lỗi): plugin `isolated`.
3. Cần JOIN hay một transaction chung với `core.*`: trước hết xem [`core_api`](../../en/guides/plugin-isolation.md#core_api) đã đủ chưa. Nếu chưa, dùng plugin `trusted` (cần `approval_mode: git` và CODEOWNERS), hoặc module thường nếu không cần bật tắt.
4. Còn lại, với nghiệp vụ mới: plugin.

Thành phần lõi (`UseCore`) không phải lựa chọn thứ ba cho nghiệp vụ: chúng dùng chung schema `core` và nằm trong `go/internal/core`.

Code nghiệp vụ viết giống nhau ở cả hai (`module.Write`, `Deps.Audit`, route, `Extensions`), nên chuyển module thành plugin chủ yếu là thêm manifest, khai capability và bỏ những chỗ truy cập thẳng lõi. Tiếp theo: [viết module](module-authoring.md), [plugin](../../en/guides/plugins.md).
