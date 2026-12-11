# G4w web: type sinh từ OpenAPI, client có kiểu, hoàn thiện G2b (web/**)
Đã làm:
- `openapi-typescript@7.13.0` (ghim). `npm run gen:api` -> `webkit-core/src/api/schema.d.ts` (commit). `npm run check:api` sinh vào file tạm, so với bản commit, lệch thì exit 1
  (scripts/gen-api.mjs). `npm run verify` gom mọi kiểm tra. Gắn CI: chạy `npm run check:api` cùng lint/typecheck (đã ghi vào .orch/G_COMMON.md). Build core copy schema.d.ts vào dist.
- types.ts chỉ còn alias tới schema sinh (User, Group, Role, AuditEvent, JobItem, SsoProviderAdmin, ScimToken, Problem, Page...) + ListQueryParams + seed types (SessionSeed/UserSeed cho bootstrap/test). ERROR_CODES ràng buộc `satisfies` enum ErrorCode của spec.
  dataio tự khai báo Import/Export/ImportRow nay alias schema.
- Client: `api.GET/POST/PUT/PATCH/DELETE(path, {path, query, body, ...})` (typed.ts, tự viết mỏng, không thêm dep): path/method/body/query/response kiểm lúc compile, tự thu gọn `items` của allOf Page.
  `get/post<T>` cũ chỉ còn cho API module demo (/resources) và ghép ETag. ~85 lời gọi core/app đã chuyển sang typed.
UI gọi sai so với spec, đã sửa:
- Tìm kiếm toàn cục dùng `item.url`, spec là `link_path` (điều hướng không hoạt động với server đúng spec). Demo ResourceSearchItem bỏ `meta.env` (spec không có meta).
- Lọc kết quả audit gửi `failure`, spec là `failed` (select + URL oneOf). Audit dùng `actor_name/actor_id/target_type/target_id` phẳng; spec là `actor{}`/`target{}`.
- Phạm vi role-binding hiển thị `String(scope)` ("[object Object]"): spec ScopeRef -> `formatScope`. Tên vai trò/nhóm trong bảng tra từ danh sách (spec không có role_name/group_name).
- Saved filter: POST thiếu `is_shared` (bắt buộc); GET gửi `target` (spec không có) -> lọc phía client; DELETE không còn gửi If-Match giả `"v{version}"` (SavedFilter không có version).
- Token SCIM/API: dùng response tạo có `token` (ScimTokenCreated). confirmLink: spec bắt buộc `code`. Identity: `email_at_link/linked_at/provider_id` thay `email/created_at/provider_name`. Session: `ip` thay `ip_address`. User không có `timezone` (chỉ preferences).
- SSO public mode: `off` thay `disabled`. `settings` giá trị là unknown -> ép kiểu tường minh.
Lệch spec-server (ngoài vùng web, cần Go/spec xử lý): server trả Session `state`,`user_id`,`mfa_types` (go/core/auth SessionView) còn spec ghi `status`,`user`; UI chuẩn hoá bằng `toSessionInfo` (nhận cả hai).
  /meta server: `app_name, build_time, modules: string[], import_kinds: string[]`, spec: `built_at, modules[{name,version}], import_kinds[{kind,label,permission}]`. `banners` (maintenance/relaxed_security) UI dùng nhưng không có trong spec/server: đề xuất thêm vào /meta.
G2b còn thiếu, đã làm: tab "Quyền hiệu lực" (GET /users/{id}/effective-permissions: vai trò, phạm vi, đường cấp), tab "Phiên" (GET sessions + :revokeAll có xác nhận), thẻ "Đang sở hữu" (GET ownerships, gom theo kind) ở aside; cả ba chỉ hiện khi có user:manage.
  "Bộ lọc đã lưu" là dropdown Radix (templates/SavedFiltersMenu.tsx), nạp lười, có nút giữ chỗ nên bundle ban đầu 153,1 KB (<170).
Bỏ qua, đề xuất API: cột Nhóm trong danh sách user (thêm `group_ids`/`groups[]` vào User hoặc expand=groups); cột Đăng nhập SSO/mật khẩu (thêm `auth_methods` hoặc `has_password`/`identities_count`);
  tab Token của user (thiếu GET /users/{id}/api-tokens, hiện chỉ có /me/api-tokens và token service account); SavedFilter cần `version`/ETag cho DELETE (spec bắt buộc If-Match); SearchResult cần `meta` tuỳ chọn cho badge module.
Kiểm: check:api, lint, typecheck, test 72 pass, build, check:i18n, check:budget 153,1 KB, storybook:build, knip, e2e axe 5/5 (docker) đều pass.
