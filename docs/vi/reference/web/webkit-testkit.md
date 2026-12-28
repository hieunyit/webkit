# webkit-testkit

Test module trong app shell thật, không cần server. Dùng Vitest với môi trường DOM và `@testing-library/react`. Đây là test giao diện: nó **không** chứng minh server chặn quyền. Test quyền phía server viết bằng Go.

Nguồn: [index.tsx](../../../../web/packages/webkit-testkit/src/index.tsx). Test thật: [inventory.testkit.test.tsx](../../../../web/apps/demo/src/inventory.testkit.test.tsx).

## `renderModule(module, options?)`

| Tuỳ chọn | Mặc định |
|---|---|
| `path` | `/` (nhận cả query string) |
| `permissions` | `[]` |
| `user` | `tester@example.com`, trạng thái `active` (ghi đè từng trường) |
| `api` | `{}` (`MockRoutes`) |
| `extraModules` | `[]` |

Trả `RenderResult` của Testing Library cùng `history` và `api` (`MockApi`). `api.calls` ghi mọi request `{method, path, query, body}`.

## `MockRoutes`

Khoá là `"METHOD /path"` hoặc `"/path"`. Khớp đúng đường dẫn, hoặc tiền tố `path/` và `path:`; khoá dài nhất thắng. Tiền tố `/api/v1` được bỏ trước khi khớp. Giá trị là JSON trả về, hoặc hàm `({url, method, body})` (`MockHandler`) trả JSON hay `Response`.

Không khớp khoá nào: `notifications:count` trả `{unread_count: 0}`, `GET` khác trả `{items: []}`, còn lại `404 not_found`.

`jsonResponse(body, status = 200, headers?)` tạo `Response`; status ≥ 400 dùng `application/problem+json`. `mockApi(routes)` trả `{fetch, calls}` để dùng riêng với `createApiClient({fetchImpl})`.

```tsx
import { describe, expect, it } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { defineModule } from '@hieunyit/webkit-core';
import { jsonResponse, renderModule } from '@hieunyit/webkit-testkit';

const notes = defineModule({
  id: 'notes',
  routes: [{ path: '/notes', page: async () => ({ default: () => <h1>Ghi chú</h1> }), permission: 'note:read' }],
});

describe('notes', () => {
  it('denies the page without permission', async () => {
    renderModule(notes, { path: '/notes' });
    expect(await screen.findByTestId('wk-page-403')).toBeDefined();
  });

  it('renders with permission and survives a failing API', async () => {
    const r = renderModule(notes, {
      path: '/notes',
      permissions: ['note:read'],
      api: { '/notes': () => jsonResponse({ status: 503, code: 'unavailable', title: 'x' }, 503) },
    });
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Ghi chú' })).toBeDefined());
    expect(r.history.location.pathname).toBe('/notes');
  });
});
```

## `checkRoutePermissions(module, {api}?)`

Với mỗi route: thiếu quyền phải ra trang 403, đủ quyền phải không ra 403. Tham số `$id` trong đường dẫn được thay bằng `x`. Trả `RoutePermissionCheck[]`: `path`, `permission`, `deniedWithout`, `allowedWith`.

```tsx
import { expect, it } from 'vitest';
import { defineModule } from '@hieunyit/webkit-core';
import { checkRoutePermissions } from '@hieunyit/webkit-testkit';

const notes = defineModule({
  id: 'notes',
  routes: [{ path: '/notes', page: async () => ({ default: () => <p>ok</p> }), permission: 'note:read' }],
});

it('guards every route', async () => {
  for (const r of await checkRoutePermissions(notes)) {
    expect(r.deniedWithout, r.path).toBe(true);
    expect(r.allowedWith, r.path).toBe(true);
  }
});
```

Kiểu khác: `RenderModuleOptions`, `RenderModuleResult`.

## Chạy

Trong repo: `cd web && npm test -- <đường dẫn file>` (chạy từ `web/`; cấu hình [vitest.config.ts](../../../../web/vitest.config.ts) gồm cả test trong plugin).

## Lỗi hay gặp

- Quên `permissions`, nên mọi trang là 403.
- Mock thiếu khoá: `GET` trả danh sách rỗng và test tìm dữ liệu thất bại. Kiểm `r.api.calls`.
- `renderModule` đưa module vào như module luôn bật, không qua danh sách plugin đã bật.
