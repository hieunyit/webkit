# Changelog

Mọi thay đổi đáng chú ý của webkit được ghi ở đây. Định dạng theo [Keep a Changelog](https://keepachangelog.com/),
version theo [SemVer](https://semver.org/) (chính sách: [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md)).
Go module `github.com/hieunyit/webkit` và các gói npm `@hieunyit/webkit-*` cùng version trong 1.x. Từ sau 1.0.0, changelog
của gói npm sinh bằng changesets (`web/.changeset`); file này tổng hợp cho cả repo.

## [Unreleased]

### Phá vỡ
- Thao tác lô nhận `items: [{id, version}]`; gửi `ids` hoặc `filter` → 428. `batchTarget` (webkit-core) đổi thành `batchItems`.
- npm scope đổi từ `@hieuny` sang `@hieunyit`.
- `migrate.on_start` mặc định `false` (OPS-03): bật bằng `WEBKIT_MIGRATE_ON_START=true` hoặc chạy lệnh `migrate`; Helm vẫn migrate qua Job.

### Thêm
- Đợt M (`d600c7c`, `d768b35`): audit lệnh ghi bị từ chối trong handler, forwarder audit (NDJSON `webkit.audit.v1`),
  allowlist trường audit, cảnh báo bảo mật + `docs/guides/siem.md`, limiter Postgres mặc định ở production,
  If-Match theo từng mục cho thao tác lô, `hidden_count`, kiểm request theo OpenAPI lúc chạy
  (`api.validate_requests`), zod sinh từ OpenAPI, `info.x-changelog`.
- README gốc, `CHANGELOG.md`, `docs/COMPATIBILITY.md`, `docs/RELEASING.md` (quy trình phát hành, chưa kích hoạt).
- Đợt N2: access log có `user_id`/`module`; `GET /unused-api-tokens` + job `iam.unused_tokens` (IAM-11, `policies.unused_token_days`);
  dữ liệu nhập xoá ngay khi hết hạn; dashboard Helm có panel SLO và tốc độ cháy ngân sách lỗi; export `core.users` lọc theo
  `group_id` và từ chối khoá lọc lạ; delivery outbox bị panic/kẹt `running` được thử lại (lease 10 phút).
- Cấu hình changesets cho npm workspaces (`web/.changeset`, script `npm run changeset`).

## [1.0.0] - 2026-12-12

Bản đầu tiên. Chưa publish (Go module private, npm GitHub Packages và Helm OCI đang tạm dừng); các commit dưới đây
mới ở local.

### Lõi và module (Wave A-H, `94ba38f`)
- Khung modular monolith: `go/module` (hợp đồng `Module`, `Router`, `Deps`, `Extensions`), `go/webkit`
  (`webkit.New(cfg).Use(...).Run()`, CLI `serve|migrate|partitions|create-admin|reset-mfa|anonymize-copy|rotate-keys|routes`).
- Thành phần lõi: auth/sso/me (mật khẩu argon2, TOTP, WebAuthn, API token, OIDC, SCIM), iam/rbac (user, group,
  service account, vai trò tuỳ chỉnh, quyền theo scope), audit, notify, jobs, dataio (import/export CSV), search,
  settings, privacy, system.
- Tầng dữ liệu sqlc, model Go sinh bằng oapi-codegen từ `api/core.openapi.yaml`, test hợp đồng bằng kin-openapi;
  client web sinh bằng openapi-typescript.
- Giao diện kiểu shadcn + Storybook, Helm chart, CI, sửa review bảo mật (4 High / 7 Medium / 8 Low), index hiệu năng
  + k6, fuzz bằng schemathesis.

### Review ngoài, e2e thật, vận hành (Wave I + K, `bea38c9`)
- Bảo mật: chống leo quyền qua role/group/service account tự cấp.
- Vận hành: provider SSO khai trong YAML, gate privacy notice, che dữ liệu trong log, dashboard Grafana, cảnh báo,
  runbook, các trang UI còn thiếu.
- CI: e2e thật trình duyệt → Go → Postgres, GitHub Actions pin theo SHA.
- Frontend: QR MFA, encoding WebAuthn, drawer trên mobile, CSV.
- Helm: khoá cấu hình mới (`smtp.allowed_hosts`, `sso.scim_grantable_permissions`, ...).

### DX cho module (Wave L, `7ea158f`)
- `go/module`: `Deps.Pages`, `GetScopes`/`BatchGet`, `PersonalData`/`Anonymize`, service registry, `module.Write`,
  `MergePatch`, `RequireIfMatch`.
- `go/platform`: helper pagination, `validate` (validator theo tag), `crud` (merge-patch, diff, import theo khoá tự nhiên).
- `/api/docs`: Redoc tự host, gộp OpenAPI lõi và module lúc khởi động.
- Web: i18n module qua Suspense, phát hiện route trùng, breadcrumb.
- `examples/inventory` viết lại trên API mới (giảm 40,7% code viết tay).

### Thu gọn API public (Wave L5, X8, `bf40522`)
- Chuyển `go/core`, `go/migrations` và gói nền tảng chỉ khung dùng vào `go/internal/`. Public chỉ còn `go/module`,
  `go/webkit`, `go/testkit`, `go/api/coreapi` và một nhóm nhỏ `go/platform`. Xem `docs/guides/public-api.md`.
- `go/platform/errors` và `go/platform/httpx` thành facade; thêm `module.OpenAPIProvider`, `testkit.AuditCore`;
  test `apisurface` chặn gói public mới chưa khai báo và import `go/internal` từ ngoài.

### Thao tác hàng loạt (Wave J, `ce4939c`)
- `go/platform/batch` + `Router.Batch`: mỗi mục gửi `{id, version}` (If-Match theo từng mục, thiếu version → 428; chế độ lọc đã bỏ ở đợt M).
- Endpoint: users disable/enable/resendInvitation, thành viên group.
- `table_layouts` trong `/me/preferences` (cột + cột ẩn, có validate).
- Web: DataTable chọn nhiều dòng (trang / khoảng / mọi dòng khớp), `BulkActionBar`.
- SCIM không còn vô hiệu hoá hay đổi tên tài khoản tạo cục bộ.
- E2E thật: bulk disable/enable có kiểm `batch_id` trong audit.

### Hiệu năng (P1, `6e02e0e`)
- Tra phiên cookie join sẵn users; import CSV dùng `COPY` + một `UPDATE ... unnest` (5k dòng: ~4,8 s → ~0,7 s).
- Cấu hình pool `db.min_conns`, `max_conn_lifetime`, `max_conn_idle_time`, `health_check_period` và metric pool.
- Đánh thức jobs/events bằng `LISTEN/NOTIFY` (poll dự phòng 30 s).
- k6: `GET /users/{id}` và kịch bản soak; mục Sizing trong `docs/PERF.md`.

### Danh sách commit

```
6e02e0e Perf review fixes (P1): cookie auth, bulk import, pool metrics, NOTIFY
ce4939c Wave J: reusable bulk selection and batch actions
bf40522 Wave L5: shrink public Go API to 15 packages (X8)
7ea158f Wave L: module DX (pagination, services, write helpers, API docs)
bea38c9 Wave I+K: external review fixes, real e2e, ops hardening
94ba38f webkit 1.0: modular monolith framework (Go + React)
```

[Unreleased]: https://github.com/hieunyit/webkit/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/hieunyit/webkit/releases/tag/v1.0.0
