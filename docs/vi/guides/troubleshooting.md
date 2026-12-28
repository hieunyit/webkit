# Xử lý sự cố khi phát triển

Tra theo thông báo bạn thấy. Trang này dành cho máy dev và CI. Sự cố trên môi trường chạy thật xem [runbook](../runbook.md#6-sự-cố-thường-gặp).

- [Server không khởi động](#server-không-khởi-động)
- [Lỗi HTTP của API](#lỗi-http-của-api)
- [Plugin](#plugin)
- [Mã sinh bị lệch](#mã-sinh-bị-lệch)
- [Migration](#migration)
- [Test](#test)
- [Giao diện](#giao-diện)
- [CI và kiểm tài liệu](#ci-và-kiểm-tài-liệu)

## Server không khởi động

| Thấy gì | Nguyên nhân | Sửa |
|---|---|---|
| `invalid config: ...` | Thiếu hoặc sai key. `config.strict` (mặc định `true`) biến cảnh báo thành lỗi: biến `WEBKIT_*` gõ sai, khoá page token ngắn hơn 32 byte... | Sửa đúng key được nêu. Xem [tham chiếu cấu hình](../reference/config.md). `WEBKIT_CONFIG_STRICT=false` chỉ để chuyển tiếp; khoá page token yếu vẫn bị từ chối khi `app.deploy_env=production` |
| Lỗi kết nối Postgres hoặc Redis | Hạ tầng chưa chạy, sai URL | `docker compose up -d db redis mailpit`; kiểm `WEBKIT_DB_URL`, `WEBKIT_REDIS_URL` |
| Cổng đã được dùng | Tiến trình khác giữ `:8080` hoặc `:9090` | Đặt `WEBKIT_HTTP_ADDR`, `WEBKIT_SERVER_OPS_ADDR` |
| Migrate dừng và in lệnh `GRANT webkit_plugin_<id> TO ...` | Role migrate không quản lý được role plugin đã có | Chạy lệnh đó bằng superuser một lần ([runbook](../runbook.md#21b-plugin-login-role-riêng-cho-từng-plugin)) |

## Lỗi HTTP của API

Mọi lỗi là `problem+json` với `code` ổn định và `request_id`. Tìm `request_id` trong log server.

| Status, `code` | Nguyên nhân hay gặp | Sửa |
|---|---|---|
| 400 `invalid_request` (kèm cả cookie và Bearer) | Gửi hai cách xác thực cùng lúc | Chỉ dùng một |
| 401 `unauthenticated`, `session_expired`, `mfa_required` | Chưa đăng nhập, phiên hết hạn, chưa qua MFA | Đăng nhập lại; script dùng [token](public-api.md) |
| 403 `csrf_failed` | Request ghi bằng cookie mà thiếu `Csrf-Token`, thiếu `Origin`, hoặc `Origin` khác `app.base_url`. Hay gặp khi đổi cổng giao diện | Đặt `WEBKIT_APP_BASE_URL` đúng địa chỉ trình duyệt mở. Trong web dùng [client của webkit-core](../reference/web/core-api.md) |
| 403 `permission_denied` | Người gọi thiếu quyền. `required_permission` (hoặc `required_role`) nói thiếu gì | Gán vai trò đúng phạm vi. Đừng nới quyền route để qua lỗi |
| 403 `reauthentication_required` | Thao tác nhạy cảm cần xác thực lại (chỉ khi `policies.step_up: true`) | Nhập mã MFA rồi gửi lại; client web tự làm qua hook `onReauthRequired`. Mã mở một khoảng 15 phút. Đặt `policies.step_up: false` (mặc định) để không hỏi nữa |
| 403 `privacy_notice_required` | Chưa chấp nhận thông báo quyền riêng tư | Chấp nhận trên giao diện |
| 404 `plugin_disabled` | Plugin chưa bật, chờ duyệt, hỏng hoặc bị ngắt. Trường `state` nói rõ | Xem [Plugin](#plugin) |
| 409 `idempotency_key_in_progress` | Request cùng khoá đang chạy | Chờ rồi gửi lại cùng khoá |
| 422 `idempotency_key_reused` | Cùng khoá nhưng body khác, hoặc phản hồi cũ không phát lại được (đọc `detail`) | Sinh khoá mới cho thao tác mới |
| 409 `invalid_state_transition`, `in_use`, `already_exists` | Trạng thái hiện tại không cho phép | Đọc lại đối tượng; `conflicting_id`, `violating_count` cho thêm thông tin |
| 412 `etag_mismatch` | `If-Match` cũ: người khác vừa sửa | `GET` lại, hợp nhất, gửi ETag mới ([`useConflict412`](../reference/web/ui-forms.md#xung-đột-phiên-bản-412)) |
| 428 `if_match_required` | Thiếu `If-Match`. Với batch: thiếu `version` trong `items` | Gửi `If-Match: "v<version>"` |
| 422 `validation_failed` | Dữ liệu sai; `errors[]` có `pointer` và `code` | Sửa theo từng trường |
| 422 `batch_failed`, `batch_too_large` | Lô bị hoàn lại; lô quá 200 mục | Xem `errors[]` theo `id`; chia lô |
| 429 `rate_limited` | Vượt giới hạn | Chờ theo `Retry-After` |
| 503 `unavailable`, `plugin_unavailable` | Chế độ bảo trì, hoặc plugin chạm trần đồng thời | Chờ theo `Retry-After`; kiểm cờ bảo trì |

Danh sách mã: [errors.go](../../../go/internal/platform/errors/errors.go).

## Plugin

CLI in mã `WEBKIT-<NHÓM>-<SỐ>` kèm `hint` và `docs`. Chạy trước:

```sh
node tools/webkit-plugin/bin/webkit-plugin.mjs doctor <id>
node tools/webkit-plugin/bin/webkit-plugin.mjs explain <id>
```

| Mã hoặc triệu chứng | Sửa |
|---|---|
| `WEBKIT-ENV-001` (Node quá cũ), `WEBKIT-ENV-002` (chưa cài dependency web) | Đúng phiên bản Node; `(cd web && npm ci)` |
| `WEBKIT-ENV-003` (không có Go) | Cài Go hoặc Docker |
| `WEBKIT-ENV-005` (`go.mod` thiếu dependency của plugin) | `make tidy` |
| `WEBKIT-GEN-001`, `WEBKIT-LOCK-001` | `make plugin-sync`; nếu nêu `package-lock.json` thì `(cd web && npm install)`; commit kết quả |
| `WEBKIT-MANIFEST-001` | Sửa `plugin.yaml` theo dòng được nêu |
| `WEBKIT-SQL-001` | SQL của plugin chạm thứ không được phép. Đọc qua view `core_api` đã khai; xem [cách ly](plugin-isolation.md) |
| `WEBKIT-PERM-001`, `WEBKIT-PERM-002` | Khai capability còn thiếu trong `plugin.yaml` |
| `WEBKIT-APPROVAL-001` | Capability khác bản đã duyệt. Cần người có quyền review duyệt diff của `plugins.capabilities.json` |
| Trạng thái `pending_approval` | Super admin duyệt ở **Hệ thống › Plugins** |
| Trạng thái `failed` | `state_reason` ở `GET /api/v1/plugins/{id}` ([runbook](../runbook.md#plugin-bị-ngắt-hoặc-lỗi)) |
| Route 404, menu không hiện | Plugin chưa bật (`default_enabled: false`), hoặc bạn thiếu quyền của menu |

## Mã sinh bị lệch

Không sửa tay mã sinh. Sửa nguồn rồi sinh lại.

| Lệnh kiểm đỏ | Sinh lại |
|---|---|
| `make check-gen-api` (`go/api/coreapi/models.gen.go`) | `make gen-api` |
| `npm --prefix web run check:api` (`schema.d.ts`, `schema.zod.ts`) | `npm --prefix web run gen:api` |
| `npm --prefix web run check:api-surface` | `cd web && npm run build:libs && npm run update:api-surface` |
| `docs/vi/reference/config.md is stale` | `make gen-config-docs` |
| `... is stale against contracts/core-api/catalog.yaml` | `make core-api-gen`. Công cụ từ chối ghi thay đổi phá vỡ `core_api` |
| File plugin lệch | `make plugin-sync` |

Đọc `git diff` sau khi sinh. Chỉ commit phần thuộc thay đổi của bạn.

## Migration

- Migration đã phát hành không được sửa. Tạo file mới với timestamp lớn hơn.
- Migration lõi phải chỉ mở rộng schema trong một bản MINOR. Test của `go/internal/migrations` từ chối `DROP`, `RENAME`, đổi kiểu cột và các thay đổi tương tự ([expand.go](../../../go/internal/migrations/expand.go), [runbook](../runbook.md#20b-nâng-cấp-rollback-và-nhiều-replica)).
- `CREATE INDEX CONCURRENTLY` cần `-- +goose NO TRANSACTION`; để riêng file.
- Migration của plugin chạy trong schema riêng và không được tham chiếu `core.*`. Xem [hướng dẫn plugin](plugins.md).

## Test

| Thấy gì | Sửa |
|---|---|
| Test cần DB bị `SKIP` (thấy với `go test -v`) | Đặt `WEBKIT_TEST_DB`. `WEBKIT_TEST_REQUIRE_DB=1` biến skip thành lỗi |
| `refusing to DROP SCHEMA on database ...` | Trỏ tới database có chữ `test` trong tên, ví dụ `webkit_test`. Chỉ đặt `WEBKIT_TEST_ALLOW_DROP=1` cho database bỏ đi được |
| Test web mọi trang đều 403 | Truyền `permissions` cho [`renderModule`](../reference/web/webkit-testkit.md) |

Đừng thêm `sleep` hay retry để test xanh. Tìm nguyên nhân.

## Giao diện

| Thấy gì | Nguyên nhân và cách sửa |
|---|---|
| Đăng nhập xong vẫn bị đá ra, request ghi 403 | Địa chỉ mở khác `app.base_url`, hoặc SPA và API khác origin. Cookie phiên là `Secure`; chạy theo [getting-started](../getting-started.md#5-đăng-nhập) |
| Vite dev server không gọi được API của app demo | Cấu hình Vite của demo không proxy `/api`. Dùng `node e2e/real/serve.mjs` |
| `Cross-origin URL refused` | Truyền đường dẫn tương đối cho client |
| Component thiếu style | Tailwind không quét mã của gói hoặc plugin ([cấu hình CSS](../reference/web/ui-feedback.md#css-và-token)); với plugin trong repo, chạy `make plugin-sync` |
| Hiện khoá dịch thô (`nav.resources`) | Thiếu khoá trong `i18n` của module, hoặc sai namespace (là `id` của module) |
| `Mount target "#root" not found` | Phần tử chưa có trong HTML |

## CI và kiểm tài liệu

`ci-gate` là check bắt buộc duy nhất. Nó đỏ khi một job nó cần không `success` ([gate.sh](../../../tools/ci/gate.sh)). Mở log của job đỏ đầu tiên.

| Job hoặc thông báo | Sửa |
|---|---|
| Changeset present | PR chạm `web/packages/**` cần file trong `web/.changeset/` (`cd web && npm run changeset`). Thay đổi không cần phát hành vẫn cần changeset rỗng |
| `docs-check`: `missing file`, `missing anchor` | Sửa liên kết. Anchor theo cách GitHub tạo từ tiêu đề |
| `docs-check`: `internal ID` | Bỏ mã công việc nội bộ khỏi tài liệu cho người đọc |
| Kiểm API breaking, `core_api` compat | Thay đổi phá tương thích hợp đồng; đổi theo hướng chỉ thêm |
| Quét bảo mật (gitleaks, osv, gosec, govulncheck, `npm audit`) | Sửa nguồn lỗi hoặc nâng dependency. Không thêm ngoại lệ khi chưa được người review đồng ý |

Chạy sớm trên máy: `make build && make lint`, `make docs-check`, `make check-gen-api`, `make plugin-check`, `cd web && npm run verify`. Xem [vòng lặp dev](dev-loop.md).
