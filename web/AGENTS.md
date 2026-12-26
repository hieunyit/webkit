# Frontend Webkit (`web/`)

## Đọc theo việc

[Routing](../docs/ai/frontend/routing.md) · [Dữ liệu](../docs/ai/frontend/data-fetching.md) · [Danh sách](../docs/ai/frontend/list-page.md) · [Chi tiết](../docs/ai/frontend/detail-page.md) · [Form](../docs/ai/frontend/form-dialog.md) · [Quyền](../docs/ai/frontend/permissions.md) · [vi/en](../docs/ai/frontend/i18n.md) · [Widget](../docs/ai/frontend/widgets.md) · [Upload](../docs/ai/frontend/uploads.md) · [Bulk](../docs/ai/frontend/bulk-actions.md) · [Theming](../docs/ai/frontend/theming.md) · [Test](../docs/ai/frontend/testing.md)

## Bản đồ

| Gói | Là gì |
|---|---|
| [webkit-core](packages/webkit-core/src/index.ts) | API client, auth, quyền, i18n, module, slot |
| [webkit-ui](packages/webkit-ui/src/index.ts) | Component và [template trang](packages/webkit-ui/src/templates/PageTemplates.tsx). Không phụ thuộc router |
| [webkit-app](packages/webkit-app/src/index.ts) | Shell: `createApp`, URL state, import/export, bulk |
| `webkit-testkit` | Render module với API giả |
| `apps/demo` | App mẫu và build để đo bundle, e2e |

Nghiệp vụ mới không viết ở đây mà ở [plugin](../plugins/AGENTS.md).

## Luật (và vì sao)

- Dùng component và token có sẵn; thử cả sáng và tối.
- Dùng client sinh từ OpenAPI; query key gồm scope và mọi bộ lọc; làm mới cache sau mutation.
- Không đưa code chỉ dùng ở một màn vào bundle khởi động (có ngân sách: `check:budget`).
- Đổi `packages/*` phải kèm changeset `web/.changeset/<tên>.md`: gói được phát hành theo phiên bản.
- Đổi API công khai của gói: `npm --prefix web run update:api-surface` và đọc diff.

## Lệnh (từ gốc repo)

| Lệnh | Làm gì |
|---|---|
| `npm --prefix web ci` | Cài dependency |
| `npm --prefix web run typecheck` | Build thư viện, typecheck mọi workspace và mọi frontend plugin đã đăng ký |
| `npm --prefix web test -- <pattern>` | Vitest theo pattern, gồm test của plugin |
| `npm --prefix web run lint` | Lint `packages apps tests` và frontend plugin |
| `npm --prefix web run check:i18n` | Đủ khoá vi/en |
| `npm --prefix web run build` rồi `check:budget` | Kích thước bundle |
| `npm --prefix web run verify` | Bộ kiểm tra rộng, dùng ở bước chốt |

Thay đổi plugin còn cần gate manifest và backend: [TASKS](../docs/ai/TASKS.md).
