# Kiểm chứng trải nghiệm viết plugin

Trang này chứng minh rằng người mới viết plugin có thể dùng SDK v2 từ đầu đến cuối bằng CLI và bộ test công khai mà không chạm vào core. Bằng chứng là một fixture chứ không phải plugin nghiệp vụ: `plugins/_dxfix`. Dấu `_` ở đầu tên giữ nó ngoài `webkit-plugin sync`, `cmd/server/plugins_gen.go`, `plugins.capabilities.json`, `plugins.lock` và bản build web, nên nó không bao giờ được phát hành hay bật, và cũng không làm đổi hash duyệt của `inventory` hay plugin nào khác. Liên quan: [plugins.md](plugins.md), [plugin-profiles.md](plugin-profiles.md), [plugin-security-rules.md](plugin-security-rules.md), [public-api.md](public-api.md).

## Fixture được tạo thế nào

```
webkit-plugin new dxfix --name "DX fixture" --crud --profile internal@2
webkit-plugin add capability reporting.iam --plugin dxfix        # datasets_read: core.users_by_status
webkit-plugin add capability integrations:dx_echo --plugin dxfix # trước đây bị từ chối, xem vướng mắc 2
# backend/sdk.go + backend/sdk_test.go viết tay (theo danh sách SDK bên dưới)
webkit-plugin sync && webkit-plugin doctor dxfix && webkit-plugin preflight dxfix
```

Sau đó thư mục được đổi tên thành `plugins/_dxfix` (sửa import path tương ứng) và các file sinh ra của repo được trả về như cũ: fixture là bản sao của những gì tác giả sẽ có trong `plugins/dxfix`. `tools/webkit-plugin/test/dx-verification.test.mjs` chép nó trở lại `plugins/dxfix` của một repo tạm rồi chạy `sync`, `explain`, `doctor` và `check` (analyzer, SQL, ESLint). Trước khi chuyển, `preflight` (doctor, kiểu API, analyzer, vet/test/build, gosec, govulncheck, ESLint, audit, license, diff capability) đã đạt trên nó như một plugin bình thường.

## Phạm vi kiểm chứng

| Phần của v2 | Ở đâu | Test chứng minh điều gì |
|---|---|---|
| Profile `internal@2` + bundle | `plugin.yaml` (`use: [iam.directory, reporting.iam]`) | `TestManifestCapabilitiesDriveTheKit`: tập có hiệu lực gồm `users_directory`, `users_public`, `datasets_read:core.users_by_status`, không có group, không có notify |
| Directory: tìm kiếm, phân trang, `Next` kiểu limit+1 | `FindPeople` | tìm kiếm bỏ dấu ("an" ra "Ân"), 3 dòng với cỡ trang 2 = 2 trang, trang vừa đủ đầy không có trang rỗng theo sau, query rỗng là `ErrInvalidArgument` |
| `Capabilities.Has/Require` | `FindPeople`, `NotifyAllowed` | thu hồi `users_directory` trả `*PermissionError` (`errors.Is ErrPermissionDenied`) nêu tên capability; `Has("notify")` theo đúng `Grant` |
| Dataset theo actor | `UsersByStatus` | provider trả lời admin và từ chối người dùng khác (`PermissionError`); không có `datasets_read` thì dataset là `ErrNotFound`, không bao giờ lộ rằng nó tồn tại |
| Client tích hợp | `FetchEcho` | server `httptest` cục bộ; id chưa khai báo là `ErrIntegrationNotDeclared`, đã khai báo nhưng policy chưa duyệt là `ErrIntegrationUnavailable`, duyệt rồi thì chạy, rút duyệt lại hỏng |
| Quota và TTL của workspace | `ExportCSV` | CSV ghi vào `Deps.Workspace`, `..` là `ErrWorkspacePath`, vượt quota là `ErrWorkspaceQuota` và không để lại file, TTL được dọn bằng đồng hồ tiêm vào (không sleep) |
| CRUD, audit, RBAC, migration | sinh bởi `new --crud` | các test được sinh ra (`crud_test.go` trên `WEBKIT_TEST_DB`, chốt chặn migration, manifest) đạt mà không cần sửa |
| Cổng kiểm tra | `dx-verification.test.mjs` | `sync`, `explain` (hash `sha256v2:bad0a3b8...`), `doctor`, `check` đều sạch |

Điều bộ test không chứng minh được (và tài liệu không được khẳng định): policy tích hợp thật (host, port, CIDR, redirect, credential, duyệt) là hành vi của core, do các test trong `go/internal/plugins` kiểm; Kit chỉ mô phỏng kết quả của nó. Các grant ở tầng database của profile cũng vậy.

Cách chạy: `go test ./plugins/_dxfix/backend/` (thêm `WEBKIT_TEST_DB=<database riêng>` cho các test CRUD; testkit xoá và tạo lại schema của plugin) và `node --test tools/webkit-plugin/test/dx-verification.test.mjs`.

## Vướng mắc tìm thấy

| # | Ở đâu | Người mới gặp gì | Kết luận |
|---|---|---|---|
| 1 | `new` rồi `doctor` | `new` cảnh báo `web/package-lock.json` chưa có workspace, và `doctor` ngay sau đó hỏng với `WEBKIT-GEN-001`: cần thêm bước `cd web && npm install` mà không ai nhắc | Đã sửa: dòng `next:` do `new` in ra nay nêu bước này |
| 2 | `add capability integrations:<id>` | `WEBKIT-CAP-001: not a bundle, core_read view or <field>:<value>`: `integrations` thiếu trong danh sách field, nên chỉ còn cách sửa tay | Đã sửa (`add-capability.mjs`, test trong `dx-commands.test.mjs`) |
| 3 | unit test cho `Deps.Integrations` | `moduletest` không có bản giả; tác giả phải tự viết `http.RoundTripper` trả `ErrIntegrationUnavailable` | Đã sửa: `moduletest.Integrations` (`Declare`, `Approve`, `Unapprove`), nằm trong `Kit` |
| 4 | unit test đọc `Deps.Config` | Kit có config rỗng; test phải tự cài đặt `ConfigSection` | Đã sửa: `moduletest.Config` (`Kit.Config.Set`) |
| 5 | file tạm | chú thích trong `backend/plugin.go` được sinh ra ghi "no file writes outside the temp dir" mà không nhắc `Deps.Workspace`, nên `os.MkdirTemp` là đường dễ nhất | Đã sửa: chú thích trong template, cộng gợi ý analyzer `workspace/prefer-deps-workspace` |
| 6 | sửa Go sau `sync` | `doctor` hỏng `WEBKIT-LOCK-001` (plugins.lock cũ) sau mọi lần sửa mã nguồn. Gợi ý ghi `webkit-plugin sync`; `webkit-plugin dev` chạy sync + doctor ở mỗi thay đổi | Giữ nguyên theo thiết kế; dùng `dev` khi đang viết |
| 7 | capability của Kit | `moduletest.New` duyệt cả bốn view directory bất kể `plugin.yaml` ghi gì; `CapabilitiesFromManifest` tạo được tập theo manifest nhưng không cắm vào Kit được | Còn mở: fixture tự kiểm tra tập theo manifest trong test riêng |
| 8 | dataset theo actor trong test | `Datasets.Deny(permission)` là toàn cục, không theo từng actor; "ai được xem gì" là việc của provider (như trong core), nên test phải đặt phép kiểm trong hàm provider | Giữ nguyên theo thiết kế, minh hoạ ở `TestUsersByStatusIsActorScoped` |
| 9 | đặt fixture ẩn ở đâu | `new` từ chối id bắt đầu bằng `_`, nên plugin chỉ để test được sinh là `dxfix`, chuyển sang `_dxfix` và viết lại import path (rồi viết ngược lại trong test Node) | Còn mở: tuỳ chọn `new --test-fixture` sẽ bỏ được bước này |
| 10 | lint fixture | `./...` bỏ qua thư mục `_`: `go vet ./plugins/_dxfix/...` không khớp gì và `make lint` không tới được. Hãy gọi đích danh package: `go vet ./plugins/_dxfix/backend/` và `golangci-lint run ./plugins/_dxfix/backend/` | Còn mở, ghi lại ở đây |
| 11 | thời gian `preflight` | khoảng 2 phút (analyzer 39 giây, build-test 58 giây, công cụ Go 17 giây, phần lớn là Docker); test database bị bỏ qua nếu không đặt `WEBKIT_TEST_DB` (có thông báo) | Để tham khảo |
| 12 | thời gian `preflight --fast` | 8,37 giây trên checkout đã nóng, sau khi sinh plugin CRUD với `--crud --fields tools/webkit-plugin/test/fixtures/crud-fields.json` và cập nhật lockfile web. Sinh code, cập nhật lockfile và preflight nhanh cộng lại mất 18,01 giây | Doctor, kiểu API sinh ra, ESLint và diff capability đều đạt. Bộ sinh API hiện có kiểm mọi spec của plugin khi plugin đích có frontend OpenAPI. |
| 13 | `check:i18n` của `web` trên plugin `new --crud` | `fields.ts` nhận `t` qua tham số (không có `useTranslation`), nên bộ kiểm đọc các key `validation.*` của nó như key của core và làm hỏng job Lint với mọi plugin CRUD được sinh ra | Đã sửa: trong thư mục plugin, các key này có thể đến từ bundle của chính plugin (`web/scripts/check-i18n.mjs`); key thiếu ở cả hai nơi vẫn báo lỗi |

## Ghi chú SDK cho tác giả (rút ra khi viết fixture)

- Gọi `Capabilities.Require(module.CapUsersDirectory)` một lần trước khi đồng bộ dài: Directory đằng nào cũng trả đúng `*PermissionError` ở lần gọi đầu, nhưng kiểm tra sớm cho một lỗi rõ ràng thay vì một lượt chạy dở dang.
- Phân trang bằng `Page.HasMore()` / `Page.Next`; đừng bao giờ giả định trang luôn đầy. `Next` chỉ có giá trị khi còn dòng phía sau.
- Dataset bị ẩn vì chưa được duyệt `datasets_read` là `ErrNotFound`; dataset mà người dùng hiện tại không được đọc là `*PermissionError`. Ở production cả hai do core quyết định; Kit phân biệt giống như vậy.
- Dùng `Deps.Workspace` cho file tạm, đừng dùng `os.MkdirTemp` (có quota, TTL, dọn dẹp sau khi crash). Nếu thư viện bắt buộc một đường dẫn tạm thật, ghi lý do bằng `//webkit:allow workspace/prefer-deps-workspace <lý do>`.
